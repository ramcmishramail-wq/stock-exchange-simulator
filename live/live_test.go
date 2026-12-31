package live

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"github.com/ramcmishramail-wq/stock-exchange-simulator/journal"
	"github.com/ramcmishramail-wq/stock-exchange-simulator/sim"
)

func open(t *testing.T, scenario string) *Market {
	t.Helper()
	cfg, err := sim.NewConfig(scenario, 1)
	if err != nil {
		t.Fatal(err)
	}
	return New(cfg, nil)
}

func (m *Market) must(t *testing.T, r Request) {
	t.Helper()
	if err := m.Do(r); err != nil {
		t.Fatalf("%+v: %v", r, err)
	}
}

func order(side, typ string, qty, price int64) Request {
	return Request{Op: "order", Side: side, Type: typ, TIF: "gtc", Qty: qty, Price: price}
}

func TestTradingByHand(t *testing.T) {
	m := open(t, "normal")
	m.must(t, order("buy", "market", 300, 0))
	s := m.Snapshot(30, 60)
	if s.You.Position != 300 || s.You.Entry == 0 || s.You.Fees <= 0 {
		t.Fatalf("after buying 300: %+v", s.You)
	}
	if len(s.Notes) == 0 || !strings.HasPrefix(s.Notes[0].Text, "Bought") {
		t.Fatalf("no note about the fill: %+v", s.Notes)
	}
	if !s.Tape[0].Yours {
		t.Error("the trade is not marked as yours on the tape")
	}

	// A resting order shows in the list, in the book and disappears on cancel.
	bid := s.Bids[0].Price - 1
	m.must(t, order("buy", "limit", 200, bid))
	s = m.Snapshot(30, 60)
	if len(s.You.Orders) != 1 || s.You.Orders[0].Price != bid {
		t.Fatalf("working orders: %+v", s.You.Orders)
	}
	found := false
	for _, l := range s.Bids {
		found = found || l.Price == bid && l.Yours == 200
	}
	if !found {
		t.Error("your order is not marked in the book")
	}
	m.must(t, Request{Op: "cancel", ID: s.You.Orders[0].ID})
	if n := len(m.Snapshot(30, 60).You.Orders); n != 0 {
		t.Fatalf("%d orders left after cancelling", n)
	}

	m.must(t, order("sell", "stop", 300, 0).at(s.Last-500))
	m.must(t, Request{Op: "flatten"})
	if you := m.Snapshot(30, 60).You; you.Position != 0 || len(you.Orders) != 0 {
		t.Fatalf("after closing everything: %+v", you)
	}
}

func (r Request) at(stop int64) Request { r.Stop = stop; return r }

func TestBookShowsWhatIsYours(t *testing.T) {
	m := open(t, "normal")
	before := m.Snapshot(30, 60)
	bid, ask := before.Bids[0], before.Asks[0]
	if want := float64(bid.Qty) / float64(bid.Qty+ask.Qty); before.Buyers != want {
		t.Errorf("%v of the waiting shares are for buying, want %v", before.Buyers, want)
	}
	// Only the visible part of an order is in the book.
	r := order("buy", "limit", 1_000, bid.Price)
	r.Display = 300
	m.must(t, r)
	m.must(t, order("sell", "stop", 200, 0).at(bid.Price-100))
	s := m.Snapshot(30, 60)
	if l := s.Bids[0]; l.Yours != 300 || l.Qty != bid.Qty+300 || s.Asks[0] != ask {
		t.Errorf("the best prices are %+v and %+v", l, s.Asks[0])
	}
	if s.Buyers != before.Buyers {
		t.Errorf("your own order changed the share of buyers from %v to %v", before.Buyers, s.Buyers)
	}
}

