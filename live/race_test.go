package live

import (
	"bytes"
	"math"
	"strings"
	"testing"

	"github.com/ramcmishramail-wq/stock-exchange-simulator/engine"
	"github.com/ramcmishramail-wq/stock-exchange-simulator/journal"
	"github.com/ramcmishramail-wq/stock-exchange-simulator/sim"
)

// startRace opens a market and a race in it, ready to go.
func startRace(t *testing.T, level string, seed uint64) *Market {
	t.Helper()
	m := open(t, "thin")
	m.must(t, Request{Op: "race", Level: level, Seed: seed})
	return m
}

// steps runs a race for some seconds, or to its end. After every step of the
// market, act may do something.
func (m *Market) steps(t *testing.T, seconds int64, act func()) *Race {
	t.Helper()
	m.must(t, Request{Op: "speed", Speed: 1})
	m.must(t, Request{Op: "pause"})
	for end := m.sim.Steps() + seconds*sim.StepsPerSecond; m.sim.Steps() < end && m.race.running(); {
		m.Advance(1.0 / sim.StepsPerSecond)
		if act != nil && m.race.running() {
			act()
		}
	}
	return m.Snapshot(30, 60).Race
}

func TestRaceBegins(t *testing.T) {
	m := open(t, "thin")
	m.must(t, Request{Op: "speed", Speed: 60})
	m.must(t, Request{Op: "race", Level: "hard", Seed: 7})
	s := m.Snapshot(30, 60)
	if s.Scenario != "normal" || s.Seed != 7 || s.Time != WarmUp || !s.Paused || s.Speed != 10 || s.You.Without == 0 {
		t.Errorf("a race begins with scenario %s, seed %d, time %d, paused %v, speed %v and %d as the price without you", s.Scenario, s.Seed, s.Time, s.Paused, s.Speed, s.You.Without)
	}
	want := Race{Level: "hard", Shares: 20_000, Seconds: 600, EndsIn: 600}
	if s.Race == nil || *s.Race != want {
		t.Fatalf("the race is %+v", s.Race)
	}
	m.Advance(1)
	if got := m.Snapshot(30, 60); got.Time != WarmUp {
		t.Error("it began before anyone said so")
	}
	m.must(t, Request{Op: "speed", Speed: 1})
	m.must(t, Request{Op: "race", Level: "easy", Seed: 7})
	if s := m.Snapshot(30, 60); s.Speed != 1 || s.Race.Level != "easy" {
		t.Errorf("speed %v and level %s", s.Speed, s.Race.Level)
	}
}

// Both sides begin in the same market, whether it can be copied or has to be played again.
func TestRaceIsFair(t *testing.T) {
	for _, withLoner := range []bool{false, true} {
		m := crowded(t, "thin", withLoner)
		m.must(t, Request{Op: "race", Level: "hard", Seed: 7})
		if you := digest(m.sim); digest(m.race.rival.sim) != you || digest(m.without) != you {
			t.Errorf("with a loner %v: the three markets of a race differ before it begins", withLoner)
		}
	}
}

// Whoever does exactly what the computer does must end up exactly where it does.
func TestRaceWithEqualTradesIsATie(t *testing.T) {
	for level, order := range levels {
		m := startRace(t, level, 4)
		order.Side, order.Shares, order.Seconds = engine.Buy, raceShares, raceSeconds
		you := order.New(m.sim.You())
		half := m.steps(t, raceSeconds/2, you.Act)
		if half.EndsIn != raceSeconds/2 || half.Result != "" || half.You != half.Rival || half.You.Shares < 8_000 || half.You.Shares > 12_000 {
			t.Errorf("%s: half way it is %+v", level, half)
		}
		got := m.steps(t, raceSeconds, you.Act)
		if got.Result != "tied" || got.You != got.Rival || got.You.Shares != raceShares || got.EndsIn != 0 || got.Played != 1 || got.Won != 0 {
			t.Errorf("%s: at the end it is %+v", level, got)
		}
	}
}

