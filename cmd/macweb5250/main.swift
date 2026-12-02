// Copyright 2026 by moshix. All rights reserved.
//
// Web5250.app — a standalone macOS window (WebKit) around appweb5250.
//
// The bundle carries the appweb5250 server in Contents/Resources. On launch
// this program starts it with -no-browser, reads the launch URL it logs
// ("URL: http://127.0.0.1:PORT/?t=TOKEN"), and loads that URL in a
// WKWebView instead of the user's browser. The token sets the app's session
// cookie in WebKit's cookie store, so later windows (the "+" button, which
// calls window.open) are let in without a token.
//
// Quitting (Ctrl+Q, Cmd+Q, or closing the last window) sends SIGTERM to the
// server, which then shuts down cleanly. If this process dies without that,
// the server still exits by itself: its idle monitor sees the WebKit
// sockets close and quits after its grace period.
//
// Built by build_web5250.bash (macOS only): swiftc per arch + lipo.

import Cocoa
@preconcurrency import WebKit

final class AppDelegate: NSObject, NSApplicationDelegate, WKUIDelegate,
    NSWindowDelegate
{
    private var server: Process?
    private var windows: [NSWindow] = []   // strong refs; released on close
    private var quitting = false
    private var serverLog = ""             // kept for the startup error alert
    private var lineBuffer = ""
    private var launchURL: URL?

    // ── Startup ─────────────────────────────────────────────────────────

    func applicationDidFinishLaunching(_ note: Notification) {
        buildMenu()
        startServer()
        NSApp.activate(ignoringOtherApps: true)
    }

    // Standard app menu: Quit (Cmd+Q), Close (Cmd+W), and an Edit menu —
    // without the Edit menu Cmd+C / Cmd+V never reach the WKWebView.
    private func buildMenu() {
        let main = NSMenu()

        let appItem = NSMenuItem()
        let appMenu = NSMenu()
        appMenu.addItem(withTitle: "Quit Web5250",
                        action: #selector(NSApplication.terminate(_:)),
                        keyEquivalent: "q")
        appItem.submenu = appMenu
        main.addItem(appItem)

        let fileItem = NSMenuItem()
        let fileMenu = NSMenu(title: "File")
        fileMenu.addItem(withTitle: "Close Window",
                         action: #selector(NSWindow.performClose(_:)),
                         keyEquivalent: "w")
        fileItem.submenu = fileMenu
        main.addItem(fileItem)

        let editItem = NSMenuItem()
        let editMenu = NSMenu(title: "Edit")
        editMenu.addItem(withTitle: "Cut", action: #selector(NSText.cut(_:)),
                         keyEquivalent: "x")
        editMenu.addItem(withTitle: "Copy", action: #selector(NSText.copy(_:)),
                         keyEquivalent: "c")
        editMenu.addItem(withTitle: "Paste",
                         action: #selector(NSText.paste(_:)),
                         keyEquivalent: "v")
        editMenu.addItem(withTitle: "Select All",
                         action: #selector(NSText.selectAll(_:)),
                         keyEquivalent: "a")
        editItem.submenu = editMenu
        main.addItem(editItem)

        NSApp.mainMenu = main
    }

    // startServer runs the bundled appweb5250 and waits for its launch URL.
    // Extra command-line arguments (open Web5250.app --args -host H -port P)
    // are passed through; macOS's own "-psn_..." argument is dropped.
    private func startServer() {
        guard let exe = Bundle.main.url(forResource: "appweb5250",
                                        withExtension: nil) else {
            fail("appweb5250 is missing from the application bundle.")
            return
        }
        let passThrough = CommandLine.arguments.dropFirst()
            .filter { !$0.hasPrefix("-psn_") }

        let p = Process()
        p.executableURL = exe
        p.arguments = ["-no-browser"] + passThrough
        let pipe = Pipe()
        p.standardOutput = pipe
        p.standardError = pipe

        // Output arrives on a background queue; parse it on the main queue
        // so all state stays single-threaded.
        pipe.fileHandleForReading.readabilityHandler = { [weak self] fh in
            let data = fh.availableData
            guard !data.isEmpty,
                  let s = String(data: data, encoding: .utf8) else { return }
            DispatchQueue.main.async { self?.consume(s) }
        }
        // The server ending on its own (crash, bad flag) ends the app; when
        // we are the ones quitting, there is nothing more to do.
        p.terminationHandler = { [weak self] proc in
            DispatchQueue.main.async {
                guard let self = self, !self.quitting else { return }
                if self.launchURL == nil {
                    self.fail("appweb5250 exited (status " +
                              "\(proc.terminationStatus)).")
                } else {
                    NSApp.terminate(nil)
                }
            }
        }
        do {
            try p.run()
        } catch {
            fail("Could not start appweb5250: \(error.localizedDescription)")
            return
        }
        server = p

        // Guard against a server that starts but never prints its URL.
        DispatchQueue.main.asyncAfter(deadline: .now() + 15) { [weak self] in
            guard let self = self, self.launchURL == nil,
                  !self.quitting else { return }
            self.fail("appweb5250 did not report its URL in time.")
        }
    }

    // consume collects server output line by line and opens the first
    // window once the launch URL shows up. log.Printf adds a time prefix,
    // so the URL is searched for anywhere in the line.
    private func consume(_ chunk: String) {
        serverLog += chunk
        lineBuffer += chunk
        while let nl = lineBuffer.firstIndex(of: "\n") {
            let line = String(lineBuffer[..<nl])
            lineBuffer.removeSubrange(...nl)
            guard launchURL == nil,
                  let r = line.range(of: "http://127.0.0.1:[0-9]+/\\?t=[^\\s]+",
                                     options: .regularExpression),
                  let url = URL(string: String(line[r])) else { continue }
            launchURL = url
            openWindow(configuration: WKWebViewConfiguration())
                .load(URLRequest(url: url))
            scheduleSelfTest()
        }
    }

    // ── Windows ─────────────────────────────────────────────────────────

    // openWindow creates a terminal window. New windows are cascaded from
    // the frontmost one so a "+" clone does not hide its parent exactly.
    @discardableResult
    private func openWindow(configuration: WKWebViewConfiguration) -> WKWebView {
        let rect = NSRect(x: 0, y: 0, width: 1100, height: 760)
        let win = NSWindow(contentRect: rect,
                           styleMask: [.titled, .closable, .miniaturizable,
                                       .resizable],
                           backing: .buffered, defer: false)
        win.title = "Web5250"
        win.isReleasedWhenClosed = false
        win.delegate = self

        let web = WKWebView(frame: rect, configuration: configuration)
        web.uiDelegate = self
        web.autoresizingMask = [.width, .height]
        win.contentView = web

        if let last = windows.last {
            win.setFrameTopLeftPoint(last.cascadeTopLeft(from:
                NSPoint(x: last.frame.minX, y: last.frame.maxY)))
        } else {
            win.center()
        }
        windows.append(win)
        win.makeKeyAndOrderFront(nil)
        return web
    }

    // window.open from the page (the "+" button) → a new window. WebKit
    // requires the returned view to use the given configuration; it then
    // loads the request into it by itself. Same configuration = same
    // cookie store, so the clone is already logged in to the server.
    func webView(_ webView: WKWebView,
                 createWebViewWith configuration: WKWebViewConfiguration,
                 for navigationAction: WKNavigationAction,
                 windowFeatures: WKWindowFeatures) -> WKWebView? {
        return openWindow(configuration: configuration)
    }

    // window.close() from the page closes its window.
    func webViewDidClose(_ webView: WKWebView) {
        webView.window?.performClose(nil)
    }

    // alert() / confirm() would otherwise be silently dropped by WebKit.
    func webView(_ webView: WKWebView,
                 runJavaScriptAlertPanelWithMessage message: String,
                 initiatedByFrame frame: WKFrameInfo,
                 completionHandler: @escaping () -> Void) {
        let a = NSAlert()
        a.messageText = message
        a.runModal()
        completionHandler()
    }

    func webView(_ webView: WKWebView,
                 runJavaScriptConfirmPanelWithMessage message: String,
                 initiatedByFrame frame: WKFrameInfo,
                 completionHandler: @escaping (Bool) -> Void) {
        let a = NSAlert()
        a.messageText = message
        a.addButton(withTitle: "OK")
        a.addButton(withTitle: "Cancel")
        completionHandler(a.runModal() == .alertFirstButtonReturn)
    }

    func windowWillClose(_ note: Notification) {
        guard let win = note.object as? NSWindow else { return }
        // Drop the page first so its WebSockets close (ends that session).
        (win.contentView as? WKWebView)?.loadHTMLString("", baseURL: nil)
        windows.removeAll { $0 === win }
    }

    func applicationShouldTerminateAfterLastWindowClosed(
        _ app: NSApplication) -> Bool {
        return true
    }

    // ── Shutdown ────────────────────────────────────────────────────────

    func applicationWillTerminate(_ note: Notification) {
        quitting = true
        guard let p = server, p.isRunning else { return }
        p.terminate()  // SIGTERM: appweb5250 shuts down gracefully
        // Give it a moment so its host sessions close before we vanish.
        let deadline = Date().addingTimeInterval(3)
        while p.isRunning && Date() < deadline {
            usleep(50_000)
        }
    }

    // Self-test for the quit keys, used by build_web5250.bash only:
    // WEB5250_SELFTEST_QUITKEY=ctrl|cmd posts that key combination to this
    // app 3 s after the page loaded. The event goes through the same
    // NSApplication.sendEvent path as a real keypress, with the terminal
    // page focused, so the app must quit by itself. Unset = nothing happens.
    private func scheduleSelfTest() {
        let which = ProcessInfo.processInfo
            .environment["WEB5250_SELFTEST_QUITKEY"]
        let flags: NSEvent.ModifierFlags
        switch which {
        case "ctrl": flags = .control
        case "cmd": flags = .command
        default: return
        }
        DispatchQueue.main.asyncAfter(deadline: .now() + 3) {
            let win = NSApp.keyWindow ?? NSApp.windows.first
            guard let ev = NSEvent.keyEvent(
                with: .keyDown, location: .zero, modifierFlags: flags,
                timestamp: ProcessInfo.processInfo.systemUptime,
                windowNumber: win?.windowNumber ?? 0, context: nil,
                characters: flags == .control ? "\u{11}" : "q",
                charactersIgnoringModifiers: "q", isARepeat: false,
                keyCode: keyCodeQ) else { return }
            NSApp.postEvent(ev, atStart: false)
        }
    }

    // fail shows a startup error with the server's output, then quits.
    private func fail(_ message: String) {
        quitting = true
        server?.terminate()
        let a = NSAlert()
        a.alertStyle = .critical
        a.messageText = "Web5250 could not start"
        let tail = serverLog.split(separator: "\n").suffix(10)
            .joined(separator: "\n")
        a.informativeText = tail.isEmpty ? message : message + "\n\n" + tail
        a.runModal()
        NSApp.terminate(nil)
    }
}

// Web5250Application catches the quit keys before anything else sees them.
//
// Why not a menu shortcut or an NSEvent monitor: the terminal page calls
// preventDefault() on every Ctrl/Alt/Cmd key (terminal.js keydown handler),
// so WKWebView reports such keys as handled and AppKit never offers them to
// the menu bar — Cmd+Q in the menu did nothing, and Ctrl+Q has no menu
// path at all. sendEvent is the single entry point of every event in the
// app, ahead of the window, the web view and the menus, so checking here
// works no matter what the page does with the key.
final class Web5250Application: NSApplication {
    override func sendEvent(_ event: NSEvent) {
        if event.type == .keyDown,
           isQuitKey(flags: event.modifierFlags,
                     chars: event.charactersIgnoringModifiers,
                     keyCode: event.keyCode) {
            terminate(nil)
            return
        }
        super.sendEvent(event)
    }
}

// Calling shared on the subclass makes it the app's NSApp instance.
let app = Web5250Application.shared
let delegate = AppDelegate()
app.delegate = delegate
app.setActivationPolicy(.regular)
app.run()
