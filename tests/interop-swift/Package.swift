// swift-tools-version:6.0
import PackageDescription

let package = Package(
    name: "interop-swift",
    platforms: [.macOS(.v13)],
    targets: [
        .target(name: "InteropTest"),
        .testTarget(name: "InteropTestTests", dependencies: ["InteropTest"]),
    ]
)
