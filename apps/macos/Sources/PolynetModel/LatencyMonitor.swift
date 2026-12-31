import Observation

/// Measures again and again how far away a device is, for as long as something
/// shows it.
@MainActor
@Observable
public final class LatencyMonitor {
  public enum Result: Equatable, Sendable {
    case latency(Duration)
    /// The device did not answer in time.
    case noAnswer
    /// The daemon could not even try.
    case failed

    public var latency: Duration? {
      if case .latency(let latency) = self { latency } else { nil }
    }
  }

  public struct Sample: Equatable, Sendable {
    /// When the measurement began, after the first one did.
    public var time: Duration
    public var result: Result

    public init(time: Duration, result: Result) {
      self.time = time
      self.result = result
    }
  }

  /// From the start of one measurement to the start of the next.
  public static let interval = Duration.seconds(1)
  /// How long a sample is kept.
  public static let history = Duration.seconds(60)

  /// The oldest first. Empty until the first measurement is over.
  public private(set) var samples: [Sample] = []

  public init() {}

  /// Starts over: measures at once and then in intervals until the task is
  /// cancelled. No measurement starts before the one before it is over.
  public func run(clock: some Clock<Duration>, ping: () async throws -> Duration?) async {
    samples = []
    let start = clock.now
    while !Task.isCancelled {
      let began = clock.now
      let result: Result
      do {
        result = try await ping().map(Result.latency) ?? .noAnswer
      } catch {
        result = .failed
      }
      // What came of a measurement that was broken off means nothing.
      guard !Task.isCancelled else { return }
      add(Sample(time: start.duration(to: began), result: result))
      try? await clock.sleep(until: began.advanced(by: Self.interval), tolerance: nil)
    }
  }

  private func add(_ sample: Sample) {
    samples.append(sample)
    samples.removeAll { sample.time - $0.time > Self.history }
  }
}
