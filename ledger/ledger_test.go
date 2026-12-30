package ledger

import (
	"testing"

	"github.com/ramcmishramail-wq/stock-exchange-simulator/engine"
)

func trade(taker, maker int32, side engine.Side, price, qty int64) engine.Event {
	return engine.Event{Kind: engine.Traded, Owner: taker, MakerOwner: maker, Side: side, Aggressor: side, Price: price, Qty: qty}
}

func TestProfitAndFees(t *testing.T) {
	l := New(Fees{MakerPPM: -1, TakerPPM: 3})
	open := func(owner int32, side engine.Side, qty int64) engine.Event {
		return engine.Event{Kind: engine.Accepted, Owner: owner, Side: side, Qty: qty}
	}
	l.Record([]engine.Event{open(1, engine.Buy, 10), open(2, engine.Sell, 10), trade(1, 2, engine.Buy, 100, 10)})
	l.Record([]engine.Event{open(1, engine.Sell, 10), open(3, engine.Buy, 10), trade(1, 3, engine.Sell, 110, 10)})

	// Bought at 100, sold at 110: 100 ticks of profit, less 3 ppm of 1,000 and 1,100.
	a := l.Account(1)
	if want := 100*Tick - 3*(1000+1100); a.Cash != want || a.Position != 0 {
		t.Fatalf("cash %d, want %d; position %d", a.Cash, want, a.Position)
	}
	if got := l.Account(2).FeesPaid; got != -1000 {
		t.Fatalf("maker should be paid a rebate, got %d", got)
	}
	if got := l.VenueIncome(); got != 2*(1000+1100) {
		t.Fatalf("venue income %d", got)
	}
	if a.OpenBuy != 0 || a.OpenSell != 0 {
		t.Fatalf("open size left behind: %+v", a)
	}
	if err := l.Check(); err != nil {
		t.Fatal(err)
	}
}

func TestAuctionTradesAreFree(t *testing.T) {
	l := New(Fees{MakerPPM: 5, TakerPPM: 5})
	e := trade(1, 2, engine.Buy, 100, 10)
	e.Aggressor = engine.None
	l.Record([]engine.Event{e})
	if l.VenueIncome() != 0 || l.Account(1).FeesPaid != 0 {
		t.Fatal("auction trade was charged")
	}
}

func TestAverageEntry(t *testing.T) {
	a := &Account{}
	for _, s := range []struct {
		side       engine.Side
		price, qty int64
		pos        int64
		avg        float64
	}{
		{engine.Buy, 100, 10, 10, 100},
		{engine.Buy, 110, 10, 20, 105},
		{engine.Sell, 200, 5, 15, 105}, // reducing keeps the average
		{engine.Sell, 90, 20, -5, 90},  // through zero starts afresh
		{engine.Sell, 80, 5, -10, 85},
		{engine.Buy, 50, 10, 0, 0},
	} {
		a.fill(s.side, s.price, s.qty, 0)
		if a.Position != s.pos || a.AverageEntry() != s.avg {
			t.Fatalf("after %+v: position %d at %v", s, a.Position, a.AverageEntry())
		}
	}
	if want := Money(-1000-1100+1000+1800+400-500) * Tick; a.Cash != want {
		t.Fatalf("cash %d, want %d", a.Cash, want)
	}
}

func TestCheckFindsMissingMoney(t *testing.T) {
	l := New(Fees{})
	l.Account(1).Cash = 5
	if l.Check() == nil {
		t.Fatal("unbalanced books passed the check")
	}
}
