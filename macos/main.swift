import Cocoa

let UI_PORT = 18922

struct NativeColors {
    let background, text, muted, panel, border, button, hover, input: NSColor
    let accent, secondary, danger, track, on, tile, badge: NSColor
    let connected, disconnected: NSColor

    static var dark: Bool { NSApp.effectiveAppearance.bestMatch(from: [.darkAqua, .aqua]) == .darkAqua }
    static func rgba(_ value: UInt32, _ alpha: CGFloat) -> NSColor { rgb(value).withAlphaComponent(alpha) }
    var card: NSColor { Self.dark ? Self.rgba(0x161b22,0.85) : Self.rgba(0xffffff,0.9) }
    var buttonBorder: NSColor { Self.dark ? Self.rgba(0x30363d,0.8) : Self.rgba(0x2e8b57,0.25) }
    var hoverBorder: NSColor { Self.dark ? Self.rgba(0x58a6ff,0.3) : Self.rgba(0x22c55e,0.5) }
    var codeBorder: NSColor { Self.dark ? Self.rgba(0x30363d,0.6) : Self.rgba(0x2e8b57,0.15) }
    var tileBorder: NSColor { Self.dark ? Self.rgba(0x525860,0.5) : Self.rgba(0x2e8b57,0.15) }
    var badgeBorder: NSColor { Self.dark ? Self.rgba(0x58a6ff,0.2) : Self.rgba(0x22c55e,0.25) }
    var badgeText: NSColor { Self.dark ? Self.rgb(0x58a6ff) : Self.rgb(0x16a34a) }
    var toggleBorder: NSColor { Self.dark ? Self.rgb(0x30363d) : Self.rgb(0x9ca3af) }
    var dot: NSColor { Self.dark ? Self.rgb(0x58a6ff) : Self.rgb(0x3fb950) }
    var dotGray: NSColor { Self.dark ? Self.rgb(0x484f58) : Self.rgb(0x9ca3af) }
    var dotShadow: NSColor { Self.dark ? Self.rgba(0x58a6ff,0.35) : Self.rgba(0x3fb950,0.4) }
    var onShadow: NSColor { on.withAlphaComponent(Self.dark ? 0.25 : 0.3) }
    var spinnerBorder: NSColor {Self.dark ? Self.rgba(0x30363d,0.8):Self.rgba(0x2e8b57,0.2)}

    static func rgb(_ value: UInt32) -> NSColor {
        NSColor(srgbRed: CGFloat((value >> 16) & 255) / 255,
                green: CGFloat((value >> 8) & 255) / 255,
                blue: CGFloat(value & 255) / 255, alpha: 1)
    }

    static var current: NativeColors {
        let dark = Self.dark
        let c: [NSColor] = dark
            ? [rgb(0x0a0c10),rgb(0xe6edf3),rgb(0x8b949e),rgba(0x21262d,0.85),rgba(0x30363d,0.5),rgba(0x21262d,0.8),rgba(0x30363d,0.8),rgba(0x0d1117,0.8),rgb(0x58a6ff),rgb(0xa371f7),rgb(0xf85149),rgb(0x21262d),rgb(0x1f6feb),rgba(0x3c424a,0.55),rgba(0x58a6ff,0.1)]
            : [rgb(0xf0f4f0),rgb(0x1a2e1a),rgb(0x5a6e5a),rgba(0xf0fdf4,0.6),rgba(0x2e8b57,0.12),rgba(0xffffff,0.9),rgba(0xf0fdf4,0.9),rgba(0xf0fdf4,0.8),rgb(0x15803d),rgb(0x0891b2),rgb(0xdc2626),rgb(0xd1d5db),rgb(0x238636),rgba(0xffffff,0.9),rgba(0x22c55e,0.1)]
        let high = NSWorkspace.shared.accessibilityDisplayShouldIncreaseContrast
        return NativeColors(background: c[0], text: c[1], muted: high ? c[1] : c[2], panel: c[3],
                            border: high ? c[1] : c[4], button: c[5], hover: c[6], input: c[7],
                            accent: c[8], secondary: c[9], danger: c[10], track: c[11],
                            on: c[12], tile: c[13], badge: c[14],
                            connected: high ? c[1] : rgb(dark ? 0x3fb950 : 0x15803d),
                            disconnected: high ? c[1] : rgb(dark ? 0x9ca3af : 0x6b7280))
    }
}

// The historical CSS radial background and card tint are precomposited once per
// theme into alpha-255 pixels. The runtime image is generated from the original
// constants, not a screenshot or a live behind-window material.
enum NativeBackground {
    static var cache: [Bool:NSImage] = [:]
    static func image(dark: Bool) -> NSImage {
        if let image=cache[dark] {return image}
        let w=400,h=456
        let base: UInt32=dark ? 0x0a0c10 : 0xf0f4f0
        let layers: [(Double,Double,Double,Double,UInt32)] = dark
          ? [(0.5,0.8,0.5,0.12,0x8867ff),(0.8,0.2,0.5,0.12,0x3fb950),(0.2,0.5,0.6,0.15,0x58a6ff)]
          : [(0.5,0.8,0.5,0.06,0x4ade80),(0.8,0.2,0.5,0.08,0x10b981),(0.2,0.5,0.6,0.10,0x22c55e)]
        func channels(_ rgb: UInt32)->SIMD3<Double> {SIMD3(Double((rgb>>16)&255),Double((rgb>>8)&255),Double(rgb&255))}
        var raw=[SIMD3<Double>](repeating:.zero,count:w*h)
        for y in 0..<h {for x in 0..<w {
            var color=channels(base)
            for (cx,cy,stop,opacity,rgb) in layers {
                let rx=max(cx,1-cx)*Double(w)*sqrt(2),ry=max(cy,1-cy)*Double(h)*sqrt(2)
                let distance=hypot((Double(x)+0.5-cx*Double(w))/rx,(Double(y)+0.5-cy*Double(h))/ry)
                let alpha=opacity*max(0,1-distance/stop)
                color=color*(1-alpha)+channels(rgb)*alpha
            }
            raw[y*w+x]=color
        }}
        var kernel=(-60...60).map {exp(-Double($0*$0)/800)}
        let sum=kernel.reduce(0,+);kernel=kernel.map{$0/sum}
        var horizontal=[SIMD3<Double>](repeating:.zero,count:w*h)
        for y in 0..<h {for x in 0..<w {var color=SIMD3<Double>.zero;for k in 0..<121 {color += raw[y*w+max(0,min(w-1,x+k-60))]*kernel[k]};horizontal[y*w+x]=color}}
        let bitmap=NSBitmapImageRep(bitmapDataPlanes:nil,pixelsWide:w,pixelsHigh:h,bitsPerSample:8,samplesPerPixel:4,hasAlpha:true,isPlanar:false,colorSpaceName:.deviceRGB,bytesPerRow:w*4,bitsPerPixel:32)!
        let pixels=bitmap.bitmapData!,card=channels(dark ? 0x161b22 : 0xffffff),alpha=dark ? 0.85 : 0.9
        for y in 0..<h {for x in 0..<w {var color=SIMD3<Double>.zero;for k in 0..<121 {color += horizontal[max(0,min(h-1,y+k-60))*w+x]*kernel[k]};color=color*(1-alpha)+card*alpha
            for c in 0..<3 {pixels[(y*w+x)*4+c]=UInt8(max(0,min(255,color[c].rounded())))};pixels[(y*w+x)*4+3]=255
        }}
        bitmap.setProperty(.colorSyncProfileData,withValue:NSColorSpace.sRGB.iccProfileData!)
        let image=NSImage(size:NSSize(width:w,height:h));image.addRepresentation(bitmap);cache[dark]=image;return image
    }
}

func withShadow(_ color: NSColor, blur: CGFloat, y: CGFloat = 0, draw: ()->Void) {
    NSGraphicsContext.saveGraphicsState()
    let shadow=NSShadow();shadow.shadowColor=color;shadow.shadowBlurRadius=blur;shadow.shadowOffset=NSSize(width:0,height:-y);shadow.set()
    draw();NSGraphicsContext.restoreGraphicsState()
}

func cssEase(_ t: Double, x1: Double = 0.42, y1: Double = 0, x2: Double = 0.58, y2: Double = 1)->Double {
    let t=max(0,min(1,t));var lo=0.0,hi=1.0
    for _ in 0..<24 {let u=(lo+hi)/2;let x=3*(1-u)*(1-u)*u*x1+3*(1-u)*u*u*x2+u*u*u;if x<t {lo=u}else{hi=u}}
    let u=(lo+hi)/2;return 3*(1-u)*(1-u)*u*y1+3*(1-u)*u*u*y2+u*u*u
}
func cssPulse(_ time: Double)->CGFloat {
    let phase=time.truncatingRemainder(dividingBy:2)
    return CGFloat(phase<1 ? 1-0.5*cssEase(phase) : 0.5+0.5*cssEase(phase-1))
}
func disconnectFillAlpha(_ progress:CGFloat)->CGFloat {0.055*progress}
func disconnectBorderAlpha(_ progress:CGFloat)->CGFloat {0.24+0.36*progress}
func nextThemeMode(currentDark:Bool,systemDark:Bool)->String {
    let nextDark = !currentDark
    return nextDark==systemDark ? "system":nextDark ? "dark":"light"
}

func statusBarKobashiImage() -> NSImage {
    let image = NSImage(size: NSSize(width: 18, height: 18), flipped: false) { _ in
        let mark = NSBezierPath()
        mark.move(to: NSPoint(x: 13.5, y: 2.5))
        mark.line(to: NSPoint(x: 4.5, y: 9))
        mark.line(to: NSPoint(x: 13.5, y: 15.5))
        mark.lineWidth = 2.4
        mark.lineCapStyle = .round
        mark.lineJoinStyle = .round
        NSColor.black.setStroke()
        mark.stroke()
        return true
    }
    image.isTemplate = true
    image.accessibilityDescription = "Kobashi"
    return image
}

func visibleArtworkBounds(_ source: NSImage) -> NSRect? {
    guard let data = source.tiffRepresentation,
          let bitmap = NSBitmapImageRep(data: data),
          bitmap.pixelsWide > 0, bitmap.pixelsHigh > 0 else { return nil }
    var minX = bitmap.pixelsWide, minY = bitmap.pixelsHigh, maxX = -1, maxY = -1
    for y in 0..<bitmap.pixelsHigh {
        for x in 0..<bitmap.pixelsWide {
            if (bitmap.colorAt(x: x, y: y)?.alphaComponent ?? 0) < 0.05 { continue }
            minX = min(minX, x); minY = min(minY, y)
            maxX = max(maxX, x); maxY = max(maxY, y)
        }
    }
    guard maxX >= minX, maxY >= minY else { return nil }
    let sx = source.size.width / CGFloat(bitmap.pixelsWide)
    let sy = source.size.height / CGFloat(bitmap.pixelsHigh)
    return NSRect(x: CGFloat(minX) * sx, y: CGFloat(minY) * sy,
                  width: CGFloat(maxX - minX + 1) * sx,
                  height: CGFloat(maxY - minY + 1) * sy)
}

var bundledMenuArtworkSources: [String: (source: NSImage, crop: NSRect)] = [:]
func bundledMenuArtwork(_ name: String, opacity: CGFloat = 1) -> NSImage? {
    let artwork: (source: NSImage, crop: NSRect)
    if let cached = bundledMenuArtworkSources[name] {
        artwork = cached
    } else {
        guard let url = Bundle.main.url(forResource: name, withExtension: "png"),
              let source = NSImage(contentsOf: url), source.size.width > 0, source.size.height > 0 else { return nil }
        artwork = (source, visibleArtworkBounds(source) ?? NSRect(origin: .zero, size: source.size))
        bundledMenuArtworkSources[name] = artwork
    }
    let source = artwork.source, crop = artwork.crop
    let logicalSize: CGFloat = name == "grok" ? 18 : 16
    let image = NSImage(size: NSSize(width: logicalSize, height: logicalSize), flipped: false) { box in
        let scale = min(box.width / crop.width, box.height / crop.height)
        let size = NSSize(width: crop.width * scale, height: crop.height * scale)
        let target = NSRect(x: box.midX - size.width / 2, y: box.midY - size.height / 2,
                            width: size.width, height: size.height)
        source.draw(in: target, from: crop, operation: .sourceOver, fraction: opacity,
                    respectFlipped: false, hints: [.interpolation: NSImageInterpolation.high])
        return true
    }
    image.isTemplate = true
    return image
}

func rounded(_ rect: NSRect, radius: CGFloat, fill: NSColor, border: NSColor) {
    let path = NSBezierPath(roundedRect: rect.insetBy(dx: 0.5, dy: 0.5), xRadius: radius, yRadius: radius)
    fill.setFill()
    path.fill()
    border.setStroke()
    path.lineWidth = 1
    path.stroke()
}

func nativeText(_ text: String, in rect: NSRect, font: NSFont, color: NSColor,
                alignment: NSTextAlignment = .left, wrap: Bool = false, lineHeight: CGFloat? = nil) {
    let paragraph = NSMutableParagraphStyle()
    paragraph.alignment = alignment
    paragraph.lineBreakMode = wrap ? .byWordWrapping:.byTruncatingTail
    if let lineHeight {paragraph.minimumLineHeight=lineHeight;paragraph.maximumLineHeight=lineHeight}
    var attributes:[NSAttributedString.Key:Any]=[.font:font,.foregroundColor:color,.paragraphStyle:paragraph]
    if let lineHeight {attributes[.baselineOffset]=(lineHeight-floor(font.ascender-font.descender))/2}
    (text as NSString).draw(in:rect,withAttributes:attributes)
}

