package engine

import "sort"

type order struct {
	id       uint64
	seq      uint64 // arrival order, used for stop priority
	owner    int32
	side     Side
	typ      Type
	tif      TIF
	postOnly bool
	price    int64
	stop     int64
	qty      int64 // open size, shown and hidden
	shown    int64 // the part visible in the book
	peak     int64 // iceberg display size, 0 for a plain order

	level      *level // nil unless resting in the book
	prev, next *order
}

func (o *order) resetShown() {
	o.shown = o.qty
	if o.peak > 0 && o.peak < o.qty {
		o.shown = o.peak
	}
}

// level is one price: a first-in, first-out queue of orders.
type level struct {
	price      int64
	shown      int64
	total      int64
	count      int
	head, tail *order
}

func (l *level) push(o *order) {
	o.level, o.prev, o.next = l, l.tail, nil
	if l.tail == nil {
		l.head = o
	} else {
		l.tail.next = o
	}
	l.tail = o
	l.shown += o.shown
	l.total += o.qty
	l.count++
}

func (l *level) remove(o *order) {
	if o.prev == nil {
		l.head = o.next
	} else {
		o.prev.next = o.next
	}
	if o.next == nil {
		l.tail = o.prev
	} else {
		o.next.prev = o.prev
	}
	l.shown -= o.shown
	l.total -= o.qty
	l.count--
	o.level, o.prev, o.next = nil, nil, nil
}

// ladder is one side of the book. Levels are sorted from worst to best, so the
// best price is the last element. Most activity is near the best price, which
// makes inserting and removing there a short copy.
type ladder struct {
	side   Side
	levels []*level
}

// better reports whether price a has priority over price b on this side.
func (l *ladder) better(a, b int64) bool {
	if l.side == Buy {
		return a > b
	}
	return a < b
}

func (l *ladder) best() *level {
	if len(l.levels) == 0 {
		return nil
	}
	return l.levels[len(l.levels)-1]
}

// find returns the index of the first level that is not worse than price.
func (l *ladder) find(price int64) int {
	return sort.Search(len(l.levels), func(i int) bool { return !l.better(price, l.levels[i].price) })
}

func (l *ladder) add(o *order) {
	i := l.find(o.price)
	if i == len(l.levels) || l.levels[i].price != o.price {
		l.levels = append(l.levels, nil)
		copy(l.levels[i+1:], l.levels[i:])
		l.levels[i] = &level{price: o.price}
	}
	l.levels[i].push(o)
}

func (l *ladder) remove(o *order) {
	lv := o.level
	lv.remove(o)
	if lv.count == 0 {
		i := l.find(lv.price)
		copy(l.levels[i:], l.levels[i+1:])
		l.levels[len(l.levels)-1] = nil
		l.levels = l.levels[:len(l.levels)-1]
	}
}
