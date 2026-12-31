package sim

import (
	"fmt"
	"hash/fnv"
	"maps"
	"math"
	"slices"

	"github.com/ramcmishramail-wq/stock-exchange-simulator/engine"
	"github.com/ramcmishramail-wq/stock-exchange-simulator/journal"
	"github.com/ramcmishramail-wq/stock-exchange-simulator/venue"
)

// Kind groups traders that follow the same strategy.
type Kind string

const (
	KindYou         Kind = "You"
	KindMaker       Kind = "Market maker"
	KindValue       Kind = "Value"
	KindMomentum    Kind = "Momentum"
	KindNoise       Kind = "Noise"
	KindInstitution Kind = "Institution"
	KindFast        Kind = "Fast trader"
	KindSeller      Kind = "Distressed seller"
	KindInvestor    Kind = "Investor"
)

// Kinds lists every kind in display order.
var Kinds = []Kind{KindYou, KindMaker, KindValue, KindMomentum, KindNoise, KindInstitution, KindFast, KindSeller, KindInvestor}

// agent is a trader together with the strategy that drives it.
type agent struct {
	*Trader
	Strategy
}

// Sim is a running market. It is not safe for concurrent use.
type Sim struct {
	Config Config
	Venue  *venue.Venue

	step    int64
	turns   random // decides who acts first in each step
	world   random // moves the true value
	agents  []agent
	order   []int     // of the agents, as they last acted
	traders []*Trader // by account number
	kinds   map[int32]Kind

	logValue float64 // log of the true value, in ticks

	auctionEnds int64 // step at which the open auction uncrosses, 0 if none
	closed      bool
	halts       int

	market market
}

// market is what every trader can see besides the live book. It is refreshed at
// the start of each step.
type market struct {
	mid    float64 // last known mid price, in ticks
	flow   float64 // all buying minus all selling by aggressors so far, in shares
	vol    float64 // typical one-second move, in ticks
	minute [60]float64
	trades [300]struct{ value, qty float64 } // per second, for the band reference
	last   float64                           // mid one second ago
}

// New builds a market. j may be nil to run without a journal.
func New(cfg Config, j *journal.Writer) *Sim {
	s := &Sim{
		Config: cfg,
		Venue:  venue.New(cfg.Venue(), j),
		turns:  newRandom(cfg.Seed, 0),
		world:  newRandom(cfg.Seed, 1),
		kinds:  make(map[int32]Kind),

		traders: make([]*Trader, You), // account numbers start at You
	}
	// The share opens away from yesterday's close, so the opening auction has
	// a price to find.
	s.logValue = math.Log(StartPrice) + s.world.NormFloat64()*0.005
	s.market.mid, s.market.last, s.market.vol = StartPrice, StartPrice, 1
	for i := range s.market.minute {
		s.market.minute[i] = StartPrice
	}
	if cfg.OpenAuction > 0 {
		s.auctionEnds = int64(cfg.OpenAuction) * StepsPerSecond
	}
	s.Venue.Listen(s.observe)

	s.trader(KindYou, YourLimit)
	s.Add(Group{KindMaker, cfg.Makers, 12_000, newMaker})
	s.Add(Group{KindValue, cfg.Values, 20_000, newValue})
	s.Add(Group{KindMomentum, cfg.Momentum, 4_000, newMomentum})
	s.Add(Group{KindNoise, cfg.Noise, 3_000, newNoise})
	s.Add(Group{KindInstitution, cfg.Institutions, 80_000, newInstitution})
	s.Add(Group{KindFast, cfg.Fast, 10_000, newFast})
	s.Add(Group{KindInvestor, cfg.Investors, 10_000_000, newInvestors})
	if cfg.CrashShares > 0 {
		s.Add(Group{KindSeller, 1, cfg.CrashShares, newSeller})
	}
	for _, g := range cfg.Extra {
		s.Add(g)
	}
	return s
}

// Clone returns a copy of the market at this moment. From here on the two are separate,
// and stay the same down to the last event for as long as the same is done to both. So
// it shows what would have happened if someone had acted differently.
//
// The copy keeps no journal, and nobody listens to it yet. There is an error if some
// trader's strategy is not a Cloner. All that come with the simulator are.
func (s *Sim) Clone() (*Sim, error) {
	c := new(Sim)
	*c = *s
	c.Venue = s.Venue.Clone()
	c.Venue.Listen(c.observe)
	c.turns, c.world = s.turns.clone(), s.world.clone()
	c.order, c.kinds = slices.Clone(s.order), maps.Clone(s.kinds)
	c.traders = make([]*Trader, len(s.traders))
	for i, t := range s.traders {
		if t != nil {
			c.traders[i] = &Trader{id: t.id, sim: c, working: slices.Clone(t.working)}
			c.traders[i].use(t.random.clone())
		}
	}
	c.agents = make([]agent, len(s.agents))
	for i, a := range s.agents {
		strategy, ok := a.Strategy.(Cloner)
		if !ok {
			return nil, fmt.Errorf("the market cannot be copied, because %T has no Clone method", a.Strategy)
		}
		t := c.traders[a.id]
		c.agents[i] = agent{t, strategy.Clone(t)}
	}
	return c, nil
}

