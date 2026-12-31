package engine

import (
	"cmp"
	"slices"
)

// Config sets the venue rules.
type Config struct {
	// Reference is the first centre of the price band, and the tie-breaker
	// for auction prices.
	Reference int64 `json:"reference"`
	// BandBps is how far, in hundredths of a percent, a continuous trade may
	// be from the reference before trading halts into an auction. 0 disables it.
	BandBps int64 `json:"band_bps"`
	// OpenInAuction starts the session collecting orders.
	OpenInAuction bool `json:"open_in_auction"`
}

// Engine is a matching engine for one instrument. It is not safe for
// concurrent use: callers serialise commands, which is what gives every
// participant one agreed order of events.
type Engine struct {
	cfg    Config
	phase  Phase
	ref    int64
	last   int64 // last trade price, 0 before the first trade
	bids   ladder
	asks   ladder
	orders map[uint64]*order

	stops   []*order // waiting stops, by arrival
	pending []*order // triggered stops waiting for continuous trading
	hi, lo  int64    // trade range since stops were last checked; hi 0 = none

	nextID uint64
	seq    uint64
	events []Event
}

// NewEngine returns an empty engine.
func NewEngine(cfg Config) *Engine {
	e := &Engine{
		cfg:    cfg,
		ref:    cfg.Reference,
		bids:   ladder{side: Buy},
		asks:   ladder{side: Sell},
		orders: make(map[uint64]*order),
	}
	if cfg.OpenInAuction {
		e.phase = Auction
	}
	return e
}

// Clone returns a copy of the engine at this moment. From here on the two are separate:
// the same commands give the same events in both.
func (e *Engine) Clone() *Engine {
	c := *e
	c.events = nil
	c.orders = make(map[uint64]*order, len(e.orders))
	for id, o := range e.orders {
		twin := *o
		twin.level, twin.prev, twin.next = nil, nil, nil
		c.orders[id] = &twin
	}
	twins := func(orders []*order) (out []*order) {
		for _, o := range orders {
			out = append(out, c.orders[o.id])
		}
		return out
	}
	c.stops, c.pending = twins(e.stops), twins(e.pending)
	book := func(l ladder) ladder {
		levels := make([]*level, len(l.levels))
		for i, lv := range l.levels {
			levels[i] = &level{price: lv.price}
			for o := lv.head; o != nil; o = o.next {
				levels[i].push(c.orders[o.id])
			}
		}
		return ladder{l.side, levels}
	}
	c.bids, c.asks = book(e.bids), book(e.asks)
	return &c
}

// Apply runs one command and returns its events in order. The slice is reused
// by the next call, so copy anything that must outlive it.
func (e *Engine) Apply(c Command) []Event {
	e.events = e.events[:0]
	switch c.Action {
	case New:
		e.submit(c)
	case Cancel:
		e.cancel(c)
	case Replace:
		e.replace(c)
	case StartAuction:
		if e.phase == Auction {
			e.reject(c, WrongPhase)
			break
		}
		e.setPhase(Auction, ByUser)
	case Uncross:
		if e.phase != Auction {
			e.reject(c, WrongPhase)
			break
		}
		e.uncross()
	case SetReference:
		if c.Price <= 0 || c.Price > MaxPrice {
			e.reject(c, BadOrder)
			break
		}
		e.ref = c.Price
	default:
		e.reject(c, BadOrder)
	}
	e.runStops()
	return e.events
}

func (e *Engine) emit(ev Event) {
	e.seq++
	ev.Seq = e.seq
	ev.Phase = e.phase
	e.events = append(e.events, ev)
}

func (e *Engine) reject(c Command, r Reason) {
	e.emit(Event{Kind: Rejected, Reason: r, OrderID: c.OrderID, Owner: c.Owner, Side: c.Side, Price: c.Price, Qty: c.Qty})
}

func (e *Engine) setPhase(p Phase, r Reason) {
	e.phase = p
	e.emit(Event{Kind: PhaseChanged, Reason: r})
}

func (e *Engine) sides(s Side) (own, opp *ladder) {
	if s == Buy {
		return &e.bids, &e.asks
	}
	return &e.asks, &e.bids
}

