// Package experiment runs scenarios many times and summarises them.
package experiment

import (
	"fmt"
	"math"
	"runtime"
	"sync"

	"github.com/ramcmishramail-wq/stock-exchange-simulator/journal"
	"github.com/ramcmishramail-wq/stock-exchange-simulator/sim"
)

// Session is one finished run.
type Session struct {
	Metrics  sim.Metrics
	Recorder *sim.Recorder
	Digest   string
}

// Run plays a session to the close. j may be nil.
func Run(cfg sim.Config, j *journal.Writer) (Session, error) {
	if err := Check(cfg); err != nil {
		return Session{}, err
	}
	s := sim.New(cfg, j)
	r := sim.Record(s)
	for s.Step() {
		r.Sample()
	}
	if err := s.Venue.Ledger.Check(); err != nil {
		return Session{}, err
	}
	if err := s.Venue.Close(); err != nil {
		return Session{}, err
	}
	return Session{r.Metrics(), r, s.Venue.Digest().String()}, nil
}

// Check refuses a day that would be over before its auctions or its crash.
func Check(cfg sim.Config) error {
	minutes := func(seconds int) int { return (seconds + 59) / 60 }
	if least := cfg.OpenAuction + cfg.CloseAuction + 60; cfg.Seconds < least {
		return fmt.Errorf("a day needs at least %d minutes, for its opening and closing auctions", minutes(least))
	}
	if least := cfg.CrashAt + 300 + cfg.CloseAuction; cfg.CrashShares > 0 && cfg.Seconds < least {
		return fmt.Errorf("the crash on day %d begins after %d minutes, so that day needs at least %d minutes", cfg.Seed, cfg.CrashAt/60, minutes(least))
	}
	return nil
}

// Repeat plays n days of a scenario in parallel, after leaving out the first few.
// The seeds are skip+1 to skip+n. change, if not nil, adjusts the settings of each
// day first. Results are in seed order and do not depend on how many processors
// there are.
func Repeat(scenario string, skip uint64, n, seconds int, change func(*sim.Config)) ([]sim.Metrics, error) {
	out := make([]sim.Metrics, n)
	return out, each(n, func(i int) error {
		cfg, err := sim.NewConfig(scenario, skip+uint64(i+1))
		if err != nil {
			return err
		}
		cfg.Seconds = seconds
		if change != nil {
			change(&cfg)
		}
		s, err := Run(cfg, nil)
		out[i] = s.Metrics
		return err
	})
}

// each calls f with every number below n, on all processors. If some calls fail, it
// returns the error of the lowest number.
func each(n int, f func(i int) error) error {
	errs := make([]error, n)
	slots := make(chan struct{}, runtime.GOMAXPROCS(0))
	var wg sync.WaitGroup
	for i := range n {
		wg.Go(func() {
			slots <- struct{}{}
			defer func() { <-slots }()
			errs[i] = f(i)
		})
	}
	wg.Wait()
	for _, err := range errs {
		if err != nil {
			return err
		}
	}
	return nil
}

// Estimate is an average with its standard error.
type Estimate struct{ Mean, Err float64 }

// Average summarises one number across days.
func Average[Day any](days []Day, f func(Day) float64) Estimate {
	xs := make([]float64, len(days))
	for i, d := range days {
		xs[i] = f(d)
	}
	return estimate(xs)
}

// Difference summarises f(a) - f(b) seed by seed. Pairing the runs removes the
// luck they share, because the same seed gives the same news and traders.
func Difference[Day any](a, b []Day, f func(Day) float64) Estimate {
	xs := make([]float64, len(a))
	for i := range a {
		xs[i] = f(a[i]) - f(b[i])
	}
	return estimate(xs)
}

func estimate(xs []float64) Estimate {
	n := float64(len(xs))
	var sum, sq float64
	for _, x := range xs {
		sum += x
	}
	m := sum / n
	for _, x := range xs {
		sq += (x - m) * (x - m)
	}
	if n < 2 {
		return Estimate{Mean: m}
	}
	return Estimate{m, math.Sqrt(sq / (n - 1) / n)}
}

// Profit returns a function that reads one group's profit.
func Profit(kind sim.Kind) func(sim.Metrics) float64 {
	return func(m sim.Metrics) float64 { return Group(m, kind).Profit }
}

// Group returns the numbers of one kind of trader, or zeros if there are none.
func Group(m sim.Metrics, kind sim.Kind) sim.KindMetrics {
	for _, k := range m.Kinds {
		if k.Kind == kind {
			return k
		}
	}
	return sim.KindMetrics{Kind: kind}
}
