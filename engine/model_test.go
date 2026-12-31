package engine

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"testing"
)

// model is a second matching engine written to be obviously right rather than
// fast: one flat list of orders, scanned from the start for every decision. The
// tests feed it and the real engine the same commands and compare every event.
type model struct {
	cfg     Config
	phase   Phase
	ref     int64
	last    int64
	book    []*mOrder // queue order: earlier in the slice means earlier in time
	stops   []*mOrder
	pending []*mOrder
	recent  []int64
	nextID  uint64
	log     []string
}

type mOrder struct {
	id         uint64
	c          Command
	qty, shown int64
}

func (o *mOrder) limitPrice() (int64, bool) {
	return o.c.Price, o.c.Type == Limit || o.c.Type == StopLimit
}

func newModel(cfg Config) *model {
	m := &model{cfg: cfg, ref: cfg.Reference}
	if cfg.OpenInAuction {
		m.phase = Auction
	}
	return m
}

func (m *model) out(kind EventKind, r Reason, id uint64, price, qty int64, extra ...any) {
	m.log = append(m.log, fmt.Sprint(kind, "|", r, "|", m.phase, "|", id, "|", price, "|", qty, "|", fmt.Sprint(extra...)))
}

func (m *model) canTrade(a, b *mOrder) bool {
	if a.c.Side == b.c.Side {
		return false
	}
	p, limited := a.limitPrice()
	if !limited {
		return true
	}
	if a.c.Side == Buy {
		return p >= b.c.Price
	}
	return p <= b.c.Price
}

// bestAgainst scans the whole book for the best priced, oldest counterparty.
func (m *model) bestAgainst(o *mOrder) *mOrder {
	var best *mOrder
	for _, r := range m.book {
		if !m.canTrade(o, r) {
			continue
		}
		if best == nil ||
			r.c.Side == Sell && r.c.Price < best.c.Price ||
			r.c.Side == Buy && r.c.Price > best.c.Price {
			best = r
		}
	}
	return best
}

func (m *model) inBand(p int64) bool {
	if m.cfg.BandBps == 0 || m.ref == 0 {
		return true
	}
	return abs(p-m.ref)*10_000 <= m.ref*m.cfg.BandBps
}

func without(s []*mOrder, o *mOrder) []*mOrder {
	return slices.DeleteFunc(slices.Clone(s), func(x *mOrder) bool { return x == o })
}

func (m *model) apply(c Command) []string {
	m.log = nil
	switch c.Action {
	case New:
		m.submit(c)
	case Cancel, Replace:
		m.amend(c)
	case StartAuction:
		if m.phase == Auction {
			m.out(Rejected, WrongPhase, c.OrderID, c.Price, c.Qty)
		} else {
			m.phase = Auction
			m.out(PhaseChanged, ByUser, 0, 0, 0)
		}
	case Uncross:
		if m.phase != Auction {
			m.out(Rejected, WrongPhase, c.OrderID, c.Price, c.Qty)
		} else {
			m.uncross()
		}
	case SetReference:
		if c.Price <= 0 || c.Price > MaxPrice {
			m.out(Rejected, BadOrder, c.OrderID, c.Price, c.Qty)
		} else {
			m.ref = c.Price
		}
	}
	for {
		var still []*mOrder
		for _, s := range m.stops {
			hit := false
			for _, p := range m.recent {
				hit = hit || s.c.Side == Buy && p >= s.c.Stop || s.c.Side == Sell && p <= s.c.Stop
			}
			if hit {
				m.pending = append(m.pending, s)
			} else {
				still = append(still, s)
			}
		}
		m.stops, m.recent = still, nil
		if m.phase == Auction || len(m.pending) == 0 {
			return m.log
		}
		s := m.pending[0]
		m.pending = m.pending[1:]
		m.out(Triggered, NoReason, s.id, s.c.Stop, s.qty)
		if s.c.PostOnly && m.bestAgainst(s) != nil {
			m.out(Canceled, WouldCross, s.id, s.c.Price, s.qty)
			continue
		}
		m.execute(s)
	}
}

