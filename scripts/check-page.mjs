// Opens the in-browser build in Chrome, on a screen the size of a phone, plays a race
// by pressing the buttons, and starts another market. It needs nothing but Node and
// Chrome.
// Usage: node scripts/check-page.mjs <site folder> [path of Chrome]
import assert from "node:assert/strict";
import { spawn } from "node:child_process";
import { mkdtemp, readFile, rm } from "node:fs/promises";
import { createServer } from "node:http";
import { tmpdir } from "node:os";
import { extname, join, resolve } from "node:path";
import { setTimeout as sleep } from "node:timers/promises";

const [folder = "site", chrome = "google-chrome"] = process.argv.slice(2);
const problems = []; // missing files, and errors on the page

// --- A web server for the site ------------------------------------------------

const types = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".json": "application/json", ".svg": "image/svg+xml", ".png": "image/png", ".wasm": "application/wasm" };
const server = createServer(async ({ url }, res) => {
  const path = new URL(url, "http://localhost").pathname, file = path === "/" ? "/index.html" : path;
  try {
    const body = await readFile(join(resolve(folder), file));
    res.writeHead(200, { "content-type": types[extname(file)] }).end(body);
  } catch {
    problems.push(`${file} is missing`);
    res.writeHead(404).end();
  }
});
await new Promise((ready) => server.listen(0, "127.0.0.1", ready));

// --- A browser that listens on a pipe -----------------------------------------

const profile = await mkdtemp(join(tmpdir(), "check-page-"));
const browser = spawn(chrome, ["--headless=new", "--no-sandbox", "--remote-debugging-pipe", `--user-data-dir=${profile}`, "about:blank"], { stdio: ["ignore", "ignore", "ignore", "pipe", "pipe"] });
const gone = new Promise((_, reject) => {
  browser.on("error", reject);
  browser.on("exit", (code) => reject(new Error(`${chrome} stopped with code ${code}`)));
});
const [, , , commands, answers] = browser.stdio;
const waiting = new Map();
let page, last = 0, rest = "";
answers.setEncoding("utf8").on("data", (chunk) => {
  const messages = (rest + chunk).split("\0");
  rest = messages.pop();
  for (const { id, result, error, method, params } of messages.map((m) => JSON.parse(m))) {
    if (id) waiting.get(id)(error ? Promise.reject(new Error(error.message)) : result);
    if (method === "Runtime.exceptionThrown") problems.push(params.exceptionDetails.exception?.description ?? params.exceptionDetails.text);
    if (method === "Log.entryAdded" && params.entry.level === "error") problems.push(params.entry.text);
  }
});
const send = (method, params) => Promise.race([gone, new Promise((done) => {
  waiting.set(++last, done);
  commands.write(`${JSON.stringify({ id: last, method, params, sessionId: page })}\0`);
})]);

// --- What a person can do -------------------------------------------------------

async function run(script) {
  const { result, exceptionDetails } = await send("Runtime.evaluate", { expression: script, returnByValue: true });
  if (exceptionDetails) throw new Error(`${script}: ${exceptionDetails.exception?.description}`);
  return result.value;
}
const read = (selector) => run(`document.querySelector(${JSON.stringify(selector)}).textContent`);

// find returns the middle of something that can be pressed: it is on the screen,
// nothing covers it, and it is not switched off.
const find = (selector) => run(`(() => {
  const el = document.querySelector(${JSON.stringify(selector)});
  el.scrollIntoView({ block: "nearest", behavior: "instant" });
  const box = el.getBoundingClientRect(), x = box.x + box.width / 2, y = box.y + box.height / 2;
  return !el.disabled && el.contains(document.elementFromPoint(x, y)) ? { x, y } : null;
})()`);

async function press(selector) {
  const at = await find(selector);
  for (const type of at ? ["mousePressed", "mouseReleased"] : []) {
    await send("Input.dispatchMouseEvent", { type, ...at, button: "left", clickCount: 1 });
  }
  return !!at;
}

async function until(what, test) {
  for (const end = Date.now() + 60_000; !(await test()); await sleep(100)) {
    if (Date.now() > end) throw new Error(`Waited a minute for ${what}. The page says: ${await run("document.body.innerText")}`);
  }
  const wide = await run("document.documentElement.scrollWidth - innerWidth");
  assert.ok(wide <= 0, `${what}: the page is ${wide} pixels too wide`);
}

// --- The check ------------------------------------------------------------------

try {
  const { targetInfos } = await send("Target.getTargets");
  const { targetId } = targetInfos.find((t) => t.type === "page");
  page = (await send("Target.attachToTarget", { targetId, flatten: true })).sessionId;
  for (const domain of ["Runtime", "Log"]) await send(`${domain}.enable`);
  await send("Emulation.setDeviceMetricsOverride", { width: 390, height: 740, deviceScaleFactor: 1, mobile: true });

  // A friend's link opens a race on the day that they played.
  await send("Page.navigate", { url: `http://127.0.0.1:${server.address().port}/?race=expert-2&paid=400` });
  await until("the race to open", async () => await run("!!document.querySelector('#go')") && press("#go"));
  assert.match(await read("#race-dare"), /paid 400 extra/);
  assert.match(await read("#race-rival"), /steps back/);
  await until("the race to start", () => press("#wait"));
  assert.match(await run(`document.querySelector("#gap").title`), /^\d+% of the shares/);
  assert.ok(await press("#speed label:last-child"), "the speed can be changed");
  await until("the end of the race", async () => {
    await press("#wait");
    return find("#race-new");
  });
  assert.match(await read("#race-result"), /^(You win|The computer wins|It is a tie): you paid [\d,]+ extra, and the computer [\d,]+\.$/);
  assert.match(await read("#race-friend"), /paid 400 extra/);
  const won = (await read("#race-result")).startsWith("You win");
  assert.equal(await find("#race-other") !== null, !won, "someone who lost is offered an easier computer, and nothing is harder than this one");
  assert.equal(await read(".lanes .me td:nth-child(3)"), "20,000");

  // Afterwards the market goes on, with an order from the form.
  assert.ok(await press("#race .choices [data-request]"), "the race can be left");
  await run(`document.querySelector("#type").value = "market"`);
  assert.ok(await press("#send"), "an order can be sent");
  await until("the order to trade", async () => await read("#position") === "20,500");

  // Another market, in which investors do not tell what they want.
  assert.equal(await find("#wishes"), null, "nobody hides anything in a normal market");
  await run(`document.querySelector("#scenario").value = "investors"`);
  assert.ok(await press("#reset button"), "another market can be started");
  await until("the investors", async () => await find("#wishes") && /Investor \(20,000\)/.test(await read("#kinds")));
  assert.equal(await read("#position"), "0");
  assert.deepEqual(problems, []);
  console.log("The page works in a browser.");
} finally {
  gone.catch(() => {}); // from here on it is meant to stop
  browser.kill();
  server.close();
  await rm(profile, { recursive: true, force: true, maxRetries: 5 });
}
