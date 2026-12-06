func check(_ condition: @autoclosure () -> Bool, _ message: String) {
    guard condition() else {fputs("FAIL: \(message)\n",stderr);exit(1)}
    print("PASS: \(message)")
}

final class DeferredStatusDelegate: AppDelegate {
    var pending: (([String:Any]?,String?)->Void)?
    override func request(_ path: String, body: [String:Any]? = nil, completion: @escaping ([String:Any]?,String?)->Void) {
        if path=="/api/status" {pending=completion}
        else if path=="/api/toggle-codex" {completion(["codexEnabled":true],nil)}
        else if path=="/api/settings" {completion(["startAtLogin":false,"closeToTray":true],nil)}
        else {completion(nil,"Unexpected test request")}
    }
}

let application=NSApplication.shared
application.setActivationPolicy(.regular)
let subject=DeferredStatusDelegate()
check(subject.createWindow(),"Isolated state-race UI loads")
subject.currentView="connected"
subject.status=["connected":true,"codexEnabled":false,"claudeEnabled":true,"grokEnabled":true]
subject.render()
subject.refresh()
let stale=subject.pending
check(subject.refreshing && stale != nil,"Status refresh is held in flight")
subject.toggleCodex()
check(subject.status["codexEnabled"] as? Bool == true,"Toggle confirms new state")
stale?(["connected":true,"codexEnabled":false,"claudeEnabled":false,"grokEnabled":false],nil)
check(subject.status["codexEnabled"] as? Bool == true && subject.status["claudeEnabled"] as? Bool == true && subject.status["grokEnabled"] as? Bool == true,"Older status response cannot roll back bridge switches")
check(!subject.refreshing,"Discarded refresh releases the polling guard")
subject.dither.timer?.invalidate()
subject.window.orderOut(nil)
