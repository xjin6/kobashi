func check(_ condition: @autoclosure () -> Bool, _ message: String) {
    guard condition() else {
        fputs("FAIL: \(message)\n", stderr)
        exit(1)
    }
    print("PASS: \(message)")
}

class ToggleCheckDelegate: AppDelegate {
    var requests: [String] = []
    var enabled = ["codexEnabled": true, "claudeEnabled": true, "grokEnabled": true, "antigravityEnabled": true, "workbuddyEnabled": true]
    var step = 0
    let clicks = [
        ("codex",NSPoint(x:302,y:26),true),
        ("codex",NSPoint(x:168,y:26),false),
        ("codex",NSPoint(x:302,y:26),true),
        ("claude",NSPoint(x:302,y:26),true),
        ("claude",NSPoint(x:168,y:26),false),
        ("claude",NSPoint(x:302,y:26),true),
        ("grok",NSPoint(x:302,y:26),true),
        ("grok",NSPoint(x:168,y:26),false),
        ("grok",NSPoint(x:302,y:26),true),
        ("antigravity",NSPoint(x:302,y:26),true),
        ("antigravity",NSPoint(x:168,y:26),false),
        ("antigravity",NSPoint(x:302,y:26),true),
        ("workbuddy",NSPoint(x:302,y:26),true),
        ("workbuddy",NSPoint(x:168,y:26),false),
        ("workbuddy",NSPoint(x:302,y:26),true)
    ]

    override func applicationDidFinishLaunching(_ notification: Notification) {
        check(createWindow(), "The isolated toggle window loads")
        startupState = .ready
        currentView = "connected"
        status = ["connected": true, "codexEnabled": true, "claudeEnabled": true, "grokEnabled": true, "antigravityEnabled": true, "workbuddyEnabled": true]
        render()
        NSApp.activate(ignoringOtherApps: true)
        DispatchQueue.main.asyncAfter(deadline: .now() + 1) { self.clickNext() }
    }

    override func request(_ path: String, body: [String: Any]? = nil,
                          completion: @escaping ([String: Any]?, String?) -> Void) {
        requests.append(path)
        let field = String(path.dropFirst("/api/toggle-".count)) + "Enabled"
        enabled[field] = !(enabled[field] ?? false)
        DispatchQueue.main.async { completion(self.enabled, nil) }
    }

    override func refresh() {}

    func verifyClick(_ key:String,_ button:NativeButton,_ count:Int,_ shouldToggle:Bool,_ deadline:Date) {
        let requestConfirmed = requests.count==count+(shouldToggle ? 1:0) &&
            (!shouldToggle || requests.last=="/api/toggle-\(key)")
        let stateConfirmed = button.state == (enabled["\(key)Enabled"] == true ? .on : .off)
        if shouldToggle && (!requestConfirmed || !stateConfirmed) && Date() < deadline {
            DispatchQueue.main.asyncAfter(deadline:.now()+0.03) {
                self.verifyClick(key,button,count,shouldToggle,deadline)
            }
            return
        }
        check(requestConfirmed,
              shouldToggle ? "Clicking the \(key) switch sends one request":"Clicking the \(key) label sends no request")
        check(stateConfirmed,"The \(key) row displays the confirmed bridge state")
        check(!button.keyboardFocus,"Mouse activation of the \(key) toggle leaves no keyboard focus ring")
        step += 1
        DispatchQueue.main.asyncAfter(deadline: .now() + NSEvent.doubleClickInterval + 0.02) {
            self.clickNext()
        }
    }

    func clickNext() {
        guard step < clicks.count else {
            print("PASS: Only the original 44×24 switches toggle; platform labels and row padding do not")
            exit(0)
        }
        let (key,point,shouldToggle)=clicks[step]
        let button = controls[key] as! NativeButton
        let location = button.convert(point, to: nil)
        check(window.contentView?.hitTest(location) === button,
              "The \(key) switch hit-tests to its provider row")
        let count = requests.count
        let timestamp = ProcessInfo.processInfo.systemUptime
        let down = NSEvent.mouseEvent(with: .leftMouseDown, location: location, modifierFlags: [],
                                     timestamp: timestamp, windowNumber: window.windowNumber,
                                     context: nil, eventNumber: step * 2 + 1, clickCount: 1, pressure: 1)!
        let up = NSEvent.mouseEvent(with: .leftMouseUp, location: location, modifierFlags: [],
                                   timestamp: timestamp + 0.01, windowNumber: window.windowNumber,
                                   context: nil, eventNumber: step * 2 + 2, clickCount: 1, pressure: 0)!
        NSApp.postEvent(down, atStart: false)
        NSApp.postEvent(up, atStart: false)
        DispatchQueue.main.asyncAfter(deadline: .now() + 0.2) {
            self.verifyClick(key,button,count,shouldToggle,Date().addingTimeInterval(2))
        }
    }
}

let application = NSApplication.shared
application.setActivationPolicy(.regular)
let toggles = ToggleCheckDelegate()
application.delegate = toggles
DispatchQueue.main.asyncAfter(deadline: .now() + 30) {
    check(false, "The isolated mouse tests complete before the timeout")
}
application.run()
