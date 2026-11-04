// Copyright 2026 by moshix. All rights reserved.

// appweb5250 - desktop launcher for the web5250 terminal.
//
// It runs the same web5250 bridge as the standalone server (cmd/web5250),
// but as a personal desktop tool: it serves the terminal on loopback only,
// opens a tab in the default browser and lets the user connect to any
// host/port from the (unlocked) connect UI. It exits by itself once the
// browser tab has been closed for a while.
//
// This is the 5250 twin of appweb3270 (../tsu/cmd/appweb3270).
//
// Usage: appweb5250 [-listen 127.0.0.1:52500] [-host h] [-port p] [-model m]
//
// Build: ./build_web5250.bash (copies bridge.go and static/ from
// cmd/web5250 into this directory first; sync_test.go checks the copies).
package main

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"embed"
	"encoding/base64"
	"errors"
	"flag"
	"fmt"
	"html"
	"io/fs"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/gorilla/websocket"
)

//go:embed static
var staticFiles embed.FS

// web5250Version is set at build time via -ldflags "-X main.web5250Version=..."
var web5250Version = "dev"

// defaultListen is FIXED rather than 127.0.0.1:0 on purpose: the terminal
// page keeps its connection history and preferences in browser
// localStorage, and localStorage is per origin INCLUDING the port. A random
// port every run would give every run an empty history.
const defaultListen = "127.0.0.1:52500"

// fallbackListen is used only when defaultListen cannot be bound (normally
// because another program, or a second appweb5250, already holds the port).
const fallbackListen = "127.0.0.1:0"

// startupTimeout: if no browser ever opens a WebSocket within this time,
// the process exits, so a stray launcher does not linger forever.
const startupTimeout = 5 * time.Minute

// sizeToDevice maps the -model screen size to the internal 5250 device type
// used by the page's model select (same mapping as cmd/web5250/main.go).
var sizeToDevice = map[string]string{
	"24x80":  "3179-2",
	"24X80":  "3179-2",
	"27x132": "3477-FC",
	"27X132": "3477-FC",
}

// listenIsLoopback reports whether a -listen value binds only to loopback.
// An empty or wildcard host means every interface and is NOT loopback.
func listenIsLoopback(listen string) bool {
	host, _, err := net.SplitHostPort(listen)
	if err != nil {
		host = listen
	}
	host = strings.Trim(host, "[]")
	if host == "" || host == "0.0.0.0" || host == "::" || host == "*" {
		return false
	}
	if ip := net.ParseIP(host); ip != nil {
		return ip.IsLoopback()
	}
	return strings.EqualFold(host, "localhost")
}

// validateListen refuses anything that is not a loopback host:port. This
// app is unlocked (it dials any host the page names), so it must never be
// reachable from another machine.
func validateListen(listen string) error {
	if _, _, err := net.SplitHostPort(listen); err != nil {
		return fmt.Errorf("-listen %q is not host:port", listen)
	}
	if !listenIsLoopback(listen) {
		return fmt.Errorf("-listen %q is not loopback; use 127.0.0.1:PORT",
			listen)
	}
	return nil
}

