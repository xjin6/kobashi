#!/usr/bin/env node
"use strict";

// Development-only rasterization of the exact retained UI SVG geometry.
// Native applications embed only the resulting PNG alpha templates and tint
// them with platform drawing APIs. They do not execute Node or an SVG engine.
// Requires rsvg-convert (librsvg); no browser or AI-generated asset is involved.
//
// node scripts/theme-icon-assets.cjs --check  # read-only, also the default
// node scripts/theme-icon-assets.cjs --write  # explicit asset regeneration

const fs = require("node:fs");
const path = require("node:path");
const { execFileSync } = require("node:child_process");
const { randomUUID } = require("node:crypto");
const root = path.resolve(__dirname, "..");
const args = process.argv.slice(2);
if (args.length > 1 || (args.length && !["--check", "--write", "--help"].includes(args[0]))) {
  console.error("Usage: node scripts/theme-icon-assets.cjs [--check|--write|--help]");
  process.exitCode = 2;
} else if (args[0] === "--help") {
  console.log("Extract sunSVG/moonSVG from assets/ui.html and rasterize 128×128 white alpha templates with rsvg-convert.");
  console.log("--check (default) verifies SVG/PNG bytes without changing files; --write explicitly regenerates both assets.");
} else {
  try {
    const html = fs.readFileSync(path.join(root, "assets", "ui.html"), "utf8");
    let changed = false;
    for (const name of ["sun", "moon"]) {
      const symbol = name + "SVG";
      const match = html.match(new RegExp("const " + symbol + "='([^']+)';"));
      if (!match) throw new Error("Missing original " + symbol + " in assets/ui.html");
      const svg = Buffer.from('<svg xmlns="http://www.w3.org/2000/svg" width="128" height="128" viewBox="0 0 16 16" fill="#ffffff">\n' +
        '  <!-- Exact geometry from assets/ui.html: ' + symbol + '. Native alpha template. -->\n  ' + match[1] + '\n</svg>\n');
      const png = execFileSync("rsvg-convert", ["--format", "png", "--width", "128", "--height", "128"], {
        input: svg, maxBuffer: 4 * 1024 * 1024, stdio: ["pipe", "pipe", "inherit"],
      });
      if (png.length < 26 || png.readUInt32BE(16) !== 128 || png.readUInt32BE(20) !== 128 || png[25] !== 6) {
        throw new Error("Expected a 128×128 RGBA PNG for " + name);
      }
      for (const [extension, content] of [["svg", svg], ["png", png]]) {
        const filename = path.join(root, "assets", "theme-" + name + "." + extension);
        let existing;
        try { existing = fs.readFileSync(filename); }
        catch (error) { if (error.code !== "ENOENT") throw error; }
        if (existing?.equals(content)) continue;
        changed = true;
        if (args[0] !== "--write") {
          console.error("Asset differs from original SVG geometry: " + path.relative(root, filename));
          process.exitCode = 1;
          continue;
        }
        const temporary = filename + "." + randomUUID() + ".tmp";
        try {
          fs.writeFileSync(temporary, content, { flag: "wx" });
          fs.renameSync(temporary, filename);
        } finally {
          try { fs.unlinkSync(temporary); }
          catch (error) { if (error.code !== "ENOENT") throw error; }
        }
      }
      console.log(`theme-${name}: 128×128 RGBA, ${png.length} PNG bytes, original ${symbol} path preserved.`);
    }
    if (!changed) console.log("Both native theme templates match the retained UI geometry; no files changed.");
    else if (args[0] !== "--write") console.error("Inspect source changes before explicitly regenerating with --write.");
  } catch (error) {
    console.error(error.message);
    process.exitCode = 1;
  }
}
