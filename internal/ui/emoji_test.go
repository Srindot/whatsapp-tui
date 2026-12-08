package ui

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/charmbracelet/bubbles/cursor"
	tea "github.com/charmbracelet/bubbletea"

	"github.com/Srindot/whatsapp-tui/internal/messages"
	"github.com/Srindot/whatsapp-tui/internal/termimg"
)

func emojiModel(t *testing.T, opts Options) Model {
	t.Helper()
	opts.SidebarWidth, opts.Images = 38, termimg.ModeOff
	m := New(make(chan messages.Command, 10), []*messages.Conversation{{JID: "1@s.whatsapp.net", Name: "Priya", LastMsgTime: 1}}, opts)
	m.compose.Cursor.SetMode(cursor.CursorStatic)
	next, _ := m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	m = next.(Model)
	m, _ = keys(t, m, "enter", "i")
	return m
}

func ctrl(t *testing.T, m Model, k tea.KeyType) Model {
	t.Helper()
	next, cmd := m.Update(tea.KeyMsg{Type: k})
	return drain(t, next.(Model), cmd)
}

func TestEmojiShortcodes(t *testing.T) {
	m := emojiModel(t, Options{})

	// ":cry:" turns into the emoji by itself, and so does ":cry "
	m = typeText(t, m, "oh no :cry: ")
	if got := m.compose.Value(); got != "oh no 😢 " {
		t.Fatalf("closing colon: %q", got)
	}
	m = typeText(t, m, ":joy ok")
	if got := m.compose.Value(); got != "oh no 😢 😂 ok" {
		t.Fatalf("space after a name: %q", got)
	}

	// times, links and unknown names are left alone
	m.compose.SetValue("")
	m = typeText(t, m, "at 10:30 see https://x.y :notathing: :o ")
	if got := m.compose.Value(); got != "at 10:30 see https://x.y :notathing: :o " {
		t.Fatalf("changed plain text: %q", got)
	}
	if m.emojiSug != nil {
		t.Fatal("suggestions open for plain text")
	}
}

func TestEmojiSuggestions(t *testing.T) {
	m := emojiModel(t, Options{})
	m = typeText(t, m, "so :tea")
	if m.emojiSug == nil {
		t.Fatal("no suggestions for :tea")
	}
	v := stripANSI(m.View())
	if !strings.Contains(v, ":tea:") || !strings.Contains(v, "tab pick") {
		t.Fatalf("suggestions not shown:\n%s", v)
	}
	// down then tab picks the second match; enter doesn't send while open
	first := m.compose.Value()
	m = ctrl(t, m, tea.KeyDown)
	m = ctrl(t, m, tea.KeyEnter)
	if m.emojiSug != nil || m.compose.Value() == first || strings.Contains(m.compose.Value(), ":") {
		t.Fatalf("pick: %q (open %v)", m.compose.Value(), m.emojiSug != nil)
	}
	// esc closes them first and stays in insert mode
	m = typeText(t, m, " :sm")
	m = ctrl(t, m, tea.KeyEsc)
	if m.emojiSug != nil || m.mode != modeInsert {
		t.Fatalf("esc: open %v mode %d", m.emojiSug != nil, m.mode)
	}
}

func TestEmojiPanel(t *testing.T) {
	recent := filepath.Join(t.TempDir(), "recent.json")
	m := emojiModel(t, Options{RecentEmoji: recent})
	m = typeText(t, m, "hi ")
	m = ctrl(t, m, tea.KeyCtrlE)
	if m.emojiPan == nil {
		t.Fatal("ctrl+e didn't open the panel")
	}
	v := stripANSI(m.View())
	if !strings.Contains(v, "Recent") || !strings.Contains(v, "🐻") || !strings.Contains(v, "😂") {
		t.Fatalf("panel not shown:\n%s", v)
	}
	// typing searches (not the message), enter inserts at the cursor
	m = typeText(t, m, "fire")
	if m.compose.Value() != "hi " {
		t.Fatalf("typing went into the message: %q", m.compose.Value())
	}
	if v := stripANSI(m.View()); !strings.Contains(v, "search: fire") || !strings.Contains(v, ":fire:") {
		t.Fatalf("search not shown:\n%s", v)
	}
	m = ctrl(t, m, tea.KeyEnter)
	if m.emojiPan != nil || m.compose.Value() != "hi 🔥" || m.mode != modeInsert {
		t.Fatalf("insert: %q open %v", m.compose.Value(), m.emojiPan != nil)
	}

	// used emoji come first in Recent, and are remembered
	m = emojiModel(t, Options{RecentEmoji: recent})
	if r := m.recentEmoji(); r[0] != "🔥" {
		t.Fatalf("recent = %v", r[:3])
	}
	// tab goes through the categories; arrows move
	m = ctrl(t, m, tea.KeyCtrlE)
	m = ctrl(t, m, tea.KeyTab)
	if m.emojiPan.tab != 1 {
		t.Fatalf("tab = %d", m.emojiPan.tab)
	}
	m = ctrl(t, m, tea.KeyRight)
	m = ctrl(t, m, tea.KeyDown)
	if m.emojiPan.cursor != 1+m.emojiPerRow() {
		t.Fatalf("cursor = %d", m.emojiPan.cursor)
	}
	// esc and ctrl+e close it
	m = ctrl(t, m, tea.KeyEsc)
	if m.emojiPan != nil || m.mode != modeInsert {
		t.Fatal("esc didn't close the panel")
	}
}

func TestEmojiAndStickerKeysFromNormalMode(t *testing.T) {
	fs := &fakeStickers{stickers: stickerMsgs(2, messages.MediaSticker)}
	m := emojiModel(t, Options{Stickers: fs})
	m = ctrl(t, m, tea.KeyCtrlS) // while typing
	if m.stk == nil {
		t.Fatal("ctrl+s didn't open the stickers while typing")
	}
	m, _ = keys(t, m, "esc")
	m = ctrl(t, m, tea.KeyEsc) // to normal mode
	m = ctrl(t, m, tea.KeyCtrlE)
	if m.emojiPan == nil || m.mode != modeInsert {
		t.Fatalf("ctrl+e in normal mode: panel %v mode %d", m.emojiPan != nil, m.mode)
	}
}
