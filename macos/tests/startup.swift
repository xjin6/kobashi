func check(_ condition: @autoclosure () -> Bool, _ message: String) {
    guard condition() else { fputs("FAIL: \(message)\n", stderr); exit(1) }
    print("PASS: \(message)")
}

final class StartupDelegate: AppDelegate {
    enum Reply { case value([String:Any]), failure(String) }
    var statusReplies:[Reply]=[]
    var settingsReply:Reply = .value(["startAtLogin":false,"closeToTray":true])
    var requested:[String]=[]
    var terminationReplies=0

    override func request(_ path:String,body:[String:Any]?=nil,
                          completion:@escaping([String:Any]?,String?)->Void) {
        requested.append(path)
        let reply:Reply
        if path=="/api/status" {
            guard !statusReplies.isEmpty else {completion(nil,"No fixture status");return}
            reply=statusReplies.removeFirst()
        } else if path=="/api/settings" {reply=settingsReply}
        else {completion(nil,"Unexpected request \(path)");return}
        switch reply {
        case .value(let value):completion(value,nil)
        case .failure(let message):completion(nil,message)
        }
    }
    override func completeRequestedTermination() {terminationReplies += 1}
}

let application=NSApplication.shared
application.setActivationPolicy(.regular)
let subject=StartupDelegate()
check(subject.createWindow(),"Startup fixture loads the production Cocoa window")
check(subject.currentView=="starting" && subject.startupState == .waiting &&
      subject.controls["connect"]?.isHidden == true && subject.notice.isEmpty,
      "The first frame is neutral and contains no guessed sign-in state")
for view in ["starting","idle","token","device","bridge-error","settings","connected"] {
    subject.currentView=view;subject.render()
    let visible=subject.controls.values.filter{!$0.isHidden}
    check(visible.allSatisfy{$0.frame.minY>=0 && $0.frame.maxY<=456},
          "The \(view) view stays fully usable inside the 456-point content area")
    check(subject.dither.frame == .zero,
          "The \(view) flow retains only a zero-sized animation ticker")
}
subject.currentView="starting";subject.render()

subject.statusReplies=[.failure("Could not connect to the server.")]
subject.refresh()
check(subject.currentView=="starting" && subject.notice.isEmpty &&
      subject.lastStartupFailure=="Could not connect to the server.",
      "A listener startup race is retained only as diagnostics, never red UI")
check(!subject.requested.contains("/api/settings"),
      "Settings are not requested before bridge status is ready")

subject.requested=[]
subject.statusReplies=[.value(["ready":false,"initializing":true,"version":"3.0.0-beta.3","appearance":"system"])]
subject.refresh()
check(subject.currentView=="starting" && subject.startupState == .waiting && subject.notice.isEmpty,
      "An explicit initializing status stays on the neutral first frame")
check(subject.requested==["/api/status"],"Initializing status does not start dependent requests")

subject.requested=[]
subject.statusReplies=[.value(["ready":true,"initializing":false,"connected":true,"username":"saved-user",
    "authMethod":"token","codexEnabled":true,"claudeEnabled":true,"grokEnabled":false,"workbuddyEnabled":false,
    "version":"3.0.0-beta.3","appearance":"system"])]
subject.settingsReply = .failure("Transient settings read")
subject.refresh()
check(subject.startupState == .ready && subject.currentView=="connected" &&
      subject.status["username"] as? String == "saved-user" && subject.notice.isEmpty,
      "A restored account goes directly from Starting to connected")
check(subject.requested==["/api/status","/api/settings"],
      "Ready status performs the independent settings refresh")
check(subject.startupTimer==nil && subject.startupDeadlineTimer==nil,
      "Ready status stops fast startup polling and its deadline")

let requestedExit=Process()
requestedExit.executableURL=URL(fileURLWithPath:"/usr/bin/false")
try requestedExit.run();requestedExit.waitUntilExit()
subject.terminating=true;subject.notice="Restoring client configurations..."
subject.serverDidTerminate(requestedExit)
check(subject.terminationReplies==1 && subject.notice=="Restoring client configurations...",
      "A requested Quit completes without replacing the UI or showing a modal error")

let crash=StartupDelegate()
check(crash.createWindow(),"Unexpected-exit fixture loads")
crash.serverDidTerminate(requestedExit)
check(crash.backendExited && crash.startupState == .failed && crash.currentView=="bridge-error" &&
      crash.notice.contains("stopped unexpectedly"),
      "An unrequested child exit remains visible as an inline recovery error")

subject.stopStartupTimers();crash.stopStartupTimers()
subject.window.orderOut(nil);crash.window.orderOut(nil)
