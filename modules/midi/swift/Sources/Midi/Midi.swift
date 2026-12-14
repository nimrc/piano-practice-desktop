import CoreMIDI
import Foundation

// The implementation of package midi on macOS, with CoreMIDI.

func makeClient() throws -> any Client { try CoreMidiClient() }

private let timebase: mach_timebase_info_data_t = {
    var tb = mach_timebase_info_data_t()
    mach_timebase_info(&tb)
    return tb
}()

private func nanos(fromHost ticks: UInt64) -> Int64 {
    Int64(ticks * UInt64(timebase.numer) / UInt64(timebase.denom))
}

private func host(fromNanos ns: Int64) -> UInt64 {
    UInt64(max(0, ns)) * UInt64(timebase.denom) / UInt64(timebase.numer)
}

private func stringProp(_ obj: MIDIObjectRef, _ key: CFString) -> String? {
    var v: Unmanaged<CFString>?
    guard MIDIObjectGetStringProperty(obj, key, &v) == noErr, let s = v?.takeRetainedValue() else { return nil }
    return s as String
}

private func intProp(_ obj: MIDIObjectRef, _ key: CFString) -> Int32? {
    var v: Int32 = 0
    return MIDIObjectGetIntegerProperty(obj, key, &v) == noErr ? v : nil
}

/// MIDI 1.0 bytes of the channel voice messages in UMP words; system and SysEx words are dropped.
func bytes(fromUMP words: [UInt32]) -> [UInt8] {
    var out: [UInt8] = []
    for w in words where w >> 28 == 0x2 {
        let status = UInt8((w >> 16) & 0xFF)
        out.append(status)
        out.append(UInt8((w >> 8) & 0x7F))
        if status & 0xF0 != 0xC0 && status & 0xF0 != 0xD0 { out.append(UInt8(w & 0x7F)) }
    }
    return out
}

private struct Entry {
    var device: Device
    var sources: [MIDIEndpointRef] = []
    var destinations: [MIDIEndpointRef] = []
    var order: Int
}

/// Online endpoints grouped by the device that owns them.
private func entries() -> [Int32: Entry] {
    var out: [Int32: Entry] = [:]
    func add(_ e: MIDIEndpointRef, source: Bool, order: Int) {
        if intProp(e, kMIDIPropertyOffline) == 1 { return }
        var entity = MIDIEntityRef()
        var dev = MIDIDeviceRef()
        var owner: MIDIObjectRef = e
        if MIDIEndpointGetEntity(e, &entity) == noErr, entity != 0, MIDIEntityGetDevice(entity, &dev) == noErr, dev != 0 {
            owner = dev
        }
        let id = intProp(owner, kMIDIPropertyUniqueID) ?? Int32(truncatingIfNeeded: owner)
        var entry = out[id] ?? Entry(device: summarize(owner, id), order: order)
        if source { entry.sources.append(e) } else { entry.destinations.append(e) }
        entry.device.outputs = entry.sources.count
        entry.device.inputs = entry.destinations.count
        out[id] = entry
    }
    for i in 0..<MIDIGetNumberOfSources() { add(MIDIGetSource(i), source: true, order: i) }
    for i in 0..<MIDIGetNumberOfDestinations() { add(MIDIGetDestination(i), source: false, order: 10_000 + i) }
    return out
}

private func summarize(_ obj: MIDIObjectRef, _ id: Int32) -> Device {
    let name = stringProp(obj, kMIDIPropertyDisplayName) ?? stringProp(obj, kMIDIPropertyName)
        ?? [stringProp(obj, kMIDIPropertyManufacturer), stringProp(obj, kMIDIPropertyModel)].compactMap { $0 }.joined(separator: " ")
    let full = name.isEmpty ? "MIDI 键盘" : name
    let model = stringProp(obj, kMIDIPropertyModel).flatMap { $0.trimmingCharacters(in: .whitespaces).isEmpty ? nil : $0 }
    let driver = stringProp(obj, kMIDIPropertyDriverOwner) ?? ""
    let transport = driver.contains("USB") ? "usb" : (driver.contains("Bluetooth") || driver.contains("BLE")) ? "bluetooth" : "virtual"
    return Device(id: id, name: full, short: model ?? full, transport: transport, outputs: 0, inputs: 0)
}

final class Listeners: @unchecked Sendable {
    private let lock = NSLock()
    private var next = 0
    private var packets: [Int: @Sendable (Packet) -> Void] = [:]
    private var setup: [Int: @Sendable () -> Void] = [:]

