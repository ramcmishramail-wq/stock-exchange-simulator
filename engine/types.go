// Package engine is a deterministic matching engine for one instrument.
//
// It accepts commands and returns the events they caused. It holds no clock,
// no randomness and no goroutines, so the same commands always give the same
// events. All prices are whole ticks and all sizes are whole shares.
package engine

import "fmt"

// Limits on a single order. They keep notional values well inside int64.
const (
	MaxPrice = 1_000_000
	MaxQty   = 1_000_000
)

// Side of an order.
type Side uint8

const (
	None Side = iota // used for auction trades, which have no aggressor
	Buy
	Sell
)

// Opposite returns the other side.
func (s Side) Opposite() Side {
	switch s {
	case Buy:
		return Sell
	case Sell:
		return Buy
	}
	return None
}

func (s Side) String() string { return name(s, "none", "buy", "sell") }

// Type is the kind of order.
type Type uint8

const (
	Limit Type = iota
	Market
	StopMarket // becomes a market order once the stop price trades
	StopLimit  // becomes a limit order once the stop price trades
)

func (t Type) String() string { return name(t, "limit", "market", "stop", "stop-limit") }

// TIF (time in force) says what happens to the part that cannot trade at once.
type TIF uint8

const (
	GTC TIF = iota // rest in the book until cancelled
	IOC            // cancel the remainder
	FOK            // fill completely or not at all
)

func (t TIF) String() string { return name(t, "gtc", "ioc", "fok") }

// Phase of the trading session.
type Phase uint8

const (
	Continuous Phase = iota // orders match on arrival
	Auction                 // orders collect until Uncross
)

func (p Phase) String() string { return name(p, "continuous", "auction") }

// Action is what a Command asks for.
type Action uint8

const (
	New Action = iota
	Cancel
	Replace
	StartAuction
	Uncross
	SetReference // moves the centre of the price band to Price
)

func (a Action) String() string {
	return name(a, "new", "cancel", "replace", "start-auction", "uncross", "set-reference")
}

// Command is one instruction to the engine. Fields that an action does not use
// are ignored.
type Command struct {
	Action   Action `json:"a"`
	Owner    int32  `json:"o,omitempty"`
	OrderID  uint64 `json:"id,omitempty"` // Cancel and Replace
	Side     Side   `json:"s,omitempty"`
	Type     Type   `json:"t,omitempty"`
	TIF      TIF    `json:"f,omitempty"`
	Price    int64  `json:"p,omitempty"`
	Stop     int64  `json:"sp,omitempty"`
	Qty      int64  `json:"q,omitempty"`
	Display  int64  `json:"d,omitempty"` // iceberg peak; 0 shows everything
	PostOnly bool   `json:"po,omitempty"`
}

// EventKind is what happened.
type EventKind uint8

const (
	Accepted  EventKind = iota
	Rejected            // the command had no effect
	Traded              // OrderID is the taker (or the buyer in an auction)
	Canceled            // Qty is the unfilled size that left the engine
	Replaced            // Qty is the new open size, PrevQty the old one
	Triggered           // a stop order became live
	PhaseChanged
)

func (k EventKind) String() string {
	return name(k, "accepted", "rejected", "traded", "canceled", "replaced", "triggered", "phase")
}

// Reason explains a rejection, a cancellation or a phase change.
type Reason uint8

const (
	NoReason Reason = iota
	ByUser
	BadOrder
	UnknownOrder
	NotOwner
	WouldCross         // post-only order would have traded
	NotInAuction       // order type is not allowed while an auction is open
	WrongPhase         // Uncross outside an auction, or StartAuction inside one
	Unfilled           // IOC, FOK or market remainder
	SelfTrade          // resting order removed so an owner does not trade with itself
	PriceBand          // trade would have left the price band
	StopNotReplaceable // stops are cancelled and re-entered instead
)

func (r Reason) String() string {
	return name(r, "", "by user", "bad order", "unknown order", "not owner", "would cross",
		"not in auction", "wrong phase", "unfilled", "self trade", "price band", "stop not replaceable")
}

// Event is one thing that happened. Which fields are set depends on Kind.
type Event struct {
	Seq     uint64
	Kind    EventKind
	Reason  Reason
	Phase   Phase
	OrderID uint64
	Owner   int32
	Side    Side // side of OrderID
	Price   int64
	Qty     int64
	PrevQty int64

	// Trades only.
	MakerID    uint64 // or the seller in an auction
	MakerOwner int32
	Aggressor  Side
}

func (e Event) String() string {
	return fmt.Sprintf("#%d %s order=%d owner=%d %s %d@%d maker=%d/%d %s",
		e.Seq, e.Kind, e.OrderID, e.Owner, e.Side, e.Qty, e.Price, e.MakerID, e.MakerOwner, e.Reason)
}

func name[T ~uint8](v T, names ...string) string {
	if int(v) < len(names) {
		return names[v]
	}
	return fmt.Sprintf("unknown(%d)", uint8(v))
}
