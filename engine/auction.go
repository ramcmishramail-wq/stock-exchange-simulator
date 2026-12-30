package engine

import (
	"slices"
)

// AuctionResult is the price an auction would trade at, and how much.
type AuctionResult struct {
	Price     int64 `json:"price"`
	Qty       int64 `json:"qty"`
	Imbalance int64 `json:"imbalance"` // buy interest minus sell interest at Price
}

// Indicative computes the single price for the orders now in the book:
//
//  1. the price that trades the most shares;
//  2. then the one that leaves the smallest imbalance;
//  3. then, if every candidate left has buyers over, the highest, or if every
//     one has sellers over, the lowest;
//  4. then the one closest to the reference price, the lower one if two tie.
//
// Qty is 0 when the book does not cross.
func (e *Engine) Indicative() AuctionResult {
	bid, ask := e.Best()
	if bid == 0 || ask == 0 || bid < ask {
		return AuctionResult{}
	}
	// Only prices inside the crossed range can maximise volume.
	var prices []int64
	for _, side := range []*ladder{&e.bids, &e.asks} {
		for _, lv := range side.levels {
			if lv.price >= ask && lv.price <= bid {
				prices = append(prices, lv.price)
			}
		}
	}
	slices.Sort(prices)
	prices = slices.Compact(prices)

	// Sell interest at or below each price, then buy interest at or above it.
	sell := make([]int64, len(prices))
	var sum int64
	for i, k := 0, len(e.asks.levels)-1; i < len(prices); i++ {
		for ; k >= 0 && e.asks.levels[k].price <= prices[i]; k-- {
			sum += e.asks.levels[k].total
		}
		sell[i] = sum
	}
	var ties []AuctionResult
	sum = 0
	for i, k := len(prices)-1, len(e.bids.levels)-1; i >= 0; i-- {
		for ; k >= 0 && e.bids.levels[k].price >= prices[i]; k-- {
			sum += e.bids.levels[k].total
		}
		r := AuctionResult{Price: prices[i], Qty: min(sum, sell[i]), Imbalance: sum - sell[i]}
		if len(ties) > 0 {
			t := ties[0]
			if r.Qty < t.Qty || r.Qty == t.Qty && abs(r.Imbalance) > abs(t.Imbalance) {
				continue
			}
			if r.Qty > t.Qty || abs(r.Imbalance) < abs(t.Imbalance) {
				ties = ties[:0]
			}
		}
		ties = append(ties, r)
	}

	// ties runs from the highest price to the lowest.
	allBuy, allSell := true, true
	for _, t := range ties {
		allBuy = allBuy && t.Imbalance > 0
		allSell = allSell && t.Imbalance < 0
	}
	if allBuy {
		return ties[0]
	}
	if allSell {
		return ties[len(ties)-1]
	}
	best := ties[0]
	for _, t := range ties[1:] {
		if abs(t.Price-e.ref) <= abs(best.Price-e.ref) {
			best = t
		}
	}
	return best
}

// uncross trades every order that can trade at the single auction price, then
// returns to continuous trading. Self-trade prevention does not apply here.
func (e *Engine) uncross() {
	res := e.Indicative()
	for left := res.Qty; left > 0; {
		b, s := e.bids.best().head, e.asks.best().head
		q := min(left, b.qty, s.qty)
		left -= q
		e.fillResting(&e.bids, b, q, false)
		e.fillResting(&e.asks, s, q, false)
		e.trade(Event{
			Kind: Traded, OrderID: b.id, Owner: b.owner, Side: Buy, Price: res.Price, Qty: q,
			MakerID: s.id, MakerOwner: s.owner,
		})
	}
	if res.Qty > 0 {
		e.ref = res.Price
	}
	e.setPhase(Continuous, NoReason)
}

func abs(x int64) int64 {
	if x < 0 {
		return -x
	}
	return x
}
