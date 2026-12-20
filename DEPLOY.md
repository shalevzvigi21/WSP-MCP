# מעבר לשימוש אמיתי (פעם אחת, צעד אחד בכל פעם, באישור שליו)
1. **בדיקת QR מקומית (Windows):** `.env` עם `EXPECTED_PHONE`; `scripts\start-bridge.ps1`; סריקה מ-WhatsApp Business ← מכשירים מקושרים. בלי `ANTHROPIC_API_KEY` בשלב זה.
2. **שרת VPS:** דיסק מוצפן (LUKS בהתקנה, או volume מוצפן אצל הספק; זו ההצפנה במנוחה של ההודעות והסשן. ב-Windows: BitLocker), SSH במפתח בלבד, חומת אש סגורה חוץ מ-SSH, `docker compose up -d --build`. את `.env` (כולל `ANTHROPIC_API_KEY`) שליו יוצר בשרת בעצמו.
3. **MCP מהמחשב:** `ssh -L 8765:127.0.0.1:8765 user@server`, ו-`BRIDGE_TOKEN` מ-`data/token` בשרת.
4. **אישור טיוטות:** `http://127.0.0.1:8765/login?t=<token>` דרך אותו tunnel.
5. אחרי הסריקה לא מסירים את הסשן הישן מהשרת; גיבוי של `data/` מוצפן.
6. **הצפנה ברמת הקובץ (SQLCipher):** לא מיושמת. דורשת החלפת מנוע SQLite ובנייה כבדה יותר ב-Windows. נשקול רק אם תרצה הגנה גם מול גישה לקבצים בזמן שהמערכת פועלת.
7. הרשאות הקבצים `session.db` ו-`messages.db` נקבעות ל-0600 בהפעלה אמיתית (ב-Windows ההרשאה נקבעת לפי משתמש המחשב).
