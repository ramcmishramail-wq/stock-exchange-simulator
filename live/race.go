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

const (
	raceScenario = "normal"
	raceShares   = 20_000
	raceSeconds  = 600
	raceSpeed    = 10 // the fastest that a race begins
)

// levels is how the computer trades at each level.
var levels = map[string]algo.Order{
	"easy":   {},
	"hard":   {Patient: true},
	"expert": {Patient: true, Watch: 0.1},
}

// race is a contest with the computer. Both buy the same shares in the same time
// on the same day, each in a market of their own. Whoever pays less extra wins.
type race struct {
	level      string
	ends       int64 // the second when time is up
	timeUp     bool
	you, rival *buyer
	order      *algo.Work // the computer's
	over       *Race      // how it ended, or nil while it goes on
}

// record counts the races at one level.
type record struct{ won, played int }

// buyer adds up what one side of a race pays above the line: the price in the
// market without either of them.
type buyer struct {
	sim                 *sim.Sim
	waited, taken, late part
}

// part is some of the shares, and what they cost above the line, in ticks. Sold
// shares count as negative.
type part struct {
	shares int64
	extra  float64
}

// Race is a contest with the computer.
type Race struct {
	Level   string `json:"level"`   // easy, hard or expert
	Shares  int64  `json:"shares"`  // to buy
	Seconds int64  `json:"seconds"` // to buy them in
	EndsIn  int64  `json:"ends_in"` // seconds left
	You     Racer  `json:"you"`
	Rival   Racer  `json:"rival"`
	Result  string `json:"result"` // won, lost or tied, or empty while it goes on
	Tip     string `json:"tip"`    // if you did not win, where most of what you paid extra went
	Won     int    `json:"won"`    // races at this level so far
	Played  int    `json:"played"`
}

// Racer is how far one side of a race is.
type Racer struct {
	Shares int64   `json:"shares"`
	Extra  float64 `json:"extra"` // paid above the price without them, with fees, in currency units
}

func (m *Market) startRace(r Request) error {
	order, known := levels[r.Level]
	if !known {
		return fmt.Errorf("unknown level %q: choose easy, hard or expert", r.Level)
	}
	order.Side, order.Shares, order.Seconds = engine.Buy, raceShares, raceSeconds
	cfg, err := sim.NewConfig(raceScenario, r.Seed)
	if err != nil {
		return err
	}
	if err := m.restart(cfg); err != nil {
		return err
	}
	m.split()
	rival, err := m.sim.Clone()
	if err != nil { // it cannot be copied, so play it again
		rival = sim.New(m.sim.Config, nil)
		for range WarmUp * sim.StepsPerSecond {
			rival.Step()
		}
	}
	m.race = &race{
		level: r.Level, ends: m.sim.Second() + raceSeconds, you: &buyer{sim: m.sim}, rival: &buyer{sim: rival},
		order: order.New(rival.You()),
	}
	m.race.watch(m.race.you, m.without)
	m.race.watch(m.race.rival, m.without)
	m.active = true // so that the line is there from the start
	m.paused, m.speed = true, min(m.speed, raceSpeed)
	return nil
}

// watch adds up a buyer's trades as they happen.
func (r *race) watch(b *buyer, line *sim.Sim) {
	fees := b.sim.Config.Fees
	b.sim.Venue.Listen(func(events []engine.Event) {
		for i := range events {
			e := &events[i]
			id, side := yours(e)
			if e.Kind != engine.Traded || id == 0 {
				continue
			}
			p, ppm := &b.waited, fees.MakerPPM
			if e.Owner == sim.You {
				p, ppm = &b.taken, fees.TakerPPM
			}
			if r.timeUp {
				p = &b.late
			}
			if e.Aggressor == engine.None { // an auction is free
				ppm = 0
			}
			shares := e.Qty
			if side == engine.Sell {
				shares = -shares
			}
			p.shares += shares
			p.extra += (float64(e.Price)-line.Mid())*float64(shares) + float64(e.Price*e.Qty*ppm)/1e6
		}
	})
}

