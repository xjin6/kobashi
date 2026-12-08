// Reproducible, isolated native / v2.4.3 WebKit comparison. No live bridge or credentials.
const fs=require('node:fs'),os=require('node:os'),path=require('node:path'),{spawnSync}=require('node:child_process');
const root=path.resolve(__dirname,'../..');
const output=path.resolve(process.argv[2]||path.join(root,'output','visual-parity'));
const scratch=fs.mkdtempSync(path.join(os.tmpdir(),'kobashi-visual-'));
const phase='1.25';
function run(program,args,env={}){const r=spawnSync(program,args,{cwd:root,env:{...process.env,...env},stdio:'inherit',timeout:120000});if(r.error)throw r.error;if(r.status!==0)throw Error(program+' exited '+r.status);}
try{
  fs.mkdirSync(output,{recursive:true});
  const ref=path.join(scratch,'reference');
  run('xcrun',['swiftc','-framework','Cocoa','-framework','WebKit',path.join(__dirname,'visual-reference.swift'),'-o',ref]);
  run(ref,[path.join(root,'assets'),output,phase]);
  if(process.argv.includes('--reference-only')) process.exitCode=0;
  else {
    const bundle=path.join(scratch,'Kobashi Visual Test.app','Contents');
    fs.mkdirSync(path.join(bundle,'MacOS'),{recursive:true});fs.mkdirSync(path.join(bundle,'Resources'),{recursive:true});
    for(const asset of ['github.png','claude.png','codex.png','codex-menu.png','grok.png','antigravity.png','workbuddy.png','theme-sun.png','theme-moon.png','native-messages.json'])fs.copyFileSync(path.join(root,'assets',asset),path.join(bundle,'Resources',asset));
    fs.writeFileSync(path.join(bundle,'Info.plist'),'<?xml version="1.0"?><plist version="1.0"><dict><key>CFBundleExecutable</key><string>visual</string><key>CFBundleIdentifier</key><string>com.xjin6.kobashi.visual-test</string><key>CFBundlePackageType</key><string>APPL</string></dict></plist>');
    const source=fs.readFileSync(path.join(root,'macos','main.swift'),'utf8').split('\nlet app = NSApplication.shared\n')[0]+'\n'+fs.readFileSync(path.join(__dirname,'visual-native.swift'),'utf8');
    const main=path.join(scratch,'main.swift');fs.writeFileSync(main,source);
    run('xcrun',['swiftc','-O','-framework','Cocoa',main,'-o',path.join(bundle,'MacOS','visual')]);
    run(path.join(bundle,'MacOS','visual'),[output,phase,...(process.argv.includes('--fonts')?['--fonts']:[]),...(process.argv.includes('--label-editor')?['--label-editor']:[])]);
  }
}finally{fs.rmSync(scratch,{recursive:true,force:true});}
