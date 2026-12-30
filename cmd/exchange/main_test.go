package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func call(t *testing.T, name string, args ...string) (string, error) {
	t.Helper()
	var out bytes.Buffer
	err := commands[name](args, &out)
	return out.String(), err
}

func TestRunThenReplay(t *testing.T) {
	for _, file := range []string{"day.jsonl", "day.jsonl.gz"} {
		path := filepath.Join(t.TempDir(), file)
		text, err := call(t, "run", "--minutes", "10", "--seed", "3", "--journal", path)
		if err != nil {
			t.Fatal(err)
		}
		_, digest, ok := strings.Cut(text, "Session digest ")
		if !ok {
			t.Fatalf("no digest in:\n%s", text)
		}
		digest, _, _ = strings.Cut(digest, "\n")
		text, err = call(t, "replay", path)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(text, digest) || !strings.Contains(text, "matches the recorded session exactly") {
			t.Fatalf("%s: replay said:\n%s", file, text)
		}
	}
}

// A computer may lose power while it records.
func TestReplayOfAJournalCutShort(t *testing.T) {
	for _, file := range []string{"day.jsonl", "day.jsonl.gz"} {
		path := filepath.Join(t.TempDir(), file)
		if _, err := call(t, "run", "--minutes", "5", "--journal", path); err != nil {
			t.Fatal(err)
		}
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Truncate(path, info.Size()/2); err != nil {
			t.Fatal(err)
		}
		if text, err := call(t, "replay", path); err != nil || !strings.Contains(text, "was cut short") || strings.HasPrefix(text, "Replayed 0 ") {
			t.Errorf("%s: %v\n%s", file, err, text)
		}
	}
}

func TestReplayNoticesAnEditedJournal(t *testing.T) {
	path := filepath.Join(t.TempDir(), "day.jsonl")
	if _, err := call(t, "run", "--minutes", "5", "--journal", path); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	b = bytes.Replace(b, []byte(`"q":100`), []byte(`"q":101`), 1)
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := call(t, "replay", path); err == nil {
		t.Fatal("an edited journal replayed without complaint")
	}
}

func TestRunAsJSON(t *testing.T) {
	text, err := call(t, "run", "--minutes", "5", "--scenario", "busy", "--json")
	if err != nil {
		t.Fatal(err)
	}
	var v struct {
		Config  struct{ Scenario string }
		Metrics struct{ Trades int }
		Digest  string
	}
	if err := json.Unmarshal([]byte(text), &v); err != nil {
		t.Fatal(err)
	}
	if v.Config.Scenario != "busy" || v.Metrics.Trades == 0 || len(v.Digest) != 64 {
		t.Fatalf("%+v", v)
	}
}

func TestCompare(t *testing.T) {
	text, err := call(t, "compare", "--days", "2", "--minutes", "5", "normal", "no-makers")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(text, "no-makers") || strings.Contains(text, "NaN") {
		t.Fatal(text)
	}
}

func TestARefusedDayLeavesOldJournalsAlone(t *testing.T) {
	path := filepath.Join(t.TempDir(), "day.jsonl")
	if err := os.WriteFile(path, []byte("yesterday"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := call(t, "run", "--minutes", "1", "--journal", path); err == nil {
		t.Fatal("a day of one minute was accepted")
	}
	if b, _ := os.ReadFile(path); string(b) != "yesterday" {
		t.Error("the journal of another day was overwritten")
	}
}

func TestBadArguments(t *testing.T) {
	for _, args := range [][]string{
		{"run", "--scenario", "nope"},
		{"run", "--minutes", "1"},
		{"run", "--minutes", "20", "--scenario", "flash-crash"}, // over before the crash begins
		{"run", "extra"},
		{"compare", "nope"},
		{"compare", "--days", "0"},
		{"report", "--days", "1"},
		{"replay"},
		{"replay", "/does/not/exist"},
		{"serve", "--addr", "nonsense"},
	} {
		if _, err := call(t, args[0], args[1:]...); err == nil {
			t.Errorf("%v: expected an error", args)
		}
	}
}
