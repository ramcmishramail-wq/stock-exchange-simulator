// Command exchange runs the stock exchange simulator.
package main

import (
	"compress/gzip"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/ramcmishramail-wq/stock-exchange-simulator/engine"
	"github.com/ramcmishramail-wq/stock-exchange-simulator/experiment"
	"github.com/ramcmishramail-wq/stock-exchange-simulator/internal/format"
	"github.com/ramcmishramail-wq/stock-exchange-simulator/journal"
	"github.com/ramcmishramail-wq/stock-exchange-simulator/sim"
)

const usage = `exchange is a stock exchange with simulated traders.

Usage:
  exchange serve    open a live market in your browser and trade in it
  exchange run      play one trading day and print what happened
  exchange compare  run scenarios over many days and compare them
  exchange report   rebuild docs/results.md and its charts
  exchange replay   replay a journal and check that it matches
  exchange bench    measure the speed of the matching engine

Run "exchange <command> -h" for a command's options.
`

type command func(args []string, out io.Writer) error

var commands = map[string]command{
	"serve": serve, "run": run, "compare": compare, "report": report, "replay": replay, "bench": bench,
}

func main() {
	if len(os.Args) < 2 || commands[os.Args[1]] == nil {
		fmt.Fprint(os.Stderr, usage)
		if len(os.Args) == 2 && (os.Args[1] == "help" || os.Args[1] == "-h" || os.Args[1] == "--help") {
			return
		}
		os.Exit(2)
	}
	err := commands[os.Args[1]](os.Args[2:], os.Stdout)
	if errors.Is(err, flag.ErrHelp) {
		return
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "exchange:", err)
		os.Exit(1)
	}
}

// marketFlags adds the options that choose a market.
func marketFlags(fs *flag.FlagSet) func() (sim.Config, error) {
	names, _ := sim.Scenarios()
	scenario := fs.String("scenario", "normal", "one of "+strings.Join(names, ", "))
	seed := fs.Uint64("seed", 1, "random seed; the same seed gives the same day")
	return func() (sim.Config, error) { return sim.NewConfig(*scenario, *seed) }
}

func parse(fs *flag.FlagSet, args []string, operands bool) error {
	if err := fs.Parse(args); err != nil {
		return err
	}
	if !operands && fs.NArg() > 0 {
		return fmt.Errorf("unexpected argument %q", fs.Arg(0))
	}
	return nil
}

