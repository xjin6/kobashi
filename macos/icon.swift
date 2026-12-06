import Cocoa
import ImageIO

func writeSRGB(_ image: CGImage, to destination: URL) throws {
    let data = NSMutableData()
    guard let encoder = CGImageDestinationCreateWithData(data, "public.png" as CFString, 1, nil) else {
        fatalError("Cannot create PNG encoder")
    }
    let properties = [kCGImagePropertyPNGDictionary: [kCGImagePropertyPNGsRGBIntent: 0]] as CFDictionary
    CGImageDestinationAddImage(encoder, image, properties)
    guard CGImageDestinationFinalize(encoder) else { fatalError("Cannot encode sRGB icon") }
    try (data as Data).write(to: destination, options: .atomic)
}

// Keep the established v2.4.3 Dock composition. The source artwork is portrait
// (currently 804 × 1024), so thumbnailing preserves its proportions: 518 × 660,
// not a stretched 660 × 660. Build one 1024 master, then use the same sips resize
// path as the previous packager for every ICNS representation.
guard CommandLine.arguments.count == 3,
      let image = NSImage(contentsOfFile: CommandLine.arguments[1]),
      let sourceData = try? Data(contentsOf: URL(fileURLWithPath: CommandLine.arguments[1])),
      let source = NSBitmapImageRep(data: sourceData) else {
    fputs("Usage: swift icon.swift <source.png> <output.iconset>\n", stderr)
    exit(1)
}
let folder = URL(fileURLWithPath: CommandLine.arguments[2], isDirectory: true)
try FileManager.default.createDirectory(at: folder, withIntermediateDirectories: true)
let canvas = 1024
let squircle = 824
let radius = 185
let art = 660
let xNudge = -24
let factor = min(1.0, Double(art) / Double(source.pixelsWide), Double(art) / Double(source.pixelsHigh))
let width = Int((Double(source.pixelsWide) * factor).rounded())
let height = Int((Double(source.pixelsHigh) * factor).rounded())
let x = (canvas - width) / 2 + xNudge
let top = (canvas - height) / 2
let bottom = canvas - top - height
let pad = (canvas - squircle) / 2

// Avoid display-dependent DeviceRGB: the old untagged PNG artwork is sRGB,
// and Dock assets must keep those colors on every build host and display.
guard let colorSpace = CGColorSpace(name: CGColorSpace.sRGB),
      let bitmapContext = CGContext(data: nil, width: canvas, height: canvas,
                                    bitsPerComponent: 8, bytesPerRow: canvas * 4,
                                    space: colorSpace, bitmapInfo: CGImageAlphaInfo.premultipliedLast.rawValue) else {
    fatalError("Cannot create icon bitmap")
}
bitmapContext.clear(CGRect(x: 0, y: 0, width: canvas, height: canvas))
let context = NSGraphicsContext(cgContext: bitmapContext, flipped: false)
NSGraphicsContext.saveGraphicsState()
NSGraphicsContext.current = context
context.imageInterpolation = .high
// Pillow's old rounded_rectangle creates a hard-edged 1024 mask. Antialiasing
// comes from resizing that master, rather than drawing a different mask at
// each ICNS size.
context.cgContext.setShouldAntialias(false)
NSColor.white.setFill()
NSBezierPath(roundedRect: NSRect(x: pad, y: pad, width: squircle, height: squircle),
             xRadius: CGFloat(radius), yRadius: CGFloat(radius)).fill()
context.cgContext.setShouldAntialias(true)
image.draw(in: NSRect(x: x, y: bottom, width: width, height: height),
           from: .zero, operation: .sourceOver, fraction: 1)
NSGraphicsContext.restoreGraphicsState()
guard let rendered = bitmapContext.makeImage() else {
    fatalError("Cannot encode icon")
}
let master = folder.deletingLastPathComponent().appendingPathComponent(".kobashi-icon-master-\(UUID().uuidString).png")
try writeSRGB(rendered, to: master)
defer { try? FileManager.default.removeItem(at: master) }
for size in [16, 32, 128, 256, 512] {
    for scale in [1, 2] {
        let pixels = size * scale
        let suffix = scale == 2 ? "@2x" : ""
        let output = folder.appendingPathComponent("icon_\(size)x\(size)\(suffix).png")
        let resize = Process()
        resize.executableURL = URL(fileURLWithPath: "/usr/bin/sips")
        resize.arguments = ["-z", String(pixels), String(pixels), master.path, "--out", output.path]
        resize.standardOutput = FileHandle.nullDevice
        try resize.run()
        resize.waitUntilExit()
        guard resize.terminationStatus == 0 else { fatalError("Cannot resize Dock icon") }
        // sips may express sRGB as gAMA/cHRM instead of an explicit sRGB tag.
        // Retag (without changing pixel values) so every ICNS representation
        // carries the same unambiguous sRGB interpretation.
        guard let resized = NSBitmapImageRep(data: try Data(contentsOf: output)),
              let srgb = resized.retagging(with: .sRGB),
              let image = srgb.cgImage else {
            fatalError("Cannot tag Dock icon as sRGB")
        }
        try writeSRGB(image, to: output)
    }
}
