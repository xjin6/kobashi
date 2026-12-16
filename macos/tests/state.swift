func check(_ condition: @autoclosure () -> Bool, _ message: String) {
    guard condition() else {fputs("FAIL: \(message)\n",stderr);exit(1)}
    print("PASS: \(message)")
}

final class DeferredStatusDelegate: AppDelegate {
    var pending: (([String:Any]?,String?)->Void)?
    var launchPending: (([String:Any]?,String?)->Void)?
    var togglePending: (([String:Any]?,String?)->Void)?
    var startPending: (([String:Any]?,String?)->Void)?
    var announcements:[String]=[]
    override func postProviderAnnouncement(_ message:String,element:NSView) {announcements.append(message)}
    override func request(_ path: String, body: [String:Any]? = nil, completion: @escaping ([String:Any]?,String?)->Void) {
        if path=="/api/status" {pending=completion}
        else if path=="/api/toggle-codex" {completion(["codexEnabled":true],nil)}
        else if path=="/api/toggle-workbuddy" {togglePending=completion}
        else if path=="/api/start" {startPending=completion}
        else if path=="/api/claude/open" {launchPending=completion}
        else if path=="/api/settings" {completion(["startAtLogin":false,"closeToTray":true],nil)}
        else {completion(nil,"Unexpected test request")}
    }
}

let application=NSApplication.shared
application.setActivationPolicy(.regular)
let subject=DeferredStatusDelegate()
check(subject.createWindow(),"Isolated state-race UI loads")
subject.startupState = .ready
subject.currentView="connected"
subject.status=["connected":true,"codexEnabled":false,"claudeEnabled":true,"grokEnabled":true,"workbuddyEnabled":true]
subject.render()
subject.refresh()
let stale=subject.pending
check(subject.refreshing && stale != nil,"Status refresh is held in flight")
subject.toggleCodex()
check(subject.status["codexEnabled"] as? Bool == true,"Toggle confirms new state")
stale?(["connected":true,"codexEnabled":false,"claudeEnabled":false,"grokEnabled":false,"workbuddyEnabled":false],nil)
check(subject.status["codexEnabled"] as? Bool == true && subject.status["claudeEnabled"] as? Bool == true && subject.status["grokEnabled"] as? Bool == true && subject.status["workbuddyEnabled"] as? Bool == true,"Older status response cannot roll back bridge switches")
check(!subject.refreshing,"Discarded refresh releases the polling guard")
check(nextThemeMode(currentDark:true,systemDark:false)=="system" && nextThemeMode(currentDark:false,systemDark:true)=="system","Switching back to the system theme restores automatic following")
check(nextThemeMode(currentDark:true,systemDark:true)=="light" && nextThemeMode(currentDark:false,systemDark:false)=="dark","Switching away from the system theme creates the intended manual choice")
subject.status=["connected":true,"claudeEnabled":true,"codexEnabled":true,"grokEnabled":true,"antigravityEnabled":true,"workbuddyEnabled":true,
                "claudeDesktopLaunchSupported":true,"desktopLaunchSupported":true,"grokDesktopLaunchSupported":true,
                "antigravityDesktopLaunchSupported":true,"workbuddyDesktopLaunchSupported":true]
subject.currentView="connected";subject.render();subject.openClaude()
check(subject.providerLaunchStatus["claude"] == .opening && subject.notice.isEmpty &&
      subject.providerLaunchStatus["codex"] == nil && subject.controls["notice"]?.frame == .zero,
      "Opening a desktop app replaces only that platform row's Active value")
check((subject.controls["claude"] as? NativeButton)?.accessibilityValue() as? String == "Opening…" &&
      (subject.controls["claudeLaunch"] as? NativeButton)?.accessibilityValue() as? String == "Opening…" &&
      (subject.controls["claudeLaunch"] as? NativeButton)?.accessibilityHelp()?.contains("Opening") == true &&
      subject.announcements.last == "Claude: Opening…",
      "VoiceOver receives the row-local Opening status on both switch and launcher")
