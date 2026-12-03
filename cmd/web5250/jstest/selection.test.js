// Tests for terminal.js selection dismissal. Run: node --test cmd/web5250/jstest/*.test.js
// Loads the real terminal.js with a recording document/#terminal so the
// mousedown / selectionchange / keydown handlers it installs can be fired.
const test = require("node:test");
const assert = require("node:assert");
const { load } = require("./harness");

// stub mirrors harness.js: a Proxy that absorbs any DOM access.
function stub() {
    const fn = function () { return stub(); };
    return new Proxy(fn, {
        get: (t, k) => (k === Symbol.toPrimitive ? () => "" :
            k === "length" ? 0 : stub()),
        set: () => true, apply: () => stub(), construct: () => stub(),
    });
}

// recorder wraps a stub but records addEventListener(type, fn) into `on`.
function recorder(on, extra = {}) {
    const base = stub();
    return new Proxy(base, {
        get: (t, k) => {
            if (k === "addEventListener") return (type, fn) => { on[type] = fn; };
            if (k in extra) return extra[k];
            return base[k];
        },
        set: () => true,
    });
}

// setupEnv builds a fake selection plus document/#terminal recorders and loads
// terminal.js. sel.active toggles whether a terminal selection exists.
function setupEnv() {
    const sel = { active: false, removed: 0 };
    const selection = {
        get rangeCount() { return sel.active ? 1 : 0; },
        get isCollapsed() { return !sel.active; },
        anchorNode: {}, focusNode: {},
        removeAllRanges() { sel.active = false; sel.removed++; },
        containsNode: () => false,
    };
    const docOn = {}, termOn = {};
    const term = recorder(termOn, { contains: () => true });
    const doc = recorder(docOn, {
        getElementById: id => (id === "terminal" ? term : stub()),
    });
    const win = recorder({}, { getSelection: () => selection });
    const t = load(["hasTermSelection", "clearTerminalSelection"],
        { document: doc, window: win });
    t.setup(24, 80, [], 0);
    return { t, sel, docOn, termOn };
}

const key = (k, mods = {}) => ({
    key: k, code: k, preventDefault() { this.prevented = true; }, ...mods,
});

test("clearTerminalSelection drops an active selection", () => {
    const { t, sel } = setupEnv();
    sel.active = true;
    assert.strictEqual(t.hasTermSelection(), true);
    assert.strictEqual(t.clearTerminalSelection(), true);
    assert.strictEqual(sel.active, false);
    assert.strictEqual(t.clearTerminalSelection(), false); // nothing left
});

test("left click anywhere (document, capture) clears the selection", () => {
    const { sel, docOn } = setupEnv();
    assert.ok(docOn.mousedown, "mousedown listener must be on document");
    sel.active = true;
    docOn.mousedown({ button: 0, shiftKey: false });
    assert.strictEqual(sel.active, false);
});

test("shift+click and right click keep the selection", () => {
    const { sel, docOn } = setupEnv();
    sel.active = true;
    docOn.mousedown({ button: 0, shiftKey: true });
    docOn.mousedown({ button: 2, shiftKey: false });
    assert.strictEqual(sel.active, true);
});

test("first Escape only dismisses the selection", () => {
    const { sel, termOn } = setupEnv();
    sel.active = true;
    const e = key("Escape");
    termOn.keydown(e);
    assert.strictEqual(sel.active, false);
    assert.strictEqual(e.prevented, true);
});

test("Cmd/Ctrl keys keep the selection for copying", () => {
    const { sel, termOn } = setupEnv();
    sel.active = true;
    termOn.keydown(key("c", { metaKey: true }));
    termOn.keydown(key("Meta", { metaKey: true }));
    termOn.keydown(key("Control", { ctrlKey: true }));
    assert.strictEqual(sel.active, true);
    assert.strictEqual(sel.removed, 0);
});

test("selectionchange after a browser-dropped selection is handled", () => {
    const { sel, docOn } = setupEnv();
    sel.active = true;
    docOn.selectionchange();      // remembers a selection existed
    sel.active = false;           // browser dropped it on its own
    assert.doesNotThrow(() => docOn.selectionchange()); // triggers repaint
});
