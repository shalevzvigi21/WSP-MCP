package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

const DisclaimerText = "(תזכורת: ההודעה הזו לא נשלחה על ידי שליו אלא על ידי העוזר האישי שלו, קלוד)"

// Sender sends a text message. Implemented by the real WhatsApp client and by a mock.
type Sender interface {
	SendText(ctx context.Context, jid, text string) (id string, err error)
}

// Replier produces a reply (or "" for no reply). Implemented by the Claude API client and a mock.
type Replier interface {
	Reply(ctx context.Context, in ReplyInput) (string, error)
}

type ReplyInput struct {
	Contact   Contact
	History   []Message
	StyleHint string
	Scheduler bool // true: only scheduling replies, never commit to a time
}

type Config struct {
	DailyCap             int           // מקסימום הודעות יוצאות ביום
	MinGap               time.Duration // רווח מינימלי בין שליחות
	Jitter               time.Duration // תוספת אקראית מקסימלית
	DisclaimerEvery      int           // תזכורת "לא נשלח ע"י שליו" כל N הודעות
	APIKinds             []string      // רק סוגי קשר אלה נשלחים ל-API (ברירת מחדל: חבר, משפחה, עבודה). מטופל ולא-מוכר: אף פעם
	PerMinute            int           // מקסימום הודעות בדקה
	MaxFailures          int           // כשלי שליחה ברצף עד עצירה אוטומטית
	ReadOnly             bool          // אין שליחה ואין מענה אוטומטי
	AllowMCPConfirm      bool          // אישור שליחה בתוך שיחה עם Claude ("אשר")
	MinConfirmAge        time.Duration // גיל מינימלי של טיוטה לפני אישור דרך MCP
	ActiveFrom, ActiveTo int           // שעות פעילות לשליחה אוטומטית, בדקות מחצות. שניהם 0 = תמיד
	Allowlist            map[string]bool
	RequireInbound       bool // לשלוח רק למי שכתב ראשון
}

func DefaultConfig() Config {
	return Config{DailyCap: 60, MinGap: 4 * time.Second, Jitter: 6 * time.Second,
		DisclaimerEvery: 10, APIKinds: []string{"חבר", "משפחה", "עבודה"}, PerMinute: 20, MaxFailures: 3, AllowMCPConfirm: true, MinConfirmAge: 5 * time.Second, RequireInbound: true}
}

func ConfigFromEnv() Config {
	c := DefaultConfig()
	if v, err := strconv.Atoi(os.Getenv("DAILY_CAP")); err == nil && v > 0 {
		c.DailyCap = v
	}
	if v, err := strconv.Atoi(os.Getenv("DISCLAIMER_EVERY")); err == nil && v > 0 {
		c.DisclaimerEvery = v
	}
	if v := os.Getenv("API_KINDS"); v != "" {
		c.APIKinds = strings.Split(v, ",")
	}
	if v, err := strconv.Atoi(os.Getenv("PER_MINUTE")); err == nil && v > 0 {
		c.PerMinute = v
	}
	c.ReadOnly = os.Getenv("READ_ONLY") == "1"
	c.AllowMCPConfirm = os.Getenv("ALLOW_MCP_CONFIRM") != "0"
	if f, t, ok := parseActiveHours(os.Getenv("ACTIVE_HOURS")); ok {
		c.ActiveFrom, c.ActiveTo = f, t
	}
	if v := os.Getenv("ALLOWLIST"); v != "" {
		c.Allowlist = map[string]bool{}
		for _, j := range strings.Split(v, ",") {
			c.Allowlist[strings.TrimSpace(j)] = true
		}
	}
	return c
}

type Engine struct {
	St        *Store
	Snd       Sender
	Rep       Replier // may be nil (no API key) → drafts only via MCP
	Cfg       Config
	Sleep     func(time.Duration) // injectable for tests
	Now       func() time.Time    // לבדיקות
	OnKill    func()              // למשל ניתוק מוואטסאפ
	Version   string
	Connected func() bool
	mu        sync.Mutex
	last      time.Time
	fails     int
}