subject.launchPending?(nil,"Synthetic launch failure")
check(subject.providerLaunchStatus["claude"] == .failed && subject.notice.isEmpty &&
      (subject.controls["claudeLaunch"] as? NativeButton)?.failed == true,
      "Launch failure stays on the Claude row and launcher instead of a header notice")
check((subject.controls["claude"] as? NativeButton)?.accessibilityValue() as? String == "Open failed" &&
      subject.announcements.last == "Claude: Open failed",
      "VoiceOver announces the row-local launch failure")
subject.setProviderLaunchStatus("claude",nil)
subject.openClaude();subject.launchPending?(["state":"already_running"],nil)
check(subject.providerLaunchStatus["claude"] == nil && subject.notice.isEmpty,
      "Successful launch restores the row to its confirmed Active state")
check((subject.controls["claude"] as? NativeButton)?.accessibilityValue() as? String == "Active" &&
      subject.announcements.last == "Claude: Active",
      "VoiceOver receives the confirmed Active state after launch")
subject.status["workbuddyEnabled"]=false;subject.toggleWorkBuddy()
subject.togglePending?(nil,"no verified WorkBuddy installation or explicit profile")
check(subject.providerToggleError["workbuddy"] == "App not found · Retry" && subject.notice.isEmpty &&
      subject.providerStatusIsError("workbuddy"),
      "Toggle failure stays on its provider row with a specific short reason")
check((subject.controls["workbuddy"] as? NativeButton)?.accessibilityValue() as? String == "App not found · Retry" &&
      subject.announcements.last == "WorkBuddy: App not found · Retry",
      "VoiceOver announces the row-local toggle failure")
subject.toggleWorkBuddy()
check(subject.providerToggleError["workbuddy"] == nil,
      "Retrying a provider clears its previous toggle failure")
subject.togglePending?(["workbuddyEnabled":true],nil)
check(subject.providerStatusText("workbuddy") == "Active" && subject.notice.isEmpty,
      "Successful retry restores the confirmed provider status")
subject.currentView="idle";subject.status["connected"]=false;subject.render();subject.connect()
subject.startPending?(nil,"Couldn't reach GitHub device login. Check your connection or proxy, or use Paste it instead.")
check(subject.notice.contains("Paste it instead") && subject.controls["notice"]?.frame != .zero,
      "Device-code failure displays the backend's actionable message")
subject.currentView="device";subject.notice="";subject.render()
subject.showCopiedState()
check(subject.copied && (subject.controls["copy"] as? NSButton)?.title=="Copied!" && subject.notice.isEmpty,"Copy success updates only its button and preserves waiting text")
check(abs((subject.copiedReset?.fireDate.timeIntervalSinceNow ?? 0)-2)<0.25,"Copied feedback expires after the original two seconds")
subject.copiedReset?.fire()
check(!subject.copied && (subject.controls["copy"] as? NSButton)?.title=="Copy","Copied feedback resets without clipboard access")
subject.currentView="connected";subject.render()
if !NSWorkspace.shared.accessibilityDisplayShouldReduceMotion {
    let toggle=subject.controls["codex"] as! NativeButton
    subject.status=["connected":true,"codexEnabled":false,"claudeEnabled":false,"grokEnabled":false,"workbuddyEnabled":false]
    subject.render()
    toggle.confirmState(false,animated:false)
    toggle.confirmState(true,animated:true)
    toggle.toggleStart=CACurrentMediaTime()-0.15
    toggle.transitionFrame()
    check((toggle.toggleAmount ?? 0)>0 && (toggle.toggleAmount ?? 1)<1,"Switch knob and color interpolate during the original 0.3 seconds")
    check(subject.dither.timer==nil,"A switch transition does not wake the paused status ticker")
    toggle.toggleStart=CACurrentMediaTime()-0.4
    toggle.transitionFrame()
    check(toggle.toggleAmount==1 && toggle.transitionTimer==nil,"Completed switch transition stops its private timer")
    let icon=subject.controls["claudeLaunch"] as! NativeButton
    icon.isEnabled=true;icon.setHover(true)
    check(abs((icon.layer?.animation(forKey:"hover")?.duration ?? 0)-0.2)<0.0001,"Launcher hover uses the original 0.2 seconds")
    icon.setHover(false);icon.stopTransitions()
    let connect=subject.controls["connect"] as! NativeButton
    connect.pressFeedback(true)
    check(abs((connect.layer?.transform.m11 ?? 0)-0.97)<0.0001,"Primary buttons retain the original 0.97 press scale")
    connect.pressFeedback(false)
    subject.currentView="idle";subject.render()
    subject.currentView="connected";subject.render()
    check(abs((subject.controls["connectedDecoration"]?.layer?.animation(forKey:"page-fade-in")?.duration ?? 0)-0.4)<0.0001,"Connected page decoration and controls share the 0.4 second fade-in")
    subject.window.orderOut(nil);subject.syncAnimation()
    check(toggle.transitionTimer==nil && icon.transitionTimer==nil && subject.dither.timer==nil,"Hiding the window stops all animation timers")
}
subject.dither.timer?.invalidate()
subject.window.orderOut(nil)

