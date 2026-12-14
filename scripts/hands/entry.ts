// The robot hands' planning and posing for JavaScriptCore: mechanical-pianist's
// interpretation and performance layers, bundled from source by build.sh.
// Swift calls the global `Hands`; poses come back in one Float64Array.
import { planChecked } from './upstream/src/app/plan';
import { decodePlan, encodePlan } from './upstream/src/app/planCodec';
import { revive } from './upstream/src/app/planner';
import { linkFingers, unlinkPlan } from './upstream/src/performance/MotionPlanner';
import { poseHand } from './upstream/src/performance/HandPoser';
import { FINGERS, THUMB, thumbBase } from './upstream/src/core/handGeometry';
import { KEYS } from './upstream/src/core/keyboard';
import type { Hand, Override, Score } from './upstream/src/core/types';
import type { PerformanceTimeline } from './upstream/src/performance/PerformanceTimeline';

interface PieceNote {
  midi: number;
  start: number; // whole notes
  dur: number;
  hand: Hand;
  finger?: number;
}
interface Piece {
  secPerWhole: number;
  notes: PieceNote[];
}

// One hand: sx, wrist(3), palm(9), forearm(9), 4 × (abduction, a0, a1, a2),
// thumb (swing, twist, a0, a1, a2), effort of fingers 1..5.
const HAND = 1 + 3 + 9 + 9 + 16 + 5 + 5;
const MAX_SOUNDING = 20;
// Both hands, 88 key depressions, the sounding count and (midi, hand 0/1, finger) each.
const out = new Float64Array(2 * HAND + 88 + 1 + 3 * MAX_SOUNDING);
let timeline: PerformanceTimeline | null = null;
let secPerWhole = 2;
const keys = new Float32Array(88);

// The piece as the iOS hands page planned it: repeated keys re-struck,
// fingering from the score kept as overrides, one track per hand.
function scoreOf(p: Piece): { score: Score; overrides: Map<number, Override> } {
  const t = p.secPerWhole;
  const sorted = p.notes
    .map((n) => ({ ...n, s: n.start * t, e: (n.start + Math.max(n.dur, 0.01)) * t }))
    .sort((a, b) => a.s - b.s || a.midi - b.midi);
  const last = new Map<number, (typeof sorted)[number]>();
  const kept: typeof sorted = [];
  for (const n of sorted) {
    const prev = last.get(n.midi);
    if (prev && n.s - prev.s < 0.01) continue;
    if (prev && prev.e > n.s - 0.004) prev.e = Math.max(prev.s + 0.02, n.s - 0.004);
    last.set(n.midi, n);
    kept.push(n);
  }
  const notes = kept.map((n, id) => ({ id, midi: n.midi, start: n.s, end: n.e, velocity: 0.6, track: n.hand === 'L' ? 1 : 0 }));
  const overrides = new Map<number, Override>(
    kept.map((n, id) => [id, n.finger && n.finger >= 1 && n.finger <= 5 ? { hand: n.hand, finger: n.finger as 1 } : { hand: n.hand }]),
  );
  const track = (index: number, name: string) => ({ index, name, instrument: 'acoustic grand piano', noteCount: 0, minMidi: 21, maxMidi: 108, isPiano: true, channel: 0 });
  const end = notes.reduce((m, n) => Math.max(m, n.end), 0);
  return {
    score: {
      name: 'piece',
      notes,
      pedal: [],
      tempos: [{ time: 0, bpm: 240 / t }],
      tracks: [track(0, 'Right hand'), track(1, 'Left hand')],
      selectedTracks: [0, 1],
      duration: end + 1.5,
      outOfRange: 0,
    },
    overrides,
  };
}

function writeHand(o: number, h: Hand, t: number) {
  const tl = timeline!;
  const p = poseHand(tl.plan.hands[h], tl.keys, t);
  out[o++] = p.sx;
  for (const v of p.wrist) out[o++] = v;
  for (const v of p.rot) out[o++] = v;
  for (const v of p.forearm) out[o++] = v;
  for (const f of p.fingers) {
    out[o++] = f.abduction;
    for (const a of f.angles) out[o++] = a;
  }
  out[o++] = p.thumb.swing;
  out[o++] = p.thumb.twist;
  for (const a of p.thumb.angles) out[o++] = a;
  const effort = tl.effort(h, t);
  for (let f = 1; f <= 5; f++) out[o++] = effort[f] ?? 0;
}

// JavaScriptCore has no TextEncoder / TextDecoder, which planCodec uses.
const g = globalThis as any;
g.TextEncoder ??= class {
  encode(s: string): Uint8Array {
    const b = unescape(encodeURIComponent(s));
    const out = new Uint8Array(b.length);
    for (let i = 0; i < b.length; i++) out[i] = b.charCodeAt(i);
    return out;
  }
};
g.TextDecoder ??= class {
  decode(a: Uint8Array): string {
    let b = '';
    for (let i = 0; i < a.length; i += 0x8000) b += String.fromCharCode(...a.subarray(i, i + 0x8000));
    return decodeURIComponent(escape(b));
  }
};

(globalThis as any).Hands = {
  out,
  /** the rig's constants and the keyboard, as JSON */
  constants(): string {
    return JSON.stringify({ hand: HAND, maxSounding: MAX_SOUNDING, fingers: FINGERS.map((f) => ({ id: f.id, baseYaw: f.baseYaw })), thumbBase: thumbBase(THUMB), keys: KEYS });
  },
  /** plans a piece (JSON); returns a one-line report */
  plan(json: string): string {
    const piece = JSON.parse(json) as Piece;
    timeline = null;
    secPerWhole = piece.secPerWhole;
    if (!piece.notes.length) throw new Error('no notes');
    const { score, overrides } = scoreOf(piece);
    const r = planChecked(score, overrides);
    timeline = r.timeline;
    return `${score.notes.length} notes, ${r.rounds} refingering rounds`;
  },
  /** the current plan as bytes (planCodec), for the app's cache; null without one */
  save(): Uint8Array | null {
    if (!timeline) return null;
    unlinkPlan(timeline.plan);
    try {
      return encodePlan({ secPerWhole, timeline });
    } finally {
      for (const track of Object.values(timeline.plan.hands)) linkFingers(track.fingers);
    }
  },
  /** takes back a plan from save */
  restore(bytes: Uint8Array): boolean {
    const copy = bytes.slice();
    const data = decodePlan(copy.buffer) as { secPerWhole: number; timeline: PerformanceTimeline };
    timeline = revive({ perf: null as never, timeline: data.timeline }).timeline;
    secPerWhole = data.secPerWhole;
    return true;
  },
  /** fills out with the poses at `whole` whole notes into the piece; false before a plan */
  pose(whole: number): boolean {
    if (!timeline) return false;
    const t = whole * secPerWhole;
    writeHand(0, 'L', t);
    writeHand(HAND, 'R', t);
    timeline.keys.evaluate(t, keys);
    let o = 2 * HAND;
    for (let i = 0; i < 88; i++) out[o++] = keys[i];
    const sounding = timeline.sounding(t).filter((n) => t <= n.keyEnd).slice(0, MAX_SOUNDING);
    out[o++] = sounding.length;
    for (const n of sounding) {
      out[o++] = n.midi;
      out[o++] = n.hand === 'L' ? 0 : 1;
      out[o++] = n.finger;
    }
    return true;
  },
};
