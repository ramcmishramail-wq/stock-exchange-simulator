// Package live runs a market against the clock and describes it for a screen. The
// web server and the in-browser build both sit on top of it.
package live

import (
	"errors"
	"fmt"
	"math"

	"github.com/ramcmishramail-wq/stock-exchange-simulator/engine"
	"github.com/ramcmishramail-wq/stock-exchange-simulator/internal/format"
	"github.com/ramcmishramail-wq/stock-exchange-simulator/journal"
	"github.com/ramcmishramail-wq/stock-exchange-simulator/sim"
)

const (
	barSeconds = 5    // the shortest bar kept
	maxBars    = 2880 // four hours of them
	tapeLength = 40
	noteLength = 12
	bookDepth  = 12
	heatDepth  = 100 // prices per side remembered for the heat map
	heatRows   = 80
	// WarmUp is how much of the session has already happened when a market
	// opens on screen, so that there is something to look at.
	WarmUp = 15 * 60
	// MaxSpeed is the fastest a market runs, in simulated seconds per second.
	MaxSpeed = 120
)

// Market is a running market with its recent history. It is not safe for
// concurrent use.
type Market struct {
	sim     *sim.Sim
	journal *journal.Writer
	speed   float64
	paused  bool
	carry   float64 // steps owed

	bars  []Bar
	tape  []Print // newest last
	notes []Note  // newest last
	ids   int64
}

// Bar is the trading in one interval. Prices are in ticks.
type Bar struct {
	Time   int64   `json:"t"`
	Open   int64   `json:"o"`
	High   int64   `json:"h"`
	Low    int64   `json:"l"`
	Close  int64   `json:"c"`
	Volume int64   `json:"v"`
	Value  float64 `json:"x"` // true value at the end of the interval

	book []engine.Level // the orders then waiting, on both sides
}

// Print is one trade on the tape.
type Print struct {
	ID    int64  `json:"id"`
	Time  int64  `json:"t"`
	Price int64  `json:"p"`
	Qty   int64  `json:"q"`
	Side  string `json:"s"` // the aggressor's side
	Yours bool   `json:"y,omitempty"`
}

// Note tells you what happened to one of your orders.
type Note struct {
	ID   int64  `json:"id"`
	Time int64  `json:"t"`
	Text string `json:"text"`
}

// New opens a market and plays the first minutes at once. j may be nil.
func New(cfg sim.Config, j *journal.Writer) *Market {
	m := &Market{speed: 10}
	m.open(cfg, j)
	return m
}

func (m *Market) open(cfg sim.Config, j *journal.Writer) {
	m.sim, m.journal = sim.New(cfg, j), j
	m.sim.Venue.Listen(m.observe)
	for range WarmUp * sim.StepsPerSecond {
		m.step()
	}
}

func (m *Market) step() {
	m.sim.Step()
	// Bars begin with the first trade: before it there is no price to draw.
	if len(m.bars) > 0 && m.sim.Steps()%sim.StepsPerSecond == 0 {
		b := m.bar(m.sim.Second())
		bids, asks := m.sim.Venue.Engine.Depth(heatDepth)
		b.Value, b.book = m.sim.Value(), append(bids, asks...)
	}
}

// Advance runs the market for some seconds of real time at the chosen speed.
func (m *Market) Advance(seconds float64) {
	if m.paused {
		return
	}
	// After a long stall, such as a sleeping laptop, do not try to catch up.
	m.carry += min(seconds, 1) * m.speed * sim.StepsPerSecond
	for ; m.carry >= 1; m.carry-- {
		m.step()
	}
}

// bar returns the bar for a time, adding it and any quiet ones before it.
func (m *Market) bar(second int64) *Bar {
	start := second / barSeconds * barSeconds
	if len(m.bars) == 0 {
		m.bars = append(m.bars, Bar{Time: start})
	}
	for m.bars[len(m.bars)-1].Time < start {
		last := m.bars[len(m.bars)-1]
		m.bars = append(m.bars, Bar{Time: last.Time + barSeconds, Open: last.Close, High: last.Close, Low: last.Close, Close: last.Close, Value: last.Value, book: last.book})
	}
	if len(m.bars) > maxBars {
		m.bars = append(m.bars[:0], m.bars[len(m.bars)-maxBars:]...)
	}
	return &m.bars[len(m.bars)-1]
}

