package experiment

import (
	"fmt"
	"math"
	"slices"

	"github.com/ramcmishramail-wq/stock-exchange-simulator/chart"
	"github.com/ramcmishramail-wq/stock-exchange-simulator/internal/format"
	"github.com/ramcmishramail-wq/stock-exchange-simulator/sim"
)

const (
	mostShares = 10 * usualShares

	asks = 4 // times a day that copies of the market show what large orders would do

	mindStep  = 5  // basis points of price
	mindSteps = 40 // on each side of the market's
)

// tokyo is how far, in basis points, an order for some part of a day's trading pushes
// the price up by the formula of Sato and Kanazawa. dayRange is how far the highest
// price of a day is above the lowest.
func tokyo(part, dayRange float64) float64 { return 0.842 * dayRange * math.Pow(part, 0.489) }

// crowd is a kind of investors, and what happened among them.
type crowd struct {
	waver    float64 // how much they typically change their mind in a day, in basis points
	accounts int     // of a thousand investors each
	early    []int64 // sizes of the orders that are tried on the first days,
	late     []int64 // and once the market has settled

	days, settled int                   // how many there were, and how many of them came first and do not count
	push          map[int64][][]float64 // how far each order would have pushed the price, in basis points, by market and day
	shapes        []shape               // by market, once it had settled
}

// shape is how many shares there are at each distance from the price: those that wait
// in the order book, and those that investors have in mind.
type shape struct{ book, minds [2*mindSteps + 1]float64 }

// inARow lets some markets run for some days without a night, for each kind of
// investors. Nobody has traded before the first day, and after half of the days the
// market counts as settled.
func (r *report) inARow(crowds []*crowd, markets, days int) error {
	r.progress(fmt.Sprintf("%d kinds of investors, %d days in a row", len(crowds), days))
	for _, c := range crowds {
		c.days, c.settled, c.push, c.shapes = days, days/2, map[int64][][]float64{}, make([]shape, markets)
		for _, shares := range slices.Concat(c.early, c.late) {
			c.push[shares] = make([][]float64, markets)
			for i := range markets {
				c.push[shares][i] = make([]float64, days)
			}
		}
	}
	return each(len(crowds)*markets, func(i int) error { return crowds[i/markets].run(i % markets) })
}

// run plays one market.
func (c *crowd) run(market int) error {
	cfg, err := sim.NewConfig("investors", uint64(market+1))
	if err != nil {
		return err
	}
	cfg.Seconds, cfg.PastDays, cfg.WaverBps, cfg.Investors = 0, 0, c.waver, c.accounts
	s := sim.New(cfg, nil)
	for ask := range c.days * asks {
		day, sizes := ask/asks, c.early
		if day >= c.settled {
			sizes = c.late
		}
		if len(sizes) == 0 {
			continue
		}
		for s.Second() < int64(buyFrom+ask*sim.DaySeconds/asks) {
			s.Step()
		}
		var plans []plan
		for _, shares := range sizes {
			plans = append(plans, plan{shares: shares, minutes: usualMinutes})
		}
		bought, err := buy(s, plans, func(plan) int { return 180 }) // trading may be halted when time is up
		if err != nil {
			return err
		}
		for i, shares := range sizes {
			c.push[shares][market][day] += moved(usualMinutes)(bought[i]) / asks
		}
		if day >= c.settled {
			c.shapes[market].add(s, 1/float64((c.days-c.settled)*asks))
		}
	}
	return nil
}

// add counts the shares in a market, with some weight.
func (d *shape) add(s *sim.Sim, weight float64) {
	count := func(in *[2*mindSteps + 1]float64, price, shares int64) {
		at := int(math.Round((float64(price)/s.Mid()-1)*1e4/mindStep)) + mindSteps
		if at >= 0 && at < len(in) {
			in[at] += weight * float64(shares)
		}
	}
	bids, asks := s.Venue.Engine.Depth(1_000)
	for _, l := range slices.Concat(bids, asks) {
		count(&d.book, l.Price, l.Qty)
	}
	for _, w := range s.Wishes() {
		count(&d.minds, w.Price, w.Shares)
	}
}

// pushed is how far an order pushed the price once the market had settled.
func (c *crowd) pushed(shares int64) Estimate {
	return Average(c.push[shares], func(days []float64) float64 { return mean(days[c.settled:]) })
}

// growth is how many times as far the larger of two orders pushed the price as the
// smaller, from one day up to another that no longer counts.
func (c *crowd) growth(small, large int64, from, to int) Estimate {
	return ratio(c.push[large], c.push[small], func(days []float64) float64 { return mean(days[from:to]) })
}

