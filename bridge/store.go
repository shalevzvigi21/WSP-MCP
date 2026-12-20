package main

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"sort"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

// Autonomy levels per contact.
const (
	AutoDraftOnly  = "draft_only"      // טיוטה בלבד, שליו מאשר
	AutoScheduling = "auto_scheduling" // מענה אוטומטי רק לתיאום פגישות
	AutoFull       = "auto_full"       // מענה אוטומטי מלא
)

type Message struct {
	ID         string `json:"id"`
	ChatJID    string `json:"chat_jid"`
	Sender     string `json:"sender"`
	FromMe     bool   `json:"from_me"`
	ByAssist   bool   `json:"by_assistant"` // נשלח ע"י העוזר ולא ע"י שליו
	Text       string `json:"text"`
	TS         int64  `json:"ts"`
	Suspicious bool   `json:"suspicious_injection,omitempty"`
}

type Contact struct {
	JID          string `json:"jid"`
	Name         string `json:"name"`
	Kind         string `json:"kind"`     // מטופל / חבר / משפחה / עבודה / לא מוכר
	Tone         string `json:"tone"`     // רשמי / חברי / חם ...
	Autonomy     string `json:"autonomy"` // ראה קבועים
	Notes        string `json:"notes"`
	NoDisclaimer bool   `json:"no_disclaimer"` // כיבוי תזכורת "נכתב ע"י העוזר" בצ'אט הזה
	Known        bool   `json:"known"`         // הוגדר במפורש (לא ברירת מחדל)
}

type Draft struct {
	ID        int64  `json:"id"`
	ChatJID   string `json:"chat_jid"`
	Text      string `json:"text"`
	Status    string `json:"status"` // pending / approved / rejected / sent
	Source    string `json:"source"` // claude_mcp / auto
	CreatedAt int64  `json:"created_at"`
}

type Store struct{ db *sql.DB }

