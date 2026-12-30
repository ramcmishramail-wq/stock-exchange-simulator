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
| `fast-trader` | One trader learns the true value at once and takes every price that is out of date. |
| `flash-crash` | Twenty to thirty minutes in, a distressed seller dumps a huge position. Halts are on. |
| `flash-crash-no-halt` | The same crash with trading halts switched off. |
| `flash-crash-blind-halt` | The same crash with halts, but nobody can see the auction price forming. |

## Do trading halts soften a crash?

**In this market, halts made the crash shallower. They worked better when traders could watch the auction price form.**

At a random moment from 20 to 30 minutes in, a seller dumps 200,000 shares at market, 2,000 a second. With halts on, a trade more than 2% from the recent average price stops trading for a minute, and an auction then finds a new price. In the last row the traders cannot see the price that auction is heading for, only the last trade.

| | Halts per day | Worst trade below true value (bp) | Seller's average discount (bp) | Typical pricing error, whole day (bp) |
|---|---:|---:|---:|---:|
| No halts | 0.0 ± 0.0 | 941 ± 33 | 389 ± 12 | 65.6 ± 2.7 |
| Halts, auction price visible | 2.9 ± 0.1 | 278 ± 8 | 110 ± 4 | 14.7 ± 0.3 |
| Halts, auction price hidden | 4.3 ± 0.1 | 582 ± 12 | 277 ± 6 | 33.4 ± 0.9 |

Compared day by day with no halts, the worst trade changed by -663 ± 33 bp with a visible auction price and -360 ± 28 bp with a hidden one.

![The same crash under three sets of rules](images/crash.svg)

Lines stop while trading is halted.

### Does the answer depend on how fast the seller sells?

The same 200,000 shares, sold at different speeds, over the first hour of 40 days. The numbers are the worst trade below true value, in basis points.

| Shares a second | No halts | Halts, auction price visible | Halts, auction price hidden |
|---:|---:|---:|---:|
| 1,000 | 148 ± 7 | 147 ± 7 | 149 ± 7 |
| 2,000 | 941 ± 33 | 278 ± 8 | 582 ± 12 |
| 4,000 | 1059 ± 34 | 264 ± 8 | 793 ± 12 |
| 8,000 | 1071 ± 36 | 276 ± 11 | 859 ± 14 |

## What market makers change

What a taker pays, the effective spread, splits in two: the realised spread is what the other side keeps after 30 seconds, and price impact is how far the price then moves against them.

| | Quoted spread (bp) | Effective spread (bp) | Realised spread (bp) | Price impact (bp) | Pricing error (bp) |
|---|---:|---:|---:|---:|---:|
| `normal` | 1.67 ± 0.02 | 1.75 ± 0.02 | -0.70 ± 0.05 | 2.45 ± 0.05 | 8.4 ± 0.1 |
| `busy` | 1.82 ± 0.03 | 1.95 ± 0.03 | -5.31 ± 0.08 | 7.26 ± 0.09 | 12.3 ± 0.1 |
| `thin` | 2.34 ± 0.06 | 2.49 ± 0.06 | -0.06 ± 0.08 | 2.55 ± 0.06 | 9.0 ± 0.1 |
| `no-makers` | 6.20 ± 0.05 | 6.31 ± 0.05 | 3.89 ± 0.06 | 2.42 ± 0.05 | 9.4 ± 0.1 |

### Should they listen to their customers?

Some customers know more than a market maker does. So whenever someone buys, the makers raise their prices a little in case the buyer knows something, and whenever someone sells they lower them. Here the makers in the `normal` scenario react more or less strongly than usual.

**Makers earned most when they reacted 2 times as strongly as usual. When they did not react at all, they lost money. With the strongest reaction they earned 81% less than that best result.**

![Market makers must react to their customers, but not too much](images/learning.svg)

| | Makers' profit per day | Quoted spread (bp) | Pricing error (bp) | Excess kurtosis |
|---|---:|---:|---:|---:|
| No reaction | -13550 ± 1678 | 2.36 ± 0.03 | 9.7 ± 0.1 | 12.5 ± 1.7 |
| Half as strong | 21352 ± 632 | 2.10 ± 0.03 | 8.8 ± 0.1 | 8.8 ± 1.1 |
| Usual | 31160 ± 988 | 1.67 ± 0.02 | 8.4 ± 0.1 | 9.4 ± 1.1 |
| 2 times as strong | 34091 ± 1107 | 1.31 ± 0.01 | 8.2 ± 0.1 | 15.9 ± 2.1 |
| 4 times as strong | 25407 ± 1280 | 1.30 ± 0.01 | 8.5 ± 0.1 | 49.1 ± 7.7 |
| 8 times as strong | 6561 ± 1481 | 1.69 ± 0.03 | 9.2 ± 0.1 | 141.7 ± 20.3 |

Makers who overreact move the price at every trade, whoever made it. The rising kurtosis shows the result: calm most of the time, with sudden jumps.

## Who makes money

