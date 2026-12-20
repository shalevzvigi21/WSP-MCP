package main

import (
	"crypto/subtle"
	"encoding/json"
	"html/template"
	"net/http"
	"strconv"
	"strings"
	"time"
)

type API struct {
	E     *Engine
	Token string
}

func (a *API) auth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		t := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		if t == "" {
			if c, err := r.Cookie("tok"); err == nil {
				t = c.Value
			}
		}
		if subtle.ConstantTimeCompare([]byte(t), []byte(a.Token)) != 1 {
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
		js(w, map[string]any{"killed": a.E.Killed(), "read_only": a.E.Cfg.ReadOnly, "needs_pairing": st.KVGet("needs_pairing") == "1"}, nil)
	}))
	mux.HandleFunc("POST /api/kill", a.auth(func(w http.ResponseWriter, r *http.Request) {
		a.E.Kill(a.actor(r))
		http.Redirect(w, r, "/", http.StatusSeeOther)
	}))
	mux.HandleFunc("POST /api/resume", a.auth(func(w http.ResponseWriter, r *http.Request) {
		if a.actor(r) == "mcp" { // חידוש אחרי עצירה: רק אדם בממשק
			http.Error(w, "חידוש אפשרי רק מהממשק", http.StatusForbidden)
			return
		}
		a.E.Resume("ui")
		http.Redirect(w, r, "/", http.StatusSeeOther)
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
			ID    int64
			Text  string
			Quote string
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&q); err != nil {
			http.Error(w, "בקשה לא תקינה", 400)
			return
		}
		if err := a.E.ConfirmFromMCP(r.Context(), q.ID, q.Text, q.Quote); err != nil {
			http.Error(w, err.Error(), http.StatusForbidden)
			return
		}
		js(w, map[string]string{"status": "sent"}, nil)
	}))
	mux.HandleFunc("GET /contacts", a.auth(a.contactsPage))
	mux.HandleFunc("POST /contacts", a.auth(func(w http.ResponseWriter, r *http.Request) {
		c := Contact{JID: r.FormValue("jid"), Name: r.FormValue("name"), Kind: r.FormValue("kind"), Tone: r.FormValue("tone"),
			Autonomy: r.FormValue("autonomy"), Notes: r.FormValue("notes"), NoDisclaimer: r.FormValue("no_disclaimer") == "1"}
		if err := a.E.St.SetContact(c); err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		a.E.St.Audit("ui", "set_contact", c.JID, "ok")
		http.Redirect(w, r, "/contacts", http.StatusSeeOther)
	}))
	mux.HandleFunc("POST /approve", a.auth(func(w http.ResponseWriter, r *http.Request) {
		id, _ := strconv.ParseInt(r.FormValue("id"), 10, 64)
		var edited *string
		if t := r.FormValue("text"); t != "" {
			edited = &t
		}
		if err := a.E.ApproveDraft(r.Context(), id, edited, r.FormValue("confirm_unknown") == "1"); err != nil {
			http.Error(w, "השליחה נכשלה: "+err.Error(), 400)
			return
		}
		http.Redirect(w, r, "/", http.StatusSeeOther)
	}))
	mux.HandleFunc("POST /reject", a.auth(func(w http.ResponseWriter, r *http.Request) {
		id, _ := strconv.ParseInt(r.FormValue("id"), 10, 64)
		_ = st.SetDraft(id, "rejected", nil)
		http.Redirect(w, r, "/", http.StatusSeeOther)
	}))
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) { // בלי נתונים, בלי אימות
		_, _ = w.Write([]byte("ok"))
	})
	mux.HandleFunc("GET /{$}", a.auth(a.page))
	mux.HandleFunc("GET /login", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(`<!doctype html><html lang="he" dir="rtl"><meta charset="utf-8"><title>כניסה</title>
<body style="font-family:system-ui;max-width:420px;margin:4rem auto"><h1>כניסה</h1>
<form method="post" action="/login"><p>הטוקן נמצא בקובץ <code>data/token</code></p>
<input name="t" type="password" autofocus style="width:100%;padding:.5rem"><p><button>כניסה</button></p></form></body></html>`))
	})
	mux.HandleFunc("POST /login", func(w http.ResponseWriter, r *http.Request) { // הטוקן ב-body, לא ב-URL
		if subtle.ConstantTimeCompare([]byte(r.FormValue("t")), []byte(a.Token)) != 1 {
			http.Error(w, "טוקן שגוי", http.StatusUnauthorized)
			return
		}
		http.SetCookie(w, &http.Cookie{Name: "tok", Value: a.Token, HttpOnly: true, SameSite: http.SameSiteStrictMode, Path: "/"})
		http.Redirect(w, r, "/", http.StatusSeeOther)
	})
	return mux
}

