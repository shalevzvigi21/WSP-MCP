package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"time"
	_ "time/tzdata" // אזור הזמן של ישראל גם ב-Windows בלי נתוני מערכת
)

func env(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func loadToken(dir string) string {
	p := filepath.Join(dir, "token")
	if b, err := os.ReadFile(p); err == nil && len(b) >= 32 {
		return string(b)
	}
	b := make([]byte, 24)
	_, _ = rand.Read(b)
	t := hex.EncodeToString(b)
	_ = os.WriteFile(p, []byte(t), 0o600)
	return t
}

// version נקבע בבנייה (ldflags) מקובץ VERSION ומה-commit. מוצג בהפעלה ובשם הקובץ.
var version = "dev"

func main() {
	if len(os.Args) > 1 && (os.Args[1] == "-version" || os.Args[1] == "--version") {
		fmt.Println(version)
		return
	}
	log.Printf("גשר וואטסאפ — גרסה %s", version)
	if len(os.Args) > 1 && os.Args[1] == "healthcheck" { // ל-HEALTHCHECK של Docker (אין shell בתמונה)
		resp, err := http.Get("http://127.0.0.1:8765/healthz")
		if err != nil || resp.StatusCode != 200 {
			os.Exit(1)
		}
		return
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	dir := env("DATA_DIR", "../data")
	_ = os.MkdirAll(dir, 0o700)
	st, err := OpenStore(filepath.Join(dir, "messages.db"))
	if err != nil {
		log.Fatal(err)
	}
	defer st.Close()

	// מופע יחיד: תופסים את הפורט לפני החיבור לוואטסאפ. מופע שני על אותו סשן היה דוחק את הראשון החוצה.
	addr := env("LISTEN", "127.0.0.1:8765") // בשרת: מאחורי Docker/SSH tunnel בלבד
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		log.Fatal("הגשר כבר רץ (או שהפורט תפוס), לא מפעיל מופע שני: ", Redact(err.Error()))
	}

	st.PruneAudit()
	go func() {
		for range time.Tick(24 * time.Hour) {
			st.PruneAudit()
		}
	}()
	eng := &Engine{St: st, Cfg: ConfigFromEnv(), Sleep: time.Sleep, Version: version}
	if key := os.Getenv("ANTHROPIC_API_KEY"); key != "" {
		eng.Rep = NewClaudeReplier(key, os.Getenv("CLAUDE_MODEL"))
	} else {
		log.Println("אין ANTHROPIC_API_KEY: המערכת תשמור הודעות ותאפשר טיוטות דרך Claude, בלי מענה עצמאי")
	}

	handle := func(m Message) {
		res, err := eng.HandleIncoming(ctx, m)
		if err != nil {
			log.Println("שגיאה בטיפול בהודעה:", Redact(err.Error()))
			return
		}
		log.Println("הודעה חדשה:", res) // בלי תוכן ובלי מספרים בלוג
	}

	if env("MODE", "real") == "mock" {
		ms := &MockSender{}
		eng.Snd = ms
		if eng.Rep == nil {
			eng.Rep = MockReplier{}
		}
		log.Println("מצב mock: שום דבר לא נשלח לוואטסאפ אמיתי")
		go func() { // הודעה לדוגמה כדי לראות את הזרימה
			handle(Message{ID: "demo-1", ChatJID: "972500000000@s.whatsapp.net", Sender: "972500000000@s.whatsapp.net",
				Text: "היי, אפשר לקבוע פגישה מחר?", TS: time.Now().Unix()})
		}()
	} else {
		wa, err := ConnectWA(ctx, filepath.Join(dir, "session.db"), os.Getenv("EXPECTED_PHONE"), st.SaveMessage, handle, st)
		if err != nil {
			log.Fatal(Redact(err.Error()))
		}
		defer wa.Close()
		eng.Snd = wa
		eng.OnKill = wa.Close
		eng.Connected = wa.IsConnected
		for _, f := range []string{"session.db", "messages.db"} {
			_ = os.Chmod(filepath.Join(dir, f), 0o600)
		}
	}

	tok := loadToken(dir)
	srv := &http.Server{Addr: addr, Handler: (&API{E: eng, Token: tok}).Handler(), ReadHeaderTimeout: 10 * time.Second}
	go func() { <-ctx.Done(); _ = srv.Shutdown(context.Background()) }()
	fmt.Printf("הגשר פעיל על http://%s  (ממשק אישור: /login, הטוקן בקובץ %s)\n", addr, filepath.Join(dir, "token"))
	if err := srv.Serve(ln); err != nil && err != http.ErrServerClosed {
		log.Fatal(err)
	}
}