func run(args []string, out io.Writer) error {
	fs := flag.NewFlagSet("run", flag.ContinueOnError)
	market := marketFlags(fs)
	minutes := fs.Int("minutes", sim.DaySeconds/60, "length of the trading day")
	path := fs.String("journal", "", "record every order to this file (compressed if it ends in .gz)")
	asJSON := fs.Bool("json", false, "print the numbers as JSON")
	if err := parse(fs, args, false); err != nil {
		return err
	}
	cfg, err := market()
	if err != nil {
		return err
	}
	cfg.Seconds = *minutes * 60
	if cfg.Seconds < cfg.OpenAuction+cfg.CloseAuction+60 {
		return fmt.Errorf("a day needs at least %d minutes, for its opening and closing auctions", (cfg.OpenAuction+cfg.CloseAuction+60+59)/60)
	}
	j, finish, err := create(*path, cfg)
	if err != nil {
		return err
	}
	start := time.Now()
	s, err := experiment.Run(cfg, j)
	if err := errors.Join(err, finish()); err != nil {
		return err
	}
	took := time.Since(start)
	if *asJSON {
		enc := json.NewEncoder(out)
		enc.SetIndent("", "  ")
		return enc.Encode(struct {
			Config  sim.Config  `json:"config"`
			Metrics sim.Metrics `json:"metrics"`
			Digest  string      `json:"digest"`
		}{cfg, s.Metrics, s.Digest})
	}
	m, mids := s.Metrics, s.Recorder.Lasts
	fmt.Fprintf(out, "%s, seed %d, %d minutes of trading simulated in %v\n\n", cfg.Scenario, cfg.Seed, *minutes, took.Round(time.Millisecond))
	w := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	fmt.Fprintf(w, "Close\t%.2f\t(%+.2f%% on the day)\n", mids[len(mids)-1]/100, (mids[len(mids)-1]/sim.StartPrice-1)*100)
	fmt.Fprintf(w, "Volume\t%s shares\tin %s trades\n", format.Thousands(m.Volume), format.Thousands(m.Trades))
	fmt.Fprintf(w, "Average spread\t%.2f bp\t\n", m.QuotedSpread)
	fmt.Fprintf(w, "Cost to trade\t%.2f bp\t(%.2f kept by the other side, %.2f price impact)\n", m.EffectiveSpread, m.RealisedSpread, m.PriceImpact)
	fmt.Fprintf(w, "Volatility\t%.2f%% a day\t\n", m.DailyVol*100)
	fmt.Fprintf(w, "Pricing error\t%.1f bp\t(typical gap from the true value)\n", m.PricingError)
	fmt.Fprintf(w, "Trading halts\t%d\t\n", m.Halts)
	w.Flush()
	fmt.Fprintln(out)
	w = tabwriter.NewWriter(out, 0, 0, 2, ' ', tabwriter.AlignRight)
	fmt.Fprintln(w, "Trader\tCount\tShares\tResting\tProfit\t")
	total := m.VenueIncome
	for _, k := range m.Kinds {
		if k.Kind == sim.KindYou {
			continue
		}
		total += k.Profit
		fmt.Fprintf(w, "%s\t%d\t%s\t%.0f%%\t%.2f\t\n", k.Kind, k.Traders, format.Thousands(k.Volume), k.Passive*100, k.Profit)
	}
	fmt.Fprintf(w, "Exchange fees\t\t\t\t%.2f\t\n", m.VenueIncome)
	fmt.Fprintf(w, "Total\t\t\t\t%.2f\t\n", abs(total))
	w.Flush()
	fmt.Fprintf(out, "\nSession digest %s\n", s.Digest)
	if *path != "" {
		fmt.Fprintf(out, "Journal written to %s\n", *path)
	}
	return nil
}

// abs only removes the sign of a rounding error in the printed total: the exact
// check on whole numbers has already passed.
func abs(x float64) float64 {
	if x < 0 {
		return -x
	}
	return x
}

func compare(args []string, out io.Writer) error {
	fs := flag.NewFlagSet("compare", flag.ContinueOnError)
	seeds := fs.Int("days", 10, "trading days per scenario")
	minutes := fs.Int("minutes", sim.DaySeconds/60, "length of a trading day")
	fs.Usage = func() {
		fmt.Fprintln(fs.Output(), "Usage: exchange compare [options] [scenario ...]")
		fs.PrintDefaults()
	}
	if err := parse(fs, args, true); err != nil {
		return err
	}
	if *seeds < 1 || *minutes < 5 {
		return errors.New("compare needs at least 1 day of 5 minutes")
	}
	names := fs.Args()
	if len(names) == 0 {
		names, _ = sim.Scenarios()
	}
	w := tabwriter.NewWriter(out, 0, 0, 2, ' ', tabwriter.AlignRight)
	fmt.Fprintln(w, "Scenario\tSpread bp\tCost bp\tVolatility %\tPricing error bp\tWorst trade bp\tHalts\tMaker profit\t")
	for _, name := range names {
		ms, err := experiment.Repeat(name, *seeds, *minutes*60, nil)
		if err != nil {
			return err
		}
		cell := func(layout string, f func(sim.Metrics) float64) string {
			e := experiment.Average(ms, f)
			return fmt.Sprintf(layout+" ± "+layout, e.Mean, e.Err)
		}
		fmt.Fprintln(w, strings.Join([]string{
			name,
			cell("%.2f", func(m sim.Metrics) float64 { return m.QuotedSpread }),
			cell("%.2f", func(m sim.Metrics) float64 { return m.EffectiveSpread }),
			cell("%.2f", func(m sim.Metrics) float64 { return m.DailyVol * 100 }),
			cell("%.1f", func(m sim.Metrics) float64 { return m.PricingError }),
			cell("%.0f", func(m sim.Metrics) float64 { return m.WorstTrade }),
			cell("%.1f", func(m sim.Metrics) float64 { return float64(m.Halts) }),
			cell("%.0f", experiment.Profit(sim.KindMaker)),
			"",
		}, "\t"))
	}
	w.Flush()
	fmt.Fprintf(out, "\nAverages over %d days ± one standard error.\n", *seeds)
	return nil
}

