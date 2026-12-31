# Test your own trading strategy

You can put a trader of your own into the market and see whether it makes money. That is a harder test
than replaying recorded prices, because here the other traders react to what yours does.

[`examples/strategy`](../examples/strategy/main.go) is a complete program to start from. This page
walks through it.

## A first idea

Prices in this market are a little predictable: [a move tends to go on](results.md#does-it-look-like-a-real-market)
for some seconds. So buy after a rise, sell after a fall, and get out when the price stops moving:

```go
type trend struct {
	*sim.Trader
	size   int64   // shares to hold while the price moves
	needed float64 // smallest move worth following, in ticks
	before float64 // the price ten seconds ago
}

// Act is called ten times per simulated second.
func (t *trend) Act() {
	if !t.Every(10) || t.InAuction() {
		return
	}
	move := t.Mid() - t.before
	t.before = t.Mid()
	switch {
	case move >= t.needed:
		t.MoveTo(t.size)
	case move <= -t.needed:
		t.MoveTo(-t.size)
	default:
		t.MoveTo(0)
	}
}
```

Try it over ten trading days, following every move of two ticks (0.02) or more:

```
$ go run ./examples/strategy -needed 2
Profit per day      -3509 ± 360
Days with a profit  0 of 10
Shares traded       607300 a day
Profit per share    -0.58 ticks
Largest position    500 shares
```

It loses money every day. Its guesses are better than a coin toss: after a move of two ticks or more, the
next move goes the same way 61% of the time. But every trade costs half the gap between the best prices
plus a fee, and the guesses are not worth that much.

## Trade less

Large moves are more likely to be news, so follow only those:

```
$ go run ./examples/strategy -needed 10
Profit per day      201 ± 44
Days with a profit  10 of 10
Shares traded       5700 a day
Profit per share    3.52 ticks
Largest position    500 shares
```

Now it makes money every day. But we chose the ten ticks after looking at these ten days, so part of
that could be luck. The fair test is ten days that played no part in the choice:

```
$ go run ./examples/strategy -needed 10 -skip 10
Profit per day      242 ± 62
Days with a profit  9 of 10
Shares traded       7400 a day
Profit per share    3.27 ticks
Largest position    500 shares
```

## Trade more shares

Ten times as many shares earn more, as you would hope:

```
$ go run ./examples/strategy -needed 10 -size 5000
Profit per day      2983 ± 473
Days with a profit  10 of 10
Shares traded       99000 a day
Profit per share    3.01 ticks
Largest position    5000 shares
```

Forty times as many are a disaster:

```
$ go run ./examples/strategy -needed 10 -size 20000
Profit per day      -1076158 ± 263027
Days with a profit  1 of 10
Shares traded       19554780 a day
Profit per share    -5.50 ticks
Largest position    20000 shares
```

In a quiet market a single purchase of that size moves the price by about 10 ticks. But this strategy
trades again before the others have recovered, and then each of its trades pushes the price by about 59
ticks. It takes that for the next trend. So it buys, watches the price rise, sells, watches it fall, and
chases its own footprints up and down all day. Recorded prices could never show this, because they do not
react.

## Meet a faster trader

The same strategy in a market with one [very fast trader](results.md#what-one-fast-trader-changes):

```
$ go run ./examples/strategy -needed 10 -scenario fast-trader
Profit per day      -18 ± 32
Days with a profit  4 of 10
Shares traded       16500 a day
Profit per share    -0.11 ticks
Largest position    500 shares
```

The profit is gone. By the time the move is ten ticks long, the fast trader has finished it.

## Watch it trade

```sh
go run ./examples/strategy -needed 10 -size 5000 -watch
```

This opens the live market at <http://127.0.0.1:8080> with your strategy in it. It has its own line under
"Who is making money".

## What a trader can see and do

Prices are in ticks of 0.01. [`sim/trader.go`](../sim/trader.go) describes every method in full.

| See | |
|---|---|
| `Now`, `Every` | The time, and whether it is time to act again |
| `Best`, `Depth`, `Mid` | The best prices, the waiting orders behind them, and the middle |
| `Buyers` | Who waits at the best prices: 0 if there are only sellers, 1 if there are only buyers. It [hints at the next move](results.md#does-the-order-book-show-where-the-price-goes-next) |
| `InAuction` | Whether orders are only being collected, as in a trading halt |
| `Volatility`, `Flow` | How far the price moves in a second, and how much more has been bought than sold |
| `Position`, `Profit` | Shares held and money made |
| `Limit`, `Room` | The largest position allowed, and how much of it is left |
| `Order`, `Orders` | Your working orders |
| `TrueValue` | What the share is really worth. No real trader can see this, so using it is cheating, or a way to model someone who knows more than the others |

| Do | |
|---|---|
| `MoveTo` | Trade at market until you hold this many shares |
| `Send` | Place any [kind of order](how-it-works.md#the-matching-engine) |
| `Rest` | Place a limit order that is cancelled after some seconds |
| `Cancel`, `CancelAll` | Withdraw orders |

`Rand` gives random numbers that are the same every time you play the same day. If you set `OnFill`, it is
called for each of your trades.

If you want many shares and have time, let package `algo` trade them
[in small pieces](how-it-works.md#large-orders). Call `Act` on the result whenever your own `Act` is called:

```go
work := algo.Order{Side: engine.Buy, Shares: 20_000, Seconds: 600, Patient: true}.New(t.Trader)
```

## Ask what would have happened

A running market can be copied, and the copy goes on exactly as the original would. So change something in the
copy, such as some news, and compare the two. `Clone` on a [`sim.Sim`](../sim/sim.go) makes the copy, if every
strategy in the market can copy itself. For this one, that takes one more method:

```go
// Clone lets the whole market be copied while the strategy is in it.
func (t *trend) Clone(trader *sim.Trader) sim.Strategy {
	c := *t
	c.Trader = trader
	return &c
}
```

The two must not share anything that changes, so a strategy that keeps a slice or a map has to copy that too.
Without this method everything else still works, but the live view then has to play the whole day twice.

## Compare two versions fairly

Day 1 always has the same news and the same other traders, whatever your strategy does. So compare two
versions day by day, with `experiment.Difference`, and most of the luck cancels out. This is how
[the results](results.md) compare trading rules.
