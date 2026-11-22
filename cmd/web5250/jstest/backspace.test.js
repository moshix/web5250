// Tests for terminal.js Backspace handling. Run: node --test cmd/web5250/jstest/*.test.js
// Drives the real backspace() (loaded via harness.js) on a synthetic screen.
const test = require("node:test");
const assert = require("node:assert");
const { load } = require("./harness");
const loadBS = () => load(["backspace"]);

// Field of 5 cells at addr 10 holding "ABCDE"; a second field at addr 30.
function screen(t, cur) {
    t.setup(24, 80, [{addr: 10, len: 5, prot: false, id: 1},
                     {addr: 30, len: 5, prot: false, id: 2}], cur);
    "ABCDE".split("").forEach((ch, i) => { t.cells()[10 + i].c = ch; });
}
const text = t => t.cells().slice(10, 15).map(c => c.c || "_").join("");

test("backspace deletes the char left of the cursor and shifts left", () => {
    const t = loadBS();
    screen(t, 13);            // cursor on "D"
    t.backspace();
    assert.strictEqual(t.cursor(), 12);
    assert.strictEqual(text(t), "ABDE_");
    assert.ok(t.mdt()[10]);
});

test("backspace at end of typed data erases last char", () => {
    const t = loadBS();
    screen(t, 14);
    t.backspace(); t.backspace();
    assert.strictEqual(t.cursor(), 12);
    assert.strictEqual(text(t), "ABE__");
});

test("backspace at field start only hops to previous field", () => {
    const t = loadBS();
    screen(t, 30);            // first cell of field 2
    t.backspace();
    assert.strictEqual(t.cursor(), 14);   // last cell of field 1
    assert.strictEqual(text(t), "ABCDE"); // nothing erased
});
