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
| `investors` | Nobody knows what the share is worth. Instead of value traders, 20,000 investors each have a price in mind, and tell nobody. |
| `flash-crash` | Twenty to thirty minutes in, a distressed seller dumps a huge position. Halts are on. |
| `flash-crash-no-halt` | The same crash with trading halts switched off. |
| `flash-crash-blind-halt` | The same crash with halts, but nobody can see the auction price forming. |

## Do trading halts soften a crash?

**In this market, halts made the crash shallower when traders could watch the auction price form, and made the crash deeper when they could not.**

At a random moment from 20 to 30 minutes in, a seller dumps 200,000 shares at market, 2,000 a second. With halts on, a trade more than 2% from the recent average price stops trading for a minute, and an auction then finds a new price. In the last row the traders cannot see the price that auction is heading for, only the last trade.

| | Halts per day | Worst trade below true value (bp) | Seller's average discount (bp) | Typical pricing error, whole day (bp) |
|---|---:|---:|---:|---:|
| No halts | 0.0 ± 0.0 | 480 ± 9 | 174 ± 5 | 26.3 ± 0.5 |
| Halts, auction price visible | 3.3 ± 0.1 | 278 ± 9 | 104 ± 4 | 14.2 ± 0.3 |
| Halts, auction price hidden | 4.3 ± 0.1 | 575 ± 13 | 274 ± 7 | 32.6 ± 0.9 |

Compared day by day with no halts, the worst trade changed by -202 ± 12 bp with a visible auction price and +94 ± 14 bp with a hidden one.

Halts ended 30 ± 4 bp below the true value on average when traders could see the auction price, and 265 ± 10 bp below it when they could not. Without that price, everyone but the value traders has only the last trade to go by, and that was made in the crash.

![The same crash under three sets of rules](images/crash.svg)

Lines stop while trading is halted.

### Does the answer depend on how fast the seller sells?

The same 200,000 shares, sold at different speeds, over the first hour of 40 days. The numbers are the worst trade below true value, in basis points.

| Shares a second | No halts | Halts, auction price visible | Halts, auction price hidden |
|---:|---:|---:|---:|
| 1,000 | 148 ± 7 | 147 ± 7 | 148 ± 7 |
| 2,000 | 480 ± 9 | 278 ± 9 | 575 ± 13 |
| 4,000 | 456 ± 10 | 268 ± 7 | 777 ± 16 |
| 8,000 | 476 ± 14 | 271 ± 8 | 821 ± 16 |

### Does it depend on how many shares are sold?

The same crash with fewer or more shares, still 2,000 a second.

**Halts with a visible auction price made the crash shallower with 100,000, 200,000 and 400,000 shares, and deeper with 800,000.**

| Shares sold | No halts | Halts, auction price visible | Halts, auction price hidden |
|---:|---:|---:|---:|
| 100,000 | 303 ± 6 | 218 ± 3 | 281 ± 6 |
| 200,000 | 480 ± 9 | 278 ± 9 | 575 ± 13 |
| 400,000 | 615 ± 23 | 331 ± 10 | 1,185 ± 38 |
| 800,000 | 1,145 ± 188 | 3,010 ± 121 | 3,781 ± 96 |

The 24 value traders may hold 20,000 shares each, so 480,000 between them. When more than that is sold, nobody is left who would buy because the price is low, and it falls on with halts or without.

### Does it depend on when market makers step away?

A market maker stops quoting for 20 to 60 seconds when the price has moved too far within a minute. For the average maker that is usually 2%. Here they step away sooner, later, or never.

**Halts with a visible auction price always made the crash shallower. With a hidden price they did so in 2 of 4 cases, and made it deeper in 1. Without halts, the crash was deeper when the makers stayed.**

| Makers step away after a move of | No halts | Halts, auction price visible | Halts, auction price hidden |
|---:|---:|---:|---:|
| 1% | 415 ± 16 | 265 ± 3 | 398 ± 15 |
| 2% (usual) | 480 ± 9 | 278 ± 9 | 575 ± 13 |
| 4% | 740 ± 17 | 277 ± 8 | 583 ± 12 |
| Never | 941 ± 33 | 278 ± 8 | 582 ± 12 |

