import AppKit

// Harbor's two sails and wave, drawn at each standard macOS icon resolution.
let folder = URL(fileURLWithPath: CommandLine.arguments[1])
let space = CGColorSpace(name: CGColorSpace.sRGB)!
func color(_ hex: Int, alpha: CGFloat = 1) -> CGColor {
  CGColor(
    colorSpace: space,
    components: [
      CGFloat(hex >> 16) / 255, CGFloat((hex >> 8) & 255) / 255,
      CGFloat(hex & 255) / 255, alpha,
    ])!
}
func draw(_ pixels: Int) -> Data {
  let c = CGContext(
    data: nil, width: pixels, height: pixels, bitsPerComponent: 8,
    bytesPerRow: 0, space: space, bitmapInfo: CGImageAlphaInfo.premultipliedLast.rawValue)!
  let scale = CGFloat(pixels) / 1024
  c.translateBy(x: 0, y: CGFloat(pixels))
  c.scaleBy(x: scale, y: -scale)

  func shade(_ path: CGPath, _ colors: [Int], _ start: CGPoint, _ end: CGPoint) {
    c.saveGState()
    c.addPath(path)
    c.clip()
    let gradient = CGGradient(
      colorsSpace: space, colors: colors.map { color($0) } as CFArray, locations: nil)!
    c.drawLinearGradient(
      gradient, start: start, end: end,
      options: [.drawsBeforeStartLocation, .drawsAfterEndLocation])
    c.restoreGState()
  }
  let tile = CGPath(
    roundedRect: CGRect(x: 100, y: 100, width: 824, height: 824),
    cornerWidth: 188, cornerHeight: 188, transform: nil)
  c.saveGState()
  c.setShadow(
    offset: CGSize(width: 0, height: -14 * scale), blur: 24 * scale,
    color: color(0x001736, alpha: 0.35))
  c.addPath(tile)
  c.setFillColor(color(0x092e59))
  c.fillPath()
  c.restoreGState()
  c.addPath(tile)
  c.clip()
  shade(tile, [0x167ad1, 0x08478e, 0x06183b], CGPoint(x: 330, y: 92), CGPoint(x: 650, y: 930))

  func sail(_ points: [CGPoint], _ colors: [Int]) {
    let path = CGMutablePath()
    path.addLines(between: points)
    path.closeSubpath()
    let rounded = path.copy(strokingWithWidth: 16, lineCap: .round, lineJoin: .round, miterLimit: 1)
    let shape = path.union(rounded)
    c.saveGState()
    c.setShadow(
      offset: CGSize(width: 0, height: -10 * scale), blur: 18 * scale,
      color: color(0x001536, alpha: 0.4))
    c.addPath(shape)
    c.setFillColor(color(colors.last!))
    c.fillPath()
    c.restoreGState()
    shade(shape, colors, points[0], points[2])
  }
  let gap: CGFloat = pixels <= 32 ? 41 : 31
  sail(
    [CGPoint(x: 512 - gap, y: 218), CGPoint(x: 228, y: 617), CGPoint(x: 512 - gap, y: 617)],
    [0xc4ffff, 0x59d3ff, 0x1aaff7])
  sail(
    [CGPoint(x: 512 + gap, y: 302), CGPoint(x: 512 + gap, y: 617), CGPoint(x: 787, y: 617)],
    [0xffffff, 0xffffff, 0xc3e6ff])

  let wave = CGMutablePath()
  wave.move(to: CGPoint(x: 196, y: 671))
  wave.addCurve(
    to: CGPoint(x: 520, y: 668), control1: CGPoint(x: 335, y: 725),
    control2: CGPoint(x: 394, y: 641))
  wave.addCurve(
    to: CGPoint(x: 834, y: 649), control1: CGPoint(x: 654, y: 700),
    control2: CGPoint(x: 720, y: 713))
  wave.addCurve(
    to: CGPoint(x: 510, y: 773), control1: CGPoint(x: 747, y: 811),
    control2: CGPoint(x: 657, y: 806))
  wave.addCurve(
    to: CGPoint(x: 196, y: 671), control1: CGPoint(x: 395, y: 746),
    control2: CGPoint(x: 304, y: 861))
  wave.closeSubpath()
  shade(wave, [0x99fffa, 0x44dfff, 0x2096ef], CGPoint(x: 480, y: 651), CGPoint(x: 500, y: 809))
  c.addPath(tile)
  c.setStrokeColor(color(0xffffff, alpha: 0.25))
  c.setLineWidth(6)
  c.strokePath()
  return NSBitmapImageRep(cgImage: c.makeImage()!).representation(using: .png, properties: [:])!
}
for size in [16, 32, 128, 256, 512] {
  for density in [1, 2] {
    let suffix = density == 2 ? "@2x" : ""
    try draw(size * density).write(
      to: folder.appendingPathComponent("icon_\(size)x\(size)\(suffix).png"))
  }
}
