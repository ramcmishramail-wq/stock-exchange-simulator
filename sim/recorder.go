package sim

import (
	"math"
	"slices"

	"github.com/ramcmishramail-wq/stock-exchange-simulator/engine"
	"github.com/ramcmishramail-wq/stock-exchange-simulator/ledger"
)

const (
	// DaySeconds is a trading day of six and a quarter hours.
	DaySeconds = 22_500
	// impactAfter is how long after a trade its price impact is measured.
	impactAfter = 30 // seconds
	// forecastAfter is how long after a look at the order book the price is read again.
	forecastAfter = 10 // seconds
	returnEvery   = 10 // seconds between prices when measuring returns
	bps           = 1e4
)

// Recorder measures a session as it runs. Create it before the first step.
type Recorder struct {
	s *Sim

	Mids   []float64 // one per second, in ticks
	Values []float64 // the true value at the same times
	Lasts  []float64 // the last trade price at the same times
	Halted []bool    // whether an auction was running

	mid     float64 // before the command now being applied
	trades  []aggression
	signs   []float64
	volume  int64
	count   int64
	made    map[Kind]int64 // shares traded passively, by kind
	taken   map[Kind]int64
	held    map[Kind]int64 // shares each kind holds together
	peak    map[Kind]int64 // the most it has held, long or short
	spread  mean
	touch   mean
	seller  mean
	reopen  mean
	halted  bool // whether the auction now running follows a halt
	worst   float64
	oneSide int64 // seconds of continuous trading without both sides
	secs    int64
	since   []look // one for every step since the middle price last moved
	looks   []look // half way between two moves
}

type aggression struct {
	second     int64
	sign       float64
	price, mid float64
	qty        float64
}

// look is what a glance at the best prices shows.
type look struct {
	second int64
	mid    float64
	tenth  int  // how much of what waits there is for buying: 0 is up to a tenth, 9 is all
	up     bool // whether the middle price then moved up
}

type mean struct{ sum, weight float64 }

func (m *mean) add(x, w float64) { m.sum += x * w; m.weight += w }

func (m mean) value() float64 {
	if m.weight == 0 {
		return 0
	}
	return m.sum / m.weight
}

// Record attaches a recorder to a market.
func Record(s *Sim) *Recorder {
	r := &Recorder{s: s, made: map[Kind]int64{}, taken: map[Kind]int64{}, held: map[Kind]int64{}, peak: map[Kind]int64{}}
	s.Venue.Listen(r.observe)
	return r
}

func (r *Recorder) observe(events []engine.Event) {
	sign := 0.0
	for i := range events {
		e := &events[i]
		if e.Kind == engine.PhaseChanged {
			r.halted = e.Reason == engine.PriceBand
		}
		if e.Kind != engine.Traded {
			continue
		}
		r.volume += e.Qty
		r.count++
		discount := (1 - float64(e.Price)/r.s.Value()) * bps
		r.worst = max(r.worst, discount)
		if r.s.KindOf(e.Owner) == KindSeller {
			r.seller.add(discount, float64(e.Qty))
		}
		if r.halted {
			r.reopen.add(discount, float64(e.Qty))
		}
		bought := e.Qty
		if e.Side == engine.Sell {
			bought = -bought
		}
		r.held[r.s.KindOf(e.Owner)] += bought
		r.held[r.s.KindOf(e.MakerOwner)] -= bought
		if e.Aggressor == engine.None {
			continue
		}
		sign = 1
		if e.Aggressor == engine.Sell {
			sign = -1
		}
		r.made[r.s.KindOf(e.MakerOwner)] += e.Qty
		r.taken[r.s.KindOf(e.Owner)] += e.Qty
		if r.mid > 0 {
			r.trades = append(r.trades, aggression{r.s.Second(), sign, float64(e.Price), r.mid, float64(e.Qty)})
		}
	}
	if sign != 0 {
		r.signs = append(r.signs, sign)
	}
	r.mid = 0
	if bid, ask := r.s.Venue.Engine.Best(); bid > 0 && ask > bid {
		r.mid = float64(bid+ask) / 2
	}
}

// Sample takes the readings that do not come from events. Call it after every step.
func (r *Recorder) Sample() {
	r.watch()
	if r.s.Steps()%StepsPerSecond != 0 {
		return
	}
	auction := r.s.auction()
	r.Mids = append(r.Mids, r.s.Mid())
	r.Values = append(r.Values, r.s.Value())
	r.Lasts = append(r.Lasts, float64(r.s.Mark()))
	r.Halted = append(r.Halted, auction)
	for kind, shares := range r.held {
		r.peak[kind] = max(r.peak[kind], abs(shares))
	}
	if auction {
		return
	}
	r.secs++
	bids, asks := r.s.Venue.Engine.Depth(1)
	if len(bids) == 0 || len(asks) == 0 {
		r.oneSide++
		return
	}
	r.spread.add(float64(asks[0].Price-bids[0].Price)/r.s.Mid()*bps, 1)
	r.touch.add(float64(asks[0].Qty+bids[0].Qty)/2, 1)
}

