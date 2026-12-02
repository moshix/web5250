// Tests for honouring the host cursor in ws.onmessage: a background
// repaint (same host cursor, same input fields) must not move the cursor
// the operator is typing at; a real host move or a new screen must.
// Run: node --test cmd/web5250/jstest/*.test.js
const test = require("node:test");
const assert = require("node:assert");
const { load } = require("./harness");

const ROWS = 24, COLS = 80;
const IN = 20 * COLS + 6;  // input field at row 21 col 7 (0-based 20,6)

// connect loads terminal.js, runs doConnect against a WebSocket stand-in
// and returns the test hooks plus a function that feeds one host frame.
function connect() {
    let sock = null;
    function FakeWS() { sock = this; this.send = () => {}; this.close = () => {}; }
    const t = load(["doConnect"], { WebSocket: FakeWS });
    t.doConnect();
    const feed = msg => sock.onmessage({ data: JSON.stringify(msg) });
    return { t, feed };
}

function blankCells() {
    return Array.from({ length: ROWS * COLS }, () => ({ c: " " }));
}

// frame is a host frame with the cursor at 0-based row/col and fields.
function frame(type, row, col, fields) {
    const m = { type, rows: ROWS, cols: COLS, cursorSet: true,
                cursor: { row, col }, kbdRestore: true, fields };
    if (type === "screen") m.cells = blankCells();
    else m.delta = [{ a: 3 * COLS + 1, c: "X" }];
    return m;
}

const inputField = [{ addr: IN, len: 72, prot: false, id: 1 }];

test("a new screen puts the cursor at the host position", () => {
    const { t, feed } = connect();
    feed(frame("screen", 20, 6, inputField));
    assert.strictEqual(t.cursor(), IN);
});

test("a background repaint keeps the cursor where the operator typed", () => {
    const { t, feed } = connect();
    feed(frame("screen", 20, 6, inputField));
    t.setCursor(IN + 19);  // the operator typed 19 characters
    feed(frame("delta", 20, 6, inputField));
    assert.strictEqual(t.cursor(), IN + 19);
});

test("a host cursor move is honoured", () => {
    const { t, feed } = connect();
    feed(frame("screen", 20, 6, inputField));
    t.setCursor(IN + 19);
    feed(frame("delta", 20, 10, inputField));
    assert.strictEqual(t.cursor(), 20 * COLS + 10);
});

test("a new field layout with the same host cursor is honoured", () => {
    const { t, feed } = connect();
    feed(frame("screen", 20, 6, inputField));
    t.setCursor(IN + 19);
    feed(frame("screen", 20, 6, [{ addr: IN, len: 40, prot: false, id: 1 }]));
    assert.strictEqual(t.cursor(), IN);
});
