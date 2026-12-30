package algo

import (
	"fmt"
	"math"
	"testing"

	"github.com/ramcmishramail-wq/stock-exchange-simulator/engine"
	"github.com/ramcmishramail-wq/stock-exchange-simulator/sim"
)

// market opens a normal day with one more trader, who works a large order.
func market(t *testing.T, o Order) (*sim.Sim, *Work) {
	t.Helper()
	cfg, err := sim.NewConfig("normal", 3)
	if err != nil {
		t.Fatal(err)
	}
	var w *Work
	cfg.Extra = []sim.Group{{Kind: "Large", Count: 1, Limit: o.Shares, New: func(tr *sim.Trader) sim.Strategy {
		w = o.New(tr)
		return w
	}}}
	return sim.New(cfg, nil), w
}

func run(s *sim.Sim, until float64) {
	for float64(s.Steps()) < until*sim.StepsPerSecond {
		s.Step()
	}
}

func TestLargeOrders(t *testing.T) {
	for _, side := range []engine.Side{engine.Buy, engine.Sell} {
		for _, patient := range []bool{false, true} {
			for _, seconds := range []float64{0, 30, 600} {
				o := Order{Side: side, Shares: 20_050, Start: 300, Seconds: seconds, Patient: patient}
				t.Run(fmt.Sprintf("%s, patient %v, %v seconds", side, patient, seconds), func(t *testing.T) {
					s, w := market(t, o)
					run(s, 299)
					if w.Done != 0 || w.Arrival != 0 {
						t.Fatal("it began too early")
					}
					run(s, 300+seconds/2)
					if half := float64(o.Shares) / 2; seconds == 600 && math.Abs(float64(w.Done)-half) > half*2*slack/seconds+lot {
						t.Errorf("half way through it had traded %d shares", w.Done)
					}
					run(s, 300+seconds+5)
					if !w.Finished() || w.Done != o.Shares {
						t.Fatalf("traded %d of %d shares", w.Done, o.Shares)
					}
					var shares, value int64
					for _, f := range w.Fills {
						shares, value = shares+f.Qty, value+f.Qty*f.Price
						if f.Time < 300 || f.Time > 301+seconds {
							t.Errorf("a trade at %v seconds", f.Time)
						}
					}
					if shares != w.Done || math.Abs(float64(value)/float64(shares)-w.Average()) > 1e-9 {
						t.Errorf("its trades add up to %d shares at %v", shares, float64(value)/float64(shares))
					}
					// The exchange's own books must agree.
					for _, a := range s.Venue.Ledger.Accounts() {
						if s.KindOf(a.Owner) != "Large" {
							continue
						}
						want := w.Done
						if side == engine.Sell {
							want = -want
						}
						if a.Position != want || math.Abs(a.AverageEntry()-w.Average()) > 1e-9 {
							t.Errorf("the ledger says %d shares at %v, and the order %d at %v", a.Position, a.AverageEntry(), want, w.Average())
						}
						if a.OpenBuy != 0 || a.OpenSell != 0 {
							t.Error("it left an order in the book")
						}
					}
				})
			}
		}
	}
}

func TestPatientOrderPaysLess(t *testing.T) {
	average := func(patient bool) float64 {
		s, w := market(t, Order{Side: engine.Buy, Shares: 5_000, Start: 300, Seconds: 1200, Patient: patient})
		run(s, 1505)
		return w.Average()
	}
	if waited, took := average(true), average(false); waited >= took {
		t.Errorf("paid %.2f by waiting and %.2f by taking", waited, took)
	}
}

func TestStop(t *testing.T) {
	s, w := market(t, Order{Side: engine.Buy, Shares: 50_000, Start: 300, Seconds: 1200, Patient: true})
	run(s, 700)
	done := w.Done
	if done == 0 || w.waiting == 0 {
		t.Fatal("it should be half way, with an order waiting")
	}
	w.Stop()
	if _, working := w.trader.Order(w.waiting); working || !w.Finished() {
		t.Error("it left its order in the book")
	}
	run(s, 900)
	if w.Done != done {
		t.Error("it went on trading")
	}
}

