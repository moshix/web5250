// Tests for the End / NextWord / PrevWord / NextField / PrevField local
// actions (ports of tn5250 display.c kf_end, kf_nextword, kf_prevword,
// kf_nextfld, kf_prevfld). Run: node --test cmd/web5250/jstest/*.test.js
const test = require("node:test");
const assert = require("node:assert");
const { load, put } = require("./harness");

// Screen (24x80): protected text "HELLO WORLD" at 0-10; input field A at
// 20 (len 6) holding "AB"; empty input field B at 40 (len 4).
function screen(cur) {
    const t = load(["endKey", "nextWord", "prevWord", "nextField",
                    "prevField"]);
    t.setup(24, 80, [{addr: 20, len: 6, prot: false, id: 1},
                     {addr: 40, len: 4, prot: false, id: 2}], cur);
    put(t, 0, "HELLO WORLD");
    put(t, 20, "AB");
    t.cells()[19].c = " ";  // attribute cells arrive as blanks
    t.cells()[39].c = " ";
    return t;
}

test("End goes just past the last typed character", () => {
    const t = screen(20);
    t.endKey();
    assert.strictEqual(t.cursor(), 22);
});

test("End in a full field goes to the last cell", () => {
    const t = screen(20);
    put(t, 20, "ABCDEF");
    t.endKey();
    assert.strictEqual(t.cursor(), 25);
});

test("End in an empty field lands on cell 2 (tn5250 quirk)", () => {
    const t = screen(40);
    t.endKey();
    assert.strictEqual(t.cursor(), 41);
});

test("End outside an input field is an operator error", () => {
    const t = screen(3);
    t.endKey();
    assert.strictEqual(t.cursor(), 3);
    assert.ok(t.inhibited());
});

test("End is denied while Field Exit Required is pending", () => {
    const t = screen(20);
    t.setFER(true);
    t.endKey();
    assert.strictEqual(t.cursor(), 20);
});

test("NextWord moves to the next word, skipping blank fields", () => {
    const t = screen(0);
    t.nextWord();
    assert.strictEqual(t.cursor(), 6);   // "WORLD"
    t.nextWord();
    assert.strictEqual(t.cursor(), 20);  // "AB"
    t.nextWord();
    assert.strictEqual(t.cursor(), 0);   // wraps past empty field B
});

test("PrevWord moves to the start of the previous word", () => {
    const t = screen(20);
    t.prevWord();
    assert.strictEqual(t.cursor(), 6);   // "WORLD"
    t.prevWord();
    assert.strictEqual(t.cursor(), 0);   // "HELLO"
});

test("PrevWord from inside an empty field skips it", () => {
    const t = screen(42);
    t.prevWord();
    assert.strictEqual(t.cursor(), 20);
});

test("NextField also stops at an empty input field", () => {
    const t = screen(22);
    t.nextField();
    assert.strictEqual(t.cursor(), 40);
});

test("NextField stops at the next word of protected text", () => {
    const t = screen(0);
    t.nextField();
    assert.strictEqual(t.cursor(), 6);
});

test("PrevField stops at the start of the field it leaves", () => {
    const t = screen(42);
    t.prevField();
    assert.strictEqual(t.cursor(), 40);
});