func (m *model) submit(c Command) {
	limited := c.Type == Limit || c.Type == StopLimit
	stop := c.Type == StopMarket || c.Type == StopLimit
	bad := c.Side == None || c.Qty < 1 || c.Qty > MaxQty || c.Display < 0 || c.Display > c.Qty
	if limited {
		bad = bad || c.Price < 1 || c.Price > MaxPrice
	} else {
		bad = bad || c.Display > 0 || c.PostOnly
	}
	if stop {
		bad = bad || c.Stop < 1 || c.Stop > MaxPrice
	}
	if c.TIF != GTC {
		bad = bad || c.Display > 0 || c.PostOnly
	}
	if bad {
		m.out(Rejected, BadOrder, c.OrderID, c.Price, c.Qty)
		return
	}
	if m.phase == Auction && !stop && (c.Type == Market || c.TIF != GTC || c.PostOnly) {
		m.out(Rejected, NotInAuction, c.OrderID, c.Price, c.Qty)
		return
	}
	o := &mOrder{id: m.nextID + 1, c: c, qty: c.Qty}
	if c.PostOnly && !stop && m.bestAgainst(o) != nil {
		m.out(Rejected, WouldCross, c.OrderID, c.Price, c.Qty)
		return
	}
	m.nextID++
	if !limited {
		o.c.Price = 0
	}
	m.out(Accepted, NoReason, o.id, o.c.Price, o.qty)
	switch {
	case !stop:
		m.execute(o)
	case m.last > 0 && (c.Side == Buy && m.last >= c.Stop || c.Side == Sell && m.last <= c.Stop):
		m.pending = append(m.pending, o)
	default:
		m.stops = append(m.stops, o)
	}
}

func (m *model) amend(c Command) {
	var o *mOrder
	inBook := false
	for i, list := range [][]*mOrder{m.book, m.stops, m.pending} {
		for _, x := range list {
			if x.id == c.OrderID {
				o, inBook = x, i == 0
			}
		}
	}
	switch {
	case o == nil:
		m.out(Rejected, UnknownOrder, c.OrderID, c.Price, c.Qty)
	case o.c.Owner != c.Owner:
		m.out(Rejected, NotOwner, c.OrderID, c.Price, c.Qty)
	case c.Action == Cancel:
		m.book, m.stops, m.pending = without(m.book, o), without(m.stops, o), without(m.pending, o)
		m.out(Canceled, ByUser, o.id, o.c.Price, o.qty)
	case !inBook:
		m.out(Rejected, StopNotReplaceable, c.OrderID, c.Price, c.Qty)
	case c.Price < 1 || c.Price > MaxPrice || c.Qty < 1 || c.Qty > MaxQty:
		m.out(Rejected, BadOrder, c.OrderID, c.Price, c.Qty)
	default:
		moved := *o
		moved.c.Price = c.Price
		if o.c.PostOnly && m.phase == Continuous && m.bestAgainst(&moved) != nil {
			m.out(Rejected, WouldCross, c.OrderID, c.Price, c.Qty)
			return
		}
		m.out(Replaced, NoReason, o.id, c.Price, c.Qty, o.qty)
		if c.Price == o.c.Price && c.Qty <= o.qty {
			o.qty, o.shown = c.Qty, min(o.shown, c.Qty)
			return
		}
		m.book = without(m.book, o)
		o.c.Price, o.qty = c.Price, c.Qty
		m.execute(o)
	}
}

func (m *model) slice(o *mOrder) {
	o.shown = o.qty
	if o.c.Display > 0 {
		o.shown = min(o.c.Display, o.qty)
	}
}

