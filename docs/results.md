# Results

This page is written by `go run ./cmd/exchange report`. Do not edit it by hand.

Each scenario was run for 40 trading days of 6.25 hours, with seeds 1 to 40. Numbers are averages over the days ± one standard error. One basis point (bp) is a hundredth of a percent.

These are results about simulated traders, not about real markets. The traders' settings were tuned by hand until the `normal` scenario looked reasonable, and the crash was sized so that it sets off the halts. Treat the comparisons between scenarios as the finding, not the levels.

| Scenario | What it is |
|---|---|
| `normal` | A liquid share on an ordinary day. |
| `busy` | Twice the volatility and frequent news. |
| `thin` | One market maker instead of four. |
| `no-makers` | No market makers at all. |
| `flash-crash` | Twenty minutes in, a distressed seller dumps a huge position. Halts are on. |
| `flash-crash-no-halt` | The same crash with trading halts switched off. |
| `flash-crash-blind-halt` | The same crash with halts, but nobody can see the auction price forming. |

## Do trading halts soften a crash?

**In this market, halts made the crash shallower. They worked better when traders could watch the auction price form.**

Twenty minutes in, a seller dumps 200,000 shares at market, 2,000 a second. With halts on, a trade more than 2% from the recent average price stops trading for a minute, and an auction then finds a new price. In the last row the traders cannot see the price that auction is heading for, only the last trade.

| | Halts per day | Worst trade below true value (bp) | Seller's average discount (bp) | Typical pricing error, whole day (bp) |
|---|---:|---:|---:|---:|
| No halts | 0.0 ± 0.0 | 950 ± 30 | 403 ± 11 | 65.6 ± 2.4 |
| Halts, auction price visible | 2.8 ± 0.1 | 263 ± 5 | 107 ± 3 | 14.9 ± 0.3 |
| Halts, auction price hidden | 3.9 ± 0.1 | 565 ± 11 | 276 ± 6 | 32.5 ± 0.8 |

Compared day by day with no halts, the worst trade changed by -687 ± 32 bp with a visible auction price and -384 ± 30 bp with a hidden one.

![The same crash under three sets of rules](images/crash.svg)

Lines stop while trading is halted.

### Does the answer depend on how fast the seller sells?

The same 200,000 shares, sold at different speeds, over the first hour of 40 days. The numbers are the worst trade below true value, in basis points.

| Shares a second | No halts | Halts, auction price visible | Halts, auction price hidden |
|---:|---:|---:|---:|
| 1,000 | 129 ± 5 | 129 ± 5 | 127 ± 5 |
| 2,000 | 950 ± 30 | 263 ± 5 | 565 ± 11 |
| 4,000 | 1047 ± 29 | 261 ± 9 | 776 ± 11 |
| 8,000 | 1060 ± 30 | 247 ± 5 | 872 ± 10 |

## What market makers change

What a taker pays, the effective spread, splits in two: the realised spread is what the other side keeps after 30 seconds, and price impact is how far the price then moves against them.

| | Quoted spread (bp) | Effective spread (bp) | Realised spread (bp) | Price impact (bp) | Pricing error (bp) |
|---|---:|---:|---:|---:|---:|
| `normal` | 1.62 ± 0.02 | 1.69 ± 0.02 | -0.74 ± 0.06 | 2.43 ± 0.06 | 8.2 ± 0.1 |
| `busy` | 1.76 ± 0.03 | 1.89 ± 0.03 | -5.23 ± 0.10 | 7.13 ± 0.10 | 12.1 ± 0.1 |
| `thin` | 2.23 ± 0.06 | 2.37 ± 0.06 | -0.01 ± 0.08 | 2.37 ± 0.06 | 8.6 ± 0.1 |
| `no-makers` | 6.15 ± 0.06 | 6.27 ± 0.06 | 3.87 ± 0.07 | 2.39 ± 0.06 | 9.2 ± 0.1 |

## Who makes money

Trading is zero-sum: every trader's profit plus the exchange's fees adds up to exactly zero, and the simulator checks this after each run.

![Average profit per day by type of trader](images/profit.svg)

| | Market maker | Value | Momentum | Noise | Institution |
|---|---:|---:|---:|---:|---:|
| `normal` | 31035 ± 928 | 146435 ± 10874 | 6574 ± 985 | -132221 ± 3119 | -60381 ± 10712 |
| `busy` | 67187 ± 1907 | 279307 ± 22579 | 19447 ± 3639 | -290493 ± 5977 | -85237 ± 21637 |
| `thin` | 17102 ± 483 | 151209 ± 10190 | 4243 ± 1172 | -132238 ± 3080 | -48558 ± 10483 |
| `no-makers` | 0 ± 0 | 193192 ± 9863 | -1333 ± 1258 | -148924 ± 2470 | -50460 ± 9553 |

## Does it look like a real market?

Real share prices have some well-known habits. Returns here are over ten seconds.

| | Volatility per day (%) | Excess kurtosis | Return autocorrelation, lag 1 | Autocorrelation of return size, lags 1 to 10 | Autocorrelation of trade direction, lags 1 to 10 |
|---|---:|---:|---:|---:|---:|
| `normal` | 1.15 ± 0.01 | 8.2 ± 1.0 | 0.24 ± 0.01 | 0.08 ± 0.00 | 0.05 ± 0.00 |
| `busy` | 2.09 ± 0.02 | 7.7 ± 0.6 | 0.51 ± 0.01 | 0.09 ± 0.00 | 0.10 ± 0.00 |
| `thin` | 1.10 ± 0.02 | 11.9 ± 1.7 | 0.22 ± 0.01 | 0.09 ± 0.00 | 0.06 ± 0.00 |
| `no-makers` | 1.18 ± 0.02 | 48.7 ± 7.5 | 0.13 ± 0.01 | 0.08 ± 0.00 | 0.06 ± 0.00 |

Three habits show up: large moves are more common than a bell curve allows (excess kurtosis above 0), quiet and busy spells cluster, and buys tend to follow buys. One does not: returns should be close to unpredictable, but here a move tends to continue for some seconds, probably because the value traders need time to act on news and nobody in the simulation is fast enough to compete that away.

![Price and true value over one day](images/day.svg)
