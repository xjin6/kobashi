func check(_ condition: @autoclosure () -> Bool, _ message: String) {
    guard condition() else {
        fputs("FAIL: \(message)\n", stderr)
        exit(1)
    }
    print("PASS: \(message)")
}

let application = NSApplication.shared
application.setActivationPolicy(.regular)
final class IsolatedDelegate: AppDelegate {
    var requests: [String] = []
    var artworkDraws: [String] = []
    var artworkRects: [String: NSRect] = [:]
    override func request(_ path: String, body: [String: Any]? = nil, completion: @escaping ([String: Any]?, String?) -> Void) {
        requests.append(path)
        if path.hasPrefix("/api/toggle-") {
            let name = String(path.dropFirst("/api/toggle-".count))
            completion([name + "Enabled": !(status[name + "Enabled"] as? Bool ?? false)], nil)
        } else { completion(["ok": true], nil) }
    }
    override func refresh() {}
    override func drawArtwork(_ key: String, in rect: NSRect, tint: NSColor? = nil) {
        artworkDraws.append(key)
        artworkRects[key] = rect
        super.drawArtwork(key, in: rect, tint: tint)
    }
}
let subject = IsolatedDelegate()
subject.setUpMainMenu()
let aboutItem = NSApp.mainMenu?.items.first?.submenu?.item(withTitle: "About Kobashi")
check(aboutItem?.target === subject && aboutItem?.action == #selector(AppDelegate.showAbout),
      "The About menu opens the version-aware standard panel")
let sampleBundle = ["KobashiVersion":"3.0.0-beta.3","CFBundleShortVersionString":"3.0.0","CFBundleVersion":"3.0.0","KobashiBuildDate":"2026-12-09"]
let startingAbout = subject.aboutPanelOptions(bundleInfo: sampleBundle)
check(startingAbout[.applicationVersion] as? String == "3.0.0-beta.3" &&
      startingAbout[.version] as? String == "" &&
      (startingAbout[.credits] as? NSAttributedString)?.string == "xjin6 · 2026-12-09",
      "About shows the full release version and developer outside the main window")
subject.status["version"] = "3.0.0-beta.3"
check((subject.aboutPanelOptions(bundleInfo: sampleBundle)[.credits] as? NSAttributedString)?.string == "xjin6 · 2026-12-09",
      "About omits a duplicate matching core version")
subject.status["version"] = "2.4.3"
let mismatchAbout = subject.aboutPanelOptions(bundleInfo: sampleBundle)
check(mismatchAbout[.applicationVersion] as? String == "3.0.0-beta.3" &&
      (mismatchAbout[.credits] as? NSAttributedString)?.string == "xjin6 · 2026-12-09 · Core 2.4.3",
      "About identifies a different running core separately")
subject.status.removeValue(forKey: "version")
let service = Process()
service.executableURL = URL(fileURLWithPath: "/bin/cat")
let serviceInput = Pipe()
service.standardInput = serviceInput
service.standardOutput = FileHandle.nullDevice
try service.run()
subject.serverProcess = service
subject.serverInput = serviceInput
defer {
    serviceInput.fileHandleForWriting.closeFile()
    service.waitUntilExit()
}
subject.setUpStatusItem()
check(subject.createWindow(), "The native window loads its existing brand artwork")
check(subject.materialView.material == .underWindowBackground &&
      subject.materialView.blendingMode == .behindWindow,
      "The native window uses a behind-window under-background material")
subject.forcedReduceTransparency=false;subject.forcedIncreaseContrast=false;subject.syncMaterial()
check(subject.materialIsActive && !subject.materialView.isHidden && !subject.window.isOpaque,
      "The restrained material keeps only the window background translucent")
subject.forcedReduceTransparency=true;subject.syncMaterial()
check(!subject.materialIsActive && subject.materialView.isHidden && subject.window.isOpaque,
      "Reduce Transparency restores the fully opaque fallback")