// randomSecret returns n random bytes from crypto/rand, base64url encoded.
func randomSecret(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// ── Access gate: Host check + launch token + session cookie ─────────────

// appGate protects every route of the app.
//
// appweb5250 only ever binds a loopback address, which it knows exactly, so
// the set of valid Host headers is fully known. Checking Host defeats DNS
// rebinding (a rebound attacker name arrives with the attacker's Host).
//
// The launch token defeats CSRF/drive-by use by any other local web page:
// the browser is sent to /?t=<token>; only that URL sets the session
// cookie, and every other request without the cookie gets 403. A page on
// another site can neither read the token nor send our SameSite=Strict
// cookie.
//
// Caveat: a site is the host without the port, so a page served by ANY
// other local server on 127.0.0.1:<other port> is same-site and the browser
// does send it our cookie (cookies are not port-scoped either). What stops
// such a page is the WebSocket Origin check (requireSameOrigin): its Origin
// carries the other port and never equals our Host. The shared bridge's
// upgrader accepts every Origin (the public server needs that), so that
// check lives here and must not be removed.
type appGate struct {
	token        string          // launch token from the URL (?t=)
	cookieName   string          // per-port name, see newAppGate
	cookieValue  string          // session secret carried by the cookie
	allowedHosts map[string]bool // exact Host header values accepted
	landing      string          // where a good token redirects to
	next         http.Handler
}

// newAppGate builds the gate for a server bound to addr (the listener's
// actual address, so the port is the real one even after a fallback).
func newAppGate(addr *net.TCPAddr, token, cookieValue, landing string,
	next http.Handler) *appGate {
	port := strconv.Itoa(addr.Port)
	hosts := map[string]bool{
		net.JoinHostPort(addr.IP.String(), port): true,
		"localhost:" + port:                      true,
	}
	return &appGate{
		token: token,
		// Cookies are scoped by host, NOT by port, so two instances on
		// 127.0.0.1 (e.g. one on the fallback port) would overwrite each
		// other's cookie if they shared one name.
		cookieName:   "appweb5250_" + port,
		cookieValue:  cookieValue,
		allowedHosts: hosts,
		landing:      landing,
		next:         next,
	}
}

// secretEqual compares two secrets in constant time.
func secretEqual(got, want string) bool {
	return subtle.ConstantTimeCompare([]byte(got), []byte(want)) == 1
}

func (g *appGate) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	// Host check first: nothing, not even the token handler, answers a
	// request that arrived under a foreign (possibly rebound) name.
	if !g.allowedHosts[strings.ToLower(r.Host)] {
		http.Error(w, "Forbidden", http.StatusForbidden)
		return
	}
	// The token never leaks via Referer.
	w.Header().Set("Referrer-Policy", "no-referrer")

	// Launch URL: /?t=<token>. A good token sets the cookie and moves to
	// the terminal page, so the token does not stay in the address bar.
	if r.URL.Path == "/" && r.URL.Query().Has("t") {
		if !secretEqual(r.URL.Query().Get("t"), g.token) {
			http.Error(w, "Forbidden", http.StatusForbidden)
			return
		}
		http.SetCookie(w, &http.Cookie{
			Name:     g.cookieName,
			Value:    g.cookieValue,
			Path:     "/",
			HttpOnly: true,
			SameSite: http.SameSiteStrictMode,
		})
		w.Header().Set("Cache-Control", "no-store")
		http.Redirect(w, r, g.landing, http.StatusFound)
		return
	}

	c, err := r.Cookie(g.cookieName)
	if err != nil || !secretEqual(c.Value, g.cookieValue) {
		http.Error(w, "Forbidden - open the URL printed by appweb5250",
			http.StatusForbidden)
		return
	}
	g.next.ServeHTTP(w, r)
}

// landingURL is the terminal page URL a good launch token redirects to.
// -host/-port travel as query parameters because the page applies URL
// parameters AFTER the values it restored from localStorage; injecting
// them into the HTML alone would be overridden by the last-used host.
func landingURL(host, port string) string {
	q := url.Values{}
	if host != "" {
		q.Set("host", host)
	}
	if port != "" {
		q.Set("port", port)
	}
	if len(q) == 0 {
		return "/web5250"
	}
	return "/web5250?" + q.Encode()
}

// sameOrigin reports whether a WebSocket handshake came from a page served
// by this very server: the Origin header must be http://<our Host>. A
// missing Origin is refused too; browsers always send one on WebSockets.
func sameOrigin(r *http.Request) bool {
	o := r.Header.Get("Origin")
	if o == "" {
		return false
	}
	u, err := url.Parse(o)
	if err != nil || u.Scheme != "http" {
		return false
	}
	return strings.EqualFold(u.Host, r.Host)
}

// requireSameOrigin refuses WebSocket upgrades from foreign origins before
// the wrapped handler sees them. Plain (non-upgrade) requests pass.
func requireSameOrigin(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if websocket.IsWebSocketUpgrade(r) && !sameOrigin(r) {
			http.Error(w, "Forbidden origin", http.StatusForbidden)
			return
		}
		h(w, r)
	}
}

// ── Idle exit ───────────────────────────────────────────────────────────

// stopper is the part of *time.Timer the monitor needs; tests fake it.
type stopper interface{ Stop() bool }

// idleMonitor decides when the app should exit by itself. It counts open
// WebSockets: terminal sessions and the per-tab presence sockets.
//   - no WebSocket ever opened within startup -> exit;
//   - the last open WebSocket closed and none reopened within grace -> exit.
//
// grace covers page reloads (the old socket closes before the new opens).
// A grace of 0 disables BOTH auto-exits ("-idle-exit 0" = run until killed).
type idleMonitor struct {
	mu       sync.Mutex
	active   int     // open WebSockets
	gen      int     // bumped on every arm/disarm; stale callbacks see a mismatch
	timer    stopper // currently armed timer, or nil
	grace    time.Duration
	exit     func(reason string)
	newTimer func(d time.Duration, f func()) stopper
}