func TestRaceTradesTheRestWhenTimeIsUp(t *testing.T) {
	for _, c := range []struct {
		name   string
		before []Request
		tip    string
	}{
		{"nothing bought", nil, "You still needed 20,000 shares when time was up, "},
		{"too few, and an order in the book", []Request{order("buy", "market", 5_000, 0), order("buy", "limit", 9_000, 9_000)}, "You still needed 15,000 shares when time was up, "},
		{"too many", []Request{order("buy", "market", 30_000, 0)}, ""},
		{"a short position", []Request{order("sell", "market", 10_000, 0)}, "You still needed 30,000 shares when time was up, "},
		{"exactly enough", []Request{order("buy", "market", 20_000, 0)}, "Buying at once cost you "},
	} {
		m := startRace(t, "hard", 2)
		for _, r := range c.before {
			m.must(t, r)
		}
		got := m.steps(t, 2*raceSeconds, nil)
		s := m.Snapshot(30, 60)
		if got.Result != "lost" || got.You.Shares != raceShares || got.Rival.Shares != raceShares || got.You.Extra <= got.Rival.Extra {
			t.Errorf("%s: %+v", c.name, got)
		}
		if s.You.Position != raceShares || len(s.You.Orders) != 0 || s.You.Large != nil || !s.Paused || s.Time != WarmUp+raceSeconds {
			t.Errorf("%s: position %d, orders %+v, large order %+v, paused %v at %d", c.name, s.You.Position, s.You.Orders, s.You.Large, s.Paused, s.Time)
		}
		if !strings.HasPrefix(got.Tip, c.tip) {
			t.Errorf("%s: the tip is %q", c.name, got.Tip)
		}
	}
}

func TestTips(t *testing.T) {
	for want, b := range map[string]buyer{
		"": {waited: part{20_000, 99}, taken: part{0, -5}},
		"You had 1,000 shares too many when time was up, and selling them cost 12.":            {taken: part{21_000, 900}, late: part{-1_000, 1_200}},
		"You still needed 1,000 shares when time was up, and buying them all at once cost 12.": {taken: part{19_000, 900}, late: part{1_000, 1_200}},
		"Buying at once cost you 1,234.":            {waited: part{10_000, 1_000}, taken: part{10_000, 123_400}},
		"Your waiting orders cost you 10, because ": {waited: part{10_000, 1_000}, taken: part{10_000, 900}},
	} {
		if got := (&race{you: &b}).tip(); !strings.HasPrefix(got, want) || (got == "") != (want == "") {
			t.Errorf("got %q, want %q", got, want)
		}
	}
}

// What the race says must be what the accounts say: the money paid, less what the
// shares were worth without you at each moment.
func TestRaceAgreesWithTheAccounts(t *testing.T) {
	m := startRace(t, "easy", 5)
	worth := map[*sim.Sim]float64{}
	for _, s := range []*sim.Sim{m.sim, m.race.rival.sim} {
		s.Venue.Listen(func(events []engine.Event) {
			for _, e := range events {
				if e.Kind != engine.Traded {
					continue
				}
				for owner, side := range map[int32]engine.Side{e.Owner: e.Side, e.MakerOwner: e.Side.Opposite()} {
					if owner == sim.You && side == engine.Buy {
						worth[s] += float64(e.Qty) * m.without.Mid()
					} else if owner == sim.You {
						worth[s] -= float64(e.Qty) * m.without.Mid()
					}
				}
			}
		})
	}
	// Wait, take, sell a little and be left with too few.
	got := m.steps(t, 2*raceSeconds, func() {
		switch s := m.sim.Steps(); {
		case s%200 == 0:
			m.must(t, Request{Op: "wait", Side: "buy", Qty: 1_000})
		case s%770 == 0:
			m.must(t, order("buy", "market", 300, 0))
		case s%1_990 == 0:
			m.must(t, order("sell", "market", 200, 0))
		}
	})
	if m.race.you.waited.shares == 0 || m.race.you.taken.shares == 0 || m.race.you.late.shares == 0 {
		t.Fatalf("this should mix ways of trading: %+v", m.race.you)
	}
	for name, c := range map[string]struct {
		s     *sim.Sim
		extra float64
	}{"you": {m.sim, got.You.Extra}, "rival": {m.race.rival.sim, got.Rival.Extra}} {
		a := c.s.Venue.Ledger.Account(sim.You)
		if want := (-a.Cash.Ticks() - worth[c.s]) / 100; math.Abs(c.extra-want) > 1e-6 {
			t.Errorf("%s: the race says %v extra and the accounts %v", name, c.extra, want)
		}
	}
}

