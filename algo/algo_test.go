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

var styles = map[string]Order{"impatient": {}, "patient": {Patient: true}, "watchful": {Patient: true, Watch: 0.1}}

func TestLargeOrders(t *testing.T) {
	for _, side := range []engine.Side{engine.Buy, engine.Sell} {
		for style, o := range styles {
			for _, seconds := range []float64{0, 30, 600} {
				o.Side, o.Shares, o.Start, o.Seconds = side, 20_050, 300, seconds
				t.Run(fmt.Sprintf("%s, %s, %v seconds", side, style, seconds), func(t *testing.T) {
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

// An order that watches the others waits at the best price, but steps back from a look
// that finds few of them on its side to the next look.
func TestWatchfulOrderStepsBack(t *testing.T) {
	for _, c := range []struct {
		side  engine.Side
		watch float64
	}{{engine.Buy, 0.1}, {engine.Sell, 0.1}, {engine.Buy, 3}} {
		cfg, err := sim.NewConfig("normal", 3)
		if err != nil {
			t.Fatal(err)
		}
		s := sim.New(cfg, nil)
		run(s, 300)
		you := s.You()
		w := Order{Side: c.side, Shares: 40_000, Seconds: 1200, Patient: true, Watch: c.watch}.New(you)
		few, waited, away := false, 0, 0
		for s.Second() < 1400 {
			s.Step()
			looks := s.Steps()%int64(10*c.watch) == 0
			if looks {
				part := you.Buyers()
				if c.side == engine.Sell {
					part = 1 - part
				}
				few = part < 0.3
			}
			done := w.Done
			w.Act()
			o, working := you.Order(w.waiting)
			if few && working {
				t.Fatalf("%+v at %v: it waits although few others are on its side", c, you.Now())
			}
			if !looks || w.Done != done || w.due(you.Now()+slack) <= done {
				continue // nothing new, or it was late and traded at once, or it has enough for now
			}
			if few {
				away++
				continue
			}
			waited++
			best, ask := you.Best()
			if c.side == engine.Sell {
				best = ask
			}
			if !working || o.Price != best {
				t.Fatalf("%+v at %v: it should wait at %d, but its order is %+v", c, you.Now(), best, o)
			}
		}
		if least := int(2_000 / (10 * c.watch)); waited < least || away < least/2 {
			t.Errorf("%+v: it waited at %d looks and stepped back at %d", c, waited, away)
		}
	}
}

func TestLargeOrderWaitsOutAuctions(t *testing.T) {
	for style, o := range styles {
		cfg, err := sim.NewConfig("flash-crash", 3)
		if err != nil {
			t.Fatal(err)
		}
		var w *Work
		cfg.Extra = []sim.Group{{Kind: "Large", Count: 1, Limit: 20_000, New: func(tr *sim.Trader) sim.Strategy {
			o.Side, o.Shares, o.Start, o.Seconds = engine.Buy, 20_000, float64(cfg.CrashAt)-60, 600
			w = o.New(tr)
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
			t.Errorf("%s: it sent %d orders during auctions", style, during)
		}
		if w.Done != 20_000 {
			t.Errorf("%s: it traded %d shares", style, w.Done)
		}
	}
}

// A copy of the market takes over the orders that are being worked in it, and what the
// copy trades does not count for the original.
func TestCopiedOrderGoesOnAlike(t *testing.T) {
	for style, o := range styles {
		o.Side, o.Shares, o.Start, o.Seconds = engine.Buy, 20_000, 300, 600
		s, w := market(t, o)
		run(s, 500.3)
		twin, err := s.Clone()
		if err != nil {
			t.Fatal(err)
		}
		done, trades := w.Done, len(w.Fills)
		run(twin, 1000)
		if done == 0 || done == o.Shares || w.Done != done || len(w.Fills) != trades {
			t.Errorf("%s: the order had traded %d shares when it was copied, and %d after the copy went on", style, done, w.Done)
		}
		run(s, 1000)
		if twin.Venue.Digest().String() != s.Venue.Digest().String() || !w.Finished() {
			t.Errorf("%s: the copy went on differently", style)
		}
	}
}
