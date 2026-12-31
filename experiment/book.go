package experiment

import (
	"fmt"
	"math"

	"github.com/ramcmishramail-wq/stock-exchange-simulator/chart"
	"github.com/ramcmishramail-wq/stock-exchange-simulator/sim"
)

// share is a real share whose order book was studied by Gould and Bonart. The chance
// that its next move is up is 1 / (1 + exp(-(a + b*i))), where i is the imbalance: -1 if
// only sellers wait at the best prices and 1 if only buyers do.
type share struct {
	name string
	a, b float64
}

// From table 2 of the study.
var microsoft, google = share{"Microsoft, 2014", 0.01, 2.49}, share{"Google, 2014", 0.03, 0.54}

// up is the chance in percent when some part of the waiting shares is for buying.
func (s share) up(buying float64) float64 {
	return 100 / (1 + math.Exp(-(s.a + s.b*(2*buying-1))))
}

func (r *report) book() error {
	days := r.runs["normal"]
	up := func(i int) Estimate {
		return Average(days, func(m sim.Metrics) float64 { return 100 * m.Forecasts[i].Up })
	}
	after := func(i int) Estimate {
		return Average(days, func(m sim.Metrics) float64 { return m.Forecasts[i].After })
	}
	const last = len(sim.Metrics{}.Forecasts) - 1

	r.p("### Does the order book show where the price goes next?\n")
	r.p("**%s**\n", bookVerdict(up(last)))
	r.p("Real markets give such hints too. [Gould and Bonart](https://arxiv.org/abs/1512.03492) studied ten shares on Nasdaq in 2014. They looked at the order book once between every two moves of the middle price, and worked out how often the next move was up. The same was done here. No trader was changed for it, and none of them looks at how many shares are waiting.\n")
	here := chart.Series{Name: "This simulation"}
	real := []chart.Series{{Name: microsoft.name}, {Name: google.name}}
	for i := range last + 1 {
		here.Y = append(here.Y, up(i).Mean)
		for j, s := range []share{microsoft, google} {
			real[j].Y = append(real[j].Y, s.up((float64(i)+0.5)/10))
		}
	}
	lines := chart.Lines{
		Title:    "The waiting orders show where the price is likely to go next",
		Subtitle: "How often the next move is up, in percent, by the part of the shares waiting at the best prices that is for buying.",
		X0:       5, DX: 10, XTick: 10,
		XLabel: func(x float64) string { return fmt.Sprintf("%.0f%%", x) },
		Series: append([]chart.Series{here}, real...),
	}
	if err := r.image("book.svg", lines.SVG(), lines.Title); err != nil {
		return err
	}
	spread := Average(days, quoted.f)
	r.p("%s Microsoft's best prices were 1.3 cents apart on average, close to the smallest step of one cent. So its price mostly moves when the shares on one side run out, and the shorter queue tends to run out first. Google's were 36 cents apart, and there a new order in between can move the price as well. Here they are %.1f steps apart.\n",
		betweenVerdict(up(last), 0.95), spread.Mean)
	r.p("| Waiting shares that are for buying | Looks per day | The next move is up | The price ten seconds later (bp) |\n|---|---:|---:|---:|")
	for i := range last + 1 {
		r.p("| %d%% to %d%% | %s | %s%% | %s |", 10*i, 10*i+10,
			whole(Average(days, func(m sim.Metrics) float64 { return float64(m.Forecasts[i].Looks) }).Mean), show("%.1f", up(i)), show("%.2f", after(i)))
	}
	r.p("")
	cfg, err := sim.NewConfig("normal", 0)
	if err != nil {
		return err
	}
	r.p("%s\n", payVerdict(after(last), spread.Mean, float64(cfg.Fees.TakerPPM)/100))
	return r.hint()
}

