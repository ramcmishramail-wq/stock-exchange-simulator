package experiment

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"

	"github.com/ramcmishramail-wq/stock-exchange-simulator/chart"
	"github.com/ramcmishramail-wq/stock-exchange-simulator/internal/format"
	"github.com/ramcmishramail-wq/stock-exchange-simulator/sim"
)

type column struct {
	name   string
	layout string
	f      func(sim.Metrics) float64
}

var crashNames = map[string]string{
	"flash-crash-no-halt":    "No halts",
	"flash-crash":            "Halts, auction price visible",
	"flash-crash-blind-halt": "Halts, auction price hidden",
}

var crashOrder = []string{"flash-crash-no-halt", "flash-crash", "flash-crash-blind-halt"}

// Report runs every scenario and writes results.md and its charts to dir.
func Report(dir string, seeds int, progress func(string)) error {
	images := filepath.Join(dir, "images")
	if err := os.MkdirAll(images, 0o755); err != nil {
		return err
	}
	names, about := sim.Scenarios()
	runs := map[string][]sim.Metrics{}
	for _, name := range names {
		progress(name)
		ms, err := Repeat(name, seeds, sim.DaySeconds, nil)
		if err != nil {
			return err
		}
		runs[name] = ms
	}

	var b strings.Builder
	p := func(layout string, args ...any) { fmt.Fprintf(&b, layout+"\n", args...) }
	table := func(rows []string, label func(string) string, cols []column) {
		head, rule := "| |", "|---|"
		for _, c := range cols {
			head, rule = head+" "+c.name+" |", rule+"---:|"
		}
		p("%s\n%s", head, rule)
		for _, name := range rows {
			line := "| " + label(name) + " |"
			for _, c := range cols {
				e := Average(runs[name], c.f)
				line += fmt.Sprintf(" "+c.layout+" ± "+c.layout+" |", e.Mean, e.Err)
			}
			p("%s", line)
		}
		p("")
	}
	code := func(s string) string { return "`" + s + "`" }

	p("# Results\n")
	p("This page is written by `go run ./cmd/exchange report`. Do not edit it by hand.\n")
	p("Each scenario was run for %d trading days of %.2f hours, with seeds 1 to %d. Numbers are averages over the days ± one standard error. One basis point (bp) is a hundredth of a percent.\n",
		seeds, float64(sim.DaySeconds)/3600, seeds)
	p("These are results about simulated traders, not about real markets. The traders' settings were tuned by hand until the `normal` scenario looked reasonable, and the crash was sized so that it sets off the halts. Treat the comparisons between scenarios as the finding, not the levels.\n")
	p("| Scenario | What it is |\n|---|---|")
	for i, name := range names {
		p("| `%s` | %s |", name, about[i])
	}

	// --- Crash -------------------------------------------------------------
	p("\n## Do trading halts soften a crash?\n")
	worst := func(m sim.Metrics) float64 { return m.WorstTrade }
	seen := Difference(runs["flash-crash"], runs["flash-crash-no-halt"], worst)
	blind := Difference(runs["flash-crash-blind-halt"], runs["flash-crash-no-halt"], worst)
	p("%s\n", crashVerdict(seen, blind, Difference(runs["flash-crash"], runs["flash-crash-blind-halt"], worst)))
	p("Twenty minutes in, a seller dumps 200,000 shares at market, 2,000 a second. With halts on, a trade more than 2%% from the recent average price stops trading for a minute, and an auction then finds a new price. In the last row the traders cannot see the price that auction is heading for, only the last trade.\n")
	table(crashOrder, func(s string) string { return crashNames[s] }, []column{
		{"Halts per day", "%.1f", func(m sim.Metrics) float64 { return float64(m.Halts) }},
		{"Worst trade below true value (bp)", "%.0f", worst},
		{"Seller's average discount (bp)", "%.0f", func(m sim.Metrics) float64 { return m.SellerCost }},
		{"Typical pricing error, whole day (bp)", "%.1f", func(m sim.Metrics) float64 { return m.PricingError }},
	})
	p("Compared day by day with no halts, the worst trade changed by %+.0f ± %.0f bp with a visible auction price and %+.0f ± %.0f bp with a hidden one.\n",
		seen.Mean, seen.Err, blind.Mean, blind.Err)
	if err := crashChart(filepath.Join(images, "crash.svg")); err != nil {
		return err
	}
	p("![The same crash under three sets of rules](images/crash.svg)\n")
	p("Lines stop while trading is halted.\n")
	p("### Does the answer depend on how fast the seller sells?\n")
	p("The same 200,000 shares, sold at different speeds, over the first hour of %d days. The numbers are the worst trade below true value, in basis points.\n", seeds)
	head, rule := "| Shares a second |", "|---:|"
	for _, name := range crashOrder {
		head, rule = head+" "+crashNames[name]+" |", rule+"---:|"
	}
	p("%s\n%s", head, rule)
	for _, rate := range []int64{1000, 2000, 4000, 8000} {
		progress(fmt.Sprintf("crash at %d shares a second", rate))
		line := "| " + format.Thousands(rate) + " |"
		for _, name := range crashOrder {
			ms, err := Repeat(name, seeds, 3600, func(c *sim.Config) { c.CrashRate = rate })
			if err != nil {
				return err
			}
			e := Average(ms, worst)
			line += fmt.Sprintf(" %.0f ± %.0f |", e.Mean, e.Err)
		}
		p("%s", line)
	}
	p("")

	// --- Market quality ----------------------------------------------------
	calm := []string{"normal", "busy", "thin", "no-makers"}
	p("## What market makers change\n")
	p("What a taker pays, the effective spread, splits in two: the realised spread is what the other side keeps after 30 seconds, and price impact is how far the price then moves against them.\n")
	table(calm, code, []column{
		{"Quoted spread (bp)", "%.2f", func(m sim.Metrics) float64 { return m.QuotedSpread }},
		{"Effective spread (bp)", "%.2f", func(m sim.Metrics) float64 { return m.EffectiveSpread }},
		{"Realised spread (bp)", "%.2f", func(m sim.Metrics) float64 { return m.RealisedSpread }},
		{"Price impact (bp)", "%.2f", func(m sim.Metrics) float64 { return m.PriceImpact }},
		{"Pricing error (bp)", "%.1f", func(m sim.Metrics) float64 { return m.PricingError }},
	})

	// --- Profit ------------------------------------------------------------
	p("## Who makes money\n")
	p("Trading is zero-sum: every trader's profit plus the exchange's fees adds up to exactly zero, and the simulator checks this after each run.\n")
	if err := profitChart(filepath.Join(images, "profit.svg"), runs["normal"], seeds); err != nil {
		return err
	}
	p("![Average profit per day by type of trader](images/profit.svg)\n")
	cols := []column{}
	for _, k := range []sim.Kind{sim.KindMaker, sim.KindValue, sim.KindMomentum, sim.KindNoise, sim.KindInstitution} {
		cols = append(cols, column{string(k), "%.0f", Profit(k)})
	}
	table(calm, code, cols)

	// --- Stylised facts ----------------------------------------------------
	p("## Does it look like a real market?\n")
	p("Real share prices have some well-known habits. Returns here are over ten seconds.\n")
	table(calm, code, []column{
		{"Volatility per day (%)", "%.2f", func(m sim.Metrics) float64 { return m.DailyVol * 100 }},
		{"Excess kurtosis", "%.1f", func(m sim.Metrics) float64 { return m.ExcessKurtosis }},
		{"Return autocorrelation, lag 1", "%.2f", func(m sim.Metrics) float64 { return m.ReturnACF }},
		{"Autocorrelation of return size, lags 1 to 10", "%.2f", func(m sim.Metrics) float64 { return m.AbsReturnACF }},
		{"Autocorrelation of trade direction, lags 1 to 10", "%.2f", func(m sim.Metrics) float64 { return m.SignACF }},
	})
	p("Three habits show up: large moves are more common than a bell curve allows (excess kurtosis above 0), quiet and busy spells cluster, and buys tend to follow buys. One does not: returns should be close to unpredictable, but here a move tends to continue for some seconds, probably because the value traders need time to act on news and nobody in the simulation is fast enough to compete that away.\n")
	if err := dayChart(filepath.Join(images, "day.svg")); err != nil {
		return err
	}
	p("![Price and true value over one day](images/day.svg)")
	return os.WriteFile(filepath.Join(dir, "results.md"), []byte(b.String()), 0o644)
}

