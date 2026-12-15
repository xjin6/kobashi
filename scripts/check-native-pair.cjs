// Development and CI only. Compare the artifacts with this checkout as well
// as with each other. A checksum list alone cannot establish that relationship.
const assert = require('node:assert/strict');
const crypto = require('node:crypto');
const fs = require('node:fs');
const path = require('node:path');
const sha = bytes => crypto.createHash('sha256').update(bytes).digest('hex');

function snapshot(root) {
  const records = {};
  function add(rel) {
    const full = path.join(root, rel);
    const stat = fs.lstatSync(full);
    if (stat.isDirectory()) {
      for (const name of fs.readdirSync(full)) add(rel + '/' + name);
    } else {
      assert(stat.isFile(), 'Build input must be a regular file');
      records[rel] = sha(fs.readFileSync(full));
    }
  }
  for (const entry of ['go.mod', 'go.sum', 'package.json', 'cmd', 'internal', 'macos', 'assets']) add(entry);
  return records;
}

function verifyPair(root, installers, records, ci) {
  const {version} = JSON.parse(fs.readFileSync(path.join(root,'package.json')));
  assert.match(version, /^\d+\.\d+\.\d+$/);
  const sources = snapshot(root);
  let first;
  for (const [target, arch, file] of [['darwin','arm64','Kobashi-macOS.zip'], ['windows','amd64','Kobashi.exe']]) {
    const record = JSON.parse(fs.readFileSync(path.join(records, 'last-native-' + target + '-build.json')));
    const data = fs.readFileSync(path.join(installers, file));
    assert(data.length > 0);
    for (const [key, value] of Object.entries({product:'Kobashi', native:true, version, target, file,
      architecture:arch, architectures:[arch], bytes:data.length, sha256:sha(data), sourceUnchangedDuringBuild:true})) {
      assert.deepEqual(record[key], value, target + ' mismatched ' + key);
    }
    assert.deepEqual(record.sources, sources, target + ' does not match the checked out inputs');
    assert.match(record.sourceDigest, /^[a-f0-9]{64}$/);
    if (first) assert.equal(record.sourceDigest, first.sourceDigest);
    if (ci) {
      assert.match(ci.GITHUB_SHA, /^[a-f0-9]{40}$/);
      assert.match(ci.GITHUB_RUN_ID, /^\d+$/);
      assert.equal(record.commit, ci.GITHUB_SHA);
      assert.equal(record.workflowRun, ci.GITHUB_RUN_ID);
      assert.equal(record.runtimeSelfTest, true);
      assert.equal(record.host, target + '/' + arch);
    } else {
      assert.equal(record.pairedLocalBuild, true, 'Use go run ./cmd/build -target all');
      if (first) assert.equal(record.createdUTC, first.createdUTC);
    }
    first = record;
  }
  return {version, sourceDigest:first.sourceDigest};
}
module.exports = {verifyPair, snapshot};
if (require.main === module) {
  const ci = process.env.GITHUB_ACTIONS === 'true';
  console.log(verifyPair(process.cwd(), ci ? 'release-assets' : 'dist', ci ? 'release-records' : 'output', ci && process.env));
}
