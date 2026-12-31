package sim

import (
	"math"
	"testing"

	"github.com/ramcmishramail-wq/stock-exchange-simulator/engine"
)

// diary is a plain record of a day: every trade, and what waits at every step. The test
// below works out all measurements from it a second time, straight from their
// definitions, and compares them with the recorder's.
type diary struct {
	trades  []diaryTrade
	steps   []diaryReading
	seconds []diaryReading // every tenth of the steps
	signs   []float64      // the direction of each order that traded at once
}

type diaryTrade struct {
	second            int
	price, qty, value float64
	sign              float64 // of the order that traded at once, 0 in an auction
	middle            float64 // between the best prices before the order, 0 if a side was empty
	taker, maker      Kind
	afterHalt         bool // the auction that ended a halt
}

type diaryReading struct {
	mid, value           float64
	auction              bool
	bid, ask, bids, asks float64
}

func write(s *Sim) *diary {
	d := &diary{}
	middle, halted := 0.0, false
	s.Venue.Listen(func(events []engine.Event) {
		sign := 0.0
		for _, e := range events {
			if e.Kind == engine.PhaseChanged {
				halted = e.Phase == engine.Auction && e.Reason == engine.PriceBand
			}
			if e.Kind != engine.Traded {
				continue
			}
			sign = map[engine.Side]float64{engine.Buy: 1, engine.Sell: -1}[e.Aggressor]
			d.trades = append(d.trades, diaryTrade{int(s.Second()), float64(e.Price), float64(e.Qty), s.Value(), sign, middle, s.KindOf(e.Owner), s.KindOf(e.MakerOwner), halted})
		}
		if sign != 0 {
			d.signs = append(d.signs, sign)
		}
		middle = 0
		if bids, asks := s.Venue.Engine.Depth(1); len(bids) > 0 && len(asks) > 0 && bids[0].Price < asks[0].Price {
			middle = float64(bids[0].Price+asks[0].Price) / 2
		}
	})
	return d
}

func (d *diary) read(s *Sim) {
	x := diaryReading{mid: s.Mid(), value: s.Value(), auction: s.auction()}
	if bids, asks := s.Venue.Engine.Depth(1); len(bids) > 0 && len(asks) > 0 {
		x.bid, x.bids, x.ask, x.asks = float64(bids[0].Price), float64(bids[0].Qty), float64(asks[0].Price), float64(asks[0].Qty)
	}
	d.steps = append(d.steps, x)
	if len(d.steps)%StepsPerSecond == 0 {
		d.seconds = append(d.seconds, x)
	}
}

// moves returns the forecasts: for each step from which the middle price stays the
// same until it moves, the reading half way.
func (d *diary) moves() [10]Forecast {
	var up, after [10][]float64
	middle := func(i int) float64 {
		if x := d.steps[i]; !x.auction && x.bid > 0 && x.ask > 0 {
			return (x.bid + x.ask) / 2
		}
		return 0
	}
	for from := 0; from < len(d.steps); {
		to := from + 1
		for to < len(d.steps) && middle(to) == middle(from) {
			to++
		}
		if to < len(d.steps) && middle(from) > 0 && middle(to) > 0 {
			half := (from + to) / 2
			x := d.steps[half]
			tenth := min(9, int(x.bids/(x.bids+x.asks)*10+1e-9))
			went := 0.0
			if middle(to) > middle(from) {
				went = 1
			}
			up[tenth] = append(up[tenth], went)
			// Step 0 is the first tenth of a second, so half is (half + 1) / 10 seconds in.
			if at := (half+1)/StepsPerSecond + 10; at < len(d.seconds) && !d.seconds[at].auction {
				after[tenth] = append(after[tenth], (d.seconds[at].mid/middle(from)-1)*1e4)
			}
		}
		from = to
	}
	var out [10]Forecast
	for i := range out {
		out[i] = Forecast{int64(len(up[i])), average(up[i]), average(after[i])}
	}
	return out
}

func average(xs []float64) float64 {
	sum := 0.0
	for _, x := range xs {
		sum += x
	}
	return sum / float64(max(1, len(xs)))
}

// link is the correlation of a series with itself some steps later. Gaps are NaN.
func link(xs []float64, steps int) float64 {
	var whole, products []float64
	for _, x := range xs {
		if !math.IsNaN(x) {
			whole = append(whole, x)
		}
	}
	middle := average(whole)
	for i, x := range whole {
		whole[i] = (x - middle) * (x - middle)
	}
	for i := range len(xs) - steps {
		if p := (xs[i] - middle) * (xs[i+steps] - middle); !math.IsNaN(p) {
			products = append(products, p)
		}
	}
	return average(products) / average(whole)
}

