package sim

import (
	"math"
	"math/rand/v2"
	"slices"

	"github.com/ramcmishramail-wq/stock-exchange-simulator/engine"
)

// Strategy decides how a trader trades. Act is called ten times per simulated
// second, in a random order with everyone else's.
type Strategy interface{ Act() }

// Cloner is a strategy that can be copied together with its market: see Sim.Clone.
type Cloner interface {
	Strategy
	// Clone returns a strategy that goes on from the same point, but trades through t. The
	// two must not share anything that changes.
	Clone(t *Trader) Strategy
}

// Group is a number of traders who follow the same strategy.
type Group struct {
	Kind  Kind // the name shown in tables
	Count int
	Limit int64 // the most shares each may hold, long or short
	// New makes the strategy of one trader. Traders must not share anything that
	// changes, because many markets may run at the same time.
	New func(*Trader) Strategy
}

// Trader is one participant: an account, and what its owner can see and do. A
// strategy keeps one and trades through it. Prices are in ticks of 0.01.
type Trader struct {
	// Rand is the trader's own source of random numbers. It depends only on the
	// seed, so the same day can be played again.
	Rand *rand.Rand
	// OnFill, if set, is called for each trade the trader takes part in. It must
	// not send orders: do that in Act.
	OnFill func(Fill)

	id      int32
	sim     *Sim
	random  random // behind Rand
	working []expiring
}

// use gives the trader random numbers.
func (t *Trader) use(r random) { t.random, t.Rand = r, r.Rand }

// random is a stream of random numbers that can be copied.
type random struct {
	*rand.Rand
	source *rand.PCG
}

func newRandom(seed, stream uint64) random {
	source := rand.NewPCG(seed, stream)
	return random{rand.New(source), source}
}

func (r random) clone() random {
	source := *r.source
	return random{rand.New(&source), &source}
}

// Fill is a trade as one of its two sides sees it.
type Fill struct {
	Order uint64
	Side  engine.Side // the trader's own side
	Price int64
	Qty   int64
}

type expiring struct {
	order uint64
	until int64 // step
}

// --- What a trader sees ------------------------------------------------------

// Now is the time in seconds since the session began.
func (t *Trader) Now() float64 { return float64(t.sim.step) / StepsPerSecond }

// Every is true once in so many seconds.
func (t *Trader) Every(seconds float64) bool {
	return t.sim.step%max(1, int64(seconds*StepsPerSecond)) == 0
}

// InAuction reports whether orders are being collected without trading: before
// the opening, before the close, and after a halt. Only plain limit orders and
// stops are accepted then.
func (t *Trader) InAuction() bool { return t.sim.auction() }

// Best returns the best waiting prices. A side without orders is 0.
func (t *Trader) Best() (bid, ask int64) { return t.sim.Venue.Engine.Best() }

// Depth returns up to n price levels on each side, best first.
func (t *Trader) Depth(n int) (bids, asks []engine.Level) { return t.sim.Venue.Engine.Depth(n) }

// Buyers is the part of the shares waiting at the two best prices that is for buying,
// from 0 to 1. Your own do not count, and if nobody else waits there it is 0.5. The
// larger it is, the more often the price goes up next.
func (t *Trader) Buyers() float64 {
	bids, asks := t.sim.Venue.Engine.Waiting(t.id)
	if bids+asks == 0 {
		return 0.5
	}
	return float64(bids) / float64(bids+asks)
}

// Mid is the last known middle between the best prices. During an auction it is
// the price the auction is heading for, if the venue publishes that.
func (t *Trader) Mid() float64 { return t.sim.market.mid }

// Volatility is how far the price typically moves in one second.
func (t *Trader) Volatility() float64 { return t.sim.market.vol }

// Flow is how many more shares have been bought than sold so far by orders that
// traded at once.
func (t *Trader) Flow() float64 { return t.sim.market.flow }

// TrueValue is what the share is really worth. Nobody can see that in a real
// market, so use it only to model traders who know more than the others.
func (t *Trader) TrueValue() float64 { return t.sim.Value() }

// Position is the number of shares held, negative when short.
func (t *Trader) Position() int64 { return t.sim.Venue.Ledger.Account(t.id).Position }