var (
	ErrNotAllowed    = errors.New("איש הקשר לא ברשימת המורשים")
	ErrNoInbound     = errors.New("אין שליחה לשיחה שהצד השני לא כתב בה ראשון")
	ErrDailyCap      = errors.New("הגעת לתקרת ההודעות היומית")
	ErrBadStatus     = errors.New("הטיוטה לא במצב שמאפשר שליחה")
	ErrKilled        = errors.New("המערכת מושהית (עצור הכול). חידוש רק ידני")
	ErrReadOnly      = errors.New("מצב קריאה בלבד: אין שליחה")
	ErrPerMinute     = errors.New("חרגת ממגבלת ההודעות לדקה, נסה בעוד רגע")
	ErrNoMCPConfirm  = errors.New("אישור בתוך שיחה כבוי. אשר בממשק הגשר")
	ErrConfirmDenied = errors.New("אישור בשיחה אפשרי רק לטיוטה שנוצרה ע\"י Claude לנמען מוגדר")
	ErrTextMismatch  = errors.New("הטקסט שנשלח לאישור שונה מהטיוטה. הצג למשתמש את הטקסט המדויק ובקש אישור מחדש")
	ErrNoApproval    = errors.New("חסר ציטוט של אישור מפורש מהמשתמש (למשל \"אשר\")")
	ErrTooFast       = errors.New("הטיוטה נוצרה הרגע. הצג אותה למשתמש והמתן לאישור שלו")
	ErrSuspicious    = errors.New("בשיחה יש הודעה חשודה בהזרקת פקודה. אשר ידנית בממשק הגשר")
	ErrConfirmRate   = errors.New("יותר מדי אישורים בשיחה בזמן קצר. אשר בממשק הגשר")
	ErrUnknown       = errors.New("הנמען לא מוגדר אצלך כאיש קשר. נדרש אישור נוסף מפורש")
)

// apiAllowed: only explicitly listed relationship kinds may be sent to the Claude API.
func (e *Engine) apiAllowed(kind string) bool {
	for _, k := range e.Cfg.APIKinds {
		if strings.TrimSpace(k) == kind {
			return true
		}
	}
	return false
}

func (e *Engine) Killed() bool { return e.St.KVGet("killed") == "1" }

// Kill is the "stop everything" switch: no more sending, pending drafts rejected, WhatsApp disconnected.
func (e *Engine) Kill(actor string) {
	_ = e.St.KVSet("killed", "1")
	e.St.RejectAllPending()
	e.St.Audit(actor, "kill", "", "ok")
	if e.OnKill != nil {
		e.OnKill()
	}
}

func (e *Engine) Resume(actor string) {
	_ = e.St.KVSet("killed", "0")
	e.mu.Lock()
	e.fails = 0
	e.mu.Unlock()
	e.St.Audit(actor, "resume", "", "ok")
}

// HandleIncoming stores an incoming message and, depending on the contact's autonomy,
// creates a draft or replies automatically. Returns a short description of what happened.
func (e *Engine) HandleIncoming(ctx context.Context, m Message) (string, error) {
	if err := e.St.SaveMessage(m); err != nil {
		return "", err
	}
	if m.FromMe || e.Rep == nil || e.Cfg.ReadOnly || e.Killed() {
		return "נשמרה", nil
	}
	if DetectInjection(m.Text) {
		e.St.Audit("system", "injection_suspected", m.ChatJID, "blocked")
		return "נשמרה. זוהה חשד להזרקת פקודה: אין מענה אוטומטי ואין שליחה ל-API", nil
	}
	c, err := e.St.GetContact(m.ChatJID)
	if err != nil {
		return "", err
	}
	if !e.apiAllowed(c.Kind) {
		return "נשמרה (סוג קשר שתוכנו לא נשלח ל-API)", nil
	}
	hist, err := e.St.Messages(m.ChatJID, 20)
	if err != nil {
		return "", err
	}
	scheduling := IsSchedulingIntent(m.Text)
	auto := e.inActiveHours() && c.Autonomy == AutoFull || (e.inActiveHours() && c.Autonomy == AutoScheduling && scheduling)
	reply, err := e.Rep.Reply(ctx, ReplyInput{Contact: c, History: hist, StyleHint: e.StyleHint(c.Kind),
		Scheduler: c.Autonomy == AutoScheduling && scheduling})
	if err != nil {
		return "", err
	}
	reply = strings.TrimSpace(reply)
	if reply == "" {
		return "אין צורך במענה", nil
	}
	if !auto {
		id, err := e.St.AddDraft(m.ChatJID, reply, "auto")
		return fmt.Sprintf("נוצרה טיוטה #%d", id), err
	}
	if err := e.sendNow(ctx, m.ChatJID, reply); err != nil {
		// failed guard → fall back to a draft rather than losing the reply
		id, derr := e.St.AddDraft(m.ChatJID, reply, "auto")
		if derr != nil {
			return "", derr
		}
		return fmt.Sprintf("מענה אוטומטי נחסם (%v); נוצרה טיוטה #%d", err, id), nil
	}
	return "נשלח מענה אוטומטי", nil
}

