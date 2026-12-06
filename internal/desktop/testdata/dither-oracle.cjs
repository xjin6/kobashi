// Development oracle only. Evaluate the retained HTML's actual canvas closure
// with a deterministic clock; stdout is the dither-v243.json fixture. Native
// builds embed neither this script nor a JavaScript runtime.
const fs = require('node:fs');
const path = require('node:path');
const vm = require('node:vm');
const html = fs.readFileSync(path.join(__dirname, '../../../assets/ui.html'), 'utf8');
const start = html.lastIndexOf('(function(){');
const script = html.slice(start, html.indexOf('</script>', start));
const fixtures = [];
for (const dark of [false, true]) for (const paused of [false, true]) for (const frames of [0, 25, 100]) {
  let callback, dots = [], fill;
  const context = {
    setTransform() {}, clearRect() { dots = []; },
    set fillStyle(value) { fill = value; },
    fillRect(x, y) {
      const match = /rgba\((\d+),(\d+),(\d+),([.\d]+)\)/.exec(fill);
      dots.push({ X: x, Y: y, RGB: (+match[1] << 16) | (+match[2] << 8) | +match[3], Alpha: +match[4] });
    },
  };
  const canvas = { getContext: () => context, getBoundingClientRect: () => ({ width: 336, height: 64 }) };
  const host = { querySelector: () => canvas, getAttribute: () => paused ? 'paused' : 'active', setAttribute() {} };
  const colors = dark
    ? { '--muted': '#8b949e', '--accent1': '#58a6ff', '--accent2': '#a371f7' }
    : { '--muted': '#5a6e5a', '--accent1': '#15803d', '--accent2': '#0891b2' };
  const scope = {
    document: { getElementById: id => id === 'dx' ? host : canvas, documentElement: {}, hidden: false, addEventListener() {} },
    window: { devicePixelRatio: 1, matchMedia: () => ({ matches: false }), addEventListener() {} },
    matchMedia: () => ({ matches: false }), getComputedStyle: () => ({ getPropertyValue: key => colors[key] }),
    requestAnimationFrame: fn => { callback = fn; return 1; }, cancelAnimationFrame() {},
  };
  vm.runInNewContext(script, scope);
  scope.window.kobashiRepaintAnim();
  if (!paused) for (let frame = 1; frame <= frames; frame++) callback(frame * 50);
  fixtures.push({ Dark: dark, Paused: paused, Seconds: frames * .05, Dots: dots });
}
process.stdout.write(JSON.stringify(fixtures) + '\n');
