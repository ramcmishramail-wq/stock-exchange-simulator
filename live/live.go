// Package live runs a market against the clock and describes it for a screen. The
// web server and the in-browser build both sit on top of it.
package live

import (
	"errors"
	"fmt"
	"math"
	"slices"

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
	without *sim.Sim // the same market without your orders: see split
	journal *journal.Writer
	speed   float64
	paused  bool
	carry   float64 // steps owed
	active  bool    // whether you have placed an order
	quiet   bool    // whether to make no notes
	large   *large  // your large order, or nil
	race    *race   // the race you are in, or nil
	records map[string]record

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
	Value  float64 `json:"x"` // true value at the end of the interval, or 0 during a race
	// Without is the last trade price in the same market without your orders, or 0
	// if you had not placed any.
	Without int64 `json:"w,omitempty"`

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
	m := &Market{speed: 10, records: map[string]record{}}
	m.open(cfg, j)
	return m
}

func (m *Market) open(cfg sim.Config, j *journal.Writer) {
	m.sim, m.journal = sim.New(cfg, j), j
	if _, err := m.sim.Clone(); err != nil {
		m.without = sim.New(cfg, nil) // it cannot be copied later, so it is played twice from the start
	}
	m.sim.Venue.Listen(m.observe)
	for range WarmUp * sim.StepsPerSecond {
		m.step()
	}
}

// split begins to play the same market without you beside yours. Until your first order
// the two would be alike, so it is made by copying yours just before.
func (m *Market) split() {
	if m.without == nil {
		m.without, _ = m.sim.Clone()
	}
}

// restart opens another market, and keeps the speed and your record.
func (m *Market) restart(cfg sim.Config) error {
	if m.journal != nil {
		return errors.New("this session is being recorded, so it cannot be restarted from here")
	}
	cfg.Extra = m.sim.Config.Extra
	*m = Market{speed: m.speed, ids: m.ids, records: m.records}
	m.open(cfg, nil)
	return nil
}

func (m *Market) step() {
	if m.without != nil {
		m.without.Step()
	}
	m.sim.Step()
	if m.large != nil {
		m.withLarge(m.large.Act)
	}
	if m.race.running() {
		m.runRace()
	}
	// Bars begin with the first trade: before it there is no price to draw.
	if len(m.bars) > 0 && m.sim.Steps()%sim.StepsPerSecond == 0 {
		b := m.bar(m.sim.Second())
		bids, asks := m.sim.Venue.Engine.Depth(heatDepth)
		b.Value, b.book = m.sim.Value(), append(bids, asks...)
		if m.active {
			b.Without = m.without.Mark()
		}
	}
}

// Advance runs the market for some seconds of real time at the chosen speed.
func (m *Market) Advance(seconds float64) {
	if m.paused {
		return
	}
	// After a long stall, such as a sleeping laptop, do not try to catch up.
	m.carry += min(seconds, 1) * m.speed * sim.StepsPerSecond
	for m.carry >= 1 && !m.paused { // the end of a race pauses it
		m.carry--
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
		if e.Kind != engine.Traded {
			continue
		}
		b := m.bar(now)
		if b.Volume == 0 {
			b.Open, b.High, b.Low = e.Price, e.Price, e.Price
		}
		b.High, b.Low, b.Close = max(b.High, e.Price), min(b.Low, e.Price), e.Price
		b.Volume += e.Qty
		// Whatever one order sets off at one price prints as one trade. So does a
		// whole auction.
		id, _ := yours(e)
		p := Print{Time: now, Price: e.Price, Qty: e.Qty, Side: e.Aggressor.String(), Yours: id != 0}
		if n := len(m.tape); n > 0 && i > 0 && m.tape[n-1].Price == p.Price && m.tape[n-1].Side == p.Side && m.tape[n-1].Time == now && m.tape[n-1].Yours == p.Yours {
			m.tape[n-1].Qty += p.Qty
		} else {
			m.ids++
			p.ID = m.ids
			m.tape = keep(append(m.tape, p), tapeLength)
		}
	}
	if l := m.large; l != nil && l.acting {
		l.piece = events[0].OrderID // the one it is placing or cancelling
	}
	m.tell(events)
}

// yours returns your order in an event, or 0 if you have none in it.
func yours(e *engine.Event) (order uint64, side engine.Side) {
	switch {
	case e.Kind == engine.Rejected:
	case e.Owner == sim.You:
		return e.OrderID, e.Side
	case e.Kind == engine.Traded && e.MakerOwner == sim.You:
		return e.MakerID, e.Side.Opposite()
	}
	return 0, engine.None
}

