// Copyright 2026 by moshix. All rights reserved.

package main

// Tests for the launcher-only code in cmd/appweb5250/main.go. bridge.go and
// static/ are copies of cmd/web5250's files (sync_test.go checks that).

import (
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

const (
	testToken  = "launch-token-for-tests"
	testCookie = "cookie-secret-for-tests"
)

// newTestGate returns a gate for 127.0.0.1:52500 whose inner handler
// answers 200 "inner", so a test can tell "passed the gate" from "refused".
func newTestGate() *appGate {
	inner := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("inner"))
	})
	addr := &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 52500}
	return newAppGate(addr, testToken, testCookie, "/web5250", inner)
}

func serve(g *appGate, req *http.Request) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	g.ServeHTTP(rec, req)
	return rec
}

func TestGateGoodTokenSetsCookieAndRedirects(t *testing.T) {
	g := newTestGate()
	req := httptest.NewRequest("GET", "http://127.0.0.1:52500/?t="+testToken, nil)
	rec := serve(g, req)
	if rec.Code != http.StatusFound {
		t.Fatalf("status = %d, want 302", rec.Code)
	}
	if loc := rec.Header().Get("Location"); loc != "/web5250" {
		t.Errorf("Location = %q, want /web5250", loc)
	}
	cookies := rec.Result().Cookies()
	if len(cookies) != 1 {
		t.Fatalf("got %d cookies, want 1", len(cookies))
	}
	c := cookies[0]
	if c.Name != "appweb5250_52500" || c.Value != testCookie {
		t.Errorf("cookie %s=%s, want appweb5250_52500=%s", c.Name, c.Value, testCookie)
	}
	if !c.HttpOnly || c.SameSite != http.SameSiteStrictMode || c.Path != "/" {
		t.Errorf("cookie attributes HttpOnly=%v SameSite=%v Path=%q", c.HttpOnly,
			c.SameSite, c.Path)
	}
	if got := rec.Header().Get("Referrer-Policy"); got != "no-referrer" {
		t.Errorf("Referrer-Policy = %q, want no-referrer", got)
	}
}

func TestGateBadTokenForbidden(t *testing.T) {
	g := newTestGate()
	for _, q := range []string{"?t=wrong", "?t=", "?t=" + testToken + "x"} {
		rec := serve(g, httptest.NewRequest("GET", "http://127.0.0.1:52500/"+q, nil))
		if rec.Code != http.StatusForbidden {
			t.Errorf("%s: status = %d, want 403", q, rec.Code)
		}
		if len(rec.Result().Cookies()) != 0 {
			t.Errorf("%s: a cookie was set for a bad token", q)
		}
	}
}

// Every route, the WebSocket included, needs the cookie.
func TestGateRequiresCookie(t *testing.T) {
	g := newTestGate()
	for _, p := range []string{"/", "/web5250", "/web5250/ws",
		"/static/web5250/terminal.js", presencePath} {
		req := httptest.NewRequest("GET", "http://127.0.0.1:52500"+p, nil)
		if rec := serve(g, req); rec.Code != http.StatusForbidden {
			t.Errorf("%s without cookie: status = %d, want 403", p, rec.Code)
		}

		req = httptest.NewRequest("GET", "http://127.0.0.1:52500"+p, nil)
		req.AddCookie(&http.Cookie{Name: "appweb5250_52500", Value: "forged"})
		if rec := serve(g, req); rec.Code != http.StatusForbidden {
			t.Errorf("%s with wrong cookie: status = %d, want 403", p, rec.Code)
		}

		req = httptest.NewRequest("GET", "http://127.0.0.1:52500"+p, nil)
		req.AddCookie(&http.Cookie{Name: "appweb5250_52500", Value: testCookie})
		if rec := serve(g, req); rec.Code != http.StatusOK || rec.Body.String() != "inner" {
			t.Errorf("%s with cookie: status = %d body %q, want 200 inner",
				p, rec.Code, rec.Body.String())
		}
	}
}

// A cookie of another instance (other port) must not open this one.
func TestGateCookieIsPerPort(t *testing.T) {
	g := newTestGate()
	req := httptest.NewRequest("GET", "http://127.0.0.1:52500/web5250", nil)
	req.AddCookie(&http.Cookie{Name: "appweb5250_40000", Value: testCookie})
	if rec := serve(g, req); rec.Code != http.StatusForbidden {
		t.Errorf("status = %d, want 403", rec.Code)
	}
}

