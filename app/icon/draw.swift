// Draws the app's icon, the swipe of the first screen (Trail in Runner/Look.swift) with fewer and bolder rings:
//   cd icon && swift draw.swift
// The pictures are in git, so this only has to run after a change here.
import AppKit

func color(_ v: UInt32, _ a: CGFloat = 1) -> CGColor { CGColor(srgbRed: CGFloat(v >> 16) / 255, green: CGFloat(v >> 8 & 255) / 255, blue: CGFloat(v & 255) / 255, alpha: a) }

func draw(_ name: String, ground: UInt32, swipe: UInt32) {
    // Without an alpha channel, which iOS doesn't want in an icon.
    let g = CGContext(data: nil, width: 1024, height: 1024, bitsPerComponent: 8, bytesPerRow: 0, space: CGColorSpace(name: CGColorSpace.sRGB)!, bitmapInfo: CGImageAlphaInfo.noneSkipLast.rawValue)!
    g.setFillColor(color(ground)); g.fill(CGRect(x: 0, y: 0, width: 1024, height: 1024))
    g.translateBy(x: 0, y: 1024); g.scaleBy(x: 1, y: -1) // y goes down
    // The drawing reaches from 75 to 895 and from 170 to 810. Put its middle in the middle, a little smaller.
    g.translateBy(x: 512, y: 512); g.scaleBy(x: 0.92, y: 0.92); g.translateBy(x: -485, y: -490)
    for i in (0..<9).reversed() {
        let k = CGFloat(i) / 8, r = 205 - 150 * k
        let c = CGPoint(x: 690 - 560 * k, y: 375 + 255 * sin(k * .pi * 0.9) + 95 * k)
        let e = CGRect(x: c.x - r, y: c.y - r, width: 2 * r, height: 2 * r)
        g.setFillColor(color(i == 0 ? swipe : ground)); g.fillEllipse(in: e)
        if i > 0 { g.setStrokeColor(color(swipe, 1 - 0.55 * k)); g.setLineWidth(20 * (1 - 0.45 * k)); g.strokeEllipse(in: e) }
    }
    let png = NSBitmapImageRep(cgImage: g.makeImage()!).representation(using: .png, properties: [:])!
    try! png.write(to: URL(fileURLWithPath: "Assets.xcassets/AppIcon.appiconset/\(name).png"))
}

draw("light", ground: 0xEDF2F2, swipe: 0xF2481B)
draw("dark", ground: 0x0B1417, swipe: 0xFF6A3D)
// iOS colors this one itself.
draw("tinted", ground: 0x000000, swipe: 0xFFFFFF)
