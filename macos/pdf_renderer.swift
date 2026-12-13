// Isolated Core Graphics decoder. Paths are fixed inside the private temporary
// directory created by the Go gateway. No client file path or URL is accepted.
import Foundation
import CoreGraphics
import ImageIO
import UniformTypeIdentifiers

let args = CommandLine.arguments
guard args.count == 6, let pageLimit = Int(args[1]), (1...12).contains(pageLimit),
      let byteLimit = Int(args[2]), let totalLimit = Int(args[3]),
      let edge = Int(args[5]), (1...1600).contains(edge),
      ["image/jpeg", "image/png"].contains(args[4]) else { exit(2) }
let documentURL = URL(fileURLWithPath: FileManager.default.currentDirectoryPath).appendingPathComponent("input.pdf")
guard let document = CGPDFDocument(documentURL as CFURL), !document.isEncrypted,
      document.numberOfPages > 0 else { exit(3) }
guard document.numberOfPages <= pageLimit else { exit(4) }
let type = args[4] == "image/jpeg" ? UTType.jpeg : UTType.png
var remaining = totalLimit
for n in 1...document.numberOfPages {
    autoreleasepool {
        guard let page = document.page(at: n) else { exit(3) }
        let box = page.getBoxRect(.cropBox).standardized
        guard box.width > 0, box.height > 0, box.width.isFinite, box.height.isFinite else { exit(3) }
        let sideways = page.rotationAngle % 180 != 0
        let width = sideways ? box.height : box.width
        let height = sideways ? box.width : box.height
        let longest = max(width, height)
        let w = max(1, Int((width / longest * CGFloat(edge)).rounded()))
        let h = max(1, Int((height / longest * CGFloat(edge)).rounded()))
        let target = CGRect(x: 0, y: 0, width: w, height: h)
        guard let context = CGContext(data: nil, width: w, height: h, bitsPerComponent: 8,
                                      bytesPerRow: 0, space: CGColorSpace(name: CGColorSpace.sRGB)!,
                                      bitmapInfo: CGImageAlphaInfo.noneSkipLast.rawValue) else { exit(3) }
        context.setFillColor(red: 1, green: 1, blue: 1, alpha: 1)
        context.fill(target)
        // Quartz fits a small PDF inside a larger destination without enlarging
        // it. Scale the bitmap context explicitly, then apply crop/rotation in
        // PDF user-space units so scanned pages and small lettering fill it.
        context.scaleBy(x: CGFloat(w) / width, y: CGFloat(h) / height)
        let orientedBox = CGRect(x: 0, y: 0, width: width, height: height)
        context.concatenate(page.getDrawingTransform(.cropBox, rect: orientedBox, rotate: 0, preserveAspectRatio: true))
        context.drawPDFPage(page)
        let data = NSMutableData()
        guard let image = context.makeImage(),
              let writer = CGImageDestinationCreateWithData(data, type.identifier as CFString, 1, nil) else { exit(3) }
        CGImageDestinationAddImage(writer, image, [kCGImageDestinationLossyCompressionQuality: 0.84] as CFDictionary)
        guard CGImageDestinationFinalize(writer) else { exit(3) }
        guard data.length > 0, data.length <= byteLimit, data.length <= remaining else { exit(5) }
        remaining -= data.length
        let path = documentURL.deletingLastPathComponent().appendingPathComponent(String(format: "page-%02d", n))
        do { try (data as Data).write(to: path, options: .withoutOverwriting) } catch { exit(3) }
    }
}
print(document.numberOfPages)
