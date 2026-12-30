package experiment

import (
	"fmt"
	"math"

	"github.com/ramcmishramail-wq/stock-exchange-simulator/algo"
	"github.com/ramcmishramail-wq/stock-exchange-simulator/chart"
	"github.com/ramcmishramail-wq/stock-exchange-simulator/engine"
	"github.com/ramcmishramail-wq/stock-exchange-simulator/internal/format"
	"github.com/ramcmishramail-wq/stock-exchange-simulator/sim"
)

const (
	kindBuyer sim.Kind = "Large buyer"

	buyFrom = 1800           // when the buying begins, in seconds
	buyDay  = buyFrom + 5400 // how much of the day is played

	usualShares  = 100_000
	usualMinutes = 20
)

// plan is a way to buy.
type plan struct {
	shares  int64
	minutes int     // 0 for as fast as possible
	patient bool    // see algo.Order
	watch   float64 // see algo.Order
}

func (p plan) String() string {
	text := fmt.Sprintf("buying %s shares ", format.Thousands(p.shares))
	switch {
	case p.shares == 0:
		return "days without a large buyer"
	case p.minutes == 0:
		return text + "as fast as possible"
	case p.watch > 0:
		return text + fmt.Sprintf("over %d minutes by waiting, with a look at the order book every %g seconds", p.minutes, p.watch)
	case p.patient:
		return text + fmt.Sprintf("over %d minutes by waiting", p.minutes)
	}
	return text + fmt.Sprintf("over %d minutes by taking", p.minutes)
}

// outcome is the first part of a day on which someone followed a plan.
type outcome struct {
	*algo.Work
	fees   float64   // that they paid, in ticks
	halts  int       // trading halts
	prices []float64 // at the end of every second
}

// play plays the first so many seconds of a day. With an empty plan the buyer is there
// but buys nothing. All plans give the same day until the buying begins.
func (p plan) play(seed, seconds int) outcome {
	cfg, _ := sim.NewConfig("normal", uint64(seed))
	cfg.Seconds = 0 // the day is not played to its end, so there is no closing auction
	out := outcome{prices: make([]float64, seconds)}
	cfg.Extra = []sim.Group{{Kind: kindBuyer, Count: 1, Limit: p.shares, New: func(t *sim.Trader) sim.Strategy {
		out.Work = algo.Order{Side: engine.Buy, Shares: p.shares, Start: buyFrom, Seconds: float64(p.minutes * 60), Patient: p.patient, Watch: p.watch}.New(t)
		return out.Work
	}}}
	s := sim.New(cfg, nil)
	for i := range out.prices {
		for range sim.StepsPerSecond {
			s.Step()
		}
		out.prices[i] = s.Mid()
	}
	out.fees = Group(sim.Metrics{Kinds: s.ByKind()}, kindBuyer).Fees * 100
	out.halts = s.Halts()
	return out
}

// purchase is what a plan did on one day, compared with the same day without it.
// Prices are in basis points.
type purchase struct {
	cost  float64   // paid above the price at the same moments without the buyer, with fees
	drift float64   // price at the same moments without the buyer, above the price when the buying began
	took  float64   // seconds until the last share
	halts float64   // trading halts that the buyer caused
	moved []float64 // how much higher the price was because of the buyer, second by second
}

func compare(with, without outcome) purchase {
	paid, fair := with.fees, 0.0
	for _, f := range with.Fills {
		paid += float64(f.Price * f.Qty)
		fair += without.prices[int(f.Time)-1] * float64(f.Qty)
	}
	p := purchase{
		cost:  (paid/fair - 1) * 1e4,
		drift: (fair/(with.Arrival*float64(with.Done)) - 1) * 1e4,
		took:  with.Fills[len(with.Fills)-1].Time - buyFrom,
		halts: float64(with.halts - without.halts),
		moved: make([]float64, len(with.prices)),
	}
	for i := range p.moved {
		p.moved[i] = (with.prices[i]/without.prices[i] - 1) * 1e4
	}
	return p
}

func cost(p purchase) float64  { return p.cost }
func drift(p purchase) float64 { return p.drift }

// moved returns a function that reads how much higher the price was in the last
// minute before some moment, counted in minutes since the buying began.
func moved(minutes int) func(purchase) float64 {
	return func(p purchase) float64 {
		end := buyFrom + 60*minutes
		return mean(p.moved[end-60 : end])
	}
}

