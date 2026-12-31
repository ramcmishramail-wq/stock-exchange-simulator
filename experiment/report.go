package experiment

import (
	"cmp"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/ramcmishramail-wq/stock-exchange-simulator/chart"
	"github.com/ramcmishramail-wq/stock-exchange-simulator/internal/format"
	"github.com/ramcmishramail-wq/stock-exchange-simulator/sim"
)

// report builds results.md section by section.
type report struct {
	strings.Builder
	images   string
	seeds    int
	progress func(string)
	runs     map[string][]sim.Metrics // whole days of each scenario
}

// Report runs every scenario and writes results.md and its charts to dir.
func Report(dir string, seeds int, progress func(string)) error {
	r := &report{images: filepath.Join(dir, "images"), seeds: seeds, progress: progress, runs: map[string][]sim.Metrics{}}
	if err := os.MkdirAll(r.images, 0o755); err != nil {
		return err
	}
	names, about := sim.Scenarios()
	for _, name := range names {
		ms, err := r.repeat(name, name, sim.DaySeconds, nil)
		if err != nil {
			return err
		}
		r.runs[name] = ms
	}

	r.p("# Results\n")
	r.p("This page is written by `go run ./cmd/exchange report`. Do not edit it by hand.\n")
	r.p("Each scenario was run for %d trading days of %.2f hours, with seeds 1 to %d. Numbers are averages over the days ± one standard error. One basis point (bp) is a hundredth of a percent.\n",
		seeds, float64(sim.DaySeconds)/3600, seeds)
	r.p("These are results about simulated traders, not about real markets. The traders' settings were tuned by hand until the `normal` scenario looked reasonable, and the crash was sized so that it sets off the halts. Treat the comparisons between scenarios as the finding, not the levels.\n")
	r.p("| Scenario | What it is |\n|---|---|")
	for i, name := range names {
		r.p("| `%s` | %s |", name, about[i])
	}
	r.p("")
	for _, section := range []func() error{r.crash, r.large, r.race, r.makers, r.profits, r.habits, r.fast} {
		if err := section(); err != nil {
			return err
		}
	}
	return os.WriteFile(filepath.Join(dir, "results.md"), []byte(strings.TrimRight(r.String(), "\n")+"\n"), 0o644)
}

// p writes one line.
func (r *report) p(layout string, args ...any) { fmt.Fprintf(r, layout+"\n", args...) }

func (r *report) repeat(label, scenario string, seconds int, change func(*sim.Config)) ([]sim.Metrics, error) {
	r.progress(label)
	return Repeat(scenario, 0, r.seeds, seconds, change)
}

func (r *report) image(name, svg, alt string) error {
	r.p("![%s](images/%s)\n", alt, name)
	return os.WriteFile(filepath.Join(r.images, name), []byte(svg), 0o644)
}

type row struct {
	label string
	days  []sim.Metrics
}

type column struct {
	name   string
	layout string
	f      func(sim.Metrics) float64
}

// table writes one row for each set of days and one column for each number.
func (r *report) table(rows []row, cols []column) {
	head, rule := "| |", "|---|"
	for _, c := range cols {
		head, rule = head+" "+c.name+" |", rule+"---:|"
	}
	r.p("%s\n%s", head, rule)
	for _, row := range rows {
		line := "| " + row.label + " |"
		for _, c := range cols {
			line += " " + show(c.layout, Average(row.days, c.f)) + " |"
		}
		r.p("%s", line)
	}
	r.p("")
}

// show writes an estimate with its error. Whole numbers get separators.
func show(layout string, e Estimate) string {
	if layout == "%.0f" {
		return whole(e.Mean) + " ± " + whole(e.Err)
	}
	return fmt.Sprintf(layout+" ± "+layout, e.Mean, e.Err)
}

func whole(x float64) string { return format.Thousands(int64(math.Round(x))) }

// scenarios returns a row for each named scenario.
func (r *report) scenarios(names ...string) []row {
	rows := make([]row, len(names))
	for i, name := range names {
		rows[i] = row{"`" + name + "`", r.runs[name]}
	}
	return rows
}

