# HTTP API

`exchange serve` offers the API that its own page uses, on `http://127.0.0.1:8080` by default. There
is no login: anyone who can reach the address can trade in the account called "You". Requests from
other websites are refused.

[`examples/bot`](../examples/bot/main.go) is a small market maker built on it:

```sh
go run ./cmd/exchange serve   # in one terminal
go run ./examples/bot         # in another
```

Prices are ticks of 0.01, so 9,995 means 99.95. Profits and fees are in the currency itself, so 1 is as
much as 100 ticks. Times are seconds since the session began.

## Reading the market

| Request | Answer |
|---|---|
| `GET /api/state` | The market now, as JSON |
| `GET /api/stream` | The same, ten times a second, as server-sent events |

Both accept `bar`, the length of a candle in seconds (a multiple of 5; without it, 30), and `count`, the
number of candles (at most 500; without it, 90).

| Field | Meaning |
|---|---|
| `time`, `last`, `volume` | Seconds elapsed, last trade price, shares traded |
| `start` | The closing price of the day before |
| `scenario`, `seed` | Which market this is |
| `speed`, `paused` | Simulated seconds per real second, and whether the clock stands still |
| `auction`, `halted`, `ends_in` | Whether an auction is running, whether a halt caused it, and the seconds left |
| `indicative`, `blind` | The `price` and `qty` that the running auction would trade now, with the `imbalance` (shares wanted minus shares offered), and whether they are kept secret |
| `band_low`, `band_high`, `halts` | The prices beyond which trading halts, or 0 if it never does, and the number of halts so far |
| `bids`, `asks` | The 12 best prices on each side, best first: `price`, `qty`, the number of `orders`, and how many shares are `yours` |
| `buyers` | The part of the shares at the two best prices that is for buying, from 0 to 1, not counting yours |
| `bars` | Candles, oldest first: `t` time, `o` `h` `l` `c` prices, `v` volume, `x` true value (0 during a race), and once you have placed an order `w`, the price without you |
| `heat` | How many shares were waiting at each price at the end of each candle: `low`, `step`, `rows`, `most` and `cells`. [`live.Heat`](../live/live.go) explains the format |
| `wishes` | How many shares [investors](how-it-works.md#investors) would trade in each row of `heat`, from the lowest price up, or null if there are none |
| `tape` | The latest trades, newest first: `id`, `t` time, `p` price, `q` shares, `s` who traded at once (`buy` or `sell`, or `none` in an auction), and `y` if you took part |
| `notes` | What happened to your orders, newest first: `id`, `t` time and `text` |
| `kinds` | For each `kind` of trader: the number of `traders`, and their `position`, `profit`, `fees` paid and `volume` |
| `fees` | What the exchange has earned |
| `you` | Your `position`, average `entry` price, `profit`, `fees` paid, position `limit`, working `orders` and `large` order |
| `you.orders` | The `id`, `side`, `type`, `price`, `stop` price and open `qty` of each |
| `you.large` | Its `side`, `qty`, the shares `done`, their `average` price and the seconds left (`ends_in`), or null if there is none |
| `you.without` | The last price in [the same market without your orders](how-it-works.md#the-market-without-you), or 0 if you have not placed any |
| `you.bid`, `you.ask` | The best prices at which anyone else waits to buy and to sell, or 0 |
| `race` | [The race](how-it-works.md#the-race) you are in, or null: its `level`, how many `shares` to buy in how many `seconds`, and the seconds left (`ends_in`). When it is over, the `result` is `won`, `lost` or `tied`, and unless you won there is a `tip`. `won` and `played` count your races at this level |
| `race.you`, `race.rival` | For you and for the computer, the `shares` bought so far and what they cost `extra` |

## Doing something

Send JSON to `POST /api/do`. The answer is `{}`, or `{"error": "..."}` with status 422 if the market
refused and 400 if the request could not be read. How an order went is in `notes`.

| `op` | Other fields | Effect |
|---|---|---|
| `order` | `side`: `buy`, `sell`<br>`type`: `limit`, `market`, `stop`, `stop-limit`<br>`tif`: `gtc`, `ioc`, `fok`<br>`qty`, `price`, `stop`, `display`, `post_only` | Sends an order |
| `wait` | `side`, `qty` | Makes your limit orders on one side add up to so many shares at the best price of the others. Orders that are there already keep their place in the queue, and those at other prices are cancelled |
| `large` | `side`, `qty`, `seconds`, `patient` | Trades [a large order](how-it-works.md#large-orders) in small pieces over some seconds, at most four hours. You can have one at a time |
| `cancel` | `id` | Cancels one of your orders |
| `cancel-large` | | Cancels what is left of your large order |
| `cancel-all` | | Cancels everything you have working |
| `flatten` | | Cancels everything and closes your position at market |
| `speed` | `speed`, up to 120 | Simulated seconds per real second |
| `pause` | `paused` | Stops or restarts the clock |
| `news` | `bps` | Moves the true value by some basis points |
| `dump` | | Makes a distressed seller sell 200,000 shares |
| `reset` | `scenario`, `seed` | Starts a new market |
| `race` | `level`: `easy`, `hard`, `expert`<br>`seed` | Starts a new market with a race in it. The clock stands still until you send `pause` with `"paused": false` |
| `leave-race` | | Ends the race. The market goes on |

```sh
curl http://127.0.0.1:8080/api/do -d '{"op":"order","side":"buy","type":"limit","tif":"gtc","qty":100,"price":9990}'
```