func gradientText(_ text: String, in rect: NSRect, font: NSFont, centered: Bool = false, spacing: CGFloat = 0) {
    let colors = NativeColors.current
    let mask = NSImage(size: rect.size, flipped: true) { box in
        let paragraph = NSMutableParagraphStyle()
        paragraph.alignment = centered ? .center : .left
        var attributes: [NSAttributedString.Key:Any] = [.font:font,.foregroundColor:NSColor.white,.paragraphStyle:paragraph]
        if spacing != 0 {attributes[.kern]=spacing}
        (text as NSString).draw(in:box,withAttributes:attributes)
        return true
    }
    let image = NSImage(size: rect.size, flipped: true) { box in
        let ctx=NSGraphicsContext.current!.cgContext
        mask.draw(in:box,from:.zero,operation:.sourceOver,fraction:1)
        ctx.setBlendMode(.sourceIn)
        let gradient=CGGradient(colorsSpace:CGColorSpace(name:CGColorSpace.sRGB),colors:[colors.accent.cgColor,colors.secondary.cgColor] as CFArray,locations:[0,1])!
        let length=(box.width+box.height)/4
        ctx.drawLinearGradient(gradient,start:CGPoint(x:box.midX-length,y:box.midY-length),end:CGPoint(x:box.midX+length,y:box.midY+length),options:[.drawsBeforeStartLocation,.drawsAfterEndLocation])
        return true
    }
    image.draw(in: rect, from: .zero, operation: .sourceOver, fraction: 1, respectFlipped: false, hints: nil)
}

// Static labels own exactly one drawing path. A selectable NSTextField would
// install AppKit's field editor on top of this custom text, drawing it twice.
class NativeLabel: NSView {
    var stringValue: String {didSet {needsDisplay=true;setAccessibilityValue(stringValue)}}
    var font: NSFont? = .systemFont(ofSize:14) {didSet {needsDisplay=true}}
    var textColor: NSColor? {didSet {needsDisplay=true}}
    var alignment: NSTextAlignment = .left {didSet {needsDisplay=true}}
    var richText: NSAttributedString? {didSet {needsDisplay=true}}
    var fixedLineHeight: CGFloat? {didSet {needsDisplay=true}}
    init(wrappingLabelWithString text:String) {
        stringValue=text
        super.init(frame:.zero)
        setAccessibilityElement(true)
        setAccessibilityRole(.staticText)
        setAccessibilityValue(text)
    }
    convenience init(labelWithString text:String) {self.init(wrappingLabelWithString:text)}
    required init?(coder:NSCoder) {fatalError("Native labels are created programmatically")}
    override var isFlipped: Bool {true}
    override var acceptsFirstResponder: Bool {false}
    override func draw(_ dirtyRect:NSRect) {
        if let richText {richText.draw(in:bounds);return}
        nativeText(stringValue,in:bounds,font:font ?? .systemFont(ofSize:14),color:textColor ?? NativeColors.current.muted,alignment:alignment,wrap:true,lineHeight:fixedLineHeight)
    }
}

final class GradientField: NativeLabel {
    override var isFlipped: Bool { true }
    var centered = false
    override func draw(_ dirtyRect: NSRect) {
        gradientText(stringValue, in: bounds, font: font ?? .systemFont(ofSize: 20, weight: .bold),
                     centered: centered, spacing: centered ? 5.76 : 0)
    }
}

final class DecorationView: NSView {
    weak var owner: AppDelegate?
    var kind="connected"
    override var isFlipped: Bool {true}
    override func hitTest(_ point:NSPoint)->NSView? {nil}
    override func draw(_ dirtyRect:NSRect) {
        guard let owner else{return}
        let c=NativeColors.current
        if kind=="connected" {
            let panel = owner.panelFill(c)
            let border = owner.panelBorder(c)
            rounded(NSRect(x:32,y:60,width:336,height:93),radius:12,fill:panel,border:border)
            let account = owner.status["username"] as? String ?? ""
            let width=min(180,("@\(account)" as NSString).size(withAttributes:[.font:NSFont.systemFont(ofSize:13)]).width+40)
            rounded(NSRect(x:51,y:76.5,width:width,height:26),radius:13,fill:c.badge,border:c.badgeBorder)
            owner.drawArtwork("github",in:NSRect(x:56,y:81.5,width:16,height:16),tint:c.badgeText)
            if let (used, total) = owner.usageValues {
                rounded(NSRect(x:51,y:136,width:298,height:5),radius:3,fill:c.track,border:c.track)
                if used > 0 {
                    let track = NSBezierPath(roundedRect: NSRect(x:51,y:136,width:max(3,min(1,used/total)*298),height:5),
                                             xRadius: 3, yRadius: 3)
                    NSGradient(starting: c.accent, ending: c.secondary)!.draw(in: track, angle: 0)
                }
            }
            rounded(NSRect(x:32,y:165,width:336,height:260),radius:12,fill:panel,border:border)
            let divider = owner.rowDivider(c)
            divider.setStroke()
            for y in [217,269,321,373] as [CGFloat] {
                let path=NSBezierPath();path.move(to:NSPoint(x:33,y:y));path.line(to:NSPoint(x:367,y:y));path.lineWidth=1;path.stroke()
            }
        } else {
            rounded(NSRect(x:32,y:150,width:336,height:168),radius:12,fill:c.input,border:c.codeBorder)
            withShadow(.clear,blur:0) {
                let circle=NSBezierPath(ovalIn:NSRect(x:33,y:356,width:12,height:12));circle.lineWidth=2;c.spinnerBorder.setStroke();circle.stroke()
                let start:CGFloat = -135+CGFloat(owner.dither.phase/0.7*360)
                let arc=NSBezierPath();arc.appendArc(withCenter:NSPoint(x:39,y:362),radius:6,startAngle:start,endAngle:start+90);arc.lineWidth=2;c.accent.setStroke();arc.stroke()
            }
        }
    }
}

final class FlippedView: NSView {
    weak var owner: AppDelegate?
    override var isFlipped: Bool { true }
    override func draw(_ dirtyRect: NSRect) {
        let c = NativeColors.current
        NativeBackground.image(dark:NativeColors.dark).draw(in:bounds,from:.zero,operation:.sourceOver,fraction:1,respectFlipped:true,hints:nil)
        let ctx=NSGraphicsContext.current!.cgContext,mark=CGMutablePath()
        mark.move(to:CGPoint(x:35.875,y:34));mark.addLine(to:CGPoint(x:48.125,y:25.25))
        mark.move(to:CGPoint(x:35.875,y:34));mark.addLine(to:CGPoint(x:48.125,y:42.75))
        ctx.saveGState();ctx.addPath(mark.copy(strokingWithWidth:3.28125,lineCap:.round,lineJoin:.round,miterLimit:1));ctx.clip()
        let grad=CGGradient(colorsSpace:CGColorSpace(name:CGColorSpace.sRGB),colors:[c.accent.cgColor,c.secondary.cgColor] as CFArray,locations:[0,1])!
        ctx.drawLinearGradient(grad,start:CGPoint(x:35.875,y:25.25),end:CGPoint(x:48.125,y:42.75),options:[.drawsBeforeStartLocation,.drawsAfterEndLocation]);ctx.restoreGState()
        guard let owner else { return }
        switch owner.currentView {
        case "connected", "device": break
        case "token":
            let focus = (owner.controls["token"] as? NSTextField)?.currentEditor() != nil
            rounded(NSRect(x:60,y:290-owner.tokenShift,width:280,height:39),radius:10,fill:c.input,border:owner.tokenInvalid ? c.danger.withAlphaComponent(0.3) : focus ? c.hoverBorder:c.codeBorder)
            if owner.tokenErrorHeight>0 {
                let y=390-owner.tokenShift
                rounded(NSRect(x:60,y:y,width:280,height:owner.tokenErrorHeight),radius:9,fill:c.danger.withAlphaComponent(NativeColors.dark ? 0.08:0.06),border:c.danger.withAlphaComponent(0.3))
                let circle=NSBezierPath(ovalIn:NSRect(x:72.6,y:y+11.6,width:11.8,height:11.8));circle.lineWidth=1.2;c.danger.setStroke();circle.stroke()
                let line=NSBezierPath();line.move(to:NSPoint(x:78.5,y:y+14.7));line.line(to:NSPoint(x:78.5,y:y+18));line.lineWidth=1.2;line.lineCapStyle = .round;line.stroke()
                c.danger.setFill();NSBezierPath(ovalIn:NSRect(x:77.7,y:y+19.5,width:1.6,height:1.6)).fill()
            }
        case "settings":
            rounded(NSRect(x:32,y:100,width:336,height:88),radius:12,fill:owner.panelFill(c),border:owner.panelBorder(c))
            rounded(NSRect(x:32,y:200,width:336,height:88),radius:12,fill:owner.panelFill(c),border:owner.panelBorder(c))
        default: break
        }
    }
}

// AppKit draws the same Bayer field as the former web dashboard. A timer only
// exists while this window is visible, a bridge is enabled and motion is allowed.
final class DitherView: NSView {
    var active = false
    var phase: Double = 0
    var timer: Timer?
    var frozen = false
    var spinner = false
    var frameTick: (()->Void)?
    override var isFlipped: Bool { true }
    func sync() {
        let animate = (active || spinner) && !frozen && !isHidden && window?.isVisible == true && window?.isMiniaturized == false &&
            window?.occlusionState.contains(.visible) == true && !NSApp.isHidden &&
            !NSWorkspace.shared.accessibilityDisplayShouldReduceMotion
        if animate && timer == nil {
            timer = Timer.scheduledTimer(withTimeInterval: 0.05, repeats: true) { [weak self] _ in
                guard let self else { return }; self.phase += 0.05; self.needsDisplay = true;self.frameTick?()
            }
        } else if !animate { timer?.invalidate(); timer = nil }
        needsDisplay = true
    }
    // This zero-sized view is now only the shared animation ticker for the
    // active-dot pulse and device spinner. It deliberately paints no pixels.
    override func draw(_ dirtyRect: NSRect) {}
    deinit { timer?.invalidate() }
}

final class NativeCheckboxCell: NSButtonCell {
    override func hitTest(for event: NSEvent, in cellFrame: NSRect, of controlView: NSView) -> NSCell.HitResult {
        let point = controlView.convert(event.locationInWindow, from: nil)
        let hit: NSRect
        if let button=controlView as? NativeButton,["claude","codex","grok","antigravity","workbuddy"].contains(button.key) {hit=button.toggleRect} else {hit=cellFrame}
        return hit.contains(point) ? [.contentArea,.trackableArea]:[]
    }
}

