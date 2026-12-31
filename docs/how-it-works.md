# How it works

```mermaid
flowchart LR
  T[Simulated traders] --> V
  U[You, in the browser] --> V
  V["Venue<br/>position limits"] --> J[(Journal)]
  V --> E["Matching engine<br/>order book, stops, auctions"]
  E -- events --> L["Ledger<br/>positions, cash, fees"]
  E -- events --> S[Live view]
  E -- events --> M[Measurements]
```

Every order takes the same path, whoever sent it. The engine handles one command at a time and
answers with events: accepted, traded, cancelled and so on. Everything else listens to those
events.

## The matching engine

The engine has no clock, no randomness and no threads. The same commands always give the same
events. Prices are whole ticks of 0.01 and sizes are whole shares.

**Priority.** The best price trades first. At one price, the oldest order trades first.

| Order | What it does |
|---|---|
| Limit | Trades at its price or better, then waits in the book |
| Market | Trades at any price. What cannot trade is cancelled |
| Stop | Becomes a market order once the stop price trades |
| Stop limit | Becomes a limit order once the stop price trades |
| Immediate or cancel (`ioc`) | A limit order that never waits in the book |
| Fill or kill (`fok`) | Trades completely at once, or not at all |
| Post-only | Refused if it would trade at once |
| Iceberg (`display`) | Shows only part of its size. Each time that part is used up, the next part joins the back of the queue |

**Changing an order.** Making an order smaller at the same price keeps its place in the queue. Any
other change sends it to the back, as a new order would be.

**Trading with yourself.** If your new order would meet your own resting order, the resting one is
cancelled. This does not apply in auctions.

**Stops.** Stops that a trade sets off run oldest first, after the order that set them off has
finished. Their own trades can set off more.

### Auctions

The market opens and closes with an auction. Orders collect without trading, and then everything
that can trade does so at one price. That price is chosen by these rules, in order:

1. the price that trades the most shares;
2. the price that leaves the smallest imbalance between buyers and sellers;
3. if buyers are left over at every remaining price, the highest one; if sellers are, the lowest;
4. the price closest to the reference price.

### Trading halts

The reference price is the average trade price of the last five minutes, updated every 30 seconds.
A trade more than 2% away from it does not happen. Instead, trading stops, an auction runs for 60
seconds, and its price becomes the new reference. While an auction runs, only plain limit orders
and stops are accepted, and stops wait until trading reopens.

### Inside the book

Each side is a sorted list of price levels with the best price last, because that is where nearly
everything happens. Each level is a linked list of orders, and a map finds an order by its ID. So
cancelling a waiting order takes constant time unless it empties a price level.

## Money

Money is stored as whole millionths of a tick, so a fee of one part per million on one share is
exact and no money is ever rounded away. Two sums must therefore be exactly zero at all times: all
positions, and all cash plus the exchange's fee income. Tests check this after every command.

Someone whose order was waiting in the book earns 0.2 basis points of the trade. Whoever trades with
them pays 0.3. Auction trades are free.

Every account starts at zero and can go short. A position limit, checked before an order reaches the
engine, counts working orders as if they had all traded.

## The journal

With `--journal`, every command is written to a file, and the file ends with a SHA-256 digest of all
events. `exchange replay` feeds the commands to a new engine and compares the digests, so a change to the
engine that alters a single event is noticed. A journal that was cut short, by a power failure for example,
can be replayed as far as it goes.

Replaying a journal gives the same result on any computer, because it only uses whole numbers. The
simulated traders use floating point, so the same seed gives the same day on the same kind of
processor, but not always across different kinds. In the browser it is the same day for everyone, because
WebAssembly calculates in the same way on every processor.

## The simulated traders

Time moves in steps of a tenth of a second. In each step the traders act one after another in a random
order. The share has a true value that wanders and sometimes jumps on news. The value traders have a
rough idea of it, the fast trader knows it, and nobody else does. Investors only hear the news.

