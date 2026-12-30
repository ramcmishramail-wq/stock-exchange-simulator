package experiment

import (
	"math"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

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
	for _, name := range []string{"crash.svg", "day.svg", "profit.svg"} {
		if info, err := os.Stat(filepath.Join(dir, "images", name)); err != nil || info.Size() == 0 {
			t.Errorf("%s is missing or empty", name)
		}
	}
}
