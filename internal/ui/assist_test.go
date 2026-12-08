package ui

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/Srindot/whatsapp-tui/internal/ai"
)

type fakeAssistant struct {
	mu     sync.Mutex
	typed  []string
	drafts []string // who was replied to
}

func (f *fakeAssistant) Complete(_ context.Context, _ string, _ []ai.Line, typed string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.typed = append(f.typed, typed)
	return " at 8", nil
}

func (f *fakeAssistant) Draft(_ context.Context, _ string, group bool, lines []ai.Line, hint string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	last := lines[len(lines)-1]
	f.drafts = append(f.drafts, fmt.Sprintf("%s|%s|%d lines|group=%v|%s", last.Who, last.Text, len(lines), group, hint))
	return fmt.Sprintf("draft %d", len(f.drafts)), nil
}

func assistModel(t *testing.T, f *fakeAssistant) Model {
	t.Helper()
	m := visualModel(t, &fakeActions{}, fakeClip{})
	m.assistant, m.completeOn = f, true
	return m
}

func TestSuggestionWhileTyping(t *testing.T) {
	f := &fakeAssistant{}
	m := assistModel(t, f)
	m, _ = keys(t, m, "i", "s", "e", "e")
	// typing more before the pause: only the last text is asked about
	m, cmds := keys(t, m, " ")
	m = drain(t, m, tea.Batch(cmds...))
	if len(f.typed) != 1 || f.typed[0] != "see " {
		t.Fatalf("asked for %q", f.typed)
	}
	if m.suggest != " at 8" {
		t.Fatalf("suggest %q", m.suggest)
	}
	if v := stripANSI(m.View()); !strings.Contains(v, "❯ see  at 8") {
		t.Fatalf("suggestion not shown:\n%s", v)
	}
	m, _ = press(t, m, tea.KeyTab)
	if m.compose.Value() != "see  at 8" {
		t.Fatalf("after tab: %q", m.compose.Value())
	}
	// any other key drops it
	m.suggest = " more"
	m, _ = keys(t, m, "x")
	if m.suggest != "" {
		t.Fatal("suggestion kept after typing on")
	}
}

func TestStaleSuggestionDropped(t *testing.T) {
	m := assistModel(t, &fakeAssistant{})
	m, _ = keys(t, m, "i", "h", "i")
	next, _ := m.Update(suggestionMsg{seq: m.suggestSeq, typed: "h", text: "ello"})
	if next.(Model).suggest != "" {
		t.Fatal("a suggestion for older text was shown")
	}
	next, _ = m.Update(suggestionMsg{seq: m.suggestSeq - 1, typed: "hi", text: " there"})
	if next.(Model).suggest != "" {
		t.Fatal("a superseded suggestion was shown")
	}
}

func TestNoSuggestionsWhenOff(t *testing.T) {
	f := &fakeAssistant{}
	m := assistModel(t, f)
	m.completeOn = false
	m, cmds := keys(t, m, "i", "h", "i")
	drain(t, m, tea.Batch(cmds...))
	if len(f.typed) != 0 {
		t.Fatal("asked for a suggestion with completion off")
	}
}

func TestDraftReply(t *testing.T) {
	f := &fakeAssistant{}
	m := assistModel(t, f)
	m, _ = keys(t, m, "v", "k", "k") // Arjun's "dinner at 8?"
	m, _ = keys(t, m, "a")
	if !m.gist || !strings.Contains(stripANSI(m.View()), "reply saying:") {
		t.Fatal("not asked for the gist")
	}
	m, _ = keys(t, m, "y", "e", "s", " ", "l", "a", "t", "e")
	m, cmd := press(t, m, tea.KeyEnter)
	if m.gist || m.notice != "Drafting a reply…" {
		t.Fatalf("gist %v notice %q", m.gist, m.notice)
	}
	m = drain(t, m, cmd)
	// only the conversation up to the chosen message, with the gist
	if len(f.drafts) != 1 || f.drafts[0] != "Arjun|dinner at 8?|1 lines|group=true|yes late" {
		t.Fatalf("drafts %v", f.drafts)
	}
	if m.mode != modeInsert || m.replyTo == nil || m.replyTo.Id != "m1" || m.compose.Value() != "draft 1" {
		t.Fatalf("mode %d replyTo %+v value %q", m.mode, m.replyTo, m.compose.Value())
	}
	// nothing is sent until enter
	if len(m.actions.(*fakeActions).replies) != 0 {
		t.Fatal("the draft was sent by itself")
	}
	// a again (from visual mode) replaces the untouched draft with another
	m, _ = keys(t, m, "esc", "v")
	m.sel = 0
	m, _ = keys(t, m, "a")
	m, cmd = press(t, m, tea.KeyEnter) // no gist: let it guess
	m = drain(t, m, cmd)
	if m.compose.Value() != "draft 2" || !strings.HasSuffix(f.drafts[1], "|") {
		t.Fatalf("second draft: %q (notice %q)", m.compose.Value(), m.notice)
	}
	// but not over something you typed
	m.compose.SetValue("draft 2, edited")
	m, _ = keys(t, m, "esc", "v")
	m.sel = 0
	m, _ = keys(t, m, "a")
	if !m.noticeErr || m.gist || m.compose.Value() != "draft 2, edited" {
		t.Fatalf("overwrote your edit: %q", m.compose.Value())
	}
}

func TestDraftRefusesOwnMessageAndFullInput(t *testing.T) {
	m := assistModel(t, &fakeAssistant{})
	m, _ = keys(t, m, "v", "a") // newest is yours
	if !m.noticeErr {
		t.Fatal("drafted a reply to your own message")
	}
	m.compose.SetValue("half typed")
	m, _ = keys(t, m, "k", "a")
	if !m.noticeErr || !strings.Contains(m.notice, "isn't empty") {
		t.Fatalf("notice %q", m.notice)
	}
}
