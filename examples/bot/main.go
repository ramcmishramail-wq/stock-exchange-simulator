// Command bot is a small market maker that trades over the simulator's HTTP API.
// Start the market first with "go run ./cmd/exchange serve", then run the bot
// and watch its orders, which are marked as yours, in the browser.
package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log"
	"math"
	"net/http"
	"time"
)

// state is the part of a snapshot the bot needs. Prices are in ticks of 0.01.
type state struct {
	Auction bool `json:"auction"`
	Bids    []struct {
		Price int64 `json:"price"`
	} `json:"bids"`
	Asks []struct {
		Price int64 `json:"price"`
	} `json:"asks"`
	You struct {
		Position int64   `json:"position"`
		Profit   float64 `json:"profit"`
	} `json:"you"`
}

type bot struct {
	url  string
	http http.Client
}

func (b *bot) state() (s state, err error) {
	res, err := b.http.Get(b.url + "/api/state?count=1")
	if err != nil {
		return s, err
	}
	defer res.Body.Close()
	return s, json.NewDecoder(res.Body).Decode(&s)
}

func (b *bot) do(request map[string]any) error {
	body, err := json.Marshal(request)
	if err != nil {
		return err
	}
	res, err := b.http.Post(b.url+"/api/do", "application/json", bytes.NewReader(body))
	if err != nil {
		return err
	}
	defer res.Body.Close()
	var reply struct{ Error string }
	if err := json.NewDecoder(res.Body).Decode(&reply); err != nil {
		return err
	}
	if reply.Error != "" {
		return errors.New(reply.Error)
	}
	return nil
}

func main() {
	url := flag.String("url", "http://127.0.0.1:8080", "where the market is running")
	size := flag.Int64("size", 300, "shares to quote on each side")
	width := flag.Float64("width", 2, "distance of each quote from the middle, in ticks")
	lean := flag.Float64("lean", 1.5, "ticks to shift both quotes for every full quote of position held")
	every := flag.Duration("every", 250*time.Millisecond, "time between quotes")
	flag.Parse()

	b := &bot{url: *url, http: http.Client{Timeout: 5 * time.Second}}
	for tick := 0; ; tick++ {
		s, err := b.state()
		if err != nil {
			log.Fatalf("cannot reach the market: %v", err)
		}
		if tick%20 == 0 {
			fmt.Printf("position %6d   profit %10.2f\n", s.You.Position, s.You.Profit)
		}
		if err := b.do(map[string]any{"op": "cancel-all"}); err != nil {
			log.Print(err)
		}
		if !s.Auction && len(s.Bids) > 0 && len(s.Asks) > 0 {
			// Holding shares makes the bot keener to sell than to buy, so it
			// quotes lower on both sides, and the other way round.
			middle := float64(s.Bids[0].Price+s.Asks[0].Price)/2 - *lean*float64(s.You.Position)/float64(*size)
			for side, price := range map[string]float64{"buy": math.Floor(middle - *width), "sell": math.Ceil(middle + *width)} {
				err := b.do(map[string]any{
					"op": "order", "side": side, "type": "limit", "tif": "gtc",
					"qty": *size, "price": int64(price), "post_only": true,
				})
				if err != nil {
					log.Printf("%s quote refused: %v", side, err)
				}
			}
		}
		time.Sleep(*every)
	}
}