// hint measures what it is worth to step back while mostly sellers are waiting, for
// someone who looks once in so many seconds.
func (r *report) hint() error {
	const (
		shares, minutes = 20_000, 10 // as in the race
		tries, apart    = 22, 900    // times a day, and seconds between two of them
	)
	looks := []struct {
		every float64
		name  string
	}{
		{0.1, "Ten times a second"}, {0.5, "Twice a second"}, {1, "Every second"}, {2, "Every 2 seconds"},
		{5, "Every 5 seconds"}, {10, "Every 10 seconds"}, {20, "Every 20 seconds"},
	}
	plans := []plan{{shares: shares, minutes: minutes, patient: true}} // never looks
	for _, l := range looks {
		plans = append(plans, plan{shares: shares, minutes: minutes, patient: true, watch: l.every})
	}
	const tenASecond, one = 1, 3 // the places of two of these plans
	r.progress(fmt.Sprintf("%d ways to use the hint", len(looks)))
	paid := make([][]float64, len(plans)) // by plan and day, on average
	for i := range paid {
		paid[i] = make([]float64, r.seeds)
	}
	err := each(r.seeds, func(day int) error {
		s, err := normal(uint64(day + 1))
		if err != nil {
			return err
		}
		for try := range tries {
			for s.Second() < int64(buyFrom+try*apart) {
				s.Step()
			}
			bought, err := buy(s, plans, func(plan) int { return 60 })
			if err != nil {
				return err
			}
			for i, p := range bought {
				paid[i][day] += p.cost / tries
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	itself := func(x float64) float64 { return x }
	usual := estimate(paid[0])
	saved := make([]Estimate, len(looks)) // in percent
	bars := chart.Bars{
		Title:    "How much the hint saves a buyer",
		Subtitle: fmt.Sprintf("Cost saved by stepping back while mostly sellers wait, by how often the buyer looks. %d days, ± one standard error.", r.seeds),
		Label:    func(v float64) string { return whole(v) + "%" },
	}
	for i, l := range looks {
		d := Difference(paid[0], paid[1+i], itself)
		saved[i] = Estimate{100 * d.Mean / usual.Mean, 100 * d.Err / usual.Mean}
		bars.Rows = append(bars.Rows, chart.Bar{Name: l.name, Value: saved[i].Mean, Err: saved[i].Err})
	}
	moves := Average(r.runs["normal"], func(m sim.Metrics) (n float64) {
		for _, f := range m.Forecasts {
			n += float64(f.Looks)
		}
		return n
	})

	r.p("### Can a buyer use the hint?\n")
	r.p("**%s**\n", hintVerdict(saved[0], saved[len(saved)-1]))
	r.p("Someone who wants to buy anyway does not have to trade twice to use the hint. Here a buyer wants %s shares in %d minutes, waits at the best price, and pays more only when it is late. That costs %s bp above the price on the same day without the buyer. If fewer than 30%% of the other shares at the best prices are for buying, the price is likely to fall, and the shares will soon be cheaper. So the buyer steps back until the next look. This was tried every %d minutes on %d days, always in copies of the same market.\n",
		whole(shares), minutes, show("%.2f", usual), apart/60, r.seeds)
	if err := r.image("hint.svg", bars.SVG(), bars.Title); err != nil {
		return err
	}
	r.p("The price moves every %.1f seconds on average, so the hint is soon out of date. Whoever steps back because of an old one gives up a place in the queue for nothing. %s The expert computer in [the race](#can-you-beat-the-computer) looks ten times a second.\n",
		sim.DaySeconds/moves.Mean, enoughVerdict(Difference(paid[one], paid[tenASecond], itself)))
	return nil
}

// hintVerdict compares the quickest looks with the slowest. Both are savings in percent.
func hintVerdict(quick, slow Estimate) string {
	switch direction(quick) {
	case 0:
		return "Not clearly. Stepping back while mostly sellers were waiting made no clear difference, even with ten looks a second."
	case -1:
		return fmt.Sprintf("No. Stepping back while mostly sellers were waiting cost %.0f%% more, even with ten looks a second.", -quick.Mean)
	}
	text := fmt.Sprintf("Stepping back while mostly sellers were waiting saved %.0f%% of the cost with ten looks a second", quick.Mean)
	switch direction(slow) {
	case 0:
		return "Yes, but only a quick one. " + text + ", and made no clear difference with a look every 20 seconds."
	case -1:
		return "Yes, but only a quick one. " + text + fmt.Sprintf(", and cost %.0f%% more with a look every 20 seconds.", -slow.Mean)
	}
	if direction(Estimate{quick.Mean - slow.Mean, math.Hypot(quick.Err, slow.Err)}) > 0 {
		return "Yes, above all a quick one. " + text + fmt.Sprintf(", but only %.0f%% with a look every 20 seconds.", slow.Mean)
	}
	return "Yes. " + text + fmt.Sprintf(", and %.0f%% with a look every 20 seconds.", slow.Mean)
}

// enoughVerdict says whether ten looks a second saved more than one.
func enoughVerdict(more Estimate) string {
	if direction(more) > 0 {
		return "So even ten looks a second saved clearly more than one."
	}
	return "But one look a second was enough: ten did not save clearly more."
}

func bookVerdict(up Estimate) string {
	if direction(Estimate{up.Mean - 50, up.Err}) > 0 {
		return fmt.Sprintf("Yes. When more than nine tenths of the shares waiting at the best prices were for buying, the next move was up in %.0f%% of the cases.", up.Mean)
	}
	return fmt.Sprintf("Not here. Even when more than nine tenths of the shares waiting at the best prices were for buying, the next move was up in only %.0f%% of the cases.", up.Mean)
}

// betweenVerdict places the simulation among the two real shares, when some part of the
// waiting shares is for buying.
func betweenVerdict(up Estimate, buying float64) string {
	high, low := microsoft.up(buying), google.up(buying)
	switch {
	case direction(Estimate{up.Mean - high, up.Err}) > 0:
		return "The link is even stronger here than for either real share."
	case direction(Estimate{up.Mean - low, up.Err}) < 0:
		return "The link is weaker here than for either real share."
	}
	return "The simulated share lies between the two real ones."
}

// payVerdict says whether someone could live from this. Trading at once costs the spread
// and two fees, all in basis points.
func payVerdict(after Estimate, spread, fee float64) string {
	cost := spread + 2*fee
	text := fmt.Sprintf("Buying at once and selling at once again costs %.1f bp, for the spread and two fees. ", cost)
	if direction(Estimate{after.Mean - cost, after.Err}) < 0 {
		return text + fmt.Sprintf("Even in the last row, the price was only %.1f bp higher after ten seconds. So the hint is real, but too small to pay for a trade of its own.", after.Mean)
	}
	return text + fmt.Sprintf("In the last row, the price was %.1f bp higher after ten seconds. So the hint could pay for a trade of its own.", after.Mean)
}