// plays follows a plan on every day, for the first so many seconds.
func (r *report) plays(p plan, days, seconds int) ([]outcome, error) {
	r.progress(p.String())
	out := make([]outcome, days)
	return out, each(days, func(i int) error {
		out[i] = p.play(i+1, seconds)
		if done := out[i].Done; done < p.shares {
			return fmt.Errorf("%s: only %d were bought with seed %d", p, done, i+1)
		}
		return nil
	})
}

// purchases follows some plans on the same days, and compares them with those days
// without a buyer.
func (r *report) purchases(plans []plan, days, seconds int) (map[plan][]purchase, error) {
	without, err := r.plays(plan{}, days, seconds)
	if err != nil {
		return nil, err
	}
	out := map[plan][]purchase{}
	for _, p := range plans {
		with, err := r.plays(p, days, seconds)
		if err != nil {
			return nil, err
		}
		for i := range with {
			out[p] = append(out[p], compare(with[i], without[i]))
		}
	}
	return out, nil
}

func (r *report) large() error {
	speeds := []int{0, 5, usualMinutes, 60}
	sizes := []int64{30_000, usualShares, 300_000}
	var plans []plan
	for _, patient := range []bool{false, true} {
		for _, minutes := range speeds {
			if minutes > 0 || !patient {
				plans = append(plans, plan{shares: usualShares, minutes: minutes, patient: patient})
			}
		}
		for _, shares := range sizes {
			if shares != usualShares {
				plans = append(plans, plan{shares: shares, minutes: usualMinutes, patient: patient})
			}
		}
	}
	days, err := r.purchases(plans, r.seeds, buyDay)
	if err != nil {
		return err
	}
	taking := func(shares int64, minutes int) []purchase { return days[plan{shares: shares, minutes: minutes}] }
	waiting := func(shares int64, minutes int) []purchase {
		return days[plan{shares: shares, minutes: minutes, patient: true}]
	}

	fast, usual, slow := taking(usualShares, 0), taking(usualShares, usualMinutes), taking(usualShares, 60)
	// luck is the standard deviation of what the price did by itself, on average
	// over the time that the shares were bought.
	luck := func(minutes int) float64 {
		return Average(taking(usualShares, minutes), drift).Err * math.Sqrt(float64(r.seeds))
	}
	r.p("## What does it cost to buy a lot of shares?\n")
	r.p("**%s**\n", hurryVerdict(Average(fast, cost), Average(slow, cost), Difference(slow, fast, cost), luck(60)))
	volume := Average(r.runs["normal"], func(m sim.Metrics) float64 { return float64(m.Volume) }).Mean
	r.p("Someone wants to buy %s shares, about %.1f%% of a day's trading, and begins %d minutes into the day. One large order is quick, but it uses up the waiting orders and pays more and more. Small orders spread over some time let others step in.\n",
		format.Thousands(usualShares), 100*usualShares/volume, buyFrom/60)
	r.p("In a real market nobody knows exactly what such an order cost, because nobody can see the same day without it. Here each day is played twice, with the same news and the same other traders. The cost is what the buyer paid, fees included, above the price at the same moments of the day without the buyer.\n")
	r.p("| Time taken | Cost when taking (bp) | Cost when waiting (bp) | Luck (bp) |\n|---|---:|---:|---:|")
	for _, minutes := range speeds {
		label, waited := "As fast as possible", "–"
		if minutes > 0 {
			label, waited = fmt.Sprintf("%d minutes", minutes), show("%.1f", Average(waiting(usualShares, minutes), cost))
		}
		r.p("| %s | %s | %s | %.0f |", label, show("%.1f", Average(taking(usualShares, minutes), cost)), waited, luck(minutes))
	}
	r.p("\n*Taking* means paying the lowest price that a seller asks. *Waiting* means placing an order at the best price that buyers offer, and paying the seller's price only when the order falls behind its schedule. Over %d minutes, waiting saved %s bp.\n\n*Luck* is what the price does by itself in the meantime. It is how far its average over that time typically was from the price at the start, up or down, on the same days without the buyer (one standard deviation).\n",
		usualMinutes, show("%.1f", Difference(usual, waiting(usualShares, usualMinutes), cost)))
	r.p("Even the fastest order took %.0f seconds on average. It used up so many waiting orders that it set off %.1f trading halts, and had to wait for them to end.\n",
		Average(fast, func(p purchase) float64 { return p.took }).Mean, Average(fast, func(p purchase) float64 { return p.halts }).Mean)
	lines := chart.Lines{
		Title:    fmt.Sprintf("How far buying %s shares pushes the price up", format.Thousands(usualShares)),
		Subtitle: fmt.Sprintf("Price with the buyer against the same day without, in basis points, average of %d days. Minutes since the buying began.", r.seeds),
		X0:       -300, DX: 15, XTick: 900,
		XLabel: func(x float64) string { return fmt.Sprint(int(x) / 60) },
	}
	for _, minutes := range speeds[1:] {
		line := chart.Series{Name: fmt.Sprintf("Over %d minutes", minutes)}
		for from := buyFrom + int(lines.X0); from < buyDay; from += int(lines.DX) {
			y := Average(taking(usualShares, minutes), func(p purchase) float64 { return mean(p.moved[from : from+int(lines.DX)]) })
			line.Y = append(line.Y, y.Mean)
		}
		lines.Series = append(lines.Series, line)
	}
	if err := r.image("large.svg", lines.SVG(), lines.Title); err != nil {
		return err
	}
	r.p("%s\n", fadeVerdict(Average(usual, moved(usualMinutes)), Average(usual, moved(usualMinutes+60))))

	r.p("### How much more does a larger order cost?\n")
	small, big := taking(30_000, usualMinutes), taking(300_000, usualMinutes)
	verdict, real := sizeVerdict(ratio(big, small, moved(usualMinutes)))
	r.p("**%s** %s\n", verdict, real)
	r.p("| Shares bought in %d minutes | Cost when taking (bp) | Cost when waiting (bp) | Price pushed up by, when taking (bp) |\n|---:|---:|---:|---:|", usualMinutes)
	for _, shares := range sizes {
		took, waited := taking(shares, usualMinutes), waiting(shares, usualMinutes)
		r.p("| %s | %s | %s | %s |", format.Thousands(shares), show("%.1f", Average(took, cost)), show("%.1f", Average(waited, cost)), show("%.1f", Average(took, moved(usualMinutes))))
	}
	r.p("")
	return nil
}

