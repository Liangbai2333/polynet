import Observation

/// Asks the daemon where an address or a domain name leads while the user is
/// typing it.
@MainActor
@Observable
public final class AddressLookUp {
  public enum Answer: Equatable, Sendable {
    case destinations([Destination])
    case failed(DaemonError)
  }

  /// How long the user has to stop typing first.
  public static let pause = Duration.milliseconds(300)

  private var latest: (search: DeviceSearch, answer: Answer)?
  private var asked = 0

  public init() {}

  /// What the daemon said to exactly this. Nil as long as it has not answered.
  public func answer(to search: DeviceSearch) -> Answer? {
    latest?.search == search ? latest?.answer : nil
  }

  /// Asks unless something else is asked in the meantime. An earlier answer to
  /// the same stays until the new one is there.
  public func ask(_ search: DeviceSearch, of daemon: any Daemon, clock: some Clock<Duration>) async {
    asked += 1
    let mine = asked
    guard search.canBeResolved else { return }
    // Unlike sleep(for:), this need not leave the main actor.
    do { try await clock.sleep(until: clock.now.advanced(by: Self.pause), tolerance: nil) } catch { return }
    guard mine == asked else { return }
    let answer: Answer
    do {
      answer = .destinations(try await daemon.resolve(search.text))
    } catch {
      answer = .failed(error as? DaemonError ?? .failed(String(describing: error)))
    }
    // The answers may come in another order than the questions.
    guard mine == asked, !Task.isCancelled else { return }
    latest = (search, answer)
  }
}