func newIdleMonitor(grace time.Duration, exit func(string)) *idleMonitor {
	return &idleMonitor{
		grace: grace,
		exit:  exit,
		newTimer: func(d time.Duration, f func()) stopper {
			return time.AfterFunc(d, f)
		},
	}
}

// arm (re)starts the exit timer. Called with m.mu held.
//
// A timer that already fired may be blocked on m.mu while we re-arm or
// disarm; Stop cannot cancel it then. The generation number makes such a
// callback a no-op: it only exits if nothing happened since it was armed.
func (m *idleMonitor) arm(d time.Duration, reason string) {
	m.disarm()
	gen := m.gen
	m.timer = m.newTimer(d, func() {
		m.mu.Lock()
		fire := m.gen == gen && m.active == 0
		m.mu.Unlock()
		if fire {
			m.exit(reason)
		}
	})
}

// disarm cancels any armed timer. Called with m.mu held.
func (m *idleMonitor) disarm() {
	m.gen++
	if m.timer != nil {
		m.timer.Stop()
		m.timer = nil
	}
}

// start arms the "browser never connected" timer.
func (m *idleMonitor) start(startup time.Duration) {
	if m.grace <= 0 || startup <= 0 {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.arm(startup, "no browser connected")
}

func (m *idleMonitor) opened() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.active++
	m.disarm()
}

func (m *idleMonitor) closed() {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.active > 0 {
		m.active--
	}
	if m.active == 0 && m.grace > 0 {
		m.arm(m.grace, "browser tab closed")
	}
}

// countWS wraps the shared web5250WSHandler (which is not modified) so the
// monitor sees every terminal session. web5250WSHandler blocks for the life
// of the session, so opened/closed bracket it exactly. Only real upgrade
// requests count; a plain GET of /web5250/ws is not a browser session.
func countWS(m *idleMonitor, h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !websocket.IsWebSocketUpgrade(r) {
			h(w, r)
			return
		}
		m.opened()
		defer m.closed()
		h(w, r)
	}
}

// ── Tab presence ────────────────────────────────────────────────────────

// The terminal page opens its own WebSocket only once the user presses
// Connect, and closes it when the host session ends. Counting only those
// would make the app exit 30 s after a disconnect while the tab is still
// open at the connect box. So the app injects (into its own rendering of
// the page; static/web5250 is untouched) a tiny script that holds a second
// "presence" WebSocket for as long as the tab is open and reconnects after
// a drop, backing off from 1 s to 10 s. Closing the tab closes it at once;
// a reload reopens it well inside the grace period.
const presencePath = "/appweb5250/alive"

const presenceScript = `<script>(function(){var d=1000;function c(){` +
	`var w=new WebSocket((location.protocol==="https:"?"wss:":"ws:")+"//"+` +
	`location.host+"` + presencePath + `");w.onopen=function(){d=1000};` +
	`w.onclose=function(){setTimeout(c,d);d=Math.min(d*2,10000)}}c()})();` +
	`</script>`

var presenceUpgrader = websocket.Upgrader{ReadBufferSize: 256,
	WriteBufferSize: 256}

// presenceHandler holds one presence socket open until the tab goes away.
func presenceHandler(m *idleMonitor) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		conn, err := presenceUpgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close()
		conn.SetReadLimit(512)
		m.opened()
		defer m.closed()
		// The page never sends anything; ReadMessage returns when the
		// socket closes (tab closed, reload, or server shutdown).
		for {
			if _, _, err := conn.ReadMessage(); err != nil {
				return
			}
		}
	}
}

// ── Terminal page ───────────────────────────────────────────────────────

// renderAppPage builds the terminal page from the embedded index.html:
// host/port prefill (escaped), the version, the model when one was chosen
// with -model, and the presence script, all before the first </head>.
//
// The model is injected only when given: WEB5250_MODEL overrides the size
// the user last picked (kept in localStorage), which is right for an
// explicit flag but not for a default.
func renderAppPage(data []byte, host, port, device string) []byte {
	page := string(data)
	if host != "" {
		page = strings.Replace(page, `value="localhost"`,
			`value="`+html.EscapeString(host)+`"`, 1)
	}
	if port != "" {
		page = strings.Replace(page, `value="23"`,
			`value="`+html.EscapeString(port)+`"`, 1)
	}
	// %q yields a JS-compatible double-quoted string; "<" cannot appear in
	// these values (version from ldflags, device from sizeToDevice).
	vars := fmt.Sprintf("var WEB5250_VERSION=%q;", web5250Version)
	if device != "" {
		vars += fmt.Sprintf(" var WEB5250_MODEL=%q;", device)
	}
	page = strings.Replace(page, "</head>",
		"<script>"+vars+"</script>\n"+presenceScript+"\n</head>", 1)
	return []byte(page)
}

