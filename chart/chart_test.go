package chart

import (
	"encoding/xml"
	"errors"
	"io"
	"math"
	"strconv"
	"strings"
	"testing"
)

func wellFormed(t *testing.T, svg string) {
	t.Helper()
	if svg == "" {
		t.Fatal("empty chart")
	}
	if strings.Contains(svg, "NaN") || strings.Contains(svg, "Inf") {
		t.Fatal("chart contains a number that is not finite")
	}
	d := xml.NewDecoder(strings.NewReader(svg))
	for {
		if _, err := d.Token(); errors.Is(err, io.EOF) {
			return
		} else if err != nil {
			t.Fatal(err)
		}
	}
}

func TestLines(t *testing.T) {
	svg := Lines{
		Title: "Price & value", DX: 1, XTick: 1, XLabel: func(x float64) string { return strconv.Itoa(int(x)) },
		Series: []Series{{"a", []float64{1, 2, math.NaN(), 3, 4}}, {"b", []float64{2, 2, 2, 2, 2}}},
	}.SVG()
	wellFormed(t, svg)
	// The gap must split the first line in two.
	i := strings.Index(svg, `<path d="`)
	if got := strings.Count(svg[i:i+strings.Index(svg[i:], "/>")], "M"); got != 2 {
		t.Fatalf("line has %d parts, want 2", got)
	}
	wellFormed(t, Lines{DX: 1, XTick: 1, XLabel: func(float64) string { return "" }, Series: []Series{{"flat", []float64{5, 5}}}}.SVG())
}

func TestBars(t *testing.T) {
	wellFormed(t, Bars{
		Title: "Profit", Label: func(v float64) string { return strconv.Itoa(int(v)) },
		Rows: []Bar{{"up", 10, 1}, {"down", -5, 2}, {"nothing", 0, 0}},
	}.SVG())
}

func TestNiceStep(t *testing.T) {
	for span, want := range map[float64]float64{10: 2, 1: 0.2, 7: 2, 0.4: 0.1, 1200: 250} {
		if got := niceStep(span, 5); math.Abs(got-want) > 1e-12 {
			t.Errorf("niceStep(%v) = %v, want %v", span, got, want)
		}
	}
}
