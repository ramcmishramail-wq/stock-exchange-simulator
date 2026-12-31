package sim

import (
	"math"

	"github.com/ramcmishramail-wq/stock-exchange-simulator/engine"
)

const lot = 100

// --- Noise -----------------------------------------------------------------

// noise trades for reasons that have nothing to do with the price: it picks a
// side at random and either crosses the spread or waits near the best price.
type noise struct {
	*Trader
	rate float64
}

func newNoise(t *Trader) Strategy { return &noise{t, t.between(0.02, 0.08)} }

func (n *noise) Clone(t *Trader) Strategy {
	c := *n
	c.Trader = t
	return &c
}

func (n *noise) Act() {
	if !n.chance(n.rate) {
		return
	}
	// The larger its position, the more likely it is to trade back.
	side := engine.Buy
	if n.Rand.Float64() < 0.5+0.5*float64(n.Position())/float64(n.Limit()) {
		side = engine.Sell
	}
	qty := lot * (1 + int64(n.Rand.ExpFloat64()*1.5))
	if n.InAuction() {
		p := n.Mid() * (1 + n.Rand.NormFloat64()*0.003)
		n.Rest(engine.Command{Side: side, Qty: qty, Price: int64(p)}, 60+60*n.Rand.ExpFloat64())
		return
	}
	if n.Rand.Float64() < 0.4 {
		n.Send(engine.Command{Side: side, Type: engine.Market, Qty: qty})
		return
	}
	behind := int64(n.Rand.ExpFloat64()*4) - 1 // sometimes one tick better than the best
	price := away(side, n.touch(side), behind)
	n.Rest(engine.Command{Side: side, Qty: qty, Price: price}, 60*n.Rand.ExpFloat64())
}

// --- Value -----------------------------------------------------------------

// value has its own, imperfect estimate of what the share is worth. It buys
// what looks cheap, sells what looks dear, and otherwise lets go of its
// position patiently. In a jumpy market it trusts its estimate less and wants a
// better price. These traders are how news gets into the price.
type value struct {
	*Trader
	bias float64 // lasting error in this trader's estimate
	edge float64 // smallest mispricing worth trading, as a fraction
}

// riskPremium is how much extra gain a value trader wants for each tick the price
// typically moves in a second.
const riskPremium = 3

func newValue(t *Trader) Strategy {
	return &value{t, t.Rand.NormFloat64() * 6e-4, t.between(6e-4, 20e-4)}
}

func (v *value) Clone(t *Trader) Strategy {
	c := *v
	c.Trader = t
	return &c
}

func (v *value) Act() {
	if !v.chance(0.1) {
		return
	}
	worth := v.TrueValue() * (1 + v.bias + v.Rand.NormFloat64()*6e-4)
	edge := v.edge + riskPremium*v.Volatility()/v.Mid()
	if v.InAuction() {
		side := v.side()
		p := away(side, int64(worth), int64(worth*edge/2))
		v.Rest(engine.Command{Side: side, Qty: lot * (1 + v.Rand.Int64N(6)), Price: p}, 90)
		return
	}
	bid, ask := v.Best()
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
		v.Send(engine.Command{Side: side, TIF: engine.IOC, Qty: qty, Price: limit})
		return
	}
	// Nothing to take, so leave orders at prices that would be worth taking,
	// or let go of an old position at the best price.
	if len(v.working) > 2 {
		return
	}
	if pos := v.Position(); pos != 0 && v.Rand.IntN(2) == 0 {
		side := sideOf(float64(-pos))
		v.Rest(engine.Command{Side: side, Qty: min(3*lot, abs(pos)), Price: v.touch(side)}, 30)
		return
	}
	side := v.side()
	price := away(side, int64(worth), int64(worth*edge))
	v.Rest(engine.Command{Side: side, Qty: lot * (2 + v.Rand.Int64N(7)), Price: price}, v.between(60, 300))
}

// --- Momentum --------------------------------------------------------------

// momentum compares a fast and a slow average of the price, follows the
// difference, and protects each position with a stop order. When many stops sit
// at similar prices they can set each other off.
type momentum struct {
	*Trader
	fast, slow   float64 // averages
	fastK, slowK float64
	trigger      float64
	size         int64
	stopAt       float64 // distance of the stop, as a fraction
	stop         uint64
	restUntil    int64
}

