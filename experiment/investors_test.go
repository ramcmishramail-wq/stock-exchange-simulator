package experiment

import (
	"math"
	"testing"
)

func TestTokyoFormula(t *testing.T) {
	// 1% of a day's trading, on a day with a range of 200 bp: 0.842 * 200 * 0.01^0.489.
	if got := tokyo(0.01, 200); math.Abs(got-17.715) > 0.001 {
		t.Errorf("%v bp", got)
	}
	if ten := tokyo(0.1, 200) / tokyo(0.01, 200); math.Abs(ten-3.083) > 0.001 {
		t.Errorf("ten times as many shares push the price %v times as far", ten)
	}
}

// This is why the scenario exists, so a change that breaks it should be noticed: within
// some days the market makes a gap around the price by itself, and then large orders push
// the price less for each share.
func TestInvestorsMakeLargeOrdersCheaper(t *testing.T) {
	if testing.Short() {
		t.Skip("plays many days")
	}
	const markets, days = 4, 5
	r := &report{progress: func(string) {}}
	two := []int64{usualShares, mostShares}
	firm, usual := &crowd{waver: 0, accounts: 20, late: two}, &crowd{waver: 50, accounts: 20, early: two, late: two}
	if err := r.inARow([]*crowd{firm, usual}, markets, days); err != nil {
		t.Fatal(err)
	}
	first, later := usual.growth(usualShares, mostShares, 0, 1).Mean, usual.tenfold().Mean
	if first < 5 || later > 5.5 || later > 0.85*first {
		t.Errorf("ten times as many shares pushed the price %.1f times as far on the first day, and %.1f times later", first, later)
	}
	if never := firm.tenfold().Mean; never > 2.5 {
		t.Errorf("among investors who never change their mind it was %.1f times", never)
	}

	// The shares in mind at a distance of some steps, and in the book.
	at := func(in func(shape) [2*mindSteps + 1]float64, from, to int) (total float64) {
		for _, d := range usual.shapes {
			shares := in(d)
			for i := from; i <= to; i++ {
				total += (shares[mindSteps+i] + shares[mindSteps-i]) / markets
			}
		}
		return total
	}
	minds := func(d shape) [2*mindSteps + 1]float64 { return d.minds }
	book := func(d shape) [2*mindSteps + 1]float64 { return d.book }
	if near, far := at(minds, 1, 5), at(minds, 21, 25); near > far/4 || near == 0 {
		t.Errorf("investors have %.0f shares in mind close to the price, and %.0f further away", near, far)
	}
	if near, far := at(book, 1, 5), at(book, 21, 25); near < 20*far || near == 0 {
		t.Errorf("the order book shows %.0f shares close to the price, and %.0f further away", near, far)
	}
}

func TestGrowth(t *testing.T) {
	c := crowd{days: 4, settled: 2, push: map[int64][][]float64{
		usualShares: {{1, 2, 3, 5}, {1, 4, 5, 7}}, // the average of the last two days is 4 and 6
		mostShares:  {{8, 6, 6, 10}, {10, 9, 8, 16}},
	}}
	if got := c.pushed(usualShares); got.Mean != 5 || math.Abs(got.Err-1) > 1e-12 {
		t.Errorf("pushed %+v", got)
	}
	if got := c.tenfold(); got.Mean != 2 || got.Err > 1e-12 { // twice as far in both markets
		t.Errorf("tenfold %+v", got)
	}
	if got := c.growth(usualShares, mostShares, 0, 1); got.Mean != 9 || got.Err != 1 {
		t.Errorf("on the first day %+v", got)
	}
}

func TestInvestorVerdicts(t *testing.T) {
	const studies = " Studies of real markets [found 2.5 to 5 times](https://arxiv.org/abs/1311.6262)."
	for _, c := range []struct{ got, want string }{
		{investorVerdict(Estimate{3.8, 0.1}), "Among investors who keep their price to themselves, ten times as many shares pushed the price 3.8 ± 0.1 times as far." + studies},
		{investorVerdict(Estimate{7, 0.2}), "Among investors who keep their price to themselves, ten times as many shares pushed the price 7.0 ± 0.2 times as far. That is still not as in real markets." + studies},
		{gapVerdict(Estimate{6.5, 0.4}, Estimate{3.8, 0.1}, 6), "On the first day, ten times as many shares pushed the price 6.5 ± 0.4 times as far, and from day 6 on 3.8 ± 0.1 times. So what makes the difference is that few are left close to the price."},
		{gapVerdict(Estimate{4, 0.4}, Estimate{3.8, 0.1}, 6), "On the first day, ten times as many shares pushed the price 4.0 ± 0.4 times as far, and from day 6 on 3.8 ± 0.1 times. So it makes no clear difference that few are left close to the price."},
		{firmVerdict(Estimate{1.65, 0.03}), "If investors never change their mind, it is 1.65 ± 0.03 times. Then nobody new ever waits close to the price, and beyond the gap there are at once as many as anywhere else. A large order runs into them as into a wall."},
		{firmVerdict(Estimate{2.4, 0.1}), "If investors never change their mind, it is 2.40 ± 0.10 times."},
		{limitsVerdict(Estimate{2.85, 0.08}, Estimate{1.87, 0.02}, 3.8, Estimate{-24_000, 2_000}), "This is still not a copy of a real market. The push grows like the square root only for very large orders: 3.3 times as many shares pushed the price 1.87 ± 0.02 times as far from 300,000 shares on, but 2.85 ± 0.08 times from 30,000 on. The square root of 3.3 is 1.8. [Bucci and others](https://arxiv.org/abs/1811.05230) found both kinds of growth in real markets, but there the square root begins at about 0.1% of a day's trading, and here at about 4%. And market makers lose 24,000 ± 2,000 a day here, which real ones would not put up with."},
		{limitsVerdict(Estimate{1.9, 0.08}, Estimate{1.87, 0.02}, 3.8, Estimate{1_000, 2_000}), "This is still not a copy of a real market."},
		{habitVerdict([]*crowd{among(1, 1.7), among(1, 3.8), among(10, 58)}), "A lot. With other habits, or another number of investors, ten times as many shares pushed the price 1.7 to 5.8 times as far."},
	} {
		if c.got != c.want {
			t.Errorf("got  %s\nwant %s", c.got, c.want)
		}
	}
}

// among makes investors among whom the usual order and one ten times as large pushed
// the price this far.
func among(usual, most float64) *crowd {
	return &crowd{days: 1, push: map[int64][][]float64{usualShares: {{usual}, {usual}}, mostShares: {{most}, {most}}}}
}
