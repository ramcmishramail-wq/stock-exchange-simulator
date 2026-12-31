package sim

import (
	"fmt"
	"math"
	"os"
	"strings"
	"testing"

	"github.com/ramcmishramail-wq/stock-exchange-simulator/engine"
	"github.com/ramcmishramail-wq/stock-exchange-simulator/internal/format"
)

// crowd returns the accounts that trade for investors.
func crowd(s *Sim) []*investors {
	var out []*investors
	for _, a := range s.agents {
		if v, ok := a.Strategy.(*investors); ok {
			out = append(out, v)
		}
	}
	return out
}

// firm is a market of investors who never change their mind a little.
func firm(t *testing.T, second int64) *Sim {
	c := config(t, "investors", 1, 0)
	c.WaverBps = 0
	return playTo(New(c, nil), second)
}

func TestInvestorsWaitForTheirPrice(t *testing.T) {
	v := crowd(firm(t, 600))[0]
	look := func(side engine.Side, price float64, shares int64) (traded int64) {
		p := &investor{side: side, price: price / v.TrueValue(), shares: shares}
		before := v.Position()
		v.look(p, v.TrueValue())
		traded = abs(v.Position() - before)
		if p.shares != shares-traded {
			t.Errorf("wanted %d shares, got %d, and still wants %d", shares, traded, p.shares)
		}
		return traded
	}
	bid, ask := v.Best()
	if look(engine.Buy, float64(ask)-0.5, 100) != 0 || look(engine.Sell, float64(bid)+0.5, 100) != 0 {
		t.Error("an investor traded before the market had reached the price in mind")
	}
	if look(engine.Buy, float64(ask)+0.5, 100) != 100 || look(engine.Sell, float64(bid)-0.5, 100) != 100 {
		t.Error("an investor did not trade although the market had reached the price in mind")
	}
	// More than anyone offers at that price: the rest has to wait.
	bids, asks := v.Depth(1)
	if got := look(engine.Buy, float64(asks[0].Price)+0.5, 1_000_000); got < asks[0].Qty || got == 1_000_000 {
		t.Errorf("bought %d of the %d shares for sale", got, asks[0].Qty)
	}
	if got := look(engine.Sell, float64(bids[0].Price)-0.5, 1_000_000); got < bids[0].Qty || got == 1_000_000 {
		t.Errorf("sold %d when others wanted %d shares", got, bids[0].Qty)
	}
	if b, a := v.Best(); b >= bid || a <= ask {
		t.Errorf("the best prices are still %d and %d", b, a)
	}
}

// In an auction an investor places an order, and takes back what has not traded.
func TestInvestorsInAnAuction(t *testing.T) {
	s := firm(t, 30)
	v := crowd(s)[0]
	worth := v.TrueValue()
	early, all, some := &v.people[0], &v.people[1], &v.people[2]
	*early = investor{side: engine.Buy, price: (v.Mid() - 1) / worth, shares: 700}
	*all = investor{side: engine.Buy, price: (v.Mid() + 500) / worth, shares: 700}
	*some = investor{side: engine.Sell, price: (v.Mid() - 0.5) / worth, shares: 1_000_000}
	others := len(v.Orders())
	for _, p := range []*investor{early, all, some} {
		v.look(p, worth)
	}
	if early.order != 0 {
		t.Error("an investor joined although the price of the auction had not reached the one in mind")
	}
	for _, p := range []*investor{all, some} {
		order, working := v.Order(p.order)
		if !working || order.Side != p.side || order.Qty != p.shares || order.Price != p.limit(worth) {
			t.Fatalf("%+v placed %+v", p, order)
		}
		v.look(p, worth)
		if orders := len(v.Orders()) - others; p.order != order.ID || orders != 2 {
			t.Errorf("a second look left %d orders", orders)
		}
	}
	id, traded := some.order, int64(0)
	s.Venue.Listen(func(events []engine.Event) {
		for _, e := range events {
			if e.Kind == engine.Traded && (e.OrderID == id || e.MakerID == id) {
				traded += e.Qty
			}
		}
	})
	for s.auction() {
		s.Step()
	}
	if all.shares != 0 || traded == 0 || some.shares != 1_000_000-traded {
		t.Errorf("the buyer still wants %d shares, and the seller %d after selling %d", all.shares, some.shares, traded)
	}
	if left := v.Orders(); len(left) > 0 || all.order != 0 || some.order != 0 {
		t.Errorf("%d orders are left after the auction", len(left))
	}
}

func TestInvestorsHearTheNews(t *testing.T) {
	s := New(config(t, "investors", 1, 0), nil)
	before := s.Wishes()
	s.News(100)
	for i, w := range s.Wishes() {
		if want := float64(before[i].Price) * 1.01; math.Abs(float64(w.Price)-want) > 2 || w.Side != before[i].Side || w.Shares != before[i].Shares {
			t.Fatalf("after news worth +1%%, %+v became %+v", before[i], w)
		}
	}
}

// Once, investors never chose another price, because the chance of it was a division
// of two whole numbers, and came out as 0.
func TestInvestorsChooseAnotherPrice(t *testing.T) {
	s := firm(t, 0)
	var before [][people]investor
	accounts := crowd(s)
	for _, v := range accounts {
		before = append(before, v.people)
	}
	playTo(s, hour)
	changed, total := 0.0, 0.0
	for i, v := range accounts {
		for j, p := range v.people {
			total++
			if p.price != before[i][j].price {
				changed++
			}
		}
	}
	want := 1 - math.Exp(-hour/(keeps*DaySeconds))
	if got := changed / total; math.Abs(got/want-1) > 0.15 {
		t.Errorf("%.2f%% of the investors chose another price within an hour, expected about %.2f%%", 100*got, 100*want)
	}
}

