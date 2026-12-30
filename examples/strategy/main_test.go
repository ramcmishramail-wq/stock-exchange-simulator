package main

import (
	"os"
	"reflect"
	"regexp"
	"runtime"
	"strings"
	"testing"

	"github.com/ramcmishramail-wq/stock-exchange-simulator/sim"
)

func read(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

const guide = "../../docs/your-own-strategy.md"

// The guide shows commands with their output. Run them all again.
func TestGuideShowsRealOutput(t *testing.T) {
	if testing.Short() {
		t.Skip("plays many days")
	}
	if runtime.GOARCH != "amd64" {
		t.Skip("the numbers in the guide come from an amd64 processor")
	}
	blocks := regexp.MustCompile("(?s)```\n\\$ go run ./examples/strategy ([^\n]*)\n(.*?)```").FindAllStringSubmatch(read(t, guide), -1)
	if len(blocks) != 6 {
		t.Fatalf("found %d commands in the guide", len(blocks))
	}
	for _, b := range blocks {
		var out strings.Builder
		if err := run(strings.Fields(b[1]), &out); err != nil {
			t.Fatal(err)
		}
		if out.String() != b[2] {
			t.Errorf("strategy %s printed\n%s\nbut the guide says\n%s", b[1], out.String(), b[2])
		}
	}
}

func TestGuideShowsTheRealCode(t *testing.T) {
	code := regexp.MustCompile("(?s)```go\n(.*?)```").FindStringSubmatch(read(t, guide))
	program := read(t, "main.go")
	for _, part := range strings.SplitAfter(code[1], "\n}\n") {
		if part = strings.TrimSpace(part); !strings.Contains(program, part) {
			t.Errorf("the program does not contain this part of the guide:\n%s", part)
		}
	}
}

func TestGuideNamesEveryMethod(t *testing.T) {
	text := read(t, guide)
	trader := reflect.TypeFor[*sim.Trader]()
	for i := range trader.NumMethod() {
		if name := trader.Method(i).Name; !strings.Contains(text, "`"+name+"`") {
			t.Errorf("the guide does not mention %s", name)
		}
	}
}
