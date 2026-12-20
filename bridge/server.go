package main

import (
	"crypto/subtle"
	"encoding/json"
	"html/template"
	"net/http"
	"strconv"
	"strings"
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
		next(w, r)
	}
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
		v, err := st.Messages(r.URL.Query().Get("chat"), qint(r, "limit", 50))
		js(w, v, err)
	}))
	mux.HandleFunc("GET /api/search", a.auth(func(w http.ResponseWriter, r *http.Request) {
		v, err := st.Search(r.URL.Query().Get("q"), qint(r, "limit", 30))
		js(w, v, err)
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
		js(w, map[string]bool{"ok": true}, st.SetContact(c))
	}))
	// Claude (MCP) may only CREATE drafts — never send.
	mux.HandleFunc("POST /api/drafts", a.auth(func(w http.ResponseWriter, r *http.Request) {
		var d struct{ ChatJID, Text string }
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&d); err != nil || d.ChatJID == "" || strings.TrimSpace(d.Text) == "" {
			http.Error(w, "בקשה לא תקינה", 400)
			return
		}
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
	mux.HandleFunc("POST /approve", a.auth(func(w http.ResponseWriter, r *http.Request) {
		id, _ := strconv.ParseInt(r.FormValue("id"), 10, 64)
		var edited *string
		if t := r.FormValue("text"); t != "" {
			edited = &t
		}
		if err := a.E.ApproveDraft(r.Context(), id, edited); err != nil {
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
	mux.HandleFunc("GET /{$}", a.auth(a.page))
	mux.HandleFunc("GET /login", func(w http.ResponseWriter, r *http.Request) {
		http.SetCookie(w, &http.Cookie{Name: "tok", Value: r.URL.Query().Get("t"), HttpOnly: true, SameSite: http.SameSiteStrictMode, Path: "/"})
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
{{range .}}<div class="card"><div class="meta">אל: {{.Name}} ({{.Kind}}) · מקור: {{.Source}}</div>
<form method="post" action="/approve"><input type="hidden" name="id" value="{{.ID}}">
<textarea name="text">{{.Text}}</textarea><p>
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
		ID           int64
		Name, Kind   string
		Source, Text string
	}
	var rows []row
	for _, d := range ds {
		c, _ := a.E.St.GetContact(d.ChatJID)
		n := c.Name
		if n == "" {
			n = d.ChatJID
		}
		rows = append(rows, row{d.ID, n, c.Kind, d.Source, d.Text})
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = pageTpl.Execute(w, rows)
}
