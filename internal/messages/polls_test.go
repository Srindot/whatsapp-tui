package messages

import (
	"context"
	"encoding/hex"
	"testing"

	"go.mau.fi/whatsmeow/proto/waCommon"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/proto/waWeb"
	"go.mau.fi/whatsmeow/types"
	"google.golang.org/protobuf/proto"
)

func testPoll(max uint32, opts ...string) *waE2E.PollCreationMessage {
	p := &waE2E.PollCreationMessage{Name: proto.String("Dinner?"), SelectableOptionsCount: proto.Uint32(max)}
	for _, o := range opts {
		p.Options = append(p.Options, &waE2E.PollCreationMessage_Option{OptionName: proto.String(o)})
	}
	return p
}

func hashes(opts ...string) []string {
	out := make([]string, len(opts))
	for i, o := range opts {
		out[i] = optionHash(o)
	}
	return out
}

func TestPollIsShownAndStored(t *testing.T) {
	// polls sent from the phone come as V3; all versions are polls
	for _, msg := range []*waE2E.Message{
		{PollCreationMessage: testPoll(1, "Pizza", "Thai")},
		{PollCreationMessageV3: testPoll(1, "Pizza", "Thai")},
		{PollCreationMessageV5: testPoll(1, "Pizza", "Thai")},
	} {
		text, preview := extractMessageContent(msg)
		if text != "[POLL] Dinner?" || preview != text {
			t.Fatalf("text %q preview %q", text, preview)
		}
		typ, media := extractMedia(msg)
		if typ != MediaPoll || media == nil {
			t.Fatalf("media %q %v", typ, media)
		}
		p := Message{MediaType: typ, Media: media}.decodePoll()
		if p == nil || p.Question != "Dinner?" || len(p.Options) != 2 || p.Max != 1 {
			t.Fatalf("decoded %+v", p)
		}
	}
}

func TestPollVotesAttached(t *testing.T) {
	sm, _ := newTestSessionManager(t)
	_, media := extractMedia(&waE2E.Message{PollCreationMessageV3: testPoll(0, "Pizza", "Thai", "Tacos")})
	msgs := []Message{{Id: "P1", MediaType: MediaPoll, Media: media}, {Id: "T1", Text: "hi"}}

	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(sm.db.SetPollVote("P1", "", hashes("Pizza", "Tacos"), 100))
	must(sm.db.SetPollVote("P1", "91111@s.whatsapp.net", hashes("Thai"), 100))
	must(sm.db.SetPollVote("P1", "91222@s.whatsapp.net", hashes("Pizza"), 200))
	// an older vote doesn't overwrite a newer one; a withdrawn one counts for nothing
	must(sm.db.SetPollVote("P1", "91222@s.whatsapp.net", hashes("Thai"), 150))
	must(sm.db.SetPollVote("P1", "91333@s.whatsapp.net", hashes("Pizza"), 100))
	must(sm.db.SetPollVote("P1", "91333@s.whatsapp.net", nil, 300))

	sm.attachPolls(msgs)
	p := msgs[0].Poll
	if p == nil || msgs[1].Poll != nil {
		t.Fatalf("polls attached: %+v / %+v", msgs[0].Poll, msgs[1].Poll)
	}
	if p.Max != 0 {
		t.Fatalf("multi-choice poll has Max %d", p.Max)
	}
	got := map[string]int{}
	for _, o := range p.Options {
		got[o.Name] = len(o.Voters)
	}
	if got["Pizza"] != 2 || got["Thai"] != 1 || got["Tacos"] != 1 {
		t.Fatalf("counts %v", got)
	}
	if !p.Options[0].Mine || p.Options[1].Mine || !p.Options[2].Mine {
		t.Fatalf("your votes: %+v", p.Options)
	}
	if p.Voters() != 3 {
		t.Fatalf("voters %d, want 3", p.Voters())
	}
}

func TestHistoryPollVotes(t *testing.T) {
	sm, _ := newTestSessionManager(t)
	chat := types.NewJID("222", types.GroupServer)
	sm.storeHistoryVotes(context.Background(), chat, "P1", []*waWeb.PollUpdate{
		{
			PollUpdateMessageKey: &waCommon.MessageKey{FromMe: proto.Bool(true), RemoteJID: proto.String(chat.String())},
			Vote:                 &waE2E.PollVoteMessage{SelectedOptions: [][]byte{mustHex(optionHash("Thai"))}},
			SenderTimestampMS:    proto.Int64(10),
		},
		{
			PollUpdateMessageKey: &waCommon.MessageKey{Participant: proto.String("91111:3@s.whatsapp.net"), RemoteJID: proto.String(chat.String())},
			Vote:                 &waE2E.PollVoteMessage{SelectedOptions: [][]byte{mustHex(optionHash("Pizza"))}},
			SenderTimestampMS:    proto.Int64(10),
		},
	})
	votes, err := sm.db.GetPollVotes([]string{"P1"})
	if err != nil {
		t.Fatal(err)
	}
	if v := votes["P1"][""]; len(v) != 1 || v[0] != optionHash("Thai") {
		t.Fatalf("your vote %v", v)
	}
	if v := votes["P1"]["91111@s.whatsapp.net"]; len(v) != 1 || v[0] != optionHash("Pizza") {
		t.Fatalf("their vote (device part dropped) %v; all %v", v, votes)
	}
}

func TestPollKeyKept(t *testing.T) {
	sm, _ := newTestSessionManager(t)
	info := types.MessageInfo{ID: "P1", MessageSource: types.MessageSource{
		Chat: types.NewJID("222", types.GroupServer), Sender: types.NewADJID("777", 0, 5).ToNonAD(),
	}}
	info.Sender.Server = types.HiddenUserServer
	sm.storePollKey(info, &waE2E.Message{PollCreationMessageV3: testPoll(1, "a", "b")})
	sm.storePollKey(types.MessageInfo{ID: "T1"}, &waE2E.Message{Conversation: proto.String("hi")})
	chat, sender, err := sm.db.GetPollKey("P1")
	if err != nil || chat != "222@g.us" || sender != "777@lid" {
		t.Fatalf("poll key %q %q %v", chat, sender, err)
	}
	if chat, _, _ := sm.db.GetPollKey("T1"); chat != "" {
		t.Fatal("a key was stored for a message that isn't a poll")
	}
}

func mustHex(s string) []byte {
	b, _ := hex.DecodeString(s)
	return b
}
