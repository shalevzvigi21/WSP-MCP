#!/usr/bin/env bash
# חבילת MCP ל-Windows עם הגרסה בשם הקובץ: dist/allwork-mcp-v<גרסה>-<commit>.zip
set -euo pipefail
cd "$(dirname "$0")/.."
VER="$(tr -d '[:space:]' < VERSION)"; COMMIT="$(git rev-parse --short HEAD)"
DIRTY=""; git diff --quiet && git diff --cached --quiet || DIRTY="-dirty"
TAG="v${VER}-${COMMIT}${DIRTY}"; OUT="dist/mcp-$TAG"; rm -rf "$OUT"; mkdir -p "$OUT"
cp mcp/server.py mcp/pyproject.toml mcp/uv.lock scripts/windows/setup-mcp.ps1 scripts/windows/setup-mcp.bat scripts/windows/README-MCP-HE.txt "$OUT/"
echo "$TAG" > "$OUT/VERSION.txt"
ZIP="dist/allwork-mcp-${TAG}.zip"; rm -f "$ZIP"; ZIPABS="$(pwd)/$ZIP"
(cd "$OUT" && python3 -c "
import zipfile,os,sys
z=zipfile.ZipFile(sys.argv[1],'w',zipfile.ZIP_DEFLATED)
for f in sorted(os.listdir('.')): z.write(f)
" "$ZIPABS")
echo "$ZIP"