// ── Browser launch ──────────────────────────────────────────────────────

// browserCommand returns the program and arguments that open url in the
// default browser on goos. The URL is always its own argument: no shell is
// involved, so nothing in it is interpreted.
func browserCommand(goos, url string) (string, []string) {
	switch goos {
	case "darwin":
		return "open", []string{url}
	case "windows":
		// "start" is a cmd.exe builtin and would need a shell; rundll32
		// with url.dll opens the default browser directly.
		return "rundll32", []string{"url.dll,FileProtocolHandler", url}
	default: // linux and the BSDs
		return "xdg-open", []string{url}
	}
}

// haveDisplay reports whether a graphical browser can plausibly be started.
// On a headless Linux/BSD box xdg-open may fall back to a text browser that
// takes over this terminal, so we do not try there at all.
func haveDisplay(goos string) bool {
	if goos == "darwin" || goos == "windows" {
		return true
	}
	return os.Getenv("DISPLAY") != "" || os.Getenv("WAYLAND_DISPLAY") != ""
}

// printManualURL tells the user to open the URL themselves. Two lines so
// each stays within 79 columns.
func printManualURL(url string) {
	fmt.Println("Open this URL in your browser:")
	fmt.Println("  " + url)
}

// openBrowser starts the browser. Failure (at start or a non-zero exit of
// the opener) falls back to printing the URL.
func openBrowser(url string) {
	name, args := browserCommand(runtime.GOOS, url)
	cmd := exec.Command(name, args...)
	if err := cmd.Start(); err != nil {
		log.Printf("could not start %s", name)
		printManualURL(url)
		return
	}
	// Reap the opener; xdg-open in particular reports failure only by its
	// exit status.
	go func() {
		if err := cmd.Wait(); err != nil {
			log.Printf("%s failed: %v", name, err)
			printManualURL(url)
		}
	}()
}

// ── main ────────────────────────────────────────────────────────────────

// listen binds the requested address. When the user did not pass -listen
// and the fixed default port is taken, it falls back to an OS-chosen port
// (any bind error counts: on Windows "address in use" is WSAEADDRINUSE,
// which errors.Is(syscall.EADDRINUSE) does not match).
func listen(addr string, explicit bool) (net.Listener, error) {
	ln, err := net.Listen("tcp", addr)
	if err == nil || explicit {
		return ln, err
	}
	ln, err2 := net.Listen("tcp", fallbackListen)
	if err2 != nil {
		return nil, err
	}
	fmt.Fprintln(os.Stderr, "warning: port 52500 is busy; connection history "+
		"is unavailable this run")
	return ln, nil
}

// newAppMux wires the routes behind the gate. Split out of main so tests
// can drive the real routing.
func newAppMux(monitor *idleMonitor, host, port, device string) http.Handler {
	staticFS, err := fs.Sub(staticFiles, "static")
	if err != nil {
		log.Fatal(err)
	}
	mux := http.NewServeMux()
	// "/" with a cookie (the token case is handled by appGate).
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		http.Redirect(w, r, landingURL(host, port), http.StatusFound)
	})
	mux.HandleFunc("/web5250", func(w http.ResponseWriter, r *http.Request) {
		data, err := staticFiles.ReadFile("static/web5250/index.html")
		if err != nil {
			http.Error(w, "Terminal page not found", 500)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write(renderAppPage(data, host, port, device))
	})
	mux.HandleFunc("/web5250/ws",
		requireSameOrigin(countWS(monitor, web5250WSHandler)))
	mux.HandleFunc(presencePath, requireSameOrigin(presenceHandler(monitor)))
	mux.Handle("/static/", http.StripPrefix("/static/",
		http.FileServer(http.FS(staticFS))))
	return mux
}

