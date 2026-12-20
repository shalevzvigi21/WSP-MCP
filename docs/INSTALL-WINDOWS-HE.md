# התקנה ב-Windows, צעד אחר צעד

**לפני שמתחילים:** המספר החדש של וואטסאפ ביזנס פעיל בטלפון. אל תסרוק מהוואטסאפ האישי.

1. התקן Go (go.dev/dl), Python ו-uv (`winget install astral-sh.uv`), ו-Git.
2. הורד את הפרויקט, ובתיקייה שלו: `copy .env.example .env`.
3. ב-`.env` מלא `EXPECTED_PHONE` (ספרות בלבד, בפורמט בינלאומי, למשל 9725XXXXXXXX). את `ANTHROPIC_API_KEY` השאר ריק בשלב הראשון.
4. **בדיקה בלי וואטסאפ:** הוסף `MODE=mock` ל-`.env`, הרץ `scripts\start-bridge.ps1`, ופתח `http://127.0.0.1:8765/login`. הטוקן נמצא ב-`data\token`.
5. **חיבור אמיתי:** הסר את `MODE=mock` והרץ שוב. יופיע קוד QR. בטלפון: WhatsApp Business ← הגדרות ← מכשירים מקושרים ← קישור מכשיר.
6. הגדר אנשי קשר דרך Claude (`set_contact_profile`). הכול מתחיל כ"טיוטה בלבד".
7. **חיבור ל-Claude Desktop:** הוסף ל-`claude_desktop_config.json` את בלוק ה-MCP מה-README. להסרת יכולת הכתיבה הוסף `"--read-only"` ל-args.
8. **ריצה ברקע:** `scripts\install-task.ps1` כמנהל. הגשר יעלה בכניסה למחשב. שים לב: זה עדיין דורש מחשב דלוק. לריצה בלי המחשב ראה DEPLOY.md (VPS).
9. אם הוצג "נדרש צימוד מחדש": הפעל את הגשר שוב וסרוק QR חדש.
