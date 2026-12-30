// Starts the in-browser build under Node and trades in it, to check that the
// WebAssembly version works. Usage: node scripts/check-site.mjs <site folder>
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { createRequire } from "node:module";
import { resolve } from "node:path";

const site = resolve(process.argv[2] ?? "site");
createRequire(import.meta.url)(`${site}/wasm_exec.js`);
const go = new Go();
const { instance } = await WebAssembly.instantiate(await readFile(`${site}/exchange.wasm`), go.importObject);
go.run(instance);

const { advance, snapshot, request } = globalThis.exchange;
const state = () => JSON.parse(snapshot(30, 90));
const before = state();
assert.equal(before.time, 900, "the market opens fifteen minutes in");
assert.equal(request('{"op":"speed","speed":60}'), "");
for (let i = 0; i < 20; i++) advance(0.1);
assert.equal(state().time, before.time + 120, "two seconds at 60x are two minutes");
assert.equal(request('{"op":"order","side":"buy","type":"market","tif":"gtc","qty":100}'), "");
assert.equal(state().you.position, 100);
assert.match(request('{"op":"order","side":"buy","type":"market","tif":"gtc","qty":0}'), /not valid/);
assert.equal(request('{"op":"large","side":"buy","qty":5000,"seconds":120,"patient":true}'), "");
for (let i = 0; i < 10; i++) advance(0.1);
const { large, without } = state().you;
assert.ok(large.done > 0 && large.done < 5000 && without > 0, "a large order is half done after half its time");
for (let i = 0; i < 11; i++) advance(0.1);
assert.equal(state().you.position, 5100);
assert.match(state().notes[0].text, /^Bought 5,000 at .* the price without you$/);
assert.match(request("nonsense"), /invalid/);
console.log("The in-browser build works.");
process.exit(0);
