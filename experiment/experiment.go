// Package experiment runs scenarios many times and summarises them.
package experiment

import (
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

// Repeat runs a scenario with seeds 1 to n, in parallel. change, if not nil,
// adjusts the settings first. Results are in seed order and do not depend on how
// many processors there are.
func Repeat(scenario string, n, seconds int, change func(*sim.Config)) ([]sim.Metrics, error) {
	out := make([]sim.Metrics, n)
	errs := make([]error, n)
	slots := make(chan struct{}, runtime.GOMAXPROCS(0))
	var wg sync.WaitGroup
	for i := range n {
		cfg, err := sim.NewConfig(scenario, uint64(i+1))
		if err != nil {
			return nil, err
		}
		cfg.Seconds = seconds
		if change != nil {
			change(&cfg)
		}
		wg.Go(func() {
			slots <- struct{}{}
			defer func() { <-slots }()
			var s Session
			s, errs[i] = Run(cfg, nil)
			out[i] = s.Metrics
		})
	}
	wg.Wait()
	for _, err := range errs {
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}

// Estimate is an average with its standard error.
type Estimate struct{ Mean, Err float64 }

// Average summarises one number across sessions.
func Average(ms []sim.Metrics, f func(sim.Metrics) float64) Estimate {
	xs := make([]float64, len(ms))
	for i, m := range ms {
		xs[i] = f(m)
	}
	return estimate(xs)
}

// Difference summarises f(a) - f(b) seed by seed. Pairing the runs removes the
// luck they share, because the same seed gives the same news and traders.
func Difference(a, b []sim.Metrics, f func(sim.Metrics) float64) Estimate {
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
