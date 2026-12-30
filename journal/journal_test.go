package journal_test

import (
	"bytes"
	"errors"
	"math/rand/v2"
	"reflect"
	"strings"
	"testing"

	"github.com/ramcmishramail-wq/stock-exchange-simulator/engine"
	"github.com/ramcmishramail-wq/stock-exchange-simulator/journal"
	"github.com/ramcmishramail-wq/stock-exchange-simulator/venue"
)

// randomSession sends commands that use every field a journal has to keep.
func randomSession(v *venue.Venue, n int) {
	r := rand.New(rand.NewPCG(3, 1))
	for i := range n {
		c := engine.Command{
			Owner: 1 + r.Int32N(6), Side: engine.Buy + engine.Side(r.IntN(2)),
			Price: 980 + r.Int64N(41), Qty: 1 + r.Int64N(80),
		}
		switch r.IntN(9) {
		case 0:
			c.Type = engine.Market
		case 1:
			c.Type, c.Stop = engine.StopLimit, 980+r.Int64N(41)
		case 2:
			c.Display = 1 + r.Int64N(c.Qty)
		case 3:
			c.TIF = engine.IOC
		case 4:
			c.PostOnly = true
		case 5, 6:
			c.Action, c.OrderID = engine.Cancel+engine.Action(r.IntN(2)), uint64(max(1, i-r.IntN(60)))
		case 7:
			c = engine.Command{Action: engine.StartAuction + engine.Action(r.IntN(2))}
		}
		v.Submit(c)
	}
}

func record(t *testing.T) string {
	t.Helper()
	cfg := engine.Config{Reference: 1000, BandBps: 150, OpenInAuction: true}
	var buf bytes.Buffer
	v := venue.New(venue.Config{Engine: cfg}, journal.NewWriter(&buf, cfg))
	randomSession(v, 3000)
	if err := v.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.String()
}

func TestJournalReplays(t *testing.T) {
	text := record(t)
	trades := 0
	res, err := journal.Replay(strings.NewReader(text), func(_ engine.Command, evs []engine.Event) {
		for _, e := range evs {
			if e.Kind == engine.Traded {
				trades++
			}
		}
	})
	if err != nil || !res.Complete {
		t.Fatalf("complete %v, err %v", res.Complete, err)
	}
	if res.Commands != 3000 || trades == 0 {
		t.Fatalf("%d commands, %d trades", res.Commands, trades)
	}
}

func TestJournalNoticesTampering(t *testing.T) {
	lines := strings.Split(record(t), "\n")
	cut := strings.Join(append(append([]string{}, lines[:40]...), lines[41:]...), "\n")
	if _, err := journal.Replay(strings.NewReader(cut), nil); !errors.Is(err, journal.ErrMismatch) {
		t.Fatalf("a missing command went unnoticed: %v", err)
	}
}

func TestJournalCutShort(t *testing.T) {
	text := record(t)
	res, err := journal.Replay(strings.NewReader(text[:len(text)/2]), nil)
	if err != nil || res.Complete || res.Commands == 0 {
		t.Fatalf("%+v, %v", res, err)
	}
	if _, err := journal.Replay(strings.NewReader(`{"format":"something else"}`), nil); err == nil {
		t.Fatal("a file that is not a journal was accepted")
	}
}

// A field that the digest left out could change without anyone noticing.
func TestDigestCoversEveryField(t *testing.T) {
	digest := func(e engine.Event) string {
		d := journal.NewDigest()
		d.Add([]engine.Event{e})
		return d.String()
	}
	seen := map[string]string{digest(engine.Event{}): "nothing"}
	fields := reflect.TypeFor[engine.Event]()
	for i := range fields.NumField() {
		var e engine.Event
		switch v := reflect.ValueOf(&e).Elem().Field(i); {
		case v.CanInt():
			v.SetInt(1)
		case v.CanUint():
			v.SetUint(1)
		default:
			t.Fatalf("this test does not know how to change %s", fields.Field(i).Name)
		}
		d := digest(e)
		if other, ok := seen[d]; ok {
			t.Errorf("changing %s gives the same digest as changing %s", fields.Field(i).Name, other)
		}
		seen[d] = fields.Field(i).Name
	}
}

type brokenDisk struct{ left int }

func (d *brokenDisk) Write(b []byte) (int, error) {
	if d.left -= len(b); d.left < 0 {
		return 0, errors.New("disk full")
	}
	return len(b), nil
}

func TestWriteErrorsAreReported(t *testing.T) {
	v := venue.New(venue.Config{}, journal.NewWriter(&brokenDisk{left: 10_000}, engine.Config{}))
	randomSession(v, 3000)
	if err := v.Close(); err == nil || err.Error() != "disk full" {
		t.Fatalf("got %v", err)
	}
}