// The Host check defeats DNS rebinding and runs before the token check.
func TestGateHostCheck(t *testing.T) {
	g := newTestGate()
	cases := []struct {
		host string
		ok   bool
	}{
		{"127.0.0.1:52500", true},
		{"localhost:52500", true},
		{"LOCALHOST:52500", true},
		{"127.0.0.1:52501", false},
		{"127.0.0.1", false},
		{"evil.example:52500", false},
		{"", false},
	}
	for _, c := range cases {
		req := httptest.NewRequest("GET", "http://127.0.0.1:52500/?t="+testToken, nil)
		req.Host = c.host
		rec := serve(g, req)
		if c.ok && rec.Code != http.StatusFound {
			t.Errorf("Host %q: status = %d, want 302", c.host, rec.Code)
		}
		if !c.ok {
			if rec.Code != http.StatusForbidden {
				t.Errorf("Host %q: status = %d, want 403", c.host, rec.Code)
			}
			if len(rec.Result().Cookies()) != 0 {
				t.Errorf("Host %q: cookie set under a foreign Host", c.host)
			}
		}
	}
}

func TestGateIPv6Host(t *testing.T) {
	addr := &net.TCPAddr{IP: net.IPv6loopback, Port: 5000}
	g := newAppGate(addr, testToken, testCookie, "/web5250", http.NotFoundHandler())
	req := httptest.NewRequest("GET", "http://[::1]:5000/?t="+testToken, nil)
	if rec := serve(g, req); rec.Code != http.StatusFound {
		t.Errorf("[::1]:5000: status = %d, want 302", rec.Code)
	}
}

func TestValidateListen(t *testing.T) {
	cases := []struct {
		in string
		ok bool
	}{
		{"127.0.0.1:52500", true},
		{"127.0.0.1:0", true},
		{"localhost:8080", true},
		{"[::1]:8080", true},
		{":8080", false},
		{"0.0.0.0:8080", false},
		{"[::]:8080", false},
		{"192.168.1.5:8080", false},
		{"example.com:8080", false},
		{"127.0.0.1", false}, // no port
		{"", false},
	}
	for _, c := range cases {
		err := validateListen(c.in)
		if c.ok && err != nil {
			t.Errorf("validateListen(%q) = %v, want ok", c.in, err)
		}
		if !c.ok && err == nil {
			t.Errorf("validateListen(%q) accepted a non-loopback address", c.in)
		}
	}
}

func TestLandingURL(t *testing.T) {
	cases := map[[2]string]string{
		{"", ""}:             "/web5250",
		{"pub400.com", ""}:   "/web5250?host=pub400.com",
		{"", "992"}:          "/web5250?port=992",
		{"pub400.com", "23"}: "/web5250?host=pub400.com&port=23",
		{"a&b=c", "1"}:       "/web5250?host=a%26b%3Dc&port=1",
		{"<script>", "x y"}:  "/web5250?host=%3Cscript%3E&port=x+y",
	}
	for in, want := range cases {
		if got := landingURL(in[0], in[1]); got != want {
			t.Errorf("landingURL(%q, %q) = %q, want %q", in[0], in[1], got, want)
		}
	}
}

func TestSameOrigin(t *testing.T) {
	cases := []struct {
		origin, host string
		ok           bool
	}{
		{"http://127.0.0.1:52500", "127.0.0.1:52500", true},
		{"http://localhost:52500", "LOCALHOST:52500", true},
		{"", "127.0.0.1:52500", false},
		{"null", "127.0.0.1:52500", false},
		{"http://127.0.0.1:8080", "127.0.0.1:52500", false}, // other local server
		{"https://127.0.0.1:52500", "127.0.0.1:52500", false},
		{"http://evil.example", "127.0.0.1:52500", false},
	}
	for _, c := range cases {
		r := httptest.NewRequest("GET", "http://"+c.host+"/web5250/ws", nil)
		r.Host = c.host
		if c.origin != "" {
			r.Header.Set("Origin", c.origin)
		}
		if got := sameOrigin(r); got != c.ok {
			t.Errorf("Origin %q Host %q: %v, want %v", c.origin, c.host, got, c.ok)
		}
	}
}

func TestRenderAppPage(t *testing.T) {
	data, err := staticFiles.ReadFile("static/web5250/index.html")
	if err != nil {
		t.Fatal(err)
	}
	out := string(renderAppPage(data, `ho"st<`, "992", "3477-FC"))
	if !strings.Contains(out, `id="host-input" value="ho&#34;st&lt;"`) {
		t.Error("host not prefilled (escaped)")
	}
	if !strings.Contains(out, `id="port-input" value="992"`) {
		t.Error("port not prefilled")
	}
	if !strings.Contains(out, `var WEB5250_MODEL="3477-FC";`) {
		t.Error("model not injected")
	}
	head := out[:strings.Index(out, "</head>")]
	if !strings.Contains(head, presencePath) || !strings.Contains(head, "WEB5250_VERSION") {
		t.Error("presence script / version not inside <head>")
	}
	if strings.Count(out, "</head>") != 1 {
		t.Error("injection duplicated </head>")
	}

	// No flags: the page keeps its defaults and does not force a model.
	plain := string(renderAppPage(data, "", "", ""))
	if strings.Contains(plain, "WEB5250_MODEL") {
		t.Error("WEB5250_MODEL injected without -model")
	}
	if !strings.Contains(plain, `value="localhost"`) {
		t.Error("default host changed without -host")
	}
}

