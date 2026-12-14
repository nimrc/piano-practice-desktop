// Package midi is a native module: CoreMIDI on macOS, implemented in Swift
// (see AGENTS.md). It lists MIDI devices, reads the connected one's keys and
// sends to its sound.
package midi

import (
	"io"

	"github.com/egoist/mygo/native"
)

var (
	ErrNoDevice = native.NewError("no_device")
	ErrNoSource = native.NewError("no_source")
	ErrNoOutput = native.NewError("no_output")
)

// Client is the app's CoreMIDI client.
//
//mygo:native
type Client interface {
	// Listen calls onPacket with the MIDI 1.0 bytes the connected device
	// sends, until the subscription is closed.
	Listen(onPacket func(p Packet)) io.Closer
	// OnSetupChange calls f when devices come or go.
	OnSetupChange(f func()) io.Closer
	// Devices lists online devices; a virtual endpoint with no device is its
	// own entry.
	Devices() []Device
	// Connect reads every source of the device with id and sends to its
	// first destination; 0 disconnects.
	Connect(id int32) error
	// Send sends MIDI 1.0 bytes to the connected device, heard at atNanos on
	// the host clock (0 sends at once).
	Send(data []byte, atNanos int64) error
	// Flush drops sends scheduled for later.
	Flush()
	// Now returns the host clock in nanoseconds, the clock of Packet.Time.
	Now() int64
}

// Packet is what the device sent at Time, host-clock nanoseconds.
type Packet struct {
	Data []byte
	Time int64
}

// Device is a MIDI device: a keyboard, an app's virtual port.
type Device struct {
	ID   int32
	Name string
	// Short is the model without the maker, for the top bar.
	Short string
	// Transport is "usb", "bluetooth" or "virtual".
	Transport string
	// Outputs counts the sources that send keys; Inputs the destinations
	// that take notes.
	Outputs int
	Inputs  int
}