// Numbers that several tables show.
var (
	quoted    = column{"Quoted spread (bp)", "%.2f", func(m sim.Metrics) float64 { return m.QuotedSpread }}
	effective = column{"Effective spread (bp)", "%.2f", func(m sim.Metrics) float64 { return m.EffectiveSpread }}
	accuracy  = column{"Pricing error (bp)", "%.1f", func(m sim.Metrics) float64 { return m.PricingError }}
	kurtosis  = column{"Excess kurtosis", "%.1f", func(m sim.Metrics) float64 { return m.ExcessKurtosis }}
	returns   = column{"Return autocorrelation, lag 1", "%.2f", func(m sim.Metrics) float64 { return m.ReturnACF }}
	worst     = func(m sim.Metrics) float64 { return m.WorstTrade }
)

// direction is the sign of an estimate that is more than three standard errors from
// zero, and 0 for one that is not. The text only claims what has a direction.
func direction(e Estimate) int {
	switch {
	case e.Mean < -3*e.Err:
		return -1
	case e.Mean > 3*e.Err:
		return 1
	}
	return 0
}

// --- Halts -----------------------------------------------------------------

var crashRules = []struct{ scenario, label string }{
	{"flash-crash-no-halt", "No halts"},
	{"flash-crash", "Halts, auction price visible"},
	{"flash-crash-blind-halt", "Halts, auction price hidden"},
}

func (r *report) crash() error {
	seen := Difference(r.runs["flash-crash"], r.runs["flash-crash-no-halt"], worst)
	blind := Difference(r.runs["flash-crash-blind-halt"], r.runs["flash-crash-no-halt"], worst)
	reopen := func(scenario string) Estimate {
		return Average(r.runs[scenario], func(m sim.Metrics) float64 { return m.ReopenError })
	}
	r.p("## Do trading halts soften a crash?\n")
	r.p("**%s**\n", crashVerdict(seen, blind, Difference(r.runs["flash-crash"], r.runs["flash-crash-blind-halt"], worst)))
	r.p("At a random moment from 20 to 30 minutes in, a seller dumps 200,000 shares at market, 2,000 a second. With halts on, a trade more than 2%% from the recent average price stops trading for a minute, and an auction then finds a new price. In the last row the traders cannot see the price that auction is heading for, only the last trade.\n")
	var rows []row
	for _, c := range crashRules {
		rows = append(rows, row{c.label, r.runs[c.scenario]})
	}
	r.table(rows, []column{
		{"Halts per day", "%.1f", halts},
		{"Worst trade below true value (bp)", "%.0f", worst},
		{"Seller's average discount (bp)", "%.0f", func(m sim.Metrics) float64 { return m.SellerCost }},
		{"Typical pricing error, whole day (bp)", "%.1f", accuracy.f},
	})
	r.p("Compared day by day with no halts, the worst trade changed by %+.0f ± %.0f bp with a visible auction price and %+.0f ± %.0f bp with a hidden one.\n",
		seen.Mean, seen.Err, blind.Mean, blind.Err)
	r.p("Halts ended %s bp below the true value on average when traders could see the auction price, and %s bp below it when they could not. Without that price, everyone but the value traders has only the last trade to go by, and that was made in the crash.\n",
		show("%.0f", reopen("flash-crash")), show("%.0f", reopen("flash-crash-blind-halt")))
	svg, err := crashChart()
	if err != nil {
		return err
	}
	if err := r.image("crash.svg", svg, "The same crash under three sets of rules"); err != nil {
		return err
	}
	r.p("Lines stop while trading is halted.\n")
	return r.crashLimits()
}

