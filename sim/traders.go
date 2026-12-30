package sim

import (
	"math"
	"math/rand/v2"

	"github.com/ramcmishramail-wq/stock-exchange-simulator/engine"
)

const lot = 100

// trader is what every strategy has: an account, its own random numbers and a
// list of resting orders to clean up.
type trader struct {
	id      int32
	rng     *rand.Rand
	working []expiring
}

type expiring struct {
	order uint64
	until int64 // step
}

// chance is true about perSecond times per simulated second.
func (t *trader) chance(perSecond float64) bool {
	return t.rng.Float64() < perSecond/StepsPerSecond
}

func (t *trader) between(lo, hi float64) float64 { return lo + (hi-lo)*t.rng.Float64() }

func (t *trader) side() engine.Side { return engine.Buy + engine.Side(t.rng.IntN(2)) }

func (t *trader) position(s *Sim) int64 { return s.Venue.Ledger.Account(t.id).Position }

// send submits a new order, cut to the size the position limit allows, and
// returns its ID, or 0 if nothing was accepted.
func (t *trader) send(s *Sim, c engine.Command) uint64 {
	c.Action, c.Owner = engine.New, t.id
	c.Qty = min(c.Qty, s.Venue.Room(t.id, c.Side))
	c.Display = min(c.Display, c.Qty)
	if c.Qty <= 0 || c.Type == engine.Limit && c.Price <= 0 {
		return 0
	}
	events, err := s.Venue.Submit(c)
	if err != nil || events[0].Kind != engine.Accepted {
		return 0
	}
	return events[0].OrderID
}

// rest submits a limit order that is cancelled if still working after some
// seconds.
func (t *trader) rest(s *Sim, c engine.Command, seconds float64) {
	if id := t.send(s, c); id != 0 {
		if _, working := s.Venue.Engine.Order(id); working {
			t.working = append(t.working, expiring{id, s.step + int64(seconds*StepsPerSecond)})
		}
	}
}

func (t *trader) cancel(s *Sim, id uint64) {
	if _, working := s.Venue.Engine.Order(id); working {
		s.Venue.Submit(engine.Command{Action: engine.Cancel, Owner: t.id, OrderID: id})
	}
}

// expire cancels resting orders whose time is up.
func (t *trader) expire(s *Sim) {
	keep := t.working[:0]
	for _, w := range t.working {
		if s.step >= w.until {
			t.cancel(s, w.order)
		} else {
			keep = append(keep, w)
		}
	}
	t.working = keep
}

func (s *Sim) auction() bool { return s.Venue.Engine.Phase() == engine.Auction }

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

// touch returns the best price on a side, or the last known mid if it is empty.
func (s *Sim) touch(side engine.Side) int64 {
	bid, ask := s.Venue.Engine.Best()
	p := bid
	if side == engine.Sell {
		p = ask
	}
	if p == 0 {
		p = int64(math.Round(s.market.mid))
	}
	return p
}

// --- Noise -----------------------------------------------------------------

// noise trades for reasons that have nothing to do with the price: it picks a
// side at random and either crosses the spread or waits near the best price.
type noise struct {
	trader
	rate float64
}

func newNoise(t trader) agent { return &noise{t, t.between(0.02, 0.08)} }

func (n *noise) act(s *Sim) {
	n.expire(s)
	if !n.chance(n.rate) {
		return
	}
	// The larger its position, the more likely it is to trade back.
	side := engine.Buy
	if n.rng.Float64() < 0.5+0.5*float64(n.position(s))/float64(s.Venue.Limit(n.id)) {
		side = engine.Sell
	}
	qty := lot * (1 + int64(n.rng.ExpFloat64()*1.5))
	if s.auction() {
		p := s.market.mid * (1 + n.rng.NormFloat64()*0.003)
		n.rest(s, engine.Command{Side: side, Qty: qty, Price: int64(p)}, 60+60*n.rng.ExpFloat64())
		return
	}
	if n.rng.Float64() < 0.4 {
		n.send(s, engine.Command{Side: side, Type: engine.Market, Qty: qty})
		return
	}
	behind := int64(n.rng.ExpFloat64()*4) - 1 // sometimes one tick better than the best
	price := away(side, s.touch(side), behind)
	n.rest(s, engine.Command{Side: side, Qty: qty, Price: price}, 60*n.rng.ExpFloat64())
}