func TestRaceRules(t *testing.T) {
	m := startRace(t, "easy", 1)
	refused := func(r Request, want string) {
		t.Helper()
		if err := m.Do(r); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%+v: got %v, want an error about %q", r, err, want)
		}
	}
	refused(pieces("buy", 1_000, 60, true), "yourself")
	refused(Request{Op: "news", Bps: 60}, "during a race")
	refused(Request{Op: "dump"}, "during a race")
	refused(Request{Op: "race", Level: "cheat"}, "choose easy, hard or expert")
	refused(Request{Op: "race"}, "choose easy, hard or expert")
	value := func() float64 { b := m.Snapshot(30, 60).Bars; return b[len(b)-1].Value }
	if m.steps(t, 10, nil); value() != 0 {
		t.Error("the true value can be seen during a race")
	}
	m.steps(t, raceSeconds, nil)
	if value() == 0 {
		t.Error("the true value is still hidden after the race")
	}
	// Afterwards the market goes on, and the result stays.
	over := *m.Snapshot(30, 60).Race
	m.must(t, Request{Op: "pause"})
	m.must(t, Request{Op: "news", Bps: 60})
	m.must(t, order("sell", "market", 5_000, 0))
	m.Advance(1)
	if s := m.Snapshot(30, 60); *s.Race != over || s.You.Position != raceShares-5_000 || s.Time <= WarmUp+raceSeconds {
		t.Errorf("after the race: %+v, position %d at %d", s.Race, s.You.Position, s.Time)
	}
	m.must(t, Request{Op: "pause", Paused: true})
	m.must(t, Request{Op: "leave-race"})
	if s := m.Snapshot(30, 60); s.Race != nil || s.Paused {
		t.Errorf("after leaving: race %+v, paused %v", s.Race, s.Paused)
	}
}

func TestLeavingARace(t *testing.T) {
	m := startRace(t, "easy", 1)
	m.steps(t, 60, nil)
	m.must(t, Request{Op: "leave-race"})
	m.must(t, pieces("buy", 1_000, 60, true))
	m.steps(t, 0, nil)
	m.Advance(1)
	s := m.Snapshot(30, 60)
	if s.Race != nil || s.Bars[len(s.Bars)-1].Value == 0 || s.Time <= WarmUp+60 {
		t.Errorf("race %+v at %d", s.Race, s.Time)
	}
	if m.records["easy"].played != 0 {
		t.Error("a race that you left counts")
	}
}

// If trading is halted when time is up, the last shares have to wait for the auction.
func TestRaceEndsAfterAHalt(t *testing.T) {
	m := startRace(t, "hard", 1)
	m.steps(t, raceSeconds-20, nil)
	m.sim.Dump(200_000, 10_000) // only in your market
	r := m.steps(t, 20, nil)
	s := m.Snapshot(30, 60)
	if !s.Halted || r.Result != "" || r.EndsIn != 0 {
		t.Fatalf("halted %v, race %+v", s.Halted, r)
	}
	for _, r := range []Request{order("buy", "limit", 100, 9_000), {Op: "wait", Side: "buy", Qty: 100}, {Op: "cancel-large"}, {Op: "cancel-all"}, {Op: "flatten"}} {
		if err := m.Do(r); err == nil || err.Error() != "time is up" {
			t.Errorf("%s: %v", r.Op, err)
		}
	}
	r = m.steps(t, 200, nil)
	if r.Result == "" || r.You.Shares != raceShares || m.Snapshot(30, 60).Halted {
		t.Errorf("in the end: %+v", r)
	}
}

func TestRecordOfRaces(t *testing.T) {
	m := open(t, "normal")
	play := func(level string, seed uint64, every int64) *Race {
		m.must(t, Request{Op: "race", Level: level, Seed: seed})
		return m.steps(t, 2*raceSeconds, func() {
			if every > 0 && m.sim.Steps()%every == 0 {
				need := raceShares - m.sim.You().Position()
				if need > 0 {
					m.must(t, Request{Op: "wait", Side: "buy", Qty: min(1_000, need)})
				}
			}
		})
	}
	first := play("easy", 2, 200)
	if first.Result != "won" || first.Won != 1 || first.Played != 1 || first.Tip != "" {
		t.Errorf("patience should beat the easy computer: %+v", first)
	}
	if lost := play("easy", 2, 0); lost.Result != "lost" || lost.Won != 1 || lost.Played != 2 || lost.Rival != first.Rival {
		t.Errorf("the same day again, doing nothing: %+v", lost)
	}
	if other := play("hard", 2, 0); other.Won != 0 || other.Played != 1 {
		t.Errorf("another level has its own record: %+v", other)
	}
	m.must(t, Request{Op: "reset", Scenario: "thin", Seed: 3})
	if s := m.Snapshot(30, 60); s.Race != nil || m.records["easy"] != (record{1, 2}) {
		t.Errorf("after another market: %+v, %+v", s.Race, m.records)
	}
}

func TestNoRaceInARecordedSession(t *testing.T) {
	cfg, err := sim.NewConfig("normal", 1)
	if err != nil {
		t.Fatal(err)
	}
	m := New(cfg, journal.NewWriter(&bytes.Buffer{}, cfg.Venue().Engine))
	if err := m.Do(Request{Op: "race", Level: "easy"}); err == nil || !strings.Contains(err.Error(), "recorded") {
		t.Errorf("got %v", err)
	}
	if s := m.Snapshot(30, 60); s.Race != nil || s.Paused {
		t.Error("the refusal changed something")
	}
}

