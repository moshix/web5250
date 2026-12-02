// Copyright 2026 by moshix. All rights reserved.
//
// Quit-key detection for Web5250.app, kept free of any UI so it can be
// unit-tested (cmd/macweb5250/test/main.swift, run by build_web5250.bash).

import AppKit

// kVK_ANSI_Q: the physical key in the Q position of an ANSI/ISO keyboard.
let keyCodeQ: UInt16 = 12

// isQuitKey reports whether a keyDown is Ctrl+Q or Cmd+Q.
//
// Only a lone Control or Command counts (Caps Lock and the keypad/fn
// bits are ignored), so Ctrl+Shift+Q, Ctrl+Option+Q, etc. still reach the
// terminal page.
//
// The key is recognised by the character it types first. With Control
// held, AppKit may report the control character U+0011 (DC1) instead of
// "q", so that counts too. On a non-Latin layout (Hebrew, Russian, Greek…)
// the Q key types another character, so the physical Q position is used as
// a fallback — but only when the typed character is not an ASCII letter.
// That keeps AZERTY's Ctrl+A, which sits on the same physical key, from
// quitting.
func isQuitKey(flags: NSEvent.ModifierFlags, chars: String?,
               keyCode: UInt16) -> Bool {
    let mods = flags.intersection(.deviceIndependentFlagsMask)
        .subtracting([.capsLock, .numericPad, .function])
    guard mods == .control || mods == .command else { return false }

    let c = (chars ?? "").lowercased()
    if c == "q" || c == "\u{11}" { return true }
    guard keyCode == keyCodeQ else { return false }
    let isASCIILetter = c.count == 1 && c.first!.isASCII && c.first!.isLetter
    return !isASCIILetter
}
