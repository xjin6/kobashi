// Appended to production AppDelegate in a disposable bundle by visual-check.cjs.
// No startServer or real request is ever invoked by this harness.
final class VisualNative: AppDelegate {
    var fixtures: [(String,String)] = []
    var index = 0
    let output = URL(fileURLWithPath:CommandLine.arguments[1])
    let fixedPhase = Double(CommandLine.arguments[2]) ?? 1.25
    let fontVariants: [(String,NSFont)] = [
        ("system-mono-heavy",.monospacedSystemFont(ofSize:32,weight:.heavy)),
        ("system-mono-bold",.monospacedSystemFont(ofSize:32,weight:.bold)),
        ("system-mono-semibold",.monospacedSystemFont(ofSize:32,weight:.semibold)),
        ("menlo-bold",NSFont(name:"Menlo-Bold",size:32)!),
        ("courier-bold",NSFont(name:"Courier-Bold",size:32)!),
        ("andale-mono",NSFont(name:"AndaleMono",size:32) ?? .monospacedSystemFont(ofSize:32,weight:.bold))
    ]
    var testingFonts:Bool {CommandLine.arguments.contains("--fonts")}
    var testingEditor:Bool {CommandLine.arguments.contains("--label-editor")}
    override func request(_ path: String, body: [String:Any]? = nil, completion: @escaping ([String:Any]?,String?)->Void) {completion(nil,"No network in visual checks")}
    override func refresh() {}
    override func startServer() {fatalError("No bridge in visual checks")}
    override func applicationDidFinishLaunching(_ notification: Notification) {
        NSApp.setActivationPolicy(.accessory)
        guard createWindow() else {exit(1)}
        startupState = .ready
        dither.frozen=true
        window.title="Kobashi Native Visual Test — isolated"
        if testingEditor {fixtures=[("dark","connected"),("dark","label-editor")]}
        else if testingFonts {fixtures=fontVariants.map{_ in ("dark","device")}}
        else {for theme in ["light","dark"] {for view in ["connected","idle","token","device","no-usage","hover","workbuddy-hover","token-error","connected-launch-error","all-paused"] {fixtures.append((theme,view))}}}
        nextFixture()
    }
    func nextFixture() {
        guard index<fixtures.count else {NSApp.terminate(nil);return}
        let (theme,view)=fixtures[index]
        currentView=["no-usage","hover","workbuddy-hover","connected-launch-error","all-paused","label-editor"].contains(view) ? "connected":view=="token-error" ? "token":view
        status=["connected":true,"username":"example","version":"2.4.3","releaseDate":"2026-11-28","appearance":theme,
                "claudeEnabled":view != "all-paused","codexEnabled":view != "all-paused","grokEnabled":false,"antigravityEnabled":false,"workbuddyEnabled":view=="workbuddy-hover","desktopLaunchSupported":true,
                "claudeDesktopLaunchSupported":true,"grokDesktopLaunchSupported":true,"antigravityDesktopLaunchSupported":true,"workbuddyDesktopLaunchSupported":true]
        if view != "no-usage" {status["usage"]=["creditsUsed":1200.5,"entitlement":1000000,"unlimited":false]}
        notice=""; tokenInvalid=false; busy=false
        (controls["token"] as? NSTextField)?.stringValue=view=="token-error" ? "example":""
        if view=="token-error" {tokenInvalid=true;notice="That token isn't valid. Check you copied the whole thing."}
        if view=="connected-launch-error" {notice="Could not open Claude. Click the Claude icon to retry."}
        setLabel("code","ABCD-1234")
        if testingFonts {(controls["code"] as? NativeLabel)?.font=fontVariants[index].1}
        verificationURL="https://github.com/login/device"
        (controls["browser"] as? NSButton)?.title=verificationURL
        render()
        (controls["claudeLaunch"] as? NativeButton)?.failed=view=="connected-launch-error"
        window.makeFirstResponder(nil)
        if view=="label-editor",let subtitle=controls["subtitle"] {
            window.makeFirstResponder(subtitle)
            if let field=subtitle as? NSTextField {
                field.selectText(nil)
                (field.currentEditor() as? NSTextView)?.setSelectedRange(NSRange(location:0,length:0))
            }
            for _ in 0..<3 {render()}
        }
        for key in ["claudeLaunch","codexLaunch","grokLaunch","antigravityLaunch","workbuddyLaunch"] {
            (controls[key] as? NativeButton)?.setHover((view=="hover" && key=="claudeLaunch") || (view=="workbuddy-hover" && key=="workbuddyLaunch"))
        }
        dither.phase=fixedPhase;dither.timer?.invalidate();dither.timer=nil;dither.needsDisplay=true
        DispatchQueue.main.asyncAfter(deadline:.now()+0.3){
            self.dither.timer?.invalidate();self.dither.timer=nil;self.dither.phase=self.fixedPhase
            let content=self.window.contentView!
            content.needsDisplay=true;content.displayIfNeeded()
            guard let bitmap=content.bitmapImageRepForCachingDisplay(in:content.bounds) else{exit(1)}
            content.cacheDisplay(in:content.bounds,to:bitmap)
            guard let srgb=bitmap.converting(to:.sRGB,renderingIntent:.default),let png=srgb.representation(using:.png,properties:[:]) else{exit(1)}
            let filename=self.testingFonts ? "native-device-dark-"+self.fontVariants[self.index].0:"native-\(view)-\(theme)"
            try! png.write(to:self.output.appendingPathComponent(filename+".png"))
            let elements=self.controls.map{key,value -> [String:Any] in ["key":key,"x":value.frame.minX,"y":value.frame.minY,"width":value.frame.width,"height":value.frame.height,"hidden":value.isHidden]}
            let json=try! JSONSerialization.data(withJSONObject:["theme":theme,"view":view,"phase":self.fixedPhase,"elements":elements,"subtitleFieldEditorActive":(self.controls["subtitle"] as? NSTextField)?.currentEditor() != nil],options:[.prettyPrinted,.sortedKeys])
            try! json.write(to:self.output.appendingPathComponent(filename+".json"))
            print(filename);self.index+=1;self.nextFixture()
        }
    }
}
let app=NSApplication.shared
let subject=VisualNative()
app.delegate=subject
DispatchQueue.main.asyncAfter(deadline:.now()+30){fputs("Native visual timed out\n",stderr);exit(1)}
app.run()
