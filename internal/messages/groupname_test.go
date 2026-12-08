package messages

import (
	"testing"
	"time"

	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
	"google.golang.org/protobuf/proto"
)

func groupMsg(id string, group types.JID) *events.Message {
	sender := types.NewJID("91111", types.DefaultUserServer)
	return &events.Message{
		Info: types.MessageInfo{
			ID:        id,
			Timestamp: time.Now().Add(-time.Hour), // missed while offline: no notification
			MessageSource: types.MessageSource{
				Chat: group, Sender: sender, IsGroup: true,
			},
		},
		Message: &waE2E.Message{Conversation: proto.String("hi " + id)},
	}
}

func TestGroupMessagesDontWaitForNames(t *testing.T) {
	sm, _ := newTestSessionManager(t)
	sm.eventHandler = &eventHandler{sm: sm}
	known := types.NewJID("111", types.GroupServer)
	unknown := types.NewJID("222", types.GroupServer)
	sm.cacheGroupName(known, "Hostel")

	start := time.Now()
	for i := 0; i < 200; i++ {
		g := known
		if i%2 == 1 {
			g = unknown
		}
		evt := groupMsg("M"+string(rune('A'+i%26))+time.Now().Format("150405.000000000"), g)
		sm.eventHandler.processIncomingMessage(evt, "hi", "hi")
	}
	if d := time.Since(start); d > 5*time.Second {
		t.Fatalf("200 group messages took %v", d)
	}
	if n := sm.convByJID[known.String()].Name; n != "Hostel" {
		t.Fatalf("known group named %q", n)
	}
	if n := sm.convByJID[unknown.String()].Name; n != "Group Chat" {
		t.Fatalf("unknown group named %q, want the placeholder until its name arrives", n)
	}
}
