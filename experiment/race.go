package experiment

import (
	"fmt"
	"math"

	"github.com/ramcmishramail-wq/stock-exchange-simulator/live"
	"github.com/ramcmishramail-wq/stock-exchange-simulator/sim"
)

// player is a simple way to play the race in the live view.
type player struct {
	name  string
	every int64 // seconds between two looks at the screen
	// press picks the button to press. It sees what a person sees, and how many
	// shares are still missing. An empty request presses none.
	press func(s live.Snapshot, missing int64) live.Request
}

func buyNow(shares, missing int64) live.Request {
	return live.Request{Op: "order", Side: "buy", Type: "market", TIF: "gtc", Qty: min(shares, missing)}
}

func wait(shares, missing int64) live.Request {
	return live.Request{Op: "wait", Side: "buy", Qty: min(shares, missing)}
}

// The ways to play, from careless to clever.
const (
	playNothing = iota
	playAllAtOnce
	playBuyNow
	playWaitWithMany
	playWait
	playWaitOnTime
)

var players = []player{
	playNothing: {"Do nothing, so that everything is bought when time is up", 60, func(live.Snapshot, int64) live.Request {
		return live.Request{}
	}},
	playAllAtOnce: {"Buy now, everything", 60, func(_ live.Snapshot, missing int64) live.Request {
		return buyNow(missing, missing)
	}},
	playBuyNow: {"Buy now, 1,000 every 30 seconds", 30, func(_ live.Snapshot, missing int64) live.Request {
		return buyNow(1_000, missing)
	}},
	playWaitWithMany: {"Wait with 5,000, and press again every 20 seconds", 20, func(_ live.Snapshot, missing int64) live.Request {
		return wait(5_000, missing)
	}},
	playWait: {"Wait with 1,000, and press again every 20 seconds", 20, func(_ live.Snapshot, missing int64) live.Request {
		return wait(1_000, missing)
	}},
	playWaitOnTime: {"The same, but cancel while you are ahead of time", 20, func(s live.Snapshot, missing int64) live.Request {
		if passed := s.Race.Seconds - s.Race.EndsIn; s.Race.You.Shares*s.Race.Seconds > s.Race.Shares*(passed+20) {
			return live.Request{Op: "cancel-all"}
		}
		return wait(1_000, missing)
	}},
}

// play races once a day against the computer, with the requests that the buttons on
// the page send, and returns how the races ended.
func (p player) play(level string, days int) ([]live.Race, error) {
	cfg, err := sim.NewConfig("normal", 0)
	if err != nil {
		return nil, err
	}
	m := live.New(cfg, nil)
	out := make([]live.Race, days)
	for day := range out {
		if err := m.Do(live.Request{Op: "race", Level: level, Seed: uint64(day + 1)}); err != nil {
			return nil, err
		}
		if err := m.Do(live.Request{Op: "pause", Paused: false}); err != nil {
			return nil, err
		}
		s := m.Snapshot(30, 1)
		for ; s.Race.Result == ""; s = m.Snapshot(30, 1) {
			missing := s.Race.Shares - s.Race.You.Shares
			if s.Time%p.every == 0 && missing > 0 && s.Race.EndsIn > 0 && !s.Auction {
				if r := p.press(s, missing); r.Op != "" {
					if err := m.Do(r); err != nil {
						return nil, fmt.Errorf("%s, day %d: %w", p.name, day+1, err)
					}
				}
			}
			m.Advance(1 / s.Speed) // one second
		}
		out[day] = *s.Race
	}
	return out, nil
}

func paidExtra(r live.Race) float64  { return r.You.Extra }
func rivalExtra(r live.Race) float64 { return r.Rival.Extra }

// beaten is the share of the days on which one side paid less than a rival did on
// the same days. Only whole units count, as on the screen.
func beaten(days, rivals []live.Race) float64 {
	won := 0.0
	for i := range days {
		if math.Round(days[i].You.Extra) < math.Round(rivals[i].Rival.Extra) {
			won++
		}
	}
	return won / float64(len(days))
}

func (r *report) race() error {
	r.progress("races against the computer")
	days := 3 * r.seeds
	hard := make([][]live.Race, len(players))
	var easy []live.Race
	err := each(len(players)+1, func(i int) (err error) {
		if i == len(players) {
			// Nobody's orders reach the other's market, so one game shows what the
			// easy computer pays on these days, whoever plays against it.
			easy, err = players[playNothing].play("easy", days)
			return err
		}
		hard[i], err = players[i].play("hard", days)
		return err
	})
	if err != nil {
		return err
	}
	best, atOnce := 0.0, 0.0
	for i := range players {
		best = max(best, beaten(hard[i], hard[i]))
		if i <= playBuyNow {
			atOnce = max(atOnce, beaten(hard[i], hard[i]))
		}
	}
	race := easy[0]
	r.p("## Can you beat the computer?\n")
	r.p("**%s**\n", raceVerdict(best, atOnce))
	r.p("In the live view you can race the computer. You both buy %s shares in %d minutes of the same normal day, each in a market of your own. What counts is what the shares cost extra: what you pay above the price at the same moments without you, fees included. So it does not matter if the price happens to rise. The easy computer buys a little every second at the price that sellers ask. The hard one waits at the best price until someone sells to it, and pays more only when it is late.\n",
		whole(float64(race.Shares)), race.Seconds/60)
	r.p("Here simple ways to play were tried in %d races each. They press the same buttons that you have.\n", days)
	r.p("| What you do | Paid extra | Beats the easy computer | Beats the hard computer |\n|---|---:|---:|---:|")
	for i, p := range players {
		r.p("| %s | %s | %.0f%% | %.0f%% |", p.name, show("%.0f", Average(hard[i], paidExtra)), 100*beaten(hard[i], easy), 100*beaten(hard[i], hard[i]))
	}
	r.p("| *The easy computer* | %s | | |", show("%.0f", Average(easy, rivalExtra)))
	r.p("| *The hard computer* | %s | | |\n", show("%.0f", Average(hard[playNothing], rivalExtra)))
	r.p("The extra is in units of the currency, for shares worth about 2 million. Waiting with 1,000 cost %s less than buying 1,000 now. Waiting with 5,000 cost %s more than with 1,000, because so many shares at a time push the price up. And not running ahead of time saved another %s.\n",
		show("%.0f", Difference(hard[playBuyNow], hard[playWait], paidExtra)),
		show("%.0f", Difference(hard[playWaitWithMany], hard[playWait], paidExtra)),
		show("%.0f", Difference(hard[playWait], hard[playWaitOnTime], paidExtra)))
	return nil
}

func raceVerdict(best, atOnce float64) string {
	text := fmt.Sprintf("Yes: the best of these ways to play beat the hard computer in %.0f%% of the races.", 100*best)
	if best < 0.5 {
		text = fmt.Sprintf("Not often: even the best of these ways to play beat the hard computer in only %.0f%% of the races.", 100*best)
	}
	if atOnce == 0 {
		return text + " Without waiting, nobody ever beat it."
	}
	return text + fmt.Sprintf(" Without waiting, it was beaten in at most %.0f%%.", 100*atOnce)
}
