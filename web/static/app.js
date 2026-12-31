import { connect } from "./connect.js";
import { drawChart, barAt, waitingAt } from "./chart.js";

const $ = (id) => document.getElementById(id);
const view = { bar: 30, count: 90 };
let state; // the latest snapshot
let hover = null; // pointer position over the chart
let shown = false; // whether the first snapshot is on screen

// --- Formatting -------------------------------------------------------------

const money = (x, digits = 2) => {
  const text = Math.abs(x).toLocaleString("en", { minimumFractionDigits: digits, maximumFractionDigits: digits });
  return x < 0 && /[1-9]/.test(text) ? `−${text}` : text;
};
const signed = (x, digits) => (x > 0 ? "+" : "") + money(x, digits);
const price = (ticks) => (ticks / 100).toFixed(2);
const whole = (n) => money(n, 0);
const pad = (n) => String(n).padStart(2, "0");
const clock = (s) => `${Math.floor(s / 3600)}:${pad(Math.floor(s / 60) % 60)}:${pad(s % 60)}`;

const set = (el, text) => { if (el.textContent !== text) el.textContent = text; };

function make(tag, props = {}, ...children) {
  const el = Object.assign(document.createElement(tag), props);
  el.append(...children);
  return el;
}

// --- Talking to the market ----------------------------------------------------

const market = connect(view, (next) => { state = next; render(); }, (message) => {
  if (message) {
    $("state").textContent = message;
    $("state").className = "stopped";
    set($("news"), message.split(":")[0]); // without numbers that keep changing
  }
});

// request asks the market for something, and shows why if it refuses.
async function request(body, place = "error") {
  const error = await market.request(body);
  $(place).textContent = error && error[0].toUpperCase() + error.slice(1) + (/[.?!]$/.test(error) ? "" : ".");
  return !error;
}

// --- Rows that are reused, so that updating ten times a second stays cheap ----

const DEPTH = 12;
function bookRows(body, side) {
  return Array.from({ length: DEPTH }, (_, i) => {
    const row = make("tr", { className: i >= 6 ? "deep" : "" }, make("td"), make("td"), make("td"));
    row.addEventListener("click", () => {
      const level = state?.[side][i];
      if (!level) return;
      if (["market", "large"].includes($("type").value)) $("type").value = "limit";
      $($("type").value === "stop" ? "stop" : "price").value = price(level.price);
      showFields();
    });
    side === "asks" ? body.prepend(row) : body.append(row);
    return row;
  });
}
const askRows = bookRows($("asks"), "asks");
const bidRows = bookRows($("bids"), "bids");
const tapeRows = Array.from({ length: 16 }, () => {
  const row = make("tr", {}, make("td"), make("td"), make("td"));
  $("tape").append(row);
  return row;
});

function renderBook() {
  const most = Math.max(1, ...state.asks.map((l) => l.qty), ...state.bids.map((l) => l.qty));
  for (const [rows, levels] of [[askRows, state.asks], [bidRows, state.bids]]) {
    rows.forEach((row, i) => {
      const level = levels[i];
      set(row.cells[0], level ? price(level.price) : "");
      set(row.cells[1], level ? whole(level.qty) : "");
      set(row.cells[2], level ? String(level.orders) : "");
      row.style.setProperty("--size", level ? `${(level.qty / most) * 100}%` : "0%");
      row.classList.toggle("mine", !!level?.yours);
      row.title = level?.yours ? `${whole(level.yours)} of these are yours` : "";
    });
  }
  const { bids, asks, indicative } = state;
  let text = "No spread: one side is empty";
  let buyers = null;
  if (state.auction) {
    text = indicative.qty ? `Auction would trade ${whole(indicative.qty)} at ${price(indicative.price)}` : "No auction price yet";
    if (state.blind) text = "The auction price is hidden";
  } else if (bids.length && asks.length) {
    text = `Spread ${price(asks[0].price - bids[0].price)}`;
    buyers = Math.round(100 * state.buyers);
  }
  set($("spread"), text);
  const gap = $("gap");
  gap.classList.toggle("lean", buyers !== null);
  gap.style.setProperty("--buyers", `${buyers}%`);
  gap.title = buyers === null ? "" : `${buyers}% of the shares that others have waiting at the best prices are for buying`;
}

function renderTape() {
  tapeRows.forEach((row, i) => {
    const t = state.tape[i];
    row.className = t ? `${t.s}${t.y ? " yours" : ""}` : "";
    set(row.cells[0], t ? clock(t.t) : "");
    set(row.cells[1], t ? price(t.p) : "");
    set(row.cells[2], t ? whole(t.q) : "");
  });
}

