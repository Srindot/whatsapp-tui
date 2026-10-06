package ui

import (
	"fmt"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/Srindot/whatsapp-tui/internal/messages"
	"github.com/Srindot/whatsapp-tui/internal/termimg"
)

// jumpChat: 100 messages; the screen shows the newest 50. m95 replies to m60
// (on screen), m96 replies to m10 (only in the full history).
func jumpChat(t *testing.T) (Model, *fakeGlobal) {
	t.Helper()
	jid := "u@s.whatsapp.net"
	var all []messages.Message
	for i := 0; i < 100; i++ {
		all = append(all, messages.Message{Id: fmt.Sprint("m", i), ChatId: jid, ContactId: jid,
			Timestamp: uint64(1700000000 + i*60), Text: fmt.Sprint("message ", i)})
	}
	all[95].QuotedID, all[95].QuotedText = "m60", "message 60"
	all[96].QuotedID, all[96].QuotedText = "m10", "message 10"
	fg := &fakeGlobal{chats: map[string][]messages.Message{jid: all}}
	m := New(make(chan messages.Command, 10), []*messages.Conversation{{JID: jid, Name: "Mom", LastMsgTime: 9}},
		Options{SidebarWidth: 38, Images: termimg.ModeOff, GlobalSearcher: fg})
	next, _ := m.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
	m = next.(Model)
	m, _ = keys(t, m, "enter")
	next, _ = m.Update(screenMsg(all[50:]))
	return next.(Model), fg
}

func selectedID(m Model) string {
	if s, ok := m.selected(); ok {
		return s.Id
	}
	return ""
}

func TestGJumpsToOriginalOnScreen(t *testing.T) {
	m, fg := jumpChat(t)
	m, _ = keys(t, m, "v", "G", "k", "k", "k", "k") // m95
	if selectedID(m) != "m95" {
		t.Fatalf("setup: selected %s", selectedID(m))
	}
	m, _ = keys(t, m, "g")
	if selectedID(m) != "m60" || m.mode != modeVisual {
		t.Fatalf("g: selected %s mode %d", selectedID(m), m.mode)
	}
	if len(fg.loads) != 0 {
		t.Fatal("loaded history for a message already on screen")
	}
	// leaving visual mode stays there (not back to the bottom)
	m, _ = keys(t, m, "esc")
	if v := stripANSI(m.vp.View()); !strings.Contains(v, "message 60") || m.vp.AtBottom() {
		t.Fatalf("after esc the view moved away from the original:\n%s", v)
	}
}

func TestGLoadsOlderOriginal(t *testing.T) {
	m, fg := jumpChat(t)
	m, _ = keys(t, m, "v", "G", "k", "k", "k") // m96, replying to m10
	m, cmds := keys(t, m, "g")
	m = drain(t, m, tea.Batch(cmds...))
	if len(fg.loads) != 1 || selectedID(m) != "m10" {
		t.Fatalf("loads %v, selected %s", fg.loads, selectedID(m))
	}
	// a routine refresh with just the latest screen doesn't drop the
	// loaded history (and pull you back down)
	latest := fg.chats["u@s.whatsapp.net"][50:]
	next, _ := m.Update(screenMsg(latest))
	m = next.(Model)
	if selectedID(m) != "m10" || !strings.Contains(stripANSI(m.vp.View()), "message 10") {
		t.Fatalf("refresh lost the original: selected %s", selectedID(m))
	}
	// reopening the chat starts fresh
	m, _ = keys(t, m, "esc", "backspace", "enter")
	if m.olderLoaded {
		t.Fatal("olderLoaded should reset when the chat is reopened")
	}
}

func TestGOnPlainMessageAndGg(t *testing.T) {
	m, _ := jumpChat(t)
	m, _ = keys(t, m, "v", "G") // m99: not a reply
	m, _ = keys(t, m, "g", "g") // still: top
	if m.sel != 0 {
		t.Fatalf("gg: sel %d", m.sel)
	}
	// gg on a reply: first g jumps, second goes to the top
	m, _ = keys(t, m, "G", "k", "k", "k", "k", "g", "g")
	if m.sel != 0 {
		t.Fatalf("gg on a reply: sel %d", m.sel)
	}
}