// crashLimits asks whether the answer about halts still holds in other crashes.
func (r *report) crashLimits() error {
	r.p("### Does the answer depend on how fast the seller sells?\n")
	r.p("The same 200,000 shares, sold at different speeds, over the first hour of %d days. The numbers are the worst trade below true value, in basis points.\n", r.seeds)
	var speeds []variant
	for _, rate := range []int64{1000, 2000, 4000, 8000} {
		label := format.Thousands(rate)
		speeds = append(speeds, variant{label, label + " shares a second", func(c *sim.Config) { c.CrashRate = rate }})
	}
	table, _, err := r.crashGrid("Shares a second", speeds)
	if err != nil {
		return err
	}
	r.p("%s", table)

	r.p("### Does it depend on how many shares are sold?\n")
	r.p("The same crash with fewer or more shares, still 2,000 a second.\n")
	var amounts []variant
	for _, shares := range []int64{100_000, 200_000, 400_000, 800_000} {
		label := format.Thousands(shares)
		amounts = append(amounts, variant{label, label + " shares sold", func(c *sim.Config) { c.CrashShares = shares }})
	}
	table, usual, err := r.crashGrid("Shares sold", amounts)
	if err != nil {
		return err
	}
	r.p("**%s**\n", amountVerdict(amounts, usual))
	r.p("%s", table)
	r.p("The 24 value traders may hold 20,000 shares each, so 480,000 between them. When more than that is sold, nobody is left who would buy because the price is low, and it falls on with halts or without.\n")

	r.p("### Does it depend on when market makers step away?\n")
	r.p("A market maker stops quoting for 20 to 60 seconds when the price has moved too far within a minute. For the average maker that is usually 2%%. Here they step away sooner, later, or never.\n")
	steps := []variant{
		{"1%", "makers step away at 1%", func(c *sim.Config) { c.PanicBps = 100 }},
		{"2% (usual)", "makers step away at 2%", func(c *sim.Config) { c.PanicBps = 200 }},
		{"4%", "makers step away at 4%", func(c *sim.Config) { c.PanicBps = 400 }},
		{"Never", "makers never step away", func(c *sim.Config) { c.PanicBps = 0 }},
	}
	table, grid, err := r.crashGrid("Makers step away after a move of", steps)
	if err != nil {
		return err
	}
	r.p("**%s**\n", stayVerdict(grid))
	r.p("%s", table)
	held := func(days []sim.Metrics) string {
		return whole(Average(days, func(m sim.Metrics) float64 { return float64(Group(m, sim.KindMaker).Peak) }).Mean)
	}
	r.p("Makers who stay buy from the seller until they may not hold any more. Then they undercut each other to pass the shares on, and the price falls with them. In an average crash without halts, the four of them together held up to %s shares if they never stepped away, and up to %s if they stepped away as usual. Their limit is 48,000.\n",
		held(grid[3][0]), held(grid[1][0]))

	r.p("### What if nobody knows what the share is worth?\n")
	r.p("Value traders know roughly what the share is worth, so they can tell when it is cheap. In a real market nobody can be sure of that. The `investors` scenario has 20,000 investors in their place, who each wait for a price of their own. [A later part](#why-is-it-only-three-times-in-real-markets) explains them. This is the same crash among them, and one with five times as many shares in the same time.\n")
	amounts = nil
	for _, shares := range []int64{200_000, 1_000_000} {
		label := format.Thousands(shares)
		amounts = append(amounts, variant{label, label + " shares sold among investors", func(c *sim.Config) {
			c.Values, c.Investors = 0, 20
			c.CrashShares, c.CrashRate = shares, shares/100
		}})
	}
	table, grid, err = r.crashGrid("Shares sold in 100 seconds", amounts)
	if err != nil {
		return err
	}
	r.p("**%s**\n", strangersVerdict(grid, usual[1][0]))
	r.p("%s", table)
	r.p("Between them they have far more shares in mind than value traders may hold. So the price does not have to fall far before enough of them buy.\n")
	return nil
}

func halts(m sim.Metrics) float64 { return float64(m.Halts) }

// variant is one change to a scenario.
type variant struct {
	label    string // in the table
	progress string
	change   func(*sim.Config)
}

// crashGrid plays the first hour of every crash under each rule and each variant.
// It returns a table of the worst trades, and the days by variant and rule.
func (r *report) crashGrid(corner string, variants []variant) (table string, grid [][][]sim.Metrics, err error) {
	head, rule := "| "+corner+" |", "|---:|"
	for _, c := range crashRules {
		head, rule = head+" "+c.label+" |", rule+"---:|"
	}
	table = head + "\n" + rule + "\n"
	for _, v := range variants {
		line := "| " + v.label + " |"
		var row [][]sim.Metrics
		for _, c := range crashRules {
			ms, err := r.repeat(c.scenario+", "+v.progress, c.scenario, 3600, v.change)
			if err != nil {
				return "", nil, err
			}
			row = append(row, ms)
			line += " " + show("%.0f", Average(ms, worst)) + " |"
		}
		grid = append(grid, row)
		table += line + "\n"
	}
	return table, grid, nil
}

