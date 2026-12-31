package main

import (
	"fmt"
	"io"
	"math"
	"os"
	"reflect"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"github.com/ramcmishramail-wq/stock-exchange-simulator/engine"
	"github.com/ramcmishramail-wq/stock-exchange-simulator/experiment"
	"github.com/ramcmishramail-wq/stock-exchange-simulator/sim"
)

func read(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

const guide = "../../docs/your-own-strategy.md"

// The guide shows commands with their output. Run them all again.
func TestGuideShowsRealOutput(t *testing.T) {
	if testing.Short() {
		t.Skip("plays many days")
	}
	if runtime.GOARCH != "amd64" {
		t.Skip("the numbers in the guide come from an amd64 processor")
	}
	blocks := regexp.MustCompile("(?s)```\n\\$ go run ./examples/strategy ([^\n]*)\n(.*?)```").FindAllStringSubmatch(read(t, guide), -1)
	if len(blocks) != 6 {
		t.Fatalf("found %d commands in the guide", len(blocks))
	}
	for _, b := range blocks {
		var out strings.Builder
		if err := run(strings.Fields(b[1]), &out); err != nil {
			t.Fatal(err)
		}
		if out.String() != b[2] {
			t.Errorf("strategy %s printed\n%s\nbut the guide says\n%s", b[1], out.String(), b[2])
		}
	}
}

// watched is the strategy with a record of every decision, one in ten seconds.
type watched struct {
	*trend
	price  []float64 // when it decided
	traded []int64   // the shares it then bought, or sold if negative
	still  []bool    // whether an auction was running
}

func (w *watched) Act() {
	before := w.Position()
	w.trend.Act()
	if w.Every(10) {
		w.price, w.traded, w.still = append(w.price, w.Mid()), append(w.traded, w.Position()-before), append(w.still, w.InAuction())
	}
}

// watch plays the first ten days with the strategy in them.
func watch(t *testing.T, size int64, needed float64) []*watched {
	t.Helper()
	days := make([]*watched, 10)
	_, err := experiment.Repeat("normal", 0, len(days), sim.DaySeconds, func(c *sim.Config) {
		day := c.Seed - 1
		c.Extra = []sim.Group{{Kind: name, Count: 1, Limit: 100_000, New: func(tr *sim.Trader) sim.Strategy {
			days[day] = &watched{trend: &trend{Trader: tr, size: size, needed: needed, before: tr.Mid()}}
			return days[day]
		}}}
	})
	if err != nil {
		t.Fatal(err)
	}
	return days
}

// once makes a single purchase ten minutes into the day.
type once struct {
	*sim.Trader
	shares int64
}

func (o *once) Act() {
	if o.Now() == 600 {
		o.Send(engine.Command{Side: engine.Buy, Type: engine.Market, Qty: o.shares})
	}
}

// The guide explains why the strategy wins and loses with three more numbers.
func TestGuideExplainsWithRealNumbers(t *testing.T) {
	if testing.Short() {
		t.Skip("plays many days")
	}
	if runtime.GOARCH != "amd64" {
		t.Skip("the numbers in the guide come from an amd64 processor")
	}
	text := strings.Join(strings.Fields(read(t, guide)), " ")
	says := func(pattern string, got float64) {
		t.Helper()
		m := regexp.MustCompile(pattern).FindStringSubmatch(text)
		if m == nil {
			t.Errorf("the guide no longer says %q, but the number is %.1f", pattern, got)
			return
		}
		if want, _ := strconv.ParseFloat(m[1], 64); math.Abs(got-want) > 0.5 {
			t.Errorf("the guide says %q, but the number is %.1f", m[0], got)
		}
	}

	same, all := 0, 0
	for _, day := range watch(t, 0, 2) { // without shares, so that its own trades do not count
		for i := 1; i+1 < len(day.price); i++ {
			move, next := day.price[i]-day.price[i-1], day.price[i+1]-day.price[i]
			if day.still[i-1] || day.still[i] || day.still[i+1] || math.Abs(move) < 2 || next == 0 {
				continue
			}
			all++
			if move*next > 0 {
				same++
			}
		}
	}
	says(`the next move goes the same way (\d+)% of the time`, 100*float64(same)/float64(all))

	push, trades := 0.0, 0
	for _, day := range watch(t, 20_000, 10) {
		for i := range len(day.price) - 1 {
			if move := day.price[i+1] - day.price[i]; day.traded[i] >= 15_000 {
				push, trades = push+move, trades+1
			} else if day.traded[i] <= -15_000 {
				push, trades = push-move, trades+1
			}
		}
	}
	says(`each of its trades pushes the price by about (\d+) ticks`, push/float64(trades))

	push = 0
	for seed := range uint64(40) {
		after := func(shares int64) float64 {
			cfg, err := sim.NewConfig("normal", seed+1)
			if err != nil {
				t.Fatal(err)
			}
			cfg.Extra = []sim.Group{{Kind: name, Count: 1, Limit: 100_000, New: func(tr *sim.Trader) sim.Strategy { return &once{tr, shares} }}}
			s := sim.New(cfg, nil)
			for s.Second() < 610 {
				s.Step()
			}
			return s.Mid()
		}
		push += (after(20_000) - after(0)) / 40
	}
	says(`a single purchase of that size moves the price by about (\d+) ticks`, push)
}

func TestSkipLeavesOutDays(t *testing.T) {
	results := func(args ...string) string {
		var out strings.Builder
		if err := run(args, &out); err != nil {
			t.Fatal(err)
		}
		return out.String()
	}
	// Day 2 alone is what is left of the first two days without day 1.
	cfg, err := sim.NewConfig("flash-crash", 2)
	if err != nil {
		t.Fatal(err)
	}
	cfg.Seconds = sim.DaySeconds
	cfg.Extra = []sim.Group{{Kind: name, Count: 1, Limit: 100_000, New: func(tr *sim.Trader) sim.Strategy {
		return &trend{Trader: tr, size: 500, needed: 10, before: tr.Mid()}
	}}}
	day, err := experiment.Run(cfg, nil)
	if err != nil {
		t.Fatal(err)
	}
	want := fmt.Sprintf("Profit per day      %.0f ± 0\n", experiment.Group(day.Metrics, name).Profit)
	if got := results("-scenario", "flash-crash", "-needed", "10", "-days", "1", "-skip", "1"); !strings.HasPrefix(got, want) {
		t.Errorf("got\n%s\nwant it to begin with %s", got, want)
	}
	if err := run([]string{"-days", "0"}, io.Discard); err == nil {
		t.Error("no days at all were accepted")
	}
}

func TestGuideShowsTheRealCode(t *testing.T) {
	program, blocks := read(t, "main.go"), 0
	for _, code := range regexp.MustCompile("(?s)```go\n(.*?)```").FindAllStringSubmatch(read(t, guide), -1) {
		if !strings.Contains(code[1], "trend)") { // not about this strategy
			continue
		}
		blocks++
		for _, part := range strings.SplitAfter(code[1], "\n}\n") {
			if part = strings.TrimSpace(part); !strings.Contains(program, part) {
				t.Errorf("the program does not contain this part of the guide:\n%s", part)
			}
		}
	}
	if blocks != 2 {
		t.Errorf("the guide shows %d parts of the strategy", blocks)
	}
}

func TestStrategyCanBeCopied(t *testing.T) {
	cfg, err := sim.NewConfig("normal", 1)
	if err != nil {
		t.Fatal(err)
	}
	cfg.Extra = []sim.Group{{Kind: name, Count: 1, Limit: 100_000, New: func(tr *sim.Trader) sim.Strategy {
		return &trend{Trader: tr, size: 500, needed: 2, before: tr.Mid()}
	}}}
	s := sim.New(cfg, nil)
	play := func(s *sim.Sim, second int64) string {
		for s.Second() < second {
			s.Step()
		}
		return s.Venue.Digest().String()
	}
	play(s, 905) // between two decisions
	twin, err := s.Clone()
	if err != nil {
		t.Fatal(err)
	}
	if play(twin, 1800) != play(s, 1800) {
		t.Error("the copy went on differently")
	}
}

func TestGuideNamesEveryMethod(t *testing.T) {
	text := read(t, guide)
	trader := reflect.TypeFor[*sim.Trader]()
	for i := range trader.NumMethod() {
		if name := trader.Method(i).Name; !strings.Contains(text, "`"+name+"`") {
			t.Errorf("the guide does not mention %s", name)
		}
	}
}
