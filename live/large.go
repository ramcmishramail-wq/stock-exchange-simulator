package live

import (
	"errors"
	"fmt"
	"math"

	"github.com/ramcmishramail-wq/stock-exchange-simulator/algo"
	"github.com/ramcmishramail-wq/stock-exchange-simulator/engine"
	"github.com/ramcmishramail-wq/stock-exchange-simulator/internal/format"
	"github.com/ramcmishramail-wq/stock-exchange-simulator/sim"
)

const maxLarge = 4 * 3600 // the longest a large order may take, in seconds

// large is an order that is traded in small pieces.
type large struct {
	*algo.Work
	acting  bool
	piece   uint64  // the small order that it placed or cancelled last
	priced  int     // how many of its trades are in the next number
	without float64 // what the shares traded were worth in the market without you
}

// Large is a large order in progress. Prices are in ticks.
type Large struct {
	Side    string  `json:"side"`
	Qty     int64   `json:"qty"`
	Done    int64   `json:"done"`
	Average float64 `json:"average"` // the price so far
	EndsIn  int64   `json:"ends_in"` // seconds
}

func (m *Market) startLarge(r Request) error {
	side, err := parseName(r.Side, engine.Buy, engine.Sell)
	if err != nil {
		return err
	}
	switch you := m.sim.You(); {
	case m.large != nil:
		return errors.New("you already have a large order at work: cancel it first")
	case r.Qty <= 0:
		return errors.New(reasons[engine.BadOrder])
	case r.Qty > you.Room(side):
		return m.pastLimit()
	case !(r.Seconds >= 0 && r.Seconds <= maxLarge):
		return fmt.Errorf("a large order can take at most %d hours", maxLarge/3600)
	default:
		m.large = &large{Work: algo.Order{Side: side, Shares: r.Qty, Seconds: r.Seconds, Patient: r.Patient}.New(you)}
	}
	return nil
}

func (m *Market) stopLarge() {
	if m.large != nil {
		m.withLarge(m.large.Stop)
	}
}

// withLarge lets the large order do something, and says so if that finished it.
func (m *Market) withLarge(do func()) {
	l := m.large
	l.acting = true
	do()
	l.acting = false
	for ; l.priced < len(l.Fills); l.priced++ {
		l.without += m.without.Mid() * float64(l.Fills[l.priced].Qty)
	}
	if l.Finished() {
		m.large = nil
		m.say(l.result())
	}
}

// claims is how many more shares a large order needs room for on one side. Without
// this, other orders could take up its room, and it would never finish. The piece
// that waits in the book has its room already.
func (l *large) claims(you *sim.Trader, side engine.Side) int64 {
	if l == nil || l.Side != side {
		return 0
	}
	waiting, _ := you.Order(l.piece)
	return l.Shares - l.Done - waiting.Qty
}

// owns reports whether one of your orders is a piece of the large one.
func (l *large) owns(order uint64) bool { return l != nil && order == l.piece }

// result says how the order went, compared with the market without you.
func (l *large) result() string {
	if l.Done == 0 {
		return "Cancelled the large order before it traded"
	}
	text := done(l.Side) + " " + format.Thousands(l.Done)
	if l.Done < l.Shares {
		text += " of " + format.Thousands(l.Shares)
	}
	text += fmt.Sprintf(" at %s on average", price(l.Average()))
	switch gap := math.Round(l.Average() - l.without/float64(l.Done)); {
	case gap > 0:
		text += fmt.Sprintf(", %s above the price without you", price(gap))
	case gap < 0:
		text += fmt.Sprintf(", %s below the price without you", price(-gap))
	default:
		text += ", the same as the price without you"
	}
	return text
}

func (l *large) snapshot() *Large {
	if l == nil {
		return nil
	}
	return &Large{l.Side.String(), l.Shares, l.Done, l.Average(), int64(math.Ceil(l.Left()))}
}
