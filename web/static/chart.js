// Draws the candlestick chart on a canvas.

const RIGHT = 62; // room for price labels
const BOTTOM = 22; // room for time labels
const VOLUME = 0.16; // share of the height used by the volume bars

const css = (name) => getComputedStyle(document.documentElement).getPropertyValue(name).trim();
const price = (ticks) => (ticks / 100).toFixed(2);

function niceStep(span, parts) {
  const raw = span / parts;
  const mag = 10 ** Math.floor(Math.log10(raw));
  return Math.max(1, [1, 2, 5, 10].find((m) => m * mag >= raw) * mag);
}

// slot is the width of one bar, and first the slot of the oldest bar. A young
// market gets wider bars, and fills the chart from the right.
function layout(canvas, state, count) {
  const slots = Math.max(state.bars.length, Math.ceil(count / 3));
  return { slot: (canvas.clientWidth - RIGHT) / slots, first: slots - state.bars.length };
}

export function barAt(canvas, state, { count }, x) {
  const { slot, first } = layout(canvas, state, count);
  return state.bars[Math.floor(x / slot) - first];
}

const SCALE = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/";
const glow = document.createElement("canvas");

// drawHeat paints how many shares wait at each price, one pixel per cell, and
// stretches that over the plot.
function drawHeat(g, { heat, bars }, rgb, x, y, slot) {
  if (!heat.cells) return;
  glow.width = bars.length;
  glow.height = heat.rows;
  const ink = glow.getContext("2d");
  const image = ink.createImageData(glow.width, glow.height);
  for (let i = 0; i < heat.cells.length; i++) {
    const column = Math.floor(i / heat.rows), row = heat.rows - 1 - (i % heat.rows);
    const at = 4 * (row * glow.width + column);
    image.data.set(rgb, at);
    image.data[at + 3] = 2.6 * SCALE.indexOf(heat.cells[i]);
  }
  ink.putImageData(image, 0, 0);
  const top = y(heat.low + heat.rows * heat.step - 0.5), bottom = y(heat.low - 0.5);
  g.imageSmoothingEnabled = false;
  g.drawImage(glow, x(0) - slot / 2, top, slot * bars.length, bottom - top);
}

// waitingAt is about how many shares waited near a price at the end of bar i, and how
// many investors have in mind there now.
export function waitingAt({ heat, wishes }, i, at) {
  const row = Math.floor((Math.round(at) - heat.low) / heat.step);
  if (!heat.cells || i < 0 || row < 0 || row >= heat.rows) return null;
  const about = (n) => {
    const round = 10 ** Math.max(0, Math.floor(Math.log10(n || 1)) - 1);
    return Math.round(n / round) * round;
  };
  return {
    shares: about(heat.most * (SCALE.indexOf(heat.cells[i * heat.rows + row]) / 63) ** 2),
    wishes: about(wishes?.[row] ?? 0),
    low: heat.low + row * heat.step, step: heat.step,
  };
}

