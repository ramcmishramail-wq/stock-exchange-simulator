//go:build js && wasm

// Command wasm is the live market compiled for the browser, so that the page can
// run without a server. It adds one object, exchange, to the page.
package main

import (
	"encoding/json"
	"syscall/js"

	"github.com/ramcmishramail-wq/stock-exchange-simulator/live"
	"github.com/ramcmishramail-wq/stock-exchange-simulator/sim"
)

func main() {
	cfg, err := sim.NewConfig("normal", 1)
	if err != nil {
		panic(err)
	}
	market := live.New(cfg, nil)
	js.Global().Set("exchange", map[string]any{
		// advance(seconds) moves the market forward.
		"advance": js.FuncOf(func(_ js.Value, a []js.Value) any {
			market.Advance(a[0].Float())
			return nil
		}),
		// snapshot(barSeconds, count) returns the market as JSON.
		"snapshot": js.FuncOf(func(_ js.Value, a []js.Value) any {
			b, err := json.Marshal(market.Snapshot(int64(a[0].Int()), a[1].Int()))
			if err != nil {
				return `{}`
			}
			return string(b)
		}),
		// request(json) carries out a request and returns an error text, or "".
		"request": js.FuncOf(func(_ js.Value, a []js.Value) any {
			var r live.Request
			if err := json.Unmarshal([]byte(a[0].String()), &r); err != nil {
				return err.Error()
			}
			if err := market.Do(r); err != nil {
				return err.Error()
			}
			return ""
		}),
	})
	select {}
}