func (m *model) execute(o *mOrder) {
	if m.phase == Continuous {
		if o.c.TIF == FOK {
			// Walk a copy of the book, best order first, until the band stops it.
			var sum int64
			walk := &model{book: slices.Clone(m.book)}
			for r := walk.bestAgainst(o); r != nil; r = walk.bestAgainst(o) {
				walk.book = without(walk.book, r)
				if r.c.Owner == o.c.Owner {
					continue
				}
				if !m.inBand(r.c.Price) {
					break
				}
				sum += r.qty
			}
			if sum < o.qty {
				m.out(Canceled, Unfilled, o.id, o.c.Price, o.qty)
				return
			}
		}
		why := Unfilled
		for o.qty > 0 {
			r := m.bestAgainst(o)
			if r == nil {
				break
			}
			if r.c.Owner == o.c.Owner {
				m.book = without(m.book, r)
				m.out(Canceled, SelfTrade, r.id, r.c.Price, r.qty)
				continue
			}
			if !m.inBand(r.c.Price) {
				m.phase, why = Auction, PriceBand
				m.out(PhaseChanged, PriceBand, 0, 0, 0)
				break
			}
			q := min(o.qty, r.shown)
			o.qty, r.qty, r.shown = o.qty-q, r.qty-q, r.shown-q
			if r.shown == 0 {
				m.book = without(m.book, r)
				if r.qty > 0 {
					m.slice(r)
					m.book = append(m.book, r)
				}
			}
			m.traded(o.id, r.id, r.c.Price, q)
		}
		if o.qty == 0 {
			return
		}
		if _, limited := o.limitPrice(); !limited || o.c.TIF != GTC {
			m.out(Canceled, why, o.id, o.c.Price, o.qty)
			return
		}
	}
	m.slice(o)
	m.book = append(m.book, o)
}

func (m *model) traded(taker, maker uint64, price, qty int64) {
	m.last = price
	m.recent = append(m.recent, price)
	m.out(Traded, NoReason, taker, price, qty, maker)
}

// indicative tries every price from the lowest to the highest in the book.
func (m *model) indicative() AuctionResult {
	lo, hi := int64(MaxPrice), int64(0)
	for _, o := range m.book {
		lo, hi = min(lo, o.c.Price), max(hi, o.c.Price)
	}
	var all []AuctionResult
	for p := lo; p <= hi; p++ {
		var b, s int64
		for _, o := range m.book {
			// Only prices somebody actually asked for are candidates.
			if o.c.Side == Buy && o.c.Price >= p {
				b += o.qty
			}
			if o.c.Side == Sell && o.c.Price <= p {
				s += o.qty
			}
		}
		named := slices.ContainsFunc(m.book, func(o *mOrder) bool { return o.c.Price == p })
		if named && min(b, s) > 0 {
			all = append(all, AuctionResult{p, min(b, s), b - s})
		}
	}
	if len(all) == 0 {
		return AuctionResult{}
	}
	keep := func(score func(AuctionResult) int64) {
		best := score(all[0])
		for _, r := range all {
			best = min(best, score(r))
		}
		all = slices.DeleteFunc(all, func(r AuctionResult) bool { return score(r) != best })
	}
	keep(func(r AuctionResult) int64 { return -r.Qty })
	keep(func(r AuctionResult) int64 { return abs(r.Imbalance) })
	if !slices.ContainsFunc(all, func(r AuctionResult) bool { return r.Imbalance <= 0 }) {
		return all[len(all)-1]
	}
	if !slices.ContainsFunc(all, func(r AuctionResult) bool { return r.Imbalance >= 0 }) {
		return all[0]
	}
	keep(func(r AuctionResult) int64 { return abs(r.Price - m.ref) })
	return all[0]
}

func (m *model) uncross() {
	res := m.indicative()
	for left := res.Qty; left > 0; {
		b := m.bestAgainst(&mOrder{c: Command{Side: Sell, Price: res.Price}})
		s := m.bestAgainst(&mOrder{c: Command{Side: Buy, Price: res.Price}})
		q := min(left, b.qty, s.qty)
		left -= q
		for _, o := range []*mOrder{b, s} {
			o.qty -= q
			m.slice(o)
			if o.qty == 0 {
				m.book = without(m.book, o)
			}
		}
		m.traded(b.id, s.id, res.Price, q)
	}
	if res.Qty > 0 {
		m.ref = res.Price
	}
	m.phase = Continuous
	m.out(PhaseChanged, NoReason, 0, 0, 0)
}