// amountVerdict says for how many shares halts with a visible auction price helped.
// grid is by variant and rule.
func amountVerdict(amounts []variant, grid [][][]sim.Metrics) string {
	var shallower, deeper []string
	for i, row := range grid {
		switch direction(Difference(row[1], row[0], worst)) {
		case -1:
			shallower = append(shallower, amounts[i].label)
		case 1:
			deeper = append(deeper, amounts[i].label)
		}
	}
	if len(shallower) == 0 {
		return "Halts with a visible auction price never made the crash clearly shallower."
	}
	text := "Halts with a visible auction price made the crash shallower with " + and(shallower) + " shares"
	if len(deeper) > 0 {
		text += ", and deeper with " + and(deeper)
	}
	return text + "."
}

// and joins some names.
func and(names []string) string {
	last := len(names) - 1
	if last == 0 {
		return names[0]
	}
	return strings.Join(names[:last], ", ") + " and " + names[last]
}

// strangersVerdict says how deep a crash among investors was, and what halts did to it.
// grid is by the number of shares and rule, and usual are the same days with value
// traders, no halts, and the first of these numbers.
func strangersVerdict(grid [][][]sim.Metrics, usual []sim.Metrics) string {
	text := "Among investors, the crash was no shallower."
	if direction(Difference(grid[0][0], usual, worst)) < 0 {
		text = fmt.Sprintf("Among investors, the crash was much shallower: without halts, the worst trade was %.0f bp below the true value, instead of %.0f bp.", Average(grid[0][0], worst).Mean, Average(usual, worst).Mean)
	}
	changed, stopped := false, 0.0
	for _, row := range grid {
		changed = changed || direction(Difference(row[1], row[0], worst)) != 0 || direction(Difference(row[2], row[0], worst)) != 0
		stopped = Average(row[1], halts).Mean
	}
	switch {
	case changed:
		return text + " Halts made a difference here too."
	case stopped < 0.5:
		return text + fmt.Sprintf(" It hardly ever set off a halt, even with five times as many shares (%.1f a day), so these made no clear difference.", stopped)
	}
	return text + " Halts made no clear difference."
}

// stayVerdict says how often each kind of halt helped, and what makers did to a
// crash without halts. grid is by variant and rule, with the last to leave last.
func stayVerdict(grid [][][]sim.Metrics) string {
	count := func(rule int) (shallower, deeper int) {
		for _, row := range grid {
			switch direction(Difference(row[rule], row[0], worst)) {
			case -1:
				shallower++
			case 1:
				deeper++
			}
		}
		return shallower, deeper
	}
	seen, _ := count(1)
	text := fmt.Sprintf("Halts with a visible auction price made the crash shallower in %d of %d cases.", seen, len(grid))
	if seen == len(grid) {
		text = "Halts with a visible auction price always made the crash shallower."
	}
	blind, worse := count(2)
	text += fmt.Sprintf(" With a hidden price they did so in %d of %d cases, and made it deeper in %d.", blind, len(grid), worse)
	if direction(Difference(grid[len(grid)-1][0], grid[0][0], worst)) > 0 {
		text += " Without halts, the crash was deeper when the makers stayed."
	}
	return text
}

// crashVerdict states the finding in words. seen and blind compare each kind of
// halt with no halts, and gain compares the two kinds of halt.
func crashVerdict(seen, blind, gain Estimate) string {
	effect := map[int]string{-1: "made the crash shallower", 0: "made no clear difference", 1: "made the crash deeper"}
	if direction(seen) < 0 && direction(blind) < 0 {
		text := "In this market, halts made the crash shallower."
		if direction(gain) < 0 {
			text += " They worked better when traders could watch the auction price form."
		}
		return text
	}
	return "In this market, halts " + effect[direction(seen)] + " when traders could watch the auction price form, and " + effect[direction(blind)] + " when they could not."
}

// --- Market makers -----------------------------------------------------------

var calm = []string{"normal", "busy", "thin", "no-makers"}