// The API fixture never opens GitHub, accesses the clipboard, or starts the core.
final class RecoveryDelegate: AppDelegate {
    typealias Completion = ([String: Any]?, String?) -> Void
    var requests: [String] = []
    var reply: Completion?
    override func refresh() {}
    override func request(_ path: String, body: [String: Any]? = nil, completion: @escaping Completion) {
        requests.append(path)
        reply = completion
    }
}
let recovery = RecoveryDelegate()
check(recovery.createWindow(), "Recovery checks use an isolated native window")
recovery.startupState = .ready
recovery.currentView = "connected"
let mixedRows: [String: Any] = [
    "claude": ["phase":"active"],
    "codex": ["phase":"preparing"],
    "grok": ["phase":"paused"],
    "antigravity": ["phase":"needs_restart","reason":"restart_required"],
    "workbuddy": ["phase":"failed","reason":"catalog_unavailable"]
]
recovery.status = ["connected":true,"providers":mixedRows,"workbuddyEnabled":true,"workbuddyDesktopLaunchSupported":true,
                   "desktopLaunchSupported":true,"antigravityDesktopLaunchSupported":true]
recovery.status["workbuddyCompatibility"] = [
    ["edition":"international","version":"5.13.1","reason":""],
    ["edition":"domestic","version":"8.0.0","reason":"custom_models_unavailable"]
]
recovery.render()
let wb = recovery.controls["workbuddy"] as! NativeButton
let wbLaunch = recovery.controls["workbuddyLaunch"] as! NativeButton
check(wb.toolTip?.contains("WorkBuddy 8.0.0 — Custom models unavailable") == true &&
      wbLaunch.accessibilityHelp()?.contains("8.0.0") == true && wb.toolTip?.contains("5.13.1") == false,
      "Only an edition with a custom model restriction has a compatibility warning")
check(!wbLaunch.isEnabled && wb.state == .off && wb.accessibilityValue() as? String == "Catalog failed · Retry",
      "A saved request cannot show as active or launch after failed startup")
check(recovery.providerStatusText("antigravity") == "Restart required" &&
      (recovery.controls["antigravityLaunch"] as! NativeButton).isEnabled,
      "The managed window retains its restart instruction while still available")
check(recovery.providerStatusText("codex") == "Preparing… · Cancel" &&
      !(recovery.controls["codexLaunch"] as! NativeButton).isEnabled &&
      (recovery.controls["codex"] as! NativeButton).isEnabled, "Preparation can be cancelled but cannot launch")
