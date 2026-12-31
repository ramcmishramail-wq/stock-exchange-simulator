// Package ledger keeps each trader's position, cash and fees from engine events.
//
// Everything is an integer, so nothing is lost to rounding: across all accounts
// positions always add up to zero, and cash plus the venue's fee income does too.
package ledger

import (
	"cmp"
	"fmt"
	"math"
	"slices"

	"github.com/ramcmishramail-wq/stock-exchange-simulator/engine"
)

// Money is an amount in millionths of a tick, so a fee of one part per million
// on one share at a price of one tick is exactly 1. An account overflows at
// about 9 trillion ticks, which is 92 billion units of a currency with a 0.01 tick.
type Money int64

// Tick is one price tick of money.
const Tick Money = 1_000_000

// Ticks converts to a floating point number of ticks, for display only.
func (m Money) Ticks() float64 { return float64(m) / float64(Tick) }

// Fees in parts per million of traded value: 100 is one basis point. A negative
// rate is a rebate. Auction trades are free.
type Fees struct {
	MakerPPM int64 `json:"maker_ppm"`
	TakerPPM int64 `json:"taker_ppm"`
}

// Account is one trader's state. Accounts start at zero and may go negative, so
// equity is simply profit or loss.
type Account struct {
	Owner    int32
	Position int64
	Cash     Money
	FeesPaid Money
	Volume   int64 // shares traded
	Trades   int64
	OpenBuy  int64 // working buy size, including stops and hidden size
	OpenSell int64
	cost     int64 // entry value of the open position, in ticks x shares; only displayed
}

// Equity is cash plus the position valued at mark.
func (a *Account) Equity(mark int64) Money {
	return a.Cash + Money(a.Position*mark)*Tick
}

// AverageEntry is the average price paid for the open position, in ticks.
func (a *Account) AverageEntry() float64 {
	if a.Position == 0 {
		return 0
	}
	return float64(a.cost) / float64(a.Position)
}

func (a *Account) fill(side engine.Side, price, qty int64, fee Money) {
	signed := qty
	if side == engine.Sell {
		signed = -qty
	}
	switch before, after := a.Position, a.Position+signed; {
	case before == 0 || (before > 0) == (signed > 0): // opening or adding
		a.cost += signed * price
	case after == 0:
		a.cost = 0
	case (after > 0) == (before > 0): // reducing
		a.cost = int64(math.Round(float64(a.cost) * float64(after) / float64(before)))
	default: // through zero: what is left was opened at this price
		a.cost = after * price
	}
	a.Position += signed
	a.Cash -= Money(signed*price)*Tick + fee
	a.FeesPaid += fee
	a.Volume += qty
	a.Trades++
	a.open(side, -qty)
}

func (a *Account) open(side engine.Side, delta int64) {
	if side == engine.Buy {
		a.OpenBuy += delta
	} else {
		a.OpenSell += delta
	}
}

// Ledger holds every account.
type Ledger struct {
	fees     Fees
	accounts map[int32]*Account
	venue    Money
}

// New returns an empty ledger.
func New(fees Fees) *Ledger {
	return &Ledger{fees: fees, accounts: make(map[int32]*Account)}
}

// Clone returns a separate copy of the ledger.
func (l *Ledger) Clone() *Ledger {
	c := &Ledger{fees: l.fees, accounts: make(map[int32]*Account, len(l.accounts)), venue: l.venue}
	for owner, a := range l.accounts {
		twin := *a
		c.accounts[owner] = &twin
	}
	return c
}

// Account returns an owner's account, creating it on first use.
func (l *Ledger) Account(owner int32) *Account {
	a := l.accounts[owner]
	if a == nil {
		a = &Account{Owner: owner}
		l.accounts[owner] = a
	}
	return a
}

// Accounts returns every account, ordered by owner.
func (l *Ledger) Accounts() []*Account {
	out := make([]*Account, 0, len(l.accounts))
	for _, a := range l.accounts {
		out = append(out, a)
	}
	slices.SortFunc(out, func(a, b *Account) int { return cmp.Compare(a.Owner, b.Owner) })
	return out
}

// VenueIncome is the fees collected minus the rebates paid.
func (l *Ledger) VenueIncome() Money { return l.venue }

// Record applies the events of one command.
func (l *Ledger) Record(events []engine.Event) {
	for i := range events {
		e := &events[i]
		switch e.Kind {
		case engine.Accepted:
			l.Account(e.Owner).open(e.Side, e.Qty)
		case engine.Canceled:
			l.Account(e.Owner).open(e.Side, -e.Qty)
		case engine.Replaced:
			l.Account(e.Owner).open(e.Side, e.Qty-e.PrevQty)
		case engine.Traded:
			var taker, maker Money
			if e.Aggressor != engine.None {
				taker = Money(e.Price * e.Qty * l.fees.TakerPPM)
				maker = Money(e.Price * e.Qty * l.fees.MakerPPM)
			}
			l.Account(e.Owner).fill(e.Side, e.Price, e.Qty, taker)
			l.Account(e.MakerOwner).fill(e.Side.Opposite(), e.Price, e.Qty, maker)
			l.venue += taker + maker
		}
	}
}

// Check verifies that no shares and no money were created or destroyed.
func (l *Ledger) Check() error {
	var shares int64
	cash := l.venue
	for _, a := range l.accounts {
		shares += a.Position
		cash += a.Cash
		if a.OpenBuy < 0 || a.OpenSell < 0 {
			return fmt.Errorf("account %d has negative open size: buy %d, sell %d", a.Owner, a.OpenBuy, a.OpenSell)
		}
	}
	if shares != 0 || cash != 0 {
		return fmt.Errorf("books do not balance: %d shares and %d money units left over", shares, cash)
	}
	return nil
}