// crashVerdict states the finding in words, but only as strongly as the numbers
// allow: a difference counts if it is more than three standard errors from zero.
// seen and blind compare each kind of halt with no halts, and gain compares the
// two kinds of halt.
func crashVerdict(seen, blind, gain Estimate) string {
	sign := func(e Estimate) int {
		switch {
		case e.Mean < -3*e.Err:
			return -1
		case e.Mean > 3*e.Err:
			return 1
		}
		return 0
	}
	effect := map[int]string{-1: "made the crash shallower", 0: "made no clear difference", 1: "made the crash deeper"}
	text := "In this market, halts " + effect[sign(seen)] + " when traders could watch the auction price form, and " + effect[sign(blind)] + " when they could not."
	if sign(seen) < 0 && sign(blind) < 0 {
		text = "In this market, halts made the crash shallower."
		if sign(gain) < 0 {
			text += " They worked better when traders could watch the auction price form."
		}
	}
	return "**" + text + "**"
}

func clock(x float64) string { return fmt.Sprintf("%d:%02d", int(x)/60, int(x)%60) }

func crashChart(path string) error {
	const from, to = 19 * 60, 26 * 60
	l := chart.Lines{
		Title: "The same crash under three sets of rules", Subtitle: "Last trade price, seed 1. Minutes and seconds since the session began.",
		X0: from, DX: 1, XTick: 60, XLabel: clock,
	}
	for _, name := range crashOrder {
		cfg, err := sim.NewConfig(name, 1)
		if err != nil {
			return err
		}
		cfg.Seconds = to + cfg.CloseAuction + 1
		s, err := Run(cfg, nil)
		if err != nil {
			return err
		}
		ys := make([]float64, 0, to-from)
		for i := from; i < to; i++ {
			y := s.Recorder.Lasts[i] / 100
			if s.Recorder.Halted[i] {
				y = math.NaN()
			}
			ys = append(ys, y)
		}
		l.Series = append(l.Series, chart.Series{Name: crashNames[name], Y: ys})
	}
	return os.WriteFile(path, []byte(l.SVG()), 0o644)
}

