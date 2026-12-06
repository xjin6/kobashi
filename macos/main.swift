import Cocoa

let UI_PORT = 18922

struct NativeColors {
    let background, text, muted, panel, border, button, hover, input: NSColor
    let accent, secondary, danger, track, on, tile, badge: NSColor
    let connected, disconnected: NSColor

    static func rgb(_ value: UInt32) -> NSColor {
        NSColor(srgbRed: CGFloat((value >> 16) & 255) / 255,
                green: CGFloat((value >> 8) & 255) / 255,
                blue: CGFloat(value & 255) / 255, alpha: 1)
    }

    static var current: NativeColors {
        let dark = NSApp.effectiveAppearance.bestMatch(from: [.darkAqua, .aqua]) == .darkAqua
        let values: [UInt32] = dark
            ? [0x0a0c10, 0xe6edf3, 0x8b949e, 0x1e2229, 0x272c33, 0x1c2127, 0x2a3038, 0x0c1016,
               0x58a6ff, 0xa371f7, 0xf85149, 0x21262d, 0x1f6feb, 0x2f343b, 0x24303e]
            : [0xf0f4f0, 0x1a2e1a, 0x5a6e5a, 0xf0f9f2, 0xd9e8de, 0xffffff, 0xf0fdf4, 0xf0fbf3,
               0x15803d, 0x0891b2, 0xdc2626, 0xd1d5db, 0x238636, 0xffffff, 0xdef3e2]
        let c = values.map(rgb)
        let high = NSWorkspace.shared.accessibilityDisplayShouldIncreaseContrast
        return NativeColors(background: c[0], text: c[1], muted: high ? c[1] : c[2], panel: c[3],
                            border: high ? c[1] : c[4], button: c[5], hover: c[6], input: c[7],
                            accent: c[8], secondary: c[9], danger: c[10], track: c[11],
                            on: c[12], tile: c[13], badge: c[14],
                            connected: high ? c[1] : rgb(dark ? 0x3fb950 : 0x15803d),
                            disconnected: high ? c[1] : rgb(dark ? 0x9ca3af : 0x6b7280))
    }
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
                alignment: NSTextAlignment = .left) {
    let paragraph = NSMutableParagraphStyle()
    paragraph.alignment = alignment
    paragraph.lineBreakMode = .byTruncatingTail
    (text as NSString).draw(in: rect, withAttributes: [.font: font, .foregroundColor: color, .paragraphStyle: paragraph])
}

func gradientText(_ text: String, in rect: NSRect, font: NSFont, centered: Bool = false, spacing: CGFloat = 0) {
    let colors = NativeColors.current
    let mask = NSImage(size: rect.size, flipped: true) { box in
        let paragraph = NSMutableParagraphStyle()
        paragraph.alignment = centered ? .center : .left
        (text as NSString).draw(in: box, withAttributes: [.font: font, .foregroundColor: NSColor.white,
                                                         .paragraphStyle: paragraph, .kern: spacing])
        return true
    }
    let image = NSImage(size: rect.size, flipped: true) { box in
        NSGradient(starting: colors.accent, ending: colors.secondary)!.draw(in: box, angle: 0)
        mask.draw(in: box, from: .zero, operation: .destinationIn, fraction: 1)
        return true
    }
    image.draw(in: rect, from: .zero, operation: .sourceOver, fraction: 1, respectFlipped: false, hints: nil)
}

final class GradientField: NSTextField {
    override var isFlipped: Bool { true }
    var centered = false
    override func draw(_ dirtyRect: NSRect) {
        gradientText(stringValue, in: bounds, font: font ?? .systemFont(ofSize: 20, weight: .bold),
                     centered: centered, spacing: centered ? 5.76 : 0)
    }
}