func (m *Market) observe(events []engine.Event) {
	now := m.sim.Second()
	for i := range events {
		e := &events[i]
		yours := e.Owner == sim.You || e.Kind == engine.Traded && e.MakerOwner == sim.You
		if e.Kind == engine.Traded {
			b := m.bar(now)
			if b.Volume == 0 {
				b.Open, b.High, b.Low = e.Price, e.Price, e.Price
			}
			b.High, b.Low, b.Close = max(b.High, e.Price), min(b.Low, e.Price), e.Price
			b.Volume += e.Qty
			// Fills of one order at one price print as one trade.
			side := e.Aggressor.String()
			if n := len(m.tape); n > 0 && i > 0 && m.tape[n-1].Price == e.Price && m.tape[n-1].Side == side && m.tape[n-1].Time == now && m.tape[n-1].Yours == yours {
				m.tape[n-1].Qty += e.Qty
			} else {
				m.ids++
				m.tape = keep(append(m.tape, Print{m.ids, now, e.Price, e.Qty, side, yours}), tapeLength)
			}
		}
		if yours {
			m.note(e)
		}
	}
}

func (m *Market) note(e *engine.Event) {
	var text string
	qty := format.Thousands(e.Qty)
	switch e.Kind {
	case engine.Traded:
		side := e.Side
		if e.Owner != sim.You {
			side = side.Opposite()
		}
		word := "Bought"
		if side == engine.Sell {
			word = "Sold"
		}
		text = fmt.Sprintf("%s %s at %s", word, qty, price(e.Price))
	case engine.Triggered:
		text = fmt.Sprintf("Stop at %s triggered", price(e.Price))
	case engine.Canceled:
		switch e.Reason {
		case engine.ByUser:
			text = "Cancelled " + qty
		case engine.Unfilled:
			text = fmt.Sprintf("%s could not be filled and were cancelled", qty)
		case engine.PriceBand:
			text = fmt.Sprintf("%s cancelled because trading halted", qty)
		case engine.SelfTrade:
			text = fmt.Sprintf("%s cancelled so you did not trade with yourself", qty)
		case engine.WouldCross:
			text = fmt.Sprintf("%s cancelled because the post-only order would have traded", qty)
		}
	}
	if text != "" {
		m.ids++
		m.notes = keep(append(m.notes, Note{m.ids, m.sim.Second(), text}), noteLength)
	}
}

func keep[T any](s []T, n int) []T {
	if len(s) > n {
		return append(s[:0], s[len(s)-n:]...)
	}
	return s
}

func price(ticks int64) string { return fmt.Sprintf("%.2f", float64(ticks)/100) }

// Snapshot is everything the screen shows. Prices are in ticks of 0.01 and money
// is in currency units.
type Snapshot struct {
	Time       int64                `json:"time"`
	Scenario   string               `json:"scenario"`
	Seed       uint64               `json:"seed"`
	Speed      float64              `json:"speed"`
	Paused     bool                 `json:"paused"`
	Auction    bool                 `json:"auction"`
	Halted     bool                 `json:"halted"` // the auction follows a price-band halt
	Blind      bool                 `json:"blind"`  // the auction price is kept secret
	EndsIn     int64                `json:"ends_in"`
	Halts      int                  `json:"halts"`
	Last       int64                `json:"last"`
	Start      int64                `json:"start"`
	Volume     int64                `json:"volume"`
	BandLow    int64                `json:"band_low"` // 0 when halts are off
	BandHigh   int64                `json:"band_high"`
	Indicative engine.AuctionResult `json:"indicative"`
	Bids       []BookLevel          `json:"bids"`
	Asks       []BookLevel          `json:"asks"`
	Bars       []Bar                `json:"bars"`
	Heat       Heat                 `json:"heat"`
	Tape       []Print              `json:"tape"` // newest first
	Notes      []Note               `json:"notes"`
	Kinds      []sim.KindMetrics    `json:"kinds"`
	Fees       float64              `json:"fees"`
	You        You                  `json:"you"`
}

// Heat is how many shares were waiting at each price, bar by bar.
type Heat struct {
	Low  int64 `json:"low"`  // the lowest price in the lowest row
	Step int64 `json:"step"` // prices per row
	Rows int   `json:"rows"`
	Most int64 `json:"most"` // shares in the fullest cell
	// Cells has one character per cell: the rows of the first bar from the
	// lowest price up, then those of the next bar. Its place in heatScale,
	// divided by 63 and squared, is the cell's share of Most.
	Cells string `json:"cells"`
}

const heatScale = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/"

// BookLevel is one visible price, and how much of it is yours.
type BookLevel struct {
	engine.Level
	Yours int64 `json:"yours,omitempty"`
}

// You is the state of your account.
type You struct {
	Position int64   `json:"position"`
	Entry    float64 `json:"entry"` // average entry price in ticks
	Profit   float64 `json:"profit"`
	Fees     float64 `json:"fees"`
	Limit    int64   `json:"limit"`
	Orders   []Order `json:"orders"`
}

// Order is one of your working orders.
type Order struct {
	ID    uint64 `json:"id"`
	Side  string `json:"side"`
	Type  string `json:"type"`
	Price int64  `json:"price"`
	Stop  int64  `json:"stop"`
	Qty   int64  `json:"qty"`
}

