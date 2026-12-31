// Package algo trades a large number of shares in small pieces, so that the
// price moves less than it would for one big order.
package algo

import (
	"slices"

	"github.com/ramcmishramail-wq/stock-exchange-simulator/engine"
	"github.com/ramcmishramail-wq/stock-exchange-simulator/sim"
)

const (
	lot = 100
	// slack is how far a patient order may run ahead of or behind its schedule.
	slack = 60 // seconds
	// few is the part of the waiting shares below which an order that watches them
	// steps back.
	few = 0.3
)

// Order is a large order.
type Order struct {
	Side   engine.Side
	Shares int64
	// Start is when to begin, in seconds since the session began. If that has
	// already passed, the order begins at once.
	Start float64
	// Seconds is how long to take. 0 trades as fast as the waiting orders allow.
	Seconds float64
	// A patient order waits at the best price until someone trades with it, and
	// takes the other side's price only when it is late. The others always take
	// the other side's price.
	Patient bool
	// A patient order can also watch who else is waiting at the two best prices, once in
	// so many seconds. 0 never looks. If few of those shares are on its own side, it steps
	// back until the next look: that side may soon run out, and then the price moves in
	// its favour.
	Watch float64
}

// Work is a large order in progress. It is a strategy: call Act ten times per
// simulated second.
type Work struct {
	Order
	Done  int64  // shares traded so far
	Fills []Fill // every trade so far
	// Arrival is the price when it began, or 0 if it has not.
	Arrival float64

	trader  *sim.Trader
	value   int64 // of the shares traded, in ticks x shares
	waiting uint64
	sending bool
	early   []sim.Fill // trades of an order whose number is not known yet
	away    bool       // it has stepped back
	stopped bool
}

// Fill is one trade of a large order.
type Fill struct {
	Time       float64 // seconds since the session began
	Price, Qty int64
}

// New begins to work an order for a trader. It uses the trader's OnFill.
func (o Order) New(t *sim.Trader) *Work {
	o.Start = max(o.Start, t.Now())
	w := &Work{Order: o, trader: t}
	t.OnFill = w.filled
	return w
}

// Clone returns a copy that goes on trading for another trader: see sim.Cloner.
func (w *Work) Clone(t *sim.Trader) sim.Strategy {
	c := *w
	c.trader, c.Fills, c.early = t, slices.Clone(w.Fills), nil
	t.OnFill = c.filled
	return &c
}

// Finished reports whether there is nothing left to do.
func (w *Work) Finished() bool { return w.stopped || w.Done >= w.Shares }

// Average is the average price so far, in ticks.
func (w *Work) Average() float64 {
	if w.Done == 0 {
		return 0
	}
	return float64(w.value) / float64(w.Done)
}

// Left is the number of seconds until the order should be finished.
func (w *Work) Left() float64 { return max(0, w.Start+w.Seconds-w.trader.Now()) }

// Stop gives up on the shares that have not traded yet.
func (w *Work) Stop() {
	w.stopped = true
	w.trader.Cancel(w.waiting)
}

// Act trades what is due. It acts once a second, or more often if it watches who is
// waiting, and waits out auctions.
func (w *Work) Act() {
	now := w.trader.Now()
	if w.Finished() || now < w.Start || w.trader.InAuction() {
		return
	}
	look := w.Watch > 0 && w.trader.Every(w.Watch)
	if look {
		w.away = w.company() < few
	}
	if !look && !w.trader.Every(1) {
		return
	}
	if w.Arrival == 0 {
		w.Arrival = w.trader.Mid()
	}
	late := w.due(now+1) - w.Done
	if w.Patient && w.Left() > 0 {
		late = w.due(now-slack) - w.Done
		if late <= 0 {
			w.wait(w.due(now+slack) - w.Done)
			return
		}
	}
	if late > 0 {
		w.trader.Cancel(w.waiting)
		w.send(engine.Command{Side: w.Side, Type: engine.Market, Qty: late})
	}
}

// due is how many shares should have traded by a time: the same number every
// second, in whole lots.
func (w *Work) due(at float64) int64 {
	switch passed := at - w.Start; {
	case passed >= w.Seconds:
		return w.Shares
	case passed <= 0:
		return 0
	default:
		return int64(float64(w.Shares)*passed/w.Seconds) / lot * lot
	}
}

// wait keeps an order at the best price on its own side. It leaves the order
// alone, and so in its place in the queue, for as long as that is where it is.
func (w *Work) wait(shares int64) {
	price, ask := w.trader.Best()
	if w.Side == engine.Sell {
		price = ask
	}
	o, working := w.trader.Order(w.waiting)
	if working && o.Price == price && 2*o.Qty >= shares && !w.away {
		return
	}
	w.trader.Cancel(w.waiting)
	if shares > 0 && price > 0 && !w.away {
		w.waiting = w.send(engine.Command{Side: w.Side, Price: price, Qty: shares})
	}
}

// company is the part of the others' shares at the two best prices that waits on the
// same side.
func (w *Work) company() float64 {
	if w.Side == engine.Sell {
		return 1 - w.trader.Buyers()
	}
	return w.trader.Buyers()
}

// send places an order and counts what it trades at once. The number of a new
// order is known only after that.
func (w *Work) send(c engine.Command) uint64 {
	w.sending, w.early = true, w.early[:0]
	id := w.trader.Send(c)
	w.sending = false
	for _, f := range w.early {
		if f.Order == id {
			w.count(f)
		}
	}
	return id
}

func (w *Work) filled(f sim.Fill) {
	switch {
	case w.sending:
		w.early = append(w.early, f)
	case f.Order == w.waiting:
		w.count(f)
	}
}

func (w *Work) count(f sim.Fill) {
	w.Done += f.Qty
	w.value += f.Price * f.Qty
	w.Fills = append(w.Fills, Fill{w.trader.Now(), f.Price, f.Qty})
}
