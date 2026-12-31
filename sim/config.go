// Package sim runs a market of simulated traders on a venue.
//
// Time moves in steps of a tenth of a second. In every step the traders act one
// after another in a random order, each seeing the book as the one before left
// it. All randomness comes from the seed, so a run can be repeated exactly.
package sim

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"

	"github.com/ramcmishramail-wq/stock-exchange-simulator/engine"
	"github.com/ramcmishramail-wq/stock-exchange-simulator/ledger"
	"github.com/ramcmishramail-wq/stock-exchange-simulator/venue"
)

const (
	// StepsPerSecond is how finely time is cut.
	StepsPerSecond = 10
	// StartPrice is yesterday's close, in ticks of 0.01.
	StartPrice = 10_000
	// You is the account for orders entered by a person, and YourLimit the most
	// shares it may hold, long or short.
	You       int32 = 1
	YourLimit int64 = 50_000
)

// Config describes a market. Times are in simulated seconds.
type Config struct {
	Seed     uint64 `json:"seed"`
	Scenario string `json:"scenario"`

	// Session length. 0 runs for ever, without a closing auction.
	Seconds      int   `json:"seconds"`
	OpenAuction  int   `json:"open_auction"`
	CloseAuction int   `json:"close_auction"`
	BandBps      int64 `json:"band_bps"` // 0 disables trading halts
	HaltSeconds  int   `json:"halt_seconds"`
	// BlindAuctions stops the venue publishing the price an auction would
	// trade at while it runs. Traders who go by the price then only know the
	// last trade.
	BlindAuctions bool `json:"blind_auctions"`

	Fees ledger.Fees `json:"fees"`

	// The share's true value, which only value traders can estimate, moves as
	// a random walk with occasional news.
	ValueVolBps float64 `json:"value_vol_bps"` // per square root of a second
	NewsPerHour float64 `json:"news_per_hour"`
	NewsBps     float64 `json:"news_bps"` // typical size of one piece of news

	Makers       int `json:"makers"`
	Values       int `json:"values"`
	Momentum     int `json:"momentum"`
	Noise        int `json:"noise"`
	Institutions int `json:"institutions"`
	Fast         int `json:"fast"`

	// Investors is a number of accounts that each trade for a thousand people. Those
	// have a price in mind at which they would buy or sell, and tell nobody.
	Investors int `json:"investors"`
	// WaverBps is how far such a price typically moves by itself in a day.
	WaverBps float64 `json:"waver_bps"`
	// PastDays is for how many days people have had a price in mind, and have traded when
	// the market met it. 0 means that nobody has traded before.
	PastDays float64 `json:"past_days"`

	// Extra adds traders with strategies of your own.
	Extra []Group `json:"-"`

	// MakerWidth and MakerLearning scale how wide market makers quote and how
	// much each trade changes their mind. 1 is the usual amount.
	MakerWidth    float64 `json:"maker_width"`
	MakerLearning float64 `json:"maker_learning"`

	// PanicBps is the one-minute price move that makes the average market
	// maker pull its quotes. 0 means they never do.
	PanicBps float64 `json:"panic_bps"`

	// A distressed seller dumps CrashShares at market from CrashAt onwards.
	CrashAt     int   `json:"crash_at"`
	CrashShares int64 `json:"crash_shares"`
	CrashRate   int64 `json:"crash_rate"` // shares per second
}

type scenario struct {
	Name, About string
	change      func(*Config)
}

// crash starts the selling at a random moment from 20 to 30 minutes in. How deep
// a crash goes depends on when it starts, because the price band moves every 30
// seconds, so a fixed moment would measure that moment and not the rule.
func crash(c *Config) {
	c.CrashAt = 1200 + rand.New(rand.NewPCG(c.Seed, 2)).IntN(600)
	c.CrashShares, c.CrashRate = 200_000, 2_000
}

var scenarios = []scenario{
	{"normal", "A liquid share on an ordinary day.", func(*Config) {}},
	{"busy", "Twice the volatility and frequent news.", func(c *Config) {
		c.ValueVolBps *= 2
		c.NewsPerHour *= 4
	}},
	{"thin", "One market maker instead of four.", func(c *Config) { c.Makers = 1 }},
	{"no-makers", "No market makers at all.", func(c *Config) { c.Makers = 0 }},
	{"fast-trader", "One trader learns the true value at once and takes every price that is out of date.", func(c *Config) { c.Fast = 1 }},
	{"investors", "Nobody knows what the share is worth. Instead of value traders, 20,000 investors each have a price in mind, and tell nobody.", func(c *Config) {
		c.Values, c.Investors = 0, 20
	}},
	{"flash-crash", "Twenty to thirty minutes in, a distressed seller dumps a huge position. Halts are on.", crash},
	{"flash-crash-no-halt", "The same crash with trading halts switched off.", func(c *Config) {
		crash(c)
		c.BandBps = 0
	}},
	{"flash-crash-blind-halt", "The same crash with halts, but nobody can see the auction price forming.", func(c *Config) {
		crash(c)
		c.BlindAuctions = true
	}},
}

// Scenarios lists the built-in scenario names with a line about each.
func Scenarios() (names, about []string) {
	for _, s := range scenarios {
		names, about = append(names, s.Name), append(about, s.About)
	}
	return names, about
}

// NewConfig returns the settings of a named scenario.
func NewConfig(name string, seed uint64) (Config, error) {
	c := Config{
		Seed: seed, Scenario: name,
		OpenAuction: 60, CloseAuction: 120, BandBps: 200, HaltSeconds: 60,
		Fees:        ledger.Fees{MakerPPM: -20, TakerPPM: 30},
		ValueVolBps: 1.2, NewsPerHour: 2, NewsBps: 25,
		Makers: 4, Values: 24, Momentum: 16, Noise: 60, Institutions: 3,
		WaverBps: 50, PastDays: 50, MakerWidth: 1, MakerLearning: 1, PanicBps: 200,
	}
	i := slices.IndexFunc(scenarios, func(s scenario) bool { return s.Name == name })
	if i < 0 {
		names, _ := Scenarios()
		return Config{}, fmt.Errorf("unknown scenario %q: choose one of %s", name, strings.Join(names, ", "))
	}
	scenarios[i].change(&c)
	return c, nil
}

// Venue returns the settings of the venue this market trades on.
func (c Config) Venue() venue.Config {
	return venue.Config{
		Engine: engine.Config{Reference: StartPrice, BandBps: c.BandBps, OpenInAuction: c.OpenAuction > 0},
		Fees:   c.Fees,
	}
}