recovery.status["providers"] = ["codex":["phase":"failed","reason":"configuration_failed","detail":"catalog_write"]]
recovery.render()
let codexDetail = recovery.controls["codex"] as! NativeButton
check(codexDetail.toolTip?.contains("The Codex model catalog could not be updated") == true &&
      codexDetail.accessibilityHelp()?.contains("Close Codex, then retry") == true,
      "A safe actionable configuration detail appears in the tooltip and accessibility help")
recovery.status["providers"] = ["workbuddy":["phase":"failed","reason":"model_format","detail":"workbuddy_model_format"],
                                "grok":["phase":"active"]]
recovery.status["grokDesktopLaunchSupported"] = true
recovery.render()
check(recovery.providerStatusText("workbuddy") == "Check models.json" &&
      wb.toolTip?.contains("left it unchanged") == true && !wbLaunch.isEnabled,
      "WorkBuddy reports an unrecognized model file on its own row and preserves the file")
recovery.openGrok()
recovery.reply?(["error":"grok_build_unreviewed"], "Fixture")
let grokLaunch = recovery.controls["grokLaunch"] as! NativeButton
check(recovery.providerStatusText("grok") == "Unsupported version" &&
      grokLaunch.toolTip?.contains("Grok Build") == true &&
      grokLaunch.accessibilityHelp()?.contains("Grok Build") == true &&
      grokLaunch.isEnabled, "An unverified Grok Build update preserves the active gateway and explains the launch restriction")
recovery.setProviderLaunchStatus("grok",nil)
recovery.status["providers"] = mixedRows
recovery.render()
recovery.openClaude()
recovery.reply?(nil, "Synthetic failure")
let deadline = recovery.providerLaunchRevision["claude"]
recovery.toggleCodex()
check(recovery.requests.last == "/api/cancel-codex", "Cancel is idempotent and never inverts a completed toggle")
recovery.reply?(["providers":mixedRows], nil)
check(recovery.providerStatusText("workbuddy") == "Catalog failed · Retry" &&
      recovery.providerLaunchStatus["claude"] == .failed && recovery.providerLaunchRevision["claude"] == deadline,
      "A different row does not change a failure deadline or clear failed preparation")
recovery.toggleWorkBuddy()
check(recovery.requests.last == "/api/toggle-workbuddy", "A failed row sends a normal retry")
recovery.reply?(["providers":["workbuddy":["phase":"active"]]], nil)
check(wbLaunch.isEnabled && wb.state == .on && recovery.providerStatusText("workbuddy") == "Active",
      "A successful retry restores the launch control and accessible switch")
for (code, label, explanation) in [
    ("workbuddy_install_pending", "Check install · Retry", "update finish"),
    ("workbuddy_custom_models_unavailable", "Models unavailable", "settings unchanged")
] {
    recovery.openWorkBuddy()
    recovery.reply?(["error":code], "Fixture")
    check(recovery.providerStatusText("workbuddy") == label && wbLaunch.isEnabled && wbLaunch.failed &&
          wbLaunch.accessibilityHelp()?.contains(explanation) == true && recovery.providerStatusIsError("workbuddy"),
          "Launch revalidation explains the retry and preserves the active WorkBuddy gateway")
}
recovery.setProviderLaunchStatus("workbuddy",nil)
check(recovery.providerStatusText("workbuddy") == "Active" && wbLaunch.toolTip?.contains("settings unchanged") == false,
      "Transient WorkBuddy launch feedback clears without a stale hint")
let recoveryToken = recovery.controls["token"] as! NSSecureTextField
recovery.disconnect()
recovery.reply?(["providers":mixedRows], "Synthetic disconnect failure")
check(recovery.currentView == "connected" && recovery.disconnectFailed &&
      recovery.controls["notice"]!.frame.height > 0 && recovery.controls["usageLabel"]!.isHidden,
      "An account that failed to disconnect stays connected with a visible retry explanation")
