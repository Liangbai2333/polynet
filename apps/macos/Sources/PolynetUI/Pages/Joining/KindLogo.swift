import AppKit
import PolynetModel
import SwiftUI

/// The logo of Tailscale or EasyTier on a white tile, as in their own apps. The
/// files in Resources/Brands are links to assets/brands.
struct KindLogo: View {
  let kind: Network.Kind

  var body: some View {
    Image(nsImage: Self.images[kind]!).resizable().interpolation(.high)
      // Both look equally large.
      .frame(width: kind == .tailscale ? 31 : 34, height: kind == .tailscale ? 31 : 34)
      .frame(width: 48, height: 48)
      .background(.white)
      .clipShape(.rect(cornerRadius: 11, style: .continuous))
      .overlay { RoundedRectangle(cornerRadius: 11, style: .continuous).strokeBorder(.black.opacity(0.06)) }
      .accessibilityHidden(true)
  }

  private static let images: [Network.Kind: NSImage] = [
    .tailscale: image("tailscale", "svg"), .easyTier: image("easytier", "png"),
  ]

  private static func image(_ name: String, _ type: String) -> NSImage {
    guard let file = Bundle.module.url(forResource: name, withExtension: type), let image = NSImage(contentsOf: file)
    else { fatalError("\(name).\(type) is missing") }
    return image
  }
}