func (e *Engine) validate(c Command) Reason {
	hasPrice := c.Type == Limit || c.Type == StopLimit
	isStop := c.Type == StopMarket || c.Type == StopLimit
	switch {
	case c.Side != Buy && c.Side != Sell,
		c.Type > StopLimit,
		c.TIF > FOK,
		c.Qty <= 0 || c.Qty > MaxQty,
		hasPrice && (c.Price <= 0 || c.Price > MaxPrice),
		isStop && (c.Stop <= 0 || c.Stop > MaxPrice),
		c.Display < 0 || c.Display > c.Qty,
		// Hidden size and post-only only mean something for resting orders.
		(c.Display > 0 || c.PostOnly) && (!hasPrice || c.TIF != GTC):
		return BadOrder
	}
	if e.phase == Auction && !isStop && (c.Type != Limit || c.TIF != GTC || c.PostOnly) {
		return NotInAuction
	}
	if c.PostOnly && c.Type == Limit && e.crosses(c.Side, c.Price) {
		return WouldCross
	}
	return NoReason
}

func (e *Engine) crosses(s Side, price int64) bool {
	_, opp := e.sides(s)
	b := opp.best()
	return b != nil && !opp.better(price, b.price)
}

func (e *Engine) submit(c Command) {
	if r := e.validate(c); r != NoReason {
		e.reject(c, r)
		return
	}
	e.nextID++
	o := &order{
		id: e.nextID, seq: e.nextID, owner: c.Owner, side: c.Side, typ: c.Type, tif: c.TIF,
		postOnly: c.PostOnly, price: c.Price, stop: c.Stop, qty: c.Qty, peak: c.Display,
	}
	if c.Type == Market || c.Type == StopMarket {
		o.price = 0
	}
	if c.Type == Limit || c.Type == Market {
		o.stop = 0
	}
	e.emit(Event{Kind: Accepted, OrderID: o.id, Owner: o.owner, Side: o.side, Price: o.price, Qty: o.qty})
	if o.typ == StopMarket || o.typ == StopLimit {
		e.orders[o.id] = o
		if e.last > 0 && stopReached(o, e.last, e.last) {
			e.pending = append(e.pending, o)
		} else {
			e.stops = append(e.stops, o)
		}
		return
	}
	e.execute(o)
}

func (e *Engine) lookup(c Command) *order {
	o := e.orders[c.OrderID]
	if o == nil {
		e.reject(c, UnknownOrder)
		return nil
	}
	if o.owner != c.Owner {
		e.reject(c, NotOwner)
		return nil
	}
	return o
}

func (e *Engine) cancel(c Command) {
	o := e.lookup(c)
	if o == nil {
		return
	}
	if o.level != nil {
		own, _ := e.sides(o.side)
		own.remove(o)
	} else {
		same := func(x *order) bool { return x == o }
		e.stops = slices.DeleteFunc(e.stops, same)
		e.pending = slices.DeleteFunc(e.pending, same)
	}
	e.drop(o, ByUser)
}

// drop forgets an order that is no longer in the book and reports its open size.
func (e *Engine) drop(o *order, r Reason) {
	delete(e.orders, o.id)
	e.emit(Event{Kind: Canceled, Reason: r, OrderID: o.id, Owner: o.owner, Side: o.side, Price: o.price, Qty: o.qty})
}

// replace changes price or open size. Reducing size at the same price keeps the
// place in the queue; anything else goes to the back, as a new order would.
func (e *Engine) replace(c Command) {
	o := e.lookup(c)
	if o == nil {
		return
	}
	switch {
	case o.level == nil:
		e.reject(c, StopNotReplaceable)
		return
	case c.Price <= 0 || c.Price > MaxPrice || c.Qty <= 0 || c.Qty > MaxQty:
		e.reject(c, BadOrder)
		return
	case o.postOnly && e.phase == Continuous && e.crosses(o.side, c.Price):
		e.reject(c, WouldCross)
		return
	}
	ev := Event{Kind: Replaced, OrderID: o.id, Owner: o.owner, Side: o.side, Price: c.Price, Qty: c.Qty, PrevQty: o.qty}
	if c.Price == o.price && c.Qty <= o.qty {
		o.level.total += c.Qty - o.qty
		o.qty = c.Qty
		if o.shown > o.qty {
			o.level.shown += o.qty - o.shown
			o.shown = o.qty
		}
		e.emit(ev)
		return
	}
	own, _ := e.sides(o.side)
	own.remove(o)
	delete(e.orders, o.id)
	o.price, o.qty = c.Price, c.Qty
	e.emit(ev)
	e.execute(o)
}