func (r *report) makers() error {
	r.p("## What market makers change\n")
	r.p("What a taker pays, the effective spread, splits in two: the realised spread is what the other side keeps after 30 seconds, and price impact is how far the price then moves against them.\n")
	r.table(r.scenarios(calm...), []column{
		quoted, effective,
		{"Realised spread (bp)", "%.2f", func(m sim.Metrics) float64 { return m.RealisedSpread }},
		{"Price impact (bp)", "%.2f", func(m sim.Metrics) float64 { return m.PriceImpact }},
		accuracy,
	})

	r.p("### Should they listen to their customers?\n")
	times := []float64{0, 0.5, 1, 2, 4, 8}
	var rows []row
	bars := chart.Bars{
		Title:    "Market makers must react to their customers, but not too much",
		Subtitle: fmt.Sprintf("Profit per day of the four market makers together, by how strongly they react to trades. %d days, ± one standard error.", r.seeds),
		Label:    whole,
	}
	for _, x := range times {
		label, days := strengthName(x), r.runs["normal"]
		if x != 1 {
			var err error
			days, err = r.repeat(fmt.Sprintf("market makers who react %g times as strongly", x), "normal", sim.DaySeconds, func(c *sim.Config) { c.MakerLearning = x })
			if err != nil {
				return err
			}
		}
		rows = append(rows, row{label, days})
		e := Average(days, Profit(sim.KindMaker))
		bars.Rows = append(bars.Rows, chart.Bar{Name: label, Value: e.Mean, Err: e.Err})
	}
	r.p("Some customers know more than a market maker does. So whenever someone buys, the makers raise their prices a little in case the buyer knows something, and whenever someone sells they lower them. Here the makers in the `normal` scenario react more or less strongly than usual.\n")
	r.p("**%s**\n", learningVerdict(times, bars.Rows))
	if err := r.image("learning.svg", bars.SVG(), bars.Title); err != nil {
		return err
	}
	r.table(rows, []column{{"Makers' profit per day", "%.0f", Profit(sim.KindMaker)}, quoted, accuracy, kurtosis})
	r.p("Makers who overreact move the price at every trade, whoever made it. The rising kurtosis shows the result: calm most of the time, with sudden jumps.\n")
	return nil
}

func strengthName(times float64) string {
	switch times {
	case 0:
		return "No reaction"
	case 0.5:
		return "Half as strong"
	case 1:
		return "Usual"
	}
	return fmt.Sprintf("%g times as strong", times)
}

// learningVerdict says how strong a reaction paid best. profit has one entry for
// each strength, weakest first.
func learningVerdict(times []float64, profit []chart.Bar) string {
	best := 0
	for i, b := range profit {
		if b.Value > profit[best].Value {
			best = i
		}
	}
	how := "as strongly as usual"
	switch x := times[best]; {
	case x == 0:
		how = "not at all"
	case x == 0.5:
		how = "half as strongly as usual"
	case x != 1:
		how = fmt.Sprintf("%g times as strongly as usual", x)
	}
	text := "Makers earned most when they reacted " + how + "."
	first, last := profit[0], profit[len(profit)-1]
	if direction(Estimate{first.Value, first.Err}) < 0 {
		text += " When they did not react at all, they lost money."
	}
	if gap := (Estimate{last.Value - profit[best].Value, math.Hypot(last.Err, profit[best].Err)}); direction(gap) < 0 {
		text += fmt.Sprintf(" With the strongest reaction they earned %.0f%% less than that best result.", -100*gap.Mean/profit[best].Value)
	}
	return text
}

// --- Profit ------------------------------------------------------------------

func (r *report) profits() error {
	r.p("## Who makes money\n")
	r.p("Trading is zero-sum: every trader's profit plus the exchange's fees adds up to exactly zero, and the simulator checks this after each run.\n")
	bars := chart.Bars{
		Title:    "Average profit per day by type of trader",
		Subtitle: fmt.Sprintf("Normal scenario, %d days. The line across each bar is ± one standard error.", r.seeds),
		Label:    whole,
	}
	add := func(name string, f func(sim.Metrics) float64) {
		e := Average(r.runs["normal"], f)
		bars.Rows = append(bars.Rows, chart.Bar{Name: name, Value: e.Mean, Err: e.Err})
	}
	var cols []column
	for _, k := range regulars {
		add(string(k), Profit(k))
		cols = append(cols, column{string(k), "%.0f", Profit(k)})
	}
	add("The exchange (fees)", fees)
	if err := r.image("profit.svg", bars.SVG(), bars.Title); err != nil {
		return err
	}
	r.table(r.scenarios(calm...), cols)
	return nil
}

var regulars = []sim.Kind{sim.KindMaker, sim.KindValue, sim.KindMomentum, sim.KindNoise, sim.KindInstitution}

func fees(m sim.Metrics) float64 { return m.VenueIncome }

// --- Realism -----------------------------------------------------------------