// watch looks at the best prices, and keeps one look between every two moves of the
// middle price.
func (r *Recorder) watch() {
	bids, asks := r.s.Venue.Engine.Depth(1)
	if r.s.auction() || len(bids) == 0 || len(asks) == 0 {
		r.since = r.since[:0]
		return
	}
	bid, ask := bids[0], asks[0]
	now := look{second: r.s.Second(), mid: float64(bid.Price+ask.Price) / 2, tenth: int(min(9, 10*bid.Qty/(bid.Qty+ask.Qty)))}
	if n := len(r.since); n > 0 && r.since[0].mid != now.mid {
		half := r.since[n/2]
		half.up = now.mid > half.mid
		r.looks = append(r.looks, half)
		r.since = r.since[:0]
	}
	r.since = append(r.since, now)
}

// Metrics summarises a session. Spreads and errors are in basis points.
type Metrics struct {
	Trades int64 `json:"trades"`
	Volume int64 `json:"volume"`
	Halts  int   `json:"halts"`

	QuotedSpread float64 `json:"quoted_spread_bps"` // time-weighted
	TopSize      float64 `json:"top_size"`          // average shares at the best prices
	OneSided     float64 `json:"one_sided"`         // share of time without both a bid and an ask

	// What takers pay to trade splits into what makers keep and what the
	// price then moves against the makers: effective = realised + impact.
	EffectiveSpread float64 `json:"effective_spread_bps"`
	RealisedSpread  float64 `json:"realised_spread_bps"`
	PriceImpact     float64 `json:"price_impact_bps"`

	DailyVol       float64 `json:"daily_vol"` // fraction
	DayRange       float64 `json:"day_range"` // how far the highest price was above the lowest, as a fraction
	ExcessKurtosis float64 `json:"excess_kurtosis"`
	ReturnACF      float64 `json:"return_acf"`     // lag 1
	AbsReturnACF   float64 `json:"abs_return_acf"` // average of lags 1 to 10
	SignACF        float64 `json:"sign_acf"`       // average of lags 1 to 10

	PricingError float64 `json:"pricing_error_bps"` // typical gap between price and true value
	WorstTrade   float64 `json:"worst_trade_bps"`   // furthest any trade was below the true value
	SellerCost   float64 `json:"seller_cost_bps"`   // average discount the distressed seller accepted
	ReopenError  float64 `json:"reopen_error_bps"`  // how far below the true value halts ended, on average
	MaxDrawdown  float64 `json:"max_drawdown"`      // fraction

	// Forecasts says what the order book shows about the next move of the middle price.
	// The first is for looks at which up to a tenth of the shares waiting at the best
	// prices were for buying, and the last for those at which nearly all were.
	Forecasts [10]Forecast `json:"forecasts"`

	Kinds       []KindMetrics `json:"kinds"`
	VenueIncome float64       `json:"venue_income"`
}

// Forecast sums up some looks at the order book. There is one look between every two
// moves of the middle price, half way.
type Forecast struct {
	Looks int64   `json:"looks"`
	Up    float64 `json:"up"`        // share of the next moves that were up
	After float64 `json:"after_bps"` // how much higher the price was ten seconds later, on average
}

// KindMetrics is one group of traders. Money is in currency units, where one
// unit is 100 ticks.
type KindMetrics struct {
	Kind     Kind    `json:"kind"`
	Traders  int     `json:"traders"`
	Position int64   `json:"position"`
	Profit   float64 `json:"profit"`
	Fees     float64 `json:"fees"`
	Volume   int64   `json:"volume"`

	// Only from a Recorder.
	Passive float64 `json:"passive,omitempty"` // share of volume traded by resting orders
	Peak    int64   `json:"peak,omitempty"`    // the largest position the group held together, long or short
}

