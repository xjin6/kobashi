const {test} = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const crypto = require('node:crypto');
const {verifyPair, snapshot, zipEntries} = require('./check-native-pair.cjs');

function storedZip(name, contents) {
  const file = Buffer.from(contents);
  const filename = Buffer.from(name);
  const local = Buffer.alloc(30 + filename.length + file.length);
  local.writeUInt32LE(0x04034b50, 0);
  local.writeUInt16LE(20, 4);
  local.writeUInt32LE(file.length, 18);
  local.writeUInt32LE(file.length, 22);
  local.writeUInt16LE(filename.length, 26);
  filename.copy(local, 30);
  file.copy(local, 30 + filename.length);
  const central = Buffer.alloc(46 + filename.length);
  central.writeUInt32LE(0x02014b50, 0);
  central.writeUInt16LE(20, 4);
  central.writeUInt16LE(20, 6);
  central.writeUInt32LE(file.length, 20);
  central.writeUInt32LE(file.length, 24);
  central.writeUInt16LE(filename.length, 28);
  filename.copy(central, 46);
  const end = Buffer.alloc(22);
  end.writeUInt32LE(0x06054b50, 0);
  end.writeUInt16LE(1, 8);
  end.writeUInt16LE(1, 10);
  end.writeUInt32LE(central.length, 12);
  end.writeUInt32LE(local.length, 16);
  return Buffer.concat([local, central, end]);
}

test('paired releases reject mixed sources, versions, architectures, commits, missing host checks and replaced artifacts', t => {
  const root = fs.mkdtempSync(path.join(require('node:os').tmpdir(),'kobashi-pair-'));
  t.after(() => fs.rmSync(root, {recursive:true, force:true}));
  const put = (name, value) => fs.writeFileSync(path.join(root,name),value);
  for (const dir of ['cmd','internal','macos','assets']) fs.mkdirSync(path.join(root,dir));
  for (const file of ['go.mod','go.sum','cmd/main.go']) put(file, 'fixture');
  put('package.json', '{"version":"3.2.1"}');
  const sources = snapshot(root);
  const ci = {GITHUB_SHA:'a'.repeat(40),GITHUB_RUN_ID:'456'};
  const verify = () => verifyPair(root,root,root,ci);
  let win;
  for (const [target,architecture,file,entry] of [['darwin','arm64','Kobashi_Mac.zip','Kobashi.app/Contents/MacOS/kobashi'],['windows','amd64','Kobashi_Windows.zip','Kobashi.exe']]) {
    const artifact = storedZip(entry, file);
    put(file, artifact);
    win = {target,architecture,file,architectures:[architecture],commit:ci.GITHUB_SHA,workflowRun:'456',
      runtimeSelfTest:true,host:target+'/'+architecture,version:'3.2.1',native:true,product:'Kobashi',
      bytes:artifact.length,sha256:crypto.createHash('sha256').update(artifact).digest('hex'),sources,
      sourceDigest:'c'.repeat(64),sourceUnchangedDuringBuild:true};
    put('last-native-'+target+'-build.json',JSON.stringify(win));
  }
  assert.equal(verify().version,'3.2.1');
  for (const patch of [{sources:{}},{version:'4.0.0'},{architecture:'arm64'},{commit:'b'.repeat(40)},
    {runtimeSelfTest:false},{sourceDigest:'d'.repeat(64)},{workflowRun:'900'}]) {
    put('last-native-windows-build.json',JSON.stringify({...win,...patch}));
    assert.throws(verify);
  }
  put('last-native-windows-build.json',JSON.stringify(win));
  put('Kobashi_Windows.zip','wrong bytes');
  assert.throws(verify);
});

test('Windows release ZIP contains exactly the executable', () => {
  assert.deepEqual(zipEntries(storedZip('Kobashi.exe', 'binary')), [{name:'Kobashi.exe',size:6}]);
  assert.throws(() => zipEntries(Buffer.from('not a zip')));
});
