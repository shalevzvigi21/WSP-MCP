#!/usr/bin/env bash
# בונה חבילת Windows עם הגרסה בשם הקובץ: dist/allwork-windows-v<גרסה>-<commit>.zip
# בתוכה: bridge-v<גרסה>.exe ו-VERSION.txt. מעלים את VERSION בכל שינוי שמגיע למשתמש.
set -euo pipefail
cd "$(dirname "$0")/.."
VER="$(tr -d '[:space:]' < VERSION)"
COMMIT="$(git rev-parse --short HEAD)"
DIRTY=""; git diff --quiet && git diff --cached --quiet || DIRTY="-dirty"
TAG="v${VER}-${COMMIT}${DIRTY}"
OUT="dist/pkg-$TAG"; rm -rf "$OUT"; mkdir -p "$OUT"
(cd bridge && CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -ldflags "-s -w -X main.version=${TAG}" -o "../$OUT/bridge-v${VER}.exe" .)
cp scripts/windows/setup-windows.ps1 scripts/windows/start.bat scripts/windows/install-shared.ps1 scripts/windows/install-shared.bat scripts/windows/uninstall-shared.ps1 scripts/windows/uninstall-shared.bat scripts/windows/README-HE.txt .env.example "$OUT/"
echo "$TAG" > "$OUT/VERSION.txt"
ZIP="dist/allwork-windows-${TAG}.zip"; rm -f "$ZIP"
ZIPABS="$(pwd)/$ZIP"
(cd "$OUT" && python3 -c "
import zipfile,os,sys
z=zipfile.ZipFile(sys.argv[1],'w',zipfile.ZIP_DEFLATED)
for f in sorted(os.listdir('.')): z.write(f)
" "$ZIPABS")
echo "$ZIP"
