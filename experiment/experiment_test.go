package experiment

import (
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/ramcmishramail-wq/stock-exchange-simulator/chart"
	"github.com/ramcmishramail-wq/stock-exchange-simulator/sim"
)

func TestEstimate(t *testing.T) {
	e := estimate([]float64{1, 2, 3, 4})
	if e.Mean != 2.5 || math.Abs(e.Err-math.Sqrt(5.0/3/4)) > 1e-12 {
		t.Fatalf("%+v", e)
	}
	if e := estimate([]float64{7}); e.Mean != 7 || e.Err != 0 {
		t.Fatalf("one value: %+v", e)
	}
}

func TestDifferenceIsPaired(t *testing.T) {
	// Each day differs by exactly 1, however much the days themselves vary.
	a := []sim.Metrics{{Halts: 11}, {Halts: 101}, {Halts: 1001}}
	b := []sim.Metrics{{Halts: 10}, {Halts: 100}, {Halts: 1000}}
	if d := Difference(a, b, func(m sim.Metrics) float64 { return float64(m.Halts) }); d.Mean != 1 || d.Err != 0 {
		t.Fatalf("%+v", d)
	}
}

func TestRepeatDoesNotDependOnProcessors(t *testing.T) {
	run := func(procs int) []sim.Metrics {
		defer runtime.GOMAXPROCS(runtime.GOMAXPROCS(procs))
		ms, err := Repeat("busy", 0, 4, 600, nil)
		if err != nil {
			t.Fatal(err)
		}
		return ms
	}
	if !reflect.DeepEqual(run(1), run(4)) {
		t.Fatal("results changed with the number of processors")
	}
}

func TestRepeatSkipsDays(t *testing.T) {
	all, err := Repeat("busy", 0, 3, 600, nil)
	if err != nil {
		t.Fatal(err)
	}
	last, err := Repeat("busy", 2, 1, 600, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(last) != 1 || !reflect.DeepEqual(last[0], all[2]) {
		t.Error("the third day is another one after leaving out two")
	}
}

func TestDaysThatAreTooShort(t *testing.T) {
	for _, c := range []struct {
		scenario string
		seconds  int
		want     string // in the error
	}{
		{"normal", 0, "at least 4 minutes"},
		{"normal", 239, "at least 4 minutes"},
		{"normal", 240, ""},
		{"flash-crash", 1200, "the crash on day 1 begins after 27 minutes"},
		{"flash-crash", 2220, ""}, // long enough for the latest crash there can be
	} {
		cfg, err := sim.NewConfig(c.scenario, 1)
		if err != nil {
			t.Fatal(err)
		}
		cfg.Seconds = c.seconds
		_, err = Run(cfg, nil)
		if (err == nil) != (c.want == "") || err != nil && !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s for %d seconds: got %v, want an error about %q", c.scenario, c.seconds, err, c.want)
		}
	}
	if err := each(3, func(i int) error { return []error{nil, errors.New("second"), errors.New("third")}[i] }); err == nil || err.Error() != "second" {
		t.Errorf("got %v, want the first error", err)
	}
}

func TestVerdictOnlyClaimsWhatTheNumbersShow(t *testing.T) {
	down, up, unsure := Estimate{-100, 10}, Estimate{100, 10}, Estimate{-20, 10}
	for _, c := range []struct {
		seen, blind, gain Estimate
		want, not         string
	}{
		{down, down, down, "worked better", ""},
		{down, down, unsure, "shallower.", "better"},
		{down, up, down, "deeper when they could not", ""},
		{unsure, unsure, unsure, "no clear difference", "shallower"},
	} {
		got := crashVerdict(c.seen, c.blind, c.gain)
		if !strings.Contains(got, c.want) || c.not != "" && strings.Contains(got, c.not) {
			t.Errorf("verdict %q should say %q and not %q", got, c.want, c.not)
		}
	}
}

// crashes makes days with these worst trades.
func crashes(worst ...float64) (days []sim.Metrics) {
	for _, w := range worst {
		days = append(days, sim.Metrics{WorstTrade: w})
	}
	return days
}

