#!/usr/bin/env bash
# אופציונלי: תיקיית data/ בתוך קובץ מוצפן LUKS (הסשן וההודעות מוצפנים כשהשרת כבוי או כשמישהו מעתיק את הדיסק).
# המחיר: אחרי כל אתחול של השרת צריך להזין ביד סיסמה (deploy/unlock.sh), והמערכת לא עולה לבד.
# שימוש (כ-root, פעם אחת):  bash luks-data.sh [גודל, ברירת מחדל 2G]
set -euo pipefail
[ "$(id -u)" = 0 ] || { echo "יש להריץ כ-root"; exit 1; }
IMG=/srv/allwork.img; MNT=/srv/allwork/data; SIZE="${1:-2G}"
[ -e "$IMG" ] && { echo "$IMG כבר קיים"; exit 1; }
fallocate -l "$SIZE" "$IMG"; chmod 600 "$IMG"
cryptsetup luksFormat "$IMG"            # תתבקש לבחור סיסמה. שמור אותה במנהל סיסמאות
cryptsetup open "$IMG" allwork_data
mkfs.ext4 -q /dev/mapper/allwork_data
mkdir -p "$MNT"; mount /dev/mapper/allwork_data "$MNT"
chown allwork:allwork "$MNT"; chmod 700 "$MNT"
echo "מוכן. מעכשיו מפעילים עם: docker compose -f docker-compose.yml -f docker-compose.luks.yml up -d"