func (r *report) habits() error {
	r.p("## Does it look like a real market?\n")
	r.p("Real share prices have some well-known habits. Returns here are over ten seconds.\n")
	r.table(r.scenarios(calm...), []column{
		volatility, kurtosis, returns,
		{"Autocorrelation of return size, lags 1 to 10", "%.2f", func(m sim.Metrics) float64 { return m.AbsReturnACF }},
		{"Autocorrelation of trade direction, lags 1 to 10", "%.2f", func(m sim.Metrics) float64 { return m.SignACF }},
	})
	r.p("Three habits show up: large moves are more common than a bell curve allows (excess kurtosis above 0), quiet and busy spells cluster, and buys tend to follow buys. The last two are weak, though: an autocorrelation of 1 is a perfect link, and 0 is none. One habit is missing: returns should be close to unpredictable, but here a move tends to continue for some seconds. The next section looks for the reason.\n")
	svg, err := dayChart()
	if err != nil {
		return err
	}
	if err := r.image("day.svg", svg, "Price and true value over one day"); err != nil {
		return err
	}
	return r.book()
}

var volatility = column{"Volatility per day (%)", "%.2f", func(m sim.Metrics) float64 { return m.DailyVol * 100 }}

// --- Speed ---------------------------------------------------------------------

func (r *report) fast() error {
	without, with := r.runs["normal"], r.runs["fast-trader"]
	r.p("## What one fast trader changes\n")
	r.p("Perhaps a move continues because news takes time to reach the price: the value traders look only every ten seconds or so, and each has just a rough estimate. To test that, the `fast-trader` scenario adds one trader who learns the true value the moment it changes, as a firm might that watches a related market over a quick connection. It takes every price that is out of date by more than about two basis points.\n")
	r.p("**%s**\n", speedVerdict(Average(without, returns.f), Average(with, returns.f), Difference(with, without, returns.f), Difference(with, without, accuracy.f)))
	r.table([]row{{"Without", without}, {"With one fast trader", with}}, []column{returns, accuracy, volatility, quoted, effective})

	r.p("### Who pays for it?\n")
	bars := chart.Bars{
		Title:    "What one fast trader gives to and takes from everyone else",
		Subtitle: fmt.Sprintf("Change in profit per day when it joins the normal market, comparing the same %d days. ± one standard error.", r.seeds),
		Label:    func(v float64) string { return format.Signed(int64(math.Round(v))) },
	}
	add := func(name string, f func(sim.Metrics) float64) {
		e := Difference(with, without, f)
		bars.Rows = append(bars.Rows, chart.Bar{Name: name, Value: e.Mean, Err: e.Err})
	}
	for _, k := range append([]sim.Kind{sim.KindFast}, regulars...) {
		add(string(k), Profit(k))
	}
	add("The exchange (fees)", fees)
	if err := r.image("speed.svg", bars.SVG(), bars.Title); err != nil {
		return err
	}
	r.p("**%s**\n", paymentVerdict(bars.Rows))
	line, head, rule := "| Change in profit per day |", "| |", "|---|"
	for _, b := range bars.Rows {
		head, rule = head+" "+b.Name+" |", rule+"---:|"
		line += " " + show("%.0f", Estimate{b.Value, b.Err}) + " |"
	}
	r.p("%s\n%s\n%s\n", head, rule, line)

	r.p("### Can market makers win it back by quoting wider?\n")
	rows := []row{{"No fast trader, usual quotes", without}, {"Fast trader, usual quotes", with}}
	for _, x := range []float64{2, 3, 4} {
		label := fmt.Sprintf("Fast trader, quotes %g times as wide", x)
		days, err := r.repeat(fmt.Sprintf("fast trader against quotes %g times as wide", x), "fast-trader", sim.DaySeconds, func(c *sim.Config) { c.MakerWidth = x })
		if err != nil {
			return err
		}
		rows = append(rows, row{label, days})
	}
	best := rows[1]
	for _, row := range rows[2:] {
		if Average(row.days, Profit(sim.KindMaker)).Mean > Average(best.days, Profit(sim.KindMaker)).Mean {
			best = row
		}
	}
	lost := Difference(without, with, Profit(sim.KindMaker)).Mean
	regained := Difference(best.days, with, Profit(sim.KindMaker)).Mean
	r.p("**The best they could do was to win back %.0f%% of what they had lost, and the quoted spread rose from %.2f to %.2f bp.**\n",
		100*regained/lost, Average(with, quoted.f).Mean, Average(best.days, quoted.f).Mean)
	r.table(rows, []column{{"Makers' profit per day", "%.0f", Profit(sim.KindMaker)}, quoted, effective, {"Noise traders' profit per day", "%.0f", Profit(sim.KindNoise)}})
	return nil
}

