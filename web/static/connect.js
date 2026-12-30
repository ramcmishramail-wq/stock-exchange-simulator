// Talks to the Go server. The in-browser build replaces this file with one that
// runs the same Go code as WebAssembly.

// connect calls onSnapshot with every new state of the market, and onStatus with
// a message when there is something to wait for ("" when all is well).
export function connect(view, onSnapshot, onStatus) {
  let source;
  function open() {
    source?.close();
    source = new EventSource(`api/stream?bar=${view.bar}&count=${view.count}`);
    source.onmessage = (event) => {
      onStatus("");
      onSnapshot(JSON.parse(event.data));
    };
    source.onerror = () => onStatus("Connection lost. Trying again…");
  }
  open();
  return {
    setView(next) {
      view = next;
      open();
    },
    // request resolves to an error message, or "" if it worked.
    async request(body) {
      try {
        const res = await fetch("api/do", { method: "POST", body: JSON.stringify(body) });
        return (await res.json()).error ?? "";
      } catch {
        return "The server did not answer. Is it still running?";
      }
    },
  };
}