function renderKinds() {
  const rows = state.kinds.map((k) => ({ name: k.traders > 1 ? `${k.kind} (${whole(k.traders)})` : k.kind, position: k.position, profit: k.profit }));
  rows.push({ name: "Exchange fees", position: null, profit: state.fees });
  const body = $("kinds");
  while (body.rows.length > rows.length) body.deleteRow(-1);
  while (body.rows.length < rows.length) {
    body.append(make("tr", {}, make("td"), make("td"), make("td", { className: "wide" }, make("div", { className: "pl" }, make("i"), make("b")))));
  }
  const most = Math.max(1, ...rows.map((r) => Math.abs(r.profit)));
  rows.forEach((r, i) => {
    const row = body.rows[i];
    set(row.cells[0], r.name);
    set(row.cells[1], r.position === null ? "" : whole(r.position));
    const pl = row.cells[2].firstChild;
    const [bar, label] = pl.children;
    const loss = r.profit < 0;
    const width = (Math.abs(r.profit) / most) * 50;
    pl.classList.toggle("loss", loss);
    bar.style.cssText = loss ? `right:50%;width:${width}%` : `left:50%;width:${width}%`;
    // The label sits on the empty side of zero, where it never meets the bar.
    label.style.cssText = loss ? "left:calc(50% + 8px)" : "right:calc(50% + 8px)";
    set(label, signed(r.profit, 0));
  });
}

let shownOrders = "";
let shownNotes = -1;

function renderAccount() {
  const { you } = state;
  set($("profit"), signed(you.profit));
  set($("position"), whole(you.position));
  set($("entry"), you.position ? (you.entry / 100).toFixed(2) : "–");
  set($("fees"), money(you.fees));

  $("effect").hidden = $("ghost").hidden = !you.without;
  if (you.without) set($("effect"), `Without your orders the price would now be ${you.without === state.last ? "the same" : `${price(you.without)} instead of ${price(state.last)}`}.`);

  const { large } = you;
  $("large").hidden = !large;
  if (large) {
    const done = large.done ? `${whole(large.done)} done at ${price(large.average)}` : "none done yet";
    set($("large").firstElementChild, `${large.side === "buy" ? "Buying" : "Selling"} ${whole(large.qty)}: ${done}, ${clock(large.ends_in)} left`);
    $("large").style.setProperty("--done", `${(large.done / large.qty) * 100}%`);
  }
  const key = JSON.stringify([you.orders, !large]);
  if (key !== shownOrders) {
    shownOrders = key;
    $("orders").replaceChildren(...you.orders.map((o) => {
      const at = { limit: ` at ${price(o.price)}`, stop: ` if it trades at ${price(o.stop)}`, "stop-limit": ` at ${price(o.price)} once it trades at ${price(o.stop)}` }[o.type] ?? "";
      const text = `${o.side === "buy" ? "Buy" : "Sell"} ${whole(o.qty)}${at}`;
      const cancel = make("button", { type: "button", textContent: "Cancel", onclick: () => request({ op: "cancel", id: o.id }) });
      cancel.setAttribute("aria-label", `Cancel: ${text}`);
      return make("li", {}, make("span", { textContent: text }), cancel);
    }));
    if (!you.orders.length && !large) $("orders").append(make("li", { className: "empty", textContent: "None" }));
  }
  const newest = state.notes[0]?.id ?? 0;
  if (newest !== shownNotes) {
    shownNotes = newest;
    $("notes").replaceChildren(...state.notes.map((n) => make("li", {}, make("time", { textContent: clock(n.t) }), n.text)));
    if (!newest) $("notes").append(make("li", { className: "empty", textContent: "Your fills will show here" }));
  }
}

// --- The race -----------------------------------------------------------------

const minutes = (s) => `${Math.floor(s / 60)}:${pad(s % 60)}`;
const plural = (n, word) => `${n} ${word}${n === 1 ? "" : "s"}`;
const lot = () => Number(document.querySelector("[name=lot]:checked").value);
const missing = () => Math.max(0, state.race.shares - state.race.you.shares);
const waiting = () => state.you.orders.filter((o) => o.side === "buy" && o.type === "limit");
const total = (orders) => orders.reduce((sum, o) => sum + o.qty, 0);

// outcome says who won, in one sentence.
function outcome({ result, you, rival }) {
  if (!result) return "";
  const winner = { won: "You win", lost: "The computer wins", tied: "It is a tie" }[result];
  return `${winner}: you paid ${whole(you.extra)} extra, and the computer ${whole(rival.extra)}.`;
}