// Guard checks every outgoing message, whatever its origin.
func (e *Engine) guard(chat string) error {
	if e.Killed() {
		return ErrKilled
	}
	if e.Cfg.ReadOnly {
		return ErrReadOnly
	}
	if e.Cfg.Allowlist != nil && !e.Cfg.Allowlist[chat] {
		return ErrNotAllowed
	}
	if e.Cfg.RequireInbound {
		ok, err := e.St.HasIncoming(chat)
		if err != nil {
			return err
		}
		if !ok {
			return ErrNoInbound
		}
	}
	n, err := e.St.SendsSince(time.Now().Add(-24 * time.Hour).Unix())
	if err != nil {
		return err
	}
	if n >= e.Cfg.DailyCap {
		return ErrDailyCap
	}
	if m, err := e.St.SendsSince(time.Now().Add(-time.Minute).Unix()); err == nil && m >= e.Cfg.PerMinute {
		return ErrPerMinute
	}
	return nil
}

// WithDisclaimer appends the periodic "sent by the assistant" notice (1st, 11th, 21st... message).
func (e *Engine) withDisclaimer(chat, text string) (string, error) {
	if c, err := e.St.GetContact(chat); err == nil && c.NoDisclaimer {
		return text, nil
	}
	n, err := e.St.BumpAssistCounter(chat)
	if err != nil {
		return "", err
	}
	if e.Cfg.DisclaimerEvery > 0 && n%e.Cfg.DisclaimerEvery == 1%e.Cfg.DisclaimerEvery {
		text += "\n\n" + DisclaimerText
	}
	return text, nil
}

