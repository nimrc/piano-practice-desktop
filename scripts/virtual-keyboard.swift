// A virtual MIDI keyboard for testing without hardware: it publishes a CoreMIDI
// source named "Virtual Keyboard" and plays the notes given on stdin, one
// command per line:
//   on 60 [velocity]   off 60   tap 60 [ms]   pedal down|up   sleep ms
// Run: swift scripts/virtual-keyboard.swift < notes.txt
import CoreMIDI
import Foundation

var client = MIDIClientRef()
var source = MIDIEndpointRef()
guard MIDIClientCreate("Virtual Keyboard" as CFString, nil, nil, &client) == noErr,
      MIDISourceCreateWithProtocol(client, "Virtual Keyboard" as CFString, ._1_0, &source) == noErr
else { fatalError("cannot create a MIDI source") }

func send(_ status: UInt8, _ d1: Int, _ d2: Int) {
    var list = MIDIEventList()
    let packet = MIDIEventListInit(&list, ._1_0)
    var w = (UInt32(0x2) << 28) | (UInt32(status) << 16) | (UInt32(d1 & 0x7F) << 8) | UInt32(d2 & 0x7F)
    _ = MIDIEventListAdd(&list, MemoryLayout<MIDIEventList>.size, packet, 0, 1, &w)
    MIDIReceivedEventList(source, &list)
}

func sleepMs(_ ms: Int) { usleep(useconds_t(ms * 1000)) }

// Give clients time to see the new source and connect.
sleepMs(Int(ProcessInfo.processInfo.environment["WAIT_MS"] ?? "1500") ?? 1500)
while let line = readLine() {
    let f = line.split(separator: " ").map(String.init)
    guard let cmd = f.first else { continue }
    let n = f.count > 1 ? Int(f[1]) ?? 0 : 0
    switch cmd {
    case "on": send(0x90, n, f.count > 2 ? Int(f[2]) ?? 90 : 90)
    case "off": send(0x80, n, 0)
    case "tap":
        send(0x90, n, 90)
        sleepMs(f.count > 2 ? Int(f[2]) ?? 200 : 200)
        send(0x80, n, 0)
    case "pedal": send(0xB0, 64, f.count > 1 && f[1] == "down" ? 127 : 0)
    case "sleep": sleepMs(n)
    default: FileHandle.standardError.write("unknown: \(line)\n".data(using: .utf8)!)
    }
    print(line)
}
sleepMs(300)