    func addPacket(_ f: @escaping @Sendable (Packet) -> Void) -> Int {
        lock.withLock { next += 1; packets[next] = f; return next }
    }

    func addSetup(_ f: @escaping @Sendable () -> Void) -> Int {
        lock.withLock { next += 1; setup[next] = f; return next }
    }

    func remove(_ id: Int) { lock.withLock { packets[id] = nil; setup[id] = nil } }

    func packet(_ p: Packet) { for f in lock.withLock({ Array(packets.values) }) { f(p) } }

    func changed() { for f in lock.withLock({ Array(setup.values) }) { f() } }
}

final class CoreMidiClient: Client, @unchecked Sendable {
    private var client = MIDIClientRef()
    private var inPort = MIDIPortRef()
    private var outPort = MIDIPortRef()
    private let listeners = Listeners()
    private let lock = NSLock()
    private var sources: [MIDIEndpointRef] = []
    private var destination: MIDIEndpointRef?

    init() throws {
        let listeners = listeners
        guard MIDIClientCreateWithBlock("PianoPractice" as CFString, &client, { note in
            let id = note.pointee.messageID
            if id == .msgSetupChanged || id == .msgObjectAdded || id == .msgObjectRemoved { listeners.changed() }
        }) == noErr else { throw NativeError.unsupported }
        let receive: MIDIReceiveBlock = { list, _ in
            for packet in list.unsafeSequence() {
                let data = bytes(fromUMP: Array(packet.words()))
                if data.isEmpty { continue }
                let ticks = packet.pointee.timeStamp
                let t = ticks == 0 ? nanos(fromHost: mach_absolute_time()) : nanos(fromHost: ticks)
                listeners.packet(Packet(data: Data(data), time: t))
            }
        }
        guard MIDIInputPortCreateWithProtocol(client, "in" as CFString, ._1_0, &inPort, receive) == noErr,
              MIDIOutputPortCreate(client, "out" as CFString, &outPort) == noErr else { throw NativeError.unsupported }
    }

    func listen(onPacket: @escaping @Sendable (Packet) -> Void) -> any Closer {
        let id = listeners.addPacket(onPacket)
        return NativeCloser { [weak self] in self?.listeners.remove(id) }
    }

    func onSetupChange(f: @escaping @Sendable () -> Void) -> any Closer {
        let id = listeners.addSetup(f)
        return NativeCloser { [weak self] in self?.listeners.remove(id) }
    }

    func devices() -> [Device] {
        entries().values.sorted { $0.order < $1.order }.map(\.device)
    }

    func connect(id: Int32) throws {
        lock.withLock {
            for s in sources { MIDIPortDisconnectSource(inPort, s) }
            sources = []
            destination = nil
        }
        if id == 0 { return }
        guard let e = entries()[id] else { throw MidiError.noDevice }
        try lock.withLock {
            for s in e.sources where MIDIPortConnectSource(inPort, s, nil) == noErr { sources.append(s) }
            if sources.isEmpty { throw MidiError.noSource }
            destination = e.destinations.first
        }
    }

    func send(data: Data, atNanos: Int64) throws {
        guard let dest = lock.withLock({ destination }) else { throw MidiError.noOutput }
        let raw = [UInt8](data)
        var words: [UInt32] = []
        var i = 0
        while i < raw.count {
            let status = raw[i]
            let len = (status & 0xF0 == 0xC0 || status & 0xF0 == 0xD0) ? 2 : 3
            guard status >= 0x80, status < 0xF0, i + len <= raw.count else { break }
            let d2: UInt32 = len == 3 ? UInt32(raw[i + 2]) : 0
            words.append((UInt32(0x2) << 28) | (UInt32(status) << 16) | (UInt32(raw[i + 1]) << 8) | d2)
            i += len
        }
        if words.isEmpty { return }
        var list = MIDIEventList()
        var packet = MIDIEventListInit(&list, ._1_0)
        let at: MIDITimeStamp = atNanos > 0 ? host(fromNanos: atNanos) : 0
        for var w in words {
            packet = MIDIEventListAdd(&list, MemoryLayout<MIDIEventList>.size, packet, at, 1, &w)
        }
        let status = MIDISendEventList(outPort, dest, &list)
        if status != noErr { throw NSError(domain: "CoreMIDI", code: Int(status)) }
    }

    func flush() {
        if let dest = lock.withLock({ destination }) { MIDIFlushOutput(dest) }
    }

    func now() -> Int64 { nanos(fromHost: mach_absolute_time()) }
}
