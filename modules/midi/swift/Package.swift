// swift-tools-version: 6.0
import PackageDescription

let package = Package(
    name: "Midi",
    platforms: [.macOS(.v13)],
    products: [.library(name: "Midi", type: .dynamic, targets: ["Midi"])],
    dependencies: [],
    targets: [
        .target(name: "Midi"),
    ],
    swiftLanguageModes: [.v5]
)