func TestSizeToDevice(t *testing.T) {
	for in, want := range map[string]string{"24x80": "3179-2", "27x132": "3477-FC"} {
		if got := sizeToDevice[in]; got != want {
			t.Errorf("-model %s -> %q, want %q", in, got, want)
		}
	}
	if _, ok := sizeToDevice["32x80"]; ok {
		t.Error("unsupported size accepted")
	}
}

func TestBrowserCommand(t *testing.T) {
	const u = "http://127.0.0.1:52500/?t=abc&x=1"
	cases := map[string][]string{
		"darwin":  {"open", u},
		"windows": {"rundll32", "url.dll,FileProtocolHandler", u},
		"linux":   {"xdg-open", u},
		"freebsd": {"xdg-open", u},
	}
	for goos, want := range cases {
		name, args := browserCommand(goos, u)
		got := append([]string{name}, args...)
		if strings.Join(got, "\x00") != strings.Join(want, "\x00") {
			t.Errorf("%s: %q, want %q", goos, got, want)
		}
	}
}

func TestRandomSecretLength(t *testing.T) {
	s, err := randomSecret(16)
	if err != nil {
		t.Fatal(err)
	}
	// 16 bytes = 128 bits -> 22 unpadded base64url characters.
	if len(s) != 22 {
		t.Errorf("len = %d, want 22", len(s))
	}
	if s2, _ := randomSecret(16); s == s2 {
		t.Error("two secrets are equal")
	}
}

// ── End to end: real listener, gate, mux and WebSockets ─────────────────

// TestEndToEnd runs the real server stack: launch URL -> cookie -> page,
// then checks the presence socket is counted and a foreign Origin refused.
func TestEndToEnd(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().(*net.TCPAddr)
	exited := make(chan string, 1)
	mon := newIdleMonitor(time.Hour, func(r string) { exited <- r })
	gate := newAppGate(addr, testToken, testCookie,
		landingURL("pub400.com", "23"), newAppMux(mon, "pub400.com", "23", ""))
	srv := &http.Server{Handler: gate}
	go srv.Serve(ln)
	defer srv.Close()
	base := "http://" + addr.String()

	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar}
	resp, err := client.Get(base + "/?t=" + testToken)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("launch: status %d", resp.StatusCode)
	}
	if resp.Request.URL.RequestURI() != "/web5250?host=pub400.com&port=23" {
		t.Errorf("landed on %s", resp.Request.URL.RequestURI())
	}
	if !strings.Contains(string(body), presencePath) {
		t.Error("page lacks the presence script")
	}

	// Static asset through the gate.
	resp, err = client.Get(base + "/static/web5250/terminal.js")
	if err != nil || resp.StatusCode != 200 {
		t.Fatalf("terminal.js: %v %v", err, resp)
	}
	resp.Body.Close()

	wsURL := "ws://" + addr.String()
	cookieHdr := "appweb5250_" + strconv.Itoa(addr.Port) + "=" + testCookie

	// Foreign Origin: refused even with the right cookie.
	h := http.Header{"Cookie": {cookieHdr}, "Origin": {"http://127.0.0.1:1"}}
	if c, r, err := websocket.DefaultDialer.Dial(wsURL+"/web5250/ws", h); err == nil {
		c.Close()
		t.Error("foreign Origin accepted on /web5250/ws")
	} else if r == nil || r.StatusCode != http.StatusForbidden {
		t.Errorf("foreign Origin: %v", err)
	}

	// Own Origin: presence socket opens and is counted.
	h = http.Header{"Cookie": {cookieHdr}, "Origin": {base}}
	c, _, err := websocket.DefaultDialer.Dial(wsURL+presencePath, h)
	if err != nil {
		t.Fatalf("presence dial: %v", err)
	}
	waitActive(t, mon, 1)
	c.Close()
	waitActive(t, mon, 0)
}

func waitActive(t *testing.T, m *idleMonitor, want int) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		m.mu.Lock()
		n := m.active
		m.mu.Unlock()
		if n == want {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("active sockets never reached %d", want)
}
