import AppKit
import Combine
import CryptoKit
import JavaScriptCore
import RealityKit
import simd

// The robot hands over a keyboard, seen from above as the iOS app's hands
// page shows them: RealityKit draws the model (robot_hand.usdz, built by
// scripts/hands/build.sh), mechanical-pianist's planner in JavaScriptCore
// (hands.js) gives the poses.

@MainActor func makeView() -> any View { HandsView() }

/// A file of the module's resources. Not Bundle.module: SwiftPM's accessor
/// looks only beside the .app and in the build machine's .build directory,
/// and traps when neither has the bundle, while mygo installs it in
/// Contents/Resources. In development the files come from the sources.
func handsResource(_ name: String, _ ext: String) -> URL? {
    var dirs = [Bundle.main.resourceURL, Bundle.main.bundleURL]
    var info = Dl_info()
    if dladdr(#dsohandle, &info) != 0, let path = info.dli_fname {
        dirs.append(URL(fileURLWithPath: String(cString: path)).deletingLastPathComponent())
    }
    for case let dir? in dirs {
        if let b = Bundle(url: dir.appendingPathComponent("Hands_Hands.bundle")), let url = b.url(forResource: name, withExtension: ext) {
            return url
        }
    }
    let src = URL(fileURLWithPath: #filePath).deletingLastPathComponent().appendingPathComponent("Resources/\(name).\(ext)")
    return FileManager.default.fileExists(atPath: src.path) ? src : nil
}

private typealias M3 = [Double]

private func rotY(_ a: Double) -> M3 { let c = cos(a), s = sin(a); return [c, 0, s, 0, 1, 0, -s, 0, c] }
private func rotZ(_ a: Double) -> M3 { let c = cos(a), s = sin(a); return [c, -s, 0, s, c, 0, 0, 0, 1] }
private func rotX(_ a: Double) -> M3 { let c = cos(a), s = sin(a); return [1, 0, 0, 0, c, -s, 0, s, c] }
/// flexion curls -Z toward -Y (the palm side)
private func flex(_ a: Double) -> M3 { rotX(-a) }
private func mul(_ a: M3, _ b: M3) -> M3 {
    var o = M3(repeating: 0, count: 9)
    for r in 0..<3 { for c in 0..<3 { o[r * 3 + c] = a[r * 3] * b[c] + a[r * 3 + 1] * b[3 + c] + a[r * 3 + 2] * b[6 + c] } }
    return o
}
/// a row-major rotation (column vectors) as a quaternion
private func quat(_ m: M3) -> simd_quatf {
    simd_quatf(simd_float3x3(columns: (
        SIMD3(Float(m[0]), Float(m[3]), Float(m[6])),
        SIMD3(Float(m[1]), Float(m[4]), Float(m[7])),
        SIMD3(Float(m[2]), Float(m[5]), Float(m[8])))))
}

private struct Key: Decodable {
    let midi: Int
    let black: Bool
    let x, frontLeft, frontRight, tailLeft, tailRight: Double
    let topY, frontZ, backZ, pivotZ, dip: Double
}

private struct Constants: Decodable {
    struct Finger: Decodable { let id: Int; let baseYaw: Double }
    let hand: Int
    let maxSounding: Int
    let fingers: [Finger]
    let thumbBase: [Double]
    let keys: [Key]
}

private let pivotY = -0.03
private let whiteFrontHeight = 0.0215
private let blackFrontZ = -0.055

/// Binds a pose to one hand's nodes: HandRig.ts of mechanical-pianist, with
/// the left hand a reflected model instead of a negative scale.
@MainActor private final class HandRig {
    let root = Entity()
    private var node: [String: Entity] = [:]

    init(template: Entity, left: Bool) throws {
        self.left = left
        let model = template.clone(recursive: true)
        root.addChild(model)
        func walk(_ e: Entity) {
            if !e.name.isEmpty { node[e.name] = e }
            for c in e.children { walk(c) }
        }
        walk(model)
        let required = ["Palm", "Forearm", "WristCore", "WristRing1", "WristRing2", "T_0", "T_1", "T_2"] + (2...5).flatMap { f in (0...2).map { "F\(f)_\($0)" } }
        for r in required where node[r] == nil { throw RigError.model("missing node \(r)") }
        // The model's root node carries the hierarchy; the rig drives it from here.
        node["Hand"]?.transform = .identity
        collectGlows(model, group: 0)
    }

    private let left: Bool

    /// The servo rings: per finger (1 = thumb) and the rest of the hand
    /// ([0]), each a model's material slot and its imported intensity.
    private var glows: [[(ModelEntity, Int, Float)]] = Array(repeating: [], count: 6)
    private var glowLevel = [Double](repeating: -1, count: 6)

    private func collectGlows(_ e: Entity, group: Int) {
        var g = group
        if e.name == "T_0" { g = 1 } else if e.name.hasPrefix("F"), e.name.hasSuffix("_0"), let f = Int(e.name.dropFirst().prefix(1)) { g = f }
        if let me = e as? ModelEntity, let mats = me.model?.materials {
            for (i, m) in mats.enumerated() {
                if let pb = m as? PhysicallyBasedMaterial, Self.glows(pb) { glows[g].append((me, i, pb.emissiveIntensity)) }
            }
        }
        for c in e.children { collectGlows(c, group: g) }
    }

    private static func glows(_ m: PhysicallyBasedMaterial) -> Bool {
        guard let c = m.emissiveColor.color.usingColorSpace(.deviceRGB) else { return false }
        return c.redComponent + c.greenComponent + c.blueComponent > 0.05
    }

    /// HandRig.setGlow of mechanical-pianist: each finger's rings flare as it
    /// strikes (effort 0..1), the rest of the hand a third as much with the
    /// hardest-working finger.
    private func setGlow(_ effort: [Double]) {
        var most = 0.0
        for f in 1...5 {
            level(f, 1 + 0.75 * effort[f - 1])
            most = max(most, effort[f - 1])
        }
        level(0, 1 + 0.25 * most)
    }

    private func level(_ g: Int, _ k: Double) {
        guard abs(glowLevel[g] - k) > 0.01 else { return }
        glowLevel[g] = k
        for (e, i, base) in glows[g] {
            guard var mc = e.model, var m = mc.materials[i] as? PhysicallyBasedMaterial else { continue }
            m.emissiveIntensity = base * Float(k)
            mc.materials[i] = m
            e.model = mc
        }
    }

    /// A rotation of the right hand's frame, for this hand's model: the left
    /// hand's is the right one reflected in x, so its rotations are S R S.
    private func q(_ m: M3) -> simd_quatf {
        let r = quat(m)
        return left ? simd_quatf(ix: r.imag.x, iy: -r.imag.y, iz: -r.imag.z, r: r.real) : r
    }

    func apply(_ p: UnsafePointer<Double>, _ c: Constants) {
        var o = 0
        func take(_ n: Int) -> [Double] { defer { o += n }; return (0..<n).map { p[o + $0] } }
        _ = take(1) // sx: the left model is reflected already
        let w = take(3)
        root.position = SIMD3(Float(w[0]), Float(w[1]), Float(w[2]))
        let palm = q(take(9)), forearm = q(take(9))
        node["Palm"]!.orientation = palm
        node["Forearm"]!.orientation = forearm
        // the wrist spine shares the bend between forearm and palm
        node["WristRing2"]!.orientation = simd_slerp(forearm, palm, 0.33)
        node["WristRing1"]!.orientation = simd_slerp(forearm, palm, 0.66)
        node["WristCore"]!.orientation = simd_slerp(forearm, palm, 0.82)
        for f in c.fingers {
            let s = take(4)
            node["F\(f.id)_0"]!.orientation = q(mul(rotY(f.baseYaw + s[0]), flex(s[1])))
            node["F\(f.id)_1"]!.orientation = q(flex(s[2]))
            node["F\(f.id)_2"]!.orientation = q(flex(s[3]))
        }
        let t = take(5)
        node["T_0"]!.orientation = q(mul(mul(mul(rotY(t[0]), c.thumbBase), rotZ(t[1])), flex(t[2])))
        node["T_1"]!.orientation = q(flex(t[3]))
        node["T_2"]!.orientation = q(flex(t[4]))
        setGlow(take(5))
    }
}

enum RigError: Error { case model(String) }

/// Finger numbers over the keys being played, as the iOS page draws them.
private final class Labels: NSView {
    var dots: [(CGPoint, Int, Bool)] = [] { didSet { needsDisplay = true } }
    override var isFlipped: Bool { true }
    override func hitTest(_ point: NSPoint) -> NSView? { nil }
    override func draw(_ dirtyRect: NSRect) {
        let font = NSFont.boldSystemFont(ofSize: 13)
        for (p, finger, left) in dots {
            let r: CGFloat = 10
            (left ? NSColor(red: 0.35, green: 0.69, blue: 1, alpha: 1) : NSColor(red: 1, green: 0.6, blue: 0.29, alpha: 1)).setFill()
            NSBezierPath(ovalIn: CGRect(x: p.x - r, y: p.y - r, width: 2 * r, height: 2 * r)).fill()
            let s = NSAttributedString(string: "\(finger)", attributes: [.font: font, .foregroundColor: NSColor(white: 0.07, alpha: 1)])
            let size = s.size()
            s.draw(at: CGPoint(x: p.x - size.width / 2, y: p.y - size.height / 2))
        }
    }
}

/// Runs the planner: every JavaScriptCore call happens on this one thread,
/// with a large stack for the planner's recursion. The main thread runs Go
/// on goroutine stacks, which JavaScriptCore's collector cannot scan, so it
/// never touches the VM.
private final class Planner: Thread, @unchecked Sendable {
    private let cond = NSCondition()
    private var tasks: [() -> Void] = []
    private var ctx: JSContext!
    private var hands: JSValue!
    private var out: UnsafeMutablePointer<Double>?
    private var outCount = 0
    private(set) var constantsJSON = ""

    override init() {
        super.init()
        stackSize = 64 << 20
        name = "hands planner"
        start()
        sync {
            self.ctx = JSContext()
            self.ctx.exceptionHandler = { _, e in NSLog("hands.js: %@", e?.toString() ?? "?") }
            if let url = handsResource("hands", "js"),
               let src = try? String(contentsOf: url, encoding: .utf8) {
                self.ctx.evaluateScript(src)
            }
            self.hands = self.ctx.objectForKeyedSubscript("Hands")
            self.constantsJSON = self.hands?.invokeMethod("constants", withArguments: [])?.toString() ?? ""
            if let ref = self.hands?.objectForKeyedSubscript("out")?.jsValueRef,
               let ptr = JSObjectGetTypedArrayBytesPtr(self.ctx.jsGlobalContextRef, ref, nil) {
                self.outCount = JSObjectGetTypedArrayLength(self.ctx.jsGlobalContextRef, ref, nil)
                self.out = ptr.bindMemory(to: Double.self, capacity: self.outCount)
            }
        }
    }

    override func main() {
        while true {
            cond.lock()
            while tasks.isEmpty { cond.wait() }
            let task = tasks.removeFirst()
            cond.unlock()
            task()
        }
    }

    func async(_ f: @escaping () -> Void) {
        cond.lock()
        tasks.append(f)
        cond.signal()
        cond.unlock()
    }

    func sync<T>(_ f: @escaping () -> T) -> T {
        let done = DispatchSemaphore(value: 0)
        var result: T!
        async {
            result = f()
            done.signal()
        }
        done.wait()
        return result
    }

    /// Plans a piece, or restores its plan from the cache; done runs on this
    /// thread with (ok, message).
    func plan(_ json: String, done: @escaping (Bool, String) -> Void) {
        async {
            let file = self.cacheFile(json)
            if let file, let data = try? Data(contentsOf: file), self.restore(data) {
                try? FileManager.default.setAttributes([.modificationDate: Date()], ofItemAtPath: file.path)
                done(true, "cached")
                return
            }
            let r = self.hands?.invokeMethod("plan", withArguments: [json])
            if let e = self.ctx.exception {
                self.ctx.exception = nil
                done(false, e.toString() ?? "plan failed")
                return
            }
            done(true, r?.toString() ?? "")
            if let file, let data = self.save() {
                self.store(data, at: file)
            }
        }
    }

    // MARK: Plan cache
    // Plans are deterministic: one is kept on disk per piece and planner
    // (hands.js), as the iOS app kept them in IndexedDB.

    private lazy var plannerHash: String = {
        guard let url = handsResource("hands", "js"), let d = try? Data(contentsOf: url) else { return "" }
        return SHA256.hash(data: d).map { String(format: "%02x", $0) }.joined()
    }()

    private static let cacheDir: URL? = FileManager.default.urls(for: .cachesDirectory, in: .userDomainMask).first?
        .appendingPathComponent(Bundle.main.bundleIdentifier ?? "piano-practice")
        .appendingPathComponent("hand-plans")

    private static let cacheLimit = 64

    private func cacheFile(_ json: String) -> URL? {
        guard !plannerHash.isEmpty, let dir = Self.cacheDir else { return nil }
        let key = SHA256.hash(data: Data((plannerHash + "\n" + json).utf8)).map { String(format: "%02x", $0) }.joined()
        return dir.appendingPathComponent(key + ".plan")
    }

    private func store(_ data: Data, at file: URL) {
        let fm = FileManager.default
        let dir = file.deletingLastPathComponent()
        try? fm.createDirectory(at: dir, withIntermediateDirectories: true)
        try? data.write(to: file, options: .atomic)
        // Keep the most recently used plans.
        let keys: [URLResourceKey] = [.contentModificationDateKey]
        guard let all = try? fm.contentsOfDirectory(at: dir, includingPropertiesForKeys: keys), all.count > Self.cacheLimit else { return }
        let dated = all.map { ($0, (try? $0.resourceValues(forKeys: Set(keys)).contentModificationDate) ?? .distantPast) }
        for (u, _) in dated.sorted(by: { $0.1 > $1.1 }).dropFirst(Self.cacheLimit) { try? fm.removeItem(at: u) }
    }

    /// The current plan as bytes, nil without one.
    private func save() -> Data? {
        guard let v = hands?.invokeMethod("save", withArguments: []), !v.isNull, !v.isUndefined, let ref = v.jsValueRef else { return nil }
        let g = ctx.jsGlobalContextRef
        guard let ptr = JSObjectGetTypedArrayBytesPtr(g, ref, nil) else { return nil }
        return Data(bytes: ptr, count: JSObjectGetTypedArrayByteLength(g, ref, nil))
    }

    private func restore(_ data: Data) -> Bool {
        guard let arr = ctx.evaluateScript("new Uint8Array(\(data.count))"), let ref = arr.jsValueRef,
              let ptr = JSObjectGetTypedArrayBytesPtr(ctx.jsGlobalContextRef, ref, nil) else { return false }
        data.copyBytes(to: ptr.bindMemory(to: UInt8.self, capacity: data.count), count: data.count)
        let ok = hands?.invokeMethod("restore", withArguments: [arr])?.toBool() == true
        if ctx.exception != nil {
            ctx.exception = nil
            return false
        }
        return ok
    }

    /// The poses at whole, or nil before a plan.
    func pose(_ whole: Double) -> [Double]? {
        sync {
            guard let out = self.out, self.hands?.invokeMethod("pose", withArguments: [whole])?.toBool() == true else { return nil }
            return Array(UnsafeBufferPointer(start: out, count: self.outCount))
        }
    }
}

final class HandsView: NSView, View {
    private let arView = ARView(frame: .zero)
    private let labels = Labels()
    private let camera = PerspectiveCamera()
    private let world = AnchorEntity(world: .zero)
    private var rigs: [HandRig] = []
    private var keyPivots: [Entity] = []
    private var constants: Constants?
    private let planner = Planner()
    private var planning = false
    private var planned = false
    private var planID = 0
    private var midis: [Int] = []
    private var onPlannedFns: [Int: @Sendable (Bool, String) -> Void] = [:]
    private var nextFn = 0
    private var updates: Cancellable?
    // Playing: whole = from + (now - start) / msPerWhole.
    private var playing = false
    private var from = 0.0, msPerWhole = 2000.0, start = 0.0
    private var shownWhole = 0.0

    override init(frame: NSRect) {
        super.init(frame: frame)
        wantsLayer = true
        arView.environment.background = .color(NSColor(red: 0.082, green: 0.067, blue: 0.055, alpha: 1))
        addSubview(arView)
        addSubview(labels)
        arView.scene.addAnchor(world)
        camera.camera.fieldOfViewInDegrees = 28
        camera.camera.near = 0.02
        camera.camera.far = 10
        world.addChild(camera)
        setUpLights()
        setUpJS()
        buildKeyboard()
        loadHands()
        frameCamera()
        pose(0)
        updates = arView.scene.subscribe(to: SceneEvents.Update.self) { [weak self] _ in
            MainActor.assumeIsolated { self?.tick() }
        }
    }

    required init?(coder: NSCoder) { fatalError() }

    override func layout() {
        super.layout()
        arView.frame = bounds
        labels.frame = bounds
        frameCamera()
        pose(shownWhole)
    }

    // MARK: Scene

    private func setUpLights() {
        let sun = DirectionalLight()
        sun.light.intensity = 3200
        sun.light.color = NSColor(red: 1, green: 0.97, blue: 0.92, alpha: 1)
        sun.shadow = DirectionalLightComponent.Shadow(maximumDistance: 1.5, depthBias: 2)
        sun.look(at: [0, 0, -0.1], from: [-0.3, 1.2, 0.6], relativeTo: nil)
        world.addChild(sun)
        let fill = PointLight()
        fill.light.intensity = 9000
        fill.light.attenuationRadius = 4
        fill.position = [0.4, 0.6, 0.5]
        world.addChild(fill)
        let floor = ModelEntity(mesh: .generatePlane(width: 1.6, depth: 0.6), materials: [SimpleMaterial(color: NSColor(red: 0.1, green: 0.083, blue: 0.07, alpha: 1), roughness: 0.9, isMetallic: false)])
        floor.position = [0, -0.025, -0.15]
        world.addChild(floor)
    }

    private func setUpJS() {
        if let data = planner.constantsJSON.data(using: .utf8) {
            constants = try? JSONDecoder().decode(Constants.self, from: data)
        }
    }

    private func buildKeyboard() {
        guard let c = constants else { return }
        let ivory = SimpleMaterial(color: NSColor(red: 0.95, green: 0.93, blue: 0.88, alpha: 1), roughness: 0.35, isMetallic: false)
        let ebony = SimpleMaterial(color: NSColor(red: 0.05, green: 0.05, blue: 0.06, alpha: 1), roughness: 0.3, isMetallic: false)
        for k in c.keys {
            let pivot = Entity()
            pivot.position = [0, Float(pivotY), Float(k.pivotZ)]
            func box(_ x0: Double, _ x1: Double, _ y0: Double, _ y1: Double, _ z0: Double, _ z1: Double, _ m: SimpleMaterial) {
                let e = ModelEntity(mesh: .generateBox(width: Float(x1 - x0), height: Float(y1 - y0), depth: Float(z1 - z0), cornerRadius: 0.0008), materials: [m])
                e.position = [Float((x0 + x1) / 2), Float((y0 + y1) / 2 - pivotY), Float((z0 + z1) / 2 - k.pivotZ)]
                pivot.addChild(e)
            }
            if k.black {
                box(k.frontLeft, k.frontRight, -0.004, k.topY, k.backZ, k.frontZ, ebony)
            } else {
                box(k.frontLeft, k.frontRight, -whiteFrontHeight, k.topY, blackFrontZ, k.frontZ, ivory)
                box(k.tailLeft, k.tailRight, -whiteFrontHeight, k.topY, k.backZ, blackFrontZ, ivory)
            }
            world.addChild(pivot)
            keyPivots.append(pivot)
        }
    }

    private func loadHands() {
        guard let l = handsResource("hand_left", "usdz"),
              let r = handsResource("hand_right", "usdz") else { return }
        do {
            rigs = [try HandRig(template: try Entity.load(contentsOf: l), left: true), try HandRig(template: try Entity.load(contentsOf: r), left: false)]
            for r in rigs { world.addChild(r.root) }
        } catch {
            NSLog("robot hand model: %@", "\(error)")
        }
    }

    /// Frames the piece's keys as the iOS page does: from above, tilted 18°.
    private func frameCamera() {
        guard let c = constants, bounds.width > 0, bounds.height > 0 else { return }
        var lo = (midis.min() ?? 50) - 2, hi = (midis.max() ?? 70) + 2
        while hi - lo < 24 { lo -= 1; hi += 1 }
        lo = max(21, lo); hi = min(108, hi)
        let x0 = c.keys[lo - 21].x - 0.02, x1 = c.keys[hi - 21].x + 0.02
        let mid = (x0 + x1) / 2, width = x1 - x0, lookZ = -0.04
        let vfov = 28 * Double.pi / 180
        let aspect = Double(bounds.width / bounds.height)
        let hfov = 2 * atan(tan(vfov / 2) * aspect)
        let dist = max(width / 2 / tan(hfov / 2), 0.3 / 2 / tan(vfov / 2)) * 1.04
        let tilt = 18 * Double.pi / 180
        camera.look(at: [Float(mid), 0, Float(lookZ)], from: [Float(mid), Float(cos(tilt) * dist), Float(lookZ + sin(tilt) * dist)], relativeTo: nil)
    }

    // MARK: Posing

    private func pose(_ whole: Double) {
        shownWhole = whole
        let ready = planned && !planning
        for r in rigs { r.root.isEnabled = ready }
        guard ready, let c = constants, let values = planner.pose(whole) else {
            for p in keyPivots { p.orientation = simd_quatf(angle: 0, axis: [1, 0, 0]) }
            labels.dots = []
            return
        }
        values.withUnsafeBufferPointer { buf in
            let out = buf.baseAddress!
            rigs[0].apply(out, c)
            rigs[1].apply(out + c.hand, c)
        }
        let keys = Array(values[(2 * c.hand)...])
        for (i, p) in keyPivots.enumerated() {
            let k = c.keys[i]
            let a = asin(min(1, keys[i] * k.dip / (k.frontZ - k.pivotZ)))
            p.orientation = simd_quatf(angle: Float(a), axis: [1, 0, 0])
        }
        let n = Int(keys[88])
        var dots: [(CGPoint, Int, Bool)] = []
        for j in 0..<min(n, c.maxSounding) {
            let midi = Int(keys[89 + 3 * j]), left = keys[90 + 3 * j] == 0, finger = Int(keys[91 + 3 * j])
            guard midi >= 21, midi <= 108 else { continue }
            let k = c.keys[midi - 21]
            let at = SIMD3(Float(k.black ? k.x : (k.tailLeft + k.tailRight) / 2), 0.02, Float(k.black ? -0.1 : -0.14))
            if let p = arView.project(at) {
                // project is in the view's unflipped coordinates; Labels is flipped.
                dots.append((CGPoint(x: p.x, y: arView.bounds.height - p.y), finger, left))
            }
        }
        labels.dots = dots
    }

    private func tick() {
        guard playing else { return }
        let now = ProcessInfo.processInfo.systemUptime * 1000
        pose(from + max(0, now - start) / msPerWhole)
    }

    // MARK: View

    func load(pieceJSON: String) {
        planID += 1
        let id = planID
        planning = true
        planned = false
        playing = false
        if let data = pieceJSON.data(using: .utf8),
           let o = try? JSONSerialization.jsonObject(with: data) as? [String: Any],
           let notes = o["notes"] as? [[String: Any]] {
            midis = notes.compactMap { $0["midi"] as? Int }
        }
        frameCamera()
        pose(0)
        planner.plan(pieceJSON) { ok, message in
            DispatchQueue.main.async { [weak self] in
                guard let self, id == self.planID else { return }
                self.planning = false
                self.planned = ok
                self.pose(self.shownWhole)
                for f in self.onPlannedFns.values { f(ok, message) }
            }
        }
    }

    func play(fromWhole: Double, msPerWhole: Double, delayMs: Double) {
        from = fromWhole
        self.msPerWhole = max(1, msPerWhole)
        start = ProcessInfo.processInfo.systemUptime * 1000 + delayMs
        playing = true
        pose(fromWhole)
    }

    func stop() { playing = false }

    func seek(whole: Double) {
        playing = false
        pose(whole)
    }

    func onPlanned(f: @escaping @Sendable (Bool, String) -> Void) -> any Closer {
        nextFn += 1
        let id = nextFn
        onPlannedFns[id] = f
        return NativeCloser { [weak self] in
            DispatchQueue.main.async { self?.onPlannedFns[id] = nil }
        }
    }
}