// Metrics computes the summary. The final price values open positions.
func (r *Recorder) Metrics() Metrics {
	m := Metrics{
		Trades: r.count, Volume: r.volume, Halts: r.s.Halts(),
		QuotedSpread: r.spread.value(), TopSize: r.touch.value(),
		WorstTrade: r.worst, SellerCost: r.seller.value(), ReopenError: r.reopen.value(),
		VenueIncome: r.s.Venue.Ledger.VenueIncome().Ticks() / 100,
	}
	if r.secs > 0 {
		m.OneSided = float64(r.oneSide) / float64(r.secs)
	}
	var eff, realised, impact mean
	for _, t := range r.trades {
		if t.second+impactAfter >= int64(len(r.Mids)) {
			break
		}
		later := r.Mids[t.second+impactAfter]
		w := t.qty * t.mid
		eff.add(2*t.sign*(t.price-t.mid)/t.mid*bps, w)
		realised.add(2*t.sign*(t.price-later)/t.mid*bps, w)
		impact.add(2*t.sign*(later-t.mid)/t.mid*bps, w)
	}
	m.EffectiveSpread, m.RealisedSpread, m.PriceImpact = eff.value(), realised.value(), impact.value()

	returns := r.returns()
	sd, kurt := moments(returns)
	m.DailyVol = sd * math.Sqrt(DaySeconds/returnEvery)
	m.ExcessKurtosis = kurt
	m.ReturnACF = autocorrelation(returns, 1)
	size := make([]float64, len(returns))
	for i, x := range returns {
		size[i] = math.Abs(x)
	}
	m.AbsReturnACF = autocorrelation(size, 10)
	m.SignACF = autocorrelation(r.signs, 10)

	var up, after [10]mean
	for _, x := range r.looks {
		if x.up {
			up[x.tenth].add(1, 1)
		} else {
			up[x.tenth].add(0, 1)
		}
		if at := x.second + forecastAfter; at < int64(len(r.Mids)) && !r.Halted[at] {
			after[x.tenth].add((r.Mids[at]/x.mid-1)*bps, 1)
		}
	}
	for i := range m.Forecasts {
		m.Forecasts[i] = Forecast{int64(up[i].weight), up[i].value(), after[i].value()}
	}

	var gap mean
	peak, low := 0.0, math.Inf(1)
	for i, mid := range r.Mids {
		if r.Halted[i] {
			continue
		}
		d := (mid/r.Values[i] - 1) * bps
		gap.add(d*d, 1)
		peak, low = max(peak, mid), min(low, mid)
		m.MaxDrawdown = max(m.MaxDrawdown, 1-mid/peak)
		m.DayRange = peak/low - 1
	}
	m.PricingError = math.Sqrt(gap.value())
	m.Kinds = r.s.ByKind()
	for i := range m.Kinds {
		k := &m.Kinds[i]
		k.Peak = r.peak[k.Kind]
		if both := r.made[k.Kind] + r.taken[k.Kind]; both > 0 {
			k.Passive = float64(r.made[k.Kind]) / float64(both)
		}
	}
	return m
}

// ByKind adds up the accounts of each kind of trader.
func (s *Sim) ByKind() []KindMetrics {
	mark := s.Mark()
	sums := map[Kind]*KindMetrics{}
	profit, fees := map[Kind]ledger.Money{}, map[Kind]ledger.Money{} // added as whole numbers, so order cannot matter
	for owner, kind := range s.kinds {
		k := sums[kind]
		if k == nil {
			k = &KindMetrics{Kind: kind}
			sums[kind] = k
		}
		a := s.Venue.Ledger.Account(owner)
		if kind == KindInvestor {
			k.Traders += people
		} else {
			k.Traders++
		}
		k.Volume += a.Volume
		k.Position += a.Position
		profit[kind] += a.Equity(mark)
		fees[kind] += a.FeesPaid
	}
	kinds := slices.Clone(Kinds)
	for _, g := range s.Config.Extra {
		if !slices.Contains(kinds, g.Kind) {
			kinds = append(kinds, g.Kind)
		}
	}
	var out []KindMetrics
	for _, kind := range kinds {
		if k := sums[kind]; k != nil {
			k.Profit, k.Fees = profit[kind].Ticks()/100, fees[kind].Ticks()/100
			out = append(out, *k)
		}
	}
	return out
}

// Mark is the price used to value positions: the last trade, which after the
// close is the closing auction.
func (s *Sim) Mark() int64 {
	if last := s.Venue.Engine.Last(); last > 0 {
		return last
	}
	return StartPrice
}

// returns gives log returns between readings, leaving a gap (NaN) wherever an
// auction ran.
func (r *Recorder) returns() []float64 {
	var out []float64
	for i := returnEvery; i < len(r.Mids); i += returnEvery {
		x := math.Log(r.Mids[i] / r.Mids[i-returnEvery])
		for j := i - returnEvery; j <= i; j++ {
			if r.Halted[j] {
				x = math.NaN()
			}
		}
		out = append(out, x)
	}
	return out
}

// moments returns the standard deviation and excess kurtosis, skipping gaps.
func moments(xs []float64) (sd, excess float64) {
	var m mean
	for _, x := range xs {
		if !math.IsNaN(x) {
			m.add(x, 1)
		}
	}
	var m2, m4 mean
	for _, x := range xs {
		if !math.IsNaN(x) {
			d := x - m.value()
			m2.add(d*d, 1)
			m4.add(d*d*d*d, 1)
		}
	}
	if m2.value() == 0 {
		return 0, 0
	}
	return math.Sqrt(m2.value()), m4.value()/(m2.value()*m2.value()) - 3
}

// autocorrelation averages the correlation of xs with itself 1 step later, 2 steps
// later and so on. It skips pairs with a gap.
func autocorrelation(xs []float64, steps int) float64 {
	var m, v mean
	for _, x := range xs {
		if !math.IsNaN(x) {
			m.add(x, 1)
		}
	}
	for _, x := range xs {
		if !math.IsNaN(x) {
			v.add((x-m.value())*(x-m.value()), 1)
		}
	}
	if v.value() == 0 {
		return 0
	}
	var total mean
	for lag := 1; lag <= steps; lag++ {
		var c mean
		for i := lag; i < len(xs); i++ {
			if p := (xs[i] - m.value()) * (xs[i-lag] - m.value()); !math.IsNaN(p) {
				c.add(p, 1)
			}
		}
		total.add(c.value()/v.value(), 1)
	}
	return total.value()
}
