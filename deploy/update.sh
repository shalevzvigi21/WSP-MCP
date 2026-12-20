#!/usr/bin/env bash
# עדכון קוד בשרת: מושך את הענף ומעלה מחדש. אינו נוגע ב-.env וב-data/.
set -euo pipefail
cd "$(dirname "$0")/.."
git fetch origin
git merge --ff-only "origin/$(git rev-parse --abbrev-ref HEAD)"
FILES="-f docker-compose.yml"; mountpoint -q /srv/allwork/data 2>/dev/null && [ -e docker-compose.luks.yml ] && FILES="$FILES -f docker-compose.luks.yml"
docker compose $FILES up -d --build
docker compose $FILES ps
