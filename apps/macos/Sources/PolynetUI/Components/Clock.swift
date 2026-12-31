import SwiftUI

extension EnvironmentValues {
  /// The time for what the app does again and again or after a pause. Pictures
  /// have one that does not make them wait.
  @Entry public var clock: any Clock<Duration> = ContinuousClock()
}