// Add lets a group of traders into the market. They act from the next step on.
func (s *Sim) Add(g Group) {
	for range g.Count {
		t := s.trader(g.Kind, g.Limit)
		s.order = append(s.order, len(s.agents))
		s.agents = append(s.agents, agent{t, g.New(t)})
	}
}

// trader opens an account with its own position limit and random numbers. The
// numbers depend only on the seed, the kind and the trader's place in it, so two
// markets with the same seed share the traders they have in common, as well as
// the news.
func (s *Sim) trader(kind Kind, limit int64) *Trader {
	number := uint64(slices.Index(Kinds, kind) + 1)
	if number == 0 { // not a built-in kind
		h := fnv.New32a()
		h.Write([]byte(kind))
		number = 1<<31 | uint64(h.Sum32())
	}
	place := uint64(0)
	for _, other := range s.kinds {
		if other == kind {
			place++
		}
	}
	t := &Trader{id: int32(len(s.traders)), sim: s}
	t.use(newRandom(s.Config.Seed, number<<32+place))
	s.traders = append(s.traders, t)
	s.kinds[t.id] = kind
	s.Venue.SetLimit(t.id, limit)
	return t
}

// Step advances the market by a tenth of a second. It returns false once the
// session has closed.
func (s *Sim) Step() bool {
	if s.closed {
		return false
	}
	s.step++
	s.moveValue()
	s.runSchedule()
	if s.closed {
		return false
	}
	s.turns.Shuffle(len(s.order), func(i, j int) { s.order[i], s.order[j] = s.order[j], s.order[i] })
	for _, i := range s.order {
		a := &s.agents[i]
		a.expire()
		a.Act()
	}
	s.refreshMarket()
	return true
}

func (s *Sim) moveValue() {
	c := s.Config
	s.logValue += s.world.NormFloat64() * c.ValueVolBps * 1e-4 / math.Sqrt(StepsPerSecond)
	if s.world.Float64() < c.NewsPerHour/(3600*StepsPerSecond) {
		s.logValue += s.world.NormFloat64() * c.NewsBps * 1e-4
	}
}

// close returns the steps at which the closing auction begins and the session ends,
// or zeros if it runs for ever.
func (s *Sim) close() (begins, ends int64) {
	ends = int64(s.Config.Seconds) * StepsPerSecond
	if ends == 0 {
		return 0, 0
	}
	return ends - int64(s.Config.CloseAuction)*StepsPerSecond, ends
}

// runSchedule opens and closes auctions and keeps the price band centred.
func (s *Sim) runSchedule() {
	c := s.Config
	closes, end := s.close()
	closing := end > 0 && s.step >= closes
	if s.auctionEnds > 0 && s.step >= s.auctionEnds && !closing {
		s.auctionEnds = 0
		s.Venue.Submit(engine.Command{Action: engine.Uncross})
	}
	if closing && c.CloseAuction > 0 && s.Venue.Engine.Phase() == engine.Continuous {
		s.auctionEnds = end
		s.Venue.Submit(engine.Command{Action: engine.StartAuction})
	}
	if end > 0 && s.step >= end {
		if s.Venue.Engine.Phase() == engine.Auction {
			s.Venue.Submit(engine.Command{Action: engine.Uncross})
		}
		s.auctionEnds, s.closed = 0, true
		return
	}
	// Every 30 seconds the band moves to the average trade price of the last
	// five minutes, so it follows a drift but not a sudden move.
	if s.step%(30*StepsPerSecond) == 0 && s.Venue.Engine.Phase() == engine.Continuous {
		var value, qty float64
		for _, t := range s.market.trades {
			value, qty = value+t.value, qty+t.qty
		}
		if qty > 0 {
			s.Venue.Submit(engine.Command{Action: engine.SetReference, Price: int64(math.Round(value / qty))})
		}
	}
}

