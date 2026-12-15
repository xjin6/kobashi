// Development and CI only. Compare the artifacts with this checkout as well
// as with each other. A checksum list alone cannot establish that relationship.
const assert = require('node:assert/strict');
const crypto = require('node:crypto');
const fs = require('node:fs');
const path = require('node:path');
const sha = bytes => crypto.createHash('sha256').update(bytes).digest('hex');

function zipEntries(data) {
  assert(Buffer.isBuffer(data), 'ZIP input must be a Buffer');
  const first = Math.max(0, data.length - 65557);
  let eocd = -1;
  for (let offset = data.length - 22; offset >= first; offset--) {
    if (data.readUInt32LE(offset) === 0x06054b50) {
      eocd = offset;
      break;
    }
  }
  assert(eocd >= 0, 'ZIP end-of-central-directory record is missing');
  const count = data.readUInt16LE(eocd + 10);
  const directorySize = data.readUInt32LE(eocd + 12);
  const directoryOffset = data.readUInt32LE(eocd + 16);
  assert(directoryOffset + directorySize <= eocd, 'ZIP central directory is outside the archive');
  const entries = [];
  let offset = directoryOffset;
  for (let index = 0; index < count; index++) {
    assert.equal(data.readUInt32LE(offset), 0x02014b50, 'ZIP central-directory entry is invalid');
    const flags = data.readUInt16LE(offset + 8);
    const method = data.readUInt16LE(offset + 10);
    const size = data.readUInt32LE(offset + 24);
    const nameLength = data.readUInt16LE(offset + 28);
    const extraLength = data.readUInt16LE(offset + 30);
    const commentLength = data.readUInt16LE(offset + 32);
    assert.equal(flags & 1, 0, 'ZIP installer must not be encrypted');
    assert(method === 0 || method === 8, 'ZIP installer uses an unsupported compression method');
    const name = data.subarray(offset + 46, offset + 46 + nameLength).toString('utf8');
    entries.push({name, size});
    offset += 46 + nameLength + extraLength + commentLength;
  }
  assert.equal(offset, directoryOffset + directorySize, 'ZIP central-directory size is inconsistent');
  return entries;
}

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
  for (const [target, arch, file] of [['darwin','arm64','Kobashi_Mac.zip'], ['windows','amd64','Kobashi_Windows.zip']]) {
    const record = JSON.parse(fs.readFileSync(path.join(records, 'last-native-' + target + '-build.json')));
    const data = fs.readFileSync(path.join(installers, file));
    assert(data.length > 0);
    const entries = zipEntries(data);
    if (target === 'windows') {
      assert.deepEqual(entries.map(entry => entry.name), ['Kobashi.exe']);
      assert(entries[0].size > 0, 'Windows ZIP contains an empty executable');
    } else {
      assert(entries.some(entry => entry.name.startsWith('Kobashi.app/')), 'Mac ZIP does not contain Kobashi.app');
    }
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
module.exports = {verifyPair, snapshot, zipEntries};
if (require.main === module) {
  const ci = process.env.GITHUB_ACTIONS === 'true';
  console.log(verifyPair(process.cwd(), ci ? 'release-assets' : 'dist', ci ? 'release-records' : 'output', ci && process.env));
}
