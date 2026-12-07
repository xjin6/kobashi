# Legacy v2.4.3 reference

This directory preserves the JavaScript implementation and behavioral tests from
Kobashi v2.4.3 (baseline commit `52b60cc`). It is a development oracle for the
native Go/Cocoa/Win32 implementation.

The files here are not included in native Windows or macOS packages and are not
the current application entry point. Production source lives in `cmd/`,
`internal/`, and `macos/`. Shared fixtures in the repository's `scripts/`
directory may still import these modules to compare native behavior with the
published v2.4.3 baseline.

The archived packaging and desktop-launch scripts under `legacy/scripts/` are
kept for source archaeology and are not supported build entry points after the
directory move. Use `go run ./cmd/build` and the current native tests instead.
Only the curated parity fixtures imported by the root `scripts/` directory are
maintained as executable legacy oracles.