// tenfold compares ten times as many shares with the usual number, once the market had
// settled.
func (c *crowd) tenfold() Estimate { return c.growth(usualShares, mostShares, c.settled, c.days) }

// investors asks why large orders push the price less in real markets than in the
// normal scenario. normal has some orders there.
func (r *report) investors(normal map[plan][]purchase) error {
	cfg, err := sim.NewConfig("investors", 0)
	if err != nil {
		return err
	}
	two, all := []int64{usualShares, mostShares}, []int64{fewShares}
	for shares := int64(usualShares); shares <= mostShares; shares += usualShares {
		all = append(all, shares)
	}
	usual := &crowd{waver: cfg.WaverBps, accounts: cfg.Investors, early: two, late: all}
	firm := &crowd{waver: 0, accounts: cfg.Investors, early: two, late: two}
	restless := &crowd{waver: 2 * cfg.WaverBps, accounts: cfg.Investors, late: two}
	half := &crowd{waver: cfg.WaverBps, accounts: cfg.Investors / 2, late: two}
	double := &crowd{waver: cfg.WaverBps, accounts: cfg.Investors * 2, late: two}
	crowds := []*crowd{firm, usual, restless, half, double}
	markets := max(1, r.seeds/4)
	if err := r.inARow(crowds, markets, min(10, r.seeds)); err != nil {
		return err
	}

	r.p("### Why is it only three times in real markets?\n")
	r.p("**%s**\n", investorVerdict(usual.tenfold()))
	r.p("In the `normal` market, value traders hold the price in its place. They know roughly what the share is worth, and the further the price rises above that, the more they sell. So twice as many shares push it twice as far.\n")
	r.p("In a real market nobody knows what a share is worth. [Tóth and others](https://arxiv.org/abs/1105.1694) have one explanation for what happens there. Most people who would trade do not show it. They have a price in mind, and wait until the market reaches it. Close to today's price hardly any of them are left, because the market has been there before, and so they have traded. A large order therefore finds few sellers at first, and more and more the further it pushes the price.\n")
	r.p("The `investors` scenario tests this. It has no value traders, but 20,000 investors. Each has a price in mind, up to 3%% away from the market's, at which to buy or sell some 1,500 shares. They tell nobody, look at the market about once a minute, and trade when it has reached that price. They change their mind a little all the time, typically by 0.5%% in a day, and after ten days on average they choose another price.\n")
	if err := r.minds(usual); err != nil {
		return err
	}
	if err := r.gap(usual, firm); err != nil {
		return err
	}
	if err := r.pushes(usual, normal); err != nil {
		return err
	}

	r.p("### How much does that depend on people's habits?\n")
	r.p("**%s**\n", habitVerdict(crowds))
	r.p("| Investors | They change their mind in a day by | %s shares push the price by (bp) | %s by (bp) | Times as far |\n|---:|---:|---:|---:|---:|", format.Thousands(usualShares), format.Thousands(mostShares))
	for _, c := range crowds {
		waver := fmt.Sprintf("%g%%", c.waver/100)
		if c.waver == 0 {
			waver = "Never"
		}
		r.p("| %s | %s | %s | %s | %s |", format.Thousands(int64(1000*c.accounts)), waver, show("%.1f", c.pushed(usualShares)), show("%.1f", c.pushed(mostShares)), show("%.2f", c.tenfold()))
	}
	r.p("\nNobody knows how much real people change their mind, so the number itself proves little. The more they do, the sooner others wait close to the price again, and the more a large order is like many small ones. The number of investors matters too. With twice as many of them, the same order is only half as large for this market, and small orders push the price almost in proportion to their size.\n")
	r.p("Half a percent a day and ten days were chosen because the gap then reaches about 1%% from the price, as [Donier and others](https://arxiv.org/abs/1412.0141) expect. The number of investors was chosen so that an order costs roughly what the formula says. What the test does show is that a gap around the price makes large orders cheaper per share, and that such a gap appears by itself when people wait for their price.\n")
	return nil
}

