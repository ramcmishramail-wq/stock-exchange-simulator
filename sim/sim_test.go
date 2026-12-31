package sim

import (
	"bytes"
	"fmt"
	"math"
	"reflect"
	"slices"
	"testing"

	"github.com/ramcmishramail-wq/stock-exchange-simulator/engine"
	"github.com/ramcmishramail-wq/stock-exchange-simulator/journal"
)

const hour = 3600

func config(t testing.TB, name string, seed uint64, seconds int) Config {
	t.Helper()
	c, err := NewConfig(name, seed)
	if err != nil {
		t.Fatal(err)
	}
	c.Seconds = seconds
	return c
}

func play(t testing.TB, c Config) (*Sim, Metrics) {
	t.Helper()
	s := New(c, nil)
	r := Record(s)
	for s.Step() {
		r.Sample()
	}
	return s, r.Metrics()
}

func TestSameSeedSameDay(t *testing.T) {
	for _, scenario := range []string{"flash-crash", "investors"} {
		digest := func(seed uint64) string {
			s, _ := play(t, config(t, scenario, seed, hour))
			return s.Venue.Digest().String()
		}
		first := digest(1)
		if digest(1) != first {
			t.Errorf("%s: the same seed gave two different days", scenario)
		}
		if digest(2) == first {
			t.Errorf("%s: two seeds gave the same day", scenario)
		}
	}
}

func TestEveryScenarioBalances(t *testing.T) {
	names, _ := Scenarios()
	for _, name := range names {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s, m := play(t, config(t, name, 3, hour))
			if err := s.Venue.Ledger.Check(); err != nil {
				t.Fatal(err)
			}
			if !s.Closed() || s.Venue.Engine.Phase() != engine.Continuous {
				t.Error("the session did not close cleanly")
			}
			for _, a := range s.Venue.Ledger.Accounts() {
				if limit := s.Venue.Limit(a.Owner); abs(a.Position) > limit {
					t.Errorf("%s %d holds %d, over the limit of %d", s.KindOf(a.Owner), a.Owner, a.Position, limit)
				}
			}
			var profit float64
			for _, k := range m.Kinds {
				profit += k.Profit
			}
			if total := profit + m.VenueIncome; math.Abs(total) > 0.01 {
				t.Errorf("profits and fees add up to %v", total)
			}
			if d := m.EffectiveSpread - m.RealisedSpread - m.PriceImpact; math.Abs(d) > 1e-6 {
				t.Errorf("effective spread is not realised spread plus impact: off by %v", d)
			}
		})
	}
}

// A trader's strategy should never send something the venue has to refuse, apart
// from a quote that the market moved through while it was being placed.
func TestTradersSendValidOrders(t *testing.T) {
	for _, name := range []string{"normal", "investors", "flash-crash"} {
		s := New(config(t, name, 1, hour), nil)
		s.Venue.Listen(func(events []engine.Event) {
			for _, e := range events {
				if e.Kind == engine.Rejected && e.Reason != engine.WouldCross {
					t.Fatalf("%s: %s sent an order that was refused: %s", name, s.KindOf(e.Owner), e.Reason)
				}
			}
		})
		for s.Step() {
		}
	}
}

func TestNormalMarketIsHealthy(t *testing.T) {
	_, m := play(t, config(t, "normal", 5, 2*hour))
	check := func(name string, got, lo, hi float64) {
		if got < lo || got > hi {
			t.Errorf("%s is %.3g, expected %.3g to %.3g", name, got, lo, hi)
		}
	}
	check("quoted spread", m.QuotedSpread, 1, 4)
	check("pricing error", m.PricingError, 0, 20)
	check("daily volatility", m.DailyVol, 0.005, 0.03)
	check("time without a bid or an ask", m.OneSided, 0, 0.01)
	check("halts", float64(m.Halts), 0, 0)
	if m.Trades == 0 || m.TopSize == 0 {
		t.Error("nothing traded")
	}
}

func TestMakersStepAwayWhenThePriceMovesTooFast(t *testing.T) {
	// fewest is the smallest number of makers with orders in the book at any
	// time in a crash.
	fewest := func(panicBps float64) int {
		c := config(t, "flash-crash-no-halt", 1, hour)
		c.PanicBps = panicBps
		least := c.Makers
		s := New(c, nil)
		for s.Step() {
			if s.Second() < int64(c.CrashAt) || s.step%StepsPerSecond != 0 || s.auction() {
				continue
			}
			quoting := 0
			for owner, kind := range s.kinds {
				if kind == KindMaker && len(s.Venue.Engine.OrdersOf(owner)) > 0 {
					quoting++
				}
			}
			least = min(least, quoting)
		}
		return least
	}
	if n := fewest(200); n != 0 {
		t.Errorf("%d makers kept quoting through the crash", n)
	}
	if n := fewest(0); n != 4 {
		t.Errorf("only %d of 4 makers kept quoting although they never step away", n)
	}
}