func dayChart(path string) error {
	cfg, err := sim.NewConfig("normal", 1)
	if err != nil {
		return err
	}
	cfg.Seconds = sim.DaySeconds
	s, err := Run(cfg, nil)
	if err != nil {
		return err
	}
	var price, value []float64
	for i := cfg.OpenAuction; i < len(s.Recorder.Mids)-cfg.CloseAuction; i += 60 {
		price = append(price, s.Recorder.Mids[i]/100)
		value = append(value, s.Recorder.Values[i]/100)
	}
	l := chart.Lines{
		Title: "The price follows a value that only some traders can estimate", Subtitle: "One reading a minute, normal scenario, seed 1. Hours since the session began.",
		X0: float64(cfg.OpenAuction) / 60, DX: 1, XTick: 60, XLabel: clock,
		Series: []chart.Series{{Name: "Market price", Y: price}, {Name: "True value", Y: value}},
	}
	return os.WriteFile(path, []byte(l.SVG()), 0o644)
}

func profitChart(path string, ms []sim.Metrics, seeds int) error {
	b := chart.Bars{
		Title: "Average profit per day by type of trader", Subtitle: fmt.Sprintf("Normal scenario, %d days. The line across each bar is ± one standard error.", seeds),
		Label: func(v float64) string { return format.Thousands(int64(math.Round(v))) },
	}
	for _, k := range ms[0].Kinds {
		if k.Kind != sim.KindYou {
			e := Average(ms, Profit(k.Kind))
			b.Rows = append(b.Rows, chart.Bar{Name: string(k.Kind), Value: e.Mean, Err: e.Err})
		}
	}
	fees := Average(ms, func(m sim.Metrics) float64 { return m.VenueIncome })
	b.Rows = append(b.Rows, chart.Bar{Name: "The exchange (fees)", Value: fees.Mean, Err: fees.Err})
	return os.WriteFile(path, []byte(b.SVG()), 0o644)
}