// minds shows how many shares investors have in mind.
func (r *report) minds(usual *crowd) error {
	var book, minds []float64
	for at := range 2*mindSteps + 1 {
		book = append(book, Average(usual.shapes, func(d shape) float64 { return d.book[at] }).Mean)
		minds = append(minds, Average(usual.shapes, func(d shape) float64 { return d.minds[at] }).Mean)
	}
	lines := chart.Lines{
		Title:    "Most of those who would trade do not show it",
		Subtitle: "Shares in every 0.05% of price, by distance from the market's. Buyers are on the left, and sellers on the right.",
		X0:       -mindSteps * mindStep, DX: mindStep, XTick: 100,
		XLabel: func(x float64) string { return format.Signed(int64(math.Round(x/100))) + "%" },
		Series: []chart.Series{{Name: "In the order book", Y: book}, {Name: "In investors' minds", Y: minds}},
	}
	if err := r.image("minds.svg", lines.SVG(), lines.Title); err != nil {
		return err
	}
	above := func(shares []float64) (sum float64) {
		for _, x := range shares[mindSteps+1:][:100/mindStep] {
			sum += x
		}
		return sum
	}
	r.p("Up to 1%% above the price, the order book showed %s shares for sale on average, and investors had another %s in mind.\n", whole(above(book)), whole(above(minds)))
	return nil
}

// gap shows how the push of large orders changes from day to day.
func (r *report) gap(usual, firm *crowd) error {
	markets := len(usual.shapes)
	r.p("The gap around the price was not put there. For this test, %d markets ran for %d days without a night, and before the first day nobody had traded. Copies of them showed %d times a day how far buying %s shares in %d minutes would push the price, and how far %s would.\n",
		markets, usual.days, asks, format.Thousands(usualShares), usualMinutes, format.Thousands(mostShares))
	lines := chart.Lines{
		Title:    "Day after day, those with a price close to the market's trade, and the gap appears",
		Subtitle: fmt.Sprintf("How many times as far ten times as many shares push the price, by day. Average of %d markets.", markets),
		X0:       1, DX: 1, XTick: 1,
		XLabel: func(x float64) string { return fmt.Sprintf("%.0f", x) },
		Series: []chart.Series{{Name: "Investors who never change their mind"}, {Name: "Investors who do"}, {Name: "Formula from the Tokyo Stock Exchange"}},
	}
	for day := range usual.days {
		for i, y := range []float64{
			firm.growth(usualShares, mostShares, day, day+1).Mean,
			usual.growth(usualShares, mostShares, day, day+1).Mean,
			tokyo(1, 1) / tokyo(0.1, 1),
		} {
			lines.Series[i].Y = append(lines.Series[i].Y, y)
		}
	}
	if err := r.image("gap.svg", lines.SVG(), lines.Title); err != nil {
		return err
	}
	r.p("%s\n", gapVerdict(usual.growth(usualShares, mostShares, 0, 1), usual.tenfold(), usual.settled+1))
	r.p("%s\n", firmVerdict(firm.tenfold()))
	r.p("The `investors` scenario begins as such a market looks after many days.\n")
	return nil
}

// pushes compares orders of several sizes with the normal scenario and the formula.
func (r *report) pushes(usual *crowd, normal map[plan][]purchase) error {
	days := r.runs["investors"]
	part := func(shares int64) float64 {
		return float64(shares) / Average(days, func(m sim.Metrics) float64 { return float64(m.Volume) }).Mean
	}
	formula := func(shares int64) float64 {
		return tokyo(part(shares), 1e4*Average(days, func(m sim.Metrics) float64 { return m.DayRange }).Mean)
	}
	lines := chart.Lines{
		Title:    "With investors, each further share pushes the price less",
		Subtitle: fmt.Sprintf("How much higher the price was after %d minutes of buying, in basis points, by how many thousand shares were bought.", usualMinutes),
		X0:       0, DX: usualShares, XTick: 2 * usualShares,
		XLabel: func(x float64) string { return whole(x / 1000) },
		Series: []chart.Series{{Name: "normal", Y: []float64{0}}, {Name: "investors", Y: []float64{0}}, {Name: "Formula from the Tokyo Stock Exchange", Y: []float64{0}}},
	}
	for shares := int64(usualShares); shares <= mostShares; shares += usualShares {
		held := math.NaN()
		if bought := normal[plan{shares: shares, minutes: usualMinutes}]; bought != nil {
			held = Average(bought, moved(usualMinutes)).Mean
		}
		for i, y := range []float64{held, usual.pushed(shares).Mean, formula(shares)} {
			lines.Series[i].Y = append(lines.Series[i].Y, y)
		}
	}
	if err := r.image("push.svg", lines.SVG(), lines.Title); err != nil {
		return err
	}
	r.p("The line for `normal` ends at %s shares, because its value traders cannot sell many more. Each may hold at most 20,000 shares, long or short.\n", format.Thousands(manyShares))
	r.p("| Shares bought in %d minutes | `normal` (bp) | `investors` (bp) | Formula (bp) |\n|---:|---:|---:|---:|", usualMinutes)
	least, most := math.Inf(1), 0.0
	for _, shares := range []int64{fewShares, usualShares, manyShares, mostShares} {
		held := "–"
		if bought := normal[plan{shares: shares, minutes: usualMinutes}]; bought != nil {
			held = show("%.1f", Average(bought, moved(usualMinutes)))
		}
		r.p("| %s | %s | %s | %.1f |", format.Thousands(shares), held, show("%.1f", usual.pushed(shares)), formula(shares))
		if shares > fewShares {
			reached := 100 * usual.pushed(shares).Mean / formula(shares)
			least, most = min(least, reached), max(most, reached)
		}
	}
	r.p("\nThe formula comes from [the study of the Tokyo Stock Exchange](https://arxiv.org/abs/2411.13965). It says that an order pushes the price by 0.842 times the range of the day, from its lowest to its highest price, times the order's part of the day's trading to the power of 0.489. That is almost the square root. From %s shares up, the push among investors was %.0f%% to %.0f%% of what this formula gives.\n",
		format.Thousands(usualShares), least, most)
	r.p("%s\n", limitsVerdict(
		usual.growth(fewShares, usualShares, usual.settled, usual.days), usual.growth(manyShares, mostShares, usual.settled, usual.days),
		100*part(manyShares), Average(days, Profit(sim.KindMaker))))
	return nil
}

