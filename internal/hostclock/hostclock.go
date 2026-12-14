// Package hostclock is the app's one clock: monotonic nanoseconds that key
// presses, beats and scheduled notes are all compared on.
package hostclock

import "time"

var base = time.Now()

// Now returns nanoseconds since the app started.
func Now() int64 { return int64(time.Since(base)) }

// Ms converts nanoseconds to milliseconds.
func Ms(ns int64) float64 { return float64(ns) / 1e6 }