// What the computer does at each level, from the easiest up.
const rivals = {
  easy: "It buys a little every second, at the price that sellers ask.",
  hard: "It waits until someone sells to it.",
  expert: "It waits until someone sells to it, but steps back while mostly sellers are waiting. It checks that ten times a second.",
};
const names = Object.keys(rivals);
// another is a harder computer if you won, and an easier one if not.
const another = ({ level, result }) => names[names.indexOf(level) + (result === "won" ? 1 : -1)];

// A link from a friend asks for a race on the day that the friend played, such as
// ?race=hard-4711&paid=222. They paid so much extra.
const link = new URLSearchParams(location.search);
const [, level, day] = new RegExp(`^(${names.join("|")})-(\\d{1,15})$`).exec(link.get("race")) ?? [];
const friend = level && { level, seed: Number(day), paid: /^-?\d{1,7}$/.test(link.get("paid")) ? Number(link.get("paid")) : null };
const dared = () => friend?.paid != null && friend.level === state.race.level && friend.seed === state.seed;

function comparison({ you }) {
  const text = `The friend who sent you this day paid ${whole(friend.paid)} extra`, more = Math.round(you.extra) - friend.paid;
  return text + (more < 0 ? ", so you did better." : more ? ", which is better." : " as well.");
}

let phase; // none, ready, running or over

function showPhase(next) {
  const box = $("race"), busy = box.contains(document.activeElement);
  phase = next;
  box.hidden = false;
  for (const el of box.querySelectorAll("[data-in]")) el.hidden = !el.dataset.in.split(" ").includes(phase);
  document.body.classList.toggle("racing", phase === "running");
  $("value").hidden = $("shake").hidden = phase === "ready" || phase === "running";
  $("race-link").hidden = true;
  $("race-share").textContent = "Challenge a friend";
  // The button that was pressed is gone, so the keyboard goes on to the next one. At
  // the end that is the result, so that one more press does not start a new race.
  const target = phase === "over" ? $("race-result") : box.querySelector(`[data-in~="${phase}"] .main`);
  if (busy) target.focus({ preventScroll: true });
  if (phase === "over") box.scrollIntoView({ block: "nearest", behavior: "smooth" });
}

function renderRace() {
  const { race, you } = state;
  if (race) {
    set($("race-result"), outcome(race));
    set($("race-tip"), race.tip);
    set($("race-friend"), race.result && dared() ? comparison(race) : "");
  }
  const next = !race ? "none" : race.result ? "over" : state.paused && race.ends_in === race.seconds ? "ready" : "running";
  if (next !== phase) showPhase(next);
  if (!race) return;

  const seconds = race.seconds / state.speed;
  set($("race-shares"), whole(race.shares));
  set($("race-time"), `You have ${plural(race.seconds / 60, "minute")} in the market. At ${state.speed}× speed that takes ${seconds < 60 ? plural(Math.round(seconds), "second") : plural(Math.round(seconds / 60), "minute")}.`);
  set($("race-rival"), `The computer does the same on the same day, in a market of its own. ${rivals[race.level]}`);
  $("race-dare").hidden = !dared();
  if (dared()) set($("race-dare"), `The friend who sent you this day paid ${whole(friend.paid)} extra. Can you do better?`);
  set($("race-left"), phase === "over" ? "" : `${minutes(race.ends_in)} left`);
  set($("race-record"), `You have won ${race.won} of ${plural(race.played, "race")} against the ${race.level} computer.`);
  const rival = another(race);
  $("race-other").hidden = !rival;
  if (rival) set($("race-other"), `${rival[0].toUpperCase()}${rival.slice(1)} computer`);

  const passed = 100 * (1 - race.ends_in / race.seconds);
  [race.you, race.rival].forEach(({ shares, extra }, i) => {
    const [, lane, bought, paid] = $("race").querySelectorAll(".lanes tbody tr")[i].cells;
    lane.firstChild.style.setProperty("--done", `${Math.min(100, Math.max(0, (100 * shares) / race.shares))}%`);
    lane.firstChild.style.setProperty("--due", `${passed}%`);
    set(bought, whole(shares));
    set(paid, whole(extra));
  });

  const orders = waiting(), prices = orders.map((o) => o.price);
  const closed = state.auction || race.ends_in === 0 || !missing();
  const waits = orders.length ? `${whole(total(orders))} waiting at ${[...new Set([Math.min(...prices), Math.max(...prices)])].map(price).join(" to ")}` : "None of your orders is waiting";
  set($("waiting"), !missing() ? "You have all your shares" : state.auction ? "Trading is halted" : waits);
  set($("wait"), you.bid ? `Wait at ${price(you.bid)}` : "Wait");
  set($("take"), you.ask ? `Buy now at ${price(you.ask)}` : "Buy now");
  $("wait").disabled = closed || !you.bid;
  $("take").disabled = closed || !you.ask;
  set($("unwait"), missing() ? "Cancel" : "Skip to the end");
  $("unwait").disabled = missing() > 0 && !orders.length;
}

