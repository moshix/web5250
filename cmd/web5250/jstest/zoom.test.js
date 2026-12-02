// Tests for terminal.js auto-fit / zoom math. Run: node --test cmd/web5250/jstest/*.test.js
const test = require("node:test");
const assert = require("node:assert");
const { load } = require("./harness");
const t = load(["fitFontSize", "zoomedFontSize", "clampZoom"]);

// 1ch ≈ 0.6 × font px, row = 1.2 × font px (CSS: height 1.2em).
const CW = 0.6, CH = 1.2;

test("fit is limited by width when the canvas is wide but short", () => {
    // 80 cols × 0.6 = 48 px per font px; 24 rows × 1.2 = 28.8 px per font px.
    const px = t.fitFontSize(1000 + 10, 2000 + 30, 10, 30, 24, 80, CW, CH);
    assert.ok(Math.abs(px - 1000 / 48) < 1e-9);
});

test("fit is limited by height when the canvas is tall but narrow", () => {
    const px = t.fitFontSize(5000, 576 + 30, 10, 30, 24, 80, CW, CH);
    assert.ok(Math.abs(px - 576 / 28.8) < 1e-9); // 20px
});

test("27x132 fits smaller than 24x80 on the same canvas", () => {
    const a = t.fitFontSize(1600, 900, 10, 30, 24, 80, CW, CH);
    const b = t.fitFontSize(1600, 900, 10, 30, 27, 132, CW, CH);
    assert.ok(b < a);
    // The fitted grid plus chrome never exceeds the canvas.
    assert.ok(b * CW * 132 + 10 <= 1600 + 1e-9 && b * CH * 27 + 30 <= 900 + 1e-9);
});

test("degenerate geometry yields 0 instead of NaN/Infinity", () => {
    assert.strictEqual(t.fitFontSize(800, 600, 0, 0, 0, 80, CW, CH), 0);
    assert.strictEqual(t.fitFontSize(800, 600, 0, 0, 24, 80, 0, CH), 0);
});

test("zoomed size rounds down to a quarter pixel and has a minimum", () => {
    assert.strictEqual(t.zoomedFontSize(20.83, 1), 20.75);
    assert.strictEqual(t.zoomedFontSize(20, 1.5), 30);
    assert.strictEqual(t.zoomedFontSize(1, 0.5), 4);
});

test("zoom is clamped to 50%..300% and snapped to whole percent", () => {
    assert.strictEqual(t.clampZoom(0.1), 0.5);
    assert.strictEqual(t.clampZoom(9), 3);
    assert.strictEqual(t.clampZoom(1 + 0.1 + 0.1), 1.2);
    assert.strictEqual(t.clampZoom(NaN), 1);
});