// tell notes what happened to your orders, except to the pieces of a large one.
func (m *Market) tell(events []engine.Event) {
	for i := 0; i < len(events); i++ {
		e := &events[i]
		id, side := yours(e)
		m.active = m.active || id != 0
		if id == 0 || m.quiet || m.large.owns(id) {
			continue
		}
		qty := format.Thousands(e.Qty)
		switch e.Kind {
		case engine.Traded:
			// All trades of one order in a row make one note.
			shares, value, last := e.Qty, e.Price*e.Qty, i
			for j := i + 1; j < len(events) && events[j].Kind == engine.Traded; j++ {
				if next, _ := yours(&events[j]); next != id {
					break
				}
				shares, value, last = shares+events[j].Qty, value+events[j].Price*events[j].Qty, j
			}
			text := fmt.Sprintf("%s %s at %s", done(side), format.Thousands(shares), price(float64(value)/float64(shares)))
			if events[last].Price != e.Price {
				text += " on average"
			}
			m.say(text)
			i = last
		case engine.Triggered:
			m.say(fmt.Sprintf("Stop at %s triggered", price(float64(e.Price))))
		case engine.Canceled:
			switch e.Reason {
			case engine.ByUser:
				m.say("Cancelled " + qty)
			case engine.Unfilled:
				m.say(qty + " could not be filled and were cancelled")
			case engine.PriceBand:
				m.say(qty + " cancelled because trading halted")
			case engine.SelfTrade:
				m.say(qty + " cancelled so you did not trade with yourself")
			case engine.WouldCross:
				m.say(qty + " cancelled because the post-only order would have traded")
			}
		}
	}
}

func (m *Market) say(text string) {
	m.ids++
	m.notes = keep(append(m.notes, Note{m.ids, m.sim.Second(), text}), noteLength)
}

func done(side engine.Side) string {
	if side == engine.Sell {
		return "Sold"
	}
	return "Bought"
}

func keep[T any](s []T, n int) []T {
	if len(s) > n {
		return append(s[:0], s[len(s)-n:]...)
	}
	return s
}

func price(ticks float64) string { return fmt.Sprintf("%.2f", ticks/100) }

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
	Buyers     float64              `json:"buyers"` // see sim.Trader
	Bars       []Bar                `json:"bars"`
	Heat       Heat                 `json:"heat"`
	Wishes     []int64              `json:"wishes"` // shares that investors would trade in each row of Heat, or null without investors
	Tape       []Print              `json:"tape"`   // newest first
	Notes      []Note               `json:"notes"`
	Kinds      []sim.KindMetrics    `json:"kinds"`
	Fees       float64              `json:"fees"`
	You        You                  `json:"you"`
	Race       *Race                `json:"race"` // null if you are not in one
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
	Large    *Large  `json:"large"` // null if there is none
	// Without is the last trade price in the same market without your orders, or 0
	// if you have not placed any.
	Without int64 `json:"without"`
	// Bid and Ask are the best waiting prices of everyone else, or 0.
	Bid int64 `json:"bid"`
	Ask int64 `json:"ask"`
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
		Bars: m.merged(barLength, count), Tape: reversed(m.tape), Notes: reversed(m.notes), Race: m.raceState(),
	}
	if m.race.running() { // the computer does not know it either
		for i := range out.Bars {
			out.Bars[i].Value = 0
		}
	}
	out.Heat = heat(out.Bars)
	out.Wishes = wishes(s.Wishes(), out.Heat)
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

	acc, orders := v.Ledger.Account(sim.You), s.You().Orders()
	out.You = You{
		Position: acc.Position, Entry: acc.AverageEntry(), Fees: acc.FeesPaid.Ticks() / 100,
		Profit: acc.Equity(s.Mark()).Ticks() / 100, Limit: v.Limit(sim.You), Orders: []Order{}, Large: m.large.snapshot(),
	}
	if m.active {
		out.You.Without = m.without.Mark()
	}
	out.You.Bid, out.You.Ask = m.others(orders)
	for _, o := range orders {
		if !m.large.owns(o.ID) {
			out.You.Orders = append(out.You.Orders, Order{o.ID, o.Side.String(), o.Type.String(), o.Price, o.Stop, o.Qty})
		}
	}
	bids, asks := v.Engine.Depth(bookDepth)
	out.Bids, out.Asks, out.Buyers = book(bids, shown(orders, engine.Buy)), book(asks, shown(orders, engine.Sell)), s.You().Buyers()
	return out
}

// shown returns how many shares of these orders can be seen at each price on one side.
func shown(orders []engine.OpenOrder, side engine.Side) map[int64]int64 {
	out := map[int64]int64{}
	for _, o := range orders {
		if o.Side == side {
			out[o.Price] += o.Shown
		}
	}
	return out
}