Makers who stay buy from the seller until they may not hold any more. Then they undercut each other to pass the shares on, and the price falls with them. In an average crash without halts, the four of them together held up to 47,775 shares if they never stepped away, and up to 40,820 if they stepped away as usual. Their limit is 48,000.

### What if nobody knows what the share is worth?

Value traders know roughly what the share is worth, so they can tell when it is cheap. In a real market nobody can be sure of that. The `investors` scenario has 20,000 investors in their place, who each wait for a price of their own. [A later part](#why-is-it-only-three-times-in-real-markets) explains them. This is the same crash among them, and one with five times as many shares in the same time.

**Among investors, the crash was much shallower: without halts, the worst trade was 87 bp below the true value, instead of 480 bp. It hardly ever set off a halt, even with five times as many shares (0.2 a day), so these made no clear difference.**

| Shares sold in 100 seconds | No halts | Halts, auction price visible | Halts, auction price hidden |
|---:|---:|---:|---:|
| 200,000 | 87 ± 1 | 87 ± 1 | 87 ± 1 |
| 1,000,000 | 222 ± 4 | 222 ± 4 | 218 ± 6 |

Between them they have far more shares in mind than value traders may hold. So the price does not have to fall far before enough of them buy.

## What does it cost to buy a lot of shares?

**Taking an hour cost 92% less than buying as fast as possible. But the price also moves by itself in that hour. For better or worse, that typically changed the average price by 12 times what the slow order cost.**

Someone wants to buy 100,000 shares, about 1.2% of a day's trading, and begins 30 minutes into the day. One large order is quick, but it uses up the waiting orders and pays more and more. Small orders spread over some time let others step in.

In a real market nobody knows exactly what such an order cost, because nobody can see the same day without it. Here the whole market is copied just before the buying begins, and goes on once with the buyer and once without. The cost is what the buyer paid, fees included, above the price at the same moments without the buyer.

| Time taken | Cost when taking (bp) | Cost when waiting (bp) | Luck (bp) |
|---|---:|---:|---:|
| As fast as possible | 56.2 ± 1.8 | – | 6 |
| 5 minutes | 21.3 ± 0.6 | 17.2 ± 0.8 | 16 |
| 20 minutes | 7.9 ± 0.2 | 5.9 ± 0.2 | 32 |
| 60 minutes | 4.3 ± 0.1 | 2.9 ± 0.1 | 50 |

*Taking* means paying the lowest price that a seller asks. *Waiting* means placing an order at the best price that buyers offer, and paying the seller's price only when the order falls behind its schedule. Over 20 minutes, waiting saved 2.0 ± 0.1 bp.

*Luck* is what the price does by itself in the meantime. It is how far its average over that time typically was from the price at the start, up or down, on the same days without the buyer (one standard deviation).

Even the fastest order took 122 seconds on average. It used up so many waiting orders that it set off 2.0 trading halts, and had to wait for them to end.

![How far buying 100,000 shares pushes the price up](images/large.svg)

When the order over 20 minutes ended, it had pushed the price up by 9.9 ± 0.5 bp. An hour later 2.9 ± 0.6 bp of that was left.

### How much more does a larger order cost?

**Ten times as many shares pushed the price 10.1 ± 1.1 times as far.** In real markets it is about three times: the push grows with the square root of the size, as [a study of every account on the Tokyo Stock Exchange](https://arxiv.org/abs/2411.13965) confirmed. So this market makes very large orders too expensive compared with small ones. Do not use it to guess what a real one would cost.

| Shares bought in 20 minutes | Cost when taking (bp) | Cost when waiting (bp) | Price pushed up by, when taking (bp) |
|---:|---:|---:|---:|
| 30,000 | 2.9 ± 0.1 | 1.6 ± 0.1 | 2.6 ± 0.3 |
| 100,000 | 7.9 ± 0.2 | 5.9 ± 0.2 | 9.9 ± 0.5 |
| 300,000 | 21.0 ± 0.3 | 17.5 ± 0.4 | 26.5 ± 1.6 |

### Why is it only three times in real markets?

**Among investors who keep their price to themselves, ten times as many shares pushed the price 3.8 ± 0.1 times as far. Studies of real markets [found 2.5 to 5 times](https://arxiv.org/abs/1311.6262).**

In the `normal` market, value traders hold the price in its place. They know roughly what the share is worth, and the further the price rises above that, the more they sell. So twice as many shares push it twice as far.

In a real market nobody knows what a share is worth. [Tóth and others](https://arxiv.org/abs/1105.1694) have one explanation for what happens there. Most people who would trade do not show it. They have a price in mind, and wait until the market reaches it. Close to today's price hardly any of them are left, because the market has been there before, and so they have traded. A large order therefore finds few sellers at first, and more and more the further it pushes the price.

The `investors` scenario tests this. It has no value traders, but 20,000 investors. Each has a price in mind, up to 3% away from the market's, at which to buy or sell some 1,500 shares. They tell nobody, look at the market about once a minute, and trade when it has reached that price. They change their mind a little all the time, typically by 0.5% in a day, and after ten days on average they choose another price.

![Most of those who would trade do not show it](images/minds.svg)

Up to 1% above the price, the order book showed 21,097 shares for sale on average, and investors had another 1,458,827 in mind.

The gap around the price was not put there. For this test, 10 markets ran for 10 days without a night, and before the first day nobody had traded. Copies of them showed 4 times a day how far buying 100,000 shares in 20 minutes would push the price, and how far 1,000,000 would.

![Day after day, those with a price close to the market's trade, and the gap appears](images/gap.svg)

On the first day, ten times as many shares pushed the price 6.5 ± 0.4 times as far, and from day 6 on 3.8 ± 0.1 times. So what makes the difference is that few are left close to the price.

If investors never change their mind, it is 1.65 ± 0.02 times. Then nobody new ever waits close to the price, and beyond the gap there are at once as many as anywhere else. A large order runs into them as into a wall.

The `investors` scenario begins as such a market looks after many days.

![With investors, each further share pushes the price less](images/push.svg)

The line for `normal` ends at 300,000 shares, because its value traders cannot sell many more. Each may hold at most 20,000 shares, long or short.

| Shares bought in 20 minutes | `normal` (bp) | `investors` (bp) | Formula (bp) |
|---:|---:|---:|---:|
| 30,000 | 2.6 ± 0.3 | 8.1 ± 0.3 | 19.1 |
| 100,000 | 9.9 ± 0.5 | 23.1 ± 0.8 | 34.4 |
| 300,000 | 26.5 ± 1.6 | 47.1 ± 0.9 | 58.9 |
| 1,000,000 | – | 88.1 ± 1.0 | 106.1 |

The formula comes from [the study of the Tokyo Stock Exchange](https://arxiv.org/abs/2411.13965). It says that an order pushes the price by 0.842 times the range of the day, from its lowest to its highest price, times the order's part of the day's trading to the power of 0.489. That is almost the square root. From 100,000 shares up, the push among investors was 67% to 83% of what this formula gives.

This is still not a copy of a real market. The push grows like the square root only for very large orders: 3.3 times as many shares pushed the price 1.87 ± 0.02 times as far from 300,000 shares on, but 2.86 ± 0.16 times from 30,000 on. The square root of 3.3 is 1.8. [Bucci and others](https://arxiv.org/abs/1811.05230) found both kinds of growth in real markets, but there the square root begins at about 0.1% of a day's trading, and here at about 4%. And market makers lose 23,822 ± 1,729 a day here, which real ones would not put up with.

### How much does that depend on people's habits?

**A lot. With other habits, or another number of investors, ten times as many shares pushed the price 1.7 to 5.8 times as far.**

| Investors | They change their mind in a day by | 100,000 shares push the price by (bp) | 1,000,000 by (bp) | Times as far |
|---:|---:|---:|---:|---:|
| 20,000 | Never | 50.7 ± 1.2 | 83.8 ± 1.5 | 1.65 ± 0.02 |
| 20,000 | 0.5% | 23.1 ± 0.8 | 88.1 ± 1.0 | 3.81 ± 0.10 |
| 20,000 | 1% | 23.0 ± 0.5 | 123.8 ± 0.5 | 5.39 ± 0.10 |
| 10,000 | 0.5% | 59.5 ± 2.9 | 156.2 ± 3.5 | 2.63 ± 0.09 |
| 40,000 | 0.5% | 9.1 ± 0.4 | 53.2 ± 0.6 | 5.83 ± 0.17 |

Nobody knows how much real people change their mind, so the number itself proves little. The more they do, the sooner others wait close to the price again, and the more a large order is like many small ones. The number of investors matters too. With twice as many of them, the same order is only half as large for this market, and small orders push the price almost in proportion to their size.

Half a percent a day and ten days were chosen because the gap then reaches about 1% from the price, as [Donier and others](https://arxiv.org/abs/1412.0141) expect. The number of investors was chosen so that an order costs roughly what the formula says. What the test does show is that a gap around the price makes large orders cheaper per share, and that such a gap appears by itself when people wait for their price.

## Can you beat the computer?

**Yes: the best of these ways to play beat the hard computer in 71% of the races, and the expert in 42%. Without waiting, nobody ever beat either of them.**

In the live view you can race the computer. You both buy 20,000 shares in 10 minutes of the same normal day, each in a market of your own. What counts is what the shares cost extra: what you pay above the price at the same moments without you, fees included. So it does not matter if the price happens to rise.

The easy computer buys a little every second at the price that sellers ask. The hard one waits at the best price until someone sells to it, and pays more only when it is late. The expert does the same, but steps back [while mostly sellers are waiting](#can-a-buyer-use-the-hint).

Here simple ways to play were tried in 120 races each. They press the same buttons that you have.

| What you do | Paid extra | Beats the easy computer | Beats the hard one | Beats the expert |
|---|---:|---:|---:|---:|
| Do nothing, so that everything is bought when time is up | 1,155 ± 32 | 2% | 0% | 0% |
| Buy now, everything | 1,087 ± 21 | 4% | 0% | 0% |
| Buy now, 1,000 every 30 seconds | 659 ± 14 | 53% | 0% | 0% |
| Wait with 5,000, and press again every 20 seconds | 690 ± 31 | 49% | 16% | 8% |
| Wait with 1,000, and press again every 20 seconds | 328 ± 14 | 100% | 49% | 31% |
| The same, but cancel while you are ahead of time | 291 ± 14 | 99% | 71% | 42% |
| The same, but also cancel while mostly sellers are waiting | 384 ± 17 | 94% | 45% | 28% |
| *The easy computer* | 671 ± 12 | – | 0% | 0% |
| *The hard computer* | 342 ± 12 | 100% | – | 25% |
| *The expert computer* | 274 ± 14 | 100% | 74% | – |

The extra is in units of the currency, for shares worth about 2 million. Waiting with 1,000 cost 330 ± 14 less than buying 1,000 now. Waiting with 5,000 cost 362 ± 29 more than with 1,000, because so many shares at a time push the price up. And not running ahead of time saved another 38 ± 9.

Stepping back made the expert 68 ± 9 cheaper than the hard computer. But do not copy it by hand. Someone who looks every 20 seconds stays away too long, still needs many shares when time is up, and paid 93 ± 14 more.

## What market makers change

What a taker pays, the effective spread, splits in two: the realised spread is what the other side keeps after 30 seconds, and price impact is how far the price then moves against them.

| | Quoted spread (bp) | Effective spread (bp) | Realised spread (bp) | Price impact (bp) | Pricing error (bp) |
|---|---:|---:|---:|---:|---:|
| `normal` | 1.67 ± 0.02 | 1.75 ± 0.02 | -0.70 ± 0.05 | 2.45 ± 0.05 | 8.4 ± 0.1 |
| `busy` | 1.82 ± 0.03 | 1.95 ± 0.03 | -5.31 ± 0.08 | 7.26 ± 0.09 | 12.4 ± 0.1 |
| `thin` | 2.34 ± 0.06 | 2.49 ± 0.06 | -0.06 ± 0.08 | 2.55 ± 0.06 | 9.0 ± 0.1 |
| `no-makers` | 6.20 ± 0.05 | 6.31 ± 0.05 | 3.89 ± 0.06 | 2.42 ± 0.05 | 9.4 ± 0.1 |

### Should they listen to their customers?

Some customers know more than a market maker does. So whenever someone buys, the makers raise their prices a little in case the buyer knows something, and whenever someone sells they lower them. Here the makers in the `normal` scenario react more or less strongly than usual.

**Makers earned most when they reacted 2 times as strongly as usual. When they did not react at all, they lost money. With the strongest reaction they earned 86% less than that best result.**

![Market makers must react to their customers, but not too much](images/learning.svg)

| | Makers' profit per day | Quoted spread (bp) | Pricing error (bp) | Excess kurtosis |
|---|---:|---:|---:|---:|
| No reaction | -13,471 ± 1,664 | 2.36 ± 0.03 | 9.7 ± 0.1 | 12.6 ± 1.7 |
| Half as strong | 21,332 ± 633 | 2.10 ± 0.03 | 8.8 ± 0.1 | 8.7 ± 1.1 |
| Usual | 31,154 ± 988 | 1.67 ± 0.02 | 8.4 ± 0.1 | 9.1 ± 1.1 |
| 2 times as strong | 34,102 ± 1,096 | 1.31 ± 0.01 | 8.2 ± 0.1 | 16.2 ± 2.1 |
| 4 times as strong | 25,519 ± 1,285 | 1.30 ± 0.01 | 8.4 ± 0.1 | 48.0 ± 7.6 |
| 8 times as strong | 4,894 ± 1,586 | 1.69 ± 0.03 | 9.1 ± 0.1 | 138.2 ± 19.9 |

Makers who overreact move the price at every trade, whoever made it. The rising kurtosis shows the result: calm most of the time, with sudden jumps.

## Who makes money

Trading is zero-sum: every trader's profit plus the exchange's fees adds up to exactly zero, and the simulator checks this after each run.

![Average profit per day by type of trader](images/profit.svg)

| | Market maker | Value | Momentum | Noise | Institution |
|---|---:|---:|---:|---:|---:|
| `normal` | 31,154 ± 988 | 137,930 ± 13,585 | 7,936 ± 971 | -136,394 ± 3,092 | -49,154 ± 13,025 |
| `busy` | 65,356 ± 1,775 | 296,986 ± 25,526 | 21,780 ± 3,019 | -305,012 ± 7,517 | -88,853 ± 24,251 |
| `thin` | 16,369 ± 585 | 163,131 ± 13,401 | 7,310 ± 949 | -143,538 ± 3,197 | -51,453 ± 12,859 |
| `no-makers` | 0 ± 0 | 195,371 ± 12,061 | 142 ± 981 | -157,744 ± 2,829 | -45,293 ± 11,986 |

## Does it look like a real market?

Real share prices have some well-known habits. Returns here are over ten seconds.

| | Volatility per day (%) | Excess kurtosis | Return autocorrelation, lag 1 | Autocorrelation of return size, lags 1 to 10 | Autocorrelation of trade direction, lags 1 to 10 |
|---|---:|---:|---:|---:|---:|
| `normal` | 1.14 ± 0.01 | 9.1 ± 1.1 | 0.24 ± 0.01 | 0.08 ± 0.00 | 0.05 ± 0.00 |
| `busy` | 2.09 ± 0.02 | 8.4 ± 0.7 | 0.51 ± 0.00 | 0.09 ± 0.00 | 0.11 ± 0.00 |
| `thin` | 1.12 ± 0.02 | 18.3 ± 2.8 | 0.25 ± 0.01 | 0.09 ± 0.00 | 0.06 ± 0.00 |
| `no-makers` | 1.19 ± 0.02 | 54.2 ± 9.1 | 0.14 ± 0.01 | 0.08 ± 0.00 | 0.06 ± 0.00 |

Three habits show up: large moves are more common than a bell curve allows (excess kurtosis above 0), quiet and busy spells cluster, and buys tend to follow buys. The last two are weak, though: an autocorrelation of 1 is a perfect link, and 0 is none. One habit is missing: returns should be close to unpredictable, but here a move tends to continue for some seconds. The next section looks for the reason.

![Price and true value over one day](images/day.svg)

### Does the order book show where the price goes next?

**Yes. When more than nine tenths of the shares waiting at the best prices were for buying, the next move was up in 80% of the cases.**

Real markets give such hints too. [Gould and Bonart](https://arxiv.org/abs/1512.03492) studied ten shares on Nasdaq in 2014. They looked at the order book once between every two moves of the middle price, and worked out how often the next move was up. The same was done here. No trader was changed for it, and none of them looks at how many shares are waiting.

![The waiting orders show where the price is likely to go next](images/book.svg)

The simulated share lies between the two real ones. Microsoft's best prices were 1.3 cents apart on average, close to the smallest step of one cent. So its price mostly moves when the shares on one side run out, and the shorter queue tends to run out first. Google's were 36 cents apart, and there a new order in between can move the price as well. Here they are 1.7 steps apart.

| Waiting shares that are for buying | Looks per day | The next move is up | The price ten seconds later (bp) |
|---|---:|---:|---:|
| 0% to 10% | 821 | 19.4 ± 0.2% | -1.00 ± 0.03 |
| 10% to 20% | 1,783 | 28.1 ± 0.2% | -0.67 ± 0.02 |
| 20% to 30% | 2,305 | 36.0 ± 0.2% | -0.43 ± 0.02 |
| 30% to 40% | 2,154 | 42.4 ± 0.3% | -0.24 ± 0.03 |
| 40% to 50% | 1,933 | 46.7 ± 0.2% | -0.08 ± 0.03 |
| 50% to 60% | 2,786 | 51.5 ± 0.2% | 0.08 ± 0.02 |
| 60% to 70% | 2,473 | 57.8 ± 0.2% | 0.28 ± 0.02 |
| 70% to 80% | 2,014 | 63.2 ± 0.3% | 0.43 ± 0.03 |
| 80% to 90% | 2,155 | 70.9 ± 0.3% | 0.68 ± 0.03 |
| 90% to 100% | 957 | 80.3 ± 0.3% | 1.02 ± 0.04 |

Buying at once and selling at once again costs 2.3 bp, for the spread and two fees. Even in the last row, the price was only 1.0 bp higher after ten seconds. So the hint is real, but too small to pay for a trade of its own.

### Can a buyer use the hint?

**Yes, above all a quick one. Stepping back while mostly sellers were waiting saved 15% of the cost with ten looks a second, but only 3% with a look every 20 seconds.**

Someone who wants to buy anyway does not have to trade twice to use the hint. Here a buyer wants 20,000 shares in 10 minutes, waits at the best price, and pays more only when it is late. That costs 2.08 ± 0.04 bp above the price on the same day without the buyer. If fewer than 30% of the other shares at the best prices are for buying, the price is likely to fall, and the shares will soon be cheaper. So the buyer steps back until the next look. This was tried every 15 minutes on 40 days, always in copies of the same market.

![How much the hint saves a buyer](images/hint.svg)

The price moves every 1.2 seconds on average, so the hint is soon out of date. Whoever steps back because of an old one gives up a place in the queue for nothing. But one look a second was enough: ten did not save clearly more. The expert computer in [the race](#can-you-beat-the-computer) looks ten times a second.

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
| Change in profit per day | 75,376 ± 2,249 | -29,364 ± 1,280 | -88,441 ± 6,370 | -3,532 ± 463 | 27,417 ± 1,067 | 16,190 ± 6,365 | 2,353 ± 67 |

### Can market makers win it back by quoting wider?

**The best they could do was to win back 59% of what they had lost, and the quoted spread rose from 1.79 to 4.66 bp.**

| | Makers' profit per day | Quoted spread (bp) | Effective spread (bp) | Noise traders' profit per day |
|---|---:|---:|---:|---:|
| No fast trader, usual quotes | 31,154 ± 988 | 1.67 ± 0.02 | 1.75 ± 0.02 | -136,394 ± 3,092 |
| Fast trader, usual quotes | 1,790 ± 1,118 | 1.79 ± 0.02 | 1.85 ± 0.02 | -108,977 ± 2,712 |
| Fast trader, quotes 2 times as wide | 16,392 ± 854 | 3.26 ± 0.06 | 3.22 ± 0.06 | -120,640 ± 2,699 |
| Fast trader, quotes 3 times as wide | 19,019 ± 647 | 4.66 ± 0.08 | 4.56 ± 0.08 | -133,445 ± 3,067 |
| Fast trader, quotes 4 times as wide | 15,967 ± 770 | 5.81 ± 0.09 | 5.68 ± 0.09 | -140,815 ± 2,931 |