func newMomentum(t *Trader) Strategy {
	seconds := t.between(15, 60)
	return &momentum{
		Trader: t, fast: StartPrice, slow: StartPrice,
		fastK: 1 / (seconds * StepsPerSecond), slowK: 1 / (seconds * t.between(4, 8) * StepsPerSecond),
		trigger: t.between(8e-4, 20e-4), size: lot * (2 + t.Rand.Int64N(7)), stopAt: t.between(0.003, 0.009),
	}
}

func (m *momentum) Clone(t *Trader) Strategy {
	c := *m
	c.Trader = t
	return &c
}

func (m *momentum) Act() {
	mid := m.Mid()
	m.fast += (mid - m.fast) * m.fastK
	m.slow += (mid - m.slow) * m.slowK
	if m.InAuction() || !m.chance(0.3) {
		return
	}
	pos := m.Position()
	if m.stop != 0 {
		if _, working := m.Order(m.stop); !working {
			m.stop = 0
			if pos == 0 { // stopped out: sit out for a while
				m.restUntil = m.sim.step + int64(m.between(120, 300)*StepsPerSecond)
			}
		}
	}
	signal := m.fast/m.slow - 1
	want := pos
	switch {
	case math.Abs(signal) > m.trigger && m.sim.step >= m.restUntil:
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
		m.Cancel(m.stop)
		m.stop = 0
	}
	m.MoveTo(want)
	if pos = m.Position(); pos != 0 {
		side := sideOf(float64(-pos))
		at := away(side.Opposite(), int64(mid), int64(mid*m.stopAt))
		m.stop = m.Send(engine.Command{Side: side, Type: engine.StopMarket, Stop: at, Qty: abs(pos)})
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
	*Trader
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

func newMaker(t *Trader) Strategy {
	every := 3 + t.Rand.Int64N(8)
	return &maker{
		Trader: t, every: every, phase: t.Rand.Int64N(every),
		width: t.between(0.8, 2), lean: t.between(12, 24), learn: t.between(2.5, 5),
		estimate: StartPrice,
		size:     lot * (2 + t.Rand.Int64N(3)),
		nerve:    t.between(0.5, 1.5),
	}
}

func (m *maker) Clone(t *Trader) Strategy {
	c := *m
	c.Trader = t
	return &c
}

func (m *maker) pull() {
	for i := range m.quotes {
		for j, id := range m.quotes[i] {
			if id != 0 {
				m.Cancel(id)
				m.quotes[i][j] = 0
			}
		}
	}
}

func (m *maker) Act() {
	if (m.sim.step+m.phase)%m.every != 0 {
		return
	}
	if p := m.sim.Config.PanicBps * m.nerve; p > 0 && math.Abs(m.sim.minuteMoveBps()) > p && !m.InAuction() {
		m.awayUntil = m.sim.step + int64(m.between(20, 60)*StepsPerSecond)
	}
	if m.sim.step < m.awayUntil {
		m.pull()
		return
	}
	limit := float64(m.Limit())
	pos := float64(m.Position())
	half := m.sim.Config.MakerWidth * (m.width + 0.8*m.Volatility())
	step := 1 + m.Volatility()/2
	if m.InAuction() { // far less certain of the price, so quote much wider
		half, step = m.Mid()*0.002, m.Mid()*0.001
	}
	m.estimate += (m.Mid()-m.estimate)*0.2 + m.sim.Config.MakerLearning*m.learn*(m.Flow()-m.seen)/1000
	m.seen = m.Flow()
	fair := m.estimate - m.lean*pos/limit
	for i, side := range [2]engine.Side{engine.Buy, engine.Sell} {
		for j := range makerLevels {
			d := half + float64(j)*step
			price := int64(math.Floor(fair - d))
			if side == engine.Sell {
				price = int64(math.Ceil(fair + d))
			}
			m.quote(side, &m.quotes[i][j], price, m.size*int64(1+j))
		}
	}
}

// quote moves one resting order to where it should be, leaving it alone, and so
// keeping its place in the queue, when the price has not changed.
func (m *maker) quote(side engine.Side, id *uint64, price, qty int64) {
	o, working := m.Order(*id)
	if working && o.Price == price && o.Qty*2 >= qty {
		return
	}
	if working {
		m.Cancel(*id)
	}
	*id = m.Send(engine.Command{Side: side, Price: price, Qty: qty, PostOnly: !m.InAuction()})
}

// --- Institution -----------------------------------------------------------

// institution works one large order at a time in small pieces: it waits at the
// best price behind an iceberg, and crosses the spread when it falls behind
// schedule. The steady pressure is what makes order flow predictable.
type institution struct {
	*Trader
	side       engine.Side
	total      int64
	done       int64
	start, end int64
	begin      int64 // position when the parent order began
	child      uint64
}

func newInstitution(t *Trader) Strategy { return &institution{Trader: t} }

func (n *institution) Clone(t *Trader) Strategy {
	c := *n
	c.Trader = t
	return &c
}

func (n *institution) Act() {
	if n.InAuction() {
		return
	}
	pos := n.Position()
	if n.total == 0 {
		if !n.chance(1.0 / 600) {
			return
		}
		n.side = n.pickSide(pos)
		n.total = lot * int64(50*math.Pow(1-n.Rand.Float64(), -1/1.5)) // heavy tail
		n.total = min(n.total, 30_000)
		n.start, n.end = n.sim.step, n.sim.step+int64(n.between(300, 1200)*StepsPerSecond)
		n.begin = pos
	}
	if (n.sim.step-n.start)%(3*StepsPerSecond) != 0 {
		return
	}
	n.done = abs(pos - n.begin)
	if n.child != 0 {
		n.Cancel(n.child)
		n.child = 0
	}
	if n.done >= n.total || n.sim.step > n.end+600*StepsPerSecond {
		n.total = 0
		return
	}
	due := int64(float64(n.total) * min(1, float64(n.sim.step-n.start)/float64(n.end-n.start)))
	if late := due - n.done; late > 5*lot {
		n.Send(engine.Command{Side: n.side, Type: engine.Market, Qty: min(late, 5*lot, n.total-n.done)})
		return
	}
	qty := min(10*lot, n.total-n.done)
	n.child = n.Send(engine.Command{Side: n.side, Price: n.touch(n.side), Qty: qty, Display: min(2*lot, qty)})
}

// pickSide picks a side at random, but favours unwinding a large position.
func (n *institution) pickSide(pos int64) engine.Side {
	if n.Rand.Float64() < math.Abs(float64(pos))/float64(n.Limit()) {
		return sideOf(float64(-pos))
	}
	return n.Trader.side()
}

// --- Fast trader -----------------------------------------------------------

// fast learns the true value the moment it changes, as a firm might that watches
// a related market over a quick connection. It takes every resting order whose
// price is out of date, then lets go of the position at the best price.
type fast struct {
	*Trader
	edge float64 // smallest mispricing worth taking, as a fraction
}

func newFast(t *Trader) Strategy { return &fast{t, t.between(1.5e-4, 2.5e-4)} }

func (f *fast) Clone(t *Trader) Strategy {
	c := *f
	c.Trader = t
	return &c
}

func (f *fast) Act() {
	if f.InAuction() {
		return
	}
	worth := f.TrueValue()
	cheap, dear := int64(worth*(1-f.edge)), int64(math.Ceil(worth*(1+f.edge)))
	bid, ask := f.Best()
	switch pos := f.Position(); {
	case ask > 0 && ask <= cheap:
		f.Send(engine.Command{Side: engine.Buy, TIF: engine.IOC, Qty: 10 * lot, Price: cheap})
	case bid >= dear:
		f.Send(engine.Command{Side: engine.Sell, TIF: engine.IOC, Qty: 10 * lot, Price: dear})
	case len(f.working) > 0:
	case pos > 0:
		f.Rest(engine.Command{Side: engine.Sell, Qty: min(5*lot, pos), Price: max(f.touch(engine.Sell), int64(math.Ceil(worth)))}, 3)
	case pos < 0:
		f.Rest(engine.Command{Side: engine.Buy, Qty: min(5*lot, -pos), Price: min(f.touch(engine.Buy), int64(worth))}, 3)
	}
}

// --- Distressed seller -----------------------------------------------------

// seller dumps a position at market, whatever the price.
type seller struct{ *Trader }

func newSeller(t *Trader) Strategy { return &seller{t} }

func (x *seller) Clone(t *Trader) Strategy { return &seller{t} }

func (x *seller) Act() {
	c := x.sim.Config
	if x.sim.Second() < int64(c.CrashAt) || x.sim.step%StepsPerSecond != 0 || x.InAuction() {
		return
	}
	if left := c.CrashShares + x.Position(); left > 0 {
		x.Send(engine.Command{Side: engine.Sell, Type: engine.Market, Qty: min(left, c.CrashRate)})
	}
}