// Snapshot describes the market now, with up to count bars of the given length.
func (m *Market) Snapshot(barLength int64, count int) Snapshot {
	s, v := m.sim, m.sim.Venue
	auction := v.Engine.Phase() == engine.Auction
	out := Snapshot{
		Time: s.Second(), Scenario: s.Config.Scenario, Seed: s.Config.Seed,
		Speed: m.speed, Paused: m.paused,
		Auction: auction, Halted: auction && s.Halts() > 0, Blind: s.Config.BlindAuctions, EndsIn: s.AuctionEndsIn(), Halts: s.Halts(),
		Last: s.Mark(), Start: sim.StartPrice, Kinds: s.ByKind(), Fees: v.Ledger.VenueIncome().Ticks() / 100,
		Bars: m.merged(barLength, count), Tape: reversed(m.tape), Notes: reversed(m.notes),
	}
	out.Heat = heat(out.Bars)
	if auction && !out.Blind {
		out.Indicative = v.Engine.Indicative()
	}
	if b := s.Config.BandBps; b > 0 {
		ref := v.Engine.Reference()
		width := ref * b / 10_000
		out.BandLow, out.BandHigh = ref-width, ref+width
	}
	for _, k := range out.Kinds {
		out.Volume += k.Volume
	}
	out.Volume /= 2 // each trade has two sides

	mine := map[int64]int64{}
	acc := v.Ledger.Account(sim.You)
	out.You = You{
		Position: acc.Position, Entry: acc.AverageEntry(), Fees: acc.FeesPaid.Ticks() / 100,
		Profit: acc.Equity(s.Mark()).Ticks() / 100, Limit: v.Limit(sim.You), Orders: []Order{},
	}
	for _, o := range v.Engine.OrdersOf(sim.You) {
		out.You.Orders = append(out.You.Orders, Order{o.ID, o.Side.String(), o.Type.String(), o.Price, o.Stop, o.Qty})
		if o.Type == engine.Limit {
			mine[o.Price] += o.Qty
		}
	}
	bids, asks := v.Engine.Depth(bookDepth)
	out.Bids, out.Asks = book(bids, mine), book(asks, mine)
	return out
}

func book(levels []engine.Level, mine map[int64]int64) []BookLevel {
	out := make([]BookLevel, len(levels))
	for i, l := range levels {
		out[i] = BookLevel{l, min(mine[l.Price], l.Qty)}
	}
	return out
}

func reversed[T any](s []T) []T {
	out := make([]T, len(s))
	for i, x := range s {
		out[len(s)-1-i] = x
	}
	return out
}

// merged joins the short bars into longer ones.
func (m *Market) merged(length int64, count int) []Bar {
	length = max(barSeconds, length/barSeconds*barSeconds)
	count = min(max(count, 1), 500)
	from := (m.sim.Second()/length - int64(count) + 1) * length
	out := make([]Bar, 0, count)
	for _, b := range m.bars {
		if b.Time < from {
			continue
		}
		start := b.Time / length * length
		if n := len(out); n > 0 && out[n-1].Time == start {
			o := &out[n-1]
			o.High, o.Low, o.Close = max(o.High, b.High), min(o.Low, b.Low), b.Close
			o.Volume, o.Value, o.book = o.Volume+b.Volume, b.Value, b.book
			continue
		}
		b.Time = start
		out = append(out, b)
	}
	return out
}

// heat adds up the orders waiting at the end of each bar, in rows that cover the
// prices the chart shows.
func heat(bars []Bar) Heat {
	if len(bars) == 0 {
		return Heat{}
	}
	lo, hi := bars[0].Low, bars[0].High
	for _, b := range bars {
		lo, hi = min(lo, b.Low), max(hi, b.High)
		if b.Value > 0 {
			lo, hi = min(lo, int64(b.Value)), max(hi, int64(b.Value)+1)
		}
	}
	room := max(5, (hi-lo)/8)
	lo, hi = max(1, lo-room), hi+room
	h := Heat{Low: lo, Step: (hi-lo)/heatRows + 1}
	h.Rows = int((hi-lo)/h.Step) + 1
	shares := make([]int64, len(bars)*h.Rows)
	for i, b := range bars {
		for _, l := range b.book {
			if l.Price < lo || l.Price > hi {
				continue
			}
			c := &shares[i*h.Rows+int((l.Price-lo)/h.Step)]
			*c += l.Qty
			h.Most = max(h.Most, *c)
		}
	}
	cells := make([]byte, len(shares))
	for i, n := range shares {
		cells[i] = heatScale[int(math.Round(math.Sqrt(float64(n)/float64(max(1, h.Most)))*63))]
	}
	h.Cells = string(cells)
	return h
}

