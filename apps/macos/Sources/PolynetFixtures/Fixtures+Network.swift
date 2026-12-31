import PolynetModel

extension Fixtures {
  /// Networks that are not doing as well as those of the design, or are
  /// unusual in another way.
  public enum Other {
    public static let labPaused = Network(name: "lab", kind: .easyTier, state: .stopped, isPaused: true)

    public static let corpLoggedOut = Network(name: "corp", kind: .tailscale, state: .needsLogin)

    public static let corpLoginExpired = Network(
      name: "corp", kind: .tailscale, state: .needsLogin,
      problems: [Problem(code: Problem.loginExpired, params: ["network": "corp"])])

    public static let corpLoginFailed = Network(
      name: "corp", kind: .tailscale, state: .needsLogin,
      problems: [
        Problem(
          code: "login_failed",
          params: ["network": "corp", "detail": "register request: http 401: invalid key: unable to validate API key"])
      ])

    public static let friendsNeedsApproval = Network(
      name: "friends", kind: .tailscale, state: .connecting,
      problems: [Problem(code: Problem.needsApproval, params: ["network": "friends"])], hostName: "my-mac",
      addresses: ["100.64.0.31"])

    public static let workshopConnecting = Network(name: "workshop", kind: .easyTier, state: .connecting)

    public static let workshopCannotConnect = Network(
      name: "workshop", kind: .easyTier, state: .connecting,
      problems: [Problem(code: Problem.cannotConnect, params: ["network": "workshop"])])

    public static let friendsCannotConnect = Network(
      name: "friends", kind: .tailscale, state: .connecting,
      problems: [Problem(code: Problem.cannotConnect, params: ["network": "friends"])])

    /// Was connected, and lost its servers.
    public static let corpServersLost: Network = {
      var network = corp
      network.problems = [Problem(code: Problem.cannotConnect, params: ["network": "corp"])]
      return network
    }()

    /// The same, because of a proxy.
    public static let corpServersFakeIP: Network = {
      var network = corp
      network.problems = [
        Problem(
          code: Problem.fakeIP,
          params: ["network": "corp", "host": "controlplane.example.com", "address": "198.18.0.7"])
      ]
      return network
    }()

    public static let workshopFakeIP = Network(
      name: "workshop", kind: .easyTier, state: .connecting,
      problems: [
        Problem(
          code: Problem.fakeIP,
          params: ["network": "workshop", "host": "node.example.com", "address": "198.18.0.5"])
      ])

    public static let workshopFailed = Network(
      name: "workshop", kind: .easyTier, state: .failed,
      problems: [
        Problem(
          code: "network_start_failed",
          params: [
            "network": "workshop",
            "detail": "easytier: starting the instance: listen tcp 0.0.0.0:11010: bind: address already in use",
          ])
      ])

    /// Its LANs overlap in every way there is, and an address is taken.
    public static let overlaps = Network(
      name: "office", kind: .tailscale, state: .connected, hostName: "my-mac", addresses: ["100.64.0.12"],
      devices: [
        Device(id: "gate-a", name: "gate-a", addresses: ["100.64.0.40"], routes: ["10.0.5.0/24", "192.168.0.0/16"]),
        Device(id: "gate-b", name: "gate-b", addresses: ["100.64.0.41"], routes: ["10.0.5.0/24", "172.16.8.0/24"]),
        Device(
          id: "nas", name: "nas", addresses: ["100.64.0.2"], localAddresses: ["198.19.7.2"], hasShortName: false),
        Device(
          id: "old-gate", name: "old-gate", addresses: ["100.64.0.42"], routes: ["172.20.0.0/16"], isOnline: false,
          path: .unknown),
      ],
      mappings: [
        Mapping(remote: "10.0.5.0/24", local: "198.19.64.0/24", takenBy: ["home"]),
        Mapping(remote: "100.64.0.2/32", local: "198.19.7.2/32", takenBy: ["home"]),
        Mapping(remote: "172.16.8.0/24", local: nil, takenBy: ["lab"]),
        Mapping(remote: "192.168.1.0/24", local: "198.19.65.0/24", isTakenByLAN: true),
      ],
      magicDNS: MagicDNS(isEnabled: false, suffix: ""))

    /// Names as long as they can be, and addresses that are longer than usual.
    public static let long = Network(
      name: "headquarters-and-all-the-branch-offices-of-the-entire-company", kind: .tailscale, state: .connected,
      hostName: "the-laptop-that-stands-on-the-desk-next-to-the-window-upstairs",
      addresses: ["fd7a:115c:a1e0:ab12:4843:cd96:6258:b240"],
      devices: [
        Device(
          id: "a", name: "build-server-with-the-longest-name-that-a-device-can-ever-have1",
          addresses: ["100.100.100.101"], routes: ["100.100.200.0/24"]),
        Device(
          id: "b", name: "build-server-with-the-longest-name-that-a-device-can-ever-have2",
          addresses: ["fd7a:115c:a1e0:ab12:4843:cd96:6258:b241"], path: .relayed(nil)),
      ],
      mappings: [Mapping(remote: "100.100.200.0/24", local: "198.19.63.0/24", takenBy: ["home"])],
      magicDNS: MagicDNS(isEnabled: true, suffix: "headquarters-and-all-the-branch-offices.example.com"))

    /// The only network of someone with some computers and many servers, half of
    /// them offline.
    public static let servers = Network(
      name: "home", kind: .tailscale, state: .connected, hostName: "macbook-air", addresses: ["100.64.0.5"],
      devices: [
        ("macbook-pro-studio", true), ("de-testing", true), ("us-office", true), ("us-west-control", true),
        ("us-west-landing", true), ("us-west-testing", true), ("us-provider-landing-01", true), ("us-build-m", true),
        ("us-build-s", true), ("us-storage", true), ("us-proxy-three", true), ("us-zone", true), ("iphone-17", false),
        ("macbook-pro", false), ("windows-desktop", false), ("de-landing", false), ("de-control", false),
        ("jp-testing", false), ("jp-landing-02", false), ("sg-testing", false), ("sg-storage", false),
        ("us-east-control", false), ("us-east-landing", false), ("us-east-testing-03", false),
      ].enumerated().map { index, device in
        Device(
          id: device.0, name: device.0, addresses: ["100.\(70 + index * 2).\(146 + index).\(100 + index)"],
          isOnline: device.1, path: device.1 ? .direct : .unknown, system: index == 0 ? "macOS" : "linux",
          endpoint: device.1 ? "192.168.1.\(100 + index):53018" : "")
      },
      magicDNS: MagicDNS(isEnabled: true, suffix: "tail1234.ts.net"))

    /// A network with many devices, some of them offline.
    public static func large(_ count: Int = 200) -> Network {
      Network(
        name: "campus", kind: .tailscale, state: .connected, hostName: "my-mac", addresses: ["100.64.0.200"],
        devices: (0..<count).map { index in
          let name = "device-" + String(repeating: "0", count: 3 - min(3, "\(index)".count)) + "\(index)"
          return Device(
            id: name, name: name, addresses: ["100.64.\(1 + index / 250).\(1 + index % 250)"],
            isOnline: index % 5 != 0, path: index % 3 == 0 ? .unknown : .direct, system: "linux")
        },
        magicDNS: MagicDNS(isEnabled: true, suffix: "tail3456.ts.net"))
    }
  }

  /// Of a Mac without a network connection.
  public static let offline: DaemonStatus = {
    var offline = status([home, Other.workshopConnecting])
    offline.networks[0].state = .connecting
    offline.isOffline = true
    return offline
  }()
}
