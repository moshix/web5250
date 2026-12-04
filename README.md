# web5250

A browser-based IBM 5250 terminal for connecting to OS/400 (IBM i) systems.

<img src="screenshot.png" alt="web5250 terminal screenshot" width="640">

## Contents

- [Which one do I need?](#which-one-do-i-need)
- [web5250: the server](#web5250-the-server)
- [appweb5250: the desktop app](#appweb5250-the-desktop-app)
- [Web5250.app: the macOS app](#web5250app-the-macos-app)
- [web5250 command-line switches](#web5250-command-line-switches)
- [TLS (HTTPS)](#tls-https)

## Which one do I need?

Download the binary for your system from the releases page.

| You want to…                                         | Use           |
|------------------------------------------------------|---------------|
| Run a terminal server that others reach with a browser | `web5250`     |
| Use the terminal yourself, in a browser tab          | `appweb5250`  |
| Use the terminal on a Mac, in its own window         | `Web5250.app` |

Screen sizes: `24x80` (3179-2) and `27x132` (3477-FC).

## web5250: the server

Start it from your shell:

    ./web5250 -listen :9000 -host pub400.com -port 23

Then point your browser at `localhost:9000`, or at the IP of the machine it
runs on. That's it.

All switches are listed in
[web5250 command-line switches](#web5250-command-line-switches). Run
`web5250 -h` for a short summary with examples.

## appweb5250: the desktop app

`appweb5250` is for personal use on your own computer. It does the following:

- opens a browser tab with the terminal by itself
- serves only this computer (`127.0.0.1:52500`)
- lets you connect to any host from the connect box
- quits about 30 seconds after you close the last terminal tab

```
./appweb5250
./appweb5250 -host pub400.com -port 23 -model 27x132
```

The URL it opens carries a secret for each run, so other web pages can't use
the terminal.

| Option                  | Description                                          |
|-------------------------|------------------------------------------------------|
| `-listen 127.0.0.1:PORT`| Use another loopback port                            |
| `-host`, `-port`        | Prefill the connect box                              |
| `-model 24x80\|27x132`  | Preselect the screen size                            |
| `-host-tls`             | Connect to the AS/400 over TLS (usually port 992)    |
| `-device`               | TN5250E device name (empty lets the host assign one) |
| `-kbdtype`              | Keyboard type (default `USB`; `AGB` German)          |
| `-idle-exit 30s`        | Wait after the last tab closes (`0` = never quit)    |
| `-no-browser`           | Print the URL only, without opening a browser        |

`-no-browser` is handy on a remote machine. Forward the port with
`ssh -L 52500:127.0.0.1:52500` and open the printed URL locally.

See `cmd/appweb5250/how_to_start.txt` for notes on each OS (Gatekeeper,
SmartScreen, headless Linux).

## Web5250.app: the macOS app

On a Mac the terminal can run in its own window instead of a browser tab.
The release asset `appweb5250-<version>-macos-webkit.tar.gz` holds
`Web5250.app`. It is a universal build for Apple silicon and Intel and needs
macOS 11 or later.

Install and start it:

    tar xzf appweb5250-<version>-macos-webkit.tar.gz
    xattr -dr com.apple.quarantine Web5250.app
    open Web5250.app

The `xattr` step is needed only once. It clears the download quarantine.
You can then move `Web5250.app` to `/Applications` and start it from
Launchpad or Spotlight.

How it works:

- It bundles the `appweb5250` server and shows it in a native WebKit
  window. Like `appweb5250`, it serves only this computer.
- While you are connected, the **+** next to Host/Port opens another session
  to the same host in a new window.
- **Cmd+Q** or **Ctrl+Q** quits, and **Cmd+W** closes a window. Closing the
  last window also quits.
- Cmd+C, Cmd+V and Cmd+A work as usual.

Put `appweb5250` options after `--args`:

    open Web5250.app --args -host pub400.com -port 23 -model 27x132

The Swift source is in `cmd/macweb5250/`.

## web5250 command-line switches

| Switch | Default | Description |
|--------|---------|-------------|
| `-listen` | `:8050` | Plain-HTTP listen address. `""` disables it. Becomes HTTPS if `-tls-cert`/`-tls-key` are given without `-tls-listen`. |
| `-tls-listen` | *(off)* | HTTPS listen address (requires `-tls-cert` and `-tls-key`). When set, `-listen` stays plain HTTP, so HTTP and HTTPS run at the same time. |
| `-tls-cert` | *(none)* | TLS certificate file for the HTTPS listener. |
| `-tls-key` | *(none)* | TLS private key file (requires `-tls-cert`). |
| `-host` | `localhost` | Default AS/400 (TN5250) host, pre-filled in the browser UI. |
| `-port` | `23` | Default TN5250 port (23 plain, 992 for TLS). |
| `-host-tls` | `false` | Connect to the AS/400 host over TLS (use with `-port 992`). |
| `-model` | `24x80` | Screen size: `24x80` or `27x132`. |
| `-device` | *(none)* | TN5250E device name (NEW-ENVIRON `DEVNAME`) to bind a specific virtual device. Empty lets the host auto-assign one. |
| `-kbdtype` | `USB` | NEW-ENVIRON `KBDTYPE` keyboard identifier (e.g. `USB` US-English, `AGB` German). Set it to match your national code page. |
| `-lock` | `false` | Lock the connection target to `-host`/`-port`. The browser fields are disabled and cannot be changed. |

## TLS (HTTPS)

The web UI can be served over TLS. Point `-tls-cert` and `-tls-key` at your
certificate and key files.

HTTPS only, on the `-listen` port:

    ./web5250 -listen :443 -tls-cert cert.pem -tls-key key.pem

HTTP and HTTPS at the same time, each on its own port:

    ./web5250 -listen :9000 -tls-listen :9443 -tls-cert cert.pem -tls-key key.pem

HTTPS only, on a dedicated port (the plain listener is disabled):

    ./web5250 -listen "" -tls-listen :9443 -tls-cert cert.pem -tls-key key.pem

To encrypt the connection to the AS/400 itself, use `-host-tls`, usually
with `-port 992`.

---

Copyright 2026 by moshix, all rights reserved.
