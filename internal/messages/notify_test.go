package messages

import (
	"sync"
	"testing"
	"time"

	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
	"google.golang.org/protobuf/proto"
)

func TestNotifierOncePerMessageAndCooldown(t *testing.T) {
	var n notifier
	t0 := time.Now()
	if !n.allow("a", "m1", t0) {
		t.Fatal("first message didn't notify")
	}
	if n.allow("a", "m1", t0.Add(time.Minute)) {
		t.Fatal("a re-sent copy notified again")
	}
	if n.allow("a", "m2", t0.Add(3*time.Second)) {
		t.Fatal("a burst in one chat notified twice")
	}
	if !n.allow("b", "m3", t0.Add(3*time.Second)) {
		t.Fatal("another chat was held back")
	}
	if !n.allow("a", "m4", t0.Add(notifyCooldown+time.Second)) {
		t.Fatal("chat stayed quiet after the cooldown")
	}
	n.clear("a")
	if !n.allow("a", "m5", t0.Add(notifyCooldown+2*time.Second)) {
		t.Fatal("opening the chat didn't reset its cooldown")
	}
}

func TestResentMessageNotifiesAndCountsOnce(t *testing.T) {
	sm, _ := newTestSessionManager(t)
	var mu sync.Mutex
	shown := 0
	done := make(chan struct{}, 10)
	sm.notifier.send = func(string, string) error {
		mu.Lock()
		shown++
		mu.Unlock()
		done <- struct{}{}
		return nil
	}
	sm.eventHandler = &eventHandler{sm: sm}
	chat := types.NewJID("91111", types.DefaultUserServer)
	evt := &events.Message{
		Info: types.MessageInfo{
			ID:            "DUP1",
			Timestamp:     time.Now(),
			MessageSource: types.MessageSource{Chat: chat, Sender: chat},
		},
		Message: &waE2E.Message{Conversation: proto.String("hello")},
	}
	for i := 0; i < 3; i++ {
		sm.eventHandler.processIncomingMessage(evt, "hello", "hello")
	}
	<-done
	time.Sleep(50 * time.Millisecond)
	mu.Lock()
	defer mu.Unlock()
	if shown != 1 {
		t.Fatalf("notified %d times for one message", shown)
	}
	if u := sm.convByJID[chat.String()].Unread; u != 1 {
		t.Fatalf("unread %d, want 1", u)
	}
}