Trading is zero-sum: every trader's profit plus the exchange's fees adds up to exactly zero, and the simulator checks this after each run.

![Average profit per day by type of trader](images/profit.svg)

| | Market maker | Value | Momentum | Noise | Institution |
|---|---:|---:|---:|---:|---:|
| `normal` | 31160 ± 988 | 138049 ± 13608 | 7930 ± 971 | -136212 ± 3088 | -49456 ± 13081 |
| `busy` | 65462 ± 1752 | 297171 ± 25602 | 21723 ± 3017 | -305491 ± 7568 | -88607 ± 24302 |
| `thin` | 16369 ± 585 | 163131 ± 13401 | 7310 ± 949 | -143538 ± 3197 | -51453 ± 12859 |
| `no-makers` | 0 ± 0 | 195371 ± 12061 | 142 ± 981 | -157744 ± 2829 | -45293 ± 11986 |

## Does it look like a real market?

Real share prices have some well-known habits. Returns here are over ten seconds.

| | Volatility per day (%) | Excess kurtosis | Return autocorrelation, lag 1 | Autocorrelation of return size, lags 1 to 10 | Autocorrelation of trade direction, lags 1 to 10 |
|---|---:|---:|---:|---:|---:|
| `normal` | 1.14 ± 0.01 | 9.4 ± 1.1 | 0.24 ± 0.01 | 0.08 ± 0.00 | 0.05 ± 0.00 |
| `busy` | 2.09 ± 0.02 | 8.3 ± 0.6 | 0.51 ± 0.00 | 0.09 ± 0.00 | 0.11 ± 0.00 |
| `thin` | 1.12 ± 0.02 | 18.3 ± 2.8 | 0.25 ± 0.01 | 0.09 ± 0.00 | 0.06 ± 0.00 |
| `no-makers` | 1.19 ± 0.02 | 54.2 ± 9.1 | 0.14 ± 0.01 | 0.08 ± 0.00 | 0.06 ± 0.00 |

Three habits show up: large moves are more common than a bell curve allows (excess kurtosis above 0), quiet and busy spells cluster, and buys tend to follow buys. One does not: returns should be close to unpredictable, but here a move tends to continue for some seconds. The next section looks for the reason.

![Price and true value over one day](images/day.svg)

## What one fast trader changes

Perhaps a move continues because news takes time to reach the price: the value traders look only every ten seconds or so, and each has just a rough estimate. To test that, the `fast-trader` scenario adds one trader who learns the true value the moment it changes, as a firm might that watches a related market over a quick connection. It takes every price that is out of date by more than about two basis points.

**With a fast trader, returns became harder to predict: their autocorrelation fell from 0.24 to 0.08. So most of the predictable part was news that had not reached the price yet. The price also stayed closer to the true value.**

| | Return autocorrelation, lag 1 | Pricing error (bp) | Volatility per day (%) | Quoted spread (bp) | Effective spread (bp) |
|---|---:|---:|---:|---:|---:|
| Without | 0.24 ± 0.01 | 8.4 ± 0.1 | 1.14 ± 0.01 | 1.67 ± 0.02 | 1.75 ± 0.02 |
| With one fast trader | 0.08 ± 0.01 | 5.8 ± 0.1 | 1.56 ± 0.01 | 1.79 ± 0.02 | 1.85 ± 0.02 |

### Who pays for it?

![What one fast trader gives to and takes from everyone else](images/speed.svg)

**Value traders pay the most: they live off the same news, but the fast trader gets to the out-of-date prices first. Noise traders lose less than before, because the price they get is closer to the true value.**

| | Fast trader | Market maker | Value | Momentum | Noise | Institution | The exchange (fees) |
|---|---:|---:|---:|---:|---:|---:|---:|
| Change in profit per day | 75445 ± 2243 | -29387 ± 1277 | -88621 ± 6380 | -3534 ± 462 | 27137 ± 1120 | 16609 ± 6398 | 2351 ± 67 |

### Can market makers win it back by quoting wider?

**The best they could do was to win back 59% of what they had lost, and the quoted spread rose from 1.79 to 4.66 bp.**

| | Makers' profit per day | Quoted spread (bp) | Effective spread (bp) | Noise traders' profit per day |
|---|---:|---:|---:|---:|
| No fast trader, usual quotes | 31160 ± 988 | 1.67 ± 0.02 | 1.75 ± 0.02 | -136212 ± 3088 |
| Fast trader, usual quotes | 1773 ± 1116 | 1.79 ± 0.02 | 1.85 ± 0.02 | -109075 ± 2722 |
| Fast trader, quotes 2 times as wide | 16391 ± 853 | 3.26 ± 0.06 | 3.23 ± 0.06 | -120798 ± 2723 |
| Fast trader, quotes 3 times as wide | 19072 ± 660 | 4.66 ± 0.08 | 4.57 ± 0.08 | -133631 ± 3081 |
| Fast trader, quotes 4 times as wide | 15996 ± 777 | 5.81 ± 0.09 | 5.68 ± 0.09 | -140745 ± 2924 |
