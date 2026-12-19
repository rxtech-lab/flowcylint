// swift-tools-version: 6.2
import PackageDescription

let package = Package(
    name: "FlowcySwift",
    platforms: [.macOS(.v13)],
    products: [.executable(name: "flowcylint-swift", targets: ["SwiftFacts"])],
    dependencies: [
        .package(url: "https://github.com/swiftlang/swift-syntax.git", exact: "602.0.0")
    ],
    targets: [
        .executableTarget(name: "SwiftFacts", dependencies: [
            .product(name: "SwiftParser", package: "swift-syntax"),
            .product(name: "SwiftSyntax", package: "swift-syntax")
        ])
    ]
)
