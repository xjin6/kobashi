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
subject.togglePending?(nil,"no verified supported WorkBuddy installation or explicit profile")
check(subject.providerToggleError["workbuddy"] == "Unsupported app" && subject.notice.isEmpty &&
      subject.providerStatusIsError("workbuddy"),
      "Toggle failure stays on its provider row with a specific short reason")
check((subject.controls["workbuddy"] as? NativeButton)?.accessibilityValue() as? String == "Unsupported app" &&
      subject.announcements.last == "WorkBuddy: Unsupported app",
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
