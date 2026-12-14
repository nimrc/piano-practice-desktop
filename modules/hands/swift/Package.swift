// swift-tools-version: 6.0
import PackageDescription

let package = Package(
    name: "Hands",
    platforms: [.macOS(.v15)],
    products: [.library(name: "Hands", type: .dynamic, targets: ["Hands"])],
    dependencies: [],
    targets: [
        .target(name: "Hands", resources: [.copy("Resources/hands.js"), .copy("Resources/hand_right.usdz"), .copy("Resources/hand_left.usdz")]),
    ],
    swiftLanguageModes: [.v5]
)