// paymentVerdict names who lost most when the fast trader joined, and says so if
// the noise traders did better. changes has one entry for each kind of trader.
func paymentVerdict(changes []chart.Bar) string {
	loser := slices.MinFunc(changes, func(a, b chart.Bar) int { return cmp.Compare(a.Value, b.Value) })
	text := loser.Name + " traders pay the most."
	switch loser.Name {
	case string(sim.KindValue):
		text = "Value traders pay the most: they live off the same news, but the fast trader gets to the out-of-date prices first."
	case string(sim.KindMaker):
		text = "Market makers pay the most: it is their out-of-date prices that the fast trader takes."
	}
	for _, c := range changes {
		if c.Name == string(sim.KindNoise) && direction(Estimate{c.Value, c.Err}) > 0 {
			text += " Noise traders lose less than before, because the price they get is closer to the true value."
		}
	}
	return text
}

// speedVerdict says what the fast trader did to the price. acf and accuracy are
// the changes in the return autocorrelation and in the pricing error.
func speedVerdict(before, after, acf, accuracy Estimate) string {
	text := "The fast trader made no clear difference to how predictable returns are."
	if direction(acf) < 0 {
		text = fmt.Sprintf("With a fast trader, returns became harder to predict: their autocorrelation fell from %.2f to %.2f.", before.Mean, after.Mean)
		if after.Mean < before.Mean/2 {
			text += " So most of the predictable part was news that had not reached the price yet."
		}
	} else if direction(acf) > 0 {
		text = "With a fast trader, returns became easier to predict."
	}
	switch direction(accuracy) {
	case -1:
		text += " The price also stayed closer to the true value."
	case 1:
		text += " The price strayed further from the true value."
	}
	return text
}

// --- Charts --------------------------------------------------------------------

func clock(x float64) string { return fmt.Sprintf("%d:%02d", int(x)/60, int(x)%60) }

func crashChart() (string, error) {
	l := chart.Lines{
		Title: "The same crash under three sets of rules", Subtitle: "Last trade price, seed 1. Minutes and seconds since the session began.",
		DX: 1, XTick: 60, XLabel: clock,
	}
	for _, c := range crashRules {
		cfg, err := sim.NewConfig(c.scenario, 1)
		if err != nil {
			return "", err
		}
		from, to := cfg.CrashAt-40, cfg.CrashAt+320
		l.X0 = float64(from + 1) // the first reading of the day is at second 1
		cfg.Seconds = to + cfg.CloseAuction + 1
		s, err := Run(cfg, nil)
		if err != nil {
			return "", err
		}
		ys := make([]float64, 0, to-from)
		for i := from; i < to; i++ {
			y := s.Recorder.Lasts[i] / 100
			if s.Recorder.Halted[i] {
				y = math.NaN()
			}
			ys = append(ys, y)
		}
		l.Series = append(l.Series, chart.Series{Name: c.label, Y: ys})
	}
	return l.SVG(), nil
}

func dayChart() (string, error) {
	cfg, err := sim.NewConfig("normal", 1)
	if err != nil {
		return "", err
	}
	cfg.Seconds = sim.DaySeconds
	s, err := Run(cfg, nil)
	if err != nil {
		return "", err
	}
	var price, value []float64
	// The first reading of the day is at second 1.
	for i := cfg.OpenAuction - 1; i < len(s.Recorder.Mids)-cfg.CloseAuction; i += 60 {
		price = append(price, s.Recorder.Mids[i]/100)
		value = append(value, s.Recorder.Values[i]/100)
	}
	return chart.Lines{
		Title: "The price follows a value that only some traders can estimate", Subtitle: "One reading a minute, normal scenario, seed 1. Hours since the session began.",
		X0: float64(cfg.OpenAuction) / 60, DX: 1, XTick: 60, XLabel: clock,
		Series: []chart.Series{{Name: "Market price", Y: price}, {Name: "True value", Y: value}},
	}.SVG(), nil
}