// This is the headline result, so a change that breaks it should be noticed.
func TestHaltsSoftenTheCrash(t *testing.T) {
	const seeds = 4
	var none, visible float64
	for seed := range uint64(seeds) {
		_, a := play(t, config(t, "flash-crash-no-halt", seed+1, hour))
		_, b := play(t, config(t, "flash-crash", seed+1, hour))
		if a.Halts != 0 || b.Halts == 0 {
			t.Fatalf("seed %d: %d halts with halts off, %d with halts on", seed+1, a.Halts, b.Halts)
		}
		none, visible = none+a.WorstTrade/seeds, visible+b.WorstTrade/seeds
	}
	if visible > 0.75*none {
		t.Errorf("worst trade was %.0f bp below value with halts and %.0f bp without", visible, none)
	}
}

func TestJournalOfAWholeSession(t *testing.T) {
	c := config(t, "flash-crash", 2, hour)
	var buf bytes.Buffer
	s := New(c, journal.NewWriter(&buf, c.Venue().Engine))
	for s.Step() {
	}
	if err := s.Venue.Close(); err != nil {
		t.Fatal(err)
	}
	res, err := journal.Replay(&buf, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !res.Complete || res.Digest != s.Venue.Digest().String() {
		t.Error("the replay is not the session that was recorded")
	}
}

func TestBuyers(t *testing.T) {
	s := New(config(t, "normal", 1, hour), nil)
	you, other := s.You(), s.traders[You+1] // a market maker
	if part := you.Buyers(); part != 0.5 {
		t.Errorf("%v before anyone has placed an order", part)
	}
	for s.Second() < 600 {
		s.Step()
	}
	bids, asks := you.Depth(1)
	here, there := float64(bids[0].Qty), float64(asks[0].Qty)
	if got, want := you.Buyers(), here/(here+there); got != want {
		t.Errorf("%v of the waiting shares are for buying, want %v", got, want)
	}
	// Your own shares count for everyone but you, and hidden ones for nobody.
	you.Send(engine.Command{Side: engine.Buy, Price: bids[0].Price, Qty: 5_000, Display: 700})
	if got, want := you.Buyers(), here/(here+there); got != want {
		t.Errorf("with an order of your own it is %v, want %v", got, want)
	}
	shown := 0.0
	for _, o := range other.Orders() {
		if o.Side == engine.Buy && o.Price == bids[0].Price {
			here -= float64(o.Shown)
		}
		if o.Side == engine.Sell && o.Price == asks[0].Price {
			there -= float64(o.Shown)
		}
		shown += float64(o.Shown)
	}
	if got, want := other.Buyers(), (here+700)/(here+700+there); got != want || shown == 0 {
		t.Errorf("a market maker, with %v shares in the book, sees %v, want %v", shown, got, want)
	}
}

func TestNewsReachesThePrice(t *testing.T) {
	run := func(bps float64) float64 {
		s := New(config(t, "normal", 4, 0), nil)
		for range 10 * 60 * StepsPerSecond {
			s.Step()
		}
		s.News(bps)
		for range 10 * 60 * StepsPerSecond {
			s.Step()
		}
		return s.Mid()
	}
	calm := run(0)
	if up := run(100) / calm; up < 1.007 || up > 1.013 {
		t.Errorf("news worth +1%% moved the price by %.2f%%", (up-1)*100)
	}
	if down := run(-100) / calm; down < 0.987 || down > 0.993 {
		t.Errorf("news worth -1%% moved the price by %.2f%%", (down-1)*100)
	}
}

func TestFastTraderMakesPricesMoreAccurate(t *testing.T) {
	const seeds = 3
	var slow, fast Metrics
	for seed := range uint64(seeds) {
		_, a := play(t, config(t, "normal", seed+1, 2*hour))
		_, b := play(t, config(t, "fast-trader", seed+1, 2*hour))
		slow.PricingError += a.PricingError
		slow.ReturnACF += a.ReturnACF
		fast.PricingError += b.PricingError
		fast.ReturnACF += b.ReturnACF
		for _, k := range b.Kinds {
			if k.Kind == KindFast && (k.Traders != 1 || k.Profit <= 0) {
				t.Errorf("seed %d: %d fast traders earned %.0f", seed+1, k.Traders, k.Profit)
			}
		}
	}
	if fast.PricingError > 0.85*slow.PricingError {
		t.Errorf("the pricing error was %.1f bp with a fast trader and %.1f without", fast.PricingError/seeds, slow.PricingError/seeds)
	}
	if fast.ReturnACF > 0.7*slow.ReturnACF {
		t.Errorf("the return autocorrelation was %.2f with a fast trader and %.2f without", fast.ReturnACF/seeds, slow.ReturnACF/seeds)
	}
}

// Comparing two scenarios day by day only makes sense if the same seed gives them
// the same news.
func TestScenariosShareTheNews(t *testing.T) {
	values := func(name string) []float64 {
		s := New(config(t, name, 7, hour), nil)
		r := Record(s)
		for s.Step() {
			r.Sample()
		}
		return r.Values
	}
	want := values("normal")
	for _, name := range []string{"no-makers", "fast-trader", "investors", "flash-crash"} {
		if !slices.Equal(values(name), want) {
			t.Errorf("%s has its own news", name)
		}
	}
}

func TestDump(t *testing.T) {
	s := New(config(t, "normal", 1, 0), nil)
	for range 5 * 60 * StepsPerSecond {
		s.Step()
	}
	s.Dump(20_000, 1000)
	s.Dump(10_000, 1000)
	for range 5 * 60 * StepsPerSecond {
		s.Step()
	}
	for _, k := range s.ByKind() {
		if k.Kind == KindSeller {
			if k.Position != -30_000 || k.Traders != 1 {
				t.Fatalf("seller sold %d with %d accounts, want 30,000 with 1", -k.Position, k.Traders)
			}
			return
		}
	}
	t.Fatal("no seller appeared")
}

// Once, market makers never stepped away in a crash, because the setting for it
// was never filled in. So every setting must be filled in, and must matter.
func TestEverySettingIsFilledInAndMatters(t *testing.T) {
	offOnPurpose := []string{"BlindAuctions", "Fast", "Investors"}
	base := config(t, "flash-crash", 1, hour)
	result := func(c Config) string {
		s, m := play(t, c)
		return fmt.Sprint(s.Venue.Digest(), m)
	}
	want := result(base)
	var visit func(name string, field func(*Config) reflect.Value)
	visit = func(name string, field func(*Config) reflect.Value) {
		v := field(&base)
		if v.Kind() == reflect.Struct {
			for i := range v.NumField() {
				visit(name+v.Type().Field(i).Name, func(c *Config) reflect.Value { return field(c).Field(i) })
			}
			return
		}
		if name == "Scenario" || name == "Extra" { // a name, and other people's traders
			return
		}
		if v.IsZero() && !slices.Contains(offOnPurpose, name) {
			t.Errorf("%s is not filled in", name)
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			changed, want := base, want
			if name == "WaverBps" || name == "PastDays" { // they matter to investors alone
				changed.Investors = 20
				want = result(changed)
			}
			switch v := field(&changed); v.Kind() {
			case reflect.Bool:
				v.SetBool(!v.Bool())
			case reflect.Int, reflect.Int64:
				v.SetInt(2*v.Int() + 1)
			case reflect.Uint64:
				v.SetUint(2*v.Uint() + 1)
			case reflect.Float64:
				v.SetFloat(10 * v.Float())
			default:
				t.Fatalf("this test does not know how to change a %s", v.Kind())
			}
			if result(changed) == want {
				t.Error("changing it changed nothing")
			}
		})
	}
	visit("", func(c *Config) reflect.Value { return reflect.ValueOf(c).Elem() })
}