subject.forcedReduceTransparency=false;subject.forcedIncreaseContrast=true;subject.syncMaterial()
check(!subject.materialIsActive && subject.materialView.isHidden && subject.window.isOpaque,
      "Increase Contrast also restores the fully opaque fallback")
subject.forcedIncreaseContrast=false;subject.syncMaterial()
check(subject.currentView=="starting" && subject.controls["connect"]?.isHidden==true && subject.notice.isEmpty,
      "The first frame is neutral loading, never a guessed signed-out screen")
subject.startupState = .ready
subject.currentView="idle"
subject.render()
check(subject.window.contentView?.bounds.size == NSSize(width:400,height:456),
      "The compact window has a fixed 400 by 456 content area")
check(!subject.window.styleMask.contains(.resizable), "The window cannot be resized")
check(subject.statusItem?.button?.title.isEmpty == true &&
      subject.statusItem?.button?.image?.isTemplate == true,
      "The menu bar uses the adaptive Kobashi mark instead of a letter")
check(subject.statusItem?.button?.accessibilityLabel() == "Kobashi",
      "The Kobashi status item keeps its accessible name")
subject.status = ["connected":true,"claudeEnabled":true,"codexEnabled":false,"grokEnabled":true,"antigravityEnabled":false,"workbuddyEnabled":true]
subject.render()
check((subject.controls["claude"] as? NativeButton)?.accessibilityValue() as? String == "Active" &&
      (subject.controls["codex"] as? NativeButton)?.accessibilityValue() as? String == "Paused" &&
      (subject.controls["claudeLaunch"] as? NativeButton)?.accessibilityHelp()?.contains("Active") == true &&
      (subject.controls["codexLaunch"] as? NativeButton)?.accessibilityHelp()?.contains("Paused") == true,
      "Provider switches and launchers expose accurate Active and Paused values")
check(subject.statusBridgeItems.values.allSatisfy {!$0.isHidden && $0.isEnabled} &&
      subject.statusBridgeItems["claudeEnabled"]?.title == "Claude" &&
      subject.statusBridgeItems["codexEnabled"]?.title == "Codex" &&
      subject.statusBridgeItems["grokEnabled"]?.title == "Grok" &&
      subject.statusBridgeItems["antigravityEnabled"]?.title == "Antigravity" &&
      subject.statusBridgeItems["workbuddyEnabled"]?.title == "WorkBuddy",
      "The status menu always lists the five actionable providers without a Bridge suffix")
check(subject.statusBridgeItems["claudeEnabled"]?.image != nil &&
      subject.statusBridgeItems["codexEnabled"]?.image != nil &&
      subject.statusBridgeItems["grokEnabled"]?.image != nil &&
      subject.statusBridgeItems["antigravityEnabled"]?.image != nil &&
      subject.statusBridgeItems["workbuddyEnabled"]?.image != nil,
      "Every bridge status row includes its logo")
check(subject.statusBridgeArtwork.values.allSatisfy {$0.active.isTemplate && $0.inactive.isTemplate},
      "Active and paused bridge logos remain adaptive templates in either menu appearance")
func alphaMass(_ image: NSImage) -> CGFloat {
    guard let data=image.tiffRepresentation,let bitmap=NSBitmapImageRep(data:data) else{return 0}
    var sum:CGFloat=0
    for y in 0..<bitmap.pixelsHigh {for x in 0..<bitmap.pixelsWide {
        sum += bitmap.colorAt(x:x,y:y)?.alphaComponent ?? 0
    }}
    return sum
}
check(subject.statusBridgeArtwork.values.allSatisfy {
          let ratio=alphaMass($0.inactive)/max(alphaMass($0.active),0.001)
          return ratio > 0.45 && ratio < 0.6
      }, "Paused bridge icons use a reduced template mask instead of a fixed dark tint")
