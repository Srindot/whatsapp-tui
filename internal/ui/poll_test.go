package ui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/Srindot/whatsapp-tui/internal/messages"
)

func pollMsgs(max int) []messages.Message {
	ms := groupMsgs()
	return append(ms, messages.Message{
		Id: "P1", ChatId: groupJID, ContactId: "91111@s.whatsapp.net", ContactShort: "Arjun", Timestamp: 1700000300,
		Text: "[POLL] Where to?", MediaType: messages.MediaPoll,
		Poll: &messages.Poll{Question: "Where to?", Max: max, Options: []messages.PollOption{
			{Name: "Pizza place", Voters: []string{"Arjun", "Priya"}},
			{Name: "Thai", Voters: []string{"You"}, Mine: true},
			{Name: "Tacos"},
		}},
	})
}

func TestPollRendersWithVotes(t *testing.T) {
	m := visualModel(t, &fakeActions{}, fakeClip{})
	next, _ := m.Update(screenMsg(pollMsgs(1)))
	v := stripANSI(next.(Model).View())
	for _, want := range []string{"📊 Where to?", "select one · 3 votes", "○ Pizza place", "● Thai", "○ Tacos"} {
		if !strings.Contains(v, want) {
			t.Fatalf("missing %q:\n%s", want, v)
		}
	}
	if strings.Contains(v, "[POLL]") {
		t.Fatal("the raw tag shows")
	}
}

func TestVoteOnPoll(t *testing.T) {
	a := &fakeActions{}
	m := visualModel(t, a, fakeClip{})
	next, _ := m.Update(screenMsg(pollMsgs(1)))
	m = next.(Model)
	vpBefore := m.vp.Height
	m, _ = keys(t, m, "v", " ")
	if m.vote == nil || m.vote.cursor != 1 || !m.vote.chosen[1] {
		t.Fatalf("vote panel %+v, want it open on your current vote", m.vote)
	}
	if m.vp.Height != vpBefore-4 {
		t.Fatalf("viewport %d -> %d, want room for the panel", vpBefore, m.vp.Height)
	}
	v := stripANSI(m.View())
	if !strings.Contains(v, "(•) Thai") || !strings.Contains(v, "Arjun, Priya") {
		t.Fatalf("panel:\n%s", v)
	}
	// one-choice poll: ticking another option moves the vote
	m, _ = keys(t, m, "1")
	if !m.vote.chosen[0] || m.vote.chosen[1] {
		t.Fatalf("chosen %v", m.vote.chosen)
	}
	m, cmd := press(t, m, tea.KeyEnter)
	if m.vote != nil || m.vp.Height != vpBefore {
		t.Fatal("panel still open after voting")
	}
	drain(t, m, cmd)
	if len(a.votes) != 1 || a.votes[0] != "P1|Pizza place" {
		t.Fatalf("votes %v", a.votes)
	}
}

func TestVoteMultiAndWithdraw(t *testing.T) {
	a := &fakeActions{}
	m := visualModel(t, a, fakeClip{})
	next, _ := m.Update(screenMsg(pollMsgs(0)))
	m = next.(Model)
	m, _ = keys(t, m, "v", " ", "j", " ")
	if !m.vote.chosen[1] || !m.vote.chosen[2] {
		t.Fatalf("chosen %v", m.vote.chosen)
	}
	m, cmd := press(t, m, tea.KeyEnter)
	m = drain(t, m, cmd)
	// untick everything: withdraws the vote
	m, _ = keys(t, m, " ", "2") // still in visual mode after voting
	m, cmd = press(t, m, tea.KeyEnter)
	drain(t, m, cmd)
	if len(a.votes) != 2 || a.votes[0] != "P1|Thai,Tacos" || a.votes[1] != "P1|" {
		t.Fatalf("votes %v", a.votes)
	}
}

func TestReplyKeepsQuotedMessageMarked(t *testing.T) {
	m := visualModel(t, &fakeActions{}, fakeClip{})
	m, _ = keys(t, m, "v", "k", "k", "enter")
	if m.replyTo == nil || m.replyTo.Id != "m1" {
		t.Fatalf("replying to %+v", m.replyTo)
	}
	if m.sel != 0 {
		t.Fatalf("sel %d, want the replied-to message", m.sel)
	}
	if !strings.Contains(m.vp.View(), "▌") {
		t.Fatal("the replied-to message isn't marked on screen")
	}
}
