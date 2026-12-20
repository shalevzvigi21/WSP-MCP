package main

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
	"google.golang.org/protobuf/proto"
)

func evt(chat, senderAlt types.JID, group bool, text string, fromMe bool) *events.Message {
	return &events.Message{
		Info: types.MessageInfo{
			MessageSource: types.MessageSource{Chat: chat, Sender: chat, IsFromMe: fromMe, IsGroup: group, SenderAlt: senderAlt, RecipientAlt: senderAlt},
			ID:            "ID1", Timestamp: time.Now(),
		},
		Message: &waE2E.Message{Conversation: proto.String(text)},
	}
}

func TestToMessageFiltersAndResolvesLID(t *testing.T) {
	w := &WAClient{}
	pn := types.NewJID("972501234567", types.DefaultUserServer)
	lid := types.NewJID("123456789", types.HiddenUserServer)

	if m, ok := w.toMessage(context.Background(), evt(pn, types.EmptyJID, false, "שלום", false)); !ok || m.ChatJID != pn.String() || m.Text != "שלום" {
		t.Fatalf("הודעה פרטית רגילה: %+v %v", m, ok)
	}
	// LID עם כתובת חלופית של מספר טלפון → נשמר המספר האמיתי
	if m, ok := w.toMessage(context.Background(), evt(lid, pn, false, "היי", false)); !ok || m.ChatJID != pn.String() {
		t.Fatalf("LID לא פוענח: %+v", m)
	}
	// קבוצות והודעות ריקות לא נשמרות
	group := types.NewJID("12345-678", types.GroupServer)
	if _, ok := w.toMessage(context.Background(), evt(group, types.EmptyJID, true, "קבוצה", false)); ok {
		t.Fatal("קבוצה לא אמורה להישמר")
	}
	if _, ok := w.toMessage(context.Background(), evt(pn, types.EmptyJID, false, "", false)); ok {
		t.Fatal("הודעה בלי טקסט לא אמורה להישמר")
	}
}

// תרחיש 6 במסמך: קריסה. הודעה שנשמרה שורדת סגירה ופתיחה מחדש של המסד.
func TestMessagesSurviveRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "m.db")
	st, _ := OpenStore(path)
	for i := 0; i < 50; i++ {
		_ = st.SaveMessage(Message{ID: string(rune('a'+i%26)) + string(rune('A'+i/26)), ChatJID: "a@s", Text: "הודעה", TS: int64(i)})
	}
	st.Close() // כמו תהליך שנהרג אחרי שמירה
	st2, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	defer st2.Close()
	if m, _ := st2.Messages("a@s", 100); len(m) != 50 {
		t.Fatalf("נמצאו %d מתוך 50", len(m))
	}
}

func TestSaveIsIdempotent(t *testing.T) { // וואטסאפ שולח שוב הודעה שלא אושרה
	st, _ := OpenStore(filepath.Join(t.TempDir(), "m.db"))
	defer st.Close()
	m := Message{ID: "x", ChatJID: "a@s", Text: "היי", TS: 1}
	_ = st.SaveMessage(m)
	_ = st.SaveMessage(m)
	if r, _ := st.Messages("a@s", 10); len(r) != 1 {
		t.Fatalf("כפילות: %d", len(r))
	}
}
