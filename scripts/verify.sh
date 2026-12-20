#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
(cd bridge && gofmt -l . | (! grep .) && go vet ./... && go test ./...)
(cd mcp && uv run pytest -q)
echo "הכול עבר"