// Request is something the person at the screen asks for.
type Request struct {
	Op string `json:"op"` // order, cancel, cancel-all, flatten, speed, pause, news, dump, reset

	Side     string `json:"side"`
	Type     string `json:"type"`
	TIF      string `json:"tif"`
	Qty      int64  `json:"qty"`
	Price    int64  `json:"price"`
	Stop     int64  `json:"stop"`
	Display  int64  `json:"display"`
	PostOnly bool   `json:"post_only"`

	ID       uint64  `json:"id"`
	Speed    float64 `json:"speed"`
	Paused   bool    `json:"paused"`
	Bps      float64 `json:"bps"`
	Scenario string  `json:"scenario"`
	Seed     uint64  `json:"seed"`
}

var reasons = map[engine.Reason]string{
	engine.BadOrder:     "That order is not valid. Check the size and prices.",
	engine.UnknownOrder: "That order is no longer working.",
	engine.WouldCross:   "A post-only order must not trade at once. Choose a price behind the best one.",
	engine.NotInAuction: "During an auction only plain limit orders and stops are accepted.",
}

func parseName[T ~uint8](s string, values ...T) (T, error) {
	for _, v := range values {
		if any(v).(fmt.Stringer).String() == s {
			return v, nil
		}
	}
	var zero T
	return zero, fmt.Errorf("unknown option %q", s)
}

// Do carries out a request. The error text is meant to be shown.
func (m *Market) Do(r Request) error {
	switch r.Op {
	case "order":
		return m.order(r)
	case "cancel":
		return m.submit(engine.Command{Action: engine.Cancel, Owner: sim.You, OrderID: r.ID})
	case "cancel-all":
		return m.cancelAll()
	case "flatten":
		if err := m.cancelAll(); err != nil {
			return err
		}
		pos := m.sim.Venue.Ledger.Account(sim.You).Position
		if pos == 0 {
			return nil
		}
		c := engine.Command{Owner: sim.You, Side: engine.Sell, Type: engine.Market, Qty: pos}
		if pos < 0 {
			c.Side, c.Qty = engine.Buy, -pos
		}
		return m.submit(c)
	case "speed":
		if !(r.Speed > 0 && r.Speed <= MaxSpeed) {
			return fmt.Errorf("speed must be above 0 and at most %d", MaxSpeed)
		}
		m.speed = r.Speed
	case "pause":
		m.paused = r.Paused
	case "news":
		if math.IsNaN(r.Bps) || math.Abs(r.Bps) > 1000 {
			return errors.New("news can move the value by at most 1,000 basis points")
		}
		m.sim.News(r.Bps)
	case "dump":
		m.sim.Dump(200_000, 2_000)
	case "reset":
		if m.journal != nil {
			return errors.New("this session is being recorded, so it cannot be restarted from here")
		}
		cfg, err := sim.NewConfig(r.Scenario, r.Seed)
		if err != nil {
			return err
		}
		cfg.Extra = m.sim.Config.Extra
		*m = Market{speed: m.speed, ids: m.ids}
		m.open(cfg, nil)
	default:
		return fmt.Errorf("unknown request %q", r.Op)
	}
	return nil
}

func (m *Market) order(r Request) error {
	side, err := parseName(r.Side, engine.Buy, engine.Sell)
	if err != nil {
		return err
	}
	typ, err := parseName(r.Type, engine.Limit, engine.Market, engine.StopMarket, engine.StopLimit)
	if err != nil {
		return err
	}
	tif, err := parseName(r.TIF, engine.GTC, engine.IOC, engine.FOK)
	if err != nil {
		return err
	}
	return m.submit(engine.Command{
		Owner: sim.You, Side: side, Type: typ, TIF: tif, Qty: r.Qty,
		Price: r.Price, Stop: r.Stop, Display: r.Display, PostOnly: r.PostOnly,
	})
}

func (m *Market) cancelAll() error {
	for _, o := range m.sim.Venue.Engine.OrdersOf(sim.You) {
		if err := m.submit(engine.Command{Action: engine.Cancel, Owner: sim.You, OrderID: o.ID}); err != nil {
			return err
		}
	}
	return nil
}

func (m *Market) submit(c engine.Command) error {
	events, err := m.sim.Venue.Submit(c)
	if err != nil {
		return fmt.Errorf("that could take you past your limit of %s shares, counting your working orders", format.Thousands(m.sim.Venue.Limit(sim.You)))
	}
	if len(events) > 0 && events[0].Kind == engine.Rejected {
		if text, ok := reasons[events[0].Reason]; ok {
			return errors.New(text)
		}
		return fmt.Errorf("rejected: %s", events[0].Reason)
	}
	return nil
}

// Close finishes the journal, if there is one.
func (m *Market) Close() error { return m.sim.Venue.Close() }
