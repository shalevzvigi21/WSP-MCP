package main

import (
	"embed"
	"encoding/json"
	"net/http"
	"strings"
	"time"
)

//go:embed ui/index.html ui/app.js ui/app.css
var uiFS embed.FS

// secure adds browser protections: no inline scripts/styles, no framing (so the approve button can't be clickjacked).
func secure(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'self'; connect-src 'self'; form-action 'self'; base-uri 'none'; frame-ancestors 'none'")
		h.Set("X-Frame-Options", "DENY")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Cache-Control", "no-store")
		next.ServeHTTP(w, r)
	})
}

func (a *API) authed(r *http.Request) bool {
	return a.tokenOK(r)
}

type uiDraft struct {
	Draft
	Name  string `json:"name"`
	Kind  string `json:"kind"`
	Known bool   `json:"known"`
}

func (a *API) uiRoutes(mux *http.ServeMux) {
	asset := func(file, ctype string) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			b, _ := uiFS.ReadFile("ui/" + file)
			w.Header().Set("Content-Type", ctype)
			_, _ = w.Write(b)
		}
	}
	mux.HandleFunc("GET /ui.js", asset("app.js", "text/javascript; charset=utf-8"))
	mux.HandleFunc("GET /ui.css", asset("app.css", "text/css; charset=utf-8"))
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		if !a.authed(r) {
			http.Redirect(w, r, "/login", http.StatusSeeOther)
			return
		}
		asset("index.html", "text/html; charset=utf-8")(w, r)
	})

	st := a.E.St
	mux.HandleFunc("GET /api/ui/drafts", a.auth(func(w http.ResponseWriter, r *http.Request) {
		ds, err := st.Drafts("pending")
		out := []uiDraft{}
		for _, d := range ds {
			c, _ := st.GetContact(d.ChatJID)
			out = append(out, uiDraft{d, c.Name, c.Kind, c.Known})
		}
		js(w, out, err)
	}))
	mux.HandleFunc("POST /api/ui/approve", a.auth(func(w http.ResponseWriter, r *http.Request) {
		if a.actor(r) == "mcp" { // אישור בלוח הבקרה: רק מהדפדפן של שלו
			http.Error(w, "אישור אפשרי רק מהממשק", http.StatusForbidden)
			return
		}
		var q struct {
			ID             int64  `json:"id"`
			Text           string `json:"text"`
			ConfirmUnknown bool   `json:"confirm_unknown"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&q); err != nil {
			http.Error(w, "בקשה לא תקינה", 400)
			return
		}
		var edited *string
		if strings.TrimSpace(q.Text) != "" {
			edited = &q.Text
		}
		if err := a.E.ApproveDraft(r.Context(), q.ID, edited, q.ConfirmUnknown); err != nil {
			http.Error(w, "השליחה נכשלה: "+err.Error(), 400)
			return
		}
		js(w, map[string]bool{"ok": true}, nil)
	}))
	mux.HandleFunc("POST /api/ui/reject", a.auth(func(w http.ResponseWriter, r *http.Request) {
		var q struct {
			ID int64 `json:"id"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&q); err != nil {
			http.Error(w, "בקשה לא תקינה", 400)
			return
		}
		_ = st.SetDraft(q.ID, "rejected", nil)
		js(w, map[string]bool{"ok": true}, nil)
	}))
}

func (a *API) status() map[string]any {
	e := a.E
	sent, _ := e.St.SendsSince(time.Now().Add(-24 * time.Hour).Unix())
	pending, _ := e.St.Drafts("pending")
	hours := ""
	if e.Cfg.ActiveFrom != 0 || e.Cfg.ActiveTo != 0 {
		hours = hhmm(e.Cfg.ActiveFrom) + "–" + hhmm(e.Cfg.ActiveTo)
	}
	connected := true
	if e.Connected != nil {
		connected = e.Connected()
	}
	return map[string]any{
		"version": e.Version, "killed": e.Killed(), "read_only": e.Cfg.ReadOnly,
		"needs_pairing": e.St.KVGet("needs_pairing") == "1", "connected": connected,
		"auto_reply_enabled": e.Rep != nil, "active_hours": hours, "active_now": e.inActiveHours(),
		"sent_24h": sent, "daily_cap": e.Cfg.DailyCap, "per_minute": e.Cfg.PerMinute, "pending_drafts": len(pending),
	}
}

func hhmm(m int) string {
	return string([]byte{byte('0' + m/60/10), byte('0' + m/60%10), ':', byte('0' + m%60/10), byte('0' + m%60%10)})
}
