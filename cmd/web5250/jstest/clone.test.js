// Tests for the "+" (open a second identical session) URL builder.
// Run: node --test cmd/web5250/jstest/*.test.js
const test = require("node:test");
const assert = require("node:assert");
const { load } = require("./harness");
const t = load(["cloneSessionURL"], { URL });

const target = { host: "pub400.com", port: "23", model: "3477-FC", codepage: "273" };

test("clone URL carries the session target and autoconnect", () => {
    const u = new URL(t.cloneSessionURL("http://localhost:8050/web5250", target));
    assert.strictEqual(u.pathname, "/web5250");
    assert.strictEqual(u.searchParams.get("host"), "pub400.com");
    assert.strictEqual(u.searchParams.get("port"), "23");
    assert.strictEqual(u.searchParams.get("model"), "3477-FC");
    assert.strictEqual(u.searchParams.get("codepage"), "273");
    assert.strictEqual(u.searchParams.get("autoconnect"), "1");
});

test("clone URL replaces old target params and keeps unrelated ones", () => {
    const u = new URL(t.cloneSessionURL(
        "https://h:8443/web5250?host=old&port=992&x=keep#frag", target));
    assert.strictEqual(u.searchParams.getAll("host").length, 1);
    assert.strictEqual(u.searchParams.get("host"), "pub400.com");
    assert.strictEqual(u.searchParams.get("port"), "23");
    assert.strictEqual(u.searchParams.get("x"), "keep");
    assert.strictEqual(u.protocol, "https:");
    assert.strictEqual(u.hash, "");
});

test("host names with special characters are encoded", () => {
    const u = new URL(t.cloneSessionURL("http://localhost/web5250",
        { ...target, host: "a&b=c" }));
    assert.strictEqual(u.searchParams.get("host"), "a&b=c");
});