// investorVerdict says how many times as far ten times as many shares pushed the price,
// and whether that is as in real markets. By the exponents that Mastromatteo, Tóth and
// Bouchaud sum up, 0.4 to 0.7, it is 2.5 to 5 times there.
func investorVerdict(times Estimate) string {
	text := fmt.Sprintf("Among investors who keep their price to themselves, ten times as many shares pushed the price %s times as far.", show("%.1f", times))
	if times.Mean < math.Pow(10, 0.4) || times.Mean > math.Pow(10, 0.7) {
		text += " That is still not as in real markets."
	}
	return text + " Studies of real markets [found 2.5 to 5 times](https://arxiv.org/abs/1311.6262)."
}

// gapVerdict says whether it matters that investors have traded before. day is the
// first that counts as settled.
func gapVerdict(first, settled Estimate, day int) string {
	text := fmt.Sprintf("On the first day, ten times as many shares pushed the price %s times as far, and from day %d on %s times.", show("%.1f", first), day, show("%.1f", settled))
	if direction(Estimate{first.Mean - settled.Mean, math.Hypot(first.Err, settled.Err)}) > 0 {
		return text + " So what makes the difference is that few are left close to the price."
	}
	return text + " So it makes no clear difference that few are left close to the price."
}

// firmVerdict is about investors who never change their mind.
func firmVerdict(times Estimate) string {
	text := fmt.Sprintf("If investors never change their mind, it is %s times.", show("%.2f", times))
	if direction(Estimate{times.Mean - math.Pow(10, 0.4), times.Err}) < 0 {
		text += " Then nobody new ever waits close to the price, and beyond the gap there are at once as many as anywhere else. A large order runs into them as into a wall."
	}
	return text
}

// limitsVerdict says in what way this market is still unlike a real one. small and
// large are how many times as far 100,000 shares pushed the price as 30,000, and
// 1,000,000 as 300,000. The last of these numbers is some percentage of a day's trading.
func limitsVerdict(small, large Estimate, percentage float64, makers Estimate) string {
	text := "This is still not a copy of a real market."
	if direction(Estimate{small.Mean - large.Mean, math.Hypot(small.Err, large.Err)}) > 0 {
		text += fmt.Sprintf(" The push grows like the square root only for very large orders: 3.3 times as many shares pushed the price %s times as far from 300,000 shares on, but %s times from 30,000 on. The square root of 3.3 is 1.8. [Bucci and others](https://arxiv.org/abs/1811.05230) found both kinds of growth in real markets, but there the square root begins at about 0.1%% of a day's trading, and here at about %.0f%%.", show("%.2f", large), show("%.2f", small), percentage)
	}
	if direction(makers) < 0 {
		text += fmt.Sprintf(" And market makers lose %s a day here, which real ones would not put up with.", show("%.0f", Estimate{-makers.Mean, makers.Err}))
	}
	return text
}

// habitVerdict gives the range of all kinds of investors.
func habitVerdict(crowds []*crowd) string {
	least, most := math.Inf(1), 0.0
	for _, c := range crowds {
		least, most = min(least, c.tenfold().Mean), max(most, c.tenfold().Mean)
	}
	return fmt.Sprintf("A lot. With other habits, or another number of investors, ten times as many shares pushed the price %.1f to %.1f times as far.", least, most)
}