func mean(xs []float64) float64 { return estimate(xs).Mean }

// ratio is the average of f over a divided by its average over b, for the same
// days. Its error comes from leaving out one day at a time (the jackknife).
func ratio(a, b []purchase, f func(purchase) float64) Estimate {
	n := float64(len(a))
	sumA, sumB := Average(a, f).Mean*n, Average(b, f).Mean*n
	left := make([]float64, len(a))
	for i := range a {
		left[i] = (sumA - f(a[i])) / (sumB - f(b[i]))
	}
	return Estimate{sumA / sumB, estimate(left).Err * (n - 1)}
}

// hurryVerdict compares buying at once with buying over an hour. gap is the
// difference day by day, and luck how far the price typically changes the average
// by moving by itself while the slow order trades.
func hurryVerdict(fast, slow, gap Estimate, luck float64) string {
	if direction(gap) >= 0 {
		return "Taking an hour was no cheaper than buying as fast as possible."
	}
	text := fmt.Sprintf("Taking an hour cost %.0f%% less than buying as fast as possible.", 100*(1-slow.Mean/fast.Mean))
	if luck > 2*slow.Mean {
		text += fmt.Sprintf(" But the price also moves by itself in that hour. For better or worse, that typically changed the average price by %.0f times what the slow order cost.", luck/slow.Mean)
	}
	return text
}

// fadeVerdict says how much of the move was left an hour after the buying ended.
func fadeVerdict(end, later Estimate) string {
	text := fmt.Sprintf("When the order over %d minutes ended, it had pushed the price up by %s bp. An hour later ", usualMinutes, show("%.1f", end))
	if direction(later) == 0 {
		return text + fmt.Sprintf("nothing clear was left of that (%s bp).", show("%.1f", later))
	}
	return text + fmt.Sprintf("%s bp of that was left.", show("%.1f", later))
}

// sizeVerdict compares how many times as far ten times as many shares pushed the
// price with what studies of real markets find: the square root of ten.
func sizeVerdict(times Estimate) (verdict, real string) {
	verdict = fmt.Sprintf("Ten times as many shares pushed the price %s times as far.", show("%.1f", times))
	real = "In real markets it is about three times: the push grows with the square root of the size, as [a study of every account on the Tokyo Stock Exchange](https://arxiv.org/abs/2411.13965) confirmed."
	switch direction(Estimate{times.Mean - math.Sqrt(10), times.Err}) {
	case 1:
		real += " So this market makes very large orders too expensive compared with small ones. Do not use it to guess what a real one would cost."
	case -1:
		real += " So this market makes very large orders too cheap compared with small ones. Do not use it to guess what a real one would cost."
	}
	return verdict, real
}
