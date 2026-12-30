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
	playLikeTheExpert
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
	playWaitOnTime: {"The same, but cancel while you are ahead of time", 20, waitOnTime},
	playLikeTheExpert: {"The same, but also cancel while mostly sellers are waiting", 20, func(s live.Snapshot, missing int64) live.Request {
		if s.Buyers < 0.3 {
			return live.Request{Op: "cancel-all"}
		}
		return waitOnTime(s, missing)
	}},
}

func waitOnTime(s live.Snapshot, missing int64) live.Request {
	if passed := s.Race.Seconds - s.Race.EndsIn; s.Race.You.Shares*s.Race.Seconds > s.Race.Shares*(passed+20) {
		return live.Request{Op: "cancel-all"}
	}
	return wait(1_000, missing)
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

// beaten is the share of the days on which someone paid less than a computer did on
// the same days. Only whole units count, as on the screen.
func beaten(days []live.Race, paid func(live.Race) float64, computer []live.Race) float64 {
	won := 0.0
	for i := range days {
		if math.Round(paid(days[i])) < math.Round(rivalExtra(computer[i])) {
			won++
		}
	}
	return won / float64(len(days))
}

func (r *report) race() error {
	r.progress("races against the computer")
	days := 3 * r.seeds
	played := make([][]live.Race, len(players)) // against the hard computer
	var easy, expert []live.Race
	err := each(len(players)+2, func(i int) (err error) {
		// Nobody's orders reach the other's market, so one game shows what a computer
		// pays on these days, whoever plays against it.
		switch i {
		case len(players):
			easy, err = players[playNothing].play("easy", days)
		case len(players) + 1:
			expert, err = players[playNothing].play("expert", days)
		default:
			played[i], err = players[i].play("hard", days)
		}
		return err
	})
	if err != nil {
		return err
	}
	hard := played[playNothing]
	best, atOnce := 0, 0.0
	for i, races := range played {
		if Average(races, paidExtra).Mean < Average(played[best], paidExtra).Mean {
			best = i
		}
		if i <= playBuyNow {
			atOnce = max(atOnce, beaten(races, paidExtra, hard), beaten(races, paidExtra, expert))
		}
	}
	race := easy[0]
	r.p("## Can you beat the computer?\n")
	r.p("**%s**\n", raceVerdict(beaten(played[best], paidExtra, hard), beaten(played[best], paidExtra, expert), atOnce))
	r.p("In the live view you can race the computer. You both buy %s shares in %d minutes of the same normal day, each in a market of your own. What counts is what the shares cost extra: what you pay above the price at the same moments without you, fees included. So it does not matter if the price happens to rise.\n",
		whole(float64(race.Shares)), race.Seconds/60)
	r.p("The easy computer buys a little every second at the price that sellers ask. The hard one waits at the best price until someone sells to it, and pays more only when it is late. The expert does the same, but steps back [while mostly sellers are waiting](#can-a-buyer-use-the-hint).\n")
	r.p("Here simple ways to play were tried in %d races each. They press the same buttons that you have.\n", days)
	r.p("| What you do | Paid extra | Beats the easy computer | Beats the hard one | Beats the expert |\n|---|---:|---:|---:|---:|")
	computers := [][]live.Race{easy, hard, expert}
	line := func(name string, races []live.Race, paid func(live.Race) float64, itself int) {
		text := fmt.Sprintf("| %s | %s |", name, show("%.0f", Average(races, paid)))
		for i, computer := range computers {
			if i == itself {
				text += " – |"
			} else {
				text += fmt.Sprintf(" %.0f%% |", 100*beaten(races, paid, computer))
			}
		}
		r.p("%s", text)
	}
	for i, p := range players {
		line(p.name, played[i], paidExtra, -1)
	}
	for i, name := range []string{"easy", "hard", "expert"} {
		line("*The "+name+" computer*", computers[i], rivalExtra, i)
	}
	r.p("\nThe extra is in units of the currency, for shares worth about 2 million. Waiting with 1,000 cost %s less than buying 1,000 now. Waiting with 5,000 cost %s more than with 1,000, because so many shares at a time push the price up. And not running ahead of time saved another %s.\n",
		show("%.0f", Difference(played[playBuyNow], played[playWait], paidExtra)),
		show("%.0f", Difference(played[playWaitWithMany], played[playWait], paidExtra)),
		show("%.0f", Difference(played[playWait], played[playWaitOnTime], paidExtra)))
	r.p("%s\n", copyVerdict(Difference(hard, expert, rivalExtra), Difference(played[playLikeTheExpert], played[playWaitOnTime], paidExtra)))
	return nil
}

// raceVerdict says how often the best way to play beat the hard computer and the
// expert, and how often anyone who does not wait beat one of them.
func raceVerdict(hard, expert, atOnce float64) string {
	text := "Yes: the best"
	if hard < 0.5 {
		text = "Not often: even the best"
	}
	text += fmt.Sprintf(" of these ways to play beat the hard computer in %.0f%% of the races, and the expert in %.0f%%.", 100*hard, 100*expert)
	if atOnce == 0 {
		return text + " Without waiting, nobody ever beat either of them."
	}
	return text + fmt.Sprintf(" Without waiting, they were beaten in at most %.0f%%.", 100*atOnce)
}

// copyVerdict compares what stepping back saves the expert with what it costs someone
// who does the same by hand.
func copyVerdict(saved, more Estimate) string {
	text := fmt.Sprintf("Stepping back made the expert %s cheaper than the hard computer.", show("%.0f", saved))
	switch direction(more) {
	case 1:
		return text + fmt.Sprintf(" But do not copy it by hand. Someone who looks every 20 seconds stays away too long, still needs many shares when time is up, and paid %s more.", show("%.0f", more))
	case -1:
		return text + fmt.Sprintf(" It works by hand as well: with a look every 20 seconds it saved %s.", show("%.0f", Estimate{-more.Mean, more.Err}))
	}
	return text + " By hand, with a look every 20 seconds, it made no clear difference."
}
