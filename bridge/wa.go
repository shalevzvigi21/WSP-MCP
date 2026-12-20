package main

import (
	"context"
	"database/sql"
	"fmt"
	"log"
	"os"
	"strings"
	"time"

	"github.com/mdp/qrterminal/v3"
	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/store/sqlstore"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
	waLog "go.mau.fi/whatsmeow/util/log"
	"google.golang.org/protobuf/proto"
)

// WAClient is the real WhatsApp (linked device) connection. It implements Sender.
type WAClient struct {
	cl *whatsmeow.Client
}

func digits(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// ConnectWA opens (or pairs, via QR in the terminal) the session stored in sessionPath.
// expectedPhone guards against accidentally pairing the personal WhatsApp: if the paired
// number differs, the session is refused and we log out.
func ConnectWA(ctx context.Context, sessionPath, expectedPhone string, save func(Message) error, process func(Message), st *Store) (*WAClient, error) {
	db, err := sql.Open("sqlite", "file:"+sessionPath+"?_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)")
	if err != nil {
		return nil, err
	}
	container := sqlstore.NewWithDB(db, "sqlite3", waLog.Noop)
	if err := container.Upgrade(ctx); err != nil {
		return nil, err
	}
	dev, err := container.GetFirstDevice(ctx)
	if err != nil {
		return nil, err
	}
	cl := whatsmeow.NewClient(dev, waLog.Noop)
	cl.SynchronousAck = true // אישור קבלה לוואטסאפ רק אחרי שהמטפל חזר, כלומר אחרי השמירה
	w := &WAClient{cl: cl}

	cl.AddEventHandlerWithSuccessStatus(func(ev any) bool {
		switch m := ev.(type) {
		case *events.Message:
			msg, ok := w.toMessage(ctx, m)
			if !ok {
				return true
			}
			st.SetPushName(msg.ChatJID, m.Info.PushName)
			if err := save(msg); err != nil {
				return false // לא מאשרים: וואטסאפ ישלח שוב
			}
			go process(msg)
		case *events.LoggedOut:
			_ = st.KVSet("needs_pairing", "1")
			log.Println("הסשן נותק מהטלפון: נדרש צימוד מחדש (QR)")
		case *events.Disconnected:
			log.Println("החיבור נותק, מתחבר מחדש אוטומטית")
		case *events.Connected:
			_ = st.KVSet("needs_pairing", "0")
		}
		return true
	})

	if cl.Store.ID == nil {
		qrChan, _ := cl.GetQRChannel(ctx)
		if err := connectWithRetry(ctx, cl); err != nil {
			return nil, err
		}
		fmt.Println("סרוק את הקוד מתוך WhatsApp Business ← הגדרות ← מכשירים מקושרים ← קישור מכשיר:")
		for item := range qrChan {
			switch item.Event {
			case "code":
				qrterminal.GenerateHalfBlock(item.Code, qrterminal.L, os.Stdout)
			case "success":
				fmt.Println("החיבור הושלם.")
			case "timeout":
				return nil, fmt.Errorf("פג תוקף הקוד, הפעל שוב")
			}
		}
	} else if err := connectWithRetry(ctx, cl); err != nil {
		return nil, err
	}

	if expectedPhone != "" && cl.Store.ID != nil && digits(cl.Store.ID.User) != digits(expectedPhone) {
		_ = cl.Logout(ctx)
		return nil, fmt.Errorf("המספר המקושר אינו המספר הצפוי (EXPECTED_PHONE). התנתקתי כדי להגן על הוואטסאפ האישי")
	}
	return w, nil
}

// resolveChat maps a hidden-user (LID) chat to the real phone-number JID when known.
func (w *WAClient) resolveChat(ctx context.Context, m *events.Message) types.JID {
	chat := m.Info.Chat
	if chat.Server != types.HiddenUserServer {
		return chat
	}
	alt := m.Info.SenderAlt
	if m.Info.IsFromMe {
		alt = m.Info.RecipientAlt
	}
	if !alt.IsEmpty() {
		return alt.ToNonAD()
	}
	if pn, err := w.cl.Store.LIDs.GetPNForLID(ctx, chat); err == nil && !pn.IsEmpty() {
		return pn.ToNonAD()
	}
	return chat
}

func (w *WAClient) toMessage(ctx context.Context, m *events.Message) (Message, bool) {
	text := m.Message.GetConversation()
	if text == "" {
		text = m.Message.GetExtendedTextMessage().GetText()
	}
	if text == "" || m.Info.IsGroup || m.Info.Chat.Server == types.BroadcastServer {
		return Message{}, false // רק שיחות פרטיות עם טקסט
	}
	return Message{ID: m.Info.ID, ChatJID: w.resolveChat(ctx, m).String(), Sender: m.Info.Sender.String(),
		FromMe: m.Info.IsFromMe, Text: text, TS: m.Info.Timestamp.Unix()}, true
}

func (w *WAClient) SendText(ctx context.Context, jid, text string) (string, error) {
	to, err := types.ParseJID(jid)
	if err != nil {
		return "", err
	}
	// "מקליד..." קצר לפני שליחה, כמו משתמש אנושי
	_ = w.cl.SendChatPresence(ctx, to, types.ChatPresenceComposing, types.ChatPresenceMediaText)
	time.Sleep(time.Duration(800+len(text)*20) * time.Millisecond)
	resp, err := w.cl.SendMessage(ctx, to, &waE2E.Message{Conversation: proto.String(text)})
	_ = w.cl.SendChatPresence(ctx, to, types.ChatPresencePaused, types.ChatPresenceMediaText)
	return resp.ID, err
}

func (w *WAClient) IsConnected() bool { return w.cl.IsConnected() && w.cl.IsLoggedIn() }

func (w *WAClient) Close() { w.cl.Disconnect() }

// connectWithRetry tries a few times with growing pauses, and explains likely causes in Hebrew.
func connectWithRetry(ctx context.Context, cl *whatsmeow.Client) error {
	var err error
	for i, wait := 0, 3*time.Second; i < 5; i, wait = i+1, wait*2 {
		if err = cl.Connect(); err == nil {
			return nil
		}
		fmt.Printf("ניסיון חיבור %d/5 נכשל. מנסה שוב בעוד %v...\n", i+1, wait)
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(wait):
		}
	}
	fmt.Println("לא הצלחתי להתחבר לשרתי וואטסאפ. סיבות נפוצות: סינון אינטרנט (למשל NetFree), VPN או תוכנת אבטחה שחוסמים WebSocket, או חסימה זמנית ברשת.")
	fmt.Println("נסה: לכבות VPN, לחבר את המחשב ל-Hotspot של הטלפון, או לבקש מספק הסינון לפתוח את web.whatsapp.com.")
	return err
}
