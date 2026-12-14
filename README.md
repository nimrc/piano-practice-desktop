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
GOFLAGS=-tags=hands go tool mygo build   # build/darwin-arm64/钢琴练习.app and its .dmg
go test ./...
```

Without `-tags=hands` the app builds without the robot hands (see below).
`PIANO_SHOTS=<dir> go test ./internal/app -run TestShots` renders every page
offscreen, light and dark, at the default and the minimum window size.

## Install

Download the `.dmg` from [Releases](https://github.com/nimrc/piano-practice-desktop/releases).
Releases are signed ad hoc, not with a Developer ID: after dragging the app to
Applications, right-click it and choose 打开 the first time, or run
`xattr -dr com.apple.quarantine /Applications/钢琴练习.app`.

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

The 跟弹 demo's robot hands come from
[mechanical-pianist](https://github.com/csimpkins22/mechanical-pianist) by
csimpkins22: its planner (pinned in `scripts/hands/build.sh`) runs in
JavaScriptCore and its hand model is drawn with RealityKit. That repository has
no license; the code and model are its author's, credited here and in the
app's About window.

They build only with `-tags=hands`. Everything that serves them is in
`modules/hands`, `scripts/hands` and `internal/app/handswin.go`; without the
tag (or without those files) the app builds and runs with no 机器手.
`scripts/hands/build.sh` rebuilds `modules/hands/swift/Sources/Hands/Resources`
(the bundled planner and the hand models as USDZ). Planned fingerings are kept
in `~/Library/Caches/com.nimrc.piano.desktop/hand-plans`.

## Credits

- Robot hands: [mechanical-pianist](https://github.com/csimpkins22/mechanical-pianist) (no license)
- Music font: [Bravura](https://github.com/steinbergmedia/bravura) (SIL OFL)
- Piano samples: FreePats Upright Piano KW (CC0)
- Icons: [Lucide](https://lucide.dev) (ISC), in `internal/app/icons`

## Releases

CI (`.github/workflows/ci.yml`) builds and tests on macOS arm64 for pull
requests and `main`. Pushing a `v*` tag that matches `mygo.json`'s version
builds the disk image and publishes a GitHub Release with it and the
version's section of `CHANGELOG.md`.