func TestOneNoteForAllTradesOfAnOrder(t *testing.T) {
	m := open(t, "normal")
	m.must(t, order("buy", "market", 8_000, 0))
	s := m.Snapshot(30, 60)
	want := fmt.Sprintf("Bought 8,000 at %.2f on average", s.You.Entry/100)
	if len(s.Notes) != 1 || s.Notes[0].Text != want {
		t.Errorf("notes are %+v, want %q", s.Notes, want)
	}
	m.must(t, order("sell", "limit", 100, s.Bids[0].Price))
	want = fmt.Sprintf("Sold 100 at %.2f", float64(s.Bids[0].Price)/100)
	if got := m.Snapshot(30, 60).Notes[0].Text; got != want {
		t.Errorf("the note is %q, want %q", got, want)
	}
}

func TestRefusals(t *testing.T) {
	m := open(t, "normal")
	last := m.Snapshot(30, 60).Last
	post := order("buy", "limit", 100, last+500)
	post.PostOnly = true
	for _, c := range []struct {
		name string
		r    Request
		want string
	}{
		{"no size", order("buy", "limit", 0, last), "not valid"},
		{"too large", order("buy", "limit", 60_000, last), "limit of 50,000"},
		{"post-only that trades", post, "post-only"},
		{"unknown side", order("hold", "limit", 1, last), "unknown option"},
		{"unknown type", order("buy", "maybe", 1, last), "unknown option"},
		{"nothing to cancel", Request{Op: "cancel", ID: 1 << 40}, "no longer working"},
		{"another trader's order", Request{Op: "cancel", ID: 1}, ""},
		{"speed of zero", Request{Op: "speed"}, "speed"},
		{"speed that is not a number", Request{Op: "speed", Speed: math.NaN()}, "speed"},
		{"too much news", Request{Op: "news", Bps: 5000}, "at most"},
		{"unknown scenario", Request{Op: "reset", Scenario: "nope"}, "unknown scenario"},
		{"unknown request", Request{Op: "dance"}, "unknown request"},
	} {
		err := m.Do(c.r)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: got %v, want an error about %q", c.name, err, c.want)
		}
	}
}

func TestClockControls(t *testing.T) {
	m := open(t, "normal")
	at := func() int64 { return m.Snapshot(30, 1).Time }
	if at() != WarmUp {
		t.Fatalf("opened at %d s, want %d", at(), WarmUp)
	}
	m.must(t, Request{Op: "speed", Speed: 60})
	for range 10 {
		m.Advance(0.05)
	}
	if got := at() - WarmUp; got != 30 {
		t.Errorf("half a second at 60x moved the market by %d s, want 30", got)
	}
	m.must(t, Request{Op: "pause", Paused: true})
	before := at()
	m.Advance(1)
	if at() != before {
		t.Error("the market moved while paused")
	}
	m.must(t, Request{Op: "pause"})
	m.Advance(3600) // a laptop that slept for an hour
	if got := at() - before; got > 60 {
		t.Errorf("the market jumped %d s after a stall", got)
	}
}

func TestBars(t *testing.T) {
	m := open(t, "busy")
	m.must(t, Request{Op: "speed", Speed: MaxSpeed})
	for range 100 {
		m.Advance(1)
	}
	short, long := m.Snapshot(5, 500).Bars, m.Snapshot(60, 41).Bars
	if len(long) != 41 || len(short) != 500 {
		t.Fatalf("%d and %d bars", len(short), len(long))
	}
	sums := map[int64]Bar{}
	for _, b := range short {
		k := b.Time / 60 * 60
		s, ok := sums[k]
		if !ok {
			s = Bar{Time: k, Open: b.Open, High: b.High, Low: b.Low}
		}
		s.High, s.Low, s.Close, s.Volume = max(s.High, b.High), min(s.Low, b.Low), b.Close, s.Volume+b.Volume
		s.Value, s.book = b.Value, b.book
		sums[k] = s
	}
	for i, b := range long {
		if i > 0 && b.Time != long[i-1].Time+60 {
			t.Fatalf("bars skip from %d to %d", long[i-1].Time, b.Time)
		}
		if b.Low > min(b.Open, b.Close) || b.High < max(b.Open, b.Close) || b.Value == 0 {
			t.Fatalf("impossible bar %+v", b)
		}
		if i > 0 && !reflect.DeepEqual(b, sums[b.Time]) {
			t.Fatalf("bar %+v does not match its parts %+v", b, sums[b.Time])
		}
	}
	// Quiet or not, a session longer than the history stays within its cap.
	if len(m.bars) > maxBars {
		t.Fatalf("%d bars kept", len(m.bars))
	}
}