// execute matches a live order and then rests or cancels what is left.
func (e *Engine) execute(o *order) {
	if e.phase == Auction {
		e.rest(o)
		return
	}
	if o.tif == FOK && e.available(o) < o.qty {
		e.drop(o, Unfilled)
		return
	}
	banded := e.match(o)
	if banded {
		e.setPhase(Auction, PriceBand)
	}
	switch {
	case o.qty == 0:
	case !o.isMarket():
		if o.tif == GTC {
			e.rest(o)
			return
		}
		fallthrough
	default:
		r := Unfilled
		if banded {
			r = PriceBand
		}
		e.drop(o, r)
	}
}

func (e *Engine) rest(o *order) {
	o.resetShown()
	own, _ := e.sides(o.side)
	own.add(o)
	e.orders[o.id] = o
}

func (o *order) isMarket() bool { return o.typ == Market }

func (e *Engine) inBand(price int64) bool {
	if e.cfg.BandBps == 0 || e.ref == 0 {
		return true
	}
	d := price - e.ref
	if d < 0 {
		d = -d
	}
	return d*10_000 <= e.ref*e.cfg.BandBps
}

// available is the size o could trade right now, not counting the owner's own
// orders or anything outside the price band.
func (e *Engine) available(o *order) int64 {
	_, opp := e.sides(o.side)
	var sum int64
	for i := len(opp.levels) - 1; i >= 0 && sum < o.qty; i-- {
		lv := opp.levels[i]
		if !o.isMarket() && opp.better(o.price, lv.price) {
			break
		}
		for m := lv.head; m != nil; m = m.next {
			if m.owner == o.owner {
				continue
			}
			if !e.inBand(lv.price) {
				return sum // trading would halt here
			}
			sum += m.qty
		}
	}
	return sum
}

// match trades o against the book in price, then time, priority. It reports
// true if it stopped because the next trade would leave the price band.
func (e *Engine) match(o *order) (banded bool) {
	_, opp := e.sides(o.side)
	for o.qty > 0 {
		lv := opp.best()
		if lv == nil || !o.isMarket() && opp.better(o.price, lv.price) {
			return false
		}
		m := lv.head
		if m.owner == o.owner {
			opp.remove(m)
			e.drop(m, SelfTrade)
			continue
		}
		if !e.inBand(lv.price) {
			return true
		}
		q := min(o.qty, m.shown)
		o.qty -= q
		e.fillResting(opp, m, q, true)
		e.trade(Event{
			Kind: Traded, OrderID: o.id, Owner: o.owner, Side: o.side, Price: lv.price, Qty: q,
			MakerID: m.id, MakerOwner: m.owner, Aggressor: o.side,
		})
	}
	return false
}

// fillResting takes q shares from a resting order. When refresh is set, an
// iceberg whose shown part is used up shows its next slice at the back of the
// queue.
func (e *Engine) fillResting(side *ladder, m *order, q int64, refresh bool) {
	if m.qty == q {
		side.remove(m)
		m.qty, m.shown = 0, 0
		delete(e.orders, m.id)
		return
	}
	lv := m.level
	if refresh && m.shown == q {
		lv.remove(m)
		m.qty -= q
		m.resetShown()
		lv.push(m)
		return
	}
	m.qty -= q
	lv.total -= q
	before := m.shown
	if refresh {
		m.shown -= q
	} else {
		m.resetShown() // auction: hidden size trades too, the place is kept
	}
	lv.shown += m.shown - before
}

func (e *Engine) trade(ev Event) {
	e.last = ev.Price
	if e.hi == 0 {
		e.hi, e.lo = ev.Price, ev.Price
	}
	e.hi, e.lo = max(e.hi, ev.Price), min(e.lo, ev.Price)
	e.emit(ev)
}

