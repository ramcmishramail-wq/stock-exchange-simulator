// Package chart draws the static SVG charts used in the results document.
package chart

import (
	"fmt"
	"html"
	"math"
	"strings"

	"github.com/ramcmishramail-wq/stock-exchange-simulator/internal/format"
)

// Colours for up to three series, chosen to stay apart for colour-blind readers.
var Colours = []string{"#257de0", "#f47230", "#00b894"}

const (
	surface = "#ffffff"
	ink     = "#191919"
	muted   = "#666666"
	grid    = "#e4e4e4"
	loss    = "#ec4647"
	font    = "system-ui, -apple-system, 'Segoe UI', sans-serif"

	width      = 860.0
	left       = 64.0
	right      = 24.0
	lineHeight = 360.0
)

// Series is one line. NaN values leave a gap.
type Series struct {
	Name string
	Y    []float64
}

// Lines describes a line chart whose points share evenly spaced x values.
type Lines struct {
	Title, Subtitle string
	X0, DX          float64 // first x value and the step between points
	XTick           float64 // distance between x labels
	XLabel          func(float64) string
	Series          []Series
}

type canvas struct{ strings.Builder }

func (c *canvas) add(format string, args ...any) { fmt.Fprintf(c, format+"\n", args...) }

func (c *canvas) text(x, y float64, size int, fill, anchor, weight, s string) {
	c.add(`<text x="%.1f" y="%.1f" font-size="%d" fill="%s" text-anchor="%s" font-weight="%s">%s</text>`,
		x, y, size, fill, anchor, weight, html.EscapeString(s))
}

func (c *canvas) open(height float64, title, subtitle string) {
	c.add(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %.0f %.0f" font-family="%s" role="img" aria-label="%s">`,
		width, height, font, html.EscapeString(title))
	c.add(`<rect width="100%%" height="100%%" fill="%s"/>`, surface)
	c.text(24, 30, 17, ink, "start", "600", title)
	c.text(24, 50, 13, muted, "start", "400", subtitle)
}

// niceStep returns a round step that splits span into about n parts.
func niceStep(span float64, n int) float64 {
	raw := span / float64(n)
	mag := math.Pow(10, math.Floor(math.Log10(raw)))
	for _, m := range []float64{1, 2, 2.5, 5, 10} {
		if m*mag >= raw {
			return m * mag
		}
	}
	return 10 * mag
}

// SVG renders the chart.
func (l Lines) SVG() string {
	lo, hi, n := math.Inf(1), math.Inf(-1), 0
	for _, s := range l.Series {
		n = max(n, len(s.Y))
		for _, y := range s.Y {
			if !math.IsNaN(y) {
				lo, hi = min(lo, y), max(hi, y)
			}
		}
	}
	if n < 2 || lo > hi {
		return ""
	}
	if lo == hi {
		lo, hi = lo-1, hi+1
	}
	step := niceStep(hi-lo, 5)
	lo, hi = math.Floor(lo/step)*step, math.Ceil(hi/step)*step

	const top, bottom = 88.0, 36.0
	px := func(i float64) float64 { return left + i/float64(n-1)*(width-left-right) }
	py := func(y float64) float64 { return top + (hi-y)/(hi-lo)*(lineHeight-top-bottom) }

	var c canvas
	c.open(lineHeight, l.Title, l.Subtitle)
	x := 24.0
	for i, s := range l.Series {
		c.add(`<line x1="%.1f" x2="%.1f" y1="70" y2="70" stroke="%s" stroke-width="2.5" stroke-linecap="round"/>`, x, x+18, Colours[i])
		c.text(x+25, 74, 13, ink, "start", "400", s.Name)
		x += 25 + 7*float64(len(s.Name)) + 24
	}
	decimals := 0
	for scaled := step; math.Abs(scaled-math.Round(scaled)) > 1e-9 && decimals < 6; decimals++ {
		scaled *= 10
	}
	for k := 0; lo+float64(k)*step <= hi+step/2; k++ {
		y := lo + float64(k)*step
		c.add(`<line x1="%.1f" x2="%.1f" y1="%.1f" y2="%.1f" stroke="%s"/>`, left, width-right, py(y), py(y), grid)
		label := fmt.Sprintf("%.*f", decimals, y)
		if decimals == 0 {
			label = format.Thousands(int64(math.Round(y)))
		}
		c.text(left-8, py(y)+4, 12, muted, "end", "400", label)
	}
	end := l.X0 + l.DX*float64(n-1)
	for v := math.Ceil(l.X0/l.XTick) * l.XTick; v <= end+l.DX/2; v += l.XTick {
		c.text(px((v-l.X0)/l.DX), lineHeight-12, 12, muted, "middle", "400", l.XLabel(v))
	}
	for i, s := range l.Series {
		var path strings.Builder
		pen := "M"
		for j, y := range s.Y {
			if math.IsNaN(y) {
				pen = "M"
				continue
			}
			fmt.Fprintf(&path, "%s%.1f %.1f", pen, px(float64(j)), py(y))
			pen = "L"
		}
		c.add(`<path d="%s" fill="none" stroke="%s" stroke-width="2" stroke-linejoin="round" stroke-linecap="round"/>`, path.String(), Colours[i])
	}
	c.add("</svg>")
	return c.String()
}