func book(levels []engine.Level, yours map[int64]int64) []BookLevel {
	out := make([]BookLevel, len(levels))
	for i, l := range levels {
		out[i] = BookLevel{l, yours[l.Price]}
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
			o.Volume, o.Value, o.Without, o.book = o.Volume+b.Volume, b.Value, b.Without, b.book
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
		if b.Without > 0 {
			lo, hi = min(lo, b.Without), max(hi, b.Without)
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

// wishes adds up what investors have in mind, in the rows of the heat map.
func wishes(all []sim.Wish, h Heat) []int64 {
	if len(all) == 0 {
		return nil
	}
	out := make([]int64, h.Rows)
	for _, w := range all {
		if w.Price >= h.Low && w.Price < h.Low+int64(h.Rows)*h.Step {
			out[(w.Price-h.Low)/h.Step] += w.Shares
		}
	}
	return out
}

// Request is something the person at the screen asks for.
type Request struct {
	Op string `json:"op"` // see docs/api.md

	Side     string `json:"side"`
	Type     string `json:"type"`
	TIF      string `json:"tif"`
	Qty      int64  `json:"qty"`
	Price    int64  `json:"price"`
	Stop     int64  `json:"stop"`
	Display  int64  `json:"display"`
	PostOnly bool   `json:"post_only"`

	// For large orders: see algo.Order.
	Seconds float64 `json:"seconds"`
	Patient bool    `json:"patient"`

	ID       uint64  `json:"id"`
	Speed    float64 `json:"speed"`
	Paused   bool    `json:"paused"`
	Bps      float64 `json:"bps"`
	Scenario string  `json:"scenario"`
	Seed     uint64  `json:"seed"`
	Level    string  `json:"level"` // of a race: easy, hard or expert
}

var reasons = map[engine.Reason]string{
	engine.BadOrder:     "that order is not valid: check the size and prices",
	engine.UnknownOrder: "that order is no longer working",
	engine.WouldCross:   "a post-only order must not trade at once: choose a price behind the best one",
	engine.NotInAuction: "during an auction only plain limit orders and stops are accepted",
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
	if err := m.race.refuse(r.Op); err != nil {
		return err
	}
	switch r.Op {
	case "order":
		m.split()
		return m.order(r)
	case "wait":
		m.split()
		return m.wait(r)
	case "large":
		m.split()
		return m.startLarge(r)
	case "cancel-large":
		m.stopLarge()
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
		if m.without != nil {
			m.without.News(r.Bps)
		}
	case "dump":
		m.sim.Dump(200_000, 2_000)
		if m.without != nil {
			m.without.Dump(200_000, 2_000)
		}
	case "reset":
		cfg, err := sim.NewConfig(r.Scenario, r.Seed)
		if err != nil {
			return err
		}
		return m.restart(cfg)
	case "race":
		return m.startRace(r)
	case "leave-race":
		m.race, m.paused = nil, false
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
	if r.Qty > 0 && r.Qty > m.sim.You().Room(side)-m.large.claims(m.sim.You(), side) {
		return m.pastLimit()
	}
	return m.submit(engine.Command{
		Owner: sim.You, Side: side, Type: typ, TIF: tif, Qty: r.Qty,
		Price: r.Price, Stop: r.Stop, Display: r.Display, PostOnly: r.PostOnly,
	})
}

// others returns the best prices at which anyone but you waits, or 0.
func (m *Market) others(yours []engine.OpenOrder) (bid, ask int64) {
	best := func(levels []engine.Level, yours map[int64]int64) int64 {
		for _, l := range levels {
			if l.Qty > yours[l.Price] {
				return l.Price
			}
		}
		return 0
	}
	bids, asks := m.sim.Venue.Engine.Depth(len(yours) + 1)
	return best(bids, shown(yours, engine.Buy)), best(asks, shown(yours, engine.Sell))
}

// wait makes your orders on one side add up to a number of shares that wait at the
// best price. Those that are there already keep their place in the queue, and the
// others are cancelled.
func (m *Market) wait(r Request) error {
	side, err := parseName(r.Side, engine.Buy, engine.Sell)
	if err != nil {
		return err
	}
	best, ask := m.others(m.sim.You().Orders())
	if side == engine.Sell {
		best = ask
	}
	you := m.sim.You()
	waiting := slices.DeleteFunc(you.Orders(), func(o engine.OpenOrder) bool {
		return o.Type != engine.Limit || o.Side != side || m.large.owns(o.ID)
	})
	room := you.Room(side) - m.large.claims(you, side)
	for _, o := range waiting {
		room += o.Qty
	}
	switch {
	case r.Qty <= 0:
		return errors.New(reasons[engine.BadOrder])
	case r.Qty > room:
		return m.pastLimit()
	case you.InAuction():
		return errors.New("there is no best price during an auction: try again when it is over")
	case best == 0:
		return errors.New("nobody else is waiting on that side, so there is no best price")
	}
	m.quiet = true
	for _, o := range waiting {
		if o.Price == best && o.Qty <= r.Qty {
			r.Qty -= o.Qty
		} else {
			you.Cancel(o.ID)
		}
	}
	m.quiet = false
	if r.Qty == 0 {
		return nil
	}
	return m.submit(engine.Command{Owner: sim.You, Side: side, Price: best, Qty: r.Qty})
}

func (m *Market) cancelAll() error {
	m.stopLarge()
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
		return m.pastLimit()
	}
	if len(events) > 0 && events[0].Kind == engine.Rejected {
		if text, ok := reasons[events[0].Reason]; ok {
			return errors.New(text)
		}
		return fmt.Errorf("rejected: %s", events[0].Reason)
	}
	return nil
}

func (m *Market) pastLimit() error {
	return fmt.Errorf("that could take you past your limit of %s shares, counting your working orders", format.Thousands(sim.YourLimit))
}

// Close finishes the journal, if there is one.
func (m *Market) Close() error { return m.sim.Venue.Close() }