// --- Value -----------------------------------------------------------------

// value has its own, imperfect estimate of what the share is worth. It buys
// what looks cheap, sells what looks dear, and otherwise lets go of its
// position patiently. In a jumpy market it trusts its estimate less and wants a
// better price. These traders are how news gets into the price.
type value struct {
	trader
	bias float64 // lasting error in this trader's estimate
	edge float64 // smallest mispricing worth trading, as a fraction
}

// riskPremium is how much extra gain a value trader wants for each tick the price
// typically moves in a second.
const riskPremium = 3

func newValue(t trader) agent {
	return &value{t, t.rng.NormFloat64() * 6e-4, t.between(6e-4, 20e-4)}
}

func (v *value) act(s *Sim) {
	v.expire(s)
	if !v.chance(0.1) {
		return
	}
	worth := s.Value() * (1 + v.bias + v.rng.NormFloat64()*6e-4)
	edge := v.edge + riskPremium*s.market.vol/s.market.mid
	if s.auction() {
		side := v.side()
		p := away(side, int64(worth), int64(worth*edge/2))
		v.rest(s, engine.Command{Side: side, Qty: lot * (1 + v.rng.Int64N(6)), Price: p}, 90)
		return
	}
	bid, ask := s.Venue.Engine.Best()
	for _, side := range [2]engine.Side{engine.Buy, engine.Sell} {
		price, gain := ask, worth/float64(ask)-1
		if side == engine.Sell {
			price, gain = bid, 1-worth/float64(bid)
		}
		if price == 0 || gain < edge {
			continue
		}
		qty := lot * int64(1+min(4, gain/edge))
		limit := away(side, int64(worth), int64(worth*edge/2))
		v.send(s, engine.Command{Side: side, TIF: engine.IOC, Qty: qty, Price: limit})
		return
	}
	// Nothing to take, so leave orders at prices that would be worth taking,
	// or let go of an old position at the best price.
	if len(v.working) > 2 {
		return
	}
	if pos := v.position(s); pos != 0 && v.rng.IntN(2) == 0 {
		side := sideOf(float64(-pos))
		v.rest(s, engine.Command{Side: side, Qty: min(3*lot, abs(pos)), Price: s.touch(side)}, 30)
		return
	}
	side := v.side()
	price := away(side, int64(worth), int64(worth*edge))
	v.rest(s, engine.Command{Side: side, Qty: lot * (2 + v.rng.Int64N(7)), Price: price}, v.between(60, 300))
}

// --- Momentum --------------------------------------------------------------

// momentum compares a fast and a slow average of the price, follows the
// difference, and protects each position with a stop order. When many stops sit
// at similar prices they can set each other off.
type momentum struct {
	trader
	fast, slow   float64 // averages
	fastK, slowK float64
	trigger      float64
	size         int64
	stopAt       float64 // distance of the stop, as a fraction
	stop         uint64
	restUntil    int64
}

func newMomentum(t trader) agent {
	seconds := t.between(15, 60)
	return &momentum{
		trader: t, fast: StartPrice, slow: StartPrice,
		fastK: 1 / (seconds * StepsPerSecond), slowK: 1 / (seconds * t.between(4, 8) * StepsPerSecond),
		trigger: t.between(8e-4, 20e-4), size: lot * (2 + t.rng.Int64N(7)), stopAt: t.between(0.003, 0.009),
	}
}

