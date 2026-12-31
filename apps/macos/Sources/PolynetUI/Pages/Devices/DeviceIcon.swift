import SwiftUI

/// What stands for a device where there is room for more than a symbol.
struct DeviceIcon: View {
  let symbol: String
  let size: CGFloat

  var body: some View {
    let shape = RoundedRectangle(cornerRadius: size * 0.26, style: .continuous)
    Image(systemName: symbol).font(.system(size: size * 0.44))
      .frame(width: size, height: size)
      .background(Color(nsColor: .textBackgroundColor), in: shape)
      .overlay { shape.strokeBorder(Color.primary.opacity(0.08)) }
      .accessibilityHidden(true)
  }
}

/// The full name of a device.
struct DeviceName: View {
  let name: String
  let network: String

  var body: some View {
    Text("\(Text(verbatim: name))\(Text(verbatim: ".\(network)").foregroundStyle(.secondary))")
  }
}