func (e *Engine) sendNow(ctx context.Context, chat, text string) (err error) {
	defer func() {
		res := "ok"
		if err != nil {
			res = "fail: " + Redact(err.Error())
		}
		e.St.Audit("system", "send", chat, res)
	}()
	if err := e.guard(chat); err != nil {
		return err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if wait := e.Cfg.MinGap - time.Since(e.last); wait > 0 && e.Sleep != nil {
		e.Sleep(wait + jitter(e.Cfg.Jitter))
	}
	out, err := e.withDisclaimer(chat, text)
	if err != nil {
		return err
	}
	id, err := e.Snd.SendText(ctx, chat, out)
	if err != nil {
		e.fails++
		if e.Cfg.MaxFailures > 0 && e.fails >= e.Cfg.MaxFailures {
			go e.Kill("auto-breaker") // שגיאות חוזרות: עוצרים לפני שוואטסאפ חוסם
		}
		return err
	}
	e.fails = 0
	e.last = time.Now()
	_ = e.St.LogSend(chat)
	return e.St.SaveMessage(Message{ID: id, ChatJID: chat, Sender: "me", FromMe: true, ByAssist: true, Text: out, TS: time.Now().Unix()})
}

// ApproveDraft is the human approval step: optionally edits, then sends.
func (e *Engine) ApproveDraft(ctx context.Context, id int64, edited *string, confirmUnknown bool) error {
	d, err := e.St.GetDraft(id)
	if err != nil {
		return err
	}
	if d.Status != "pending" {
		return ErrBadStatus
	}
	if c, err := e.St.GetContact(d.ChatJID); err == nil && !c.Known && !confirmUnknown {
		return ErrUnknown
	}
	text := d.Text
	if edited != nil && strings.TrimSpace(*edited) != "" {
		text = strings.TrimSpace(*edited)
	}
	if err := e.sendNow(ctx, d.ChatJID, text); err != nil {
		return err
	}
	// A draft Shalev edited teaches the style: store his version as an owner sample.
	if edited != nil && text != d.Text {
		_ = e.St.SaveMessage(Message{ID: fmt.Sprintf("edit-%d", id), ChatJID: d.ChatJID, Sender: "me", FromMe: true, ByAssist: false, Text: text, TS: time.Now().Unix()})
	}
	e.St.Audit("ui", "approve_draft", d.ChatJID, "ok")
	return e.St.SetDraft(id, "sent", &text)
}

// StyleHint builds a Hebrew style description from messages Shalev wrote himself.
func (e *Engine) StyleHint(kind string) string {
	samples, err := e.St.OwnerSamples(kind, 12)
	if err != nil || len(samples) == 0 {
		samples, _ = e.St.OwnerSamples("", 12)
		if len(samples) == 0 {
			return ""
		}
	}
	var b strings.Builder
	b.WriteString("דוגמאות להודעות ששליו כתב בעצמו לאנשים מסוג זה (חקה את הניסוח, האורך, הקיצורים והאימוג'ים):\n")
	for _, s := range samples {
		b.WriteString("- " + strings.ReplaceAll(s, "\n", " ") + "\n")
	}
	return b.String()
}

var schedulingWords = []string{"פגישה", "פגישות", "לקבוע", "תיאום", "לתאם", "להיפגש", "נפגש", "מתי", "שעה", "פנוי", "פנויה", "זמין", "זמינה", "תור", "לדחות", "להקדים", "מחר", "היום", "ביום", "בשבוע"}

// IsSchedulingIntent is a cheap Hebrew heuristic; the autonomy level — not this — is the safety gate.
func IsSchedulingIntent(text string) bool {
	for _, w := range schedulingWords {
		if strings.Contains(text, w) {
			return true
		}
	}
	return false
}

var approveWords = map[string]bool{"אשר": true, "אישור": true, "מאשר": true, "שלח": true, "תשלח": true, "כן": true, "סבבה": true, "אוקיי": true, "בסדר": true, "approve": true, "send": true, "ok": true, "yes": true}
var denyWords = map[string]bool{"לא": true, "אל": true, "בטל": true, "עצור": true, "no": true, "dont": true, "stop": true, "cancel": true}

// approvalQuote checks that the user's own words (quoted by Claude) look like a clear approval.
func approvalQuote(q string) bool {
	q = strings.ToLower(strings.TrimSpace(q))
	if q == "" || len([]rune(q)) > 40 {
		return false
	}
	ok := false
	for _, w := range strings.Fields(strings.NewReplacer(".", " ", ",", " ", "!", " ", "'", "").Replace(q)) {
		if denyWords[w] {
			return false
		}
		if approveWords[w] {
			ok = true
		}
	}
	return ok
}

// ConfirmFromMCP lets Shalev approve a draft by saying "אשר" in a live Claude chat.
// It is deliberately narrower than the UI approval: see the checks below.
func (e *Engine) ConfirmFromMCP(ctx context.Context, id int64, text, quote string) error {
	if !e.Cfg.AllowMCPConfirm {
		return ErrNoMCPConfirm
	}
	d, err := e.St.GetDraft(id)
	if err != nil {
		return err
	}
	if d.Status != "pending" {
		return ErrBadStatus
	}
	if d.Source != "claude_mcp" {
		return ErrConfirmDenied
	}
	if c, err := e.St.GetContact(d.ChatJID); err != nil || !c.Known {
		return ErrConfirmDenied
	}
	if strings.TrimSpace(text) != strings.TrimSpace(d.Text) {
		return ErrTextMismatch
	}
	if !approvalQuote(quote) {
		return ErrNoApproval
	}
	if time.Since(time.Unix(d.CreatedAt, 0)) < e.Cfg.MinConfirmAge {
		return ErrTooFast
	}
	if recent, err := e.St.Messages(d.ChatJID, 10); err == nil {
		for _, m := range recent {
			if !m.FromMe && DetectInjection(m.Text) {
				return ErrSuspicious
			}
		}
	}
	if n := e.St.AuditCount("confirm_draft_mcp", time.Now().Add(-10*time.Minute).Unix()); n >= 5 {
		return ErrConfirmRate
	}
	e.St.Audit("mcp", "confirm_draft_mcp", d.ChatJID, "approved_by_quote")
	return e.ApproveDraft(ctx, id, nil, false)
}

var jerusalem *time.Location

func loc() *time.Location {
	if jerusalem == nil {
		l, err := time.LoadLocation("Asia/Jerusalem")
		if err != nil {
			l = time.Local
		}
		jerusalem = l
	}
	return jerusalem
}

// parseActiveHours parses "07:00-23:00".
func parseActiveHours(v string) (from, to int, ok bool) {
	var h1, m1, h2, m2 int
	if _, err := fmt.Sscanf(strings.TrimSpace(v), "%d:%d-%d:%d", &h1, &m1, &h2, &m2); err != nil {
		return 0, 0, false
	}
	if h1 < 0 || h1 > 23 || h2 < 0 || h2 > 24 || m1 < 0 || m1 > 59 || m2 < 0 || m2 > 59 {
		return 0, 0, false
	}
	return h1*60 + m1, h2*60 + m2, true
}

// inActiveHours reports whether automatic replies are allowed now (Israel time).
// Outside the window messages are still saved and drafts still created; a human can approve any time.
func (e *Engine) inActiveHours() bool {
	if e.Cfg.ActiveFrom == 0 && e.Cfg.ActiveTo == 0 {
		return true
	}
	now := time.Now()
	if e.Now != nil {
		now = e.Now()
	}
	n := now.In(loc())
	m := n.Hour()*60 + n.Minute()
	if e.Cfg.ActiveFrom <= e.Cfg.ActiveTo {
		return m >= e.Cfg.ActiveFrom && m < e.Cfg.ActiveTo
	}
	return m >= e.Cfg.ActiveFrom || m < e.Cfg.ActiveTo // חלון שחוצה חצות
}
