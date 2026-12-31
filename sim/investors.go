package sim

import (
	"math"

	"github.com/ramcmishramail-wq/stock-exchange-simulator/engine"
)

const (
	people   = 1_000   // for whom one account trades
	furthest = 0.03    // from the market's price to the one they choose, as a fraction
	wanted   = 1_500.0 // shares, on average
	keeps    = 10.0    // days until they choose another, on average
	looks    = 60.0    // seconds between two looks at the market, on average
	swings   = 0.0015  // how far the market's price swings back and forth, as a fraction
)

// investors are private people. Each has a price in mind at which to buy or sell, and
// tells nobody. About once a minute an investor looks at the market, and trades if it
// has reached that price. News that changes what the share is worth changes the price
// in mind as much, and besides that it wanders a little by itself.
//
// Few of these prices are close to the market's, because people who had such a price in
// mind have mostly traded.
type investors struct {
	*Trader
	people [people]investor
	joined bool // whether some have taken part in the auction that is running
}

type investor struct {
	side   engine.Side
	price  float64 // in mind, as a multiple of the true value
	shares int64   // still wanted
	order  uint64  // that waits for an auction to end, or 0
}

// newInvestors lets each choose a price on one of the days before, as if the market's
// had always swung around the same one. Those whose price has met it since then have
// traded.
func newInvestors(t *Trader) Strategy {
	v := &investors{Trader: t}
	for i := range v.people {
		p := &v.people[i]
		v.choose(p, 1)
		days := min(v.Rand.ExpFloat64()*keeps, t.sim.Config.PastDays)
		if days == 0 {
			continue
		}
		moved := t.sim.Config.WaverBps / bps * math.Sqrt(days) // typically
		from := math.Abs(p.price-1) - swings                   // how far the market's was, and how far it is now
		to := from + v.Rand.NormFloat64()*moved
		// On the way from one to the other, a random walk has met zero with this chance.
		if from <= 0 || to <= 0 || v.Rand.Float64() < math.Exp(-2*from*to/(moved*moved)) {
			p.shares = 0
		}
		p.price = 1 + math.Copysign(to+swings, p.price-1)
	}
	return v
}

func (v *investors) Clone(t *Trader) Strategy {
	c := *v
	c.Trader = t
	return &c
}

// choose picks a new price close to the market's, which is given as a multiple of the
// true value.
func (v *investors) choose(p *investor, market float64) {
	away := v.between(-furthest, furthest)
	p.side, p.price = engine.Buy, market*(1+away)
	if away > 0 {
		p.side = engine.Sell
	}
	p.shares = lot * (1 + int64(v.Rand.ExpFloat64()*(wanted/lot-0.5)))
}

// limit is the worst price for this investor when the share is worth this much.
func (p *investor) limit(worth float64) int64 {
	if p.side == engine.Sell {
		return int64(math.Ceil(p.price * worth))
	}
	return int64(p.price * worth)
}

func (v *investors) Act() {
	if v.joined && !v.InAuction() {
		v.leave()
	}
	worth := v.TrueValue()
	// Few look at any one moment, so skip from one who does to the next.
	skip := func() int { return int(v.Rand.ExpFloat64() * looks * StepsPerSecond) }
	for i := skip(); i < people; i += 1 + skip() {
		v.look(&v.people[i], worth)
	}
}

func (v *investors) look(p *investor, worth float64) {
	if p.order != 0 {
		return
	}
	if v.Rand.Float64() < looks/(keeps*DaySeconds) {
		v.choose(p, v.Mid()/worth)
	}
	if p.shares == 0 {
		return
	}
	p.price *= 1 + v.Rand.NormFloat64()*v.sim.Config.WaverBps/bps*math.Sqrt(looks/DaySeconds)
	price := p.limit(worth)
	bid, ask := v.Best()
	if v.InAuction() { // everyone gets the same price
		bid = int64(v.Mid())
		ask = bid
	}
	reached := ask > 0 && ask <= price
	if p.side == engine.Sell {
		reached = bid >= price
	}
	switch {
	case !reached:
	case v.InAuction():
		p.order = v.Send(engine.Command{Side: p.side, Qty: p.shares, Price: price})
		v.joined = true
	default:
		before := v.Position()
		v.Send(engine.Command{Side: p.side, TIF: engine.IOC, Qty: p.shares, Price: price})
		p.shares -= abs(v.Position() - before)
	}
}

// leave takes back what has not traded in an auction.
func (v *investors) leave() {
	for i := range v.people {
		if p := &v.people[i]; p.order != 0 {
			left, _ := v.Order(p.order) // nothing if all of it has traded
			v.Cancel(p.order)
			p.shares, p.order = left.Qty, 0
		}
	}
	v.joined = false
}

// Wish is what one investor would trade now, and tells nobody.
type Wish struct {
	Side   engine.Side
	Price  int64 // or better
	Shares int64
}

// Wishes returns the wishes of all investors who have not traded yet.
func (s *Sim) Wishes() []Wish {
	var out []Wish
	for _, a := range s.agents {
		if v, ok := a.Strategy.(*investors); ok {
			for _, p := range v.people {
				if p.shares > 0 {
					out = append(out, Wish{p.side, p.limit(s.Value()), p.shares})
				}
			}
		}
	}
	return out
}
