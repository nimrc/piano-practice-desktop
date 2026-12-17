# Changelog

## Unreleased

- Two beginner Christmas pieces: 铃儿响叮当 (Jingle Bells, chorus) and
  祝你圣诞快乐 (We Wish You a Merry Christmas).
- Two more beginner Christmas pieces, our own simple arrangements:
  圣诞老人进城 (Santa Claus Is Comin' to Town) and 红鼻子驯鹿鲁道夫
  (Rudolph the Red-Nosed Reindeer).
- Fingering over a right-hand whole note shows at its note, not at the top of
  the page, and a left-hand chord's fingers are listed top note first.

## 0.1.0

The first release of 钢琴练习 for macOS (Apple silicon, macOS 15 or later): a
native port of the piano-practice iOS app.

- 跟弹: follow a score with a MIDI keyboard, the on-screen keys or the computer
  keyboard, in 等待 / 弹性 / 按速度 modes; each pass is scored (音准 · 节奏 ·
  总分) with a heat map per measure, history, replay and MIDI export.
- 起始速度 setting: 慢速 starts at quarter note 60 by default; 原速 is always
  each piece's own tempo.
- The Beyer and Thompson 1 courses, built-in pieces, MusicXML / .mxl import and
  course packs.
- 实时, 识谱, 音程 and a metronome with rhythm detection.
- A sampled piano whose soft notes sound darker, as on iOS.
- Robot hands for 示范: fingering planned for each piece (kept in a cache, so a
  piece opens at once the second time), finger numbers and servo rings that
  glow as each finger strikes. Their code and model come from
  [mechanical-pianist](https://github.com/csimpkins22/mechanical-pianist),
  which has no license.

### Opening the app

This build is signed ad hoc, not with a Developer ID, so macOS blocks it the
first time. Open the disk image, drag 钢琴练习 to Applications, then either
right-click (Control-click) the app and choose 打开 (Open), or run:

```sh
xattr -dr com.apple.quarantine /Applications/钢琴练习.app
```