final class NativeButton: NSButton {
    weak var owner: AppDelegate?
    var key = ""
    var hover = false
    var hoverArea: NSTrackingArea?
    var hoverAmount: CGFloat = 0
    var hoverFrom: CGFloat = 0
    var hoverStart: TimeInterval = 0
    var toggleAmount: CGFloat?
    var toggleFrom: CGFloat = 0
    var toggleTarget: CGFloat = 0
    var toggleStart: TimeInterval = 0
    var pulseStarted: TimeInterval = CACurrentMediaTime()
    var transitionTimer: Timer?
    var keyboardFocus = false
    var failed = false
    var animateEffects: Bool {owner?.dither.frozen != true && window?.isVisible == true && window?.isMiniaturized == false && !NSApp.isHidden && !NSWorkspace.shared.accessibilityDisplayShouldReduceMotion}
    var bridgeButton: Bool {["claude","codex","grok","antigravity","workbuddy"].contains(key)}
    var toggleRect:NSRect {NSRect(x:280,y:14,width:44,height:24)}
    var launcherArtworkName: String? {
        let suffix = "Launch"
        guard key.hasSuffix(suffix) else { return nil }
        let name = String(key.dropLast(suffix.count))
        return name.isEmpty ? nil : name
    }
    func transitionFrame() {
        let now=CACurrentMediaTime()
        let hoverProgress=min(1,(now-hoverStart)/0.2)
        hoverAmount=hoverFrom+(CGFloat(hover ? 1:0)-hoverFrom)*CGFloat(cssEase(hoverProgress,x1:0.25,y1:0.1,x2:0.25,y2:1))
        let toggleProgress=min(1,(now-toggleStart)/0.3)
        if toggleAmount != nil {toggleAmount=toggleFrom+(toggleTarget-toggleFrom)*CGFloat(cssEase(toggleProgress,x1:0.25,y1:0.1,x2:0.25,y2:1))}
        needsDisplay=true
        if (hoverProgress>=1 && toggleProgress>=1) || !animateEffects {
            hoverAmount=hover ? 1:0;toggleAmount=toggleAmount == nil ? nil:toggleTarget
            transitionTimer?.invalidate();transitionTimer=nil
        }
    }
    func startTransition() {
        if !animateEffects {transitionTimer?.invalidate();transitionTimer=nil;hoverAmount=hover ? 1:0;toggleAmount=toggleAmount == nil ? nil:toggleTarget;needsDisplay=true;return}
        if transitionTimer == nil {
            let timer=Timer(timeInterval:1/60,repeats:true){[weak self] _ in self?.transitionFrame()}
            transitionTimer=timer;RunLoop.main.add(timer,forMode:.common)
        }
    }
    func confirmState(_ on:Bool,animated:Bool) {
        let target:CGFloat=on ? 1:0
        state=on ? .on:.off
        if toggleAmount == nil || !animated || !animateEffects {
            if toggleTarget != target {pulseStarted=CACurrentMediaTime()}
            toggleTarget=target;toggleAmount=target;toggleFrom=target;needsDisplay=true;return
        }
        if target != toggleTarget {
            toggleFrom=toggleAmount ?? target;toggleTarget=target;toggleStart=CACurrentMediaTime()
            if on {pulseStarted=toggleStart};startTransition()
        }
    }
    func stopTransitions() {transitionTimer?.invalidate();transitionTimer=nil;hoverAmount=hover ? 1:0;toggleAmount=toggleAmount == nil ? nil:toggleTarget}
    override var isFlipped: Bool { true }
    override var acceptsFirstResponder: Bool { isEnabled }
    func prepareForPointerActivation() {
        if let controls=owner?.controls.values {
            for case let button as NativeButton in controls {button.keyboardFocus=false;button.needsDisplay=true}
        }
        keyboardFocus=false;needsDisplay=true
    }
    func prepareForKeyboardActivation() {keyboardFocus=true;needsDisplay=true}
    override func becomeFirstResponder() -> Bool { if NSApp.currentEvent?.type == .keyDown {prepareForKeyboardActivation()};needsDisplay = true;return super.becomeFirstResponder() }
    override func resignFirstResponder() -> Bool { needsDisplay = true; return super.resignFirstResponder() }
    override func updateTrackingAreas() {
        super.updateTrackingAreas()
        if let hoverArea { removeTrackingArea(hoverArea) }
        let area = NSTrackingArea(rect: .zero, options: [.mouseEnteredAndExited, .activeInKeyWindow, .inVisibleRect], owner: self, userInfo: nil)
        addTrackingArea(area)
        hoverArea = area
    }
    func setHover(_ value: Bool) {
        if value == hover {return}
        hoverFrom=hoverAmount;hoverStart=CACurrentMediaTime()
        hover = value; needsDisplay = true
        startTransition()
        if key.hasSuffix("Launch") || ["connect","login","disconnect"].contains(key) {
            let opacity:Float=key.hasSuffix("Launch") ? 0.16:0.1
            let animation = CABasicAnimation(keyPath: "shadowOpacity")
            animation.fromValue = layer?.presentation()?.shadowOpacity ?? layer?.shadowOpacity ?? 0
            animation.toValue = value && isEnabled ? opacity:0
            animation.duration = animateEffects ? 0.2:0
            animation.timingFunction=CAMediaTimingFunction(controlPoints:0.25,0.1,0.25,1)
            layer?.add(animation, forKey: "hover")
            layer?.shadowOpacity = value && isEnabled ? opacity:0
        }
    }
    override func mouseEntered(with event: NSEvent) { setHover(true) }
    override func mouseExited(with event: NSEvent) { setHover(false) }
    override func resetCursorRects() {
        super.resetCursorRects()
        if key == "quit" || key.hasSuffix("Launch") || key.hasSuffix("Restore") || key == "backToSignIn" { addCursorRect(bounds, cursor: isEnabled ? .pointingHand : .arrow) }
        if bridgeButton && isEnabled {addCursorRect(toggleRect,cursor:.pointingHand)}
    }
    override func mouseDown(with event:NSEvent) {
        prepareForPointerActivation()
        if bridgeButton && !toggleRect.contains(convert(event.locationInWindow,from:nil)) {return}
        let presses=["connect","login","disconnect"].contains(key) && isEnabled
        if presses {pressFeedback(true)}
        super.mouseDown(with:event)
        if presses {pressFeedback(false)}
    }
    override func keyDown(with event:NSEvent) {prepareForKeyboardActivation();super.keyDown(with:event)}
    func pressFeedback(_ pressed:Bool) {
        wantsLayer=true
        let scale:CGFloat=pressed ? 0.97:1
        let animation=CABasicAnimation(keyPath:"transform.scale")
        animation.fromValue=layer?.presentation()?.value(forKeyPath:"transform.scale") ?? 1
        animation.toValue=scale;animation.duration=animateEffects ? 0.2:0
        animation.timingFunction=CAMediaTimingFunction(controlPoints:0.25,0.1,0.25,1)
        layer?.add(animation,forKey:"button-press");layer?.transform=CATransform3DMakeScale(scale,scale,1)
    }
    override func draw(_ dirtyRect: NSRect) {
        let c = NativeColors.current
        let fg = c.text
        let font = NSFont.systemFont(ofSize: 14, weight: .semibold)
        switch key {
        case "claude", "codex", "grok", "antigravity", "workbuddy":
            nativeText(title,in:NSRect(x:57,y:8,width:190,height:15),font:.systemFont(ofSize:12),color:c.muted)
            let on = state == .on
            let launch = owner?.providerLaunchStatus[key]
            let value = owner?.providerStatusText(key) ?? (on ? "Active":"Paused")
            let rowError = owner?.providerStatusIsError(key) == true
            let preparing = owner?.providerPhase(key) == "preparing" || owner?.activePath == "/api/toggle-\(key)"
            let dotColor = rowError ? c.danger : preparing ? c.accent : launch == .opening || on ? c.dot:c.dotGray
            let valueColor = rowError ? c.danger : preparing ? c.accent : c.text
            let time=owner?.dither.frozen == true ? owner?.dither.phase ?? 0:CACurrentMediaTime()-pulseStarted
            NSGraphicsContext.saveGraphicsState();NSGraphicsContext.current?.cgContext.setAlpha((on || launch == .opening) && !rowError ? cssPulse(time):1)
            NSGraphicsContext.current?.cgContext.beginTransparencyLayer(auxiliaryInfo:nil)
            withShadow((on || launch == .opening) && !rowError ? c.dotShadow:.clear,blur:8) {let dot=NSBezierPath(ovalIn:NSRect(x:57,y:31,width:8,height:8));dotColor.setFill();dot.fill()}
            NSGraphicsContext.current?.cgContext.endTransparencyLayer()
            NSGraphicsContext.restoreGraphicsState()
            nativeText(value, in: NSRect(x:77,y:27,width:165,height:16),
                       font: .systemFont(ofSize: 13, weight: .medium), color: valueColor)
            NSGraphicsContext.saveGraphicsState();NSGraphicsContext.current?.cgContext.setAlpha(isEnabled ? 1:0.65)
            NSGraphicsContext.current?.cgContext.beginTransparencyLayer(auxiliaryInfo:nil)
            let progress=toggleAmount ?? (on ? 1:0),track=c.track.blended(withFraction:progress,of:c.on)!,edge=c.toggleBorder.blended(withFraction:progress,of:c.on)!
            withShadow(c.onShadow.withAlphaComponent(c.onShadow.alphaComponent*progress),blur:12) {rounded(toggleRect,radius:12,fill:track,border:edge)}
            withShadow(.black.withAlphaComponent(0.3),blur:3,y:1) {let knob=NSBezierPath(ovalIn:NSRect(x:283+20*progress,y:17,width:18,height:18));NSColor.white.setFill();knob.fill()}
            NSGraphicsContext.current?.cgContext.endTransparencyLayer()
            NSGraphicsContext.restoreGraphicsState()
        case _ where launcherArtworkName != nil:
            if let name = launcherArtworkName {
                rounded(bounds,radius:8,fill:owner?.tileFill(c) ?? c.tile,border:failed ? c.danger:c.tileBorder.blended(withFraction:isEnabled ? hoverAmount:0,of:c.hoverBorder)!)
                let size: CGFloat = name == "workbuddy" ? 30 : name == "codex" ? 24 : 20
                owner?.drawArtwork(name, in: NSRect(x: (32-size)/2, y: (32-size)/2, width: size, height: size),
                                   tint: name == "claude" ? NativeColors.rgb(0xd97757) : name == "grok" ? c.text : nil)
            }
        case "startup", "tray":
            rounded(bounds,radius:12,fill:owner?.panelFill(c) ?? c.panel,border:owner?.panelBorder(c) ?? c.border)
            nativeText(title, in: NSRect(x: 16, y: 14, width: 256, height: 24), font: font, color: fg)
            rounded(NSRect(x: 294, y: 16, width: 20, height: 20), radius: 4,
                    fill: state == .on ? c.accent : c.button, border: state == .on ? c.accent : c.muted)
            if state == .on {
                let tick = NSBezierPath()
                tick.move(to: NSPoint(x: 298, y: 26))
                tick.line(to: NSPoint(x: 302, y: 30))
                tick.line(to: NSPoint(x: 310, y: 21))
                tick.lineWidth = 2
                NSColor.white.setStroke()
                tick.stroke()
            }
        case _ where ["tokenView", "browser", "project", "quit", "backToSignIn"].contains(key) || key.hasSuffix("Restore"):
            nativeText(title,in:NSRect(x:0,y:0,width:bounds.width,height:bounds.height),
                       font:.systemFont(ofSize:key == "project" ? 10:key == "browser" ? 13:12),
                       color:key == "project" ? c.muted.withAlphaComponent(0.65):key == "quit" ? c.danger:c.accent,
                       alignment: key == "project" ? .right : .center)
        default:
            let connection = key == "disconnect"
            let primary = key == "done"
            let statusColor = c.danger
            let textColor = connection ? statusColor : fg
            let progress=isEnabled ? (isHighlighted ? 1:hoverAmount):0
            let fill=primary ? c.on:connection ? c.danger.withAlphaComponent(disconnectFillAlpha(progress)):c.button.blended(withFraction:progress,of:c.hover)!
            let baseBorder=key == "theme" || key == "copy" ? c.codeBorder:c.buttonBorder
            let border=key=="copy" && owner?.copied == true ? c.dot:primary ? c.on:connection ? c.danger.withAlphaComponent(disconnectBorderAlpha(progress)):baseBorder.blended(withFraction:progress,of:c.hoverBorder)!
            let radius:CGFloat=key == "theme" || key == "disconnect" ? 8:key == "copy" ? 6:10
            rounded(bounds,radius:radius,fill:fill,border:border)
            if key == "theme" {
                owner?.drawArtwork(NativeColors.dark ? "theme-moon":"theme-sun",in:NSRect(x:8,y:8,width:16,height:16),tint:c.muted)
            } else if key == "settings" {
                let dark = NSApp.effectiveAppearance.bestMatch(from: [.darkAqua, .aqua]) == .darkAqua
                let symbol = key == "settings" ? "gearshape" : (dark ? "moon.fill" : "sun.max")
                let image = NSImage(systemSymbolName: symbol, accessibilityDescription: nil)
                image?.isTemplate = true
                let view = NSImageView(frame: NSRect(x: 8, y: 8, width: 16, height: 16))
                view.image = image
                view.contentTintColor = c.muted
                view.cell?.draw(withFrame: view.frame, in: self)
            } else if key == "connect" {
                owner?.drawArtwork("github", in: NSRect(x: 23, y: 12, width: 18, height: 18), tint: textColor)
                nativeText(title,in:NSRect(x:49,y:12,width:bounds.width-72,height:18),font:font,color:textColor)
            } else if key == "copy" {
                if owner?.copied == true {
                    let tick=NSBezierPath();tick.move(to:NSPoint(x:14.7,y:11));tick.line(to:NSPoint(x:17.7,y:14));tick.line(to:NSPoint(x:23.7,y:7.5));tick.lineWidth=1.2;tick.lineCapStyle = .round;tick.lineJoinStyle = .round;c.dot.setStroke();tick.stroke()
                } else {
                    let a=NSBezierPath(roundedRect:NSRect(x:13,y:7,width:7,height:9),xRadius:1,yRadius:1),b=NSBezierPath(roundedRect:NSRect(x:16,y:4,width:7,height:9),xRadius:1,yRadius:1)
                    c.muted.setStroke();a.lineWidth=1.2;a.stroke();fill.setFill();b.fill();b.lineWidth=1.2;b.stroke()
                }
                nativeText(title,in:NSRect(x:29,y:5,width:bounds.width-41,height:13),font:.systemFont(ofSize:11),color:owner?.copied == true ? c.dot:c.muted)
            } else {
                nativeText(title,in:NSRect(x:2,y:bounds.height/2-(key == "disconnect" ? 7.5:8.5),width:bounds.width-4,height:22),
                           font:key == "disconnect" ? .systemFont(ofSize:12,weight:.semibold):font,
                           color: primary && isEnabled ? .white : textColor, alignment: .center)
            }
        }
        if window?.firstResponder === self && keyboardFocus {
            let ring = NSBezierPath(roundedRect:bridgeButton ? toggleRect.insetBy(dx:-3,dy:-3):bounds.insetBy(dx:2,dy:2),xRadius:bridgeButton ? 15:8,yRadius:bridgeButton ? 15:8)
            ring.lineWidth = 2
            c.accent.setStroke()
            ring.stroke()
        }
    }
    deinit {transitionTimer?.invalidate()}
}

enum BridgeStartupState: Equatable {case waiting, ready, failed}
enum ProviderLaunchStatus: Equatable {
    case opening, failed, restartRequired, unsupportedVersion, workBuddyIssue(String)

