#!/usr/bin/env node
"use strict";

// Reproducible development oracle for the native Claude/Grok migration.
// The original generator contains synthetic inputs and invokes the retained
// v2.4.3 legacy/lib/claude-{routes,input,output,web-search,web-search-result}.js and
// legacy/lib/grok-{gateway,desktop}.js implementations. It does not read expected Go
// results or the existing fixture file. JavaScript is never a release runtime.
//
// node scripts/service-parity-fixtures.cjs --check  # read-only; also the default
// node scripts/service-parity-fixtures.cjs --write  # explicit fixture refresh

const fs = require("node:fs");
const path = require("node:path");
const { execFileSync } = require("node:child_process");
const { randomUUID } = require("node:crypto");

const root = path.resolve(__dirname, "..");
const generator = path.join(root, "internal", "bridge", "testdata", "generate-service-parity.cjs");
const fixture = path.join(root, "internal", "bridge", "testdata", "service-parity.json");
const args = process.argv.slice(2);
if (args.length > 1 || (args.length && !["--check", "--write", "--help"].includes(args[0]))) {
  console.error("Usage: node scripts/service-parity-fixtures.cjs [--check|--write|--help]");
  process.exitCode = 2;
} else if (args[0] === "--help") {
  console.log("Generate 88 Claude/Grok parity cases from the retained v2.4.3 JavaScript implementations.");
  console.log("--check (default): compare with service-parity.json without changing any file.");
  console.log("--write: explicitly refresh service-parity.json from the JavaScript oracle.");
} else {
  try {
    const generated = execFileSync(process.execPath, [generator], {
      cwd: root,
      encoding: "utf8",
      maxBuffer: 16 * 1024 * 1024,
      stdio: ["ignore", "pipe", "inherit"],
    });
    const cases = JSON.parse(generated);
    if (!Array.isArray(cases) || cases.length === 0) throw new Error("The JavaScript oracle returned no cases.");
    let existing = null;
    try { existing = fs.readFileSync(fixture, "utf8"); }
    catch (error) { if (error.code !== "ENOENT") throw error; }
    if (args[0] === "--write") {
      if (existing !== generated) {
        const temporary = path.join(path.dirname(fixture), ".service-parity." + randomUUID() + ".tmp");
        try {
          fs.writeFileSync(temporary, generated, { encoding: "utf8", flag: "wx" });
          fs.renameSync(temporary, fixture);
        } finally {
          try { fs.unlinkSync(temporary); }
          catch (error) { if (error.code !== "ENOENT") throw error; }
        }
        console.log(`Updated ${cases.length} service parity cases from the retained v2.4.3 JavaScript oracle.`);
      } else {
        console.log(`Unchanged: ${cases.length} service parity cases already match the JavaScript oracle.`);
      }
    } else if (existing !== generated) {
      console.error("Service parity fixtures differ from the retained JavaScript oracle.");
      console.error("Inspect the source changes, then explicitly run --write if the new behavior is intended.");
      process.exitCode = 1;
    } else {
      console.log(`Verified ${cases.length} service parity cases against the retained v2.4.3 JavaScript oracle; no files changed.`);
    }
  } catch (error) {
    console.error(error.message);
    process.exitCode = 1;
  }
}
