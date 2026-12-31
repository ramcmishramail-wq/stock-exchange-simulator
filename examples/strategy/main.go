// Command strategy tests a trading strategy of your own. It puts a simple trend
// follower into the simulated market for some days and prints how it did. Change
// Act and run it again, or watch it trade in your browser with -watch.
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"os"

	"github.com/ramcmishramail-wq/stock-exchange-simulator/experiment"
	"github.com/ramcmishramail-wq/stock-exchange-simulator/live"
	"github.com/ramcmishramail-wq/stock-exchange-simulator/sim"
	"github.com/ramcmishramail-wq/stock-exchange-simulator/web"
)

// trend buys after a rise, sells after a fall, and closes its position when the
// price stops moving.
type trend struct {
	*sim.Trader
	size   int64   // shares to hold while the price moves
	needed float64 // smallest move worth following, in ticks
	before float64 // the price ten seconds ago
}

// Act is called ten times per simulated second.
func (t *trend) Act() {
	if !t.Every(10) || t.InAuction() {
		return
	}
	move := t.Mid() - t.before
	t.before = t.Mid()
	switch {
	case move >= t.needed:
		t.MoveTo(t.size)
	case move <= -t.needed:
		t.MoveTo(-t.size)
	default:
		t.MoveTo(0)
	}
}

// Clone lets the whole market be copied while the strategy is in it.
func (t *trend) Clone(trader *sim.Trader) sim.Strategy {
	c := *t
	c.Trader = trader
	return &c
}

const name = "Trend follower"

func main() {
	if err := run(os.Args[1:], os.Stdout); err != nil {
		log.Fatal(err)
	}
}

func run(args []string, out io.Writer) error {
	fs := flag.NewFlagSet("strategy", flag.ExitOnError)
	needed := fs.Float64("needed", 2, "smallest move worth following, in ticks of 0.01")
	size := fs.Int64("size", 500, "shares to hold while the price moves")
	days := fs.Int("days", 10, "trading days to play")
	skip := fs.Uint64("skip", 0, "leave out this many days first, to test on days you have not seen")
	scenario := fs.String("scenario", "normal", "market to trade in")
	watch := fs.Bool("watch", false, "watch it trade in your browser instead")
	fs.Parse(args)

	join := func(c *sim.Config) {
		c.Extra = append(c.Extra, sim.Group{
			Kind: name, Count: 1, Limit: 100_000,
			New: func(t *sim.Trader) sim.Strategy {
				return &trend{Trader: t, size: *size, needed: *needed, before: t.Mid()}
			},
		})
	}
	if *watch {
		cfg, err := sim.NewConfig(*scenario, *skip+1)
		if err != nil {
			return err
		}
		join(&cfg)
		ln, err := net.Listen("tcp", "127.0.0.1:8080")
		if err != nil {
			return err
		}
		return web.Serve(ln, live.New(cfg, nil), out)
	}

	if *days < 1 {
		return errors.New("play at least one day")
	}
	results, err := experiment.Repeat(*scenario, *skip, *days, sim.DaySeconds, join)
	if err != nil {
		return err
	}
	var shares, peak int64
	won := 0
	for _, day := range results {
		mine := experiment.Group(day, name)
		shares += mine.Volume
		peak = max(peak, mine.Peak)
		if mine.Profit > 0 {
			won++
		}
	}
	profit := experiment.Average(results, experiment.Profit(name))
	fmt.Fprintf(out, "Profit per day      %.0f ± %.0f\n", profit.Mean, profit.Err)
	fmt.Fprintf(out, "Days with a profit  %d of %d\n", won, *days)
	fmt.Fprintf(out, "Shares traded       %d a day\n", shares/int64(*days))
	if shares > 0 {
		fmt.Fprintf(out, "Profit per share    %.2f ticks\n", profit.Mean*float64(*days)*100/float64(shares))
	}
	fmt.Fprintf(out, "Largest position    %d shares\n", peak)
	return nil
}
