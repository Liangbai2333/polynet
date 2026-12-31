import AppKit
import PolynetModel
import PolynetUI
import SwiftUI

/// SwiftUI only provides the menus. The windows belong to the delegate: the main
/// one comes and goes while the app keeps running in the menu bar.
@main struct PolynetApp: App {
  @NSApplicationDelegateAdaptor private var delegate: AppDelegate

  var body: some Scene {
    // An app needs a scene, and this one stays closed until its command is
    // used, which the menus do not have.
    Settings { EmptyView() }
      .commands {
        CommandGroup(replacing: .appInfo) {
          Button(L10n.aboutApp, action: showAbout)
          if let update = delegate.model.update { UpdateCommands(update: update, navigator: delegate.model.navigator) }
        }
        CommandGroup(after: .appInfo) { UninstallCommand(model: delegate.model, uninstall: delegate.uninstall) }
        CommandGroup(replacing: .appSettings) {}
        CommandGroup(replacing: .systemServices) {}
        CommandGroup(replacing: .newItem) {}
        CommandGroup(replacing: .help) {}
      }
  }

  private func showAbout() {
    let style = NSMutableParagraphStyle()
    style.alignment = .center
    let attributes: [NSAttributedString.Key: Any] = [
      .font: NSFont.systemFont(ofSize: NSFont.smallSystemFontSize), .foregroundColor: NSColor.labelColor,
      .paragraphStyle: style,
    ]
    let note = NSMutableAttributedString(string: String(localized: L10n.aboutNotAffiliated), attributes: attributes)
    // The panel opens it in the program for text files.
    if let licenses = Bundle.main.url(forResource: "Licenses", withExtension: "txt") {
      note.append(NSAttributedString(string: "\n\n", attributes: attributes))
      note.append(
        NSAttributedString(
          string: String(localized: L10n.aboutLicenses), attributes: attributes.merging([.link: licenses]) { $1 }))
    }
    NSApp.orderFrontStandardAboutPanel(
      options: [.applicationVersion: BundledProgram.version, .version: "", .credits: note])
  }
}

private struct UpdateCommands: View {
  let update: AppUpdate
  let navigator: Navigator

  var body: some View {
    Button(L10n.menuCheckForUpdates) { Task { await update.checkNow() } }
      .disabled(update.isChecking || update.isInstalling || navigator.sheet != nil)
    Toggle(
      L10n.menuCheckAutomatically,
      isOn: Binding { update.checksAutomatically == true } set: { update.setChecksAutomatically($0) })
  }
}

private struct UninstallCommand: View {
  let model: Model
  let uninstall: () -> Void

  var body: some View {
    Button(L10n.appMenuUninstall, action: uninstall)
      .disabled(!model.service.isInstalled || model.service.isBusy || model.navigator.sheet != nil)
  }
}
