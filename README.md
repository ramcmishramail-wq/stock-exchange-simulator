# Stock exchange simulator

[![CI](https://github.com/ramcmishramail-wq/stock-exchange-simulator/actions/workflows/ci.yml/badge.svg)](https://github.com/ramcmishramail-wq/stock-exchange-simulator/actions/workflows/ci.yml)

A small but complete stock exchange, written in Go. It has an order book that matches buy and sell
orders, 107 simulated traders who keep it busy, and a live view in your browser where you can trade
against them.

**[Play it in your browser](https://ramcmishramail-wq.github.io/stock-exchange-simulator/)**, with
nothing to install.

[![The live view while a crash has halted trading](docs/images/live.png)](https://ramcmishramail-wq.github.io/stock-exchange-simulator/)

You can race the computer to buy 20,000 shares for less, release good or bad news, or press "Dump
200,000 shares" to start a crash and watch the exchange halt trading. The blue glow behind the price
shows where orders are waiting. Once you trade, a dotted line shows what the price would have been
without you, which no real market can tell you. The simulator copies the whole market just before your
first order, and plays on with both.

## Run it yourself

You need [Go 1.27](https://go.dev/dl/) or newer, and nothing else.

```sh
git clone https://github.com/ramcmishramail-wq/stock-exchange-simulator
cd stock-exchange-simulator
go run ./cmd/exchange serve
```

Then open <http://127.0.0.1:8080>.

## What is inside

- **A matching engine.** It handles limit, market, stop, stop-limit and iceberg orders, opening and
  closing auctions, and trading halts. It takes about 10 million orders and cancellations a second on
  one processor core.
- **Traders with different goals.** Market makers earn the spread, value traders know roughly what the
  share is worth, momentum traders follow the price, institutions work large orders, and noise traders
  act at random. You can add a very fast trader who hears all news first, or replace the value traders
  with 20,000 investors who each wait for a price of their own and tell nobody.
- **Large orders in small pieces.** An order can be spread over minutes or hours, so that it moves the
  price less.
- **What if?** A running market can be copied with everyone in it, and the copy goes on exactly as the
  original would. So you can see what would have happened if someone had acted differently.
- **Exact accounts.** Every profit is someone else's loss or a fee, so all accounts plus the exchange's
  fees must add up to exactly zero. The simulator checks that they do.
- **A journal.** A whole trading day can be recorded, replayed and checked event by event.
- **Experiments.** Any setup can be run over many days and compared, with error bars.
- **Room for your own strategy.** Write one method, and see over many days whether it makes money.

It uses only Go's standard library, and the page uses no JavaScript packages.

## Do trading halts soften a crash?

Many exchanges stop trading for a short time when a price falls too fast. To see what that does, a
seller here dumps 200,000 shares early in the day, once under each of three sets of rules. These are
averages over 40 simulated days, ± one standard error:

| Rules | Worst trade, compared with the share's true value |
|---|---:|
| No halts | 4.80% below ± 0.09 |
| Halts, and traders can see the price the auction is heading for | 2.78% below ± 0.09 |
| Halts, but that price is hidden | 5.75% below ± 0.13 |

![The price during the same crash under each set of rules](docs/images/crash.svg)

In this market halts made the crash much shallower, but only when traders could see the auction price
forming. With that price hidden, most of them had only the last trade to go by, and that was made in the
crash. So the auctions reopened too low, and the price fell further than with no halts at all.

There are three limits to this. Halts only matter in a real rush: when the same shares were sold at half the
speed, the worst trade was about 1.5% below the true value under all three sets of rules. Halts with a hidden
price are not always worse than none: if market makers stay longer than usual while the price falls, even those
halts help. And everything depends on who is there to buy. Among 20,000 investors who each wait for a price of
their own, the same crash was only 0.87% deep, and halts had nothing to do.
[The full results](docs/results.md#do-trading-halts-soften-a-crash) show all of this.

## What does it cost to buy a lot of shares?

Someone wants to buy 100,000 shares, about 1% of a day's trading. Buying them all at once uses up the
waiting orders and pushes the price up. Buying a little every second gives others time to step in. In a
real market nobody can know exactly what that saves, because nobody sees the same day without the
purchase. Here the market is simply copied just before, and goes on both with the purchase and without it.
Averages over 40 days, ± one standard error:

| Time taken | Paid above the price on the same day without the purchase |
|---|---:|
| As fast as possible | 0.562% ± 0.018 |
| 5 minutes | 0.213% ± 0.006 |
| 20 minutes | 0.079% ± 0.002 |
| 60 minutes | 0.043% ± 0.001 |

So patience pays. But the price also moves by itself in that hour. For better or worse, that typically
changed the average price by 12 times what the slow purchase cost. Trading slowly swaps a sure cost for a
gamble.

You can try it in the live view. Here 50,000 shares were bought in the five minutes after 0:15, and the
dotted line is the price without that purchase:

![The price climbs above the dotted line during the purchase, and meets it again a few minutes later](docs/images/without-you.png)

### Why are very large orders cheaper than that in real markets?

One thing is not like a real market here. Ten times as many shares push the price about ten times as far, and
in real markets [only about three times](https://arxiv.org/abs/2411.13965). One explanation is that most people
who would trade tell nobody. Those who have a price in mind that is close to the market's have already traded.
So a large order finds few sellers at first, and more and more the further it pushes the price.

The `investors` setup tests that. Nobody in it knows what the share is worth. Instead, 20,000 investors each
wait for a price of their own, and change their mind a little every day. Within some days a gap around the
market's price appears by itself, and then ten times as many shares push the price only 3.8 times as far:

![How far orders of different sizes push the price: in a straight line in the normal market, and less and less for each share among investors](docs/images/push.svg)

How many times exactly depends on people's habits, and nobody knows those. With other habits it was 1.7 to 5.8
times, and studies of real markets [found 2.5 to 5](https://arxiv.org/abs/1311.6262).
[The full results](docs/results.md#why-is-it-only-three-times-in-real-markets) go through all of that. In the
live view, bars at the right edge of the chart show what these investors have in mind.

## Can you beat the computer?

In the live view you can race it. You each buy 20,000 shares in ten minutes of the same day, in separate
markets, and whoever pays less extra wins. Extra is what you pay above the price without you, with fees, so
luck with the price does not count. The easy computer buys a little every second, the hard one waits until
someone sells to it, and the expert also [watches the order book](#does-the-order-book-show-where-the-price-goes-next).

![A race half way: the computer has bought more shares so far, but has paid more extra for them](docs/images/race.png)

These simple ways to play were tried in 120 races each, by a program that presses the same buttons:

| What you do | Paid extra | Beats the easy computer | Beats the hard one | Beats the expert |
|---|---:|---:|---:|---:|
| Buy everything at once | 1,087 ± 21 | 4% | 0% | 0% |
| Buy 1,000 every 30 seconds | 659 ± 14 | 53% | 0% | 0% |
| Wait at the best price with 1,000 | 328 ± 14 | 100% | 49% | 31% |
| The same, but only while you are not ahead of time | 291 ± 14 | 99% | 71% | 42% |

The shares are worth about 2 million. Can you find a better way? When you have, send a friend a link to the
same day with your score to beat. [Here is one to start with](https://ramcmishramail-wq.github.io/stock-exchange-simulator/?race=hard-3&paid=222):
222 extra, against 344 for the hard computer.

## Does the order book show where the price goes next?

Often, yes. When more than nine tenths of the shares waiting at the best prices were for buying, the next move
was up in 80% of the cases. Nobody built that in, and none of the traders looks at how many shares are
waiting. Real order books give the same hint: [a study of ten Nasdaq shares](https://arxiv.org/abs/1512.03492)
measured it, and the simulated share lies between two of them.

![How often the next move is up, by who is waiting: here, for Microsoft and for Google](docs/images/book.svg)

The hint is too small to live on. Ten seconds later the price was only 0.010% higher, and buying and selling at
once costs 0.023%. But it helps someone who wants to buy anyway, above all if they are quick. Stepping back
while mostly sellers were waiting saved 15% of the cost with ten looks a second, but only 3% with a look every
20 seconds.

## Who pays for a very fast trader?

Another experiment adds one trader who hears all news first and takes every price that is out of
date. The price then follows the true value more closely, and its next move becomes harder to predict,
as in real markets. But the fast trader's profit comes out of other people's pockets:

![The change in everyone's profit when one fast trader joins](docs/images/speed.svg)

Market makers lose almost everything they used to earn. Quoting wider prices won back at most 59% of
it, and by then the gap between the buying and the selling price was 2.6 times as wide.

[The full results](docs/results.md) also cover how strongly market makers should react to their
customers, who makes money, and where the simulated prices behave like real ones and where they do not.

All of this is about simulated traders whose settings were tuned by hand, and the crash was sized to set
off the halts. So it shows how these mechanisms can work, not how much they matter in a real market.

## Would your strategy make money?

Write a type with one method, and put it in the market:

```go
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

This one follows the last price move. [The guide](docs/your-own-strategy.md) shows how it loses money by
trading too often, makes money by waiting for large moves, and fails badly with 40 times as many shares,
because by then it is chasing its own footprints. Recorded prices could not have shown that last part.

## Commands

| Command | What it does |
|---|---|
| `go run ./cmd/exchange serve` | Opens the live market. `--scenario` and `--seed` choose the day |
| `go run ./cmd/exchange run` | Plays one trading day and prints a summary, in a second or two |
| `go run ./cmd/exchange compare normal thin` | Compares setups over ten days each |
| `go run ./cmd/exchange run --journal day.jsonl.gz` | Records every order of a day |
| `go run ./cmd/exchange replay day.jsonl.gz` | Replays it and checks that every event is the same |
| `go run ./cmd/exchange report` | Rebuilds the results page and its charts |
| `go run ./cmd/exchange bench` | Measures the speed of the matching engine |
| `scripts/build-site.sh` | Builds a version that runs entirely in the visitor's browser, without a server |

The setups are `normal`, `busy`, `thin`, `no-makers`, `fast-trader`, `investors`, `flash-crash`,
`flash-crash-no-halt` and `flash-crash-blind-halt`.

## Use it in your own program

The matching engine is a package of its own. Prices are whole ticks, so 10,005 is 100.05.

```go
market := engine.NewEngine(engine.Config{})
orders := []engine.Command{
	{Owner: 1, Side: engine.Sell, Price: 10010, Qty: 300},
	{Owner: 2, Side: engine.Sell, Price: 10005, Qty: 200},
	{Owner: 3, Side: engine.Buy, Type: engine.Market, Qty: 400},
}
for _, order := range orders {
	for _, event := range market.Apply(order) {
		if event.Kind == engine.Traded {
			fmt.Printf("%d shares at %d\n", event.Qty, event.Price)
		}
	}
}
// 200 shares at 10005
// 200 shares at 10010
```

You can also trade from any language over the [HTTP API](docs/api.md). [`examples/bot`](examples/bot/main.go)
is a small market maker that does this.

## How it is tested

- A second matching engine, written as simply as possible, gets the same random orders. Both must
  produce exactly the same events. A fuzzer keeps looking for orders that make them differ.
- Tests check after every command that positions add up to zero and that no money appears or
  disappears.
- A plain list of a day's trades is kept as well, and every measurement is worked out from it a second
  time.
- In every setup, a copy of a running market must have the same day as the original, down to the last event.
- Every push rebuilds the [results page](docs/results.md) from nothing, and fails if one character
  differs from the published one. It also runs every command in the
  [strategy guide](docs/your-own-strategy.md) again and compares the output.
- The version that runs in the browser is built, and a race is played in it by pressing the buttons on
  the page.

```sh
go test ./...
```

## Where things are

| Folder | Contents |
|---|---|
| `engine` | The order book, order types, auctions and halts |
| `ledger`, `venue`, `journal` | Accounts, position limits, and recording and replaying |
| `sim` | The traders, the share's true value, and the measurements |
| `algo` | Large orders, traded in small pieces |
| `experiment`, `chart` | Repeated runs, statistics, and the results page |
| `live`, `web` | The live market, its API and its page |
| `cmd` | The command line tool and the in-browser build |
| `examples` | A trading strategy to start from, and a bot that trades over HTTP |

[How it works](docs/how-it-works.md) explains the rules, the traders and what the simulation leaves out.

## License

[MIT](LICENSE)
