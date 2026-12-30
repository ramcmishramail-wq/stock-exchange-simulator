# HTTP API

`exchange serve` offers the API that its own page uses, on `http://127.0.0.1:8080` by default. There
is no login: anyone who can reach the address can trade in the account called "You". Requests from
other websites are refused.

[`examples/bot`](../examples/bot/main.go) is a small market maker built on it:

```sh
go run ./cmd/exchange serve   # in one terminal
go run ./examples/bot         # in another
```

Prices are whole ticks of 0.01, so 9,995 means 99.95. Times are seconds since the session began.

## Reading the market

| Request | Answer |
|---|---|
| `GET /api/state` | The market now, as JSON |
| `GET /api/stream` | The same, ten times a second, as server-sent events |

Both accept `bar`, the length of a candle in seconds, and `count`, the number of candles.

The main fields of the answer:

| Field | Meaning |
|---|---|
| `time`, `last`, `volume` | Seconds elapsed, last trade price, shares traded |
| `auction`, `halted`, `ends_in` | Whether an auction is running, whether a halt caused it, and the seconds left |
| `indicative`, `blind` | Price and size the running auction would trade now, and whether they are kept secret |
| `bids`, `asks` | The 12 best prices on each side, best first: `price`, `qty`, `orders`, and `yours` |
| `bars` | Candles, oldest first: `t` time, `o` `h` `l` `c` prices, `v` volume, `x` true value, and once you have placed an order `w`, the price without you |
| `heat` | How many shares were waiting at each price at the end of each candle. [`live.Heat`](../live/live.go) explains the format |
| `tape` | The latest trades, newest first |
| `you` | Your `position`, average `entry`, `profit`, `fees`, position `limit`, working `orders` and `large` order |
| `you.without` | The last price in [the same market without your orders](how-it-works.md#the-market-without-you), or 0 if you have not placed any |
| `kinds` | Position, profit, fees and shares traded of each type of trader |

## Doing something

Send JSON to `POST /api/do`. The answer is `{}`, or `{"error": "..."}` with status 422 if the market
refused and 400 if the request could not be read.

| `op` | Other fields | Effect |
|---|---|---|
| `order` | `side`: `buy`, `sell`<br>`type`: `limit`, `market`, `stop`, `stop-limit`<br>`tif`: `gtc`, `ioc`, `fok`<br>`qty`, `price`, `stop`, `display`, `post_only` | Sends an order |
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

```sh
curl http://127.0.0.1:8080/api/do -d '{"op":"order","side":"buy","type":"limit","tif":"gtc","qty":100,"price":9990}'
```