func (m *momentum) act(s *Sim) {
	mid := s.market.mid
	m.fast += (mid - m.fast) * m.fastK
	m.slow += (mid - m.slow) * m.slowK
	if s.auction() || !m.chance(0.3) {
		return
	}
	pos := m.position(s)
	if m.stop != 0 {
		if _, working := s.Venue.Engine.Order(m.stop); !working {
			m.stop = 0
			if pos == 0 { // stopped out: sit out for a while
				m.restUntil = s.step + int64(m.between(120, 300)*StepsPerSecond)
			}
		}
	}
	signal := m.fast/m.slow - 1
	want := pos
	switch {
	case math.Abs(signal) > m.trigger && s.step >= m.restUntil:
		want = m.size
		if signal < 0 {
			want = -m.size
		}
	case math.Abs(signal) < m.trigger/3 || signal*float64(pos) < 0:
		want = 0
	}
	if want == pos {
		return
	}
	if m.stop != 0 {
		m.cancel(s, m.stop)
		m.stop = 0
	}
	m.send(s, engine.Command{Side: sideOf(float64(want - pos)), Type: engine.Market, Qty: abs(want - pos)})
	if pos = m.position(s); pos != 0 {
		side := sideOf(float64(-pos))
		at := away(side.Opposite(), int64(mid), int64(mid*m.stopAt))
		m.stop = m.send(s, engine.Command{Side: side, Type: engine.StopMarket, Stop: at, Qty: abs(pos)})
	}
}

// --- Market maker ----------------------------------------------------------

const makerLevels = 5

// maker quotes both sides and earns the spread. It learns from its customers:
// buying nudges its estimate of the price up and selling nudges it down, because
// some of them know more than it does. It also leans its quotes against its own
// position, widens them when the price is jumpy, and in a fast market stops
// quoting altogether.
type maker struct {
	trader
	every     int64 // steps between requotes
	phase     int64
	width     float64 // smallest half spread, in ticks
	lean      float64 // ticks moved at a full position
	learn     float64 // ticks the estimate moves per 1,000 shares bought or sold
	estimate  float64
	seen      float64 // order flow already learned from
	size      int64
	nerve     float64 // how large a move this maker sits through, against the average
	quotes    [2][makerLevels]uint64
	awayUntil int64
}

func newMaker(t trader) agent {
	every := 3 + t.rng.Int64N(8)
	return &maker{
		trader: t, every: every, phase: t.rng.Int64N(every),
		width: t.between(0.8, 2), lean: t.between(12, 24), learn: t.between(2.5, 5),
		estimate: StartPrice,
		size:     lot * (2 + t.rng.Int64N(3)),
	}
}

func (m *maker) pull(s *Sim) {
	for i := range m.quotes {
		for j, id := range m.quotes[i] {
			if id != 0 {
				m.cancel(s, id)
				m.quotes[i][j] = 0
			}
		}
	}
}

func (m *maker) act(s *Sim) {
	if (s.step+m.phase)%m.every != 0 {
		return
	}
	if p := s.Config.PanicBps * m.nerve; p > 0 && math.Abs(s.minuteMoveBps()) > p && !s.auction() {
		m.awayUntil = s.step + int64(m.between(20, 60)*StepsPerSecond)
	}
	if s.step < m.awayUntil {
		m.pull(s)
		return
	}
	limit := float64(s.Venue.Limit(m.id))
	pos := float64(m.position(s))
	half := s.Config.MakerWidth * (m.width + 0.8*s.market.vol)
	step := 1 + s.market.vol/2
	if s.auction() { // far less certain of the price, so quote much wider
		half, step = s.market.mid*0.002, s.market.mid*0.001
	}
	m.estimate += (s.market.mid-m.estimate)*0.2 + s.Config.MakerLearning*m.learn*(s.market.flow-m.seen)/1000
	m.seen = s.market.flow
	fair := m.estimate - m.lean*pos/limit
	for i, side := range [2]engine.Side{engine.Buy, engine.Sell} {
		for j := range makerLevels {
			d := half + float64(j)*step
			price := int64(math.Floor(fair - d))
			if side == engine.Sell {
				price = int64(math.Ceil(fair + d))
			}
			m.quote(s, side, &m.quotes[i][j], price, m.size*int64(1+j))
		}
	}
}

// quote moves one resting order to where it should be, leaving it alone, and so
// keeping its place in the queue, when the price has not changed.
func (m *maker) quote(s *Sim, side engine.Side, id *uint64, price, qty int64) {
	o, working := s.Venue.Engine.Order(*id)
	if working && o.Price == price && o.Qty*2 >= qty {
		return
	}
	if working {
		m.cancel(s, *id)
	}
	*id = m.send(s, engine.Command{Side: side, Price: price, Qty: qty, PostOnly: !s.auction()})
}

// --- Institution -----------------------------------------------------------