func (b *buyer) shares() int64 { return b.sim.You().Position() }

// extra is what the shares cost above the line, in currency units.
func (b *buyer) extra() float64 { return (b.waited.extra + b.taken.extra + b.late.extra) / 100 }

func (b *buyer) racer() Racer { return Racer{b.shares(), b.extra()} }

// runRace follows every step of your market. It lets the computer trade, and ends
// the race when time is up.
func (m *Market) runRace() {
	r := m.race
	r.rival.sim.Step()
	r.order.Act()
	if m.sim.Second() < r.ends {
		return
	}
	if !r.timeUp {
		m.cancelAll()
		r.timeUp = true
		// What is missing is bought at once, and what is too much is sold.
		side, need := engine.Buy, raceShares-r.you.shares()
		if need < 0 {
			side, need = engine.Sell, -need
		}
		if need > 0 {
			m.large = &large{Work: algo.Order{Side: side, Shares: need}.New(m.sim.You())}
			m.withLarge(m.large.Act)
		}
	}
	if m.large != nil || !r.order.Finished() {
		return // trading is halted, so the last shares have to wait
	}
	score, over := m.records[r.level], r.state(0)
	switch you, rival := math.Round(over.You.Extra), math.Round(over.Rival.Extra); {
	case you < rival:
		over.Result = "won"
		score.won++
	case you > rival:
		over.Result = "lost"
	default:
		over.Result = "tied"
	}
	score.played++
	m.records[r.level] = score
	if over.Result != "won" {
		over.Tip = r.tip()
	}
	over.Won, over.Played = score.won, score.played
	r.over = &over
	m.paused, m.carry = true, 0
}

func (r *race) running() bool { return r != nil && r.over == nil }

func (r *race) state(left int64) Race {
	return Race{Level: r.level, Shares: raceShares, Seconds: raceSeconds, EndsIn: left, You: r.you.racer(), Rival: r.rival.racer()}
}

func (m *Market) raceState() *Race {
	if !m.race.running() {
		if m.race == nil {
			return nil
		}
		return m.race.over
	}
	s, score := m.race.state(max(0, m.race.ends-m.sim.Second())), m.records[m.race.level]
	s.Won, s.Played = score.won, score.played
	return &s
}

// refuse says why something cannot be done during a race, if it cannot.
func (r *race) refuse(op string) error {
	if !r.running() {
		return nil
	}
	switch op {
	case "large":
		return errors.New("in a race you have to spread your order over time yourself")
	case "news", "dump":
		return errors.New("nobody may shake the market during a race")
	case "order", "wait", "cancel", "cancel-large", "cancel-all", "flatten":
		if r.timeUp {
			return errors.New("time is up")
		}
	}
	return nil
}

// tip says where most of your extra cost came from, and what works better. The
// experiment in the results has measured that.
func (r *race) tip() string {
	you := r.you
	most := max(you.waited.extra, you.taken.extra, you.late.extra)
	cost := format.Thousands(int64(math.Round(most / 100)))
	switch {
	case most < 100: // one unit of the currency
		return ""
	case most == you.late.extra && you.late.shares < 0:
		return fmt.Sprintf("You had %s shares too many when time was up, and selling them cost %s.", format.Thousands(-you.late.shares), cost)
	case most == you.late.extra:
		return fmt.Sprintf("You still needed %s shares when time was up, and buying them all at once cost %s. Spread your buying over the whole time.", format.Thousands(you.late.shares), cost)
	case most == you.taken.extra:
		return fmt.Sprintf("Buying at once cost you %s. It is cheaper to wait at the best price until someone sells to you.", cost)
	default:
		return fmt.Sprintf("Your waiting orders cost you %s, because they pushed the price up. Wait with at most 1,000 shares at a time, and do not run ahead of the time.", cost)
	}
}
