// Developer-only oracle: re-evaluate the fixture inputs against the preserved
// v2.4.3 JavaScript implementation. This is never included in native packages.
const fs = require('node:fs');
const path = require('node:path');
const { once } = require('node:events');
const { createHash } = require('node:crypto');
const root = path.resolve(__dirname, '..');
const modules = ['codex-config', 'codex-model-catalog', 'codex-request-compat'];
const methods = Object.assign({}, ...modules.map(name => require('../legacy/lib/' + name)));
const { createResponsesSseNormalizer } = require('../legacy/lib/responses-sse-normalizer');
function revive(v) {
  if (v && v.type === 'Buffer' && Array.isArray(v.data)) return Buffer.from(v.data);
  if (Array.isArray(v)) return v.map(revive);
  if (v && typeof v === 'object') return Object.fromEntries(Object.entries(v).map(([k, x]) => [k, revive(x)]));
  return v;
}
async function main() {
  const destination = path.join(root, 'internal/bridge/testdata/parity.json');
  const fixtures = JSON.parse(fs.readFileSync(destination, 'utf8'));
  for (const fixture of fixtures) {
    const args = revive(structuredClone(fixture.args));
    if (fixture.operation === 'responsesSSE') {
      const transform = createResponsesSseNormalizer();
      let result = '';
      transform.setEncoding('utf8');
      transform.on('data', chunk => result += chunk);
      transform.end(args[0]);
      await once(transform, 'end');
      fixture.expected = result;
    } else {
      if (typeof methods[fixture.operation] !== 'function') throw new Error('Unknown oracle operation ' + fixture.operation);
      fixture.expected = methods[fixture.operation](...args);
    }
  }
  fs.writeFileSync(destination, JSON.stringify(fixtures, null, 2) + '\n');
  const sources = [...modules, 'responses-sse-normalizer', 'codex-service-tier', 'codex-image-mcp'];
  const metadata = { baseline: 'v2.4.3', sourceCommit: '52b60cc', cases: fixtures.length,
    sources: Object.fromEntries(sources.map(name => {
      const file = 'legacy/lib/' + name + '.js';
      return [file, createHash('sha256').update(fs.readFileSync(path.join(root, file))).digest('hex')];
    })) };
  fs.writeFileSync(path.join(root, 'internal/bridge/testdata/parity-source.json'), JSON.stringify(metadata, null, 2) + '\n');
  console.log('Refreshed ' + fixtures.length + ' fixture expectations from the v2.4.3 reference.');
}
main().catch(error => { console.error(error); process.exitCode = 1; });
