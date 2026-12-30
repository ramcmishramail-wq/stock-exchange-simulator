package engine_test

import (
	"fmt"

	"github.com/ramcmishramail-wq/stock-exchange-simulator/engine"
)

func Example() {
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
	// Output:
	// 200 shares at 10005
	// 200 shares at 10010
}