    var isFailure: Bool {
        switch self {
        case .opening, .restartRequired: return false
        case .failed, .unsupportedVersion, .workBuddyIssue: return true
        }
    }
}

class AppDelegate: NSObject, NSApplicationDelegate, NSWindowDelegate, NSTextFieldDelegate, NSMenuDelegate {
    var window: NSWindow!
    var dashboardView: FlippedView!
    var forcedIncreaseContrast: Bool?
    var serverProcess: Process?
    var serverInput: Pipe?
    var statusItem: NSStatusItem?
    var statusBridgeItems: [String: NSMenuItem] = [:]
    var statusBridgeArtwork: [String: (active: NSImage, inactive: NSImage)] = [:]
    var statusPlaceholder: NSMenuItem?
    var closeToTray = true
    var desktopTimer: Timer?
    var dither = DitherView(frame:.zero)
    var controls: [String: NSView] = [:]
    var groups: [String: [NSView]] = [:]
    var currentView = "starting"
    var startupState: BridgeStartupState = .waiting
    var startupTimer: Timer?
    var startupDeadlineTimer: Timer?
    var startupTimeout: TimeInterval = 20
    var lastStartupFailure: String?
    var lastRefreshFailure: String?
    var backendExited = false
    var status: [String: Any] = [:]
    var settings: [String: Any] = ["startAtLogin": false, "closeToTray": true]
    var controlToken = UUID().uuidString + UUID().uuidString
    var deviceCode = ""
    var verificationURL = ""
    var pollInterval: TimeInterval = 5
    var nextPoll = Date.distantFuture
    var expires = Date.distantFuture
    var busy = false
    var activePath: String?
    var disconnectFailed = false
    var tokenInvalid = false
    var refreshing = false
    var renderedView = ""
    var stateRevision: UInt64 = 0
    var terminating = false
    var startupHandled = false
    var notice = ""
    var noticeRevision = UUID()
    var copied = false
    var copiedReset: Timer?
    var artwork: [String: NSImage] = [:]
    var launchMessages: [String: String] = [:]
    let providerKeys = ["claude", "codex", "grok", "antigravity", "workbuddy"]
    var providerLaunchStatus: [String: ProviderLaunchStatus] = [:]
    var providerLaunchRevision: [String: UUID] = [:]
    var providerToggleError: [String: String] = [:]
    var providerAccessibilityState: [String: String] = [:]
    weak var actionFocus: NSResponder?
    lazy var localSession: URLSession = {
        let configuration = URLSessionConfiguration.ephemeral
        configuration.connectionProxyDictionary = ["HTTPEnable": 0, "HTTPSEnable": 0, "SOCKSEnable": 0]
        configuration.timeoutIntervalForRequest = 3600
        return URLSession(configuration: configuration)
    }()

    func applicationDidFinishLaunching(_ notification: Notification) {
        if let id = Bundle.main.bundleIdentifier,
           let existing = NSRunningApplication.runningApplications(withBundleIdentifier: id)
            .first(where: { $0.processIdentifier != ProcessInfo.processInfo.processIdentifier }) {
            existing.activate(options: [.activateAllWindows, .activateIgnoringOtherApps])
            NSApp.terminate(nil)
            return
        }
        NSApp.setActivationPolicy(.regular)
        setUpMainMenu()
        setUpStatusItem()
        guard createWindow() else { NSApp.terminate(nil); return }
        beginStartup()
        startServer()
        desktopTimer = Timer.scheduledTimer(withTimeInterval: 2, repeats: true) { [weak self] _ in
            self?.refresh()
            self?.pollDevice()
        }
        refresh()
    }

    func beginStartup() {
        stopStartupTimers()
        startupState = .waiting
        backendExited = false
        currentView = "starting"
        notice = ""
        lastStartupFailure = nil
        render()
        startupTimer = Timer.scheduledTimer(withTimeInterval:0.2,repeats:true) { [weak self] _ in
            guard let self,self.startupState == .waiting,!self.terminating else{return}
            self.refresh()
        }
        startupDeadlineTimer = Timer.scheduledTimer(withTimeInterval:startupTimeout,repeats:false) { [weak self] _ in
            guard let self,self.startupState == .waiting,!self.terminating else{return}
            if let failure=self.lastStartupFailure {NSLog("Kobashi startup timed out: %@",failure)}
            self.failStartup("Kobashi could not finish starting in time. Quit and reopen Kobashi.")
        }
    }

    func stopStartupTimers() {
        startupTimer?.invalidate();startupTimer=nil
        startupDeadlineTimer?.invalidate();startupDeadlineTimer=nil
    }

    func failStartup(_ message:String) {
        guard !terminating else{return}
        stopStartupTimers()
        startupState = .failed
        currentView = "bridge-error"
        notice=message
        busy=false;activePath=nil
        render()
    }

    func aboutPanelOptions(bundleInfo: [String: Any]) -> [NSApplication.AboutPanelOptionKey: Any] {
        let core = status["version"] as? String
        guard let version = bundleInfo["KobashiVersion"] as? String
                ?? bundleInfo["CFBundleShortVersionString"] as? String ?? core else { return [:] }
        // AppKit otherwise appends CFBundleVersion in parentheses. Both
        // numeric bundle keys describe the same release; KobashiVersion also
        // identifies prereleases such as 3.0.0-beta.3.
        var options: [NSApplication.AboutPanelOptionKey: Any] = [.applicationVersion: version, .version: ""]
        let project = "https://github.com/xjin6/kobashi"
        var details = ["Native local AI bridge", "Developer: xjin6", "Project: " + project]
        if let date = bundleInfo["KobashiBuildDate"] as? String, !date.isEmpty { details.append("Released " + date) }
        if let core = core, !core.isEmpty, core != version {
            details.append("Core " + core)
        }
        let credits = NSMutableAttributedString(string: details.joined(separator: "\n"))
        let projectRange = (credits.string as NSString).range(of: project)
        if projectRange.location != NSNotFound, let projectURL = URL(string: project) {
            credits.addAttribute(.link, value: projectURL, range: projectRange)
        }
        options[.credits] = credits
        return options
    }

    var increaseContrastRequested: Bool {
        forcedIncreaseContrast ?? NSWorkspace.shared.accessibilityDisplayShouldIncreaseContrast
    }
    func panelFill(_ colors: NativeColors) -> NSColor {
        let rgb:UInt32=NativeColors.dark ? 0x1f242b:0xf5fdf7
        return NativeColors.rgb(rgb)
    }
    func panelBorder(_ colors: NativeColors) -> NSColor {
        if increaseContrastRequested {return colors.text}
        return NativeColors.rgb(NativeColors.dark ? 0x272d35:0xddf0e4)
    }
    func rowDivider(_ colors: NativeColors) -> NSColor {
        if increaseContrastRequested {return colors.text}
        return NativeColors.rgba(NativeColors.dark ? 0x30363d:0x2e8b57,NativeColors.dark ? 0.22:0.055)
    }
    func tileFill(_ colors: NativeColors) -> NSColor {
        let rgb:UInt32=NativeColors.dark ? 0x2f343d:0xfefffe
        return NativeColors.rgb(rgb)
    }
    func syncWindowBackground() {
        guard window != nil else{return}
        window.isOpaque = true
        window.backgroundColor = NativeColors.current.background
        dashboardView?.needsDisplay=true
        controls["connectedDecoration"]?.needsDisplay=true
        controls["deviceDecoration"]?.needsDisplay=true
        dither.needsDisplay=true
    }
    func setProviderLaunchStatus(_ key:String,_ value:ProviderLaunchStatus?,clearAfter delay:TimeInterval?=nil) {
        let revision=UUID();providerLaunchRevision[key]=revision
        if let value {providerLaunchStatus[key]=value}else{providerLaunchStatus.removeValue(forKey:key)}
        if value == nil {(controls[key+"Launch"] as? NativeButton)?.failed=false}
        controls[key]?.needsDisplay=true;controls[key+"Launch"]?.needsDisplay=true
        updateProviderAccessibility(key,announce:true)
        guard let delay else{return}
        DispatchQueue.main.asyncAfter(deadline:.now()+delay) {[weak self] in
            guard let self,self.providerLaunchRevision[key]==revision else{return}
            self.providerLaunchStatus.removeValue(forKey:key)
            (self.controls[key+"Launch"] as? NativeButton)?.failed=false
            self.controls[key]?.needsDisplay=true;self.controls[key+"Launch"]?.needsDisplay=true
            self.updateProviderAccessibility(key,announce:true)
        }
    }
    func providerName(_ key:String)->String {
        ["claude":"Claude","codex":"Codex","grok":"Grok","antigravity":"Antigravity","workbuddy":"WorkBuddy"][key] ?? key
    }
    func toggleProvider(_ path:String)->String? {
        ["/api/toggle-claude":"claude","/api/toggle-codex":"codex","/api/toggle-grok":"grok",
         "/api/toggle-antigravity":"antigravity","/api/toggle-workbuddy":"workbuddy"][path]
    }
    func toggleFailureLabel(_ key:String,_ message:String)->String {
        let value=message.lowercased()
        if value.contains("no verified") && value.contains("workbuddy") {return launchMessages["provider_not_installed"] ?? "App not found · Retry"}
        if value.contains("unsupported installation") {return "Unsupported app"}
        if value.contains("no_workbuddy_models") || value.contains("no available") && value.contains("model") {return "No models"}
        if value.contains("config") || value.contains("models.json") || value.contains("profile") {return "Config failed"}
        if value.contains("network") || value.contains("timeout") || value.contains("timed out") || value.contains("connection") || value.contains("eof") {return "Network failed"}
        return status[key+"Enabled"] as? Bool == true ? "Pause failed":"Enable failed"
    }
    func setProviderToggleError(_ key:String,_ value:String?) {
        if let value {providerToggleError[key]=value}else{providerToggleError.removeValue(forKey:key)}
        controls[key]?.needsDisplay=true;controls[key+"Launch"]?.needsDisplay=true
        updateProviderAccessibility(key,announce:true)
    }
    func providerState(_ key: String) -> [String: Any] {
        (status["providers"] as? [String: Any])?[key] as? [String: Any] ?? [:]
    }
    var pendingRecovery: String? {
        guard ["idle","token"].contains(currentView) else { return nil }
        return providerKeys.first { providerPhase($0) == "pending_restore" }
    }
    func providerPhase(_ key: String) -> String {
        if let phase = providerState(key)["phase"] as? String { return phase }
        return status[key+"Enabled"] as? Bool == true ? "active" : "paused"
    }
    func providerActive(_ key: String) -> Bool {
        ["active", "needs_restart"].contains(providerPhase(key))
    }
    func providerStatusText(_ key:String)->String {
        let phase = providerPhase(key)
        if activePath == "/api/cancel-\(key)" { return launchMessages["provider_cancelling"] ?? "Cancelling…" }
        if activePath == "/api/toggle-\(key)" {
            return providerActive(key) || phase == "pending_restore" ? "Restoring…" : "Preparing…"
        }
        switch phase {
        case "preparing": return launchMessages["provider_preparing"] ?? "Preparing…"
        case "pending_restore": return launchMessages["provider_pending_restore"] ?? "Restore pending · Retry"
        case "failed":
            let reason = providerState(key)["reason"] as? String ?? ""
            if ["catalog_unavailable", "configuration_failed", "storage_failed", "install_pending", "not_installed", "custom_models_unavailable", "model_format"].contains(reason),
               let label = launchMessages["provider_"+reason] { return label }
            return launchMessages["provider_failed"] ?? "Enable failed · Retry"
        default: break
        }
        if let value=providerToggleError[key] {return value}
        switch providerLaunchStatus[key] {
        case .opening: return "Opening…"
        case .failed: return "Open failed"
        case .unsupportedVersion: return launchMessages["provider_unsupported_version"] ?? "Unsupported version"
        case .workBuddyIssue(let reason): return launchMessages["provider_"+reason] ?? "Open failed"
        case .restartRequired: return "Restart required"
        case nil:
            if phase == "needs_restart" { return launchMessages["provider_needs_restart"] ?? "Restart required" }
            return providerActive(key) ? "Active":"Paused"
        }
    }
    func providerStatusIsError(_ key:String)->Bool {
        if activePath == "/api/toggle-\(key)" || providerLaunchStatus[key] == .opening { return false }
        if ["pending_restore","failed","needs_restart"].contains(providerPhase(key)) { return true }
        if providerToggleError[key] != nil {return true}
        return providerLaunchStatus[key] != nil
    }
    func providerDetailText(_ key:String)->String {
        if key == "grok", providerLaunchStatus[key] == .unsupportedVersion {return launchMessages["grok_build_unreviewed"] ?? ""}
        if key == "workbuddy", providerActive(key), case .workBuddyIssue(let reason) = providerLaunchStatus[key] {
            return launchMessages["provider_detail_workbuddy_"+reason] ?? ""
        }
        guard let detail=providerState(key)["detail"] as? String,!detail.isEmpty else{return ""}
        return launchMessages["provider_detail_"+detail] ?? ""
    }
    func postProviderAnnouncement(_ message:String,element:NSView) {
        NSAccessibility.post(element:element,notification:.announcementRequested,userInfo:[
            .announcement:message,
            .priority:NSAccessibilityPriorityLevel.high.rawValue
        ])
    }
    func workBuddyCompatibilityHint() -> String {
        let installations = status["workbuddyCompatibility"] as? [[String:Any]] ?? []
        let names = ["domestic":"WorkBuddy", "international":"WorkBuddy AI", "custom":"WorkBuddy"]
        return installations.compactMap { entry -> String? in
            guard let edition = entry["edition"] as? String, let name = names[edition],
                  let reason = entry["reason"] as? String, !reason.isEmpty,
                  let explanation = launchMessages["workbuddy_"+reason] else { return nil }
            let version = entry["version"] as? String ?? ""
            if version.isEmpty && reason == "not_verified" { return nil }
            let label = version.isEmpty ? name : "\(name) \(version)"
            return "\(label) — \(explanation)"
        }.joined(separator:"\n")
    }
    func updateProviderAccessibility(_ key:String,announce:Bool) {
        guard let row=controls[key] as? NativeButton,let launcher=controls[key+"Launch"] as? NativeButton else{return}
        let name=providerName(key),value=providerStatusText(key),previous=providerAccessibilityState[key]
        providerAccessibilityState[key]=value
        row.setAccessibilityLabel(name)
        row.setAccessibilityValue(value)
        var help: String
        switch providerPhase(key) {
        case "preparing": help = "Cancel preparation for \(name)."
        case "failed": help = "Retry enabling \(name)."
        case "pending_restore": help = "Retry restoring \(name) settings."
        case "needs_restart": help = launchMessages["antigravity_restart_required"] ?? "Reopen the managed window."
        default: help = "Toggle \(name). Current status: \(value)."
        }
        let detail = providerDetailText(key)
        if !detail.isEmpty { help += "\n" + detail }
        let compatibility = key == "workbuddy" ? workBuddyCompatibilityHint() : ""
        var launchHelp = "Open \(name). Current status: \(value)."
        if !detail.isEmpty {launchHelp += "\n" + detail}
        if !compatibility.isEmpty {
            help += "\n" + compatibility
            launchHelp += "\n" + compatibility
        }
        row.setAccessibilityHelp(help)
        row.toolTip = help
        row.setAccessibilityRoleDescription("\(name) platform switch")
        launcher.setAccessibilityLabel("Open \(name)")
        launcher.setAccessibilityValue(value)
        launcher.setAccessibilityHelp(launchHelp)
        let launcherHints = [detail,compatibility].filter{!$0.isEmpty}.joined(separator:"\n")
        launcher.toolTip = launcherHints.isEmpty ? "Open \(name)" : launcherHints
        launcher.setAccessibilityRoleDescription("\(name) launcher")
        guard previous != value else{return}
        NSAccessibility.post(element:row,notification:.valueChanged)
        NSAccessibility.post(element:launcher,notification:.valueChanged)
        if announce {postProviderAnnouncement("\(name): \(value)",element:row)}
    }