func TestWaitAtTheBestPrice(t *testing.T) {
	m := open(t, "normal")
	wait := func(side string, qty int64) []Order {
		t.Helper()
		m.must(t, Request{Op: "wait", Side: side, Qty: qty})
		return m.Snapshot(30, 60).You.Orders
	}
	s := m.Snapshot(30, 60)
	bid, ask := s.Bids[0].Price, s.Asks[0].Price
	if s.You.Bid != bid || s.You.Ask != ask {
		t.Fatalf("the best prices of the others are %d and %d, not %d and %d", bid, ask, s.You.Bid, s.You.Ask)
	}
	first := wait("buy", 1_000)
	if len(first) != 1 || first[0].Price != bid || first[0].Qty != 1_000 || first[0].Side != "buy" {
		t.Fatalf("waiting with 1,000 at %d: %+v", bid, first)
	}
	// Asking for more keeps the first order and its place in the queue.
	if more := wait("buy", 1_500); len(more) != 2 || more[0] != first[0] || more[1].Qty != 500 || more[1].Price != bid {
		t.Errorf("waiting with 1,500: %+v", more)
	}
	if same := wait("buy", 1_500); len(same) != 2 {
		t.Errorf("asking again changed something: %+v", same)
	}
	if fewer := wait("buy", 1_200); len(fewer) != 2 || fewer[0] != first[0] || fewer[1].Qty != 200 {
		t.Errorf("waiting with 1,200: %+v", fewer)
	}
	// Orders at other prices go, but only on the same side, and stops stay.
	m.must(t, order("buy", "limit", 700, bid-3))
	m.must(t, order("buy", "stop", 100, 0).at(ask+500))
	if n := len(wait("sell", 300)); n != 5 {
		t.Errorf("waiting to sell as well leaves %d orders, want 5", n)
	}
	got := map[string]int64{}
	for _, o := range wait("buy", 1_000) {
		got[o.Side+" "+o.Type] += o.Qty
		if o.Type == "limit" && o.Side == "buy" && o.Price != bid {
			t.Errorf("an order was left at %d", o.Price)
		}
	}
	if got["buy limit"] != 1_000 || got["sell limit"] != 300 || got["buy stop"] != 100 {
		t.Errorf("left with %v", got)
	}
	if notes := m.Snapshot(30, 60).Notes; len(notes) != 0 {
		t.Errorf("moving orders made notes: %+v", notes)
	}

	// Your own better price does not count as the best one.
	m.must(t, Request{Op: "cancel-all"})
	m.must(t, order("sell", "limit", 100, ask+1))
	m.must(t, order("buy", "limit", 100, bid-1))
	if s := m.Snapshot(30, 60); s.You.Bid != bid || s.You.Ask != ask {
		t.Errorf("orders behind the best price changed it to %d and %d", s.You.Bid, s.You.Ask)
	}
	m.must(t, Request{Op: "cancel-all"})
	for m.must(t, Request{Op: "speed", Speed: 1}); ask <= bid+1; m.Advance(0.1) {
		s := m.Snapshot(30, 60)
		bid, ask = s.You.Bid, s.You.Ask
	}
	m.must(t, order("buy", "limit", 100, bid+1))
	if s := m.Snapshot(30, 60); s.Bids[0].Price != bid+1 || s.You.Bid != bid {
		t.Errorf("the best bid is your own %d, but the others are said to bid %d", s.Bids[0].Price, s.You.Bid)
	}
	if o := wait("buy", 100); len(o) != 1 || o[0].Price != bid {
		t.Errorf("waiting where the others do: %+v", o)
	}
	for _, c := range []struct {
		r    Request
		want string
	}{
		{Request{Op: "wait", Side: "buy"}, "not valid"},
		{Request{Op: "wait", Side: "up", Qty: 1}, "unknown option"},
		{Request{Op: "wait", Side: "buy", Qty: 50_001}, "limit of 50,000"},
	} {
		if err := m.Do(c.r); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%+v: got %v, want an error about %q", c.r, err, c.want)
		}
	}
	m.must(t, Request{Op: "wait", Side: "buy", Qty: 50_000}) // replacing an order needs only its own room
	m.must(t, Request{Op: "wait", Side: "buy", Qty: 50_000})
	m.must(t, Request{Op: "dump"})
	m.play(t, 60)
	if s := m.Snapshot(30, 60); s.Halted {
		if err := m.Do(Request{Op: "wait", Side: "sell", Qty: 1}); err == nil || !strings.Contains(err.Error(), "during an auction") {
			t.Errorf("during a halt: %v", err)
		}
	}
}
