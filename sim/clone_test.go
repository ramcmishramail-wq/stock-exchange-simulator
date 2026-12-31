package sim

import (
	"strings"
	"testing"

	"github.com/ramcmishramail-wq/stock-exchange-simulator/engine"
)

func playTo(s *Sim, second int64) *Sim {
	for s.Second() < second && s.Step() {
	}
	return s
}

func digest(s *Sim) string { return s.Venue.Digest().String() }

// A copy goes on as the market it was made of, and making one changes nothing.
func TestCloneGoesOnAlike(t *testing.T) {
	names, _ := Scenarios()
	for _, name := range names {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			c := config(t, name, 4, 2400)
			whole := playTo(New(c, nil), hour)
			original, halted := New(c, nil), false
			// In the opening auction, on an ordinary morning, in the middle of the crash if there
			// is one, and in the closing auction.
			for _, second := range []int64{30, 700, int64(c.CrashAt) + 17, 1900, 2300} {
				playTo(original, second)
				halted = halted || original.Halts() > 0 && original.auction()
				twin, err := original.Clone()
				if err != nil {
					t.Fatal(err)
				}
				if digest(twin) != digest(original) {
					t.Fatalf("after %d seconds, the copy has another past", second)
				}
				if playTo(twin, hour); digest(twin) != digest(whole) || twin.Halts() != whole.Halts() || !twin.Closed() {
					t.Errorf("a copy made after %d seconds had another day", second)
				}
				if err := twin.Venue.Ledger.Check(); err != nil {
					t.Error(err)
				}
			}
			if playTo(original, hour); digest(original) != digest(whole) {
				t.Error("the copies changed the market they were made of")
			}
			if name == "flash-crash" && !halted {
				t.Error("no copy was made during a halt")
			}
		})
	}
}

// Whatever happens in a copy stays there.
func TestCloneIsSeparate(t *testing.T) {
	c := config(t, "investors", 1, 0)
	whole := playTo(New(c, nil), 1200)
	original := playTo(New(c, nil), 600)
	twin, err := original.Clone()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := twin.Venue.Submit(engine.Command{Owner: You, Side: engine.Buy, Type: engine.Market, Qty: 40_000}); err != nil {
		t.Fatal(err)
	}
	twin.News(50)
	twin.Dump(100_000, 1_000)
	twin.Add(Group{"Guest", 3, 1_000, newNoise})
	playTo(twin, 1200)
	if twin.You().Position() == 0 || twin.halts == 0 && twin.Value() == original.Value() || len(twin.agents) != len(original.agents)+4 {
		t.Error("the copy does not do what it is told")
	}
	if playTo(original, 1200); digest(original) != digest(whole) || original.Value() != whole.Value() || original.You().Position() != 0 {
		t.Error("what happened in the copy changed the original")
	}
}

type stubborn struct{}

func (stubborn) Act() {}

func TestOnlyClonersCanBeCloned(t *testing.T) {
	c := config(t, "normal", 1, 0)
	c.Extra = []Group{{"Guest", 1, 1_000, func(*Trader) Strategy { return stubborn{} }}}
	if _, err := New(c, nil).Clone(); err == nil || !strings.Contains(err.Error(), "sim.stubborn has no Clone method") {
		t.Errorf("got %v", err)
	}
}
