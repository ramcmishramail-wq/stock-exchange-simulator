package engine

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

type book struct {
	t *testing.T
	*Engine
}

func open(t *testing.T, cfg Config) book { return book{t, NewEngine(cfg)} }

func (b book) do(c Command) string {
	var out []string
	for _, e := range b.Apply(c) {
		s := e.Kind.String()
		switch e.Kind {
		case Traded:
			s = fmt.Sprintf("%d@%d with %d", e.Qty, e.Price, e.MakerID)
		case Canceled, Rejected, PhaseChanged:
			s = strings.TrimSpace(fmt.Sprintf("%s %s", s, e.Reason))
		}
		out = append(out, s)
	}
	return strings.Join(out, ", ")
}

func (b book) want(got, want string) {
	b.t.Helper()
	if got != want {
		b.t.Fatalf("\n got %s\nwant %s", got, want)
	}
}

func lim(owner int32, s Side, qty, price int64) Command {
	return Command{Owner: owner, Side: s, Qty: qty, Price: price}
}

func with(c Command, f func(*Command)) Command { f(&c); return c }

func TestPriceThenTimePriority(t *testing.T) {
	b := open(t, Config{})
	b.do(lim(1, Sell, 10, 101)) // 1
	b.do(lim(2, Sell, 10, 100)) // 2: better price
	b.do(lim(3, Sell, 10, 100)) // 3: same price, later
	b.want(b.do(lim(4, Buy, 25, 101)), "accepted, 10@100 with 2, 10@100 with 3, 5@101 with 1")
}

func TestLimitRemainderRests(t *testing.T) {
	b := open(t, Config{})
	b.do(lim(1, Sell, 5, 100))
	b.want(b.do(lim(2, Buy, 8, 100)), "accepted, 5@100 with 1")
	bids, asks := b.Depth(5)
	if !slices.Equal(bids, []Level{{100, 3, 1}}) || len(asks) != 0 {
		t.Fatal(bids, asks)
	}
}

func TestMarketRemainderIsCancelled(t *testing.T) {
	b := open(t, Config{})
	b.do(lim(1, Sell, 5, 100))
	b.want(b.do(Command{Owner: 2, Side: Buy, Type: Market, Qty: 8}), "accepted, 5@100 with 1, canceled unfilled")
}

func TestFillOrKill(t *testing.T) {
	b := open(t, Config{})
	b.do(lim(1, Sell, 5, 100))
	b.do(lim(2, Sell, 5, 101)) // the buyer's own order does not count
	fok := func(q int64) Command { return with(lim(2, Buy, q, 101), func(c *Command) { c.TIF = FOK }) }
	b.want(b.do(fok(6)), "accepted, canceled unfilled")
	b.want(b.do(fok(5)), "accepted, 5@100 with 1")
}

func TestPostOnly(t *testing.T) {
	b := open(t, Config{})
	b.do(lim(1, Sell, 5, 100))
	post := func(p int64) Command { return with(lim(2, Buy, 5, p), func(c *Command) { c.PostOnly = true }) }
	b.want(b.do(post(100)), "rejected would cross")
	b.want(b.do(post(99)), "accepted")
	b.want(b.do(Command{Action: Replace, Owner: 2, OrderID: 2, Price: 100, Qty: 5}), "rejected would cross")
}

func TestIcebergRefreshGoesToTheBack(t *testing.T) {
	b := open(t, Config{})
	b.do(with(lim(1, Sell, 25, 100), func(c *Command) { c.Display = 10 }))
	b.do(lim(2, Sell, 10, 100))
	if _, asks := b.Depth(1); asks[0].Qty != 20 {
		t.Fatalf("hidden size leaked: %v", asks)
	}
	b.want(b.do(lim(3, Buy, 30, 100)), "accepted, 10@100 with 1, 10@100 with 2, 10@100 with 1")
	if _, asks := b.Depth(1); asks[0].Qty != 5 {
		t.Fatalf("last slice: %v", asks)
	}
}

func TestReplacePriority(t *testing.T) {
	setup := func() book {
		b := open(t, Config{})
		b.do(lim(1, Sell, 10, 100))
		b.do(lim(2, Sell, 10, 100))
		return b
	}
	b := setup()
	b.do(Command{Action: Replace, Owner: 1, OrderID: 1, Price: 100, Qty: 4})
	b.want(b.do(lim(3, Buy, 5, 100)), "accepted, 4@100 with 1, 1@100 with 2")
	b = setup()
	b.do(Command{Action: Replace, Owner: 1, OrderID: 1, Price: 100, Qty: 11})
	b.want(b.do(lim(3, Buy, 5, 100)), "accepted, 5@100 with 2")
}

func TestOnlyTheOwnerCanCancel(t *testing.T) {
	b := open(t, Config{})
	b.do(lim(1, Sell, 10, 100))
	b.want(b.do(Command{Action: Cancel, Owner: 2, OrderID: 1}), "rejected not owner")
	b.want(b.do(Command{Action: Cancel, Owner: 1, OrderID: 1}), "canceled by user")
	b.want(b.do(Command{Action: Cancel, Owner: 1, OrderID: 1}), "rejected unknown order")
}

func TestSelfTradePrevention(t *testing.T) {
	b := open(t, Config{})
	b.do(lim(1, Sell, 10, 100))
	b.do(lim(2, Sell, 10, 100))
	b.want(b.do(lim(1, Buy, 5, 100)), "accepted, canceled self trade, 5@100 with 2")
}

