// Package venue wraps the matching engine with what an exchange needs around it:
// pre-trade risk checks, accounts, and a journal of every command.
package venue

import (
	"errors"
	"maps"

	"github.com/ramcmishramail-wq/stock-exchange-simulator/engine"
	"github.com/ramcmishramail-wq/stock-exchange-simulator/journal"
	"github.com/ramcmishramail-wq/stock-exchange-simulator/ledger"
)

// ErrPositionLimit is returned for an order that could take its owner past
// their position limit. Such an order never reaches the engine.
var ErrPositionLimit = errors.New("order could exceed the position limit")

// Config sets up a venue.
type Config struct {
	Engine engine.Config `json:"engine"`
	Fees   ledger.Fees   `json:"fees"`
}

// Venue is an exchange for one instrument. It is not safe for concurrent use.
type Venue struct {
	Engine *engine.Engine
	Ledger *ledger.Ledger

	limits    map[int32]int64
	digest    *journal.Digest
	journal   *journal.Writer
	listeners []func([]engine.Event)
}

// New returns an empty venue. j may be nil to run without a journal.
func New(cfg Config, j *journal.Writer) *Venue {
	return &Venue{
		Engine:  engine.NewEngine(cfg.Engine),
		Ledger:  ledger.New(cfg.Fees),
		limits:  make(map[int32]int64),
		digest:  journal.NewDigest(),
		journal: j,
	}
}

// Clone returns a separate copy of the venue at this moment, with the same orders and
// accounts. The copy keeps no journal, and nobody listens to it yet.
func (v *Venue) Clone() *Venue {
	return &Venue{Engine: v.Engine.Clone(), Ledger: v.Ledger.Clone(), limits: maps.Clone(v.limits), digest: v.digest.Clone()}
}

// Listen adds a function that sees every batch of events after the accounts are
// updated. It must not keep the slice or send commands.
func (v *Venue) Listen(f func([]engine.Event)) { v.listeners = append(v.listeners, f) }

// SetLimit caps an owner's position, long or short. 0 removes the cap.
func (v *Venue) SetLimit(owner int32, shares int64) { v.limits[owner] = shares }

// Limit returns an owner's position limit, or 0 if there is none.
func (v *Venue) Limit(owner int32) int64 { return v.limits[owner] }

// Room is how many more shares an owner may order on one side.
func (v *Venue) Room(owner int32, side engine.Side) int64 {
	limit := v.limits[owner]
	if limit == 0 {
		return engine.MaxQty
	}
	a := v.Ledger.Account(owner)
	if side == engine.Buy {
		return max(0, limit-a.Position-a.OpenBuy)
	}
	return max(0, limit+a.Position-a.OpenSell)
}

// Submit checks and applies one command. The events are valid until the next
// call. The error is only ever ErrPositionLimit: anything the engine itself
// refuses comes back as a Rejected event.
func (v *Venue) Submit(c engine.Command) ([]engine.Event, error) {
	switch c.Action {
	case engine.New:
		if c.Qty > 0 && c.Qty > v.Room(c.Owner, c.Side) {
			return nil, ErrPositionLimit
		}
	case engine.Replace:
		o, ok := v.Engine.Order(c.OrderID)
		if ok && o.Owner == c.Owner && c.Qty > o.Qty && c.Qty-o.Qty > v.Room(c.Owner, o.Side) {
			return nil, ErrPositionLimit
		}
	}
	if v.journal != nil {
		v.journal.Command(c)
	}
	events := v.Engine.Apply(c)
	v.digest.Add(events)
	v.Ledger.Record(events)
	for _, f := range v.listeners {
		f(events)
	}
	return events, nil
}

// Digest identifies the whole session so far: two sessions with the same digest
// had exactly the same events.
func (v *Venue) Digest() *journal.Digest { return v.digest }

// Close finishes the journal, if there is one.
func (v *Venue) Close() error {
	if v.journal == nil {
		return nil
	}
	return v.journal.Close(v.digest)
}