// Bar is one row of a Bars chart.
type Bar struct {
	Name  string
	Value float64
	Err   float64 // half-length of the whisker, 0 for none
}

// Bars describes horizontal bars that grow from zero. Negative bars are red, and
// their labels carry the sign.
type Bars struct {
	Title, Subtitle string
	Rows            []Bar
	Label           func(float64) string
}

// SVG renders the chart.
func (b Bars) SVG() string {
	const top, row, thick, names = 72.0, 36.0, 20.0, 170.0
	height := top + row*float64(len(b.Rows)) + 12
	lo, hi := 0.0, 0.0
	for _, r := range b.Rows {
		lo, hi = min(lo, r.Value-r.Err), max(hi, r.Value+r.Err)
	}
	if lo == hi {
		hi = 1
	}
	x0, x1 := names+20, width-right-80
	if lo < 0 {
		x0 += 70 // room for labels left of negative bars
	}
	px := func(v float64) float64 { return x0 + (v-lo)/(hi-lo)*(x1-x0) }

	var c canvas
	c.open(height, b.Title, b.Subtitle)
	for i, r := range b.Rows {
		y := top + row*float64(i)
		mid := y + thick/2
		fill := Colours[0]
		if r.Value < 0 {
			fill = loss
		}
		c.text(24, mid+4, 13, ink, "start", "400", r.Name)
		// Rounded at the end that carries the value, square at zero.
		w := px(r.Value) - px(0)
		round := math.Copysign(min(4, math.Abs(w)), w)
		c.add(`<path d="M%.1f %.1fh%.1fq%.1f 0 %.1f %.1fv%.1fq0 %.1f %.1f %.1fh%.1fz" fill="%s"/>`,
			px(0), y, w-round, round, round, math.Abs(round), thick-2*math.Abs(round), math.Abs(round), -round, math.Abs(round), -(w - round), fill)
		if r.Err > 0 {
			c.add(`<line x1="%.1f" x2="%.1f" y1="%.1f" y2="%.1f" stroke="%s" stroke-width="1.5"/>`, px(r.Value-r.Err), px(r.Value+r.Err), mid, mid, ink)
		}
		if r.Value < 0 {
			c.text(px(r.Value-r.Err)-8, mid+4, 13, ink, "end", "400", b.Label(r.Value))
		} else {
			c.text(px(r.Value+r.Err)+8, mid+4, 13, ink, "start", "400", b.Label(r.Value))
		}
	}
	c.add(`<line x1="%.1f" x2="%.1f" y1="%.1f" y2="%.1f" stroke="%s"/>`, px(0), px(0), top-6, height-14, muted)
	c.add("</svg>")
	return c.String()
}
