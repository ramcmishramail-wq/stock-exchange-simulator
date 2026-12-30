// Runs the market inside the page: the Go code compiled to WebAssembly.

const FRAME = 100; // milliseconds

export function connect(view, onSnapshot, onStatus) {
  let ready;
  const market = new Promise((resolve) => { ready = resolve; });
  const show = () => onSnapshot(JSON.parse(globalThis.exchange.snapshot(view.bar, view.count)));

  async function start() {
    const go = new Go();
    const bytes = await (await fetch("exchange.wasm")).arrayBuffer();
    const { instance } = await WebAssembly.instantiate(bytes, go.importObject);
    go.run(instance); // sets globalThis.exchange, then waits for calls
    let last = performance.now();
    setInterval(() => {
      const now = performance.now();
      globalThis.exchange.advance((now - last) / 1000);
      last = now;
      if (!document.hidden) show();
    }, FRAME);
    onStatus("");
    ready();
  }
  start().catch((err) => onStatus(`The market could not start: ${err.message}`));

  return {
    setView(next) { view = next; },
    async request(body) {
      await market;
      const error = globalThis.exchange.request(JSON.stringify(body));
      show();
      return error;
    },
  };
}
