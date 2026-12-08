package messages

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/proto/waWeb"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
	"google.golang.org/protobuf/proto"
)

// MediaPoll marks a poll; Message.Media then holds the poll's creation message.
const MediaPoll = "poll"

// Poll is a poll with its current votes, filled in when loading a chat.
type Poll struct {
	Question string
	Options  []PollOption
	Max      int // how many options one person may choose; 0 means any number
}

// PollOption is one answer of a poll and who chose it.
type PollOption struct {
	Name   string
	Voters []string // display names; "You" for yourself
	Mine   bool
}

// Voters is the number of people who voted.
func (p *Poll) Voters() int {
	seen := map[string]bool{}
	for _, o := range p.Options {
		for _, v := range o.Voters {
			seen[v] = true
		}
	}
	return len(seen)
}

// pollCreation returns the poll msg creates, whichever version it uses.
func pollCreation(msg *waE2E.Message) *waE2E.PollCreationMessage {
	for _, p := range []*waE2E.PollCreationMessage{
		msg.GetPollCreationMessage(), msg.GetPollCreationMessageV2(), msg.GetPollCreationMessageV3(),
		msg.GetPollCreationMessageV5(), msg.GetPollCreationMessageV6(),
	} {
		if p != nil {
			return p
		}
	}
	return nil
}

// pollOnly is msg reduced to its poll, keeping the version it was sent as
// (a reply quoting it shows the poll on the phone).
func pollOnly(msg *waE2E.Message) *waE2E.Message {
	switch {
	case msg.GetPollCreationMessage() != nil:
		return &waE2E.Message{PollCreationMessage: msg.GetPollCreationMessage()}
	case msg.GetPollCreationMessageV2() != nil:
		return &waE2E.Message{PollCreationMessageV2: msg.GetPollCreationMessageV2()}
	case msg.GetPollCreationMessageV3() != nil:
		return &waE2E.Message{PollCreationMessageV3: msg.GetPollCreationMessageV3()}
	case msg.GetPollCreationMessageV5() != nil:
		return &waE2E.Message{PollCreationMessageV5: msg.GetPollCreationMessageV5()}
	case msg.GetPollCreationMessageV6() != nil:
		return &waE2E.Message{PollCreationMessageV6: msg.GetPollCreationMessageV6()}
	}
	return nil
}

// optionHash is how a vote names an option.
func optionHash(name string) string {
	h := sha256.Sum256([]byte(name))
	return hex.EncodeToString(h[:])
}

func hexHashes(hashes [][]byte) []string {
	out := make([]string, len(hashes))
	for i, h := range hashes {
		out[i] = hex.EncodeToString(h)
	}
	return out
}

// storePollKey remembers the chat and sender a poll arrived with: votes are
// encrypted for those exact addresses (often LIDs), which the stored message
// no longer has.
func (sm *SessionManager) storePollKey(info types.MessageInfo, msg *waE2E.Message) {
	if pollCreation(msg) == nil {
		return
	}
	if err := sm.db.SetPollKey(info.ID, info.Chat.ToNonAD().String(), info.Sender.ToNonAD().String()); err != nil {
		sm.debugf("store poll key: %v", err)
	}
}

// voterID is how a voter is stored: "" for yourself, else their JID (phone
// number when known).
func (sm *SessionManager) voterID(ctx context.Context, jid types.JID, fromMe bool) string {
	if fromMe {
		return ""
	}
	return sm.pnForLID(ctx, jid.ToNonAD()).String()
}

// handlePollVote decrypts and stores a vote. raw must be the event as
// received: the vote is encrypted for the original (LID) addresses.
func (sm *SessionManager) handlePollVote(ctx context.Context, raw *events.Message) bool {
	update := raw.Message.GetPollUpdateMessage()
	if update == nil {
		return false
	}
	client := sm.getClient()
	if client == nil {
		return true
	}
	vote, err := client.DecryptPollVote(ctx, raw)
	if err != nil {
		sm.debugf("poll vote %s: %v", raw.Info.ID, err)
		return true
	}
	pollID := update.GetPollCreationMessageKey().GetID()
	voter := sm.voterID(ctx, raw.Info.Sender, raw.Info.IsFromMe)
	ts := update.GetSenderTimestampMS()
	if ts == 0 {
		ts = raw.Info.Timestamp.UnixMilli()
	}
	if err := sm.db.SetPollVote(pollID, voter, hexHashes(vote.GetSelectedOptions()), ts); err != nil {
		sm.debugf("store poll vote: %v", err)
	}
	return true
}

