import PolynetModel
import Testing

@testable import PolynetAPI

@Suite struct ServiceOutcomeTests {
  @Test func done() {
    let output = "{\"ok\":true,  \"service\":\"SERVICE_STATE_RUNNING\", \"version\":\"v0.2.0\"}\r\rexit 0"
    #expect(ServiceOutcome(output: output) == .done(warnings: []))
    #expect(ServiceOutcome(output: output.replacing("\r", with: "\n")) == .done(warnings: []))
  }

  @Test func warnings() {
    let output = """
      {"ok":true, "warnings":[{"code":"device_not_removed", "params":{"network":"home"}}], \
      "service":"SERVICE_STATE_NOT_INSTALLED"}\r\rexit 0
      """
    #expect(
      ServiceOutcome(output: output)
        == .done(warnings: [Problem(code: "device_not_removed", params: ["network": "home"])]))
  }

  @Test(arguments: [
    ("SERVICE_STATE_NOT_INSTALLED", ServiceFailure.State.notInstalled), ("SERVICE_STATE_STOPPED", .stopped),
    ("SERVICE_STATE_RUNNING", .running), ("SERVICE_STATE_FAILING", .failing), ("SERVICE_STATE_UNSPECIFIED", .unknown),
    // Of a later version.
    ("SERVICE_STATE_ASLEEP", .unknown),
  ])
  func failed(_ name: String, _ state: ServiceFailure.State) {
    let output = """
      {"problems":[{"code":"service_start_failed", "params":{"detail":"a \\"b\\"\\nc", "version":"v0.3.0"}}], \
      "detail":"Error: a\\nc", "service":"\(name)", "mood":{"color":["blue"]}}\r\rexit 1
      """
    let problem = Problem(code: "service_start_failed", params: ["detail": "a \"b\"\nc", "version": "v0.3.0"])
    #expect(
      ServiceOutcome(output: output)
        == .failed(ServiceFailure(.problems([problem]), detail: "Error: a\nc", state: state)))
  }

  @Test func withoutAState() {
    let output = "{\"problems\":[{\"code\":\"service_busy\"}],\"detail\":\"busy\"}\r\rexit 1"
    #expect(
      ServiceOutcome(output: output)
        == .failed(ServiceFailure(.problems([Problem(code: "service_busy")]), detail: "busy")))
  }

  @Test(arguments: [
    "", "exit 0", "exit 1", "\r\rexit 137", "{}\r\rexit 1", "{\"ok\":true", "{\"ok\":true}", "{\"ok\":true}\r\rexit 1",
    "{\"problems\":[{\"code\":\"service_busy\"}]}\r\rexit 0", "{\"ok\":true, \"serv\r\rexit 0", "[]\r\rexit 0",
    "no folder", "no copy", "dyld: not found\r\rexit 134",
  ])
  func noResult(_ output: String) throws {
    guard case .failed(let failure) = ServiceOutcome(output: output) else { return #expect(Bool(false), "\(output)") }
    #expect(failure.reason == .noResult)
    #expect(failure.state == .unknown)
    #expect(failure.detail.contains(output.debugDescription))
  }

  @Test(arguments: ["changed", "missing", "changed\r"])
  func anotherProgram(_ output: String) {
    guard case .failed(let failure) = ServiceOutcome(output: output) else { return #expect(Bool(false)) }
    #expect(failure.reason == .programChanged)
  }

  @Test func sayingChangedIsNotEnough() {
    let output = "changed\r{\"ok\":true}\r\rexit 0"
    guard case .failed(let failure) = ServiceOutcome(output: output) else { return #expect(Bool(false)) }
    #expect(failure.reason == .noResult)
  }
}
