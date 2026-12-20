#!/usr/bin/env bash
# אחרי אתחול שרת במצב LUKS: פותח את הדיסק, ואז מעלה את המערכת. הרצה כ-root מתוך תיקיית הפרויקט.
set -euo pipefail
cd "$(dirname "$0")/.."
cryptsetup status allwork_data >/dev/null 2>&1 || cryptsetup open /srv/allwork.img allwork_data
mountpoint -q /srv/allwork/data || mount /dev/mapper/allwork_data /srv/allwork/data
sudo -u allwork docker compose -f docker-compose.yml -f docker-compose.luks.yml up -d
