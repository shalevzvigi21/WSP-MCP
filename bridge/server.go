package main

import (
	"crypto/subtle"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"
)

type API struct {
	E     *Engine
	Token string
}

func (a *API) tokenOK(r *http.Request) bool {
	t := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	if t == "" {
		if c, err := r.Cookie("tok"); err == nil {
			t = c.Value
		}
	}
	return subtle.ConstantTimeCompare([]byte(t), []byte(a.Token)) == 1
}

func (a *API) auth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !a.tokenOK(r) {
			http.Error(w, "לא מורשה", http.StatusUnauthorized)
			return
		}
		if r.Method == http.MethodPost {
			if o := r.Header.Get("Origin"); o != "" && !strings.HasSuffix(o, "//"+r.Host) {
				http.Error(w, "מקור לא מורשה", http.StatusForbidden)
				return
			}
		}
		next(w, r)
	}
}

func (a *API) actor(r *http.Request) string {
	if r.Header.Get("Authorization") != "" {
		return "mcp"
	}
	return "ui"
}

func js(w http.ResponseWriter, v any, err error) {
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(v)
}

func qint(r *http.Request, k string, def int) int {
	if v, err := strconv.Atoi(r.URL.Query().Get(k)); err == nil && v > 0 && v <= 500 {
		return v
	}
	return def
}

