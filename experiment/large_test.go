package experiment

import (
	"math"
	"slices"
	"strings"
	"testing"

	"github.com/ramcmishramail-wq/stock-exchange-simulator/algo"
	"github.com/ramcmishramail-wq/stock-exchange-simulator/engine"
)

func TestDaysAreTheSameUntilTheBuyingBegins(t *testing.T) {
	without, with := plan{}.play(1, buyDay), plan{shares: 20_000, minutes: 5}.play(1, buyDay)
	if !slices.Equal(without.prices[:buyFrom], with.prices[:buyFrom]) {
		t.Error("the days differ before the buying begins")
	}
	if slices.Equal(without.prices, with.prices) {
		t.Error("the buying changed nothing")
	}
	if with.Fills[0].Time < buyFrom || with.Done != 20_000 || without.Done != 0 {
		t.Errorf("%d shares were bought from second %v on, and %d without a plan", with.Done, with.Fills[0].Time, without.Done)
	}
	p := compare(with, without)
	if p.cost <= 0 || p.took > 300 || p.moved[buyFrom-1] != 0 {
		t.Errorf("cost %v bp, took %v seconds, moved %v bp before it began", p.cost, p.took, p.moved[buyFrom-1])
	}
	if same := compare(with, outcome{prices: with.prices}); slices.Max(same.moved) != 0 {
		t.Error("a day differs from itself")
	}
}

func TestCompare(t *testing.T) {
	flat := func(price float64) []float64 {
		return slices.Repeat([]float64{price}, buyDay)
	}
	without, with := outcome{prices: flat(10_000)}, outcome{prices: flat(10_010), fees: 200, halts: 2}
	without.prices[buyFrom+58] = 10_020 // one minute later, when the second trade happens
	with.Work = &algo.Work{Order: algo.Order{Side: engine.Buy, Shares: 200}, Done: 200, Arrival: 10_000,
		Fills: []algo.Fill{{Time: buyFrom, Price: 10_010, Qty: 100}, {Time: buyFrom + 59, Price: 10_030, Qty: 100}}}
	p := compare(with, without)
	// They paid 1,001,000 + 1,003,000 + 200 for what cost 1,000,000 + 1,002,000
	// without them, and 2,000,000 when they began.
	for _, c := range []struct {
		what      string
		got, want float64
	}{
		{"cost", p.cost, 2200.0 / 2_002_000 * 1e4},
		{"drift", p.drift, 2000.0 / 2_000_000 * 1e4},
		{"took", p.took, 59},
		{"halts", p.halts, 2},
		{"moved", moved(5)(p), 10},
	} {
		if math.Abs(c.got-c.want) > 1e-9 {
			t.Errorf("%s is %v, want %v", c.what, c.got, c.want)
		}
	}
}

func TestRatio(t *testing.T) {
	days := func(xs ...float64) (out []purchase) {
		for _, x := range xs {
			out = append(out, purchase{cost: x})
		}
		return out
	}
	// Every day three times as much, however different the days are.
	if r := ratio(days(3, 30, 300), days(1, 10, 100), cost); math.Abs(r.Mean-3) > 1e-12 || r.Err > 1e-12 {
		t.Errorf("%+v", r)
	}
	// With the same number below every day, the error is that of the average.
	r, a := ratio(days(1, 2, 3, 4), days(2, 2, 2, 2), cost), estimate([]float64{0.5, 1, 1.5, 2})
	if math.Abs(r.Mean-a.Mean) > 1e-12 || math.Abs(r.Err-a.Err) > 1e-12 {
		t.Errorf("got %+v, want %+v", r, a)
	}
}

func TestLargeOrderVerdicts(t *testing.T) {
	for _, c := range []struct{ got, want string }{
		{hurryVerdict(Estimate{50, 2}, Estimate{4, 0.1}, Estimate{-46, 2}, 40),
			"Taking an hour cost 92% less than buying as fast as possible. But the price also moves by itself in that hour. For better or worse, that typically changed the average price by 10 times what the slow order cost."},
		{hurryVerdict(Estimate{50, 2}, Estimate{25, 1}, Estimate{-25, 2}, 40), "Taking an hour cost 50% less than buying as fast as possible."},
		{hurryVerdict(Estimate{5, 2}, Estimate{4, 2}, Estimate{-1, 2}, 40), "Taking an hour was no cheaper than buying as fast as possible."},
		{fadeVerdict(Estimate{9, 1}, Estimate{2, 1}), "When the order over 20 minutes ended, it had pushed the price up by 9.0 ± 1.0 bp. An hour later nothing clear was left of that (2.0 ± 1.0 bp)."},
		{fadeVerdict(Estimate{9, 1}, Estimate{4, 1}), "When the order over 20 minutes ended, it had pushed the price up by 9.0 ± 1.0 bp. An hour later 4.0 ± 1.0 bp of that was left."},
	} {
		if c.got != c.want {
			t.Errorf("got  %s\nwant %s", c.got, c.want)
		}
	}
	for _, c := range []struct {
		times Estimate
		says  string
	}{{Estimate{8, 1}, "too expensive"}, {Estimate{1.5, 0.2}, "too cheap"}, {Estimate{3.5, 0.5}, ""}} {
		_, real := sizeVerdict(c.times)
		if says := strings.Contains(real, "too "); says != (c.says != "") || !strings.Contains(real, c.says) {
			t.Errorf("%+v: %s", c.times, real)
		}
	}
}