let standardMenuFields = ["claudeEnabled", "codexEnabled", "antigravityEnabled", "workbuddyEnabled"]
check(standardMenuFields.allSatisfy { subject.statusBridgeArtwork[$0]?.active.size == NSSize(width:16,height:16) } &&
      subject.statusBridgeArtwork["grokEnabled"]?.active.size == NSSize(width:18,height:18),
      "Grok receives a small optical enlargement while other menu logos remain 16 points")
let activeBounds = subject.statusBridgeArtwork.values.compactMap { images -> (NSSize, NSRect)? in
    guard let bounds=visibleArtworkBounds(images.active) else{return nil}
    return (images.active.size,bounds)
}
check(activeBounds.count == 5 && activeBounds.allSatisfy {
          abs($0.1.midX - $0.0.width/2) <= 1 && abs($0.1.midY - $0.0.height/2) <= 1
      }, "Transparent asset padding is cropped and every menu logo remains optically centered")
if let codex=subject.statusBridgeArtwork["codexEnabled"]?.active,
   let data=codex.tiffRepresentation,let bitmap=NSBitmapImageRep(data:data) {
    let center=bitmap.colorAt(x:bitmap.pixelsWide/2,y:bitmap.pixelsHigh/2)?.alphaComponent ?? 1
    check(center < 0.15 && alphaMass(codex) > 25,
          "The Codex menu template is a hollow outline with visible internal terminal marks")
} else {check(false,"The Codex menu template can be inspected")}
check(subject.statusBridgeItems["claudeEnabled"]?.image?.isTemplate == true &&
      subject.statusBridgeItems["codexEnabled"]?.image?.isTemplate == true &&
      (subject.statusBridgeItems["claudeEnabled"]?.attributedTitle?.attribute(.foregroundColor, at: 0, effectiveRange: nil) as? NSColor)?.isEqual(NSColor.labelColor) == true &&
      (subject.statusBridgeItems["codexEnabled"]?.attributedTitle?.attribute(.foregroundColor, at: 0, effectiveRange: nil) as? NSColor)?.isEqual(NSColor.secondaryLabelColor) == true,
      "Active providers use normal menu color while paused providers stay clickable and gray")
let menuRequestCount = subject.requests.count
if let codex = subject.statusBridgeItems["codexEnabled"], let action = codex.action {
    _ = NSApp.sendAction(action, to: codex.target, from: codex)
}
check(subject.requests.count == menuRequestCount + 1 &&
      subject.requests.last == "/api/toggle-codex" &&
      subject.status["codexEnabled"] as? Bool == true,
      "Clicking a paused provider in the menu activates its existing bridge toggle")
check(subject.statusPlaceholder?.isHidden == true &&
      subject.statusItem?.menu?.items.contains(where: {$0.title=="Show Kobashi"}) == true &&
      subject.statusItem?.menu?.items.contains(where: {$0.title=="Quit Kobashi"}) == true,
      "Active rows keep the Show and Quit actions")
subject.status = ["connected":true,"claudeEnabled":false,"codexEnabled":false,"grokEnabled":false,"antigravityEnabled":false,"workbuddyEnabled":false]
subject.render()
check(subject.statusBridgeItems.values.allSatisfy {!$0.isHidden && $0.isEnabled && $0.image?.isTemplate == true} &&
      subject.statusPlaceholder?.isHidden == true,
      "An all-paused account remains a gray, clickable provider list without a redundant row")
subject.status = ["connected":true,"claudeEnabled":true,"codexEnabled":true,"grokEnabled":true,"antigravityEnabled":true,"workbuddyEnabled":true]
subject.startupState = .failed
subject.backendExited = true
subject.render()
check(subject.statusBridgeItems.values.allSatisfy {!$0.isHidden && !$0.isEnabled} &&
      subject.statusPlaceholder?.title == "Bridge unavailable",
      "An unavailable bridge keeps provider rows visible but disables their actions")