    @objc func showAbout() {
        NSApp.orderFrontStandardAboutPanel(options: aboutPanelOptions(bundleInfo: Bundle.main.infoDictionary ?? [:]))
    }

    func setUpMainMenu() {
        let main = NSMenu()
        let appItem = NSMenuItem()
        main.addItem(appItem)
        let appMenu = NSMenu()
        appMenu.addItem(withTitle: "About Kobashi", action: #selector(showAbout), keyEquivalent: "").target = self
        appMenu.addItem(NSMenuItem.separator())
        appMenu.addItem(withTitle: "Hide Kobashi", action: #selector(NSApplication.hide(_:)), keyEquivalent: "h")
        appMenu.addItem(withTitle: "Show All", action: #selector(NSApplication.unhideAllApplications(_:)), keyEquivalent: "")
        appMenu.addItem(NSMenuItem.separator())
        appMenu.addItem(withTitle: "Quit Kobashi", action: #selector(NSApplication.terminate(_:)), keyEquivalent: "q")
        appItem.submenu = appMenu
        let edit = NSMenuItem()
        main.addItem(edit)
        let menu = NSMenu(title: "Edit")
        menu.addItem(withTitle: "Undo", action: Selector(("undo:")), keyEquivalent: "z")
        let redo = menu.addItem(withTitle: "Redo", action: Selector(("redo:")), keyEquivalent: "z")
        redo.keyEquivalentModifierMask = [.command, .shift]
        menu.addItem(NSMenuItem.separator())
        menu.addItem(withTitle: "Cut", action: #selector(NSText.cut(_:)), keyEquivalent: "x")
        menu.addItem(withTitle: "Copy", action: #selector(NSText.copy(_:)), keyEquivalent: "c")
        menu.addItem(withTitle: "Paste", action: #selector(NSText.paste(_:)), keyEquivalent: "v")
        menu.addItem(withTitle: "Select All", action: #selector(NSText.selectAll(_:)), keyEquivalent: "a")
        edit.submenu = menu
        NSApp.mainMenu = main
    }

    func setUpStatusItem() {
        statusItem = NSStatusBar.system.statusItem(withLength: NSStatusItem.squareLength)
        statusItem?.button?.title = ""
        statusItem?.button?.image = statusBarKobashiImage()
        statusItem?.button?.imagePosition = .imageOnly
        statusItem?.button?.toolTip = "Kobashi"
        statusItem?.button?.setAccessibilityLabel("Kobashi")
        let menu = NSMenu()
        menu.autoenablesItems = false
        menu.delegate = self
        for (field, title, artwork, action) in [
            ("claudeEnabled", "Claude", "claude", #selector(toggleClaude)),
            ("codexEnabled", "Codex", "codex-menu", #selector(toggleCodex)),
            ("grokEnabled", "Grok", "grok", #selector(toggleGrok)),
            ("antigravityEnabled", "Antigravity", "antigravity", #selector(toggleAntigravity)),
            ("workbuddyEnabled", "WorkBuddy", "workbuddy-menu", #selector(toggleWorkBuddy))
        ] {
            let item = NSMenuItem(title: title, action: action, keyEquivalent: "")
            item.target = self
            if let active = bundledMenuArtwork(artwork),
               let inactive = bundledMenuArtwork(artwork, opacity: 0.52) {
                statusBridgeArtwork[field] = (active, inactive)
                item.image = inactive
            }
            statusBridgeItems[field] = item
            menu.addItem(item)
        }
        let placeholder = NSMenuItem(title: "Checking bridges…", action: nil, keyEquivalent: "")
        placeholder.isEnabled = false
        statusPlaceholder = placeholder
        menu.addItem(placeholder)
        menu.addItem(NSMenuItem.separator())
        let show = menu.addItem(withTitle: "Show Kobashi", action: #selector(showWindow), keyEquivalent: "")
        show.target = self
        menu.addItem(NSMenuItem.separator())
        menu.addItem(withTitle: "Quit Kobashi", action: #selector(NSApplication.terminate(_:)), keyEquivalent: "")
        statusItem?.menu = menu
        updateStatusMenu()
    }

    func updateStatusMenu() {
        let connected = startupState == .ready && !backendExited && !terminating &&
            status["connected"] as? Bool == true
        let actionable = connected && !busy
        for (field, item) in statusBridgeItems {
            let key = String(field.dropLast("Enabled".count))
            let enabled = connected && providerActive(key)
            item.isHidden = false
            item.isEnabled = actionable
            switch providerPhase(key) {
            case "active": item.toolTip = "Active — click to pause"
            case "paused": item.toolTip = "Paused — click to activate"
            default:
                item.toolTip = [providerStatusText(key),providerDetailText(key)]
                    .filter{!$0.isEmpty}.joined(separator:"\n")
            }
            if !connected { item.toolTip = "Connect with GitHub first" }
            item.attributedTitle = NSAttributedString(string: item.title,
                attributes: [.foregroundColor: enabled ? NSColor.labelColor : NSColor.secondaryLabelColor])
            if let images = statusBridgeArtwork[field] {
                item.image = enabled ? images.active : images.inactive
            }
        }
        statusPlaceholder?.title = terminating ? "Stopping Kobashi…" :
            startupState == .waiting ? "Checking bridges…" :
            backendExited || startupState == .failed ? "Bridge unavailable" :
            connected ? "No active bridges" : "Not connected"
        statusPlaceholder?.isHidden = connected
    }

    func menuNeedsUpdate(_ menu: NSMenu) {
        if menu === statusItem?.menu { updateStatusMenu() }
    }

    func add(_ view: NSView, key: String, group: String, y: CGFloat, height: CGFloat = 34,
             x: CGFloat = 32, width: CGFloat = 336) {
        view.frame = NSRect(x: x, y: y, width: width, height: height)
        dashboardView?.addSubview(view)
        controls[key] = view
        groups[group, default: []].append(view)
    }

    func label(_ text: String, key: String, group: String, y: CGFloat, height: CGFloat = 34,
               x: CGFloat = 32, width: CGFloat = 336, size: CGFloat = 14) {
        let field = NativeLabel(wrappingLabelWithString: text)
        field.font = .systemFont(ofSize: size)
        add(field, key: key, group: group, y: y, height: height, x: x, width: width)
    }

    func button(_ title: String, key: String, group: String, y: CGFloat,
                action: Selector, x: CGFloat = 32, width: CGFloat = 336, height: CGFloat = 34) {
        let button = NativeButton(frame: .zero)
        button.title = title
        button.target = self
        button.action = action
        button.setButtonType(.momentaryPushIn)
        button.setAccessibilityRole(.button)
        button.owner = self
        button.key = key
        button.setAccessibilityLabel(title)
        button.toolTip = title
        if ["connect", "login", "disconnect"].contains(key) {
            let actionTitle = key == "disconnect" ? "Disconnect" :
                key == "login" ? "Connect with access token" : "Connect with GitHub"
            button.toolTip = actionTitle
            button.setAccessibilityHelp(actionTitle)
        }
        button.isBordered = false
        button.focusRingType = .none
        button.font = .systemFont(ofSize: 14)
        if key.hasSuffix("Launch") || ["connect","login","disconnect"].contains(key) {
            button.wantsLayer = true
            button.layer?.shadowColor = NativeColors.rgb(key.hasSuffix("Launch") || NativeColors.dark ? 0x58a6ff:0x22c55e).cgColor
            button.layer?.shadowOffset = .zero
            button.layer?.shadowRadius = 10
            button.layer?.shadowOpacity = 0
        }
        add(button, key: key, group: group, y: y, height: height, x: x, width: width)
        if key.hasSuffix("Launch") || ["connect","login","disconnect"].contains(key) {button.layer?.shadowPath=CGPath(roundedRect:button.bounds,cornerWidth:key.hasSuffix("Launch") || key=="disconnect" ? 8:10,cornerHeight:key.hasSuffix("Launch") || key=="disconnect" ? 8:10,transform:nil)}
    }

    func checkbox(_ title: String, key: String, group: String, y: CGFloat, height: CGFloat, action: Selector) {
        let button = NativeButton(frame: .zero)
        button.cell = NativeCheckboxCell(textCell: title)
        button.title = title
        button.target = self
        button.action = action
        button.setButtonType(.switch)
        button.setAccessibilityRole(.checkBox)
        button.owner = self
        button.key = key
        button.setAccessibilityLabel(title)
        button.focusRingType = .none
        button.font = .systemFont(ofSize: 14)
        add(button, key: key, group: group, y: y, height: height)
    }

    @discardableResult func createWindow() -> Bool {
        if let url=Bundle.main.url(forResource:"native-messages",withExtension:"json"),
           let data=try? Data(contentsOf:url),let messages=try? JSONSerialization.jsonObject(with:data) as? [String:String] {launchMessages=messages}
        for name in ["github","claude","codex","grok","antigravity","workbuddy","theme-sun","theme-moon"] {
            guard let url = Bundle.main.url(forResource: name, withExtension: "png"),
                  let image = NSImage(contentsOf: url) else {
                showError("The app is missing its \(name) artwork.")
                return false
            }
            artwork[name] = image
        }
        window = NSWindow(contentRect: NSRect(x:0,y:0,width:400,height:456),
                          styleMask: [.titled, .closable, .miniaturizable],
                          backing: .buffered, defer: false)
        window.title = "Kobashi"
        window.delegate = self
        window.isReleasedWhenClosed = false
        let root=NSView(frame:NSRect(x:0,y:0,width:400,height:456))
        window.contentView=root
        dashboardView=FlippedView(frame:root.bounds)
        dashboardView.owner=self
        dashboardView.autoresizingMask=[.width,.height]
        root.addSubview(dashboardView)
        for kind in ["connected","device"] {
            let decoration=DecorationView();decoration.owner=self;decoration.kind=kind
            add(decoration,key:kind+"Decoration",group:kind,y:0,height:456,x:0,width:400)
        }
        window.center()
        let title = GradientField(labelWithString: "Kobashi")
        title.font = .systemFont(ofSize: 20, weight: .bold)
        add(title,key:"title",group:"all",y:22.5,height:23,x:62,width:75.546875)
        button("Toggle light/dark mode",key:"theme",group:"all",y:19,action:#selector(toggleTheme),x:336,width:32,height:32)
        label("Starting Kobashi…",key:"startingTitle",group:"starting",y:215,height:20,size:14)
        (controls["startingTitle"] as? NativeLabel)?.alignment = .center
        label("Restoring your saved connection.",key:"startingDetail",group:"starting",y:243,height:18,size:12)
        (controls["startingDetail"] as? NativeLabel)?.alignment = .center
        button("Connect with GitHub",key:"connect",group:"sign-in",y:230,action:#selector(connect),x:93.828125,width:212.34375,height:42)
        let hint = "Have an access token?"
        let link = "Paste it instead"
        let hintFont = NSFont.systemFont(ofSize: 12)
        let hintWidth=(hint as NSString).size(withAttributes:[.font:hintFont]).width
        let linkWidth=(link as NSString).size(withAttributes:[.font:hintFont]).width
        let space=(" " as NSString).size(withAttributes:[.font:hintFont]).width
        let hintX=(400-hintWidth-space-linkWidth)/2
        label(hint,key:"tokenTeaser",group:"idle",y:292,height:15,x:hintX,width:hintWidth+1,size:12)
        button(link,key:"tokenView",group:"idle",y:292,action:#selector(tokenView),x:hintX+hintWidth+space,width:linkWidth+1,height:15)
        let token = NSSecureTextField()
        token.placeholderString = "Paste your access token"
        token.setAccessibilityLabel("Access token")
        token.isBordered = false
        token.drawsBackground = false
        token.focusRingType = .none
        token.font = NSFont(name:"Menlo-Regular",size:13) ?? .monospacedSystemFont(ofSize:13,weight:.regular)
        token.delegate = self
        add(token,key:"token",group:"token",y:300,height:19,x:72,width:256)
        button("Connect",key:"login",group:"token",y:339,action:#selector(login),x:60,width:280,height:41)
        label("Enter this code at GitHub",key:"deviceLabel",group:"device",y:174,height:15,x:53,width:294,size:12)
        (controls["deviceLabel"] as? NativeLabel)?.alignment = .center
        button("https://github.com/login/device",key:"browser",group:"device",y:200,action:#selector(openGitHub),x:53,width:294,height:16)
        let code = GradientField(labelWithString: "")
        code.font = NSFont(name:"Menlo-Bold",size:32) ?? .monospacedSystemFont(ofSize:32,weight:.heavy)
        code.centered = true
        add(code,key:"code",group:"device",y:229,height:38,x:53,width:294)
        button("Copy",key:"copy",group:"device",y:277,action:#selector(copyCode),x:165.4375,width:69.109375,height:23)
        button(launchMessages["device_back"] ?? "Back to sign in", key:"backToSignIn", group:"device",
               y:390, action:#selector(done), x:110, width:180, height:24)
        (controls["backToSignIn"] as? NSButton)?.keyEquivalent = "\u{1b}"
        for key in providerKeys {
            let title = (launchMessages["provider_restore_action"] ?? "Retry restoring {app} settings")
                .replacingOccurrences(of:"{app}",with:providerName(key))
            button(title, key:key+"Restore", group:"restore", y:60, action:#selector(retryRestore(_:)), height:22)
        }
        label("",key:"account",group:"connected",y:81.5,height:16,x:78,width:140,size:13)
        button("Disconnect",key:"disconnect",group:"connected",y:75,action:#selector(disconnect),x:252.375,width:96.625,height:29)
        label("AI credits this cycle",key:"usageLabel",group:"connected",y:117,height:14,x:51,width:170,size:11)
        label("",key:"usageValue",group:"connected",y:117,height:14,x:220,width:129,size:11)
        (controls["usageValue"] as? NativeLabel)?.alignment = .right
        checkbox("Claude",key:"claude",group:"connected",y:165,height:52,action:#selector(toggleClaude))
        checkbox("Codex",key:"codex",group:"connected",y:217,height:52,action:#selector(toggleCodex))
        checkbox("Grok",key:"grok",group:"connected",y:269,height:52,action:#selector(toggleGrok))
        checkbox("Antigravity",key:"antigravity",group:"connected",y:321,height:52,action:#selector(toggleAntigravity))
        checkbox("WorkBuddy",key:"workbuddy",group:"connected",y:373,height:52,action:#selector(toggleWorkBuddy))
        for (name,title,y,action) in [("claude","Claude",CGFloat(175),#selector(openClaude)),("codex","Codex",CGFloat(227),#selector(openCodex)),("grok","Grok",CGFloat(279),#selector(openGrok)),("antigravity","Antigravity",CGFloat(331),#selector(openAntigravity)),("workbuddy","WorkBuddy",CGFloat(383),#selector(openWorkBuddy))] {
            button("Open \(title)",key:name+"Launch",group:"connected",y:y,action:action,x:45,width:32,height:32)
        }
        label("Settings", key: "settingsTitle", group: "settings", y: 60, height: 32, width: 260, size: 18)
        (controls["settingsTitle"] as? NativeLabel)?.font = .systemFont(ofSize: 18, weight: .bold)
        checkbox("Start at login", key: "startup", group: "settings", y: 100, height: 88, action: #selector(saveStartup))
        label("Start Kobashi when you sign in to your computer.", key: "startupHelp", group: "settings", y: 138, height: 34, x: 48, width: 268, size: 12)
        checkbox("Close to system tray", key: "tray", group: "settings", y: 200, height: 88, action: #selector(saveTray))
        label("Keep bridges running when the window is closed.", key: "trayHelp", group: "settings", y: 238, height: 34, x: 48, width: 268, size: 12)
        label("", key: "notice", group: "all", y: 300, height: 42, size: 12)
        button("Done", key: "done", group: "settings", y: 326, action:#selector(done),width:336,height:38)
        (controls["done"] as? NSButton)?.keyEquivalent = "\u{1b}"
        button("Quit Kobashi", key: "quit", group: "settings", y: 372, action: #selector(NSApplication.terminate(_:)), x: 144, width: 112, height: 24)
        (controls["quit"] as? NSButton)?.target = NSApp
        dashboardView.addSubview(dither)
        dither.frameTick = { [weak self] in
            guard let self else{return};for name in ["claude","codex","grok","antigravity","workbuddy","deviceDecoration"] {self.controls[name]?.needsDisplay=true}
        }
        NSWorkspace.shared.notificationCenter.addObserver(self, selector: #selector(syncAnimation), name: NSWorkspace.accessibilityDisplayOptionsDidChangeNotification, object: nil)
        syncWindowBackground();render()
        window.makeKeyAndOrderFront(nil)
        NSApp.activate(ignoringOtherApps: true)
        window.makeFirstResponder(controls["connect"])
        dither.sync()
        return true
    }

    func startServer() {
        guard let resources = Bundle.main.resourceURL else { showError("The app bundle has no resources."); return }
        let binary = "kobashi-arm64"
        let process = Process()
        process.executableURL = resources.appendingPathComponent("bin/\(binary)")
        process.arguments = ["--no-open"]
        var environment = ProcessInfo.processInfo.environment
        environment["KOBASHI_APP_PATH"] = Bundle.main.bundleURL.path
        environment["KOBASHI_CONTROL_TOKEN"] = controlToken
        process.environment = environment
        let input = Pipe()
        process.standardInput = input
        serverInput = input
        process.terminationHandler = { [weak self] process in
            DispatchQueue.main.async {
                self?.serverDidTerminate(process)
            }
        }
        do { try process.run(); serverProcess = process }
        catch {failStartup("Kobashi could not start its local bridge: \(error.localizedDescription)")}
    }

    func serverDidTerminate(_ process:Process) {
        let reason=process.terminationReason == .uncaughtSignal ? "signal":"exit status"
        // NSLog persists the launcher-side outcome in the macOS log, including
        // signals that may not have reached the child's own cleanup logger.
        NSLog("Kobashi bridge ended: %@ %d; requestedQuit=%@",reason,process.terminationStatus,terminating ? "true":"false")
        if terminating {
            completeRequestedTermination()
            return
        }
        backendExited=true
        stateRevision &+= 1
        refreshing=false
        failStartup("The native bridge stopped unexpectedly (\(reason) \(process.terminationStatus)). Quit and reopen Kobashi.")
        showWindow()
    }

    func completeRequestedTermination() {NSApp.reply(toApplicationShouldTerminate:true)}

    func request(_ path: String, body: [String: Any]? = nil,
                 completion: @escaping ([String: Any]?, String?) -> Void) {
        guard serverProcess?.isRunning == true else { completion(nil, "The native bridge is not running."); return }
        guard let url = URL(string: "http://127.0.0.1:\(UI_PORT)\(path)") else { completion(nil, "Invalid local URL."); return }
        var request = URLRequest(url: url)
        if body == nil {request.timeoutInterval = startupState == .waiting ? 1:10}
        request.setValue("Bearer \(controlToken)", forHTTPHeaderField: "Authorization")
        if let body {
            request.httpMethod = "POST"
            request.setValue("application/json", forHTTPHeaderField: "Content-Type")
            do { request.httpBody = try JSONSerialization.data(withJSONObject: body) }
            catch { completion(nil, error.localizedDescription); return }
        }
        localSession.dataTask(with: request) { data, response, error in
            var result: [String: Any]?
            var message = error?.localizedDescription
            if message == nil,
               (response as? HTTPURLResponse)?.value(forHTTPHeaderField: "X-Kobashi-Native") != "1" {
                message = "The native bridge is unavailable. Another app may be using its ports."
            }
            if let data, message == nil {
                do {
                    result = try JSONSerialization.jsonObject(with: data) as? [String: Any]
                    if result == nil { message = "The native bridge returned an invalid response." }
                } catch { message = error.localizedDescription }
                if let response = response as? HTTPURLResponse, response.statusCode != 200 {
                    let code = result?["error"] as? String ?? "Native bridge error \(response.statusCode)."
                    let names = ["/api/claude/open":"Claude","/api/codex/open":"Codex","/api/grok/open":"Grok","/api/antigravity/open":"Antigravity","/api/workbuddy/open":"WorkBuddy"]
                    if let name=names[path] {message=(self.launchMessages[code] ?? self.launchMessages["launch_failed"] ?? "Could not open {app}.").replacingOccurrences(of:"{app}",with:name)} else {message=code}
                }
            }
            // A failed toggle or disconnect can still contain authoritative
            // recovery state, including other providers that already succeeded.
            let finalResult = message == nil || body != nil ? result : nil
            let finalMessage = message
            DispatchQueue.main.async { completion(finalResult, finalMessage) }
        }.resume()
    }

    func refresh() {
        guard !refreshing, !terminating, !busy, !backendExited else { return }
        refreshing = true
        let revision = stateRevision
        request("/api/status") { [weak self] value, error in
            guard let self else { return }
            guard revision == self.stateRevision,!self.terminating,!self.backendExited else { self.refreshing = false; return }
            if let value {
                if value["ready"] as? Bool == false {
                    self.refreshing=false
                    self.render()
                    return
                }
                guard let connected=value["connected"] as? Bool else {
                    self.refreshing=false
                    self.handleRefreshFailure("The native bridge returned an incomplete startup status.")
                    return
                }
                let firstReady=self.startupState != .ready
                self.startupState = .ready
                self.stopStartupTimers()
                if (self.status["connected"] as? Bool) != connected {
                    self.clearAccountFeedback()
                }
                self.status = value
                if firstReady || self.notice == self.lastRefreshFailure {self.notice=""}
                self.lastStartupFailure=nil;self.lastRefreshFailure=nil
                if firstReady {self.currentView=connected ? "connected":"idle"}
                else if self.currentView != "settings",connected {self.currentView="connected"}
                else if self.currentView == "connected",!connected {self.currentView="idle"}
                self.render()
            } else {
                self.refreshing=false
                self.handleRefreshFailure(error ?? "The native bridge did not return a status.")
                return
            }
            self.request("/api/settings") { [weak self] value, error in
                guard let self else { return }
                self.refreshing = false
                guard revision == self.stateRevision,!self.terminating,!self.backendExited else { return }
                if let value {
                    self.settings = value
                    self.closeToTray = value["closeToTray"] as? Bool ?? true
                    if !self.startupHandled {
                        self.startupHandled = true
                        if ProcessInfo.processInfo.arguments.contains("--startup"), self.closeToTray {
                            self.window.orderOut(nil)
                            self.dither.sync()
                        }
                    }
                }
                self.render()
            }
        }
    }

    func handleRefreshFailure(_ message:String) {
        guard !terminating,!backendExited else{return}
        if startupState == .waiting {
            lastStartupFailure=message
            // A spawned child has not necessarily bound its local HTTP port yet.
            // Keep the neutral first frame until a ready status or the deadline.
            render()
            return
        }
        if startupState == .ready {lastRefreshFailure=message;notice=message;render()}
    }

    func action(_ requestedPath: String, _ body: [String: Any] = [:]) {
        guard !busy, !terminating,startupState == .ready else { return }
        if ["/api/start", "/api/token-login"].contains(requestedPath), pendingRecovery != nil { return }
        if requestedPath == "/api/disconnect" { disconnectFailed = false }
        let toggleProviderKey = toggleProvider(requestedPath)
        var path = requestedPath
        if let key = toggleProviderKey, providerPhase(key) == "preparing" {
            path = "/api/cancel-" + key
        }
        busy = true
        activePath=path
        if path == "/api/token-login" || path == "/api/start" {tokenInvalid=false}
        let launchProvider=["/api/claude/open":"claude","/api/codex/open":"codex","/api/grok/open":"grok","/api/antigravity/open":"antigravity","/api/workbuddy/open":"workbuddy"][path]
        if let provider=launchProvider ?? toggleProviderKey {
            providerToggleError.removeValue(forKey:provider)
            if toggleProviderKey != nil {
                providerLaunchStatus.removeValue(forKey:provider)
                (controls[provider+"Launch"] as? NativeButton)?.failed=false
            }
            controls[provider]?.needsDisplay=true;controls[provider+"Launch"]?.needsDisplay=true
        }
        let launchKey=launchProvider.map{$0+"Launch"}
        if let launchKey {(controls[launchKey] as? NativeButton)?.failed=false}
        if let launchProvider {setProviderLaunchStatus(launchProvider,.opening)}
        stateRevision &+= 1
        noticeRevision = UUID()
        let revision = noticeRevision
        actionFocus = window.firstResponder
        if let field = controls.values.first(where: {
            ($0 as? NSTextField)?.currentEditor() === window.firstResponder
        }) { actionFocus = field }
        notice = launchProvider == nil ? "Working...":""
        render()
        request(path, body: body) { [weak self] value, error in
            guard let self else { return }
            guard !self.terminating,!self.backendExited,self.startupState == .ready else{return}
            guard self.noticeRevision == revision else { return }
            self.busy = false
            self.activePath=nil
            if let providers = value?["providers"] as? [String: Any] {
                self.status["providers"] = providers
            }
            if let installations = value?["workbuddyCompatibility"] {
                self.status["workbuddyCompatibility"] = installations
            }
            for key in self.providerKeys {
                let field = key+"Enabled"
                if let enabled = value?[field] as? Bool { self.status[field] = enabled }
            }
            self.notice = launchProvider == nil && toggleProviderKey == nil ? error ?? "":""
            if let launchKey {(self.controls[launchKey] as? NativeButton)?.failed=error != nil}
            if let launchProvider,error != nil {
                let code = value?["error"] as? String ?? ""
                var failure = ProviderLaunchStatus.failed
                if launchProvider == "grok" && code == "grok_build_unreviewed" {
                    failure = .unsupportedVersion
                } else if launchProvider == "workbuddy",
                          ["workbuddy_install_pending","workbuddy_not_installed","workbuddy_custom_models_unavailable","workbuddy_model_format"].contains(code) {
                    failure = .workBuddyIssue(String(code.dropFirst("workbuddy_".count)))
                }
                self.setProviderLaunchStatus(launchProvider,failure,clearAfter:6)
            }
            if let key=toggleProviderKey, let error {
                self.setProviderToggleError(key,self.toggleFailureLabel(key,error))
                if self.currentView != "connected" {
                    self.notice = "Could not restore \(self.providerName(key)) settings. Please try again."
                }
            }
            if path == "/api/poll", error != nil { self.finishDevice(value?["reason"] as? String ?? "network") }
            if path == "/api/disconnect", error != nil {
                self.disconnectFailed = true
                self.notice = ""
            }
            if path=="/api/token-login", error != nil {self.tokenInvalid=true;self.actionFocus=self.controls["token"]}
            if let value, error == nil {
                switch path {
                case "/api/start":
                    if let code = value["user_code"] as? String, !code.isEmpty,
                       let device = value["device_code"] as? String, !device.isEmpty {
                        self.clearDevice()
                        self.deviceCode = device
                        self.verificationURL = value["verification_uri"] as? String ?? ""
                        (self.controls["browser"] as? NSButton)?.title = self.verificationURL
                        self.setLabel("code", code)
                        self.currentView = "device"
                        self.pollInterval = max(1, value["interval"] as? Double ?? 5)
                        self.nextPoll = Date().addingTimeInterval(self.pollInterval)
                        self.expires = Date().addingTimeInterval(value["expires_in"] as? Double ?? 900)
                        self.openGitHub()
                        self.actionFocus = self.controls["copy"]
                    } else { self.notice = "GitHub did not return a device code." }
                case "/api/token-login", "/api/poll":
                    if value["ok"] as? Bool == true {
                        self.tokenInvalid=false
                        self.clearDevice()
                        (self.controls["token"] as? NSSecureTextField)?.stringValue = ""
                        self.status["connected"] = true
                        self.status["username"] = value["username"]
                        self.currentView = "connected"
                        self.actionFocus = self.controls["claude"]
                        self.refresh()
                    } else if path == "/api/poll" {
                        let reason = value["reason"] as? String ?? value["error"] as? String ?? ""
                        if value["pending"] as? Bool == true && ["authorization_pending", "slow_down"].contains(reason) {
                            if reason == "slow_down" { self.pollInterval += 5 }
                            self.nextPoll = Date().addingTimeInterval(self.pollInterval)
                        } else {
                            self.finishDevice(reason)
                        }
                    } else {
                        self.notice = ["invalid_token": "That token isn't valid. Check you copied the whole thing.",
                                       "no_copilot": "This token works, but the account has no Copilot access. A new token won't help — the subscription needs checking.",
                                       "network": "Couldn't reach GitHub. Check your connection and try again."][value["reason"] as? String ?? ""] ?? "GitHub couldn't verify this token right now. Try again in a moment."
                        if path=="/api/token-login" {self.tokenInvalid=true;self.actionFocus=self.controls["token"]}
                    }
                case "/api/settings":
                    self.settings = value
                    self.closeToTray = value["closeToTray"] as? Bool ?? self.closeToTray
                    self.notice = "Settings saved."
                case "/api/toggle-codex", "/api/toggle-claude", "/api/toggle-grok", "/api/toggle-antigravity", "/api/toggle-workbuddy":
                    if let toggleProviderKey {self.setProviderToggleError(toggleProviderKey,nil)}
                    if ["idle", "token"].contains(self.currentView) {
                        self.actionFocus = self.controls[self.currentView == "token" ? "token" : "connect"]
                    }
                case "/api/codex/open", "/api/claude/open", "/api/grok/open", "/api/antigravity/open", "/api/workbuddy/open":
                    if let launchProvider {self.setProviderLaunchStatus(launchProvider,nil)}
                    self.refresh()
                case "/api/disconnect":
                    self.clearAccountFeedback()
                    self.currentView = value["next"] as? String == "token" ? "token" : "idle"
                    self.actionFocus = self.controls["connect"]
                    if self.currentView == "token" { self.actionFocus = self.controls["token"] }
                    self.status["connected"] = false
                    self.status.removeValue(forKey:"username")
                    self.status.removeValue(forKey:"usage")
                    self.refresh()
                case "/api/appearance": self.status["appearance"] = value["appearance"]
                default: self.refresh()
                }
                if value["restartRequired"] as? Bool == true && value["providers"] == nil {
                    if let provider=launchProvider ?? toggleProviderKey {self.setProviderLaunchStatus(provider,.restartRequired,clearAfter:10)}
                    else {
                        self.notice = self.launchMessages["antigravity_restart_required"] ?? "Quit and reopen the Kobashi Antigravity profile to refresh its models. Your personal Antigravity window is separate."
                        DispatchQueue.main.asyncAfter(deadline:.now()+10) { [weak self] in
                            guard let self, self.noticeRevision==revision else{return}; self.notice="";self.render()
                        }
                    }
                }
            }
            self.render()
            if let pending = self.pendingRecovery, self.currentView == "idle" {
                self.actionFocus = self.controls[pending+"Restore"]
            }
            if let focus = self.actionFocus as? NSView, !focus.isHidden {
                self.window.makeFirstResponder(focus)
            }
            if self.tokenInvalid { (self.controls["token"] as? NSSecureTextField)?.selectText(nil) }
            if error != nil { self.refresh() }
        }
    }

    func setLabel(_ key: String, _ value: String) {
        guard let label = controls[key] as? NativeLabel else { return }
        if label.stringValue != value {
            label.stringValue = value
            label.toolTip = value
            NSAccessibility.post(element: label, notification: .valueChanged)
        }
    }

    var usageValues: (CGFloat, CGFloat)? {
        guard !disconnectFailed, let usage = status["usage"] as? [String: Any], usage["unlimited"] as? Bool != true,
              let used = usage["creditsUsed"] as? NSNumber, let total = usage["entitlement"] as? NSNumber,
              CFGetTypeID(used) != CFBooleanGetTypeID(), CFGetTypeID(total) != CFBooleanGetTypeID(),
              used.doubleValue.isFinite, total.doubleValue.isFinite, used.doubleValue >= 0, total.doubleValue > 0 else { return nil }
        return (CGFloat(used.doubleValue), CGFloat(total.doubleValue))
    }

    func textHeight(_ text:String,width:CGFloat,line:CGFloat)->CGFloat {
        let paragraph=NSMutableParagraphStyle();paragraph.minimumLineHeight=line;paragraph.maximumLineHeight=line;paragraph.lineBreakMode = .byWordWrapping
        let height=(text as NSString).boundingRect(with:NSSize(width:width,height:1000),options:[.usesLineFragmentOrigin,.usesFontLeading],attributes:[.font:NSFont.systemFont(ofSize:12),.paragraphStyle:paragraph]).height
        return max(line,ceil(height/line)*line)
    }
    var tokenErrorHeight:CGFloat {currentView=="token" && tokenInvalid && !notice.isEmpty ? 20+textHeight(notice,width:236,line:18):0}
    var tokenShift:CGFloat {tokenErrorHeight>0 ? (tokenErrorHeight+10)/2:0}

    func drawArtwork(_ key: String, in rect: NSRect, tint: NSColor? = nil) {
        guard let image = artwork[key] else { return }
        if let tint {
            let colored = NSImage(size: rect.size, flipped: true) { box in
                image.draw(in: box, from: .zero, operation: .sourceOver, fraction: 1, respectFlipped: true, hints: nil)
                tint.setFill()
                box.fill(using: .sourceIn)
                return true
            }
            colored.draw(in: rect, from: .zero, operation: .sourceOver, fraction: 1, respectFlipped: true, hints: nil)
        } else {
            image.draw(in: rect, from: .zero, operation: .sourceOver, fraction: 1, respectFlipped: true, hints: nil)
        }
    }

    func controlTextDidChange(_ notification: Notification) {
        guard notification.object as? NSSecureTextField === controls["token"], !busy else { return }
        notice = ""
        tokenInvalid = false
        render()
    }

    func controlTextDidBeginEditing(_ notification: Notification) { dashboardView?.needsDisplay=true }
    func controlTextDidEndEditing(_ notification: Notification) { dashboardView?.needsDisplay=true }

    func render() {
        let changedView=renderedView != currentView
        renderedView=currentView
        let appearance = status["appearance"] as? String ?? "system"
        NSApp.appearance = appearance == "dark" ? NSAppearance(named: .darkAqua) : appearance == "light" ? NSAppearance(named: .aqua) : nil
        syncWindowBackground()
        let colors = NativeColors.current
        controls["connect"]?.frame.origin.y = currentView == "token" ? 250-tokenShift:230
        controls["token"]?.frame.origin.y=300-tokenShift
        controls["login"]?.frame.origin.y=339-tokenShift
        dither.frame = .zero
        if let button=controls["copy"] as? NSButton {
            button.title=copied ? "Copied!":"Copy"
            let width:CGFloat=copied ? ("Copied!" as NSString).size(withAttributes:[.font:NSFont.systemFont(ofSize:11)]).width+42:69.109375
            button.frame=NSRect(x:(400-width)/2,y:277,width:width,height:23)
        }
        let noticeFrame: NSRect
        switch currentView {
        case "starting": noticeFrame=NSRect(x:32,y:278,width:336,height:60)
        case "bridge-error": noticeFrame=NSRect(x:32,y:160,width:336,height:90)
        case "connected": noticeFrame = disconnectFailed ? NSRect(x:51,y:112,width:298,height:30) : .zero
        case "settings": noticeFrame=NSRect(x:32,y:292,width:336,height:26)
        case "token": noticeFrame=tokenErrorHeight>0 ? NSRect(x:92,y:390-tokenShift,width:236,height:tokenErrorHeight-20):NSRect(x:60,y:390,width:280,height:54)
        case "device": noticeFrame=NSRect(x:54,y:352,width:314,height:16)
        default: noticeFrame=NSRect(x:32,y:320,width:336,height:70)
        }
        controls["notice"]?.frame = pendingRecovery == nil ? noticeFrame : NSRect(x:32,y:63,width:336,height:32)
        (controls["notice"] as? NativeLabel)?.alignment = pendingRecovery == nil ? .left : .center
        (controls["notice"] as? NativeLabel)?.fixedLineHeight=currentView=="token" ? 18:nil
        for (group, views) in groups {
            let visible = group == "all" || group == currentView ||
                (group == "sign-in" && ["idle", "token"].contains(currentView))
            for view in views {
                view.isHidden = !visible
                if let button=view as? NSButton,view !== controls["quit"],view !== controls["done"] {button.isEnabled = !busy && startupState == .ready && !terminating}
                if let field = view as? NativeLabel {field.textColor=colors.muted}
                view.needsDisplay = true
            }
        }
        let token = controls["token"] as? NSSecureTextField
        if pendingRecovery != nil { (controls["connect"] as? NSButton)?.isEnabled = false }
        controls["connect"]?.alphaValue = pendingRecovery == nil ? 1 : 0.45
        token?.isEnabled = !busy
        token?.textColor = colors.text
        token?.placeholderAttributedString=NSAttributedString(string:"Paste your access token",attributes:[.font:token?.font ?? .monospacedSystemFont(ofSize:13,weight:.regular),.foregroundColor:colors.muted.withAlphaComponent(0.6)])
        (controls["login"] as? NSButton)?.isEnabled = !busy && pendingRecovery == nil && !(token?.stringValue.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty ?? true)
        (controls["login"] as? NSButton)?.title = activePath == "/api/token-login" ? "Verifying…" : "Connect"
        controls["login"]?.alphaValue=(controls["login"] as? NSButton)?.isEnabled == true ? 1:0.45
        var restoreY: CGFloat = 97
        for key in providerKeys {
            if let retry = controls[key+"Restore"], ["idle","token"].contains(currentView),
               providerPhase(key) == "pending_restore" {
                retry.isHidden = false
                retry.frame.origin.y = restoreY
                restoreY += 24
            }
            let toggle = controls[key] as? NativeButton
            toggle?.confirmState(providerActive(key),animated:!changedView)
            updateProviderAccessibility(key,announce:!changedView && currentView=="connected")
        }
        for (name, supported) in [("codex", "desktopLaunchSupported"), ("claude", "claudeDesktopLaunchSupported"), ("grok", "grokDesktopLaunchSupported"), ("antigravity", "antigravityDesktopLaunchSupported"), ("workbuddy", "workbuddyDesktopLaunchSupported")] {
            let button = controls[name + "Launch"] as? NativeButton
            button?.isEnabled = !busy && status["connected"] as? Bool == true && status[supported] as? Bool == true &&
                providerActive(name)
            button?.alphaValue=busy && activePath=="/api/\(name)/open" ? 0.65:1
            if button?.isEnabled != true {button?.setHover(false)}
            button?.failed = providerLaunchStatus[name]?.isFailure == true
        }
        for (key, field) in [("startup", "startAtLogin"), ("tray", "closeToTray")] {
            (controls[key] as? NSButton)?.state = settings[field] as? Bool == true ? .on : .off
        }
        setLabel("account", "@\(status["username"] as? String ?? "")")
        (controls["account"] as? NativeLabel)?.textColor = colors.badgeText
        (controls["settingsTitle"] as? NativeLabel)?.textColor = colors.text
        for key in ["usageLabel", "usageValue"] { controls[key]?.isHidden = currentView != "connected" || usageValues == nil }
        if let (used, total) = usageValues {
            let formatter = NumberFormatter()
            formatter.numberStyle = .decimal
            formatter.locale = Locale(identifier: "en_US")
            formatter.maximumFractionDigits = 3
            let usedText = formatter.string(from: NSNumber(value: Double(used))) ?? "\(used)"
            let totalText = formatter.string(from: NSNumber(value: Double(total))) ?? "\(total)"
            setLabel("usageValue", "\(usedText) / \(totalText)")
            let paragraph=NSMutableParagraphStyle();paragraph.alignment = .right
            let value=NSMutableAttributedString(string:usedText,attributes:[.font:NSFont.monospacedDigitSystemFont(ofSize:11,weight:.semibold),.foregroundColor:colors.text,.paragraphStyle:paragraph])
            value.append(NSAttributedString(string:" / \(totalText)",attributes:[.font:NSFont.monospacedDigitSystemFont(ofSize:11,weight:.regular),.foregroundColor:colors.muted,.paragraphStyle:paragraph]))
            (controls["usageValue"] as? NativeLabel)?.richText=value
        }
        var message = notice
        if currentView == "connected" && disconnectFailed { message = launchMessages["disconnect_failed"] ?? "Could not disconnect." }
        if message.isEmpty, pendingRecovery != nil { message = launchMessages["provider_restore_hint"] ?? "" }
        if message.isEmpty,startupState == .ready {message=status["error"] as? String ?? ""}
        if message.isEmpty, currentView == "settings" { message = settings["error"] as? String ?? "" }
        if message.isEmpty, currentView == "settings" { message = "Changes are saved automatically." }
        if message.isEmpty, currentView == "device" { message = "Waiting for authorization..." }
        setLabel("notice", message)
        if !message.isEmpty, !["Working...", "Settings saved.", "Code copied."].contains(message),
           message != launchMessages["antigravity_restart_required"],
           !message.hasPrefix("Opening "), !message.hasSuffix(" opened."), !message.hasSuffix(" is already running."),
           currentView != "device", currentView != "starting", !terminating, message != "Changes are saved automatically." {
            (controls["notice"] as? NativeLabel)?.textColor = colors.danger
        }
        updateStatusMenu()
        window.defaultButtonCell = (controls[currentView == "token" ? "login" : "connect"] as? NSButton)?.cell as? NSButtonCell
        if !["idle", "token"].contains(currentView) { window.defaultButtonCell = nil }
        dashboardView?.needsDisplay=true
        dither.active = startupState == .ready && !terminating && providerKeys.contains { providerActive($0) }
        dither.spinner=currentView == "device"
        dither.isHidden = !["connected","device"].contains(currentView)
        dither.sync()
        if changedView && ["connected","device"].contains(currentView) && !dither.frozen && window.isVisible && !NSWorkspace.shared.accessibilityDisplayShouldReduceMotion {
            for view in groups[currentView] ?? [] {
                view.wantsLayer=true
                let alpha=CABasicAnimation(keyPath:"opacity");alpha.fromValue=0;alpha.toValue=1
                let slide=CABasicAnimation(keyPath:"transform.translation.y");slide.fromValue=8;slide.toValue=0
                let animation=CAAnimationGroup();animation.animations=[alpha,slide];animation.duration=0.4
                animation.timingFunction=CAMediaTimingFunction(controlPoints:0.25,0.1,0.25,1)
                view.layer?.add(animation,forKey:"page-fade-in")
            }
        }
    }

    func clearDevice() {
        deviceCode = ""; verificationURL = ""
        nextPoll = .distantFuture; expires = .distantFuture
        copiedReset?.invalidate(); copiedReset=nil; copied=false
        setLabel("code", "")
        (controls["browser"] as? NSButton)?.title = ""
    }
    func clearAccountFeedback() {
        disconnectFailed = false
        clearDevice()
        tokenInvalid = false
        (controls["token"] as? NSSecureTextField)?.stringValue = ""
        providerToggleError.removeAll()
        providerLaunchStatus.removeAll()
        providerLaunchRevision.removeAll()
    }
    func finishDevice(_ reason: String) {
        clearDevice()
        currentView = "idle"
        tokenInvalid = false
        let known = ["access_denied","expired_token","no_copilot","network"]
        notice = launchMessages["device_"+(known.contains(reason) ? reason : "failed")] ?? "Connect again or paste a token."
        actionFocus = controls["connect"]
    }
    func pollDevice() {
        guard currentView == "device", !deviceCode.isEmpty, !busy else { return }
        if Date() >= expires {
            finishDevice("expired_token")
            render()
            window.makeFirstResponder(controls["connect"])
        } else if Date() >= nextPoll {
            action("/api/poll", ["device_code": deviceCode])
        }
    }
    @objc func retryRestore(_ sender: NativeButton) {
        let key = String(sender.key.dropLast("Restore".count))
        guard ["idle","token"].contains(currentView), providerPhase(key) == "pending_restore" else {return}
        action("/api/toggle-\(key)")
    }

    @objc func connect() { action("/api/start") }
    @objc func tokenView() { currentView = "token"; notice = ""; render(); window.makeFirstResponder(controls["token"]) }
    @objc func login() {
        let token = (controls["token"] as? NSSecureTextField)?.stringValue.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
        if !token.isEmpty { action("/api/token-login", ["token": token]) }
    }
    @objc func toggleCodex() { action("/api/toggle-codex") }
    @objc func toggleClaude() { action("/api/toggle-claude") }
    @objc func toggleGrok() { action("/api/toggle-grok") }
    @objc func toggleAntigravity() { action("/api/toggle-antigravity") }
    @objc func toggleWorkBuddy() { action("/api/toggle-workbuddy") }
    @objc func openClaude() { action("/api/claude/open") }
    @objc func openCodex() { action("/api/codex/open") }
    @objc func openGrok() { action("/api/grok/open") }
    @objc func openAntigravity() { action("/api/antigravity/open") }
    @objc func openWorkBuddy() { action("/api/workbuddy/open") }
    @objc func disconnect() { action("/api/disconnect") }
    @objc func settingsView() { currentView = "settings"; notice = ""; render(); window.makeFirstResponder(controls["startup"]) }
    @objc func saveStartup() { action("/api/settings", ["startAtLogin": (controls["startup"] as? NSButton)?.state == .on]) }
    @objc func saveTray() { action("/api/settings", ["closeToTray": (controls["tray"] as? NSButton)?.state == .on]) }
    @objc func done() {
        guard !busy || currentView == "settings" else { return }
        if currentView == "device" || currentView == "token" {
            noticeRevision = UUID()
            stateRevision &+= 1
            clearDevice()
            tokenInvalid = false
            (controls["token"] as? NSSecureTextField)?.stringValue = ""
        }
        currentView = status["connected"] as? Bool == true ? "connected" : "idle"
        notice = ""
        render()
        window.makeFirstResponder(controls[currentView == "idle" ? "connect" : "claude"])
    }
    @objc func copyCode() {
        NSPasteboard.general.clearContents()
        if !NSPasteboard.general.setString((controls["code"] as? NativeLabel)?.stringValue ?? "", forType: .string) { notice = "Could not write clipboard." }
        else {showCopiedState()}
        render()
    }
    func showCopiedState() {
        copiedReset?.invalidate();copied=true;render()
        copiedReset=Timer.scheduledTimer(withTimeInterval:2,repeats:false){[weak self] _ in
            guard let self else{return};self.copied=false;self.copiedReset=nil;self.render()
        }
    }
    @objc func openGitHub() {
        guard let url = URL(string: verificationURL), url.scheme == "https" else { notice = "Invalid GitHub verification URL."; render(); return }
        if !NSWorkspace.shared.open(url) { notice = "Could not open GitHub."; render() }
    }
    @objc func openProject() {
        if !NSWorkspace.shared.open(URL(string: "https://github.com/xjin6/kobashi")!) {
            notice = "Could not open the project page."
            render()
        }
    }
    @objc func toggleTheme() {
        let dark = NSApp.effectiveAppearance.bestMatch(from: [.darkAqua, .aqua]) == .darkAqua
        let systemDark=UserDefaults.standard.string(forKey:"AppleInterfaceStyle")=="Dark"
        action("/api/appearance",["appearance":nextThemeMode(currentDark:dark,systemDark:systemDark)])
    }
    @objc func showWindow() {
        NSApp.setActivationPolicy(.regular)
        if window.isMiniaturized { window.deminiaturize(nil) }
        window.makeKeyAndOrderFront(nil)
        NSApp.activate(ignoringOtherApps: true)
        dither.sync()
    }
    func windowShouldClose(_ sender: NSWindow) -> Bool {
        if !closeToTray { return true }
        sender.orderOut(nil)
        syncAnimation()
        return false
    }
    @objc func syncAnimation() {
        syncWindowBackground()
        dither.sync()
        if !window.isVisible || window.isMiniaturized || !window.occlusionState.contains(.visible) || NSApp.isHidden || NSWorkspace.shared.accessibilityDisplayShouldReduceMotion {
            for view in controls.values {
                (view as? NativeButton)?.stopTransitions()
                (view as? NativeButton)?.setHover(false)
                view.layer?.removeAnimation(forKey:"page-fade-in")
                view.layer?.removeAnimation(forKey:"button-press")
                view.layer?.removeAnimation(forKey:"hover")
                if view is NativeButton {view.layer?.transform=CATransform3DIdentity}
            }
        }
    }
    func windowDidChangeOcclusionState(_ notification: Notification) { syncAnimation() }
    func windowDidMiniaturize(_ notification: Notification) { syncAnimation() }
    func windowDidDeminiaturize(_ notification: Notification) { syncAnimation() }
    func applicationDidHide(_ notification: Notification) { syncAnimation() }
    func applicationDidUnhide(_ notification: Notification) { syncAnimation() }
    func applicationShouldHandleReopen(_ sender: NSApplication, hasVisibleWindows flag: Bool) -> Bool { showWindow(); return true }
    func applicationShouldTerminateAfterLastWindowClosed(_ sender: NSApplication) -> Bool { !closeToTray }
    func applicationShouldTerminate(_ sender: NSApplication) -> NSApplication.TerminateReply {
        if terminating { return .terminateLater }
        terminating = true
        stopStartupTimers()
        desktopTimer?.invalidate()
        dither.timer?.invalidate(); dither.timer = nil
        guard serverProcess?.isRunning == true else {return .terminateNow}
        notice = "Restoring client configurations..."
        render()
        // EOF requests graceful cleanup from our own native child; never force-kill it.
        serverInput?.fileHandleForWriting.closeFile()
        return .terminateLater
    }
    func applicationWillTerminate(_ notification: Notification) {
        terminating=true
        stopStartupTimers()
        desktopTimer?.invalidate()
        copiedReset?.invalidate();copiedReset=nil
        dither.timer?.invalidate(); dither.timer = nil
        NSWorkspace.shared.notificationCenter.removeObserver(self)
        serverInput?.fileHandleForWriting.closeFile()
        localSession.invalidateAndCancel()
        if let item = statusItem { NSStatusBar.system.removeStatusItem(item) }
    }
    func showError(_ message: String) {
        let alert = NSAlert()
        alert.messageText = "Kobashi"
        alert.informativeText = message
        alert.alertStyle = .warning
        alert.runModal()
    }
}

let app = NSApplication.shared
let delegate = AppDelegate()
app.delegate = delegate
app.run()