func (m *model) depth(side Side) []Level {
	var out []Level
	for _, o := range m.book {
		if o.c.Side != side {
			continue
		}
		i := slices.IndexFunc(out, func(l Level) bool { return l.Price == o.c.Price })
		if i < 0 {
			i = len(out)
			out = append(out, Level{Price: o.c.Price})
		}
		out[i].Qty += o.shown
		out[i].Orders++
	}
	slices.SortFunc(out, func(a, b Level) int {
		if side == Buy {
			return int(b.Price - a.Price)
		}
		return int(a.Price - b.Price)
	})
	return out
}

// waiting is how many shares anyone but one owner shows at the first of these levels.
func (m *model) waiting(side Side, levels []Level, without int32) (shares int64) {
	for _, o := range m.book {
		if o.c.Side == side && o.c.Price == levels[0].Price && o.c.Owner != without {
			shares += o.shown
		}
	}
	return shares
}

func render(evs []Event) []string {
	var out []string
	for _, e := range evs {
		extra := ""
		switch e.Kind {
		case Traded:
			extra = fmt.Sprint(e.MakerID)
		case Replaced:
			extra = fmt.Sprint(e.PrevQty)
		}
		out = append(out, fmt.Sprint(e.Kind, "|", e.Reason, "|", e.Phase, "|", e.OrderID, "|", e.Price, "|", e.Qty, "|", extra))
	}
	return out
}

// randomCommand favours a narrow price range so that orders collide often.
func randomCommand(r *rand.Rand, nextID uint64) Command {
	price := func() int64 { return 90 + r.Int64N(21) }
	c := Command{Owner: 1 + r.Int32N(5), Side: Buy + Side(r.IntN(2)), Price: price(), Qty: 1 + r.Int64N(60)}
	switch x := r.IntN(100); {
	case x < 45:
	case x < 52:
		c.Type = Market
		c.TIF = TIF(r.IntN(3))
	case x < 58:
		c.TIF = IOC
	case x < 62:
		c.TIF = FOK
	case x < 67:
		c.PostOnly = true
	case x < 73:
		c.Display = 1 + r.Int64N(c.Qty)
	case x < 77:
		c.Type, c.Stop = StopMarket, price()
	case x < 81:
		c.Type, c.Stop, c.PostOnly = StopLimit, price(), r.IntN(4) == 0
	case x < 89:
		c = Command{Action: Cancel, Owner: c.Owner, OrderID: nextID - min(nextID, r.Uint64N(40))}
	case x < 96:
		c.Action, c.OrderID = Replace, nextID-min(nextID, r.Uint64N(40))
	case x < 97:
		c = Command{Action: StartAuction}
	case x < 99:
		c = Command{Action: Uncross}
	default:
		c.Qty = r.Int64N(3) - 2 // invalid on purpose
	}
	return c
}