func TestMeasurementsFromAPlainRecord(t *testing.T) {
	for _, scenario := range []string{"normal", "fast-trader", "investors", "flash-crash", "flash-crash-blind-halt", "no-makers"} {
		t.Run(scenario, func(t *testing.T) {
			t.Parallel()
			s := New(config(t, scenario, 11, 2*hour), nil)
			r, d := Record(s), write(s)
			for s.Step() {
				r.Sample()
				d.read(s)
			}
			m := r.Metrics()

			var spreads, sizes, gaps, returns, jumps []float64
			open, high, low, fall := 0, 0.0, math.Inf(1), 0.0
			for i, x := range d.seconds {
				if i >= 10 && i%10 == 0 {
					change := math.Log(x.mid / d.seconds[i-10].mid)
					for _, y := range d.seconds[i-10 : i+1] {
						if y.auction {
							change = math.NaN()
						}
					}
					returns, jumps = append(returns, change), append(jumps, math.Abs(change))
				}
				if x.auction {
					continue
				}
				open++
				gaps = append(gaps, math.Pow(x.mid/x.value-1, 2))
				high, low = max(high, x.mid), min(low, x.mid)
				fall = max(fall, 1-x.mid/high)
				if x.bid > 0 {
					spreads, sizes = append(spreads, (x.ask-x.bid)/x.mid), append(sizes, (x.bids+x.asks)/2)
				}
			}
			var power [5]float64 // average powers of the returns
			whole := 0.0
			for _, x := range returns {
				if !math.IsNaN(x) {
					whole++
					for p := range power {
						power[p] += math.Pow(x, float64(p))
					}
				}
			}
			for p := range power {
				power[p] /= whole
			}
			mean := power[1]
			variance := power[2] - mean*mean
			fourth := power[4] - 4*mean*power[3] + 6*mean*mean*power[2] - 3*math.Pow(mean, 4)

			var paid, kept, moved, traded, worst, sold, soldFor, reopened, reopenedAt, volume float64
			for _, x := range d.trades {
				volume += x.qty
				below := (1 - x.price/x.value) * 1e4
				worst = max(worst, below)
				if x.taker == KindSeller {
					sold, soldFor = sold+x.qty, soldFor+x.qty*below
				}
				if x.afterHalt {
					reopened, reopenedAt = reopened+x.qty, reopenedAt+x.qty*below
				}
				// The reading 30 seconds after the end of this second.
				if at := x.second + 30; x.sign != 0 && x.middle > 0 && at < len(d.seconds) {
					later := d.seconds[at].mid
					paid += x.qty * x.sign * (x.price - x.middle)
					kept += x.qty * x.sign * (x.price - later)
					moved += x.qty * x.sign * (later - x.middle)
					traded += x.qty * x.middle
				}
			}
			links := func(xs []float64) float64 {
				sum := 0.0
				for lag := 1; lag <= 10; lag++ {
					sum += link(xs, lag) / 10
				}
				return sum
			}
			for _, c := range []struct {
				name      string
				got, want float64
			}{
				{"trades", float64(m.Trades), float64(len(d.trades))},
				{"volume", float64(m.Volume), volume},
				{"quoted spread", m.QuotedSpread, average(spreads) * 1e4},
				{"size at the best prices", m.TopSize, average(sizes)},
				{"time without a bid or an ask", m.OneSided, 1 - float64(len(spreads))/float64(open)},
				{"effective spread", m.EffectiveSpread, 2e4 * paid / traded},
				{"realised spread", m.RealisedSpread, 2e4 * kept / traded},
				{"price impact", m.PriceImpact, 2e4 * moved / traded},
				{"daily volatility", m.DailyVol, math.Sqrt(variance * 2250)},
				{"excess kurtosis", m.ExcessKurtosis, fourth/(variance*variance) - 3},
				{"return autocorrelation", m.ReturnACF, link(returns, 1)},
				{"autocorrelation of return size", m.AbsReturnACF, links(jumps)},
				{"autocorrelation of trade direction", m.SignACF, links(d.signs)},
				{"pricing error", m.PricingError, math.Sqrt(average(gaps)) * 1e4},
				{"worst trade", m.WorstTrade, worst},
				{"seller's discount", m.SellerCost, soldFor / max(1, sold)},
				{"discount after halts", m.ReopenError, reopenedAt / max(1, reopened)},
				{"largest fall", m.MaxDrawdown, fall},
				{"range of the day", m.DayRange, (high - low) / low},
			} {
				if math.IsNaN(c.want) || math.Abs(c.got-c.want) > 1e-6*max(1, math.Abs(c.want)) {
					t.Errorf("%s: the recorder says %v, and the plain record %v", c.name, c.got, c.want)
				}
			}
			looks := int64(0)
			for i, want := range d.moves() {
				got := m.Forecasts[i]
				looks += got.Looks
				if got.Looks != want.Looks || math.Abs(got.Up-want.Up) > 1e-9 || math.Abs(got.After-want.After) > 1e-6 {
					t.Errorf("forecast %d: the recorder says %+v, and the plain record %+v", i, got, want)
				}
			}
			if looks < 2_000 {
				t.Errorf("only %d looks at the book", looks)
			}
			if (m.SellerCost == 0) != (sold == 0) || (m.Halts > 0) != (reopened > 0) {
				t.Errorf("%d halts, but %.0f shares sold in distress and %.0f traded after halts", m.Halts, sold, reopened)
			}
		})
	}
}