// observe keeps the shared market picture up to date from engine events.
func (s *Sim) observe(events []engine.Event) {
	for i := range events {
		switch e := &events[i]; {
		case e.Kind == engine.Traded:
			t := &s.market.trades[s.Second()%int64(len(s.market.trades))]
			t.value += float64(e.Price * e.Qty)
			t.qty += float64(e.Qty)
			switch e.Aggressor {
			case engine.Buy:
				s.market.flow += float64(e.Qty)
			case engine.Sell:
				s.market.flow -= float64(e.Qty)
			}
			s.fill(e.Owner, Fill{e.OrderID, e.Side, e.Price, e.Qty})
			s.fill(e.MakerOwner, Fill{e.MakerID, e.Side.Opposite(), e.Price, e.Qty})
		case e.Kind == engine.PhaseChanged && e.Phase == engine.Auction && e.Reason == engine.PriceBand:
			s.halts++
			s.auctionEnds = s.step + int64(s.Config.HaltSeconds)*StepsPerSecond
			if closes, end := s.close(); end > 0 && s.auctionEnds >= closes {
				s.auctionEnds = end // it runs into the closing auction
			}
		case e.Kind == engine.PhaseChanged && e.Phase == engine.Continuous:
			// The reopening price is the new normal: old trades no longer
			// say anything about where the band should be.
			clear(s.market.trades[:])
		}
	}
}

func (s *Sim) fill(owner int32, f Fill) {
	if t := s.traders[owner]; t.OnFill != nil {
		t.OnFill(f)
	}
}

func (s *Sim) refreshMarket() {
	m := &s.market
	switch bid, ask := s.Venue.Engine.Best(); {
	case s.auction() && s.Config.BlindAuctions:
		if last := s.Venue.Engine.Last(); last > 0 {
			m.mid = float64(last)
		}
	case s.auction(): // the venue publishes where the auction would trade
		if r := s.Venue.Engine.Indicative(); r.Qty > 0 {
			m.mid = float64(r.Price)
		}
	case bid > 0 && ask > 0:
		m.mid = float64(bid+ask) / 2
	case bid > 0: // one side is empty: keep the old mid unless it is now impossible
		m.mid = max(m.mid, float64(bid))
	case ask > 0:
		m.mid = min(m.mid, float64(ask))
	}
	if s.step%StepsPerSecond == 0 {
		move := m.mid - m.last
		m.vol = math.Sqrt(m.vol*m.vol*(1-1.0/60) + move*move/60)
		m.last = m.mid
		sec := s.Second()
		m.minute[sec%60] = m.mid
		m.trades[(sec+1)%int64(len(m.trades))] = struct{ value, qty float64 }{}
	}
}

// minuteMoveBps is how far the mid has moved in the last minute.
func (s *Sim) minuteMoveBps() float64 {
	old := s.market.minute[(s.Second()+1)%60]
	return (s.market.mid/old - 1) * 1e4
}

// News changes the share's true value by some basis points. Value traders notice
// it the next time they look.
func (s *Sim) News(bps float64) { s.logValue += math.Log1p(bps * 1e-4) }

// Dump makes a distressed seller start selling shares at market now. A dump that
// is still running grows.
func (s *Sim) Dump(shares, perSecond int64) {
	c := &s.Config
	if c.CrashShares == 0 {
		s.Add(Group{KindSeller, 1, shares, newSeller})
	}
	c.CrashAt = int(s.Second())
	c.CrashShares += shares
	c.CrashRate = perSecond
	for owner, kind := range s.kinds {
		if kind == KindSeller {
			s.Venue.SetLimit(owner, c.CrashShares)
		}
	}
}

// Second is the simulated time in whole seconds since the session began.
func (s *Sim) Second() int64 { return s.step / StepsPerSecond }

// Steps is the number of steps taken.
func (s *Sim) Steps() int64 { return s.step }

// Value is the share's true value in ticks.
func (s *Sim) Value() float64 { return math.Exp(s.logValue) }

// Mid is the last known mid price in ticks.
func (s *Sim) Mid() float64 { return s.market.mid }

// Halts is how many times the price band has stopped trading.
func (s *Sim) Halts() int { return s.halts }

// Closed reports whether the session is over.
func (s *Sim) Closed() bool { return s.closed }

// AuctionEndsIn is the number of seconds until the running auction uncrosses.
func (s *Sim) AuctionEndsIn() int64 {
	if s.auctionEnds == 0 {
		return 0
	}
	return max(0, (s.auctionEnds-s.step+StepsPerSecond-1)/StepsPerSecond)
}

func (s *Sim) auction() bool { return s.Venue.Engine.Phase() == engine.Auction }

// You returns the trader behind the account for orders entered by a person.
func (s *Sim) You() *Trader { return s.traders[You] }

// KindOf returns the strategy of an account.
func (s *Sim) KindOf(owner int32) Kind { return s.kinds[owner] }
