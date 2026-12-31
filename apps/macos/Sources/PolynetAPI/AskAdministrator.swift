import Foundation
import PolynetCommands
import PolynetModel
import PolynetProcess

extension AdministratorRequest {
  /// Starts the program in the app that asks for the password, and waits for it.
  /// That gives up when the input closes, as long as the user is asked.
  public func ask(input: Pipe, in app: () throws -> URL) -> ServiceOutcome {
    let process = Process()
    process.arguments = arguments
    process.environment = [:]
    process.standardInput = input
    process.standardError = FileHandle.nullDevice
    let output = Pipe()
    process.standardOutput = output
    let text: String
    do {
      process.executableURL = AppProgram.administrator.file(in: try app())
      do {
        try process.run()
      } catch {
        return .failed(ServiceFailure(.programChanged, detail: String(describing: error)))
      }
      text = String(decoding: try output.fileHandleForReading.readToEnd() ?? Data(), as: UTF8.self)
    } catch {
      return .failed(ServiceFailure(.noResult, detail: String(describing: error)))
    }
    process.waitUntilExit()
    // What the system does with a program that is not as it was signed.
    if process.terminationReason == .uncaughtSignal, process.terminationStatus == SIGKILL {
      return .failed(ServiceFailure(.programChanged, detail: "the system ended the program"))
    }
    // The number of a signal is no answer.
    let answer = process.terminationReason == .exit ? Answer(rawValue: process.terminationStatus) : nil
    return switch answer {
    case .done: ServiceOutcome(output: text)
    case .cancelled: .cancelled
    case .changed: .failed(ServiceFailure(.programChanged, detail: text))
    case .failed: .failed(ServiceFailure(.noResult, detail: text))
    case nil: .failed(ServiceFailure(.noResult, detail: "the process ended with \(process.terminationStatus)"))
    }
  }
}
