// Runs the market inside the page: the Go code compiled to WebAssembly.

const FRAME = 100; // milliseconds

// load fetches the program and says how far it has got: it is a few megabytes.
async function load(onStatus) {
  const response = await fetch("exchange.wasm");
  if (!response.ok) throw new Error(`exchange.wasm answered ${response.status}`);
  const parts = [];
  let size = 0;
  for (const reader = response.body.getReader(); ;) {
    const { done, value } = await reader.read();
    if (done) return new Blob(parts).arrayBuffer();
    parts.push(value);
    size += value.length;
    onStatus(`Loading the market: ${(size / 1e6).toFixed(1)} MB`);
  }
}

export function connect(view, onSnapshot, onStatus) {
  let ready, opening = false;
  const market = new Promise((resolve) => { ready = resolve; });
  const show = () => onSnapshot(JSON.parse(globalThis.exchange.snapshot(view.bar, view.count)));

  async function start() {
    const go = new Go();
    const program = await load(onStatus);
    onStatus("Opening the market…");
    const { instance } = await WebAssembly.instantiate(program, go.importObject);
    const stopped = go.run(instance); // sets globalThis.exchange, then waits for calls
    let last = performance.now();
    const clock = setInterval(() => {
      const now = performance.now();
      globalThis.exchange.advance((now - last) / 1000);
      last = now;
      if (!document.hidden && !opening) show();
    }, FRAME);
    stopped.then(() => { // it never should
      clearInterval(clock);
      onStatus("The market broke down. Reload the page to open a new one.");
    });
    onStatus("");
    ready();
  }
  start().catch((err) => onStatus(`The market could not start: ${err.message}`));

  return {
    setView(next) { view = next; },
    async request(body) {
      await market;
      if (["race", "reset"].includes(body.op)) {
        // Playing the first minutes keeps the page busy for a second or more, so it
        // has to say so before that.
        opening = true;
        onStatus("Opening…");
        await new Promise((resolve) => requestAnimationFrame(() => setTimeout(resolve)));
      }
      const error = globalThis.exchange.request(JSON.stringify(body));
      opening = false;
      show();
      return error;
    },
  };
}