func TestHeatShowsWaitingOrders(t *testing.T) {
	m := open(t, "normal")
	at := m.Snapshot(30, 60).Last - 12
	// shares reads the cell for that price in the newest bar.
	shares := func() float64 {
		s := m.Snapshot(30, 60)
		h := s.Heat
		if len(h.Cells) != len(s.Bars)*h.Rows || h.Rows > heatRows+1 {
			t.Fatalf("%d cells for %d bars and %d rows", len(h.Cells), len(s.Bars), h.Rows)
		}
		for _, b := range s.Bars {
			if b.Low < h.Low || b.High >= h.Low+h.Step*int64(h.Rows) {
				t.Fatalf("bar from %d to %d is outside a map that starts at %d", b.Low, b.High, h.Low)
			}
		}
		row := int((at - h.Low) / h.Step)
		level := float64(strings.IndexByte(heatScale, h.Cells[(len(s.Bars)-1)*h.Rows+row])) / 63
		return level * level * float64(h.Most)
	}
	m.must(t, Request{Op: "speed", Speed: 1})
	before := shares()
	m.must(t, order("buy", "limit", 9000, at))
	m.Advance(1)
	if got := shares(); got < before+7500 {
		t.Errorf("9,000 more shares are waiting, but the map went from %.0f to %.0f", before, got)
	}
	m.must(t, Request{Op: "cancel-all"})
	m.Advance(1)
	if got := shares(); got > before+1500 {
		t.Errorf("the order is gone, but the map still shows %.0f instead of %.0f", got, before)
	}
}

func TestScreenShowsWhatInvestorsHaveInMind(t *testing.T) {
	if got := open(t, "normal").Snapshot(30, 60).Wishes; got != nil {
		t.Errorf("a market without investors shows %d rows", len(got))
	}
	m := open(t, "investors")
	s := m.Snapshot(30, 60)
	if len(s.Wishes) != s.Heat.Rows {
		t.Fatalf("%d rows, but the map has %d", len(s.Wishes), s.Heat.Rows)
	}
	most := int64(0)
	for row, got := range s.Wishes {
		want, low := int64(0), s.Heat.Low+int64(row)*s.Heat.Step
		for _, w := range m.sim.Wishes() {
			if low <= w.Price && w.Price < low+s.Heat.Step {
				want += w.Shares
			}
		}
		if got != want {
			t.Errorf("from %d investors want to trade %d shares, but the screen says %d", low, want, got)
		}
		most = max(most, got)
	}
	if most < 10_000 {
		t.Errorf("no row has more than %d shares", most)
	}
}

func TestHiddenAuctionPrice(t *testing.T) {
	for scenario, blind := range map[string]bool{"flash-crash": false, "flash-crash-blind-halt": true} {
		m := open(t, scenario)
		m.must(t, Request{Op: "speed", Speed: 10})
		for !m.Snapshot(30, 1).Halted {
			m.Advance(0.1)
		}
		m.Advance(1)
		if s := m.Snapshot(30, 1); s.Blind != blind || (s.Indicative.Qty == 0) != blind {
			t.Errorf("%s: blind %v, auction price %+v", scenario, s.Blind, s.Indicative)
		}
	}
}

func TestHaltOnScreen(t *testing.T) {
	m := open(t, "normal")
	m.must(t, Request{Op: "dump"})
	m.must(t, Request{Op: "speed", Speed: 10})
	for range 200 {
		m.Advance(0.1)
		if s := m.Snapshot(30, 60); s.Halted {
			if !s.Auction || s.EndsIn <= 0 || s.EndsIn > 60 || s.Halts != 1 {
				t.Fatalf("auction %v, ends in %d, %d halts", s.Auction, s.EndsIn, s.Halts)
			}
			if err := m.Do(order("buy", "market", 100, 0)); err == nil || !strings.Contains(err.Error(), "auction") {
				t.Fatalf("a market order during a halt: %v", err)
			}
			return
		}
	}
	t.Fatal("dumping 200,000 shares did not halt trading")
}