// drawChart returns the price scale, or nothing if there is nothing to draw yet.
export function drawChart(canvas, state, { bar, count, truth, without, heat, wishes, hover }) {
  const w = canvas.clientWidth, h = canvas.clientHeight, dpr = devicePixelRatio || 1;
  if (!w || !h || !state.bars.length) return;
  if (canvas.width !== Math.round(w * dpr) || canvas.height !== Math.round(h * dpr)) {
    canvas.width = Math.round(w * dpr);
    canvas.height = Math.round(h * dpr);
  }
  const g = canvas.getContext("2d");
  g.setTransform(dpr, 0, 0, dpr, 0, 0);
  g.clearRect(0, 0, w, h);
  g.font = `13px ${getComputedStyle(document.body).fontFamily}`;
  g.textBaseline = "middle";

  const colour = { ink: css("--ink"), soft: css("--soft"), line: css("--line"), buy: css("--buy"), sell: css("--sell"), you: css("--you"), ground: css("--ground") };
  const { slot, first } = layout(canvas, state, count);
  const bars = state.bars;
  const plotW = w - RIGHT;
  const priceH = (h - BOTTOM) * (1 - VOLUME) - 8;

  let lo = Infinity, hi = -Infinity;
  for (const b of bars) {
    const shown = [b.l, b.h, truth && b.x, without && b.w].filter(Boolean);
    lo = Math.min(lo, ...shown);
    hi = Math.max(hi, ...shown);
  }
  const room = Math.max(4, (hi - lo) * 0.08);
  lo -= room;
  hi += room;
  const y = (p) => 6 + ((hi - p) / (hi - lo)) * (priceH - 6);
  const x = (i) => (first + i + 0.5) * slot;

  g.save();
  g.beginPath();
  g.rect(0, 0, plotW, priceH);
  g.clip();
  if (heat) drawHeat(g, state, [122, 142, 255], x, y, slot);
  if (wishes && state.wishes) {
    // Bars that grow from the right edge: buyers below the price, and sellers above.
    const { low, step } = state.heat, longest = Math.max(1, ...state.wishes);
    g.globalAlpha = 0.45;
    state.wishes.forEach((shares, row) => {
      const from = low + row * step, length = (shares / longest) * plotW * 0.3;
      g.fillStyle = from < state.last ? colour.buy : colour.sell;
      g.fillRect(plotW - length, y(from + step - 0.5), length, y(from - 0.5) - y(from + step - 0.5));
    });
  }
  g.restore();

  // Grid and price labels.
  const step = niceStep(hi - lo, Math.max(3, priceH / 60));
  g.lineWidth = 1;
  g.textAlign = "left";
  for (let p = Math.ceil(lo / step) * step; p <= hi; p += step) {
    g.strokeStyle = colour.line;
    g.beginPath();
    g.moveTo(0, Math.round(y(p)) + 0.5);
    g.lineTo(plotW, Math.round(y(p)) + 0.5);
    g.stroke();
    g.fillStyle = colour.soft;
    if (Math.abs(y(p) - y(state.last)) > 16) g.fillText(price(p), plotW + 8, y(p));
  }

  // Time labels, at round times and far enough apart to read.
  const every = [60, 120, 300, 600, 900, 1800, 3600, 7200, 14400].find((s) => (s / bar) * slot >= 64) ?? 28800;
  g.textAlign = "center";
  g.fillStyle = colour.soft;
  bars.forEach((b, i) => {
    if (b.t % every === 0 && x(i) > 24 && x(i) < plotW - 20) {
      g.fillText(`${Math.floor(b.t / 3600)}:${String(Math.floor(b.t / 60) % 60).padStart(2, "0")}`, x(i), h - 9);
    }
  });

  // Candles over volume.
  const body = Math.max(1, Math.min(14, slot - 2));
  const most = Math.max(1, ...bars.map((b) => b.v));
  const base = h - BOTTOM;
  bars.forEach((b, i) => {
    const c = b.c >= b.o ? colour.buy : colour.sell;
    const cx = x(i);
    g.fillStyle = c;
    g.globalAlpha = 0.45;
    const vh = (b.v / most) * (h - BOTTOM) * VOLUME;
    g.fillRect(cx - body / 2, base - vh, body, vh);
    g.globalAlpha = 1;
    g.fillRect(cx - 0.75, y(b.h), 1.5, Math.max(1, y(b.l) - y(b.h)));
    const top = y(Math.max(b.o, b.c));
    g.fillRect(cx - body / 2, top, body, Math.max(1.5, y(Math.min(b.o, b.c)) - top));
  });

  const across = (p, stroke, label) => {
    if (p < lo || p > hi) return;
    g.strokeStyle = stroke;
    g.lineWidth = 1.5;
    g.setLineDash([6, 4]);
    g.beginPath();
    g.moveTo(0, y(p));
    g.lineTo(plotW, y(p));
    g.stroke();
    g.setLineDash([]);
    if (label) {
      g.textAlign = "left";
      g.lineWidth = 4;
      g.strokeStyle = colour.ground;
      g.strokeText(label, 6, y(p) - 10);
      g.fillStyle = colour.ink;
      g.fillText(label, 6, y(p) - 10);
    }
  };
  if (state.band_low) {
    across(state.band_low, colour.soft, `Trading halts below ${price(state.band_low)}`);
    across(state.band_high, colour.soft, `Trading halts above ${price(state.band_high)}`);
  }
  for (const o of state.you.orders) across(o.type === "stop" ? o.stop : o.price, colour.you, `Your ${o.side} order`);

  const line = (value, dash) => {
    g.strokeStyle = colour.ink;
    g.lineWidth = 2;
    g.lineJoin = g.lineCap = "round";
    g.setLineDash(dash);
    g.beginPath();
    bars.forEach((b, i) => { if (b[value]) g.lineTo(x(i), y(b[value])); });
    g.stroke();
    g.setLineDash([]);
  };
  if (truth) line("x", []);
  if (without) line("w", [0, 5]);

  // Tag for the last price.
  const at = Math.min(Math.max(y(state.last), 10), priceH);
  g.fillStyle = colour.ink;
  g.beginPath();
  g.roundRect(plotW + 2, at - 11, RIGHT - 4, 22, 4);
  g.fill();
  g.fillStyle = colour.ground;
  g.textAlign = "left";
  g.fillText(price(state.last), plotW + 8, at);

  if (hover) {
    const i = Math.floor(hover.x / slot) - first;
    if (bars[i]) {
      g.strokeStyle = colour.soft;
      g.lineWidth = 1;
      g.beginPath();
      g.moveTo(x(i), 0);
      g.lineTo(x(i), h - BOTTOM);
      g.stroke();
    }
  }
  return { price: (at) => hi - ((at - 6) / (priceH - 6)) * (hi - lo) };
}
