const {test} = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const crypto = require('node:crypto');
const {verifyPair, snapshot} = require('./check-native-pair.cjs');

test('paired releases reject mixed sources, versions, architectures, commits, missing host checks and replaced artifacts', t => {
  const root = fs.mkdtempSync(path.join(require('node:os').tmpdir(),'kobashi-pair-'));
  t.after(() => fs.rmSync(root, {recursive:true, force:true}));
  const put = (name, value) => fs.writeFileSync(path.join(root,name),value);
  for (const dir of ['cmd','internal','macos','assets']) fs.mkdirSync(path.join(root,dir));
  for (const file of ['go.mod','go.sum','cmd/main.go']) put(file, 'fixture');
  put('package.json', '{"version":"3.2.0"}');
  const sources = snapshot(root);
  const ci = {GITHUB_SHA:'a'.repeat(40),GITHUB_RUN_ID:'456'};
  const verify = () => verifyPair(root,root,root,ci);
  let win;
  for (const [target,architecture,file] of [['darwin','arm64','Kobashi-macOS.zip'],['windows','amd64','Kobashi.exe']]) {
    put(file, file);
    win = {target,architecture,file,architectures:[architecture],commit:ci.GITHUB_SHA,workflowRun:'456',
      runtimeSelfTest:true,host:target+'/'+architecture,version:'3.2.0',native:true,product:'Kobashi',
      bytes:file.length,sha256:crypto.createHash('sha256').update(file).digest('hex'),sources,
      sourceDigest:'c'.repeat(64),sourceUnchangedDuringBuild:true};
    put('last-native-'+target+'-build.json',JSON.stringify(win));
  }
  assert.equal(verify().version,'3.2.0');
  for (const patch of [{sources:{}},{version:'4.0.0'},{architecture:'arm64'},{commit:'b'.repeat(40)},
    {runtimeSelfTest:false},{sourceDigest:'d'.repeat(64)},{workflowRun:'900'}]) {
    put('last-native-windows-build.json',JSON.stringify({...win,...patch}));
    assert.throws(verify);
  }
  put('last-native-windows-build.json',JSON.stringify(win));
  put('Kobashi.exe','wrong bytes');
  assert.throws(verify);
});