func TestReset(t *testing.T) {
	m := open(t, "normal")
	m.must(t, order("buy", "market", 100, 0))
	m.must(t, Request{Op: "speed", Speed: 60})
	m.must(t, Request{Op: "reset", Scenario: "thin", Seed: 9})
	s := m.Snapshot(30, 60)
	if s.Scenario != "thin" || s.Seed != 9 || s.Speed != 60 || s.You.Position != 0 || s.Time != WarmUp {
		t.Fatalf("after a reset: %s seed %d speed %v position %d time %d", s.Scenario, s.Seed, s.Speed, s.You.Position, s.Time)
	}
	m.Advance(1)
	if got := m.Snapshot(30, 60); got.Volume <= s.Volume || got.Tape[0].ID == s.Tape[0].ID {
		t.Error("the new market does not reach the screen")
	}
}

func TestSnapshotIsJSON(t *testing.T) {
	names, _ := sim.Scenarios()
	for _, name := range names {
		if _, err := json.Marshal(open(t, name).Snapshot(30, 90)); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// The page about the API must describe every field and every request.
func TestAPIPageIsComplete(t *testing.T) {
	page, err := os.ReadFile("../docs/api.md")
	if err != nil {
		t.Fatal(err)
	}
	// A market with something in every field.
	m := open(t, "normal")
	m.must(t, order("buy", "market", 500, 0))
	m.must(t, order("buy", "limit", 100, m.Snapshot(30, 1).Bids[0].Price))
	m.must(t, pieces("sell", 5_000, 60, true))
	m.play(t, 10)
	racing := open(t, "normal")
	racing.must(t, Request{Op: "race", Level: "easy", Seed: 1})
	text, err := json.Marshal([]Snapshot{m.Snapshot(30, 90), racing.Snapshot(30, 90)})
	if err != nil {
		t.Fatal(err)
	}
	var snapshot any
	if err := json.Unmarshal(text, &snapshot); err != nil {
		t.Fatal(err)
	}
	missing := map[string]bool{}
	described := func(name string) bool { // as `name` or as `you.name`
		return strings.Contains(string(page), "`"+name+"`") || strings.Contains(string(page), "."+name+"`")
	}
	var visit func(any)
	visit = func(v any) {
		switch v := v.(type) {
		case map[string]any:
			for name, inner := range v {
				missing[name] = missing[name] || !described(name)
				visit(inner)
			}
		case []any:
			for _, inner := range v {
				visit(inner)
			}
		}
	}
	visit(snapshot)
	request := reflect.TypeFor[Request]()
	for i := range request.NumField() {
		name := request.Field(i).Tag.Get("json")
		missing[name] = missing[name] || !described(name)
	}
	for name, yes := range missing {
		if yes {
			t.Errorf("the page does not describe %q", name)
		}
	}

	code, err := os.ReadFile("live.go")
	if err != nil {
		t.Fatal(err)
	}
	ops := regexp.MustCompile(`\n\tcase "([a-z-]+)":`).FindAllStringSubmatch(string(code), -1)
	if len(ops) < 11 {
		t.Fatalf("found only %d requests in the code", len(ops))
	}
	for _, op := range ops {
		if !strings.Contains(string(page), "\n| `"+op[1]+"` |") {
			t.Errorf("the page does not describe the request %q", op[1])
		}
	}
}

func TestRecordedSession(t *testing.T) {
	cfg, err := sim.NewConfig("normal", 1)
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	m := New(cfg, journal.NewWriter(&buf, cfg.Venue().Engine))
	if err := m.Do(Request{Op: "reset", Scenario: "normal"}); err == nil {
		t.Error("a recorded session must not be restarted")
	}
	m.must(t, order("buy", "market", 100, 0))
	m.Advance(1)
	if err := m.Close(); err != nil {
		t.Fatal(err)
	}
	if res, err := journal.Replay(&buf, nil); err != nil || !res.Complete {
		t.Fatalf("replay: complete %v, %v", res.Complete, err)
	}
}