// The price band is centred on the average trade price of the last five minutes.
func TestPriceBandFollowsTheMarket(t *testing.T) {
	s := New(config(t, "busy", 2, 0), nil)
	type trade struct {
		second     int64
		value, qty float64
	}
	var trades []trade
	s.Venue.Listen(func(events []engine.Event) {
		for _, e := range events {
			if e.Kind == engine.Traded {
				trades = append(trades, trade{s.Second(), float64(e.Price * e.Qty), float64(e.Qty)})
			}
			if e.Kind == engine.PhaseChanged {
				trades = nil // the band starts afresh after an auction
			}
		}
	})
	moved := 0
	for s.Second() < hour {
		var value, qty float64
		now := (s.step + 1) / StepsPerSecond
		for _, x := range trades {
			if x.second >= now-300 {
				value, qty = value+x.value, qty+x.qty
			}
		}
		before := s.Venue.Engine.Reference()
		s.Step()
		after := s.Venue.Engine.Reference()
		if s.step%(30*StepsPerSecond) != 0 || qty == 0 || s.auction() {
			if after != before && len(trades) > 0 && s.Second() > int64(s.Config.OpenAuction) {
				t.Fatalf("the reference price moved from %d to %d at %v seconds", before, after, float64(s.step)/StepsPerSecond)
			}
			continue
		}
		if math.Abs(float64(after)-value/qty) > 1 {
			t.Fatalf("at second %d the reference price is %d, but the average trade price %.1f", s.Second(), after, value/qty)
		}
		if after != before {
			moved++
		}
	}
	if moved < 50 {
		t.Errorf("the reference price moved only %d times in an hour", moved)
	}
}