func TestInvestorsChangeTheirMindALittle(t *testing.T) {
	s := New(config(t, "investors", 1, 0), nil)
	var before [][people]investor
	accounts := crowd(s)
	for _, v := range accounts {
		before = append(before, v.people)
	}
	playTo(s, hour)
	var sum, count float64
	for i, v := range accounts {
		for j, p := range v.people {
			// Those far from the price have not met it.
			if old := before[i][j]; old.shares > 0 && p.shares == old.shares && math.Abs(old.price-1) > 0.015 {
				sum, count = sum+math.Pow((p.price/old.price-1)*bps, 2), count+1
			}
		}
	}
	want := s.Config.WaverBps * math.Sqrt(float64(hour)/DaySeconds)
	if got := math.Sqrt(sum / count); count < 5_000 || math.Abs(got/want-1) > 0.05 {
		t.Errorf("in an hour, the prices that %.0f investors have in mind moved by %.1f bp, expected %.1f", count, got, want)
	}
}

// Without a past, investors are spread evenly. With one, few are left close to the price.
func TestThePastLeavesFewWishesNearThePrice(t *testing.T) {
	const days = 20
	near := func(pastDays, distance float64) (wishes float64) {
		for seed := range uint64(days) {
			c := config(t, "investors", seed+1, 0)
			c.PastDays = pastDays
			s := New(c, nil)
			for _, w := range s.Wishes() {
				away := float64(w.Price)/s.Value() - 1
				if (w.Side == engine.Buy) != (away < 0) {
					t.Fatalf("%+v is on the wrong side of %v", w, s.Value())
				}
				if math.Abs(away) <= distance {
					wishes += 1.0 / days
				}
			}
		}
		return wishes
	}
	even := func(distance float64) float64 { return 20 * people * distance / furthest }
	if got := near(0, 0.005); math.Abs(got/even(0.005)-1) > 0.05 {
		t.Errorf("without a past, %.0f investors wait within 0.5%% of the price, expected about %.0f", got, even(0.005))
	}
	// After a long time, the part of an even spread that is left x beyond the market's swings
	// is 1 - exp(-x/l) - exp(-a/l) * sinh(x/l), if people choose prices up to a beyond them.
	// This adds that up.
	l := config(t, "investors", 1, 0).WaverBps / bps * math.Sqrt(keeps/2)
	for _, distance := range []float64{0.004, 0.007, 0.01, 0.02} {
		x, a := distance-swings, furthest-swings
		left := 1 - (l/x)*(1-math.Exp(-x/l)+math.Exp(-a/l)*(math.Cosh(x/l)-1))
		if got, want := near(1000, distance), left*even(x); math.Abs(got/want-1) > 0.07 {
			t.Errorf("%.0f investors wait within %.2f%% of the price, expected about %.0f", got, 100*distance, want)
		}
	}
}

// The scenario begins as if people had traded for a long time. So the market must keep
// that shape for the next days, while one without a past loses most of the wishes close
// to its price.
func TestInvestorsBeginSettled(t *testing.T) {
	if testing.Short() {
		t.Skip("plays several days")
	}
	const markets = 4
	type days struct {
		past          float64
		before, after [markets]float64 // shares in mind within 1% of the price
	}
	settled, fresh := &days{past: config(t, "investors", 1, 0).PastDays}, &days{past: 0}
	near := func(s *Sim) (shares float64) {
		for _, w := range s.Wishes() {
			if math.Abs(float64(w.Price)/s.Mid()-1) <= 0.01 {
				shares += float64(w.Shares)
			}
		}
		return shares
	}
	t.Run("play", func(t *testing.T) {
		for _, d := range []*days{settled, fresh} {
			for i := range markets {
				t.Run("", func(t *testing.T) {
					t.Parallel()
					c := config(t, "investors", uint64(i+1), 0)
					c.PastDays = d.past
					s := playTo(New(c, nil), 300)
					d.before[i] = near(s)
					d.after[i] = near(playTo(s, 300+2*DaySeconds))
				})
			}
		}
	})
	kept := func(d *days) float64 {
		var before, after float64
		for i := range markets {
			before, after = before+d.before[i], after+d.after[i]
		}
		return after / before
	}
	if got := kept(settled); math.Abs(got-1) > 0.15 {
		t.Errorf("after two days, %.0f%% of the shares in mind close to the price are left", 100*got)
	}
	if got := kept(fresh); got > 0.7 {
		t.Errorf("without a past, %.0f%% of them are left", 100*got)
	}
}

func TestDocsDescribeTheInvestors(t *testing.T) {
	c := config(t, "investors", 1, 0)
	for _, path := range []string{"../docs/how-it-works.md", "../docs/results.md"} {
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		text := strings.Join(strings.Fields(string(b)), " ")
		for _, want := range []string{
			format.Thousands(int64(c.Investors*people)) + " investors", fmt.Sprintf("up to %g%%", 100*furthest),
			format.Thousands(int64(wanted)) + " shares", "once a minute", fmt.Sprintf("typically by %g%% in a day", c.WaverBps/100), "ten days on average",
		} {
			if !strings.Contains(text, want) {
				t.Errorf("%s does not say %q", path, want)
			}
		}
	}
	if looks != 60 || keeps != 10 {
		t.Error("the texts say that investors look once a minute, and choose another price after ten days")
	}
	for _, k := range New(c, nil).ByKind() {
		if k.Kind == KindInvestor && k.Traders != c.Investors*people {
			t.Errorf("the table of traders counts %d investors, and the texts %d", k.Traders, c.Investors*people)
		}
	}
}
