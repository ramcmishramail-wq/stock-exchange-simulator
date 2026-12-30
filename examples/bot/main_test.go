package main

import (
	"net/http/httptest"
	"testing"

	"github.com/ramcmishramail-wq/stock-exchange-simulator/live"
	"github.com/ramcmishramail-wq/stock-exchange-simulator/sim"
	"github.com/ramcmishramail-wq/stock-exchange-simulator/web"
)

// The bot shows how to use the HTTP API, so it must keep working with it.
func TestBotMakesAMarket(t *testing.T) {
	cfg, err := sim.NewConfig("normal", 1)
	if err != nil {
		t.Fatal(err)
	}
	market := live.New(cfg, nil)
	server := httptest.NewServer(web.NewServer(market).Handler())
	defer server.Close()

	b := &bot{url: server.URL, size: 300, width: 2, lean: 1.5}
	bothSides, most := 0, int64(0)
	for range 600 {
		if _, err := b.quote(); err != nil {
			t.Fatal(err)
		}
		orders := market.Snapshot(30, 1).You.Orders
		if len(orders) == 2 && orders[0].Side != orders[1].Side {
			bothSides++
		}
		market.Advance(0.1) // one second of the market
		most = max(most, market.Snapshot(30, 1).You.Position, -market.Snapshot(30, 1).You.Position)
	}
	s := market.Snapshot(30, 1)
	if bothSides < 500 {
		t.Errorf("it quoted both sides only %d of 600 times", bothSides)
	}
	if most == 0 || most > 10*b.size {
		t.Errorf("its largest position was %d", most)
	}
	if s.You.Fees >= 0 {
		t.Errorf("it paid %.2f in fees, but orders that wait earn a rebate", s.You.Fees)
	}
}

func TestBotReportsRefusals(t *testing.T) {
	cfg, err := sim.NewConfig("normal", 1)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(web.NewServer(live.New(cfg, nil)).Handler())
	b := &bot{url: server.URL, size: 300}
	if err := b.do(map[string]any{"op": "dance"}); err == nil || err.Error() != `unknown request "dance"` {
		t.Errorf("got %v", err)
	}
	server.Close()
	if _, err := b.quote(); err == nil {
		t.Error("it did not notice that the market is gone")
	}
}