// institution works one large order at a time in small pieces: it waits at the
// best price behind an iceberg, and crosses the spread when it falls behind
// schedule. The steady pressure is what makes order flow predictable.
type institution struct {
	trader
	side       engine.Side
	total      int64
	done       int64
	start, end int64
	begin      int64 // position when the parent order began
	child      uint64
}

func newInstitution(t trader) agent { return &institution{trader: t} }

func (n *institution) act(s *Sim) {
	if s.auction() {
		return
	}
	pos := n.position(s)
	if n.total == 0 {
		if !n.chance(1.0 / 600) {
			return
		}
		n.side = n.pickSide(s, pos)
		n.total = lot * int64(50*math.Pow(1-n.rng.Float64(), -1/1.5)) // heavy tail
		n.total = min(n.total, 30_000)
		n.start, n.end = s.step, s.step+int64(n.between(300, 1200)*StepsPerSecond)
		n.begin = pos
	}
	if (s.step-n.start)%(3*StepsPerSecond) != 0 {
		return
	}
	n.done = abs(pos - n.begin)
	if n.child != 0 {
		n.cancel(s, n.child)
		n.child = 0
	}
	if n.done >= n.total || s.step > n.end+600*StepsPerSecond {
		n.total = 0
		return
	}
	due := int64(float64(n.total) * min(1, float64(s.step-n.start)/float64(n.end-n.start)))
	if late := due - n.done; late > 5*lot {
		n.send(s, engine.Command{Side: n.side, Type: engine.Market, Qty: min(late, 5*lot, n.total-n.done)})
		return
	}
	qty := min(10*lot, n.total-n.done)
	n.child = n.send(s, engine.Command{Side: n.side, Price: s.touch(n.side), Qty: qty, Display: min(2*lot, qty)})
}

// pickSide picks a side at random, but favours unwinding a large position.
func (n *institution) pickSide(s *Sim, pos int64) engine.Side {
	if n.rng.Float64() < math.Abs(float64(pos))/float64(s.Venue.Limit(n.id)) {
		return sideOf(float64(-pos))
	}
	return n.trader.side()
}

// --- Fast trader -----------------------------------------------------------

// fast learns the true value the moment it changes, as a firm might that watches
// a related market over a quick connection. It takes every resting order whose
// price is out of date, then lets go of the position at the best price.
type fast struct {
	trader
	edge float64 // smallest mispricing worth taking, as a fraction
}

func newFast(t trader) agent { return &fast{t, t.between(1.5e-4, 2.5e-4)} }

func (f *fast) act(s *Sim) {
	f.expire(s)
	if s.auction() {
		return
	}
	worth := s.Value()
	cheap, dear := int64(worth*(1-f.edge)), int64(math.Ceil(worth*(1+f.edge)))
	bid, ask := s.Venue.Engine.Best()
	switch pos := f.position(s); {
	case ask > 0 && ask <= cheap:
		f.send(s, engine.Command{Side: engine.Buy, TIF: engine.IOC, Qty: 10 * lot, Price: cheap})
	case bid >= dear:
		f.send(s, engine.Command{Side: engine.Sell, TIF: engine.IOC, Qty: 10 * lot, Price: dear})
	case len(f.working) > 0:
	case pos > 0:
		f.rest(s, engine.Command{Side: engine.Sell, Qty: min(5*lot, pos), Price: max(s.touch(engine.Sell), int64(math.Ceil(worth)))}, 3)
	case pos < 0:
		f.rest(s, engine.Command{Side: engine.Buy, Qty: min(5*lot, -pos), Price: min(s.touch(engine.Buy), int64(worth))}, 3)
	}
}

// --- Distressed seller -----------------------------------------------------

// seller dumps a position at market, whatever the price.
type seller struct{ trader }

func newSeller(t trader) agent { return &seller{t} }

func (x *seller) act(s *Sim) {
	c := s.Config
	if s.Second() < int64(c.CrashAt) || s.step%StepsPerSecond != 0 || s.auction() {
		return
	}
	if left := c.CrashShares + x.position(s); left > 0 {
		x.send(s, engine.Command{Side: engine.Sell, Type: engine.Market, Qty: min(left, c.CrashRate)})
	}
}

func abs(x int64) int64 {
	if x < 0 {
		return -x
	}
	return x
}