func report(args []string, out io.Writer) error {
	fs := flag.NewFlagSet("report", flag.ContinueOnError)
	dir := fs.String("out", "docs", "folder to write to")
	seeds := fs.Int("days", 40, "trading days per scenario")
	if err := parse(fs, args, false); err != nil {
		return err
	}
	if *seeds < 2 {
		return errors.New("a report needs at least 2 days")
	}
	return experiment.Report(*dir, *seeds, func(name string) { fmt.Fprintln(out, "running", name) })
}

func replay(args []string, out io.Writer) error {
	fs := flag.NewFlagSet("replay", flag.ContinueOnError)
	fs.Usage = func() { fmt.Fprintln(fs.Output(), "Usage: exchange replay <journal file>") }
	if err := parse(fs, args, true); err != nil {
		return err
	}
	if fs.NArg() != 1 {
		return errors.New("give one journal file to replay")
	}
	f, err := os.Open(fs.Arg(0))
	if err != nil {
		return err
	}
	defer f.Close()
	var r io.Reader = f
	if strings.HasSuffix(fs.Arg(0), ".gz") {
		if r, err = gzip.NewReader(f); err != nil {
			return err
		}
	}
	kinds := map[engine.EventKind]int64{}
	start := time.Now()
	res, err := journal.Replay(r, func(_ engine.Command, events []engine.Event) {
		for _, e := range events {
			kinds[e.Kind]++
		}
	})
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "Replayed %s commands into %s events, %s of them trades, in %v\n",
		format.Thousands(int64(res.Commands)), format.Thousands(int64(res.Events)),
		format.Thousands(kinds[engine.Traded]), time.Since(start).Round(time.Millisecond))
	fmt.Fprintf(out, "Digest %s\n", res.Digest)
	if !res.Complete {
		fmt.Fprintln(out, "The journal was cut short, so there was no recorded digest to compare with.")
		return nil
	}
	fmt.Fprintln(out, "This matches the recorded session exactly.")
	return nil
}

func bench(args []string, out io.Writer) error {
	fs := flag.NewFlagSet("bench", flag.ContinueOnError)
	market := marketFlags(fs)
	if err := parse(fs, args, false); err != nil {
		return err
	}
	cfg, err := market()
	if err != nil {
		return err
	}
	cfg.Seconds = sim.DaySeconds
	// Record a realistic day first, then time only the engine on it.
	fmt.Fprintln(out, "Recording one trading day...")
	var commands []engine.Command
	pr, pw := io.Pipe()
	go func() {
		_, err := experiment.Run(cfg, journal.NewWriter(pw, cfg.Venue().Engine))
		pw.CloseWithError(err)
	}()
	if _, err := journal.Replay(pr, func(c engine.Command, _ []engine.Event) { commands = append(commands, c) }); err != nil {
		return err
	}
	best := time.Duration(1<<63 - 1)
	for range 5 {
		e := engine.NewEngine(cfg.Venue().Engine)
		start := time.Now()
		for _, c := range commands {
			e.Apply(c)
		}
		best = min(best, time.Since(start))
	}
	fmt.Fprintf(out, "%s commands in %v: %.1f million a second, %d ns each, on one core (best of 5)\n",
		format.Thousands(int64(len(commands))), best.Round(time.Microsecond),
		float64(len(commands))/best.Seconds()/1e6, best.Nanoseconds()/int64(len(commands)))
	return nil
}