// The countdown on screen must be right for every auction: the opening, a halt,
// and a halt that is still going on when the closing auction begins.
func TestAuctionCountdown(t *testing.T) {
	for _, c := range []struct {
		name   string
		trades int  // seconds of trading after the crash begins
		few    bool // whether the opening and one more auction are all there is
	}{{"halts, then a normal close", 1200, false}, {"a halt runs into the close", 40, true}} {
		cfg := config(t, "flash-crash", 1, 0)
		cfg.Seconds = cfg.CrashAt + c.trades + cfg.CloseAuction
		s := New(cfg, nil)
		var steps, says []int64 // when an auction was running, and the countdown then
		var ends []int64        // the step at which each auction ended
		running := s.auction()
		for s.Step() {
			if s.auction() {
				steps, says = append(steps, s.step), append(says, s.AuctionEndsIn())
			} else if s.AuctionEndsIn() != 0 {
				t.Fatalf("%s: a countdown without an auction at %d seconds", c.name, s.Second())
			}
			if running && !s.auction() {
				ends = append(ends, s.step)
			}
			running = s.auction()
		}
		ends = append(ends, int64(cfg.Seconds)*StepsPerSecond)
		if c.few != (len(ends) == 2) {
			t.Fatalf("%s: %d auctions, so this tests something else", c.name, len(ends))
		}
		for i, step := range steps {
			end := ends[slices.IndexFunc(ends, func(end int64) bool { return end > step })]
			if left := float64(end-step) / StepsPerSecond; math.Abs(float64(says[i])-left) > 1 {
				t.Fatalf("%s: at %.1f seconds the countdown says %d, but %.1f are left", c.name, float64(step)/StepsPerSecond, says[i], left)
			}
		}
	}
}

func TestDayEndsWithAnAuction(t *testing.T) {
	s := New(config(t, "normal", 2, hour), nil)
	var last []engine.Event
	s.Venue.Listen(func(events []engine.Event) {
		if slices.ContainsFunc(events, func(e engine.Event) bool { return e.Kind == engine.Traded }) {
			last = slices.Clone(events)
		}
	})
	for s.Step() {
	}
	trades := 0
	for _, e := range last {
		if e.Kind != engine.Traded {
			continue
		}
		trades++
		if e.Aggressor != engine.None || e.Price != s.Mark() {
			t.Fatalf("the last trades were %+v, and the closing price is %d", e, s.Mark())
		}
	}
	if trades < 2 || s.Second() != hour {
		t.Errorf("%d trades in the closing auction, at second %d", trades, s.Second())
	}
}

func TestUnknownScenario(t *testing.T) {
	if _, err := NewConfig("nope", 1); err == nil {
		t.Fatal("expected an error")
	}
}

func TestStatistics(t *testing.T) {
	sd, kurt := moments([]float64{-1, 1, math.NaN(), -1, 1})
	if sd != 1 || kurt != -2 { // a fair coin has excess kurtosis -2
		t.Errorf("moments = %v, %v", sd, kurt)
	}
	alternating := make([]float64, 1000)
	for i := range alternating {
		alternating[i] = float64(i%2*2 - 1)
	}
	if a := autocorrelation(alternating, 1); math.Abs(a+1) > 1e-9 {
		t.Errorf("alternating series has lag-1 autocorrelation %v, want -1", a)
	}
	if a := autocorrelation(alternating, 2); math.Abs(a) > 1e-9 {
		t.Errorf("average of lags 1 and 2 is %v, want 0", a)
	}
	if autocorrelation([]float64{3, 3, 3}, 1) != 0 {
		t.Error("a constant series should give 0")
	}
}

func BenchmarkSimulatedMinute(b *testing.B) {
	s := New(config(b, "normal", 1, 0), nil)
	for range 60 * 60 * StepsPerSecond {
		s.Step()
	}
	for b.Loop() {
		for range 60 * StepsPerSecond {
			s.Step()
		}
	}
}