// storeHistoryVotes stores the (already decrypted) votes history sync
// delivers with a poll.
func (sm *SessionManager) storeHistoryVotes(ctx context.Context, chat types.JID, pollID string, updates []*waWeb.PollUpdate) {
	for _, u := range updates {
		key := u.GetPollUpdateMessageKey()
		who := key.GetParticipant()
		if who == "" {
			who = key.GetRemoteJID()
		}
		if who == "" {
			who = chat.String()
		}
		jid, err := types.ParseJID(who)
		if err != nil && !key.GetFromMe() {
			continue
		}
		voter := sm.voterID(ctx, jid, key.GetFromMe())
		if err := sm.db.SetPollVote(pollID, voter, hexHashes(u.GetVote().GetSelectedOptions()), u.GetSenderTimestampMS()); err != nil {
			sm.debugf("store poll vote: %v", err)
		}
	}
}

// attachPolls fills in Message.Poll for the polls among msgs.
func (sm *SessionManager) attachPolls(msgs []Message) {
	var ids []string
	for _, m := range msgs {
		if m.MediaType == MediaPoll {
			ids = append(ids, m.Id)
		}
	}
	if len(ids) == 0 {
		return
	}
	votes, err := sm.db.GetPollVotes(ids)
	if err != nil {
		sm.debugf("load poll votes: %v", err)
	}
	names := map[string]string{"": "You"}
	name := func(voter string) string {
		if n, ok := names[voter]; ok {
			return n
		}
		n := "+" + strings.Split(voter, "@")[0]
		if jid, err := types.ParseJID(voter); err == nil {
			n = sm.contactName(context.Background(), jid)
		}
		names[voter] = n
		return n
	}
	for i := range msgs {
		if msgs[i].MediaType != MediaPoll {
			continue
		}
		p := msgs[i].decodePoll()
		if p == nil {
			continue
		}
		byHash := map[string]int{}
		for j, o := range p.Options {
			byHash[optionHash(o.Name)] = j
		}
		for voter, hashes := range votes[msgs[i].Id] {
			for _, h := range hashes {
				if j, ok := byHash[h]; ok {
					p.Options[j].Voters = append(p.Options[j].Voters, name(voter))
					p.Options[j].Mine = p.Options[j].Mine || voter == ""
				}
			}
		}
		msgs[i].Poll = p
	}
}

// decodePoll reads the poll stored in m.Media, without votes.
func (m Message) decodePoll() *Poll {
	var pm waE2E.Message
	if len(m.Media) == 0 || proto.Unmarshal(m.Media, &pm) != nil {
		return nil
	}
	pc := pollCreation(&pm)
	if pc == nil {
		return nil
	}
	p := &Poll{Question: pc.GetName(), Max: int(pc.GetSelectableOptionsCount())}
	for _, o := range pc.GetOptions() {
		p.Options = append(p.Options, PollOption{Name: o.GetOptionName()})
	}
	if p.Max >= len(p.Options) {
		p.Max = 0
	}
	return p
}

// VotePoll votes for the options named in choice (none withdraws your vote).
// Safe from any goroutine.
func (sm *SessionManager) VotePoll(ctx context.Context, m Message, choice []string) error {
	client := sm.getClient()
	if client == nil || !client.IsConnected() {
		return errors.New("not connected to WhatsApp")
	}
	p := m.decodePoll()
	if p == nil {
		return errors.New("not a poll")
	}
	if p.Max > 0 && len(choice) > p.Max {
		return fmt.Errorf("this poll allows at most %d choices", p.Max)
	}
	chatStr, senderStr, err := sm.db.GetPollKey(m.Id)
	if err != nil || chatStr == "" {
		// arrived before this was stored: the addresses we have
		chatStr = m.ChatId
		sender, err := sm.senderJID(m)
		if err != nil {
			return err
		}
		senderStr = sender.String()
	}
	chat, err := types.ParseJID(chatStr)
	if err != nil {
		return fmt.Errorf("invalid chat %q: %w", chatStr, err)
	}
	sender, err := types.ParseJID(senderStr)
	if err != nil {
		return fmt.Errorf("invalid sender %q: %w", senderStr, err)
	}
	info := &types.MessageInfo{
		MessageSource: types.MessageSource{
			Chat: chat, Sender: sender, IsFromMe: m.FromMe, IsGroup: chat.Server == types.GroupServer,
		},
		ID: m.Id,
	}
	vote, err := client.BuildPollVote(ctx, info, choice)
	if err != nil {
		return fmt.Errorf("prepare vote: %w", err)
	}
	if _, err := client.SendMessage(ctx, chat, vote); err != nil {
		return fmt.Errorf("send vote: %w", err)
	}
	hashes := make([]string, len(choice))
	for i, c := range choice {
		hashes[i] = optionHash(c)
	}
	if err := sm.db.SetPollVote(m.Id, "", hashes, time.Now().UnixMilli()); err != nil {
		return fmt.Errorf("save vote: %w", err)
	}
	sm.refreshIfOpen(m.ChatId)
	return nil
}