recoveryToken.stringValue = "synthetic"
recovery.disconnect()
recovery.reply?(["ok":true,"next":"token","providers":["workbuddy":["phase":"pending_restore"],"claude":["phase":"pending_restore"]]],nil)
let retry = recovery.controls["workbuddyRestore"] as! NativeButton
check(recovery.currentView == "token" && recoveryToken.stringValue.isEmpty &&
      recoveryToken.currentEditor() != nil && !retry.isHidden && !recovery.controls["claudeRestore"]!.isHidden &&
      retry.frame.minY >= recovery.controls["claudeRestore"]!.frame.maxY && retry.frame.maxY < recovery.controls["connect"]!.frame.minY,
      "Disconnect clears and focuses the token field and leaves all signed-out recovery actions reachable")
let beforeLogin = recovery.requests.count
recovery.connect()
check((recovery.controls["connect"] as! NativeButton).isEnabled == false &&
      recovery.requests.count == beforeLogin &&
      recovery.controls["notice"]!.frame.maxY <= recovery.controls["claudeRestore"]!.frame.minY,
      "A pending restore is explained before any new authorization can begin")
retry.performClick(nil)
check(recovery.requests.last == "/api/toggle-workbuddy", "Signed-out retry targets only the affected provider")
recovery.reply?(["providers":["workbuddy":["phase":"paused"],"claude":["phase":"pending_restore"]]],nil)
check(retry.isHidden && !recovery.controls["claudeRestore"]!.isHidden, "A successful restore removes only its own retry")
recovery.disconnect()
recovery.reply?(["ok":true,"next":"idle","providers":[:]],nil)
check(recovery.currentView == "idle" && !recovery.controls["connect"]!.isHidden, "Device disconnect returns to the login button")
recovery.status = ["connected":false]
var oldPoll: RecoveryDelegate.Completion?
for reason in ["local_expiry", "access_denied", "no_copilot", "network", "expired_token", "authorization_pending", "slow_down"] {
    recovery.currentView = "device"
    recovery.deviceCode = "fixture"
    recovery.verificationURL = "fixture"
    recovery.setLabel("code","CODE")
    recovery.nextPoll = .distantPast
    recovery.pollInterval = 5
    recovery.expires = reason == "local_expiry" ? .distantPast : .distantFuture
    recovery.render()
    check(!recovery.controls["backToSignIn"]!.isHidden, "The device page has a visible exit")
    let count = recovery.requests.count
    recovery.pollDevice()
    if reason != "local_expiry" {
        check(recovery.requests.last == "/api/poll", "A due, valid code polls once")
        oldPoll = recovery.reply
        if reason == "network" {
            recovery.reply?(nil,"Synthetic failure")
        } else {
            recovery.reply?(["ok":false,"pending":["authorization_pending","slow_down"].contains(reason),"reason":reason],nil)
        }
    }
    recovery.pollDevice()
    check(recovery.requests.count == count + (reason == "local_expiry" ? 0:1), "A second tick never replays \(reason)")
    if ["authorization_pending","slow_down"].contains(reason) {
        check(recovery.currentView == "device" && recovery.nextPoll > Date() &&
              recovery.pollInterval == (reason == "slow_down" ? 10:5), "Explicit waiting respects the requested interval")
        recovery.done()
    } else {
        check(recovery.currentView == "idle" && !recovery.notice.isEmpty && recovery.deviceCode.isEmpty &&
              recovery.verificationURL.isEmpty && recovery.nextPoll == .distantFuture &&
              (recovery.controls["code"] as! NativeLabel).stringValue.isEmpty &&
              recovery.window.firstResponder === recovery.controls["connect"] && !recovery.controls["tokenView"]!.isHidden,
              "\(reason) clears the code and offers both login paths")
    }
}
recovery.currentView = "device"
recovery.deviceCode = "new fixture"
oldPoll?(["reason":"access_denied"],nil)
check(recovery.deviceCode == "new fixture", "An obsolete callback cannot overwrite the next attempt")
recovery.window.orderOut(nil)