func TestStayVerdict(t *testing.T) {
	none, deep := crashes(400, 401, 402), crashes(900, 901, 902)
	better, same, worse := crashes(200, 202, 201), crashes(405, 396, 402), crashes(500, 502, 501)
	got := stayVerdict([][][]sim.Metrics{{none, better, same}, {none, better, worse}, {deep, better, worse}})
	want := "Halts with a visible auction price always made the crash shallower." +
		" With a hidden price they did so in 1 of 3 cases, and made it deeper in 1." +
		" Without halts, the crash was deeper when the makers stayed."
	if got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
	got = stayVerdict([][][]sim.Metrics{{none, better, same}, {none, same, same}})
	if want := "Halts with a visible auction price made the crash shallower in 1 of 2 cases. With a hidden price they did so in 0 of 2 cases, and made it deeper in 0."; got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

func TestCrashLimitVerdicts(t *testing.T) {
	deep, same, less, more := crashes(400, 401, 402), crashes(405, 396, 402), crashes(200, 202, 201), crashes(900, 902, 901)
	halted, often := slices.Clone(same), slices.Clone(same)
	halted[1].Halts, often[1].Halts = 1, 2
	amounts := []variant{{label: "100"}, {label: "200"}, {label: "400"}, {label: "800"}}
	for _, c := range []struct{ got, want string }{
		{amountVerdict(amounts, [][][]sim.Metrics{{deep, less}, {deep, less}, {deep, less}, {deep, more}}), "Halts with a visible auction price made the crash shallower with 100, 200 and 400 shares, and deeper with 800."},
		{amountVerdict(amounts, [][][]sim.Metrics{{deep, less}, {deep, same}, {deep, same}, {deep, same}}), "Halts with a visible auction price made the crash shallower with 100 shares."},
		{amountVerdict(amounts, [][][]sim.Metrics{{deep, same}, {deep, more}, {deep, more}, {deep, more}}), "Halts with a visible auction price never made the crash clearly shallower."},
		{strangersVerdict([][][]sim.Metrics{{less, less, less}, {deep, halted, same}}, deep), "Among investors, the crash was much shallower: without halts, the worst trade was 201 bp below the true value, instead of 401 bp. It hardly ever set off a halt, even with five times as many shares (0.3 a day), so these made no clear difference."},
		{strangersVerdict([][][]sim.Metrics{{deep, deep, deep}, {deep, often, same}}, same), "Among investors, the crash was no shallower. Halts made no clear difference."},
		{strangersVerdict([][][]sim.Metrics{{deep, deep, deep}, {deep, same, less}}, same), "Among investors, the crash was no shallower. Halts made a difference here too."},
	} {
		if c.got != c.want {
			t.Errorf("got  %s\nwant %s", c.got, c.want)
		}
	}
}

func TestLearningVerdict(t *testing.T) {
	times := []float64{0, 1, 2}
	hump := learningVerdict(times, []chart.Bar{{Value: -90, Err: 10}, {Value: 200, Err: 10}, {Value: 50, Err: 10}})
	if hump != "Makers earned most when they reacted as strongly as usual. When they did not react at all, they lost money. With the strongest reaction they earned 75% less than that best result." {
		t.Error(hump)
	}
	flat := learningVerdict(times, []chart.Bar{{Value: -9, Err: 10}, {Value: 20, Err: 10}, {Value: 21, Err: 10}})
	if flat != "Makers earned most when they reacted 2 times as strongly as usual." {
		t.Error(flat)
	}
}

func TestPaymentVerdict(t *testing.T) {
	rows := []chart.Bar{{Name: "Fast trader", Value: 100, Err: 1}, {Name: "Market maker", Value: -40, Err: 1}, {Name: "Value", Value: -90, Err: 1}, {Name: "Noise", Value: 30, Err: 1}}
	if got := paymentVerdict(rows); !strings.HasPrefix(got, "Value traders pay the most") || !strings.Contains(got, "Noise traders lose less") {
		t.Error(got)
	}
	rows[1].Value, rows[3].Value = -120, 2
	if got := paymentVerdict(rows); !strings.HasPrefix(got, "Market makers pay the most") || strings.Contains(got, "Noise") {
		t.Error(got)
	}
}

func TestSpeedVerdict(t *testing.T) {
	better := speedVerdict(Estimate{Mean: 0.2}, Estimate{Mean: 0.08}, Estimate{-0.12, 0.01}, Estimate{-3, 0.1})
	for _, want := range []string{"from 0.20 to 0.08", "So most", "closer"} {
		if !strings.Contains(better, want) {
			t.Errorf("%q should mention %q", better, want)
		}
	}
	unsure := speedVerdict(Estimate{Mean: 0.2}, Estimate{Mean: 0.19}, Estimate{-0.01, 0.01}, Estimate{-0.1, 0.1})
	if unsure != "The fast trader made no clear difference to how predictable returns are." {
		t.Error(unsure)
	}
}

func TestRacePlayers(t *testing.T) {
	const days = 4
	for _, p := range []player{players[playAllAtOnce], players[playWaitOnTime]} {
		hard, err := p.play("hard", days)
		if err != nil {
			t.Fatal(err)
		}
		easy, err := p.play("easy", days)
		if err != nil {
			t.Fatal(err)
		}
		for i := range hard {
			if hard[i].You != easy[i].You || hard[i].Rival == easy[i].Rival {
				t.Errorf("%s, day %d: against the hard computer %+v, and against the easy one %+v", p.name, i+1, hard[i], easy[i])
			}
		}
		// The game keeps count too.
		won := beaten(hard, paidExtra, hard)
		if last := hard[days-1]; last.Played != days || won != float64(last.Won)/days {
			t.Errorf("%s: beat it in %.2f of the races, but the game says %d of %d", p.name, won, last.Won, last.Played)
		}
	}
}

func TestBookVerdicts(t *testing.T) {
	for _, c := range []struct{ got, want string }{
		{bookVerdict(Estimate{81.2, 0.4}), "Yes. When more than nine tenths of the shares waiting at the best prices were for buying, the next move was up in 81% of the cases."},
		{bookVerdict(Estimate{53, 1.1}), "Not here. Even when more than nine tenths of the shares waiting at the best prices were for buying, the next move was up in only 53% of the cases."},
		{betweenVerdict(Estimate{81, 0.4}, 0.95), "The simulated share lies between the two real ones."},
		{betweenVerdict(Estimate{95, 0.4}, 0.95), "The link is even stronger here than for either real share."},
		{betweenVerdict(Estimate{55, 0.4}, 0.95), "The link is weaker here than for either real share."},
		{enoughVerdict(Estimate{0.1, 0.1}), "But one look a second was enough: ten did not save clearly more."},
		{enoughVerdict(Estimate{0.4, 0.1}), "So even ten looks a second saved clearly more than one."},
		{payVerdict(Estimate{1, 0.1}, 1.8, 0.3), "Buying at once and selling at once again costs 2.4 bp, for the spread and two fees. Even in the last row, the price was only 1.0 bp higher after ten seconds. So the hint is real, but too small to pay for a trade of its own."},
		{payVerdict(Estimate{3, 0.1}, 1.8, 0.3), "Buying at once and selling at once again costs 2.4 bp, for the spread and two fees. In the last row, the price was 3.0 bp higher after ten seconds. So the hint could pay for a trade of its own."},
	} {
		if c.got != c.want {
			t.Errorf("got  %s\nwant %s", c.got, c.want)
		}
	}
	for want, c := range map[string][2]Estimate{
		"Yes, but only a quick one. Stepping back while mostly sellers were waiting saved 21% of the cost with ten looks a second, and made no clear difference with a look every 20 seconds.": {{21, 3}, {3, 3}},
		"Yes, but only a quick one. Stepping back while mostly sellers were waiting saved 21% of the cost with ten looks a second, and cost 25% more with a look every 20 seconds.":            {{21, 3}, {-25, 3}},
		"Yes, above all a quick one. Stepping back while mostly sellers were waiting saved 21% of the cost with ten looks a second, but only 4% with a look every 20 seconds.":                 {{21, 1}, {4, 1}},
		"Yes. Stepping back while mostly sellers were waiting saved 21% of the cost with ten looks a second, and 18% with a look every 20 seconds.":                                            {{21, 3}, {18, 3}},
		"Not clearly. Stepping back while mostly sellers were waiting made no clear difference, even with ten looks a second.":                                                                 {{2, 3}, {-25, 3}},
		"No. Stepping back while mostly sellers were waiting cost 12% more, even with ten looks a second.":                                                                                     {{-12, 3}, {-25, 3}},
	} {
		if got := hintVerdict(c[0], c[1]); got != want {
			t.Errorf("got  %s\nwant %s", got, want)
		}
	}
	// The study gives a chance of 1 / (1 + e^-2.5) for Microsoft if only buyers wait.
	if up := microsoft.up(1); math.Abs(up-92.4) > 0.05 {
		t.Errorf("Microsoft: %.2f%%", up)
	}
	if up := google.up(0.5); math.Abs(up-50.7) > 0.05 {
		t.Errorf("Google: %.2f%%", up)
	}
}

// The front page invites its readers to a race on day 3.
func TestReadmeInvitation(t *testing.T) {
	races, err := players[playNothing].play("hard", 3)
	if err != nil {
		t.Fatal(err)
	}
	readme := strings.Join(strings.Fields(read(t, "README.md")), " ")
	if want := fmt.Sprintf("?race=hard-3&paid=222): 222 extra, against %.0f for the hard computer", races[2].Rival.Extra); !strings.Contains(readme, want) {
		t.Errorf("the README should say %q", want)
	}
}

func TestRaceVerdict(t *testing.T) {
	for want, c := range map[string][3]float64{
		"Yes: the best of these ways to play beat the hard computer in 71% of the races, and the expert in 42%. Without waiting, nobody ever beat either of them.":            {0.71, 0.42, 0},
		"Yes: the best of these ways to play beat the hard computer in 50% of the races, and the expert in 30%. Without waiting, they were beaten in at most 20%.":            {0.5, 0.3, 0.2},
		"Not often: even the best of these ways to play beat the hard computer in 30% of the races, and the expert in 10%. Without waiting, nobody ever beat either of them.": {0.3, 0.1, 0},
	} {
		if got := raceVerdict(c[0], c[1], c[2]); got != want {
			t.Errorf("got  %s\nwant %s", got, want)
		}
	}
	saved := Estimate{68, 9}
	for want, more := range map[string]Estimate{
		" But do not copy it by hand. Someone who looks every 20 seconds stays away too long, still needs many shares when time is up, and paid 93 ± 11 more.": {93, 11},
		" It works by hand as well: with a look every 20 seconds it saved 40 ± 10.":                                                                            {-40, 10},
		" By hand, with a look every 20 seconds, it made no clear difference.":                                                                                 {20, 11},
	} {
		if got := copyVerdict(saved, more); got != "Stepping back made the expert 68 ± 9 cheaper than the hard computer."+want {
			t.Error(got)
		}
	}
}

func read(t *testing.T, name string) string {
	t.Helper()
	text, err := os.ReadFile(filepath.Join("..", name))
	if err != nil {
		t.Fatal(err)
	}
	return string(text)
}

// published returns the first table below a heading of the results, by the first
// cell of each row.
func published(t *testing.T, heading string) map[string][]Estimate {
	t.Helper()
	_, text, found := strings.Cut(read(t, "docs/results.md"), "\n"+heading+"\n")
	if !found {
		t.Fatalf("the results have no part %q", heading)
	}
	rows := map[string][]Estimate{}
	for _, line := range strings.Split(text, "\n") {
		if !strings.HasPrefix(line, "|") {
			if len(rows) > 0 {
				break
			}
			continue
		}
		cells := strings.Split(strings.Trim(line, "|"), "|")
		var row []Estimate
		for _, cell := range cells[1:] {
			var e Estimate
			fmt.Sscanf(strings.ReplaceAll(cell, ",", ""), " %f ± %f", &e.Mean, &e.Err)
			row = append(row, e)
		}
		rows[strings.TrimSpace(cells[0])] = row
	}
	return rows
}

// Most sentences in the results are chosen by the numbers, but some are always
// the same. If the numbers ever stop supporting those, change the sentences.
func TestResultsSupportTheText(t *testing.T) {
	support := func(claim string, ok bool) {
		t.Helper()
		if !ok {
			t.Errorf("the numbers no longer support this: %s", claim)
		}
	}
	clearly := func(a, b Estimate) bool { // a is more than b
		return direction(Estimate{a.Mean - b.Mean, math.Hypot(a.Err, b.Err)}) > 0
	}
	results := read(t, "docs/results.md")

	var seen, hidden Estimate
	_, text, _ := strings.Cut(results, "\nHalts ended ")
	if _, err := fmt.Sscanf(text, "%f ± %f bp below", &seen.Mean, &seen.Err); err != nil {
		t.Fatal(err)
	}
	_, text, _ = strings.Cut(text, "and ")
	if _, err := fmt.Sscanf(text, "%f ± %f bp below", &hidden.Mean, &hidden.Err); err != nil {
		t.Fatal(err)
	}
	support("a halt with a hidden auction price ends further below the true value", clearly(hidden, seen))

	var stayed, left float64
	_, text, _ = strings.Cut(results, "together held up to ")
	if _, err := fmt.Sscanf(strings.ReplaceAll(text[:200], ",", ""), "%f shares if they never stepped away and up to %f if", &stayed, &left); err != nil {
		t.Fatal(err)
	}
	support("makers who stay buy until they may not hold any more", stayed > 0.95*48_000 && left < stayed)

	// The tips after a race give this advice.
	var saved [3]Estimate
	_, text, _ = strings.Cut(results, " Waiting with 1,000 cost ")
	if _, err := fmt.Sscanf(text, "%f ± %f less than buying 1,000 now. Waiting with 5,000 cost %f ± %f more than with 1,000, because so many shares at a time push the price up. And not running ahead of time saved another %f ± %f",
		&saved[0].Mean, &saved[0].Err, &saved[1].Mean, &saved[1].Err, &saved[2].Mean, &saved[2].Err); err != nil {
		t.Fatal(err)
	}
	for i, advice := range []string{"waiting is cheaper", "wait with few shares", "do not run ahead of time"} {
		support(advice, direction(saved[i]) > 0)
	}

	learning := published(t, "### Should they listen to their customers?")
	const kurt = 3
	support("the kurtosis rises when makers react more strongly than is good for them",
		clearly(learning["2 times as strong"][0], learning["4 times as strong"][0]) &&
			clearly(learning["4 times as strong"][kurt], learning["2 times as strong"][kurt]) &&
			clearly(learning["8 times as strong"][kurt], learning["4 times as strong"][kurt]))

	// The first column of this table is not unique.
	crowds := map[string]Estimate{}
	_, text, _ = strings.Cut(results, "\n### How much does that depend on people's habits?\n")
	text, _, _ = strings.Cut(text, "\n\nNobody knows how much")
	for _, line := range strings.Split(text, "\n") {
		if cells := strings.Split(line, "|"); len(cells) == 7 {
			var e Estimate
			fmt.Sscanf(cells[5], " %f ± %f", &e.Mean, &e.Err)
			crowds[strings.TrimSpace(cells[1])+", "+strings.TrimSpace(cells[2])] = e
		}
	}
	support("the more people change their mind, the more a large order is like many small ones",
		clearly(crowds["20,000, 0.5%"], crowds["20,000, Never"]) && clearly(crowds["20,000, 1%"], crowds["20,000, 0.5%"]))
	support("with more investors, ten times as many shares push the price more times as far",
		clearly(crowds["20,000, 0.5%"], crowds["10,000, 0.5%"]) && clearly(crowds["40,000, 0.5%"], crowds["20,000, 0.5%"]))
	support("the gap makes large orders cheaper", strings.Contains(results, "So what makes the difference is that few are left close to the price."))

	// The page of the live view repeats the first claim, and the expert computer relies
	// on the second.
	waiting := published(t, "### Does the order book show where the price goes next?")
	before := 0.0
	for tenth := range 10 {
		up := waiting[fmt.Sprintf("%d%% to %d%%", 10*tenth, 10*tenth+10)][1].Mean
		support("the more buyers are waiting, the more often the price goes up next", up > before)
		support("the price is likely to fall if fewer than 30% of the waiting shares are for buying", tenth >= 3 || up < 40)
		before = up
	}

	habits := published(t, "## Does it look like a real market?")
	if len(habits) != len(calm)+2 { // with the two lines above them
		t.Fatalf("read %d rows", len(habits))
	}
	for _, scenario := range calm {
		row := habits["`"+scenario+"`"]
		excess, next, size, sign := row[1], row[2], row[3], row[4]
		support(scenario+": large moves are common", direction(excess) > 0)
		support(scenario+": a move tends to continue", direction(next) > 0 && next.Mean > 0.1)
		support(scenario+": quiet and busy spells cluster, weakly", size.Mean > 0.03 && size.Mean < 0.2)
		support(scenario+": buys follow buys, weakly", sign.Mean > 0.03 && sign.Mean < 0.2)
	}
}

// The front page repeats some results, in percent instead of basis points.
func TestReadmeRepeatsTheResults(t *testing.T) {
	readme, results := read(t, "README.md"), read(t, "docs/results.md")
	for _, c := range []struct {
		row    string // in the results
		column int
		want   string // in the README
		digits int
	}{
		{"No halts", 2, "| No halts | %s%% below ± %s |", 2},
		{"Halts, auction price visible", 2, "| Halts, and traders can see the price the auction is heading for | %s%% below ± %s |", 2},
		{"Halts, auction price hidden", 2, "| Halts, but that price is hidden | %s%% below ± %s |", 2},
		{"As fast as possible", 1, "| As fast as possible | %s%% ± %s |", 3},
		{"5 minutes", 1, "| 5 minutes | %s%% ± %s |", 3},
		{"20 minutes", 1, "| 20 minutes | %s%% ± %s |", 3},
		{"60 minutes", 1, "| 60 minutes | %s%% ± %s |", 3},
	} {
		_, line, found := strings.Cut(results, "\n| "+c.row+" |")
		if !found {
			t.Errorf("the results have no row %q", c.row)
			continue
		}
		var mean, err float64
		if _, e := fmt.Sscanf(strings.Split(line, "|")[c.column-1], " %f ± %f", &mean, &err); e != nil {
			t.Errorf("row %q: %v", c.row, e)
			continue
		}
		percent := func(bp float64) string { return strconv.FormatFloat(bp/100, 'f', c.digits, 64) }
		if want := fmt.Sprintf(c.want, percent(mean), percent(err)); !strings.Contains(readme, want) {
			t.Errorf("the README should say %q", want)
		}
	}
	// Rows of the race that are the same apart from their name.
	for row, want := range map[string]string{
		"Buy now, everything":                               "Buy everything at once",
		"Buy now, 1,000 every 30 seconds":                   "Buy 1,000 every 30 seconds",
		"Wait with 1,000, and press again every 20 seconds": "Wait at the best price with 1,000",
		"The same, but cancel while you are ahead of time":  "The same, but only while you are not ahead of time",
	} {
		_, line, found := strings.Cut(results, "\n| "+row+" |")
		line, _, _ = strings.Cut(line, "\n")
		if !found || !strings.Contains(readme, "\n| "+want+" |"+line+"\n") {
			t.Errorf("the README should say %q after %q", line, want)
		}
	}
	// Sentences that quote a number.
	flat := strings.Join(strings.Fields(readme), " ")
	for _, c := range [][2]string{
		{"changed the average price by 12 times what the slow order cost", "changed the average price by 12 times what the slow purchase cost"},
		{"about 1.2% of a day's trading", "about 1% of a day's trading"},
		{"ways to play were tried in 120 races each", "ways to play were tried in 120 races each"},
		{"You both buy 20,000 shares in 10 minutes", "You each buy 20,000 shares in ten minutes"},
		{"were for buying, the next move was up in 80% of the cases", "were for buying, the next move was up in 80% of the cases"},
		{"The simulated share lies between the two real ones", "the simulated share lies between two of them"},
		{"the price was only 1.0 bp higher after ten seconds", "Ten seconds later the price was only 0.010% higher"},
		{"Buying at once and selling at once again costs 2.3 bp", "buying and selling at once costs 0.023%"},
		{"Stepping back while mostly sellers were waiting saved 15% of the cost with ten looks a second, but only 3% with a look every 20 seconds.", "Stepping back while mostly sellers were waiting saved 15% of the cost with ten looks a second, but only 3% with a look every 20 seconds."},
		{"for shares worth about 2 million", "The shares are worth about 2 million"},
		{"win back 59% of what they had lost", "won back at most 59% of it"},
		{"the quoted spread rose from 1.79 to 4.66 bp", "2.6 times as wide"},
		{"Among investors, the crash was much shallower: without halts, the worst trade was 87 bp below the true value, instead of 480 bp. It hardly ever set off a halt", "Among 20,000 investors who each wait for a price of their own, the same crash was only 0.87% deep, and halts had nothing to do."},
		{"Ten times as many shares pushed the price 10.1 ± 1.1 times as far.", "Ten times as many shares push the price about ten times as far"},
		{"ten times as many shares pushed the price 3.8 ± 0.1 times as far", "ten times as many shares push the price only 3.8 times as far"},
		{"With other habits, or another number of investors, ten times as many shares pushed the price 1.7 to 5.8 times as far.", "With other habits it was 1.7 to 5.8 times"},
		{"[found 2.5 to 5 times](https://arxiv.org/abs/1311.6262)", "[found 2.5 to 5](https://arxiv.org/abs/1311.6262)"},
		{"returns became harder to predict", "its next move becomes harder to predict"},
		{"The price also stayed closer to the true value", "The price then follows the true value more closely"},
	} {
		if !strings.Contains(results, c[0]) || !strings.Contains(flat, c[1]) {
			t.Errorf("the results say %q (%v) and the README %q (%v)", c[0], strings.Contains(results, c[0]), c[1], strings.Contains(flat, c[1]))
		}
	}
	// Sentences that sum up a few rows.
	for rule, e := range published(t, "### Does the answer depend on how fast the seller sells?")["1,000"] {
		if math.Abs(e.Mean-150) > 10 {
			t.Errorf("the README says 1.5%% for all rules at half the speed, but rule %d has %v bp", rule, e.Mean)
		}
	}
	const none, hidden = 0, 2
	for when, row := range published(t, "### Does it depend on when market makers step away?") {
		if stay := when == "4%" || when == "Never"; stay && row[hidden].Mean > row[none].Mean-3*math.Hypot(row[hidden].Err, row[none].Err) {
			t.Errorf("the README says halts with a hidden price help when makers stay longer (%s), but it was %v bp with and %v without", when, row[hidden], row[none])
		}
	}
	makers := func(who string) float64 {
		return published(t, "### Can market makers win it back by quoting wider?")[who][0].Mean
	}
	if left := makers("Fast trader, usual quotes") / makers("No fast trader, usual quotes"); left > 0.15 {
		t.Errorf("the README says market makers lose almost everything to a fast trader, but %.0f%% is left", 100*left)
	}
}

// The Go code on the front page comes from files that other tests run.
func TestReadmeShowsWorkingCode(t *testing.T) {
	readme := read(t, "README.md")
	blocks := strings.Split(readme, "```go\n")[1:]
	sources := []string{"examples/strategy/main.go", "engine/example_test.go"}
	if len(blocks) != len(sources) {
		t.Fatalf("the README shows %d pieces of Go", len(blocks))
	}
	for i, name := range sources {
		code, _, _ := strings.Cut(blocks[i], "```")
		source := strings.ReplaceAll(read(t, name), "\t// Output:\n", "")
		inside := strings.ReplaceAll(source, "\n\t", "\n") // the body of a function, without its indentation
		if !strings.Contains(source, "\n"+code) && !strings.Contains(inside, "\n"+code) {
			t.Errorf("the README shows this, but %s does not contain it:\n%s", name, code)
		}
	}
	names, _ := sim.Scenarios()
	for _, name := range names {
		if !strings.Contains(readme, "`"+name+"`") {
			t.Errorf("the README does not name the scenario %s", name)
		}
	}
}

func TestReport(t *testing.T) {
	if testing.Short() {
		t.Skip("plays many sessions")
	}
	dir := t.TempDir()
	if err := Report(dir, 2, func(string) {}); err != nil {
		t.Fatal(err)
	}
	text, err := os.ReadFile(filepath.Join(dir, "results.md"))
	if err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"NaN", "Inf", "%!"} {
		if strings.Contains(string(text), bad) {
			t.Errorf("the report contains %s", bad)
		}
	}
	for _, name := range []string{"book.svg", "crash.svg", "day.svg", "gap.svg", "hint.svg", "large.svg", "learning.svg", "minds.svg", "profit.svg", "push.svg", "speed.svg"} {
		svg, err := os.ReadFile(filepath.Join(dir, "images", name))
		if err != nil || len(svg) == 0 {
			t.Errorf("%s is missing or empty", name)
		}
		for _, text := range regexp.MustCompile(`<text[^>]*>([^<]*)`).FindAllSubmatch(svg, -1) {
			if n := utf8.RuneCount(text[1]); n > 120 {
				t.Errorf("%s: with %d characters, this runs out of the picture: %s", name, n, text[1])
			}
		}
	}
}
