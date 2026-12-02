// Copyright 2026 by moshix. All rights reserved.
//
// Unit tests for isQuitKey (../quitkey.swift). Run by build_web5250.bash:
//   swiftc -o quitkey_test cmd/macweb5250/quitkey.swift \
//       cmd/macweb5250/test/main.swift && ./quitkey_test

import AppKit

var failures = 0

func check(_ name: String, _ got: Bool, _ want: Bool) {
    if got != want {
        print("FAIL \(name): got \(got), want \(want)")
        failures += 1
    }
}

// Real Ctrl+Q / Cmd+Q on a US/Italian/German layout.
check("ctrl+q", isQuitKey(flags: .control, chars: "q", keyCode: 12), true)
check("cmd+q", isQuitKey(flags: .command, chars: "q", keyCode: 12), true)
check("ctrl+q as DC1",
      isQuitKey(flags: .control, chars: "\u{11}", keyCode: 12), true)
check("ctrl+q with caps lock",
      isQuitKey(flags: [.control, .capsLock], chars: "Q", keyCode: 12), true)

// Non-Latin layout: the Q key types "/" (Hebrew) — physical position wins.
check("ctrl+q hebrew", isQuitKey(flags: .control, chars: "/", keyCode: 12),
      true)
check("ctrl+q russian", isQuitKey(flags: .control, chars: "й", keyCode: 12),
      true)

// AZERTY: the Q position types "a" — Ctrl+A must not quit, Ctrl+Q (another
// physical key there) must.
check("azerty ctrl+a", isQuitKey(flags: .control, chars: "a", keyCode: 12),
      false)
check("azerty ctrl+q", isQuitKey(flags: .control, chars: "q", keyCode: 0),
      true)

// Not quit keys: plain q, other modifiers, extra modifiers, other letters.
check("plain q", isQuitKey(flags: [], chars: "q", keyCode: 12), false)
check("shift+q", isQuitKey(flags: .shift, chars: "Q", keyCode: 12), false)
check("option+q", isQuitKey(flags: .option, chars: "q", keyCode: 12), false)
check("ctrl+shift+q",
      isQuitKey(flags: [.control, .shift], chars: "Q", keyCode: 12), false)
check("ctrl+cmd+q",
      isQuitKey(flags: [.control, .command], chars: "q", keyCode: 12), false)
check("ctrl+w", isQuitKey(flags: .control, chars: "w", keyCode: 13), false)
check("ctrl, no chars", isQuitKey(flags: .control, chars: nil, keyCode: 13),
      false)

if failures > 0 {
    print("quitkey tests: \(failures) failed")
    exit(1)
}
print("quitkey tests: ok")
