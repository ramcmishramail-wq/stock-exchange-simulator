package live

import (
	"bytes"
	"strings"
	"testing"

	"github.com/ramcmishramail-wq/stock-exchange-simulator/journal"
	"github.com/ramcmishramail-wq/stock-exchange-simulator/sim"
)

func pieces(side string, qty int64, seconds float64, patient bool) Request {
	return Request{Op: "large", Side: side, Qty: qty, Seconds: seconds, Patient: patient}
}

// play runs the market for some simulated seconds.
func (m *Market) play(t *testing.T, seconds float64) {
	t.Helper()
	m.must(t, Request{Op: "speed", Speed: 10})
	for range int(seconds) {
		m.Advance(0.1)
	}
}

func TestLargeOrder(t *testing.T) {
	for _, c := range []struct {
		side    string
		patient bool
		sign    int64
		word    string
	}{{"buy", true, 1, "Bought"}, {"buy", false, 1, "Bought"}, {"sell", true, -1, "Sold"}} {
		m := open(t, "normal")
		m.must(t, pieces(c.side, 20_000, 300, c.patient))
		m.play(t, 150)
		s := m.Snapshot(30, 60)
		l := s.You.Large
		if l == nil || l.Side != c.side || l.Qty != 20_000 || l.EndsIn != 150 || l.Done < 5_000 || l.Done > 15_000 || c.sign*s.You.Position != l.Done {
			t.Fatalf("half way: %+v, position %d", l, s.You.Position)
		}
		if len(s.Notes) != 0 || len(s.You.Orders) != 0 {
			t.Errorf("the small orders are listed: %+v %+v", s.Notes, s.You.Orders)
		}
		yours := int64(0)
		for _, level := range append(s.Bids, s.Asks...) {
			yours += level.Yours
		}
		if (yours > 0) != c.patient {
			t.Errorf("patient %v, but %d shares are waiting in the book", c.patient, yours)
		}
		m.play(t, 155)
		s = m.Snapshot(30, 60)
		if s.You.Large != nil || c.sign*s.You.Position != 20_000 || len(s.Notes) != 1 {
			t.Fatalf("at the end: %+v, position %d, notes %+v", s.You.Large, s.You.Position, s.Notes)
		}
		if text := s.Notes[0].Text; !strings.HasPrefix(text, c.word+" 20,000 at ") || !strings.Contains(text, "the price without you") {
			t.Errorf("the note says %q", text)
		}
		m.must(t, pieces(c.side, 1_000, 60, false)) // there is room for another
	}
}

func TestStopLargeOrder(t *testing.T) {
	for _, op := range []string{"cancel-large", "cancel-all", "flatten"} {
		m := open(t, "normal")
		m.must(t, Request{Op: op}) // nothing to stop yet
		m.must(t, pieces("buy", 20_000, 300, true))
		m.must(t, Request{Op: op})
		if note := m.Snapshot(30, 60).Notes[0].Text; note != "Cancelled the large order before it traded" {
			t.Errorf("%s: %s", op, note)
		}
		m.must(t, pieces("buy", 20_000, 300, true))
		m.must(t, order("buy", "limit", 100, 9_000))
		m.play(t, 150)
		m.must(t, Request{Op: op})
		s := m.Snapshot(30, 60)
		found := false
		for _, n := range s.Notes {
			found = found || strings.HasPrefix(n.Text, "Bought ") && strings.Contains(n.Text, " of 20,000 at ")
		}
		if !found || s.You.Large != nil {
			t.Errorf("%s: large order %+v, notes %+v", op, s.You.Large, s.Notes)
		}
		if orders := len(s.You.Orders); (orders == 1) != (op == "cancel-large") {
			t.Errorf("%s left %d of your other orders", op, orders)
		}
		if op == "flatten" && s.You.Position != 0 {
			t.Errorf("closing everything left %d shares", s.You.Position)
		}
		before := s.You.Position
		m.play(t, 60)
		if after := m.Snapshot(30, 60).You.Position; after != before {
			t.Errorf("%s: the position went on from %d to %d", op, before, after)
		}
	}
}

// Other orders must leave a large order the room that it still needs, or it would
// never finish.
func TestLargeOrderKeepsItsRoom(t *testing.T) {
	for _, patient := range []bool{false, true} {
		m := open(t, "normal")
		m.must(t, pieces("buy", 40_000, 300, patient))
		m.play(t, 100)
		done := m.large.Done
		if done == 0 {
			t.Fatal("nothing was bought yet")
		}
		// 50,000 is the limit, so 10,000 are left whatever the large order has done.
		if err := m.Do(order("buy", "limit", 10_001, 9_000)); err == nil || !strings.Contains(err.Error(), "limit of 50,000") {
			t.Errorf("patient %v: got %v, want an error about the limit", patient, err)
		}
		m.must(t, order("buy", "limit", 6_000, 9_000))
		m.must(t, order("buy", "market", 4_000, 0))
		if err := m.Do(order("buy", "stop", 1, 0).at(20_000)); err == nil {
			t.Errorf("patient %v: an order past the limit was accepted", patient)
		}
		m.must(t, order("sell", "limit", 50_000, 11_000)) // the other side has its own room
		m.play(t, 210)
		if s := m.Snapshot(30, 60); s.You.Large != nil || s.You.Position != 44_000 {
			t.Errorf("patient %v: at the end the large order is %+v and the position %d", patient, s.You.Large, s.You.Position)
		}
	}
}