func compare(t *testing.T, cfg Config, commands func(nextID uint64) (Command, bool)) {
	t.Helper()
	e, m := NewEngine(cfg), newModel(cfg)
	for i := 0; ; i++ {
		if i%60 == 59 { // go on with a copy, and ruin the original
			old := e
			e = old.Clone()
			for id, o := range old.orders {
				old.Apply(Command{Action: Cancel, Owner: o.owner, OrderID: id})
			}
			old.Apply(Command{Owner: 1, Side: Sell, Price: 1, Qty: 1})
		}
		c, ok := commands(e.nextID)
		if !ok {
			return
		}
		got, want := render(e.Apply(c)), m.apply(c)
		if !slices.Equal(got, want) {
			t.Fatalf("command %d %+v\n got %q\nwant %q", i, c, got, want)
		}
		if g, w := e.Indicative(), m.indicative(); g != w {
			t.Fatalf("command %d: indicative %+v, want %+v", i, g, w)
		}
		bids, asks := e.Depth(1000)
		if !slices.Equal(bids, m.depth(Buy)) || !slices.Equal(asks, m.depth(Sell)) {
			t.Fatalf("command %d: depth\n got %v %v\nwant %v %v", i, bids, asks, m.depth(Buy), m.depth(Sell))
		}
		for owner := range int32(6) { // owners 1 to 5 trade, so 0 leaves nobody out
			gotBids, gotAsks := e.Waiting(owner)
			wantBids, wantAsks := m.waiting(Buy, bids, owner), m.waiting(Sell, asks, owner)
			if gotBids != wantBids || gotAsks != wantAsks {
				t.Fatalf("command %d: without owner %d, %d and %d shares are waiting, want %d and %d", i, owner, gotBids, gotAsks, wantBids, wantAsks)
			}
		}
		for _, o := range m.book {
			if got, _ := e.Order(o.id); got.Qty != o.qty || got.Shown != o.shown {
				t.Fatalf("command %d: %+v, want %d shares with %d shown", i, got, o.qty, o.shown)
			}
		}
		if e.phase == Continuous && len(bids) > 0 && len(asks) > 0 && bids[0].Price >= asks[0].Price {
			t.Fatalf("command %d: book is crossed in continuous trading: %v %v", i, bids[0], asks[0])
		}
		checkLevels(t, e)
	}
}

// checkLevels verifies the running totals against the orders themselves.
func checkLevels(t *testing.T, e *Engine) {
	t.Helper()
	n := len(e.stops) + len(e.pending)
	for _, side := range []*ladder{&e.bids, &e.asks} {
		for i, lv := range side.levels {
			if i > 0 && !side.better(lv.price, side.levels[i-1].price) {
				t.Fatal("levels are out of order")
			}
			var shown, total int64
			count := 0
			for o := lv.head; o != nil; o = o.next {
				if o.level != lv || o.shown <= 0 || o.shown > o.qty || e.orders[o.id] != o {
					t.Fatalf("bad resting order %+v", o)
				}
				shown, total, count = shown+o.shown, total+o.qty, count+1
			}
			if count == 0 || shown != lv.shown || total != lv.total || count != lv.count {
				t.Fatalf("level %d totals are wrong", lv.price)
			}
			n += count
		}
	}
	if n != len(e.orders) {
		t.Fatalf("%d orders indexed, %d found", len(e.orders), n)
	}
}

func TestAgainstModel(t *testing.T) {
	seeds := 300
	if testing.Short() {
		seeds = 40
	}
	for seed := range seeds {
		r := rand.New(rand.NewPCG(uint64(seed), 7))
		cfg := Config{Reference: 100, OpenInAuction: seed%3 == 0}
		if seed%2 == 0 {
			cfg.BandBps = 500
		}
		left := 1500
		compare(t, cfg, func(next uint64) (Command, bool) {
			left--
			return randomCommand(r, next), left >= 0
		})
	}
}

// FuzzAgainstModel lets the fuzzer choose the commands byte by byte.
func FuzzAgainstModel(f *testing.F) {
	f.Add([]byte{0, 1, 10, 5, 0, 0, 0, 2, 10, 5, 0, 0})
	f.Add([]byte{3, 0, 0, 0, 0, 0, 0, 1, 12, 9, 3, 0, 0, 2, 8, 4, 0, 1, 4, 0, 0, 0, 0, 0})
	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) > 6*300 {
			t.Skip()
		}
		compare(t, Config{Reference: 100, BandBps: 600}, func(uint64) (Command, bool) {
			if len(data) < 6 {
				return Command{}, false
			}
			b := data[:6]
			data = data[6:]
			return Command{
				Action: Action(b[0] % 6), Owner: int32(b[0]>>4)%4 + 1, OrderID: uint64(b[4]),
				Side: Side(b[1] % 3), Type: Type(b[1] >> 2 % 4), TIF: TIF(b[1] >> 4 % 3),
				Price: 90 + int64(b[2]%22), Qty: int64(b[3]), Display: int64(b[4] % 16),
				Stop: 90 + int64(b[5]%22), PostOnly: b[5] >= 200,
			}, true
		})
	})
}
