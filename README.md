# piano-practice-desktop

钢琴练习 for macOS: a beginner piano practice app with MIDI keyboard input, a
native port of [piano-practice-ios](https://github.com/nimrc/piano-practice-ios)
built with [mygo](https://github.com/egoist/mygo) (native UI, Go). It follows a
score as you play (wait, elastic and tempo modes), scores each pass, plays the
other hand and the teacher part, and has the Beyer and Thompson 1 courses,
sight reading, intervals, a metronome and robot hands that demonstrate.

## Build

Needs macOS 15 or later, Go 1.27 and Xcode (for the Swift native modules).

```sh
go tool mygo build      # build/darwin-arm64/钢琴练习.app
go test ./...
```

## Run

```sh
open build/darwin-arm64/钢琴练习.app    # or: go tool mygo dev
```

A USB or Bluetooth MIDI keyboard connects by itself. Without one, play the
on-screen keys or the computer keyboard (A S D F … white keys, W E T … black
keys, Z / X octave). To test MIDI without hardware, `scripts/virtual-keyboard.swift`
publishes a CoreMIDI source and plays notes from stdin:

```sh
printf 'on 60\non 64\non 67\nsleep 2000\n' | swift scripts/virtual-keyboard.swift
```

## Robot hands

The 跟弹 demo's robot hands run mechanical-pianist's planner
(github.com/csimpkins22/mechanical-pianist, pinned in `scripts/hands/build.sh`)
in JavaScriptCore and draw its hand model with RealityKit.
`scripts/hands/build.sh` rebuilds `modules/hands/swift/Sources/Hands/Resources`
(the bundled planner and the hand models as USDZ). That repository has no
license: keep this app private and ask its author before any public release.