func TestLargeOrderResult(t *testing.T) {
	m := open(t, "normal")
	for _, c := range []struct {
		side    string
		without float64 // the price without you, for all 300 shares
		want    string
	}{
		{"buy", 10_004.4, "Bought 300 at 100.01 on average, 0.03 below the price without you"},
		{"sell", 10_004.4, "Sold 300 at 100.01 on average, 0.03 below the price without you"},
		{"buy", 9_995, "Bought 300 at 100.01 on average, 0.06 above the price without you"},
		{"buy", 10_001.3, "Bought 300 at 100.01 on average, the same as the price without you"},
	} {
		m.large = nil
		m.must(t, pieces(c.side, 300, 60, false))
		m.large.without = 300 * c.without
		// Two trades, as the market would report them.
		you := m.sim.You()
		you.OnFill(sim.Fill{Price: 10_000, Qty: 200})
		you.OnFill(sim.Fill{Price: 10_003, Qty: 100})
		if got := m.large.result(); got != c.want {
			t.Errorf("got  %s\nwant %s", got, c.want)
		}
	}
}

func TestLargeOrderIsComparedWithTheMarketWithoutYou(t *testing.T) {
	for _, patient := range []bool{false, true} {
		m := open(t, "normal")
		// On this day others trade before the first piece does.
		m.must(t, Request{Op: "reset", Scenario: "normal", Seed: 3})
		m.must(t, Request{Op: "speed", Speed: 1})
		m.must(t, pieces("buy", 20_000, 120, patient))
		l, want, seen := m.large, 0.0, 0
		for step := 0; m.large != nil && step < 1500; step++ {
			m.Advance(0.1)
			for ; seen < len(l.Fills); seen++ {
				want += m.without.Mid() * float64(l.Fills[seen].Qty)
			}
		}
		if l.Done != 20_000 || l.without != want {
			t.Errorf("patient %v: %d shares were worth %.1f each without you, not %.1f", patient, l.Done, want/20_000, l.without/20_000)
		}
	}
}

// loner is a trader who does nothing, and who cannot be copied.
type loner struct{}

func (loner) Act() {}

// crowded returns an opened market, with or without a loner in it.
func crowded(t *testing.T, scenario string, withLoner bool) *Market {
	t.Helper()
	cfg, err := sim.NewConfig(scenario, 1)
	if err != nil {
		t.Fatal(err)
	}
	if withLoner {
		cfg.Extra = []sim.Group{{Kind: "Guest", Count: 1, Limit: 1, New: func(*sim.Trader) sim.Strategy { return loner{} }}}
	}
	return New(cfg, nil)
}

func digest(s *sim.Sim) string { return s.Venue.Digest().String() }

// The market without you must be the one that there would have been if you had never
// placed an order, whether it can be copied or has to be played twice.
func TestTheMarketWithoutYou(t *testing.T) {
	for _, withLoner := range []bool{false, true} {
		m, untouched := crowded(t, "busy", withLoner), crowded(t, "busy", withLoner)
		both := func(r Request, seconds float64) {
			for _, m := range []*Market{m, untouched} {
				m.must(t, r)
				m.play(t, seconds)
			}
		}
		both(Request{Op: "news", Bps: 60}, 60)
		both(Request{Op: "dump"}, 50)
		if (m.without != nil) != withLoner {
			t.Errorf("with a loner %v: played twice before your first order %v", withLoner, m.without != nil)
		}
		m.Do(order("buy", "limit", 0, 1)) // refused, so it changes nothing
		if s := m.Snapshot(30, 60); s.You.Without != 0 || s.Bars[len(s.Bars)-1].Without != 0 {
			t.Error("a price without you is shown although you did nothing")
		}
		m.must(t, order("buy", "limit", 5_000, m.sim.Mark()+300)) // trading may be halted, so not at market
		both(Request{Op: "dump"}, 100)                            // while the first is still going on
		both(Request{Op: "news", Bps: -40}, 60)
		if digest(m.without) != digest(untouched.sim) {
			t.Errorf("with a loner %v: the market without you is not the one that you did not touch", withLoner)
		}
		s := m.Snapshot(30, 60)
		if s.You.Without == 0 || s.You.Without != m.without.Mark() || digest(m.sim) == digest(m.without) {
			t.Errorf("you bought 5,000 shares, but the price is %d with and %d without you", s.Last, s.You.Without)
		}
		last, first := s.Bars[len(s.Bars)-1], s.Bars[0]
		if last.Without != s.You.Without || first.Without != 0 {
			t.Errorf("the first bar has %d and the last %d", first.Without, last.Without)
		}
	}
}

func TestRecordedLargeOrder(t *testing.T) {
	cfg, err := sim.NewConfig("normal", 1)
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	m := New(cfg, journal.NewWriter(&buf, cfg.Venue().Engine))
	m.must(t, pieces("sell", 5_000, 60, true))
	m.play(t, 70)
	if err := m.Close(); err != nil {
		t.Fatal(err)
	}
	if res, err := journal.Replay(&buf, nil); err != nil || !res.Complete {
		t.Fatalf("replay: complete %v, %v", res.Complete, err)
	}
}