const race = (level, seed = 1 + Math.floor(Math.random() * 999_999)) => async () => {
  if (await request({ op: "race", level, seed }, "race-error")) {
    $("price").value = "";
    scrollTo({ top: 0, behavior: "smooth" });
  }
};

for (const button of document.querySelectorAll("[data-race]")) {
  button.addEventListener("click", () => race(button.dataset.race)());
}
$("race-new").addEventListener("click", () => race(state.race.level)());
$("race-again").addEventListener("click", () => race(state.race.level, state.seed)());
$("race-other").addEventListener("click", () => race(another(state.race))());
$("race-share").addEventListener("click", async () => {
  const { race: { level, shares, you, rival }, seed } = state;
  const url = `${document.querySelector("link[rel=canonical]").href}?race=${level}-${seed}&paid=${Math.round(you.extra)}`;
  const text = `I paid ${whole(you.extra)} extra for ${whole(shares)} shares, and the ${level} computer paid ${whole(rival.extra)}. Can you do better on the same day?`;
  try {
    if (navigator.share) {
      await navigator.share({ title: document.title, text, url });
    } else {
      await navigator.clipboard.writeText(`${text} ${url}`);
      $("race-share").textContent = "Link copied";
    }
  } catch (err) {
    if (err.name === "AbortError") return; // they changed their mind
    Object.assign($("race-link"), { href: url, textContent: url, hidden: false });
  }
});
$("go").addEventListener("click", () => request({ op: "pause", paused: false }, "race-error"));
$("wait").addEventListener("click", () => request({ op: "wait", side: "buy", qty: Math.min(lot(), missing()) }, "race-error"));
$("take").addEventListener("click", async () => {
  const qty = Math.min(lot(), missing()), left = missing() - qty;
  // Orders that wait for more than is still needed after this would buy too much.
  if (total(waiting()) > left) await request(left ? { op: "wait", side: "buy", qty: left } : { op: "cancel-all" }, "race-error");
  await request({ op: "order", side: "buy", type: "market", tif: "gtc", qty }, "race-error");
});
$("unwait").addEventListener("click", () => request(missing() ? { op: "cancel-all" } : { op: "speed", speed: 120 }, "race-error"));

function renderHeader() {
  set($("last"), price(state.last));
  const change = (state.last / state.start - 1) * 100;
  set($("change"), `${change < 0 ? "▼" : "▲"} ${money(Math.abs(change))}%`);
  $("change").style.color = change < 0 ? "var(--sell)" : "var(--buy)";
  // A screen reader hears the news, but not every second of the countdown.
  let news = "Open for trading", left = "";
  if (state.auction) {
    news = state.halted ? "Trading halted" : "Opening auction";
    left = `: ${state.halted ? "reopens" : "opens"} in ${state.ends_in} s`;
  }
  if (state.paused) [news, left] = [state.halted ? "Paused, with trading halted" : "Paused", ""];
  set($("state"), news + left);
  set($("news"), (state.race && outcome(state.race)) || news);
  $("state").className = state.auction || state.paused ? "stopped" : "";
  $("state").title = `Trading halts so far: ${state.halts}`;
  set($("clock"), `${clock(state.time)} elapsed, ${whole(state.volume)} shares`);
  set($("pause"), state.paused ? "Resume" : "Pause");
  for (const input of document.querySelectorAll("#speed input")) input.checked = Number(input.value) === state.speed;
}