// Someone may place orders of their own while a large order is at work.
func TestOnlyItsOwnTradesCount(t *testing.T) {
	cfg, err := sim.NewConfig("normal", 3)
	if err != nil {
		t.Fatal(err)
	}
	s := sim.New(cfg, nil)
	run(s, 300)
	you := s.You()
	w := Order{Side: engine.Buy, Shares: 3_000, Seconds: 300}.New(you)
	if w.Start != 300 {
		t.Errorf("it starts at %v, not now", w.Start)
	}
	for s.Second() < 700 {
		s.Step()
		w.Act()
		if s.Steps()%500 == 0 {
			you.Send(engine.Command{Side: engine.Sell, Type: engine.Market, Qty: 200})
			// This stop goes off while the next piece of the large order trades.
			_, ask := you.Best()
			you.Send(engine.Command{Side: engine.Buy, Type: engine.StopMarket, Stop: ask, Qty: 100})
		}
	}
	if w.Done != 3_000 {
		t.Errorf("counted %d shares", w.Done)
	}
	if you.Position() == 3_000 {
		t.Error("the other orders did not trade, so this tests nothing")
	}
}

// A patient order that is at the best price must not lose its place in the queue
// without a reason.
func TestPatientOrderKeepsItsPlace(t *testing.T) {
	s, w := market(t, Order{Side: engine.Buy, Shares: 60_000, Start: 300, Seconds: 1200, Patient: true})
	run(s, 300)
	var before engine.OpenOrder
	placed, kept := 0, 0
	for s.Second() < 1400 {
		s.Step()
		now, working := w.trader.Order(w.waiting)
		if !working {
			before = engine.OpenOrder{}
			continue
		}
		bid, _ := w.trader.Best()
		switch {
		case now.ID == before.ID:
			kept++
		case before.ID == 0:
			placed++
		default:
			placed++
			// It was replaced. The old one must have been behind the best
			// price, or mostly used up: 6,000 shares fall due in two minutes.
			if before.Price == bid && before.Qty > 3_100 {
				t.Errorf("at second %d it gave up %d shares at the best price", s.Second(), before.Qty)
			}
		}
		before = now
	}
	if placed < 10 || kept < 20*placed {
		t.Errorf("it placed %d orders and kept them for %d steps", placed, kept)
	}
}

func TestLargeOrderWaitsOutAuctions(t *testing.T) {
	for _, patient := range []bool{false, true} {
		cfg, err := sim.NewConfig("flash-crash", 3)
		if err != nil {
			t.Fatal(err)
		}
		var w *Work
		cfg.Extra = []sim.Group{{Kind: "Large", Count: 1, Limit: 20_000, New: func(tr *sim.Trader) sim.Strategy {
			w = Order{Side: engine.Buy, Shares: 20_000, Start: float64(cfg.CrashAt) - 60, Seconds: 600, Patient: patient}.New(tr)
			return w
		}}}
		s := sim.New(cfg, nil)
		sent, during := 0, 0
		s.Venue.Listen(func(events []engine.Event) {
			for _, e := range events {
				if e.Kind == engine.Accepted && s.KindOf(e.Owner) == "Large" {
					sent++
					if e.Phase == engine.Auction {
						during++
					}
				}
			}
		})
		run(s, float64(cfg.CrashAt)+545)
		if s.Halts() == 0 || sent == 0 {
			t.Fatalf("%d halts and %d orders: this tests nothing", s.Halts(), sent)
		}
		if during > 0 {
			t.Errorf("patient %v: it sent %d orders during auctions", patient, during)
		}
		if w.Done != 20_000 {
			t.Errorf("patient %v: it traded %d shares", patient, w.Done)
		}
	}
}