// Profit is the money made so far, after fees, with the position valued at the
// last trade.
func (t *Trader) Profit() float64 {
	return t.sim.Venue.Ledger.Account(t.id).Equity(t.sim.Mark()).Ticks() / 100
}

// Limit is the most shares this trader may hold, long or short.
func (t *Trader) Limit() int64 { return t.sim.Venue.Limit(t.id) }

// Room is how many more shares it may order on one side.
func (t *Trader) Room(side engine.Side) int64 { return t.sim.Venue.Room(t.id, side) }

// Order returns one order if it is still working.
func (t *Trader) Order(id uint64) (order engine.OpenOrder, working bool) {
	return t.sim.Venue.Engine.Order(id)
}

// Orders returns every order this trader has working, oldest first.
func (t *Trader) Orders() []engine.OpenOrder { return t.sim.Venue.Engine.OrdersOf(t.id) }

// --- What a trader does ------------------------------------------------------

// Send places a new order, cut to the size the position limit allows. It returns
// the order's ID, or 0 if the venue refused it.
func (t *Trader) Send(c engine.Command) uint64 {
	c.Action, c.Owner = engine.New, t.id
	c.Qty = min(c.Qty, t.Room(c.Side))
	c.Display = min(c.Display, c.Qty)
	if c.Qty <= 0 || c.Type == engine.Limit && c.Price <= 0 {
		return 0
	}
	events, err := t.sim.Venue.Submit(c)
	if err != nil || events[0].Kind != engine.Accepted {
		return 0
	}
	return events[0].OrderID
}

// MoveTo trades at market until it holds this many shares, negative for a short
// position, as far as the waiting orders and the position limit allow.
func (t *Trader) MoveTo(shares int64) {
	if need := shares - t.Position(); need != 0 {
		t.Send(engine.Command{Side: sideOf(float64(need)), Type: engine.Market, Qty: abs(need)})
	}
}

// Rest places a limit order that is cancelled if it is still waiting after some
// seconds.
func (t *Trader) Rest(c engine.Command, seconds float64) {
	if id := t.Send(c); id != 0 {
		if _, working := t.Order(id); working {
			t.working = append(t.working, expiring{id, t.sim.step + int64(seconds*StepsPerSecond)})
		}
	}
}

// Cancel withdraws an order. It does nothing if the order has already gone.
func (t *Trader) Cancel(id uint64) {
	if _, working := t.Order(id); working {
		t.sim.Venue.Submit(engine.Command{Action: engine.Cancel, Owner: t.id, OrderID: id})
	}
}

// CancelAll withdraws every order.
func (t *Trader) CancelAll() {
	for _, o := range t.Orders() {
		t.Cancel(o.ID)
	}
}

// --- Helpers for the built-in strategies ---------------------------------------

// expire cancels orders placed with Rest whose time is up.
func (t *Trader) expire() {
	if len(t.working) == 0 {
		return
	}
	t.working = slices.DeleteFunc(t.working, func(w expiring) bool {
		over := t.sim.step >= w.until
		if over {
			t.Cancel(w.order)
		}
		return over
	})
}

// chance is true about perSecond times per simulated second.
func (t *Trader) chance(perSecond float64) bool {
	return t.Rand.Float64() < perSecond/StepsPerSecond
}

func (t *Trader) between(lo, hi float64) float64 { return lo + (hi-lo)*t.Rand.Float64() }

func (t *Trader) side() engine.Side { return engine.Buy + engine.Side(t.Rand.IntN(2)) }

// touch returns the best price on a side, or the last known mid if it is empty.
func (t *Trader) touch(side engine.Side) int64 {
	p, ask := t.Best()
	if side == engine.Sell {
		p = ask
	}
	if p == 0 {
		p = int64(math.Round(t.Mid()))
	}
	return p
}

func sideOf(x float64) engine.Side {
	if x < 0 {
		return engine.Sell
	}
	return engine.Buy
}

// away moves a price by d ticks against the trader: down for a buyer, up for a
// seller.
func away(side engine.Side, price int64, d int64) int64 {
	if side == engine.Buy {
		return price - d
	}
	return price + d
}

func abs(x int64) int64 {
	if x < 0 {
		return -x
	}
	return x
}