subject.startupState = .ready
subject.backendExited = false
subject.window.performClose(nil)
check(!subject.window.isVisible, "The red close action hides the window")
check(application.activationPolicy() == .regular, "Closing preserves the Dock entry")
check(subject.dither.timer == nil, "Closing suspends the status animation ticker")
check(!subject.applicationShouldTerminateAfterLastWindowClosed(application),
      "Closing the last window does not terminate the application")

let originalWindow = subject.window
let originalContent = subject.window.contentView
let lifecycle: NSApplicationDelegate = subject
_ = lifecycle.applicationShouldHandleReopen?(application, hasVisibleWindows: false)
check(subject.window.isVisible, "Dock reopening restores a closed window")
check(subject.window === originalWindow && subject.window.contentView === originalContent,
      "Dock reopening preserves the same native window and controls")

for _ in 0..<3 {
    subject.window.performClose(nil)
    _ = lifecycle.applicationShouldHandleReopen?(application, hasVisibleWindows: false)
}
check(subject.window === originalWindow && subject.window.contentView === originalContent,
      "Repeated close and reopen does not create new UI instances")
check(subject.serverProcess === service && service.isRunning,
      "The same child process survives closing and reopening")
subject.window.miniaturize(nil)
_ = lifecycle.applicationShouldHandleReopen?(application, hasVisibleWindows: true)
check(!subject.window.isMiniaturized && subject.window.isVisible,
      "Dock reopening restores a minimized window")
application.hide(nil)
_ = lifecycle.applicationShouldHandleReopen?(application, hasVisibleWindows: false)
check(subject.window.isVisible, "Dock reopening orders a hidden app's window front")
check(application.activationPolicy() == .regular, "The application remains Dock-eligible")
subject.setUpMainMenu()
let quitItem = application.mainMenu?.items.first?.submenu?.items.first { $0.keyEquivalent == "q" }
check(quitItem?.action == #selector(NSApplication.terminate(_:)),
      "Cmd-Q still targets application termination")
subject.closeToTray = false
check(subject.windowShouldClose(subject.window),
      "Disabling close to tray allows the native close action")
check(subject.applicationShouldTerminateAfterLastWindowClosed(application),
      "Disabling close to tray terminates after the last window closes")
check(subject.controls["token"] is NSSecureTextField,
      "Token entry uses a native protected text field")
check(subject.controls["startup"] is NSButton &&
      (subject.controls["startup"] as? NSButton)?.action == #selector(AppDelegate.saveStartup),
      "Startup uses a native checkbox")
check((subject.controls["startup"] as? NSButton)?.accessibilityRole() == .checkBox,
      "Custom styling preserves native checkbox accessibility")
check(subject.controls["settings"] == nil, "Migration does not silently expose additional startup settings")
check(subject.controls["subtitle"] == nil,
      "The compact main window no longer reserves a global routing subtitle")
check(NSImage(systemSymbolName: "gearshape", accessibilityDescription: nil) != nil,
      "The standard Settings gear is available")
