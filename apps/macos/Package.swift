// swift-tools-version: 6.1

import PackageDescription

let package = Package(
  name: "PolynetKit",
  defaultLocalization: "en",
  platforms: [.macOS(.v15)],
  products: [
    .library(
      name: "PolynetKit",
      targets: [
        "PolynetAPI", "PolynetCommands", "PolynetFixtures", "PolynetModel", "PolynetProcess", "PolynetUI",
      ]),
    // Not for the app itself.
    .library(
      name: "PolynetAdministrator", targets: ["PolynetAdministrator", "PolynetCommands", "PolynetProcess"]),
  ],
  dependencies: [
    // grpc-swift is the only maintained Swift client that speaks to a Unix
    // socket (docs/decisions.md ADR-024).
    .package(url: "https://github.com/grpc/grpc-swift-2.git", from: "2.4.4"),
    .package(url: "https://github.com/grpc/grpc-swift-nio-transport.git", from: "2.13.3"),
    .package(url: "https://github.com/grpc/grpc-swift-protobuf.git", from: "2.5.0"),
    .package(url: "https://github.com/apple/swift-protobuf.git", from: "1.44.0"),
  ],
  targets: [
    // What the app shows and what it can ask the daemon to do. Knows neither
    // protobuf nor SwiftUI, so that an iPhone app can share it.
    .target(name: "PolynetModel", dependencies: ["PolynetCommands"]),
    // What an administrator can do to the service, for whoever asks for it.
    .target(name: "PolynetCommands"),
    // What the programs in the app know about themselves and their user.
    .target(name: "PolynetProcess"),
    // What the program does that asks for the password of an administrator
    // (Administrator/). It has as little in it as possible: no other packages, and
    // nothing that the app itself needs.
    .target(name: "PolynetAdministrator", dependencies: ["PolynetCommands", "PolynetProcess"]),
    // The client of the daemon's local API.
    .target(
      name: "PolynetAPI",
      dependencies: [
        "PolynetCommands", "PolynetModel", "PolynetProcess",
        .product(name: "GRPCCore", package: "grpc-swift-2"),
        .product(name: "GRPCNIOTransportHTTP2", package: "grpc-swift-nio-transport"),
        .product(name: "GRPCProtobuf", package: "grpc-swift-protobuf"),
        .product(name: "SwiftProtobuf", package: "swift-protobuf"),
      ]
    ),
    .target(
      name: "PolynetUI",
      dependencies: ["PolynetCommands", "PolynetModel"],
      resources: [.process("Resources")]
    ),
    // Made-up networks and a daemon that is not there, for previews, pictures
    // and tests.
    .target(name: "PolynetFixtures", dependencies: ["PolynetCommands", "PolynetModel"]),
    // Draws every screen into PNG files, without showing a window.
    .executableTarget(
      name: "Snapshots",
      dependencies: ["PolynetFixtures", "PolynetModel", "PolynetUI"],
      exclude: ["Info.plist"],
      // Without a list of languages in its Info.plist, a program is always in
      // English. Without the version of the current SDK, which Xcode gives the
      // app, controls look as they did in macOS 15.
      linkerSettings: [
        .unsafeFlags([
          "-Xlinker", "-platform_version", "-Xlinker", "macos", "-Xlinker", "15.0", "-Xlinker", "27.0",
          "-Xlinker", "-sectcreate", "-Xlinker", "__TEXT", "-Xlinker", "__info_plist",
          "-Xlinker", "\(Context.packageDirectory)/Sources/Snapshots/Info.plist",
        ])
      ]
    ),
    .testTarget(name: "PolynetAPITests", dependencies: ["PolynetAPI"]),
    .testTarget(
      name: "PolynetAdministratorTests",
      dependencies: ["PolynetAPI", "PolynetAdministrator", "PolynetCommands", "PolynetModel", "PolynetProcess"]),
    .testTarget(
      name: "PolynetUITests", dependencies: ["PolynetCommands", "PolynetFixtures", "PolynetModel", "PolynetUI"]),
  ]
)