func OpenStore(path string) (*Store, error) {
	db, err := sql.Open("sqlite", path+"?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	s := &Store{db: db}
	return s, s.migrate()
}

func (s *Store) Close() error { return s.db.Close() }

func (s *Store) migrate() error {
	_, err := s.db.Exec(`
CREATE TABLE IF NOT EXISTS messages(
  id TEXT, chat_jid TEXT, sender TEXT, from_me INTEGER, by_assistant INTEGER DEFAULT 0,
  text TEXT, ts INTEGER, PRIMARY KEY(id, chat_jid));
CREATE INDEX IF NOT EXISTS idx_msg_chat ON messages(chat_jid, ts);
CREATE TABLE IF NOT EXISTS contacts(
  jid TEXT PRIMARY KEY, name TEXT, kind TEXT DEFAULT 'לא מוכר', tone TEXT DEFAULT 'רשמי',
  autonomy TEXT DEFAULT 'draft_only', notes TEXT DEFAULT '');
CREATE TABLE IF NOT EXISTS drafts(
  id INTEGER PRIMARY KEY AUTOINCREMENT, chat_jid TEXT, text TEXT,
  status TEXT DEFAULT 'pending', source TEXT, created_at INTEGER);
CREATE TABLE IF NOT EXISTS send_log(ts INTEGER, chat_jid TEXT);
CREATE TABLE IF NOT EXISTS chat_counters(chat_jid TEXT PRIMARY KEY, outgoing_assist INTEGER DEFAULT 0);
CREATE TABLE IF NOT EXISTS kv(k TEXT PRIMARY KEY, v TEXT);
CREATE TABLE IF NOT EXISTS names(jid TEXT PRIMARY KEY, push_name TEXT);
CREATE TABLE IF NOT EXISTS audit(ts INTEGER, actor TEXT, action TEXT, chat TEXT, result TEXT);
`)
	if err != nil {
		return err
	}
	// עמודות שנוספו אחרי הגרסה הראשונה (בטוח להרצה חוזרת)
	for _, q := range []string{
		`ALTER TABLE messages ADD COLUMN norm TEXT DEFAULT ''`,
		`ALTER TABLE contacts ADD COLUMN no_disclaimer INTEGER DEFAULT 0`,
	} {
		if _, e := s.db.Exec(q); e != nil && !strings.Contains(e.Error(), "duplicate column") {
			return e
		}
	}
	return s.backfillNorm()
}

func (s *Store) backfillNorm() error {
	rows, err := s.db.Query(`SELECT id,chat_jid,text FROM messages WHERE norm='' AND text<>''`)
	if err != nil {
		return err
	}
	type k struct{ id, chat, text string }
	var todo []k
	for rows.Next() {
		var x k
		if err := rows.Scan(&x.id, &x.chat, &x.text); err != nil {
			rows.Close()
			return err
		}
		todo = append(todo, x)
	}
	rows.Close()
	for _, x := range todo {
		if _, err := s.db.Exec(`UPDATE messages SET norm=? WHERE id=? AND chat_jid=?`, NormalizeHebrew(x.text), x.id, x.chat); err != nil {
			return err
		}
	}
	return nil
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}

func (s *Store) SaveMessage(m Message) error {
	_, err := s.db.Exec(`INSERT OR IGNORE INTO messages(id,chat_jid,sender,from_me,by_assistant,text,ts,norm) VALUES(?,?,?,?,?,?,?,?)`,
		m.ID, m.ChatJID, m.Sender, b2i(m.FromMe), b2i(m.ByAssist), m.Text, m.TS, NormalizeHebrew(m.Text))
	return err
}

func scanMessages(rows *sql.Rows) ([]Message, error) {
	defer rows.Close()
	var out []Message
	for rows.Next() {
		var m Message
		var fm, ba int
		if err := rows.Scan(&m.ID, &m.ChatJID, &m.Sender, &fm, &ba, &m.Text, &m.TS); err != nil {
			return nil, err
		}
		m.FromMe, m.ByAssist = fm == 1, ba == 1
		m.Suspicious = !m.FromMe && DetectInjection(m.Text)
		out = append(out, m)
	}
	return out, rows.Err()
}

const msgCols = `id,chat_jid,sender,from_me,by_assistant,text,ts`

// Messages returns the latest `limit` messages of a chat, oldest first.
func (s *Store) Messages(chat string, limit int) ([]Message, error) {
	return s.MessagesRange(chat, 0, 0, limit)
}

// MessagesRange: since/until are unix seconds; 0 = unbounded.
func (s *Store) MessagesRange(chat string, since, until int64, limit int) ([]Message, error) {
	if until == 0 {
		until = 1 << 60
	}
	rows, err := s.db.Query(`SELECT `+msgCols+` FROM (SELECT * FROM messages WHERE chat_jid=? AND ts>=? AND ts<=? ORDER BY ts DESC LIMIT ?) ORDER BY ts ASC`, chat, since, until, limit)
	if err != nil {
		return nil, err
	}
	return scanMessages(rows)
}

func (s *Store) Search(q string, limit int) ([]Message, error) {
	like := "%" + strings.NewReplacer("%", `\%`, "_", `\_`).Replace(NormalizeHebrew(q)) + "%"
	rows, err := s.db.Query(`SELECT `+msgCols+` FROM messages WHERE norm LIKE ? ESCAPE '\' ORDER BY ts DESC LIMIT ?`, like, limit)
	if err != nil {
		return nil, err
	}
	return scanMessages(rows)
}

type ChatSummary struct {
	JID      string `json:"jid"`
	Name     string `json:"name"`
	Kind     string `json:"kind"`
	LastText string `json:"last_text"`
	LastTS   int64  `json:"last_ts"`
}

func (s *Store) Chats(limit int) ([]ChatSummary, error) {
	rows, err := s.db.Query(`
SELECT m.chat_jid, COALESCE(NULLIF(c.name,''), n.push_name, ''), COALESCE(c.kind,'לא מוכר'), m.text, m.ts
FROM messages m JOIN (SELECT chat_jid, MAX(ts) mx FROM messages GROUP BY chat_jid) l
  ON m.chat_jid=l.chat_jid AND m.ts=l.mx
LEFT JOIN contacts c ON c.jid=m.chat_jid LEFT JOIN names n ON n.jid=m.chat_jid GROUP BY m.chat_jid ORDER BY m.ts DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ChatSummary
	for rows.Next() {
		var c ChatSummary
		if err := rows.Scan(&c.JID, &c.Name, &c.Kind, &c.LastText, &c.LastTS); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// GetContact returns the contact, or a default (draft_only, לא מוכר) if unknown.
func (s *Store) GetContact(jid string) (Contact, error) {
	c := Contact{JID: jid, Kind: "לא מוכר", Tone: "רשמי", Autonomy: AutoDraftOnly}
	var nd int
	err := s.db.QueryRow(`SELECT name,kind,tone,autonomy,notes,no_disclaimer FROM contacts WHERE jid=?`, jid).
		Scan(&c.Name, &c.Kind, &c.Tone, &c.Autonomy, &c.Notes, &nd)
	if err == sql.ErrNoRows {
		var pn string
		_ = s.db.QueryRow(`SELECT push_name FROM names WHERE jid=?`, jid).Scan(&pn)
		c.Name = pn
		return c, nil
	}
	c.NoDisclaimer, c.Known = nd == 1, true
	return c, err
}

func validAutonomy(a string) bool {
	return a == AutoDraftOnly || a == AutoScheduling || a == AutoFull
}

func (s *Store) SetContact(c Contact) error {
	if !validAutonomy(c.Autonomy) {
		return fmt.Errorf("רמת עצמאות לא חוקית: %q", c.Autonomy)
	}
	_, err := s.db.Exec(`INSERT INTO contacts(jid,name,kind,tone,autonomy,notes,no_disclaimer) VALUES(?,?,?,?,?,?,?)
ON CONFLICT(jid) DO UPDATE SET name=excluded.name,kind=excluded.kind,tone=excluded.tone,autonomy=excluded.autonomy,notes=excluded.notes,no_disclaimer=excluded.no_disclaimer`,
		c.JID, c.Name, c.Kind, c.Tone, c.Autonomy, c.Notes, b2i(c.NoDisclaimer))
	return err
}

func (s *Store) AddDraft(chat, text, source string) (int64, error) {
	r, err := s.db.Exec(`INSERT INTO drafts(chat_jid,text,status,source,created_at) VALUES(?,?, 'pending', ?, ?)`,
		chat, text, source, time.Now().Unix())
	if err != nil {
		return 0, err
	}
	return r.LastInsertId()
}

func (s *Store) Drafts(status string) ([]Draft, error) {
	rows, err := s.db.Query(`SELECT id,chat_jid,text,status,source,created_at FROM drafts WHERE status=? ORDER BY id`, status)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Draft
	for rows.Next() {
		var d Draft
		if err := rows.Scan(&d.ID, &d.ChatJID, &d.Text, &d.Status, &d.Source, &d.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

func (s *Store) GetDraft(id int64) (Draft, error) {
	var d Draft
	err := s.db.QueryRow(`SELECT id,chat_jid,text,status,source,created_at FROM drafts WHERE id=?`, id).
		Scan(&d.ID, &d.ChatJID, &d.Text, &d.Status, &d.Source, &d.CreatedAt)
	return d, err
}

func (s *Store) SetDraft(id int64, status string, text *string) error {
	if text != nil {
		_, err := s.db.Exec(`UPDATE drafts SET status=?, text=? WHERE id=?`, status, *text, id)
		return err
	}
	_, err := s.db.Exec(`UPDATE drafts SET status=? WHERE id=?`, status, id)
	return err
}

func (s *Store) LogSend(chat string) error {
	_, err := s.db.Exec(`INSERT INTO send_log(ts,chat_jid) VALUES(?,?)`, time.Now().Unix(), chat)
	return err
}

func (s *Store) SendsSince(since int64) (int, error) {
	var n int
	err := s.db.QueryRow(`SELECT COUNT(*) FROM send_log WHERE ts>=?`, since).Scan(&n)
	return n, err
}

// BumpAssistCounter increments and returns the number of assistant messages sent in this chat.
func (s *Store) BumpAssistCounter(chat string) (int, error) {
	if _, err := s.db.Exec(`INSERT INTO chat_counters(chat_jid,outgoing_assist) VALUES(?,1)
ON CONFLICT(chat_jid) DO UPDATE SET outgoing_assist=outgoing_assist+1`, chat); err != nil {
		return 0, err
	}
	var n int
	err := s.db.QueryRow(`SELECT outgoing_assist FROM chat_counters WHERE chat_jid=?`, chat).Scan(&n)
	return n, err
}

// HasIncoming reports whether the other side ever wrote in this chat ("כתב ראשון").
func (s *Store) HasIncoming(chat string) (bool, error) {
	var n int
	err := s.db.QueryRow(`SELECT COUNT(*) FROM messages WHERE chat_jid=? AND from_me=0`, chat).Scan(&n)
	return n > 0, err
}

// OwnerSamples returns recent messages written by Shalev himself (not the assistant)
// to chats of the given contact kind — the source for style learning.
func (s *Store) OwnerSamples(kind string, limit int) ([]string, error) {
	rows, err := s.db.Query(`SELECT m.text FROM messages m LEFT JOIN contacts c ON c.jid=m.chat_jid
WHERE m.from_me=1 AND m.by_assistant=0 AND length(m.text)>1 AND (?='' OR COALESCE(c.kind,'לא מוכר')=?)
ORDER BY m.ts DESC LIMIT ?`, kind, kind, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var t string
		if err := rows.Scan(&t); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

func (s *Store) KVGet(k string) string {
	var v string
	_ = s.db.QueryRow(`SELECT v FROM kv WHERE k=?`, k).Scan(&v)
	return v
}

func (s *Store) KVSet(k, v string) error {
	_, err := s.db.Exec(`INSERT INTO kv(k,v) VALUES(?,?) ON CONFLICT(k) DO UPDATE SET v=excluded.v`, k, v)
	return err
}

// ---- שמות, הקשר, "מה דורש תשובה", חיפוש אנשי קשר, יומן ביקורת ----

func (s *Store) SetPushName(jid, name string) {
	if name == "" {
		return
	}
	_, _ = s.db.Exec(`INSERT INTO names(jid,push_name) VALUES(?,?) ON CONFLICT(jid) DO UPDATE SET push_name=excluded.push_name`, jid, name)
}

func (s *Store) FindContacts(q string, limit int) ([]Contact, error) {
	like := "%" + q + "%"
	rows, err := s.db.Query(`
SELECT jid, name, kind, tone, autonomy, 1 FROM contacts WHERE name LIKE ? OR jid LIKE ?
UNION
SELECT jid, push_name, 'לא מוכר', 'רשמי', 'draft_only', 0 FROM names
 WHERE (push_name LIKE ? OR jid LIKE ?) AND jid NOT IN (SELECT jid FROM contacts) LIMIT ?`, like, like, like, like, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Contact
	for rows.Next() {
		var c Contact
		var known int
		if err := rows.Scan(&c.JID, &c.Name, &c.Kind, &c.Tone, &c.Autonomy, &known); err != nil {
			return nil, err
		}
		c.Known = known == 1
		out = append(out, c)
	}
	return out, rows.Err()
}

// Context returns n messages before and after a given message in its chat.
func (s *Store) Context(chat, id string, n int) ([]Message, error) {
	var ts int64
	if err := s.db.QueryRow(`SELECT ts FROM messages WHERE chat_jid=? AND id=?`, chat, id).Scan(&ts); err != nil {
		return nil, err
	}
	rows, err := s.db.Query(`SELECT `+msgCols+` FROM (
SELECT * FROM (SELECT * FROM messages WHERE chat_jid=? AND ts<=? ORDER BY ts DESC LIMIT ?)
UNION SELECT * FROM (SELECT * FROM messages WHERE chat_jid=? AND ts>? ORDER BY ts ASC LIMIT ?)) ORDER BY ts`,
		chat, ts, n+1, chat, ts, n)
	if err != nil {
		return nil, err
	}
	return scanMessages(rows)
}

type PendingChat struct {
	JID      string `json:"jid"`
	Name     string `json:"name"`
	Kind     string `json:"kind"`
	LastText string `json:"last_text"`
	LastTS   int64  `json:"last_ts"`
	WaitingH int64  `json:"waiting_hours"`
	Score    int    `json:"priority_score"`
}

// NeedsReply: chats whose last message is from the other side. Ranked by closeness of
// the relationship (patients/family first) and how long they have waited.
func (s *Store) NeedsReply(limit int, now int64) ([]PendingChat, error) {
	cs, err := s.Chats(500)
	if err != nil {
		return nil, err
	}
	weight := map[string]int{"מטופל": 50, "משפחה": 40, "עבודה": 30, "חבר": 20, "לא מוכר": 5}
	var out []PendingChat
	for _, c := range cs {
		var fm int
		if err := s.db.QueryRow(`SELECT from_me FROM messages WHERE chat_jid=? ORDER BY ts DESC LIMIT 1`, c.JID).Scan(&fm); err != nil || fm == 1 {
			continue
		}
		h := (now - c.LastTS) / 3600
		sc := weight[c.Kind] + int(min64(h, 48))
		if IsSchedulingIntent(c.LastText) {
			sc += 15
		}
		out = append(out, PendingChat{c.JID, c.Name, c.Kind, c.LastText, c.LastTS, h, sc})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Score > out[j].Score })
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func min64(a, b int64) int64 {
	if a < b {
		return a
	}
	return b
}

func chatTag(jid string) string { // מזהה אנונימי: בלי מספר טלפון ביומן
	h := sha256.Sum256([]byte(jid))
	return hex.EncodeToString(h[:4])
}

// Audit records a tool/action call without message content or phone numbers.
func (s *Store) Audit(actor, action, chat, result string) {
	t := ""
	if chat != "" {
		t = chatTag(chat)
	}
	_, _ = s.db.Exec(`INSERT INTO audit(ts,actor,action,chat,result) VALUES(?,?,?,?,?)`, time.Now().Unix(), actor, action, t, result)
}

type AuditRow struct {
	TS     int64  `json:"ts"`
	Actor  string `json:"actor"`
	Action string `json:"action"`
	Chat   string `json:"chat"`
	Result string `json:"result"`
}

func (s *Store) AuditList(limit int) ([]AuditRow, error) {
	rows, err := s.db.Query(`SELECT ts,actor,action,chat,result FROM audit ORDER BY ts DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []AuditRow
	for rows.Next() {
		var a AuditRow
		if err := rows.Scan(&a.TS, &a.Actor, &a.Action, &a.Chat, &a.Result); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// PruneAudit deletes audit entries older than 30 days.
func (s *Store) PruneAudit() {
	_, _ = s.db.Exec(`DELETE FROM audit WHERE ts<?`, time.Now().Add(-30*24*time.Hour).Unix())
}

func (s *Store) RejectAllPending() {
	_, _ = s.db.Exec(`UPDATE drafts SET status='rejected' WHERE status='pending'`)
}

func (s *Store) AuditCount(action string, since int64) int {
	var n int
	_ = s.db.QueryRow(`SELECT COUNT(*) FROM audit WHERE action=? AND ts>=?`, action, since).Scan(&n)
	return n
}