for (key, title, action) in [
    ("connect", "Connect with GitHub", #selector(AppDelegate.connect)),
    ("login", "Connect", #selector(AppDelegate.login)),
    ("disconnect", "Disconnect", #selector(AppDelegate.disconnect))
] {
    check((subject.controls[key] as? NSButton)?.title == title &&
          (subject.controls[key] as? NSButton)?.action == action &&
          (subject.controls[key] as? NSButton)?.accessibilityLabel() == title &&
          (subject.controls[key] as? NSButton)?.accessibilityRole() == .button,
          "The \(key) status retains its native accessible name and action")
}
check(subject.controls["claude"]?.frame == NSRect(x:32,y:165,width:336,height:52) &&
      subject.controls["codex"]?.frame == NSRect(x:32,y:217,width:336,height:52) &&
      subject.controls["grok"]?.frame == NSRect(x:32,y:269,width:336,height:52) &&
      subject.controls["antigravity"]?.frame == NSRect(x:32,y:321,width:336,height:52) &&
      subject.controls["workbuddy"]?.frame == NSRect(x:32,y:373,width:336,height:52),
      "Five platforms occupy one continuous panel of 52-point rows")
check(subject.controls["workbuddy"]?.frame.maxY == 425 &&
      (subject.window.contentView?.bounds.height ?? 0)-425 == 31,
      "The five-row panel keeps the intended 31-point bottom breathing room")
for name in ["claude","codex","grok","antigravity","workbuddy"] {
    let title=(subject.controls[name] as? NSButton)?.title ?? ""
    check(!title.contains("Bridge") && (subject.controls[name] as? NSButton)?.accessibilityLabel()==title,
          "The \(name) row exposes only its platform name")
}
check(subject.controls["account"]?.frame == NSRect(x:78,y:81.5,width:140,height:16) &&
      subject.controls["disconnect"]?.frame == NSRect(x:252.375,y:75,width:96.625,height:29),
      "The account card remains 336 by 93 directly below the title")
check(subject.controls["startup"]?.frame == NSRect(x:32,y:100,width:336,height:88) &&
      subject.controls["tray"]?.frame == NSRect(x:32,y:200,width:336,height:88),
      "Settings uses consistently padded cards")
check(subject.controls["done"]?.frame == NSRect(x:32,y:326,width:336,height:38) &&
      subject.controls["quit"]?.frame == NSRect(x:144,y:372,width:112,height:24),
      "Quit is a centered text action beneath the full-width Done button")
check((subject.controls["done"] as? NSButton)?.title == "Done" &&
      (subject.controls["done"] as? NSButton)?.action == #selector(AppDelegate.done),
      "Done retains native button semantics")
for connected in [false, true] {
    subject.status["connected"] = connected
    subject.currentView = "settings"
    subject.done()
    check(subject.currentView == (connected ? "connected" : "idle"),
          "Done returns to the appropriate main screen")
}
if let hint = subject.controls["tokenTeaser"] as? NativeLabel,
   let link = subject.controls["tokenView"] as? NSButton {
    let font = NSFont.systemFont(ofSize: 12)
    check(hint.frame.width >= (hint.stringValue as NSString).size(withAttributes: [.font: font]).width &&
          link.frame.width >= (link.title as NSString).size(withAttributes: [.font: font]).width,
          "The token hint and link fit their native font metrics")
    check(hint.frame.minX >= 32 && hint.frame.maxX <= link.frame.minX && link.frame.maxX <= 368,
          "The single-line token prompt stays separated within the content padding")
} else {
    check(false, "The token prompt retains native label and button controls")
}
subject.tokenView()
check(subject.controls["connect"]?.isHidden == false && subject.controls["token"]?.isHidden == false,
      "Token entry expands within the original sign-in screen")
check((subject.controls["login"] as? NSButton)?.isEnabled == false,
      "Connect remains disabled for an empty token")
subject.currentView = "connected"
subject.status = ["username": "example", "claudeEnabled": true, "codexEnabled": false]
subject.render()
check(subject.controls["usageLabel"]?.isHidden == true && subject.controls["usageValue"]?.isHidden == true,
      "Unavailable usage is hidden rather than displaying zero credits")
for appearance in ["light", "dark"] {
    subject.status["appearance"] = appearance
    subject.render()
    check(subject.window.contentView?.bounds.size == NSSize(width:400,height:456),
          "The \(appearance) appearance keeps the original fixed dimensions")
}
subject.status["username"] = "xjin6"
subject.status["version"] = "2.1.6"
subject.render()
check(subject.controls["project"] == nil,
      "Project attribution, version and release date no longer occupy the main window")
check((subject.controls["account"] as? NativeLabel)?.stringValue == "@xjin6",
      "Removing author attribution preserves the signed-in username")

subject.status = ["connected": true, "username": "example", "version": "3.1.0", "claudeEnabled": true,
                  "codexEnabled": true, "grokEnabled": true, "antigravityEnabled": true, "workbuddyEnabled": true, "desktopLaunchSupported": true,
                  "claudeDesktopLaunchSupported": true, "grokDesktopLaunchSupported": true, "antigravityDesktopLaunchSupported": true,
                  "workbuddyDesktopLaunchSupported": true]
subject.render()
func launcherPixels(_ button: NativeButton) -> Data? {
    button.needsDisplay = true
    guard let bitmap = button.bitmapImageRepForCachingDisplay(in: button.bounds) else { return nil }
    button.cacheDisplay(in: button.bounds, to: bitmap)
    return bitmap.representation(using: .png, properties: [:])
}
if let antigravity = subject.controls["antigravityLaunch"] as? NativeButton {
    check(antigravity.launcherArtworkName == "antigravity",
          "Antigravity is classified by the shared launcher artwork convention")
    subject.artworkDraws = []
    let titledPixels = launcherPixels(antigravity)
    check(subject.artworkDraws.contains("antigravity") && titledPixels != nil,
          "The Antigravity launcher draws its bundled artwork")
    let originalTitle = antigravity.title
    antigravity.title = ""
    subject.artworkDraws = []
    let untitledPixels = launcherPixels(antigravity)
    antigravity.title = originalTitle
    check(subject.artworkDraws.contains("antigravity") && untitledPixels == titledPixels,
          "The Antigravity launcher cannot fall through to generic title drawing")
} else {
    check(false, "The Antigravity launcher exists for artwork regression coverage")
}
if let workbuddy = subject.controls["workbuddyLaunch"] as? NativeButton {
    check(workbuddy.launcherArtworkName == "workbuddy",
          "WorkBuddy is classified by the shared launcher artwork convention")
    subject.artworkDraws = []
    let titledPixels = launcherPixels(workbuddy)
    check(subject.artworkDraws.contains("workbuddy") && titledPixels != nil,
          "The WorkBuddy launcher draws the pinned full-bleed color artwork")
    check(subject.artworkRects["workbuddy"] == NSRect(x:1,y:1,width:30,height:30),
          "The WorkBuddy color artwork fills the launcher inside its one-point border")
    workbuddy.setHover(true)
    workbuddy.stopTransitions()
    let hoverPixels = launcherPixels(workbuddy)
    check((workbuddy.layer?.shadowOpacity ?? 0) >= 0.15 && hoverPixels != titledPixels,
          "The WorkBuddy launcher keeps the shared hover border and blue glow")
    workbuddy.setHover(false)
    workbuddy.stopTransitions()
    let originalTitle = workbuddy.title
    workbuddy.title = ""
    subject.artworkDraws = []
    let untitledPixels = launcherPixels(workbuddy)
    workbuddy.title = originalTitle
    check(subject.artworkDraws.contains("workbuddy") && untitledPixels == titledPixels,
          "The WorkBuddy launcher cannot fall through to generic title drawing")
} else {
    check(false, "The WorkBuddy launcher exists for artwork regression coverage")
}
for name in ["claude", "codex", "grok", "antigravity", "workbuddy"] {
    let button = subject.controls[name + "Launch"] as! NSButton
    check(button.isEnabled && button.accessibilityRole() == .button, "\(name) has an independent accessible launcher")
    let before = (subject.controls[name] as! NSButton).state
    subject.requests = []
    button.performClick(nil)
    check(subject.requests == ["/api/\(name)/open"], "\(name) icon sends only a launch request")
    check((subject.controls[name] as! NSButton).state == before, "Launching \(name) does not toggle its bridge")
}
for name in ["claude", "codex", "grok", "antigravity", "workbuddy"] {
    subject.status[name + "Enabled"] = false
    subject.render()
    check((subject.controls[name + "Launch"] as? NSButton)?.isEnabled == false,
          "\(name) launch waits for its matching bridge")
    subject.status[name + "Enabled"] = true
}
subject.render()
subject.status["grokEnabled"] = false
subject.toggleGrok()
check(subject.status["grokEnabled"] as? Bool == true && subject.status["codexEnabled"] as? Bool == true && subject.status["claudeEnabled"] as? Bool == true, "One toggle response preserves the other bridge states")
for field in ["claudeEnabled", "codexEnabled", "grokEnabled", "antigravityEnabled", "workbuddyEnabled"] { subject.status[field] = false }
subject.render()
check(subject.dither.timer == nil && !subject.dither.active, "All paused platforms stop the status animation ticker")
check(abs(cssPulse(1.25)-0.5645808)<0.00001,"Pulse uses the CSS ease-in-out curve, not a cosine approximation")
subject.status["usage"]=["creditsUsed":1200.5,"entitlement":1000000]
subject.render()
check(subject.controls["claude"]?.frame.minY==165 && subject.controls["grok"]?.frame.minY==269 && subject.controls["workbuddy"]?.frame.minY==373,
      "Usage stays inside the fixed 93-point account card without moving platform rows")
check(subject.dither.frame == .zero,
      "The animation ticker paints no dither, feather or bottom rule")
subject.currentView="token";subject.tokenInvalid=true;subject.notice="That token isn't valid. Check you copied the whole thing."
subject.render()
check(subject.tokenErrorHeight==56 && subject.tokenShift==33,"The original token error panel recenters the whole form")
check(subject.controls["connect"]?.frame.minY==217 && subject.controls["login"]?.frame.minY==306,
      "Token error keeps the shortened form fully inside the 456-point window")
check(disconnectBorderAlpha(0)==0.24 && disconnectBorderAlpha(1)==0.60 && disconnectFillAlpha(1)==0.055,
      "Disconnect keeps a restrained default and hover border while retaining danger colour")
subject.currentView="connected";subject.render()
for key in ["claude","claudeLaunch","disconnect"] {
    guard let button=subject.controls[key] as? NativeButton else {check(false,"\(key) supports focus checks");continue}
    button.isEnabled=true;button.keyboardFocus=true;button.prepareForPointerActivation()
    check(subject.controls.values.compactMap{$0 as? NativeButton}.allSatisfy{!$0.keyboardFocus},
          "Mouse activation of \(key) clears every keyboard-only focus ring")
    _=subject.window.makeFirstResponder(button);button.prepareForKeyboardActivation()
    check(subject.window.firstResponder === button && button.keyboardFocus,
          "Keyboard navigation still shows the focus ring on \(key)")
}
subject.tokenInvalid=false;subject.notice=""

if let directory = ProcessInfo.processInfo.environment["KOBASHI_UI_SNAPSHOT_DIR"] {
    try FileManager.default.createDirectory(atPath: directory, withIntermediateDirectories: true)
    for theme in ["light", "dark"] {
        for view in ["idle", "token", "device", "connected"] {
            subject.currentView = view
            subject.status["appearance"] = theme
            subject.status["usage"] = ["creditsUsed": 1200.5, "entitlement": 1000000, "unlimited": false]
            subject.status["claudeEnabled"] = true
            subject.status["codexEnabled"] = true
            subject.status["grokEnabled"] = false
            subject.status["workbuddyEnabled"] = false
            subject.verificationURL = "https://github.com/login/device"
            subject.setLabel("code", "ABCD-1234")
            subject.render()
            let content = subject.window.contentView!
            content.displayIfNeeded()
            if let bitmap = content.bitmapImageRepForCachingDisplay(in: content.bounds) {
                content.cacheDisplay(in: content.bounds, to: bitmap)
                if let png = bitmap.representation(using: .png, properties: [:]) {
                    try png.write(to: URL(fileURLWithPath: directory).appendingPathComponent("macos-\(view)-\(theme).png"))
                }
            }
        }
    }
}
subject.dither.timer?.invalidate()
subject.applicationWillTerminate(Notification(name:NSApplication.willTerminateNotification))
service.waitUntilExit()
check(!service.isRunning && service.terminationStatus==0,
      "Explicit application termination closes its own child input gracefully")
