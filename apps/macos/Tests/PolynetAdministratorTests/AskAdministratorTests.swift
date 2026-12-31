import Foundation
import PolynetAPI
import PolynetCommands
import PolynetModel
import PolynetProcess
import Testing

/// What the app makes of the end of the program that asks for the password. Here
/// that is a script.
@Suite struct AskAdministratorTests {
  private func ask(_ script: String?, _ request: AdministratorRequest = AdministratorRequest(.start)) throws -> ServiceOutcome {
    let app = URL(filePath: "/private/tmp/polynet-test-\(UUID().uuidString)/Polynet.app")
    defer { try? FileManager.default.removeItem(at: app.deletingLastPathComponent()) }
    if let script {
      let program = AppProgram.administrator.file(in: app)
      try FileManager.default.createDirectory(at: program.deletingLastPathComponent(), withIntermediateDirectories: true)
      try Data(("#!/bin/sh\n" + script).utf8).write(to: program)
      try #require(chmod(program.path, 0o755) == 0)
    }
    return try limited(app.path) { request.ask(input: Pipe()) { app } }
  }

  @Test func answers() throws {
    #expect(try ask(#"printf '{"ok":true}\r\rexit 0'"#) == .done(warnings: []))
    #expect(try ask("exit 10") == .cancelled)
    #expect(try ask("printf why; exit 11") == .failed(ServiceFailure(.programChanged, detail: "why")))
    #expect(try ask("printf why; exit 12") == .failed(ServiceFailure(.noResult, detail: "why")))
    #expect(try ask("exit 3") == .failed(ServiceFailure(.noResult, detail: "the process ended with 3")))
  }

  /// The numbers of the signals are also those of answers.
  @Test(arguments: [("BUS", 10), ("SEGV", 11), ("SYS", 12)])
  func itIsGone(_ signal: String, _ number: Int) throws {
    #expect(
      try ask("printf why; kill -\(signal) $$; sleep 5")
        == .failed(ServiceFailure(.noResult, detail: "the process ended with \(number)")))
  }

  @Test func thereIsNone() throws {
    guard case .failed(let failure) = try ask(nil) else { return #expect(Bool(false)) }
    #expect(failure.reason == .programChanged)
    #expect(failure.detail != "")
  }

  /// The system does that if the program is not as it was signed.
  @Test func itIsKilled() throws {
    let failure = ServiceFailure(.programChanged, detail: "the system ended the program")
    #expect(try ask("kill -KILL $$; sleep 5") == .failed(failure))
  }

  @Test func whatItIsTold() throws {
    let request = AdministratorRequest(.uninstall(deletesData: true))
    let outcome = try ask(#"printf '%s ' "$@"; /usr/bin/env | /usr/bin/grep -c HOME; exit 12"#, request)
    #expect(outcome == .failed(ServiceFailure(.noResult, detail: "uninstall-data \(request.id.uuidString) 0\n")))
  }
}