func TestStopsCascade(t *testing.T) {
	b := open(t, Config{})
	b.do(lim(1, Buy, 5, 100))
	b.do(lim(1, Buy, 5, 99))
	b.do(lim(1, Buy, 5, 98))
	b.do(Command{Owner: 2, Side: Sell, Type: StopMarket, Stop: 99, Qty: 5})  // 4: set off by 5
	b.do(Command{Owner: 2, Side: Sell, Type: StopMarket, Stop: 100, Qty: 5}) // 5: set off by the seller
	b.want(b.do(lim(3, Sell, 5, 100)),
		"accepted, 5@100 with 1, triggered, 5@99 with 2, triggered, 5@98 with 3")
}

func TestStopLimitRestsAfterTrigger(t *testing.T) {
	b := open(t, Config{})
	b.do(lim(1, Sell, 1, 105))
	b.do(Command{Owner: 2, Side: Buy, Type: StopLimit, Stop: 105, Price: 103, Qty: 5})
	if o, _ := b.Order(2); o.Type != StopLimit || o.Stop != 105 {
		t.Errorf("before it goes off: %+v", o)
	}
	b.want(b.do(lim(3, Buy, 1, 105)), "accepted, 1@105 with 1, triggered")
	if bid, _ := b.Best(); bid != 103 {
		t.Fatalf("best bid %d, want 103", bid)
	}
	if o, _ := b.Order(2); o.Type != Limit || o.Stop != 0 || o.Price != 103 {
		t.Errorf("once it waits in the book: %+v", o)
	}
}

func TestPriceBandHaltsAndReopens(t *testing.T) {
	b := open(t, Config{Reference: 1000, BandBps: 100}) // 990 to 1010
	b.do(lim(1, Buy, 5, 995))
	b.do(lim(1, Buy, 5, 980))
	b.want(b.do(lim(2, Sell, 10, 970)), "accepted, 5@995 with 1, phase price band")
	b.want(b.do(Command{Owner: 3, Side: Buy, Type: Market, Qty: 1}), "rejected not in auction")
	b.want(b.do(Command{Action: Uncross}), "5@980 with 3, phase")
	if b.Reference() != 980 || b.Phase() != Continuous {
		t.Fatal(b.Reference(), b.Phase())
	}
}

func TestAuctionPriceRules(t *testing.T) {
	cases := []struct {
		name   string
		orders []Command
		want   AuctionResult
	}{
		{"no cross", []Command{lim(1, Buy, 5, 99), lim(2, Sell, 5, 100)}, AuctionResult{}},
		{"most volume", []Command{lim(1, Buy, 10, 102), lim(1, Buy, 10, 100), lim(2, Sell, 20, 100), lim(2, Sell, 5, 99)},
			AuctionResult{100, 20, -5}},
		{"smallest imbalance", []Command{lim(1, Buy, 10, 105), lim(1, Buy, 5, 101), lim(2, Sell, 10, 101)},
			AuctionResult{105, 10, 0}},
		{"buyers left over", []Command{lim(1, Buy, 10, 105), lim(2, Sell, 5, 101)}, AuctionResult{105, 5, 5}},
		{"sellers left over", []Command{lim(1, Buy, 5, 105), lim(2, Sell, 10, 101)}, AuctionResult{101, 5, -5}},
		{"closest to reference", []Command{lim(1, Buy, 5, 109), lim(2, Sell, 5, 101)}, AuctionResult{101, 5, 0}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			b := open(t, Config{Reference: 100, OpenInAuction: true})
			for _, o := range c.orders {
				b.do(o)
			}
			if got := b.Indicative(); got != c.want {
				t.Fatalf("got %+v, want %+v", got, c.want)
			}
		})
	}
}

func TestBadOrders(t *testing.T) {
	b := open(t, Config{})
	good := lim(1, Buy, 5, 100)
	for name, f := range map[string]func(*Command){
		"no side":          func(c *Command) { c.Side = None },
		"no size":          func(c *Command) { c.Qty = 0 },
		"too big":          func(c *Command) { c.Qty = MaxQty + 1 },
		"no price":         func(c *Command) { c.Price = 0 },
		"price too high":   func(c *Command) { c.Price = MaxPrice + 1 },
		"peak over size":   func(c *Command) { c.Display = 6 },
		"iceberg and ioc":  func(c *Command) { c.Display, c.TIF = 2, IOC },
		"stop without one": func(c *Command) { c.Type = StopMarket },
		"unknown type":     func(c *Command) { c.Type = 9 },
		"unknown action":   func(c *Command) { c.Action = 99 },
	} {
		if got := b.do(with(good, f)); got != "rejected bad order" {
			t.Errorf("%s: %s", name, got)
		}
	}
	if b.do(good) != "accepted" {
		t.Error("the unmodified order should pass")
	}
}

func BenchmarkEngine(b *testing.B) {
	e := NewEngine(Config{})
	b.ReportAllocs()
	for i := 0; b.Loop(); i++ {
		side, price := Buy, int64(9990-i%10)
		if i%2 == 1 {
			side, price = Sell, int64(10010+i%10)
		}
		id := e.Apply(lim(1, side, 100, price))[0].OrderID
		e.Apply(Command{Action: Cancel, Owner: 1, OrderID: id})
	}
}