function renderChart() {
  $("minds").hidden = !state.wishes;
  $("wish-hint").hidden = !state.wishes || !$("wishes").checked;
  const y = drawChart($("chart"), state, { bar: view.bar, count: view.count, truth: $("truth").checked, without: $("without").checked, heat: $("heat").checked, wishes: $("wishes").checked, hover });
  const b = hover && y && barAt($("chart"), state, view, hover.x);
  $("tip").hidden = !b;
  if (!b) return;
  const lines = [
    clock(b.t), `Open  ${price(b.o)}`, `High  ${price(b.h)}`, `Low   ${price(b.l)}`, `Close ${price(b.c)}`, `${whole(b.v)} shares`,
  ];
  if ($("truth").checked && b.x) lines.push(`True value ${price(b.x)}`);
  if ($("without").checked && b.w) lines.push(`Without you ${price(b.w)}`);
  const here = waitingAt(state, state.bars.indexOf(b), y.price(hover.y));
  const glow = $("heat").checked, minds = $("wishes").checked && state.wishes;
  if (here && (glow || minds)) {
    const about = (n) => (n ? `about ${whole(n)}` : "none");
    lines.push(`At ${price(here.low)}${here.step > 1 ? ` to ${price(here.low + here.step - 1)}` : ""}:`);
    if (glow) lines.push(`${about(here.shares)} waiting`);
    if (minds) lines.push(`${about(here.wishes)} in mind now`);
  }
  $("tip").textContent = lines.join("\n");
  const right = hover.x < $("chart").clientWidth / 2;
  $("tip").style.left = right ? "auto" : "6px";
  $("tip").style.right = right ? "70px" : "auto";
}

function render() {
  renderHeader();
  renderRace();
  renderBook();
  renderTape();
  renderAccount();
  renderKinds();
  renderChart();
  if (!shown) {
    shown = true;
    $("scenario").value = state.scenario;
    $("seed").value = state.seed;
  }
  if (!$("price").value) {
    $("price").value = price(state.last);
    $("stop").value = price(state.last);
  }
}

// --- Controls ---------------------------------------------------------------

const side = () => document.querySelector("[name=side]:checked").value;

function showFields() {
  const type = $("type").value;
  for (const el of document.querySelectorAll("[data-for]")) el.hidden = !el.dataset.for.split(" ").includes(type);
  $("send").className = side();
  $("send").textContent = side() === "buy" ? "Buy" : "Sell";
}

$("order").addEventListener("change", showFields);
$("order").addEventListener("submit", async (event) => {
  event.preventDefault();
  const type = $("type").value;
  const ticks = (id) => Math.round(Number($(id).value) * 100);
  const body = { op: "order", side: side(), type, tif: "gtc", qty: Number($("qty").value) };
  if (!Number.isInteger(body.qty) || body.qty < 1) {
    $("error").textContent = "Enter a whole number of shares.";
    return;
  }
  if (type === "large") {
    Object.assign(body, { op: "large", seconds: Number($("minutes").value) * 60, patient: $("patient").checked });
    if (!(body.seconds >= 60)) {
      $("error").textContent = "Enter how many minutes to take: at least 1.";
      return;
    }
  }
  if (type.startsWith("stop")) body.stop = ticks("stop");
  if (type.endsWith("limit")) {
    Object.assign(body, { price: ticks("price"), tif: $("tif").value, display: Math.trunc(Number($("display").value)), post_only: $("post").checked });
  }
  $("send").disabled = true;
  await request(body);
  $("send").disabled = false;
});

for (const button of document.querySelectorAll("[data-request]")) {
  button.addEventListener("click", () => request(JSON.parse(button.dataset.request)));
}
$("pause").addEventListener("click", () => request({ op: "pause", paused: !state?.paused }));
$("speed").addEventListener("change", (event) => request({ op: "speed", speed: Number(event.target.value) }));
$("bar").addEventListener("change", () => {
  view.bar = Number($("bar").value);
  market.setView({ ...view });
});
for (const id of ["truth", "heat", "without", "wishes"]) $(id).addEventListener("change", () => state && renderChart());
$("reset").addEventListener("submit", async (event) => {
  event.preventDefault();
  const seed = Number($("seed").value);
  if (!Number.isSafeInteger(seed) || seed < 0) {
    $("reset-error").textContent = "Enter a whole number as the seed.";
    return;
  }
  if (await request({ op: "reset", scenario: $("scenario").value, seed }, "reset-error")) {
    $("price").value = "";
    scrollTo({ top: 0, behavior: "smooth" });
  }
});

$("chart").addEventListener("pointermove", (event) => {
  const box = $("chart").getBoundingClientRect();
  hover = { x: event.clientX - box.left, y: event.clientY - box.top };
  if (state) renderChart();
});
for (const name of ["pointerleave", "pointercancel"]) {
  $("chart").addEventListener(name, () => { hover = null; if (state) renderChart(); });
}
const resized = new ResizeObserver(([entry]) => {
  const count = entry.contentRect.width < 500 ? 45 : 90;
  if (count !== view.count) {
    view.count = count;
    market.setView({ ...view });
  }
  if (state) renderChart();
});
resized.observe($("chart"));
showFields();
if (friend) race(friend.level, friend.seed)();
