package experiment

import (
	"math"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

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
		ms, err := Repeat("busy", 4, 600, nil)
		if err != nil {
			t.Fatal(err)
		}
		return ms
	}
	if !reflect.DeepEqual(run(1), run(4)) {
		t.Fatal("results changed with the number of processors")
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

func TestStayVerdict(t *testing.T) {
	days := func(worst ...float64) (out []sim.Metrics) {
		for _, w := range worst {
			out = append(out, sim.Metrics{WorstTrade: w})
		}
		return out
	}
	none, deep := days(400, 401, 402), days(900, 901, 902)
	better, same, worse := days(200, 202, 201), days(405, 396, 402), days(500, 502, 501)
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
	for _, name := range []string{"crash.svg", "day.svg", "learning.svg", "profit.svg", "speed.svg"} {
		if info, err := os.Stat(filepath.Join(dir, "images", name)); err != nil || info.Size() == 0 {
			t.Errorf("%s is missing or empty", name)
		}
	}
}
