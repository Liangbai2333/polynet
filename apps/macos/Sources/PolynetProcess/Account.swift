import Foundation

/// The account that this process runs as.
public enum Account {
  /// As the system has it, not the environment.
  public static var name: String { getpwuid(getuid()).map { String(cString: $0.pointee.pw_name) } ?? NSUserName() }

  public static var isAdministrator: Bool {
    let admin: Int32 = 80
    var groups = [Int32](repeating: 0, count: 1024)
    var count = Int32(groups.count)
    getgrouplist(name, Int32(getgid()), &groups, &count)
    return groups.prefix(Int(max(count, 0))).contains(admin)
  }
}
