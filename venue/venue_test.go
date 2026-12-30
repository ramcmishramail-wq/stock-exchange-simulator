package venue

import (
	"errors"
	"math/rand/v2"
	"testing"

	"github.com/ramcmishramail-wq/stock-exchange-simulator/engine"
	"github.com/ramcmishramail-wq/stock-exchange-simulator/ledger"
)

func randomSession(v *Venue, seed uint64, n int) {
	r := rand.New(rand.NewPCG(seed, 1))
	for i := range n {
		c := engine.Command{
			Owner: 1 + r.Int32N(6), Side: engine.Buy + engine.Side(r.IntN(2)),
			Price: 980 + r.Int64N(41), Qty: 1 + r.Int64N(80),
		}
		switch r.IntN(12) {
		case 0:
			c.Type = engine.Market
		case 1:
			c.Type, c.Stop = engine.StopMarket, 980+r.Int64N(41)
		case 2:
			c.Display = 1 + r.Int64N(c.Qty)
		case 3:
			c.TIF = engine.IOC
		case 4, 5:
			c.Action, c.OrderID = engine.Cancel, uint64(max(1, i-r.IntN(60)))
		case 6:
			c.Action, c.OrderID = engine.Replace, uint64(max(1, i-r.IntN(60)))
		case 7:
			if r.IntN(3) == 0 {
				c = engine.Command{Action: engine.Uncross}
			}
		}
		v.Submit(c)
	}
}

func TestBooksBalanceAndLimitsHold(t *testing.T) {
	for seed := range uint64(20) {
		v := New(Config{
			Engine: engine.Config{Reference: 1000, BandBps: 150, OpenInAuction: seed%2 == 0},
			Fees:   ledger.Fees{MakerPPM: -2, TakerPPM: 5},
		}, nil)
		const limit = 300
		for o := range int32(6) {
			v.SetLimit(o+1, limit)
		}
		v.Listen(func(evs []engine.Event) {
			if err := v.Ledger.Check(); err != nil {
				t.Fatal(err)
			}
			for _, a := range v.Ledger.Accounts() {
				if a.Position > limit || a.Position < -limit {
					t.Fatalf("owner %d is past the limit: %d", a.Owner, a.Position)
				}
			}
		})
		randomSession(v, seed, 5000)
		// Open size in the ledger must agree with the engine's own orders.
		for _, a := range v.Ledger.Accounts() {
			var buy, sell int64
			for _, o := range v.Engine.OrdersOf(a.Owner) {
				if o.Side == engine.Buy {
					buy += o.Qty
				} else {
					sell += o.Qty
				}
			}
			if buy != a.OpenBuy || sell != a.OpenSell {
				t.Fatalf("owner %d: engine has %d/%d open, ledger %d/%d", a.Owner, buy, sell, a.OpenBuy, a.OpenSell)
			}
		}
	}
}

func TestPositionLimit(t *testing.T) {
	v := New(Config{}, nil)
	v.SetLimit(1, 100)
	order := func(side engine.Side, qty int64) error {
		_, err := v.Submit(engine.Command{Owner: 1, Side: side, Price: 50, Qty: qty})
		return err
	}
	if err := order(engine.Buy, 60); err != nil {
		t.Fatal(err)
	}
	if err := order(engine.Buy, 41); !errors.Is(err, ErrPositionLimit) {
		t.Fatalf("working orders should count towards the limit, got %v", err)
	}
	if _, err := v.Submit(engine.Command{Action: engine.Replace, Owner: 1, OrderID: 1, Price: 50, Qty: 101}); !errors.Is(err, ErrPositionLimit) {
		t.Fatalf("raising an order past the limit should fail, got %v", err)
	}
	if _, err := v.Submit(engine.Command{Action: engine.Replace, Owner: 1, OrderID: 1, Price: 50, Qty: 100}); err != nil {
		t.Fatal(err)
	}
}
