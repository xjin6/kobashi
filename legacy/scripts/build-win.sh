#!/bin/bash
set -euo pipefail
cd "$(dirname "$0")/.."
exec go run ./cmd/build -target windows "$@"
