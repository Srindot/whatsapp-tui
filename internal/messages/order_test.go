package messages

import "testing"

// Messages sent within the same second keep the order they arrived in:
// timestamps only have whole seconds.
func TestSameSecondMessagesKeepOrder(t *testing.T) {
	sm, _ := newTestSessionManager(t)
	chat := "91999@s.whatsapp.net"
	texts := []string{"first", "second", "third", "fourth"}
	for i, text := range texts {
		ts := uint64(100 + i/2) // two per second
		if err := sm.db.AddMessage(Message{Id: text, ChatId: chat, Timestamp: ts, Text: text}); err != nil {
			t.Fatal(err)
		}
	}
	check := func(name string, got []Message, want []string) {
		t.Helper()
		if len(got) != len(want) {
			t.Fatalf("%s: %d messages, want %d", name, len(got), len(want))
		}
		for i := range want {
			if got[i].Text != want[i] {
				t.Fatalf("%s: message %d is %q, want %q", name, i, got[i].Text, want[i])
			}
		}
	}
	latest, err := sm.db.GetLatestMessages(chat, 3)
	if err != nil {
		t.Fatal(err)
	}
	check("latest", latest, texts[1:])
	from, _ := sm.db.GetMessagesFrom(chat, 0, 10)
	check("from", from, texts)
	window, _ := sm.db.GetMessagesWindow(chat, 0, 10)
	check("window", window, texts)
	all, _ := sm.db.GetMessages(chat)
	check("all", all, texts)
}