final class FlippedView: NSView {
    weak var owner: AppDelegate?
    override var isFlipped: Bool { true }
    override func draw(_ dirtyRect: NSRect) {
        let c = NativeColors.current
        c.background.setFill()
        bounds.fill()
        let mark = NSBezierPath()
        mark.move(to: NSPoint(x: 48, y: 29))
        mark.line(to: NSPoint(x: 36, y: 38))
        mark.line(to: NSPoint(x: 48, y: 47))
        mark.lineWidth = 3.3
        mark.lineCapStyle = .round
        mark.lineJoinStyle = .round
        c.accent.setStroke()
        mark.stroke()
        guard let owner else { return }
        switch owner.currentView {
        case "connected":
            rounded(NSRect(x: 32, y: 115, width: 336, height: 88), radius: 12, fill: c.panel, border: c.border)
            let account = owner.status["username"] as? String ?? ""
            let width = min(175, ("@\(account)" as NSString).size(withAttributes: [.font: NSFont.systemFont(ofSize: 13)]).width + 38)
            rounded(NSRect(x: 50, y: 130, width: width, height: 27), radius: 13, fill: c.badge, border: c.border)
            owner.drawArtwork("github", in: NSRect(x: 55, y: 135, width: 16, height: 16), tint: c.accent)
            if let (used, total) = owner.usageValues {
                rounded(NSRect(x: 50, y: 189, width: 299, height: 5), radius: 3, fill: c.track, border: c.track)
                if used > 0 {
                    let track = NSBezierPath(roundedRect: NSRect(x: 50, y: 189, width: max(3, min(1, used / total) * 299), height: 5),
                                             xRadius: 3, yRadius: 3)
                    NSGradient(starting: c.accent, ending: c.secondary)!.draw(in: track, angle: 0)
                }
            }
        case "device":
            rounded(NSRect(x: 32, y: 182, width: 336, height: 170), radius: 12, fill: c.input, border: c.border)
        case "token":
            let focus = (owner.controls["token"] as? NSTextField)?.currentEditor() != nil
            rounded(NSRect(x: 60, y: 265, width: 280, height: 40), radius: 10, fill: c.input, border: owner.tokenInvalid ? c.danger : focus ? c.accent : c.border)
        case "settings":
            rounded(NSRect(x: 32, y: 118, width: 336, height: 88), radius: 12, fill: c.panel, border: c.border)
            rounded(NSRect(x: 32, y: 218, width: 336, height: 88), radius: 12, fill: c.panel, border: c.border)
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
    override var isFlipped: Bool { true }
    private let bayer = [0,32,8,40,2,34,10,42,48,16,56,24,50,18,58,26,12,44,4,36,14,46,6,38,60,28,52,20,62,30,54,22,3,35,11,43,1,33,9,41,51,19,59,27,49,17,57,25,15,47,7,39,13,45,5,37,63,31,55,23,61,29,53,21]
    func sync() {
        let animate = active && !isHidden && window?.isVisible == true && window?.isMiniaturized == false &&
            window?.occlusionState.contains(.visible) == true && !NSApp.isHidden &&
            !NSWorkspace.shared.accessibilityDisplayShouldReduceMotion
        if animate && timer == nil {
            timer = Timer.scheduledTimer(withTimeInterval: 0.05, repeats: true) { [weak self] _ in
                guard let self else { return }; self.phase += 0.05; self.needsDisplay = true
            }
        } else if !animate { timer?.invalidate(); timer = nil }
        needsDisplay = true
    }
    override func draw(_ dirtyRect: NSRect) {
        let c = NativeColors.current
        let width = bounds.width, height = bounds.height
        guard width > 0 && height > 0 else { return }
        let head = (phase * 0.16).truncatingRemainder(dividingBy: 1.9) - 0.45
        for x in stride(from: 1, to: Int(width), by: 4) {
            let u = Double(x) / Double(width)
            let k = u < 0.5 ? u * 2 : (u - 0.5) * 2
            let color = (u < 0.5 ? c.muted.blended(withFraction: k*k*(3-2*k), of: c.accent) :
                c.accent.blended(withFraction: k*k*(3-2*k), of: c.secondary)) ?? c.accent
            let crest = active ? exp(-pow((u-head)*3.4, 2)) * 0.55 : 0
            for y in stride(from: 1, to: Int(height), by: 4) {
                let v = Double(y) / Double(height)
                let density = min(1, (0.10 + u*0.80) * (0.35 + 0.65*v) + crest)
                guard density > (Double(bayer[((y/4)&7)*8+((x/4)&7)])+0.5)/64 else { continue }
                let feather = min(1, min(v/0.26, (1-v)/0.26)) * min(1, min(u/0.10, (1-u)/0.06))
                color.withAlphaComponent(density * max(0, feather) * (active ? 0.9 : 0.32)).setFill()
                NSRect(x: x, y: y, width: 3, height: 3).fill()
            }
        }
    }
    deinit { timer?.invalidate() }
}

final class NativeCheckboxCell: NSButtonCell {
    override func hitTest(for event: NSEvent, in cellFrame: NSRect, of controlView: NSView) -> NSCell.HitResult {
        let point = controlView.convert(event.locationInWindow, from: nil)
        return cellFrame.contains(point) ? [.contentArea, .trackableArea] : []
    }
}

final class NativeButton: NSButton {
    weak var owner: AppDelegate?
    var key = ""
    var hover = false
    var hoverArea: NSTrackingArea?
    override var isFlipped: Bool { true }
    override var acceptsFirstResponder: Bool { isEnabled }
    override func becomeFirstResponder() -> Bool { needsDisplay = true; return super.becomeFirstResponder() }
    override func resignFirstResponder() -> Bool { needsDisplay = true; return super.resignFirstResponder() }
    override func updateTrackingAreas() {
        super.updateTrackingAreas()
        if let hoverArea { removeTrackingArea(hoverArea) }
        let area = NSTrackingArea(rect: .zero, options: [.mouseEnteredAndExited, .activeInKeyWindow, .inVisibleRect], owner: self, userInfo: nil)
        addTrackingArea(area)
        hoverArea = area
    }
    func setHover(_ value: Bool) {
        hover = value; needsDisplay = true
        if key.hasSuffix("Launch") {
            let animation = CABasicAnimation(keyPath: "shadowOpacity")
            animation.fromValue = layer?.presentation()?.shadowOpacity ?? layer?.shadowOpacity ?? 0
            animation.toValue = value && isEnabled ? 0.16 : 0
            animation.duration = 0.2
            layer?.add(animation, forKey: "hover")
            layer?.shadowOpacity = value && isEnabled ? 0.16 : 0
        }
    }
    override func mouseEntered(with event: NSEvent) { setHover(true) }
    override func mouseExited(with event: NSEvent) { setHover(false) }
    override func resetCursorRects() {
        super.resetCursorRects()
        if key == "quit" || key.hasSuffix("Launch") { addCursorRect(bounds, cursor: isEnabled ? .pointingHand : .arrow) }
    }
    override func draw(_ dirtyRect: NSRect) {
        let c = NativeColors.current
        let fg = isEnabled ? c.text : c.muted
        let font = NSFont.systemFont(ofSize: 14, weight: .semibold)
        switch key {
        case "claude", "codex", "grok":
            rounded(bounds, radius: 12, fill: c.panel, border: c.border)
            nativeText(title, in: NSRect(x: 62, y: 14, width: 180, height: 18), font: .systemFont(ofSize: 12), color: c.muted)
            let on = state == .on
            rounded(NSRect(x: 62, y: 41, width: 8, height: 8), radius: 4, fill: on ? c.accent : c.muted, border: on ? c.accent : c.muted)
            nativeText(on ? "Active" : "Paused", in: NSRect(x: 78, y: 35, width: 120, height: 20),
                       font: .systemFont(ofSize: 13, weight: .medium), color: fg)
            rounded(NSRect(x: 273, y: 21, width: 44, height: 24), radius: 12, fill: on ? c.on : c.track, border: c.border)
            rounded(NSRect(x: on ? 295 : 275, y: 24, width: 18, height: 18), radius: 9, fill: .white, border: .white)
        case "claudeLaunch", "codexLaunch", "grokLaunch":
            rounded(bounds, radius: 8, fill: c.tile, border: hover && isEnabled ? c.accent : c.border)
            let name = String(key.dropLast(6))
            let size: CGFloat = name == "codex" ? 24 : 20
            owner?.drawArtwork(name, in: NSRect(x: (32-size)/2, y: (32-size)/2, width: size, height: size),
                               tint: name == "claude" ? NativeColors.rgb(0xd97757) : name == "grok" ? c.text : nil)
        case "startup", "tray":
            rounded(bounds, radius: 12, fill: c.panel, border: c.border)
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
        case "tokenView", "browser", "project", "quit":
            nativeText(title, in: NSRect(x: 0, y: 4, width: bounds.width, height: bounds.height - 4),
                       font: .systemFont(ofSize: key == "project" ? 10 : 12),
                       color: key == "project" ? c.muted : key == "quit" ? c.danger : c.accent,
                       alignment: key == "project" ? .right : .center)
        default:
            let connection = key == "disconnect"
            let primary = key == "done"
            let statusColor = c.danger
            let textColor = connection ? statusColor : fg
            let fill = primary ? c.on : hover || isHighlighted ? c.hover : key == "disconnect" ? c.panel : c.button
            rounded(bounds, radius: min(10, bounds.height / 3), fill: fill,
                    border: primary ? (hover || isHighlighted ? c.accent : c.on) :
                        hover || isHighlighted ? (connection ? statusColor : c.accent) : c.border)
            if key == "settings" || key == "theme" {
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
                nativeText(title, in: NSRect(x: 48, y: 12, width: bounds.width - 60, height: 22), font: font, color: textColor)
            } else {
                nativeText(title, in: NSRect(x: 2, y: bounds.height / 2 - 8, width: bounds.width - 4, height: 22),
                           font: key == "disconnect" || key == "copy" ? .systemFont(ofSize: 12) : font,
                           color: primary && isEnabled ? .white : textColor, alignment: .center)
            }
        }
        if window?.firstResponder === self {
            let ring = NSBezierPath(roundedRect: bounds.insetBy(dx: 2, dy: 2), xRadius: 8, yRadius: 8)
            ring.lineWidth = 2
            c.accent.setStroke()
            ring.stroke()
        }
    }
}

class AppDelegate: NSObject, NSApplicationDelegate, NSWindowDelegate, NSTextFieldDelegate {
    var window: NSWindow!
    var serverProcess: Process?
    var serverInput: Pipe?
    var statusItem: NSStatusItem?
    var closeToTray = true
    var desktopTimer: Timer?
    var dither = DitherView(frame: NSRect(x: 32, y: 457, width: 336, height: 64))
    var controls: [String: NSView] = [:]
    var groups: [String: [NSView]] = [:]
    var currentView = "idle"
    var status: [String: Any] = [:]
    var settings: [String: Any] = ["startAtLogin": false, "closeToTray": true]
    var controlToken = UUID().uuidString + UUID().uuidString
    var deviceCode = ""
    var verificationURL = ""
    var pollInterval: TimeInterval = 5
    var nextPoll = Date.distantFuture
    var expires = Date.distantFuture
    var busy = false
    var tokenInvalid = false
    var refreshing = false
    var stateRevision: UInt64 = 0
    var terminating = false
    var startupHandled = false
    var notice = ""
    var noticeRevision = UUID()
    var artwork: [String: NSImage] = [:]
    var launchMessages: [String: String] = [:]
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
        startServer()
        desktopTimer = Timer.scheduledTimer(withTimeInterval: 2, repeats: true) { [weak self] _ in
            self?.refresh()
            self?.pollDevice()
        }
        refresh()
    }

    func setUpMainMenu() {
        let main = NSMenu()
        let appItem = NSMenuItem()
        main.addItem(appItem)
        let appMenu = NSMenu()
        appMenu.addItem(withTitle: "About Kobashi", action: #selector(NSApplication.orderFrontStandardAboutPanel(_:)), keyEquivalent: "")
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
        statusItem = NSStatusBar.system.statusItem(withLength: NSStatusItem.variableLength)
        statusItem?.button?.title = "K"
        statusItem?.button?.toolTip = "Kobashi"
        statusItem?.button?.setAccessibilityLabel("Kobashi")
        let menu = NSMenu()
        let show = menu.addItem(withTitle: "Show Kobashi", action: #selector(showWindow), keyEquivalent: "")
        show.target = self
        menu.addItem(NSMenuItem.separator())
        menu.addItem(withTitle: "Quit Kobashi", action: #selector(NSApplication.terminate(_:)), keyEquivalent: "")
        statusItem?.menu = menu
    }

    func add(_ view: NSView, key: String, group: String, y: CGFloat, height: CGFloat = 34,
             x: CGFloat = 32, width: CGFloat = 336) {
        view.frame = NSRect(x: x, y: y, width: width, height: height)
        window.contentView?.addSubview(view)
        controls[key] = view
        groups[group, default: []].append(view)
    }

    func label(_ text: String, key: String, group: String, y: CGFloat, height: CGFloat = 34,
               x: CGFloat = 32, width: CGFloat = 336, size: CGFloat = 14) {
        let field = NSTextField(wrappingLabelWithString: text)
        field.font = .systemFont(ofSize: size)
        field.isSelectable = true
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
        if key.hasSuffix("Launch") {
            button.wantsLayer = true
            button.layer?.shadowColor = NativeColors.rgb(0x58a6ff).cgColor
            button.layer?.shadowOffset = .zero
            button.layer?.shadowRadius = 10
            button.layer?.shadowOpacity = 0
        }
        add(button, key: key, group: group, y: y, height: height, x: x, width: width)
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
        for name in ["github", "claude", "codex", "grok"] {
            guard let url = Bundle.main.url(forResource: name, withExtension: "png"),
                  let image = NSImage(contentsOf: url) else {
                showError("The app is missing its \(name) artwork.")
                return false
            }
            artwork[name] = image
        }
        window = NSWindow(contentRect: NSRect(x: 0, y: 0, width: 400, height: 576),
                          styleMask: [.titled, .closable, .miniaturizable],
                          backing: .buffered, defer: false)
        window.title = "Kobashi"
        window.delegate = self
        window.isReleasedWhenClosed = false
        let content = FlippedView(frame: NSRect(x: 0, y: 0, width: 400, height: 576))
        content.owner = self
        window.contentView = content
        window.center()
        let title = GradientField(labelWithString: "Kobashi")
        title.font = .systemFont(ofSize: 20, weight: .bold)
        add(title, key: "title", group: "all", y: 25, height: 27, x: 62, width: 136)
        button("Toggle light/dark mode", key: "theme", group: "all", y: 24, action: #selector(toggleTheme), x: 336, width: 32, height: 32)
        label("Route Claude Code, Codex and Grok Build\nthrough your GitHub Copilot subscription", key: "subtitle", group: "all", y: 64, height: 36, size: 14)
        button("Connect with GitHub", key: "connect", group: "sign-in", y: 260, action: #selector(connect), x: 80, width: 240, height: 42)
        let hint = "Have an access token?"
        let link = "Paste it instead"
        let hintFont = NSFont.systemFont(ofSize: 12)
        let hintWidth = ceil((hint as NSString).size(withAttributes: [.font: hintFont]).width) + 8
        let linkWidth = ceil((link as NSString).size(withAttributes: [.font: hintFont]).width) + 8
        let hintX = (400 - hintWidth - 6 - linkWidth) / 2
        label(hint, key: "tokenTeaser", group: "idle", y: 319, height: 24, x: hintX, width: hintWidth, size: 12)
        button(link, key: "tokenView", group: "idle", y: 315, action: #selector(tokenView),
               x: hintX + hintWidth + 6, width: linkWidth, height: 24)
        label("Access token", key: "tokenLabel", group: "token", y: 253, height: 12, x: 60, width: 280, size: 11)
        let token = NSSecureTextField()
        token.placeholderString = "Paste your access token"
        token.setAccessibilityLabel("Access token")
        token.isBordered = false
        token.drawsBackground = false
        token.focusRingType = .none
        token.font = .monospacedSystemFont(ofSize: 13, weight: .regular)
        token.delegate = self
        add(token, key: "token", group: "token", y: 274, height: 22, x: 73, width: 254)
        button("Connect", key: "login", group: "token", y: 314, action: #selector(login), x: 60, width: 280, height: 40)
        label("Enter this code at GitHub", key: "deviceLabel", group: "device", y: 203, height: 20, x: 53, width: 294, size: 12)
        (controls["deviceLabel"] as? NSTextField)?.alignment = .center
        button("https://github.com/login/device", key: "browser", group: "device", y: 230, action: #selector(openGitHub), x: 70, width: 260, height: 24)
        let code = GradientField(labelWithString: "")
        code.font = .monospacedSystemFont(ofSize: 32, weight: .bold)
        code.centered = true
        add(code, key: "code", group: "device", y: 262, height: 42, x: 53, width: 294)
        button("Copy", key: "copy", group: "device", y: 309, action: #selector(copyCode), x: 166, width: 68, height: 24)
        label("", key: "account", group: "connected", y: 135, height: 22, x: 77, width: 140, size: 13)
        button("Disconnect", key: "disconnect", group: "connected", y: 130, action: #selector(disconnect), x: 255, width: 94, height: 28)
        label("AI credits this cycle", key: "usageLabel", group: "connected", y: 171, height: 16, x: 50, width: 170, size: 11)
        label("", key: "usageValue", group: "connected", y: 171, height: 16, x: 220, width: 129, size: 11)
        (controls["usageValue"] as? NSTextField)?.alignment = .right
        checkbox("Claude Bridge", key: "claude", group: "connected", y: 215, height: 66, action: #selector(toggleClaude))
        checkbox("Codex Bridge", key: "codex", group: "connected", y: 293, height: 66, action: #selector(toggleCodex))
        checkbox("Grok Bridge", key: "grok", group: "connected", y: 371, height: 66, action: #selector(toggleGrok))
        for (name, y, action) in [("claude", CGFloat(232), #selector(openClaude)), ("codex", CGFloat(310), #selector(openCodex)), ("grok", CGFloat(388), #selector(openGrok))] {
            button("Open \(name.capitalized)", key: name + "Launch", group: "connected", y: y, action: action, x: 50, width: 32, height: 32)
        }
        label("Settings", key: "settingsTitle", group: "settings", y: 70, height: 32, width: 260, size: 18)
        (controls["settingsTitle"] as? NSTextField)?.font = .systemFont(ofSize: 18, weight: .bold)
        checkbox("Start at login", key: "startup", group: "settings", y: 118, height: 88, action: #selector(saveStartup))
        label("Start Kobashi when you sign in to your computer.", key: "startupHelp", group: "settings", y: 156, height: 34, x: 48, width: 268, size: 12)
        checkbox("Close to system tray", key: "tray", group: "settings", y: 218, height: 88, action: #selector(saveTray))
        label("Keep bridges running when the window is closed.", key: "trayHelp", group: "settings", y: 256, height: 34, x: 48, width: 268, size: 12)
        label("", key: "notice", group: "all", y: 373, height: 42, size: 12)
        button("Done", key: "done", group: "settings", y: 372, action: #selector(done), width: 336, height: 38)
        (controls["done"] as? NSButton)?.keyEquivalent = "\u{1b}"
        button("Quit Kobashi", key: "quit", group: "settings", y: 418, action: #selector(NSApplication.terminate(_:)), x: 144, width: 112, height: 24)
        (controls["quit"] as? NSButton)?.target = NSApp
        button("Version", key: "project", group: "all", y: 542, action: #selector(openProject), x: 200, width: 168, height: 24)
        window.contentView?.addSubview(dither)
        NSWorkspace.shared.notificationCenter.addObserver(self, selector: #selector(syncAnimation), name: NSWorkspace.accessibilityDisplayOptionsDidChangeNotification, object: nil)
        render()
        window.makeKeyAndOrderFront(nil)
        NSApp.activate(ignoringOtherApps: true)
        window.makeFirstResponder(controls["connect"])
        dither.sync()
        return true
    }

    func startServer() {
        guard let resources = Bundle.main.resourceURL else { showError("The app bundle has no resources."); return }
        #if arch(arm64)
        let binary = "kobashi-arm64"
        #else
        let binary = "kobashi-x64"
        #endif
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
                guard let self else { return }
                if self.terminating {
                    if process.terminationStatus != 0 { self.showError("The native bridge exited with status \(process.terminationStatus).") }
                    NSApp.reply(toApplicationShouldTerminate: true)
                } else {
                    self.notice = "The native bridge stopped (status \(process.terminationStatus)). See ~/.kobashi/kobashi.log."
                    self.render()
                    self.showWindow()
                }
            }
        }
        do { try process.run(); serverProcess = process }
        catch { notice = "Failed to start native bridge: \(error.localizedDescription)"; render(); showError(notice) }
    }

    func request(_ path: String, body: [String: Any]? = nil,
                 completion: @escaping ([String: Any]?, String?) -> Void) {
        guard serverProcess?.isRunning == true else { completion(nil, "The native bridge is not running."); return }
        guard let url = URL(string: "http://127.0.0.1:\(UI_PORT)\(path)") else { completion(nil, "Invalid local URL."); return }
        var request = URLRequest(url: url)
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
                    let names = ["/api/claude/open":"Claude","/api/codex/open":"Codex","/api/grok/open":"Grok"]
                    if let name=names[path] {message=(self.launchMessages[code] ?? self.launchMessages["launch_failed"] ?? "Could not open {app}.").replacingOccurrences(of:"{app}",with:name)} else {message=code}
                }
            }
            let finalResult = message == nil ? result : nil
            let finalMessage = message
            DispatchQueue.main.async { completion(finalResult, finalMessage) }
        }.resume()
    }

    func refresh() {
        guard !refreshing, !terminating, !busy else { return }
        refreshing = true
        let revision = stateRevision
        request("/api/status") { [weak self] value, error in
            guard let self else { return }
            guard revision == self.stateRevision else { self.refreshing = false; return }
            if let value {
                self.status = value
                if !self.startupHandled, !self.busy { self.notice = "" }
                if self.currentView != "settings", value["connected"] as? Bool == true { self.currentView = "connected" }
                if self.currentView == "connected", value["connected"] as? Bool != true { self.currentView = "idle" }
            } else if let error { self.notice = error }
            self.request("/api/settings") { [weak self] value, error in
                guard let self else { return }
                self.refreshing = false
                guard revision == self.stateRevision else { return }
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
                } else if let error { self.notice = error }
                self.render()
            }
        }
    }

    func action(_ path: String, _ body: [String: Any] = [:]) {
        guard !busy, !terminating else { return }
        busy = true
        stateRevision &+= 1
        noticeRevision = UUID()
        let revision = noticeRevision
        actionFocus = window.firstResponder
        if let field = controls.values.first(where: {
            ($0 as? NSTextField)?.currentEditor() === window.firstResponder
        }) { actionFocus = field }
        notice = "Working..."
        if let name=["/api/claude/open":"Claude","/api/codex/open":"Codex","/api/grok/open":"Grok"][path] {notice="Opening \(name)…"}
        render()
        request(path, body: body) { [weak self] value, error in
            guard let self else { return }
            self.busy = false
            self.notice = error ?? ""
            if path=="/api/token-login", error != nil {self.tokenInvalid=true;self.actionFocus=self.controls["token"]}
            if let value, error == nil {
                switch path {
                case "/api/start":
                    if let code = value["user_code"] as? String, let device = value["device_code"] as? String {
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
                        self.deviceCode = ""
                        (self.controls["token"] as? NSSecureTextField)?.stringValue = ""
                        self.currentView = "connected"
                        self.actionFocus = self.controls["claude"]
                        self.refresh()
                    } else if value["pending"] as? Bool == true {
                        let reason = value["error"] as? String ?? ""
                        if reason == "slow_down" { self.pollInterval += 5 }
                        else if reason != "authorization_pending", !reason.isEmpty {
                            self.deviceCode = ""
                            self.notice = "GitHub authorization: \(reason)"
                        }
                        self.nextPoll = Date().addingTimeInterval(self.pollInterval)
                    } else {
                        self.notice = ["invalid_token": "That token isn't valid. Check you copied the whole thing.",
                                       "no_copilot": "This token works, but the account has no Copilot access. Check the subscription.",
                                       "network": "Couldn't reach GitHub. Check your connection and try again."][value["reason"] as? String ?? ""] ?? "GitHub couldn't verify this token right now. Try again in a moment."
                        if path=="/api/token-login" {self.tokenInvalid=true;self.actionFocus=self.controls["token"]}
                    }
                case "/api/settings":
                    self.settings = value
                    self.closeToTray = value["closeToTray"] as? Bool ?? self.closeToTray
                    self.notice = "Settings saved."
                case "/api/toggle-codex", "/api/toggle-claude", "/api/toggle-grok":
                    for field in ["codexEnabled", "claudeEnabled", "grokEnabled"] {
                        if let enabled = value[field] as? Bool { self.status[field] = enabled }
                    }
                case "/api/codex/open", "/api/claude/open", "/api/grok/open":
                    self.notice = (["/api/claude/open":"Claude","/api/codex/open":"Codex","/api/grok/open":"Grok"][path] ?? "App") + (value["state"] as? String == "already_running" ? " is already running." : " opened.")
                    DispatchQueue.main.asyncAfter(deadline:.now()+6) { [weak self] in
                        guard let self, self.noticeRevision==revision else{return}; self.notice="";self.render()
                    }
                case "/api/disconnect":
                    self.currentView = value["next"] as? String == "token" ? "token" : "idle"
                    self.actionFocus = self.controls["connect"]
                    if self.currentView == "token" { self.actionFocus = self.controls["token"] }
                    self.status["connected"] = false
                    self.refresh()
                case "/api/appearance": self.status["appearance"] = value["appearance"]
                default: self.refresh()
                }
            }
            self.render()
            if let focus = self.actionFocus as? NSView, !focus.isHidden {
                self.window.makeFirstResponder(focus)
            }
            if self.tokenInvalid { (self.controls["token"] as? NSSecureTextField)?.selectText(nil) }
            if error != nil { self.refresh() }
        }
    }

    func setLabel(_ key: String, _ value: String) {
        guard let label = controls[key] as? NSTextField else { return }
        if label.stringValue != value {
            label.stringValue = value
            label.toolTip = value
            NSAccessibility.post(element: label, notification: .valueChanged)
        }
    }

    var usageValues: (CGFloat, CGFloat)? {
        guard let usage = status["usage"] as? [String: Any], usage["unlimited"] as? Bool != true,
              let used = usage["creditsUsed"] as? NSNumber, let total = usage["entitlement"] as? NSNumber,
              CFGetTypeID(used) != CFBooleanGetTypeID(), CFGetTypeID(total) != CFBooleanGetTypeID(),
              used.doubleValue.isFinite, total.doubleValue.isFinite, used.doubleValue >= 0, total.doubleValue > 0 else { return nil }
        return (CGFloat(used.doubleValue), CGFloat(total.doubleValue))
    }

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

    func controlTextDidBeginEditing(_ notification: Notification) { window.contentView?.needsDisplay = true }
    func controlTextDidEndEditing(_ notification: Notification) { window.contentView?.needsDisplay = true }

    func render() {
        let appearance = status["appearance"] as? String ?? "system"
        NSApp.appearance = appearance == "dark" ? NSAppearance(named: .darkAqua) : appearance == "light" ? NSAppearance(named: .aqua) : nil
        let colors = NativeColors.current
        controls["connect"]?.frame.origin.y = currentView == "token" ? 210 : 260
        let noticeFrame: NSRect
        switch currentView {
        case "connected": noticeFrame = NSRect(x: 32, y: 64, width: 336, height: 38)
        case "settings": noticeFrame = NSRect(x: 32, y: 320, width: 336, height: 36)
        case "token": noticeFrame = NSRect(x: 32, y: 364, width: 336, height: 62)
        case "device": noticeFrame = NSRect(x: 32, y: 378, width: 336, height: 48)
        default: noticeFrame = NSRect(x: 32, y: 334, width: 336, height: 70)
        }
        controls["notice"]?.frame = noticeFrame
        for (group, views) in groups {
            let visible = group == "all" || group == currentView ||
                (group == "sign-in" && ["idle", "token"].contains(currentView))
            for view in views {
                view.isHidden = !visible
                if let button = view as? NSButton, view !== controls["quit"], view !== controls["done"] { button.isEnabled = !busy }
                if let field = view as? NSTextField { field.textColor = colors.muted }
                view.needsDisplay = true
            }
        }
        let token = controls["token"] as? NSSecureTextField
        token?.isEnabled = !busy
        token?.textColor = colors.text
        (controls["login"] as? NSButton)?.isEnabled = !busy && !(token?.stringValue.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty ?? true)
        (controls["login"] as? NSButton)?.title = busy && currentView=="token" ? "Verifying…" : "Connect"
        for (key, field) in [("codex", "codexEnabled"), ("claude", "claudeEnabled"), ("grok", "grokEnabled")] {
            (controls[key] as? NSButton)?.state = status[field] as? Bool == true ? .on : .off
        }
        for (name, supported) in [("codex", "desktopLaunchSupported"), ("claude", "claudeDesktopLaunchSupported"), ("grok", "grokDesktopLaunchSupported")] {
            let button = controls[name + "Launch"] as? NativeButton
            button?.isEnabled = !busy && status["connected"] as? Bool == true && status[supported] as? Bool == true &&
                (name != "grok" || status["grokEnabled"] as? Bool == true)
            if button?.isEnabled != true { button?.setHover(false) }
        }
        for (key, field) in [("startup", "startAtLogin"), ("tray", "closeToTray")] {
            (controls[key] as? NSButton)?.state = settings[field] as? Bool == true ? .on : .off
        }
        setLabel("account", "@\(status["username"] as? String ?? "")")
        (controls["account"] as? NSTextField)?.textColor = colors.accent
        (controls["settingsTitle"] as? NSTextField)?.textColor = colors.text
        for key in ["usageLabel", "usageValue"] { controls[key]?.isHidden = currentView != "connected" || usageValues == nil }
        if let (used, total) = usageValues {
            let formatter = NumberFormatter()
            formatter.numberStyle = .decimal
            formatter.locale = Locale(identifier: "en_US")
            formatter.maximumFractionDigits = 3
            let usedText = formatter.string(from: NSNumber(value: Double(used))) ?? "\(used)"
            let totalText = formatter.string(from: NSNumber(value: Double(total))) ?? "\(total)"
            setLabel("usageValue", "\(usedText) / \(totalText)")
        }
        var message = notice
        if message.isEmpty { message = status["error"] as? String ?? "" }
        if message.isEmpty, currentView == "settings" { message = settings["error"] as? String ?? "" }
        if message.isEmpty, currentView == "settings" { message = "Changes are saved automatically." }
        if message.isEmpty, currentView == "device" { message = "Waiting for authorization..." }
        setLabel("notice", message)
        controls["subtitle"]?.isHidden = currentView == "settings" || (currentView == "connected" && !message.isEmpty)
        if !message.isEmpty, !["Working...", "Settings saved.", "Code copied."].contains(message),
           !message.hasPrefix("Opening "), !message.hasSuffix(" opened."), !message.hasSuffix(" is already running."),
           currentView != "device", !terminating, message != "Changes are saved automatically." {
            (controls["notice"] as? NSTextField)?.textColor = colors.danger
        }
        let version = status["version"] as? String ?? Bundle.main.infoDictionary?["KobashiVersion"] as? String ?? Bundle.main.infoDictionary?["CFBundleShortVersionString"] as? String ?? ""
        (controls["project"] as? NSButton)?.title = "xjin6 · v\(version)"
        window.defaultButtonCell = (controls[currentView == "token" ? "login" : "connect"] as? NSButton)?.cell as? NSButtonCell
        if !["idle", "token"].contains(currentView) { window.defaultButtonCell = nil }
        window.contentView?.needsDisplay = true
        dither.active = ["codexEnabled", "claudeEnabled", "grokEnabled"].contains { status[$0] as? Bool == true }
        dither.isHidden = currentView == "settings"
        dither.sync()
    }

    func pollDevice() {
        guard !deviceCode.isEmpty, !busy, Date() >= nextPoll else { return }
        if Date() >= expires { deviceCode = ""; notice = "GitHub authorization expired. Connect again."; render(); return }
        action("/api/poll", ["device_code": deviceCode])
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
    @objc func openClaude() { action("/api/claude/open") }
    @objc func openCodex() { action("/api/codex/open") }
    @objc func openGrok() { action("/api/grok/open") }
    @objc func disconnect() { action("/api/disconnect") }
    @objc func settingsView() { currentView = "settings"; notice = ""; render(); window.makeFirstResponder(controls["startup"]) }
    @objc func saveStartup() { action("/api/settings", ["startAtLogin": (controls["startup"] as? NSButton)?.state == .on]) }
    @objc func saveTray() { action("/api/settings", ["closeToTray": (controls["tray"] as? NSButton)?.state == .on]) }
    @objc func done() { deviceCode = ""; currentView = status["connected"] as? Bool == true ? "connected" : "idle"; notice = ""; render(); window.makeFirstResponder(controls["settings"]) }
    @objc func copyCode() {
        NSPasteboard.general.clearContents()
        if !NSPasteboard.general.setString((controls["code"] as? NSTextField)?.stringValue ?? "", forType: .string) { notice = "Could not write clipboard." }
        else { notice = "Code copied." }
        render()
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
        action("/api/appearance", ["appearance": dark ? "light" : "dark"])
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
        dither.sync()
        return false
    }
    @objc func syncAnimation() { dither.sync() }
    func windowDidChangeOcclusionState(_ notification: Notification) { dither.sync() }
    func windowDidMiniaturize(_ notification: Notification) { dither.sync() }
    func windowDidDeminiaturize(_ notification: Notification) { dither.sync() }
    func applicationDidHide(_ notification: Notification) { dither.sync() }
    func applicationDidUnhide(_ notification: Notification) { dither.sync() }
    func applicationShouldHandleReopen(_ sender: NSApplication, hasVisibleWindows flag: Bool) -> Bool { showWindow(); return true }
    func applicationShouldTerminateAfterLastWindowClosed(_ sender: NSApplication) -> Bool { !closeToTray }
    func applicationShouldTerminate(_ sender: NSApplication) -> NSApplication.TerminateReply {
        guard serverProcess?.isRunning == true else { return .terminateNow }
        if terminating { return .terminateLater }
        terminating = true
        desktopTimer?.invalidate()
        dither.timer?.invalidate(); dither.timer = nil
        notice = "Restoring client configurations..."
        render()
        // EOF requests graceful cleanup from our own native child; never force-kill it.
        serverInput?.fileHandleForWriting.closeFile()
        return .terminateLater
    }
    func applicationWillTerminate(_ notification: Notification) {
        desktopTimer?.invalidate()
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
