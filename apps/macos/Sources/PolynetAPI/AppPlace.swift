import Foundation
import PolynetModel

extension AppPlace {
  /// Finds out whether this user can replace an app without anybody's password.
  /// Sparkle is content with less: it asks for the password if this user cannot
  /// write to the app or to its folder, or cannot give a file the app's owner
  /// (SPUSystemNeedsAuthorizationAccessForBundlePath). It must never get to that,
  /// because root would then run a program that is in the app.
  public init(of app: URL, for user: uid_t = geteuid()) {
    guard user != 0 else {
      self = .fixed
      return
    }
    let folder = app.deletingLastPathComponent()
    var volume = statfs()
    if app.pathComponents.contains("AppTranslocation")
      || statfs(app.path, &volume) == 0 && volume.f_flags & UInt32(MNT_RDONLY) != 0
    {
      self = .notMoved
      return
    }
    var information = stat()
    let isReplaceable =
      lstat(app.path, &information) == 0 && information.st_uid == user
      && [app.path, folder.path, NSTemporaryDirectory()].allSatisfy { access($0, W_OK) == 0 }
    self = isReplaceable ? .replaceable : .fixed
  }
}
