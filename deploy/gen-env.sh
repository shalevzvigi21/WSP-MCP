#!/usr/bin/env bash
# יוצר .env בשרת (או מקומית) עם MCP_TOKEN אקראי. את ANTHROPIC_API_KEY מוסיפים ידנית ואף פעם לא בצ'אט.
set -euo pipefail
cd "$(dirname "$0")/.."
[ -e .env ] && { echo ".env כבר קיים. לא דורס."; exit 1; }
read -rp "מספר העוזר (ספרות בלבד, בפורמט בינלאומי): " PHONE
read -rp "דומיין שמצביע לשרת (למשל assistant.example.com): " HOST
[[ "$PHONE" =~ ^[0-9]{10,15}$ ]] || { echo "מספר לא תקין"; exit 1; }
[[ "$HOST" =~ ^[a-z0-9.-]+\.[a-z]{2,}$ ]] || { echo "דומיין לא תקין"; exit 1; }
umask 077
cat > .env <<EOC
EXPECTED_PHONE=$PHONE
APP_UID=$(id -u)
MCP_PUBLIC_HOST=$HOST
MCP_TOKEN=$(openssl rand -hex 32)
READ_ONLY=1
ANTHROPIC_API_KEY=
CLAUDE_MODEL=claude-sonnet-5-5
API_KINDS=חבר,משפחה,עבודה
DAILY_CAP=60
PER_MINUTE=20
EOC
echo "נוצר .env (הרשאות 600, מצב READ_ONLY=1)."
echo "ה-MCP_TOKEN נמצא בקובץ. לעולם לא מדביקים אותו בצ'אט."
echo "להפעלת שליחה: ערוך .env, הסר READ_ONLY=1 והוסף ANTHROPIC_API_KEY בעצמך (nano .env)."