var pageTpl = template.Must(template.New("p").Parse(`<!doctype html><html lang="he" dir="rtl"><head><meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1"><title>טיוטות לאישור</title>
<style>body{font-family:system-ui,Arial;max-width:720px;margin:2rem auto;padding:0 1rem;background:#f6f7f9}
.card{background:#fff;border-radius:12px;padding:1rem;margin:1rem 0;box-shadow:0 1px 3px #0002}
textarea{width:100%;min-height:90px;font:inherit;padding:.5rem;box-sizing:border-box}
button{font:inherit;padding:.5rem 1rem;border:0;border-radius:8px;cursor:pointer}
.ok{background:#1a7f37;color:#fff}.no{background:#eee}.meta{color:#666;font-size:.85rem}</style></head><body>
<h1>טיוטות לאישור</h1>
{{if .Killed}}<div class="card" style="background:#fdecea"><b>המערכת מושהית.</b> לא נשלח כלום.
<form method="post" action="/api/resume" style="display:inline"><button class="ok">חדש פעילות</button></form></div>
{{else}}<form method="post" action="/api/kill"><button style="background:#c62828;color:#fff">עצור הכול</button></form>{{end}}
{{if .Pairing}}<div class="card" style="background:#fff4e5"><b>נדרש צימוד מחדש:</b> הסשן נותק. הפעל את הגשר שוב וסרוק QR.</div>{{end}}
{{if .ReadOnly}}<p class="meta">מצב קריאה בלבד פעיל.</p>{{end}}
{{range .Rows}}<div class="card"><div class="meta">אל: {{.Name}} ({{.Kind}}) · <span dir="ltr">{{.Phone}}</span> · מקור: {{.Source}}</div>
<form method="post" action="/approve"><input type="hidden" name="id" value="{{.ID}}">
<textarea name="text">{{.Text}}</textarea>{{if not .Known}}<p><label><input type="checkbox" name="confirm_unknown" value="1"> הנמען לא מוגדר אצלי כאיש קשר. אני מאשר שליחה אליו.</label></p>{{end}}<p>
<button class="ok">אשר ושלח</button></form>
<form method="post" action="/reject" style="display:inline"><input type="hidden" name="id" value="{{.ID}}"><button class="no">דחה</button></form></p></div>
{{else}}<p>אין טיוטות ממתינות.</p>{{end}}</body></html>`))

func (a *API) page(w http.ResponseWriter, r *http.Request) {
	ds, err := a.E.St.Drafts("pending")
	if err != nil {
		http.Error(w, err.Error(), 500)
		return
	}
	type row struct {
		ID                int64
		Name, Kind, Phone string
		Source, Text      string
		Known             bool
	}
	var rows []row
	for _, d := range ds {
		c, _ := a.E.St.GetContact(d.ChatJID)
		n := c.Name
		if n == "" {
			n = d.ChatJID
		}
		rows = append(rows, row{d.ID, n, c.Kind, strings.SplitN(d.ChatJID, "@", 2)[0], d.Source, d.Text, c.Known})
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = pageTpl.Execute(w, map[string]any{"Rows": rows, "Killed": a.E.Killed(), "ReadOnly": a.E.Cfg.ReadOnly,
		"Pairing": a.E.St.KVGet("needs_pairing") == "1"})
}

var contactsTpl = template.Must(template.New("c").Parse(`<!doctype html><html lang="he" dir="rtl"><head><meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1"><title>אנשי קשר</title>
<style>body{font-family:system-ui,Arial;max-width:760px;margin:2rem auto;padding:0 1rem;background:#f6f7f9}
.card{background:#fff;border-radius:12px;padding:1rem;margin:1rem 0;box-shadow:0 1px 3px #0002}
select,input{font:inherit;padding:.3rem;margin:.2rem}button{font:inherit;padding:.4rem 1rem}</style></head><body>
<h1>אנשי קשר ורמת קרבה</h1><p><a href="/">חזרה לטיוטות</a></p>
{{range .Rows}}<form class="card" method="post" action="/contacts"><input type="hidden" name="jid" value="{{.JID}}">
<b>{{if .Name}}{{.Name}}{{else}}ללא שם{{end}}</b> <span dir="ltr">{{.Phone}}</span><br>
שם: <input name="name" value="{{.Name}}">
סוג: <select name="kind">{{$k := .Kind}}{{range $.Kinds}}<option {{if eq . $k}}selected{{end}}>{{.}}</option>{{end}}</select>
טון: <select name="tone">{{$t := .Tone}}{{range $.Tones}}<option {{if eq . $t}}selected{{end}}>{{.}}</option>{{end}}</select><br>
עצמאות: <select name="autonomy">{{$a := .Autonomy}}
<option value="draft_only" {{if eq $a "draft_only"}}selected{{end}}>טיוטה בלבד, באישורי</option>
<option value="auto_scheduling" {{if eq $a "auto_scheduling"}}selected{{end}}>מענה אוטומטי לתיאום פגישות</option>
<option value="auto_full" {{if eq $a "auto_full"}}selected{{end}}>מענה אוטומטי מלא</option></select>
<label><input type="checkbox" name="no_disclaimer" value="1" {{if .NoDisclaimer}}checked{{end}}> בלי תזכורת "נכתב ע"י העוזר"</label><br>
הערות: <input name="notes" value="{{.Notes}}" size="40"> <button>שמור</button></form>{{else}}<p>עוד אין שיחות.</p>{{end}}</body></html>`))

func (a *API) contactsPage(w http.ResponseWriter, r *http.Request) {
	chats, err := a.E.St.Chats(200)
	if err != nil {
		http.Error(w, err.Error(), 500)
		return
	}
	type row struct {
		Contact
		Phone string
	}
	var rows []row
	for _, ch := range chats {
		c, _ := a.E.St.GetContact(ch.JID)
		rows = append(rows, row{c, strings.SplitN(ch.JID, "@", 2)[0]})
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = contactsTpl.Execute(w, map[string]any{"Rows": rows,
		"Kinds": []string{"מטופל", "חבר", "משפחה", "עבודה", "לא מוכר"}, "Tones": []string{"רשמי", "חברי", "חם"}})
}