func stopReached(o *order, hi, lo int64) bool {
	if o.side == Buy {
		return hi >= o.stop
	}
	return lo <= o.stop
}

// runStops activates stops reached by recent trades, oldest first, and repeats
// while their own trades reach more. During an auction they wait.
func (e *Engine) runStops() {
	for {
		if e.hi != 0 {
			keep := e.stops[:0]
			for _, o := range e.stops {
				if stopReached(o, e.hi, e.lo) {
					e.pending = append(e.pending, o)
				} else {
					keep = append(keep, o)
				}
			}
			clear(e.stops[len(keep):])
			e.stops = keep
			e.hi, e.lo = 0, 0
		}
		if e.phase != Continuous || len(e.pending) == 0 {
			return
		}
		o := e.pending[0]
		e.pending = slices.Delete(e.pending, 0, 1)
		delete(e.orders, o.id)
		e.emit(Event{Kind: Triggered, OrderID: o.id, Owner: o.owner, Side: o.side, Price: o.stop, Qty: o.qty})
		// From here on it is an order like any other.
		if o.stop = 0; o.typ == StopLimit {
			o.typ = Limit
		} else {
			o.typ = Market
		}
		if o.postOnly && e.crosses(o.side, o.price) {
			e.drop(o, WouldCross)
			continue
		}
		e.execute(o)
	}
}

// --- Read-only views -------------------------------------------------------

// Level is one visible price in the book.
type Level struct {
	Price  int64 `json:"price"`
	Qty    int64 `json:"qty"`
	Orders int   `json:"orders"`
}

// Depth returns up to n visible levels per side, best first.
func (e *Engine) Depth(n int) (bids, asks []Level) {
	view := func(l *ladder) []Level {
		out := make([]Level, 0, min(n, len(l.levels)))
		for i := len(l.levels) - 1; i >= 0 && len(out) < n; i-- {
			lv := l.levels[i]
			out = append(out, Level{lv.price, lv.shown, lv.count})
		}
		return out
	}
	return view(&e.bids), view(&e.asks)
}

// Waiting returns how many shares can be seen at the best price on each side, not
// counting those of one owner.
func (e *Engine) Waiting(without int32) (bids, asks int64) {
	count := func(l *ladder) (shares int64) {
		if best := l.best(); best != nil {
			for o := best.head; o != nil; o = o.next {
				if o.owner != without {
					shares += o.shown
				}
			}
		}
		return shares
	}
	return count(&e.bids), count(&e.asks)
}

// Best returns the best bid and ask price. A missing side is 0.
func (e *Engine) Best() (bid, ask int64) {
	if l := e.bids.best(); l != nil {
		bid = l.price
	}
	if l := e.asks.best(); l != nil {
		ask = l.price
	}
	return bid, ask
}

// Last is the most recent trade price, or 0.
func (e *Engine) Last() int64 { return e.last }

// Reference is the centre of the price band.
func (e *Engine) Reference() int64 { return e.ref }

// Phase is the current session phase.
func (e *Engine) Phase() Phase { return e.phase }

// OpenOrder describes an order that is still working.
type OpenOrder struct {
	ID    uint64
	Owner int32
	Side  Side
	Type  Type
	Price int64
	Stop  int64
	Qty   int64
	Shown int64 // the part of Qty that can be seen in the book
}

// Order returns a working order by ID.
func (e *Engine) Order(id uint64) (OpenOrder, bool) {
	o := e.orders[id]
	if o == nil {
		return OpenOrder{}, false
	}
	return OpenOrder{o.id, o.owner, o.side, o.typ, o.price, o.stop, o.qty, o.shown}, true
}

// OrdersOf returns an owner's working orders, oldest first.
func (e *Engine) OrdersOf(owner int32) []OpenOrder {
	var out []OpenOrder
	for id, o := range e.orders {
		if o.owner == owner {
			v, _ := e.Order(id)
			out = append(out, v)
		}
	}
	slices.SortFunc(out, func(a, b OpenOrder) int { return cmp.Compare(a.ID, b.ID) })
	return out
}