func (a *API) Handler() http.Handler {
	mux := http.NewServeMux()
	st := a.E.St
	mux.HandleFunc("GET /api/chats", a.auth(func(w http.ResponseWriter, r *http.Request) {
		v, err := st.Chats(qint(r, "limit", 50))
		js(w, v, err)
	}))
	mux.HandleFunc("GET /api/messages", a.auth(func(w http.ResponseWriter, r *http.Request) {
		since, _ := strconv.ParseInt(r.URL.Query().Get("since"), 10, 64)
		until, _ := strconv.ParseInt(r.URL.Query().Get("until"), 10, 64)
		v, err := st.MessagesRange(r.URL.Query().Get("chat"), since, until, qint(r, "limit", 50))
		st.Audit(a.actor(r), "read_messages", r.URL.Query().Get("chat"), "ok")
		js(w, v, err)
	}))
	mux.HandleFunc("GET /api/search", a.auth(func(w http.ResponseWriter, r *http.Request) {
		v, err := st.Search(r.URL.Query().Get("q"), qint(r, "limit", 30))
		st.Audit(a.actor(r), "search", "", "ok")
		js(w, v, err)
	}))
	mux.HandleFunc("GET /api/context", a.auth(func(w http.ResponseWriter, r *http.Request) {
		v, err := st.Context(r.URL.Query().Get("chat"), r.URL.Query().Get("id"), qint(r, "n", 5))
		st.Audit(a.actor(r), "context", r.URL.Query().Get("chat"), "ok")
		js(w, v, err)
	}))
	mux.HandleFunc("GET /api/contacts/find", a.auth(func(w http.ResponseWriter, r *http.Request) {
		v, err := st.FindContacts(r.URL.Query().Get("q"), qint(r, "limit", 20))
		js(w, v, err)
	}))
	mux.HandleFunc("GET /api/needs_reply", a.auth(func(w http.ResponseWriter, r *http.Request) {
		v, err := st.NeedsReply(qint(r, "limit", 20), time.Now().Unix())
		st.Audit(a.actor(r), "needs_reply", "", "ok")
		js(w, v, err)
	}))
	mux.HandleFunc("GET /api/audit", a.auth(func(w http.ResponseWriter, r *http.Request) {
		v, err := st.AuditList(qint(r, "limit", 100))
		js(w, v, err)
	}))
	mux.HandleFunc("GET /api/status", a.auth(func(w http.ResponseWriter, r *http.Request) {
		js(w, a.status(), nil)
	}))
	mux.HandleFunc("POST /api/kill", a.auth(func(w http.ResponseWriter, r *http.Request) {
		a.E.Kill(a.actor(r))
		js(w, map[string]bool{"ok": true}, nil)
	}))
	mux.HandleFunc("POST /api/resume", a.auth(func(w http.ResponseWriter, r *http.Request) {
		if a.actor(r) == "mcp" { // חידוש אחרי עצירה: רק אדם בממשק
			http.Error(w, "חידוש אפשרי רק מהממשק", http.StatusForbidden)
			return
		}
		a.E.Resume("ui")
		js(w, map[string]bool{"ok": true}, nil)
	}))
	mux.HandleFunc("GET /api/contact", a.auth(func(w http.ResponseWriter, r *http.Request) {
		v, err := st.GetContact(r.URL.Query().Get("jid"))
		js(w, v, err)
	}))
	mux.HandleFunc("POST /api/contact", a.auth(func(w http.ResponseWriter, r *http.Request) {
		var c Contact
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&c); err != nil || c.JID == "" {
			http.Error(w, "בקשה לא תקינה", 400)
			return
		}
		if a.actor(r) == "mcp" && c.Autonomy != AutoDraftOnly { // העלאת עצמאות: רק אדם בממשק
			http.Error(w, "העלאת רמת עצמאות אפשרית רק מהממשק (/contacts)", http.StatusForbidden)
			return
		}
		st.Audit(a.actor(r), "set_contact", c.JID, "ok")
		js(w, map[string]bool{"ok": true}, st.SetContact(c))
	}))
	// Claude (MCP) may only CREATE drafts — never send.
	mux.HandleFunc("POST /api/drafts", a.auth(func(w http.ResponseWriter, r *http.Request) {
		var d struct{ ChatJID, Text string }
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&d); err != nil || d.ChatJID == "" || strings.TrimSpace(d.Text) == "" {
			http.Error(w, "בקשה לא תקינה", 400)
			return
		}
		if a.E.Cfg.ReadOnly || a.E.Killed() {
			http.Error(w, "מצב קריאה בלבד או מושהה: אין יצירת טיוטות", http.StatusForbidden)
			return
		}
		st.Audit(a.actor(r), "draft", d.ChatJID, "ok")
		id, err := st.AddDraft(d.ChatJID, d.Text, "claude_mcp")
		js(w, map[string]int64{"id": id}, err)
	}))
	mux.HandleFunc("GET /api/drafts", a.auth(func(w http.ResponseWriter, r *http.Request) {
		s := r.URL.Query().Get("status")
		if s == "" {
			s = "pending"
		}
		v, err := st.Drafts(s)
		js(w, v, err)
	}))
	mux.HandleFunc("POST /api/drafts/confirm", a.auth(func(w http.ResponseWriter, r *http.Request) {
		var q struct {
			ID             int64
			Text           string
			HumanConfirmed bool // רק שרת ה-MCP קובע, לפי תשובת שלו בחלון האישור
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&q); err != nil {
			http.Error(w, "בקשה לא תקינה", 400)
			return
		}
		if err := a.E.ConfirmFromMCP(r.Context(), q.ID, q.Text, q.HumanConfirmed); err != nil {
			http.Error(w, err.Error(), http.StatusForbidden)
			return
		}
		js(w, map[string]string{"status": "sent"}, nil)
	}))
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) { // בלי נתונים, בלי אימות
		_, _ = w.Write([]byte("ok"))
	})
	a.uiRoutes(mux)
	mux.HandleFunc("GET /login", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(`<!doctype html><html lang="he" dir="rtl"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>כניסה</title><link rel="stylesheet" href="/ui.css"></head>
<body><div class="login card"><h2>כניסה ללוח הבקרה</h2><form method="post" action="/login"><p class="muted">הטוקן נמצא בקובץ <code>data\token</code> בתיקיית הגשר.</p>
<p><input name="t" type="password" autofocus placeholder="טוקן"></p><p><button class="b pri">כניסה</button></p></form></div></body></html>`))
	})
	mux.HandleFunc("POST /login", func(w http.ResponseWriter, r *http.Request) { // הטוקן ב-body, לא ב-URL
		if subtle.ConstantTimeCompare([]byte(r.FormValue("t")), []byte(a.Token)) != 1 {
			http.Error(w, "טוקן שגוי", http.StatusUnauthorized)
			return
		}
		http.SetCookie(w, &http.Cookie{Name: "tok", Value: a.Token, HttpOnly: true, SameSite: http.SameSiteStrictMode, Path: "/"})
		http.Redirect(w, r, "/", http.StatusSeeOther)
	})
	return secure(mux)
}