func main() {
	// Time only: keeps every line we log within 79 columns, URL included.
	log.SetFlags(log.Ltime)

	flag.Usage = func() {
		fmt.Fprintln(os.Stderr, "Usage: appweb5250 [-listen 127.0.0.1:PORT] "+
			"[-host H] [-port P]")
		fmt.Fprintln(os.Stderr, "                  [-model 24x80|27x132] "+
			"[-host-tls] [-device NAME] [-kbdtype ID]")
		fmt.Fprintln(os.Stderr, "                  [-idle-exit 30s] "+
			"[-no-browser] [-version]")
		flag.PrintDefaults()
	}
	listenFlag := flag.String("listen", defaultListen,
		"loopback address to serve on")
	defaultHost := flag.String("host", "", "host to prefill in the connect box")
	defaultPort := flag.String("port", "", "port to prefill in the connect box")
	model := flag.String("model", "", "screen size to preselect: 24x80 or 27x132")
	hostTLS := flag.Bool("host-tls", false,
		"connect to the AS/400 over TLS (use with -port 992)")
	device := flag.String("device", "",
		"TN5250E device name (NEW-ENVIRON DEVNAME); empty = auto")
	kbdType := flag.String("kbdtype", "USB",
		"NEW-ENVIRON KBDTYPE (e.g. USB, AGB for German)")
	idleExit := flag.Duration("idle-exit", 30*time.Second,
		"exit this long after the last tab closes (0 = never)")
	noBrowser := flag.Bool("no-browser", false,
		"do not open a browser, just print the URL")
	showVersion := flag.Bool("version", false, "print the version and exit")
	flag.Parse()

	if *showVersion {
		fmt.Printf("appweb5250 version %s\n", web5250Version)
		return
	}
	fmt.Printf("appweb5250 version %s - copyright by moshix - "+
		"all rights reserved\n", web5250Version)

	if flag.NArg() > 0 {
		fmt.Fprintf(os.Stderr, "appweb5250: unknown argument %q\n", flag.Arg(0))
		flag.Usage()
		os.Exit(1)
	}
	if err := validateListen(*listenFlag); err != nil {
		log.Fatalf("appweb5250: %v", err)
	}
	deviceType := ""
	if *model != "" {
		v, ok := sizeToDevice[*model]
		if !ok {
			log.Fatalf("appweb5250: invalid -model %q (24x80 or 27x132)",
				*model)
		}
		deviceType = v
	}
	if *idleExit < 0 {
		log.Fatalf("appweb5250: -idle-exit must not be negative")
	}

	explicitListen := false
	flag.Visit(func(f *flag.Flag) {
		if f.Name == "listen" {
			explicitListen = true
		}
	})

	// Unlocked, like a standalone web5250 without -lock.
	setHostTLS(*hostTLS)
	setDeviceInfo(*device, *kbdType)

	token, err := randomSecret(16) // 128 bits
	if err != nil {
		log.Fatalf("appweb5250: random token: %v", err)
	}
	cookieValue, err := randomSecret(32)
	if err != nil {
		log.Fatalf("appweb5250: random token: %v", err)
	}

	ln, err := listen(*listenFlag, explicitListen)
	if err != nil {
		log.Fatalf("appweb5250: %v", err)
	}
	addr, ok := ln.Addr().(*net.TCPAddr)
	// Belt and braces: "localhost" resolved to something non-loopback.
	if !ok || !addr.IP.IsLoopback() {
		log.Fatalf("appweb5250: bound %s, which is not loopback", ln.Addr())
	}

	quit := make(chan string, 1)
	monitor := newIdleMonitor(*idleExit, func(reason string) {
		select {
		case quit <- reason:
		default:
		}
	})

	mux := newAppMux(monitor, *defaultHost, *defaultPort, deviceType)

	// No Read/WriteTimeout: a hijacked WebSocket inherits them and would be
	// killed on a timer.
	srv := &http.Server{
		Handler: newAppGate(addr, token, cookieValue,
			landingURL(*defaultHost, *defaultPort), mux),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       120 * time.Second,
	}
	serveErr := make(chan error, 1)
	go func() { serveErr <- srv.Serve(ln) }()

	url := "http://" + addr.String() + "/?t=" + token
	log.Printf("URL: %s", url)
	if *noBrowser || !haveDisplay(runtime.GOOS) {
		printManualURL(url)
	} else {
		openBrowser(url)
	}
	monitor.start(startupTimeout)

	ctx, stop := signal.NotifyContext(context.Background(),
		os.Interrupt, syscall.SIGTERM)
	defer stop()

	select {
	case <-ctx.Done():
		log.Printf("appweb5250: interrupted, shutting down")
	case reason := <-quit:
		log.Printf("appweb5250: %s, exiting", reason)
	case err := <-serveErr:
		if !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("appweb5250: %v", err)
		}
	}
	// Shutdown does not wait for hijacked WebSockets; their host sessions
	// end with the process, which is what quitting the app means.
	shutCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	srv.Shutdown(shutCtx)
}
