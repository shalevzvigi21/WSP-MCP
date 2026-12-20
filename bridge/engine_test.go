package main

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func newEng(t *testing.T) (*Engine, *MockSender) {
	t.Helper()
	st, err := OpenStore(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	ms := &MockSender{}
	cfg := DefaultConfig()
	cfg.MinGap, cfg.Jitter = 0, 0
	return &Engine{St: st, Snd: ms, Rep: MockReplier{}, Cfg: cfg}, ms
}

var ctx = context.Background()

func in(chat, text string, n int) Message {
	return Message{ID: text + string(rune('a'+n)), ChatJID: chat, Sender: chat, Text: text, TS: time.Now().Unix() + int64(n)}
}

func TestDefaultIsDraftOnly(t *testing.T) {
	e, ms := newEng(t)
	if _, err := e.HandleIncoming(ctx, in("a@s", "שלום, מתי פגישה?", 0)); err != nil {
		t.Fatal(err)
	}
	if len(ms.Sent) != 0 {
		t.Fatal("לא אמור לשלוח לאיש קשר לא מוכר")
	}
	d, _ := e.St.Drafts("pending")
	if len(d) != 1 {
		t.Fatalf("צריכה להיות טיוטה אחת, יש %d", len(d))
	}
}

func TestPatientNeverReachesAPI(t *testing.T) {
	e, _ := newEng(t)
	_ = e.St.SetContact(Contact{JID: "p@s", Name: "מטופל", Kind: "מטופל", Tone: "רשמי", Autonomy: AutoFull})
	res, _ := e.HandleIncoming(ctx, in("p@s", "אני מרגיש רע", 0))
	if !strings.Contains(res, "לא נשלח ל-API") {
		t.Fatalf("מטופל צריך לעקוף API: %s", res)
	}
	if d, _ := e.St.Drafts("pending"); len(d) != 0 {
		t.Fatal("לא אמורה להיווצר טיוטה למטופל")
	}
}

func TestAutoSchedulingOnlyForScheduling(t *testing.T) {
	e, ms := newEng(t)
	_ = e.St.SetContact(Contact{JID: "f@s", Name: "דני", Kind: "חבר", Tone: "חברי", Autonomy: AutoScheduling})
	_, _ = e.HandleIncoming(ctx, in("f@s", "מה קורה אחי", 0))
	if len(ms.Sent) != 0 {
		t.Fatal("הודעה שאינה תיאום צריכה להפוך לטיוטה")
	}
	_, _ = e.HandleIncoming(ctx, in("f@s", "נפגש מחר?", 1))
	if len(ms.Sent) != 1 {
		t.Fatal("תיאום פגישה צריך לקבל מענה אוטומטי")
	}
}

func TestDisclaimerEvery10(t *testing.T) {
	e, ms := newEng(t)
	e.Cfg.DailyCap = 100
	_ = e.St.SetContact(Contact{JID: "f@s", Name: "דני", Kind: "חבר", Tone: "חברי", Autonomy: AutoFull})
	for i := 0; i < 12; i++ {
		_, _ = e.HandleIncoming(ctx, in("f@s", "הודעה", i))
	}
	var with []int
	for i, s := range ms.Sent {
		if strings.Contains(s, DisclaimerText) {
			with = append(with, i+1)
		}
	}
	if len(with) != 2 || with[0] != 1 || with[1] != 11 {
		t.Fatalf("תזכורת צריכה להופיע בהודעות 1 ו-11, התקבל %v", with)
	}
}

func TestGuards(t *testing.T) {
	e, _ := newEng(t)
	// לא כתבו לנו → אין שליחה
	if err := e.sendNow(ctx, "x@s", "היי"); err != ErrNoInbound {
		t.Fatalf("צפוי ErrNoInbound, התקבל %v", err)
	}
	_ = e.St.SaveMessage(in("x@s", "היי", 0))
	e.Cfg.DailyCap = 1
	if err := e.sendNow(ctx, "x@s", "א"); err != nil {
		t.Fatal(err)
	}
	if err := e.sendNow(ctx, "x@s", "ב"); err != ErrDailyCap {
		t.Fatalf("צפויה תקרה יומית, התקבל %v", err)
	}
	e.Cfg.DailyCap = 100
	e.Cfg.Allowlist = map[string]bool{"other@s": true}
	if err := e.sendNow(ctx, "x@s", "ג"); err != ErrNotAllowed {
		t.Fatalf("צפוי ErrNotAllowed, התקבל %v", err)
	}
}

func TestApproveFlowAndStyleLearning(t *testing.T) {
	e, ms := newEng(t)
	_ = e.St.SetContact(Contact{JID: "f@s", Name: "דני", Kind: "חבר", Tone: "חברי"})
	_, _ = e.HandleIncoming(ctx, in("f@s", "מה נשמע", 0))
	d, _ := e.St.Drafts("pending")
	edited := "אחלה אחי, מדבר איתך בערב 🙏"
	if err := e.ApproveDraft(ctx, d[0].ID, &edited); err != nil {
		t.Fatal(err)
	}
	if len(ms.Sent) != 1 || !strings.HasPrefix(ms.Sent[0], edited) {
		t.Fatalf("נשלח: %v", ms.Sent)
	}
	if err := e.ApproveDraft(ctx, d[0].ID, nil); err != ErrBadStatus {
		t.Fatal("אסור לשלוח טיוטה פעמיים")
	}
	if h := e.StyleHint("חבר"); !strings.Contains(h, "אחלה אחי") {
		t.Fatalf("הסגנון לא נלמד מהתיקון: %q", h)
	}
}

func TestSchedulingIntentHebrew(t *testing.T) {
	if !IsSchedulingIntent("אפשר לקבוע פגישה?") || IsSchedulingIntent("תודה רבה") {
		t.Fatal("זיהוי כוונת תיאום שגוי")
	}
}
