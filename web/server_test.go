package web

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ramcmishramail-wq/stock-exchange-simulator/internal/format"
	"github.com/ramcmishramail-wq/stock-exchange-simulator/live"
	"github.com/ramcmishramail-wq/stock-exchange-simulator/sim"
)

func start(t *testing.T) *httptest.Server {
	t.Helper()
	cfg, err := sim.NewConfig("normal", 1)
	if err != nil {
		t.Fatal(err)
	}
	s := NewServer(live.New(cfg, nil))
	ctx, stop := context.WithCancel(context.Background())
	done := make(chan error)
	go func() { done <- s.Run(ctx) }()
	srv := httptest.NewServer(s.Handler())
	t.Cleanup(func() {
		srv.Close()
		stop()
		if err := <-done; err != nil {
			t.Error(err)
		}
	})
	return srv
}

func get(t *testing.T, url string) (int, string) {
	t.Helper()
	res, err := http.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	return res.StatusCode, string(b)
}

func post(t *testing.T, url, body string, header ...string) (int, string) {
	t.Helper()
	req, err := http.NewRequest("POST", url, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i+1 < len(header); i += 2 {
		req.Header.Set(header[i], header[i+1])
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(b)
}

func TestPageAndItsFiles(t *testing.T) {
	srv := start(t)
	for path, want := range map[string]string{"/": "<title>Stock exchange simulator", "/app.js": "connect", "/chart.js": "drawChart", "/connect.js": "EventSource", "/style.css": "--ground"} {
		if code, body := get(t, srv.URL+path); code != 200 || !strings.Contains(body, want) {
			t.Errorf("%s: status %d, %q not found", path, code, want)
		}
	}
	if code, _ := get(t, srv.URL+"/nothing"); code != 404 {
		t.Errorf("missing file gave %d", code)
	}
	_, page := get(t, srv.URL)
	_, manifest := get(t, srv.URL+"/manifest.json")
	files := regexp.MustCompile(`(?:href|src)="([^":]+)"`).FindAllStringSubmatch(page, -1)
	icons := regexp.MustCompile(`"src": "([^"]+)"`).FindAllStringSubmatch(manifest, -1)
	if len(files) != 5 || len(icons) != 2 || !json.Valid([]byte(manifest)) {
		t.Errorf("the page names %d files, and the manifest %d icons", len(files), len(icons))
	}
	for _, m := range slices.Concat(files, icons) {
		if code, _ := get(t, srv.URL+"/"+m[1]); code != 200 {
			t.Errorf("%s gave %d", m[1], code)
		}
	}
	// Shared links and their pictures lead to the website, from wherever they come.
	const home = "https://ramcmishramail-wq.github.io/stock-exchange-simulator/"
	for _, want := range []string{`<link rel="canonical" href="` + home + `">`, `"og:url" content="` + home + `"`, `"og:image" content="` + home + `preview.png"`} {
		if !strings.Contains(page, want) {
			t.Errorf("the page lacks %s", want)
		}
	}
}

func TestPageOffersEveryScenario(t *testing.T) {
	page, err := static.ReadFile("static/index.html")
	if err != nil {
		t.Fatal(err)
	}
	_, list, _ := strings.Cut(string(page), `<select id="scenario">`)
	list, _, _ = strings.Cut(list, "</select>")
	var offers []string
	for _, m := range regexp.MustCompile(`<option value="([^"]+)">`).FindAllStringSubmatch(list, -1) {
		offers = append(offers, m[1])
	}
	if names, _ := sim.Scenarios(); !slices.Equal(offers, names) {
		t.Errorf("the page offers %q, but the scenarios are %q", offers, names)
	}
}

// The page names the size of the race before there is one, and its buttons must send
// something that the market understands.
func TestPageAgreesWithTheMarket(t *testing.T) {
	file, err := static.ReadFile("static/index.html")
	if err != nil {
		t.Fatal(err)
	}
	page, srv := string(file), start(t)
	state := func() (s live.Snapshot) {
		t.Helper()
		if _, body := get(t, srv.URL+"/api/state"); json.Unmarshal([]byte(body), &s) != nil {
			t.Fatal(body)
		}
		return s
	}
	buttons := regexp.MustCompile(`data-request='([^']+)'`).FindAllStringSubmatch(page, -1)
	if len(buttons) < 5 {
		t.Errorf("found only %d buttons with a request", len(buttons))
	}
	for _, m := range buttons {
		if code, body := post(t, srv.URL+"/api/do", html.UnescapeString(m[1])); code != 200 {
			t.Errorf("%s: status %d, %s", m[1], code, body)
		}
	}
	levels := regexp.MustCompile(`data-race="([^"]+)"`).FindAllStringSubmatch(page, -1)
	if len(levels) != 2 {
		t.Errorf("found %d levels", len(levels))
	}
	for _, m := range levels {
		if code, body := post(t, srv.URL+"/api/do", `{"op":"race","seed":1,"level":"`+m[1]+`"}`); code != 200 {
			t.Fatalf("%s: status %d, %s", m[1], code, body)
		}
		race := state().Race
		if want := fmt.Sprintf("You each buy %s shares in %d minutes.", format.Thousands(race.Shares), race.Seconds/60); race.Level != m[1] || !strings.Contains(page, want) {
			t.Errorf("in the race %+v the page should say %q", race, want)
		}
	}
}

func TestOrderOverHTTP(t *testing.T) {
	srv := start(t)
	if code, body := post(t, srv.URL+"/api/do", `{"op":"order","side":"sell","type":"market","tif":"gtc","qty":200}`); code != 200 {
		t.Fatalf("%d %s", code, body)
	}
	_, body := get(t, srv.URL+"/api/state")
	var s live.Snapshot
	if err := json.Unmarshal([]byte(body), &s); err != nil {
		t.Fatal(err)
	}
	if s.You.Position != -200 {
		t.Fatalf("position %d, want -200", s.You.Position)
	}
}

func TestBadRequests(t *testing.T) {
	srv := start(t)
	for _, c := range []struct {
		body string
		code int
	}{
		{`not json`, 400},
		{`{"op":"order","colour":"red"}`, 400},
		{`{"op":"order","side":"` + strings.Repeat("x", 5000) + `"}`, 400},
		{`{"op":"order","side":"buy","type":"limit","tif":"gtc","qty":1}`, 422},
	} {
		code, body := post(t, srv.URL+"/api/do", c.body)
		var reply struct{ Error string }
		if code != c.code || json.Unmarshal([]byte(body), &reply) != nil || reply.Error == "" {
			t.Errorf("%.40s: status %d, body %s", c.body, code, body)
		}
	}
	for _, query := range []string{"bar=0", "bar=x", "count=-1"} {
		if code, _ := get(t, srv.URL+"/api/state?"+query); code != 400 {
			t.Errorf("%s: status %d", query, code)
		}
	}
	if code, _ := get(t, srv.URL+"/api/state?bar=1&count=999999999"); code != 200 {
		t.Error("a very large count should be cut down, not refused")
	}
}

func TestOtherWebsitesCannotTrade(t *testing.T) {
	srv := start(t)
	body := `{"op":"order","side":"buy","type":"market","tif":"gtc","qty":100}`
	if code, _ := post(t, srv.URL+"/api/do", body, "Origin", "https://example.com"); code != 403 {
		t.Errorf("a request from another site got status %d", code)
	}
	if code, _ := post(t, srv.URL+"/api/do", body, "Origin", srv.URL); code != 200 {
		t.Errorf("a request from the page itself got status %d", code)
	}
}

func TestStreamMovesWhileOthersTrade(t *testing.T) {
	srv := start(t)
	post(t, srv.URL+"/api/do", `{"op":"speed","speed":60}`)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	var wg sync.WaitGroup
	for range 4 { // several people at once; run with -race
		wg.Go(func() {
			for range 20 {
				post(t, srv.URL+"/api/do", `{"op":"order","side":"buy","type":"market","tif":"gtc","qty":1}`)
			}
		})
	}
	req, _ := http.NewRequestWithContext(ctx, "GET", srv.URL+"/api/stream?bar=30&count=10", nil)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if got := res.Header.Get("Content-Type"); got != "text/event-stream" {
		t.Fatalf("content type %q", got)
	}
	var first, last live.Snapshot
	lines := bufio.NewScanner(res.Body)
	lines.Buffer(nil, 1<<20)
	for n := 0; n < 5 && lines.Scan(); {
		data, ok := strings.CutPrefix(lines.Text(), "data: ")
		if !ok {
			continue
		}
		if err := json.Unmarshal([]byte(data), &last); err != nil {
			t.Fatal(err)
		}
		if n == 0 {
			first = last
		}
		n++
	}
	if last.Time <= first.Time {
		t.Errorf("time went from %d to %d", first.Time, last.Time)
	}
	wg.Wait()
	if _, body := get(t, srv.URL+"/api/state"); !strings.Contains(body, `"position":80,`) {
		t.Error("80 orders for one share should leave a position of 80")
	}
}
