// Development-only v2.4.3 reference renderer with the fourth and fifth native bridges
// composed from the retained card style. The historical HTML stays unchanged.
// All network APIs are replaced before page scripts run; no real bridge is used.
import Cocoa
import WebKit

final class Reference: NSObject, NSApplicationDelegate, WKNavigationDelegate {
    var window: NSWindow!
    var web: WKWebView!
    let source = URL(fileURLWithPath: CommandLine.arguments[1])
    let output = URL(fileURLWithPath: CommandLine.arguments[2])
    let phase = Double(CommandLine.arguments[3]) ?? 1.25
    var fixtures: [(String,String)] = []
    var index = 0
    var antigravityImage = ""
    var workbuddyImage = ""

    func applicationDidFinishLaunching(_ notification: Notification) {
        NSApp.setActivationPolicy(.accessory)
        try! FileManager.default.createDirectory(at: output, withIntermediateDirectories: true)
        for theme in ["light","dark"] {for view in ["connected","idle","token","device","no-usage","hover","workbuddy-hover","token-error","connected-launch-error","connected-toggle-error","all-paused","provider-phases","restore","client-update"] {fixtures.append((theme,view))}}
        let config = WKWebViewConfiguration()
        config.websiteDataStore = .nonPersistent()
        config.userContentController.addUserScript(WKUserScript(source: """
          window.fetch = async () => ({ok:true,status:200,json:async()=>({connected:false,version:'2.4.3',releaseDate:'2026-11-28'})});
          window.setInterval = () => 0;
          window.requestAnimationFrame = () => 0;
          window.cancelAnimationFrame = () => {};
          navigator.sendBeacon = () => true;
        """, injectionTime: .atDocumentStart, forMainFrameOnly: true))
        web = WKWebView(frame: NSRect(x:0,y:0,width:400,height:456),configuration:config)
        web.navigationDelegate = self
        window = NSWindow(contentRect:NSRect(x:0,y:0,width:400,height:456),styleMask:[.titled],backing:.buffered,defer:false)
        window.title="Kobashi Visual Reference — isolated"
        window.contentView=web
        window.orderFront(nil)
        var html = try! String(contentsOf: source.appendingPathComponent("ui.html"),encoding:.utf8)
        html = html.replacingOccurrences(of:"--dashboard-height:576px",with:"--dashboard-height:456px")
        html = html.replacingOccurrences(of:"Route Claude Code, Codex and Grok Build<br>through your GitHub Copilot subscription",with:"Connect your AI apps through<br>your GitHub Copilot subscription")
        antigravityImage = "data:image/png;base64," + (try! Data(contentsOf:source.appendingPathComponent("antigravity.png"))).base64EncodedString()
        workbuddyImage = "data:image/png;base64," + (try! Data(contentsOf:source.appendingPathComponent("workbuddy.png"))).base64EncodedString()
        let png = try! Data(contentsOf: source.appendingPathComponent("codex.png"))
        html = html.replacingOccurrences(of:"/codex-logo.png",with:"data:image/png;base64,"+png.base64EncodedString())
        html = html.replacingOccurrences(of:"var P=4,D=3,W=0,H=0,t=0,",with:"var P=4,D=3,W=0,H=0,t=\(phase),")
        html = html.replacingOccurrences(of:"<link rel=\"icon\" type=\"image/svg+xml\" href=\"/kobashi.svg?v=4\"/>",with:"")
        html = html.replacingOccurrences(of:"<link rel=\"manifest\" href=\"/manifest.json\"/>",with:"")
        web.loadHTMLString(html,baseURL:nil)
    }
    func webView(_ webView: WKWebView, didFinish navigation: WKNavigation!) { next() }
    func next() {
        guard index<fixtures.count else {NSApp.terminate(nil);return}
        let (theme,view)=fixtures[index]
        let script="""
        (()=>{
          applyTheme('\(theme)');
          show('\(view == "device" ? "waiting" : (["idle","token","token-error","restore"].contains(view) ? "idle":"connected"))');
          revealToken(\(["token","token-error"].contains(view) ? "true":"false"));
          document.activeElement?.blur();
          syncStatus({username:'example',claudeEnabled:\(view=="all-paused" ? "false":"true"),codexEnabled:\(view=="all-paused" ? "false":"true"),grokEnabled:false,
            usage:\(view == "no-usage" ? "null" : "{creditsUsed:1200.5,entitlement:1000000,unlimited:false}")});
          document.getElementById('ver').textContent='v2.4.3 · 2026-11-28';
          document.getElementById('user-code').textContent='ABCD-1234';
          document.getElementById('verify-link').textContent='https://github.com/login/device';
          document.getElementById('verify-link').href='https://github.com/login/device';
          document.getElementById('claude-launch').disabled=false;
          document.getElementById('codex-launch').disabled=false;
          document.getElementById('grok-launch').disabled=true;
          const previousList=document.getElementById('bridge-list');
          if(previousList){while(previousList.firstChild)document.getElementById('view-connected').insertBefore(previousList.firstChild,previousList);previousList.remove();}
          document.getElementById('antigravity-panel')?.remove();
          document.getElementById('workbuddy-panel')?.remove();
          const appendBridge=(id,label,image,size=20,active=false)=>{
            const extra=document.getElementById('grok-launch').closest('.panel').cloneNode(true);
            extra.id=id+'-panel';
            extra.querySelectorAll('[id]').forEach(e=>{e.id=e.id.replace('grok',id);e.removeAttribute('onclick');});
            extra.querySelector('.panel-label').textContent=label;
            extra.querySelector('.panel-value').textContent='Paused';
            const launcher=extra.querySelector('.bridge-logo');launcher.disabled=false;
            launcher.innerHTML='<img src="'+image+'" style="width:'+size+'px;height:'+size+'px" alt="'+label+'">';
            if(active){
              extra.querySelector('.toggle').classList.add('on');
              extra.querySelector('.toggle').setAttribute('aria-checked','true');
              extra.querySelector('.dot').className='dot dot-green dot-pulse';
              extra.querySelector('.panel-value').textContent='Active';
            }
            document.getElementById('view-connected').appendChild(extra);
          };
          appendBridge('antigravity','Antigravity','\(antigravityImage)');
          appendBridge('workbuddy','WorkBuddy','\(workbuddyImage)',30,'\(view)'==='workbuddy-hover');
          document.getElementById('grok-launch').classList.remove('launch-error');
          for (const key of ['grok','antigravity','workbuddy']) document.getElementById(key+'-text').style.color='';
          for(const label of document.querySelectorAll('#view-connected>.panel:not(.acct) .panel-label')) label.textContent=label.textContent.replace(/ Bridge$/,'');
          const bridgeList=document.createElement('div');bridgeList.id='bridge-list';
          for(const panel of [...document.querySelectorAll('#view-connected>.panel:not(.acct)')]) bridgeList.appendChild(panel);
          document.getElementById('view-connected').appendChild(bridgeList);
          document.getElementById('claude-launch').classList.remove('launch-error');
          dashboardNotice('claude-launch-feedback');
          \(view=="token-error" ? "document.getElementById('token-input').value='example';tokenFail('invalid_token');document.getElementById('token-input').setSelectionRange(0,0);document.getElementById('token-input').blur();" : "")
          \(view=="connected-launch-error" ? "document.getElementById('claude-launch').classList.add('launch-error');document.getElementById('claude-text').textContent='Open failed';document.getElementById('claude-dot').className='dot dot-error';" : "")
          \(view=="connected-toggle-error" ? "document.getElementById('workbuddy-text').textContent='App not found · Retry';document.getElementById('workbuddy-text').style.color='var(--disconnect-color)';document.getElementById('workbuddy-dot').className='dot dot-error';" : "")
          // The legacy HTML predates recovery actions. Add them only to this
          // offline fixture, in the same viewport as the native controls.
          document.querySelectorAll('.recovery-preview').forEach(e=>e.remove());
          document.querySelector('#view-idle>.btn').style.opacity = '\(view)'==='restore'?'.45':'';
          const preview=(text,y,link)=>{
            let e=document.createElement('div');e.className='recovery-preview';
            e.textContent=text;
            e.style.cssText='position:fixed;z-index:2;left:32px;top:'+y+'px;width:336px;line-height:22px;font-size:12px;text-align:center;color:var('+(link?'--accent1':'--disconnect-color')+')';
            document.body.appendChild(e);
          };
          if ('\(view)'==='device') preview('Back to sign in',387,true);
          if ('\(view)'==='restore') {
            preview('Retry restoring Claude settings',94,true);
            preview('Retry restoring WorkBuddy settings',118,true);
            preview('Restore these settings before signing in.',60,false);
          }
          if ('\(view)'==='provider-phases') {
            setToggle('codex',false);
            for (const [key,value] of [['codex','Preparing… · Cancel'],['antigravity','Restart required'],['workbuddy','Catalog failed · Retry']]) {
              const label=document.getElementById(key+'-text');
              label.textContent=value;
              label.style.color=key==='codex'?'var(--accent1)':'var(--disconnect-color)';
              document.getElementById(key+'-dot').className='dot '+(key==='codex'?'dot-green':'dot-error');
            }
            document.getElementById('antigravity-toggle').classList.add('on');
          } else {
            document.getElementById('codex-text').style.color='';
          }
          if ('\(view)'==='client-update') {
            setToggle('grok',true);
            document.getElementById('grok-launch').classList.add('launch-error');
            for (const [key,value] of [['grok','Unsupported version'],['workbuddy','Check models.json']]) {
              const label=document.getElementById(key+'-text');
              label.textContent=value;
              label.style.color='var(--disconnect-color)';
              document.getElementById(key+'-dot').className='dot dot-error';
            }
          }
          document.getElementById('visual-style')?.remove();
          let style=document.createElement('style');style.id='visual-style';
          style.textContent=`
            *{transition:none!important}
            :root{--dashboard-height:456px;--row-divider:rgba(48,54,61,.22)}
            [data-theme="light"]{--row-divider:rgba(46,139,87,.055)}
            .card{height:456px;max-height:456px;overflow:hidden;padding:20px 32px 0}
            .sub,.footer{display:none!important}
            #view-connected>.acct{height:93px;min-height:93px;margin-top:0;padding:14px 18px 11px}
            #bridge-list{height:260px;margin-top:12px;overflow:hidden;border:0;border-radius:12px;background:var(--panel-bg);box-shadow:inset 0 0 0 1px var(--panel-border)}
            #bridge-list>.panel{height:52px;min-height:52px;margin:0;padding:9px 12px;border:0;border-bottom:1px solid var(--row-divider);border-radius:0;background:transparent}
            #bridge-list>.panel:last-child{border-bottom:0}
            #bridge-list .panel-row{height:32px;margin:0}
            #bridge-list .panel-row-left{gap:12px}
            #bridge-list .panel-label{font-size:12px;font-weight:400;color:var(--muted)}
            #bridge-list .panel-value{font-size:13px;font-weight:500;color:var(--fg)}
            #bridge-list .dot{width:8px;height:8px;margin-right:0}
            #bridge-list .panel-row-left>div>div{gap:8px!important;margin-top:3px!important}
            #bridge-list .bridge-logo{width:32px;height:32px}
            #bridge-list .toggle{width:44px;height:24px}
            .dot-error{background:var(--disconnect-color);box-shadow:0 0 8px rgba(248,81,73,.35)}
            .dx{display:none!important}
          `;
          \(view == "hover" ? "style.textContent+='button.bridge-logo#claude-launch{border-color:var(--btn-hover-border);box-shadow:0 0 20px rgba(88,166,255,.16)}';" : "")
          \(view == "workbuddy-hover" ? "style.textContent+='button.bridge-logo#workbuddy-launch{border-color:var(--btn-hover-border);box-shadow:0 0 20px rgba(88,166,255,.16)}';" : "")
          document.head.appendChild(style);
          document.getAnimations().forEach(a=>{a.pause();a.currentTime=\(phase*1000)});
          window.kobashiRepaintAnim();
          const selectors=['.recovery-preview','.card','.logo','.logo svg','h1','#theme-btn','#view-idle>.btn','#token-teaser','#token-area','#token-input','#token-submit','.err','.err svg','#token-errmsg','.code-box','.code-box>div','.user-code','.btn-copy','.status','.acct','.user-badge','.btn-disconnect','.usage','.usage-row','.usage-label','.usage-num','.usage-num b','.track','#bridge-list','.panel','.panel-row','.panel-label','.panel-value','.bridge-logo','.toggle','.knob','.dot'];
          let metrics={viewport:{width:innerWidth,height:innerHeight,dpr:devicePixelRatio},theme:'\(theme)',view:'\(view)',phase:\(phase),elements:[]};
          const measure=document.createElement('canvas').getContext('2d');metrics.monospace={};for(const font of ['800 32px "SF Mono",Consolas,monospace','bold 32px Menlo','800 32px monospace']){measure.font=font;metrics.monospace[font]=measure.measureText('ABCD-1234').width;}
          for(const selector of selectors) document.querySelectorAll(selector).forEach((e,i)=>{
            const r=e.getBoundingClientRect(),s=getComputedStyle(e);if(r.width===0||r.height===0)return;
            metrics.elements.push({selector,index:i,x:r.x,y:r.y,width:r.width,height:r.height,text:e.innerText,
              style:Object.fromEntries(['fontFamily','fontSize','fontWeight','lineHeight','color','backgroundColor','borderColor','borderWidth','borderRadius','boxShadow','padding','margin','opacity','transform'].map(k=>[k,s[k]]))});
          });
          return JSON.stringify(metrics);
        })()
        """
        web.evaluateJavaScript(script) {value,error in
            if let error {fputs("Reference JS: \(error)\n",stderr);exit(1)}
            let filename="reference-\(view)-\(theme)"
            try! (value as! String).write(to:self.output.appendingPathComponent(filename+".json"),atomically:true,encoding:.utf8)
            DispatchQueue.main.asyncAfter(deadline:.now()+0.12) {
                let config=WKSnapshotConfiguration();config.rect=NSRect(x:0,y:0,width:400,height:456);config.snapshotWidth=400
                self.web.takeSnapshot(with:config){ image,error in
                    guard let image,let tiff=image.tiffRepresentation,let bitmap=NSBitmapImageRep(data:tiff),let png=bitmap.representation(using:.png,properties:[:]) else {fputs("Reference snapshot: \(String(describing:error))\n",stderr);exit(1)}
                    try! png.write(to:self.output.appendingPathComponent(filename+".png"))
                    print(filename);self.index+=1;self.next()
                }
            }
        }
    }
}
let app=NSApplication.shared
let reference=Reference()
app.delegate=reference
DispatchQueue.main.asyncAfter(deadline:.now()+30){fputs("Reference timed out\n",stderr);exit(1)}
app.run()