| Trader | Count | What it does |
|---|---:|---|
| Market maker | 4 | Quotes five prices on each side. Raises its estimate when others buy and lowers it when they sell, leans its quotes against its own position, and quotes wider when the price is jumpy. Stops quoting for 20 to 60 seconds after a move of 1% to 3% within a minute |
| Value | 24 | Has its own imperfect estimate of the true value, buys below it and sells above it, and wants a better price when the market is jumpy |
| Momentum | 16 | Follows the difference between a fast and a slow average of the price, with a stop order for protection |
| Noise | 60 | Buys and sells at random |
| Institution | 3 | Works large orders over 5 to 20 minutes with icebergs, and crosses the spread when it falls behind schedule |
| Fast trader | 1, only in `fast-trader` | Learns the true value the moment it changes, takes every price that is out of date, and lets go of its position at the best price |
| [Investor](#investors) | 20,000, only in `investors` | Has a price in mind, tells nobody, and trades when the market reaches it |

The news and every trader have their own random numbers, which depend only on the seed. So two
scenarios with the same seed have the same news and the same traders, apart from what the scenario
changes, and can be compared day by day.

### Investors

In a real market nobody knows what a share is worth. The `investors` scenario takes that seriously: it has
no value traders, and 20,000 investors in their place.

- Each has a price in mind, up to 3% above or below the market's, at which to sell or buy some 1,500 shares.
- They tell nobody. They place no order that waits, so the order book does not show them.
- About once a minute an investor looks at the market, and trades at once if it has reached that price. In an
  auction they place an order instead, and take back what has not traded.
- News that changes what the share is worth changes the price in mind as much. Besides that, everyone changes
  their mind a little all the time, typically by 0.5% in a day.
- After ten days on average they choose another price, close to what the market's is by then.

Hardly anyone has a price in mind that is close to the market's, because the market has been there and they
have traded. There are more and more of them the further away you look. A market in which nobody has traded
before gets this shape by itself within some days, and then keeps it. The scenario begins as if that had
already happened. [The results](results.md#why-is-it-only-three-times-in-real-markets) show what it does to
large orders. In the live view, bars at the right edge of the chart show how many shares investors have in
mind at each price.

### Large orders

An order for many shares is cheaper in small pieces, and package `algo` cuts it up. The same number of
shares falls due every second:

- **An impatient order** takes what is due at once, at the best price on the other side.
- **A patient order** waits at the best price on its own side, with up to a minute's worth of shares more
  than are due. It keeps its place in the queue for as long as that is the best price and at least half of
  what should be waiting is still there. Only what is more than a minute late is taken from the other side.
- **A patient order that watches** also looks who else is waiting, as often as you like. If less than 30% of
  the others' shares at the two best prices are on its own side, it steps back until the next look. The price
  is [likely to move its way](results.md#does-the-order-book-show-where-the-price-goes-next).

All of them wait while an auction runs, and trade whatever is left when their time is up.
[The results](results.md#what-does-it-cost-to-buy-a-lot-of-shares) show what this saves.

### The market without you

A running market can be copied, with everything in it. Two copies that get the same orders stay the same down
to the last event, so a copy shows what would have happened if someone had acted differently.
[The results](results.md#what-does-it-cost-to-buy-a-lot-of-shares) use that to measure what a large order costs.

The live view makes such a copy just before your first order, and plays it on without you. The dotted line in
the chart shows the price in it. In a real market nobody can see that. It can only be estimated.

A small gap between the two prices is not always your doing. One order can change who trades first, and
after that the two days drift a little apart by chance.

### The race

You and the computer each buy 20,000 shares in 10 minutes. It is the same day for both, but each trades in a
market of their own. So you see the same news, and neither gets in the other's way.

The score is what the shares cost extra. For every trade, that is the difference between its price and the
middle price in the market without you at that moment, plus the fees. If the price happens to rise while you
wait, that middle price rises as well, so bad luck with the price does not count.

When time is up, your waiting orders are cancelled. Shares that are still missing are bought at once, and
shares that you have too many of are sold at once.

The easy computer is an impatient [large order](#large-orders), and the hard one is a patient one. The expert
is a patient one that watches who else is waiting, ten times a second.
[The results](results.md#can-you-beat-the-computer) show which simple ways to play beat them, and how often.

During a race the true value is hidden, nobody can release news, and you have to spread your order over time
yourself.

A link can hold a race, such as
[`?race=hard-3&paid=222`](https://ramcmishramail-wq.github.io/stock-exchange-simulator/?race=hard-3&paid=222).
It opens the day with seed 3 against the hard computer, and someone who paid 222 extra. "Challenge a friend"
makes such a link after a race.

### Your own traders

You can add traders with [a strategy of your own](your-own-strategy.md). To trade from outside the
program, use the [HTTP API](api.md).

## What it leaves out

- There is one share and one exchange, so nothing competes on price elsewhere.
- Time moves in tenths of a second, and the fast trader has no rivals. Real firms race each other by
  microseconds.
- Traders do not learn or change their strategy, and no one goes bankrupt.
- The settings were tuned by hand to look plausible. They were not fitted to data from a real market.
