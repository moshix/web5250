// Shared loader for terminal.js tests. terminal.js is browser code, so we
// run it in a vm context with a permissive DOM stub (every property/call
// returns another stub) and expose its top-level `let` state and functions
// through globalThis.__t. Pass extra function names to expose via `fns`.
const fs = require("node:fs");
const path = require("node:path");
const vm = require("node:vm");

// stub returns a callable Proxy that absorbs any DOM access.
function stub() {
    const fn = function () { return stub(); };
    return new Proxy(fn, {
        get: (t, k) => (k === Symbol.toPrimitive ? () => "" :
            k === "length" ? 0 : stub()),
        set: () => true,
        apply: () => stub(),
        construct: () => stub(),
    });
}

// extra overrides globals of the vm context (e.g. a WebSocket stand-in).
function load(fns, extra = {}) {
    const src = fs.readFileSync(
        path.join(__dirname, "..", "static", "web5250", "terminal.js"), "utf8");
    const ctx = vm.createContext({
        document: stub(), window: stub(), localStorage: stub(),
        navigator: stub(), location: stub(), WebSocket: stub(),
        requestAnimationFrame: () => 0, setTimeout: () => 0,
        clearTimeout: () => {}, setInterval: () => 0, console,
        URLSearchParams: function () { return {get: () => null}; },
        ...extra,
    });
    vm.runInContext(src + `
        globalThis.__t = {
            setup(r, c, f, cur) { rows = r; cols = c; fields = f;
                cursorAddr = cur; kbdLocked = false; ferActive = false;
                kbdInhibit = false; fieldMDT = {};
                cells = Array.from({length: r * c}, () => ({c: ""})); },
            cells: () => cells, cursor: () => cursorAddr,
            setCursor: a => { cursorAddr = a; },
            mdt: () => fieldMDT, inhibited: () => kbdInhibit,
            setFER: v => { ferActive = v; },
            ${fns.map(n => `${n}: ${n}`).join(", ")}
        };`, ctx);
    return ctx.__t;
}

// put writes text into cells starting at addr.
function put(t, addr, text) {
    text.split("").forEach((ch, i) => { t.cells()[addr + i].c = ch; });
}

module.exports = { load, put };
