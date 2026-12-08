package ui

import (
	"context"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/Srindot/whatsapp-tui/internal/ai"
	"github.com/Srindot/whatsapp-tui/internal/messages"
)

// Assistant is the local model behind typing suggestions and reply drafts;
// *ai.Client implements it.
type Assistant interface {
	Complete(ctx context.Context, chat string, lines []ai.Line, typed string) (string, error)
	Draft(ctx context.Context, chat string, group bool, lines []ai.Line, hint string) (string, error)
}

// suggestDelay is the pause in typing after which a suggestion is asked for.
const suggestDelay = 350 * time.Millisecond

// suggestTickMsg fires suggestDelay after a keystroke; seq tells whether
// another one came since.
type suggestTickMsg struct{ seq int }

// suggestionMsg brings a suggestion for the text typed when it was asked.
type suggestionMsg struct {
	seq   int
	typed string
	text  string
}

// draftMsg brings a reply drafted for a message.
type draftMsg struct {
	chat string
	to   messages.Message
	text string
	err  error
}

// chatLines is the open chat as context for the model.
func (m Model) chatLines() []ai.Line {
	return m.linesUpTo(len(m.msgs) - 1)
}

// linesUpTo is the open chat up to and including message i.
func (m Model) linesUpTo(i int) []ai.Line {
	lines := make([]ai.Line, 0, i+1)
	for _, msg := range m.msgs[:i+1] {
		text := prettyTags(msg.Text)
		if isDeletedNote(msg) || strings.TrimSpace(text) == "" {
			continue
		}
		who := m.senderName(msg)
		if msg.FromMe {
			who = "Me"
		}
		lines = append(lines, ai.Line{Who: who, Text: text})
	}
	return lines
}

// typedChanged drops the current suggestion and, once typing pauses, asks
// for a new one. Call it after every edit of the input box.
func (m *Model) typedChanged() tea.Cmd {
	m.suggest = ""
	m.suggestSeq++
	if m.assistant == nil || !m.completeOn || m.current == nil || m.mention != nil || m.editing != nil {
		return nil
	}
	if strings.TrimSpace(m.compose.Value()) == "" || !m.cursorAtEnd() {
		return nil
	}
	seq := m.suggestSeq
	return tea.Tick(suggestDelay, func(time.Time) tea.Msg { return suggestTickMsg{seq: seq} })
}

// cursorAtEnd reports whether the cursor is after the last character.
func (m Model) cursorAtEnd() bool {
	lines := strings.Split(m.compose.Value(), "\n")
	if m.compose.Line() != len(lines)-1 {
		return false
	}
	li := m.compose.LineInfo()
	return li.RowOffset+li.ColumnOffset >= len([]rune(lines[len(lines)-1]))
}

// askSuggestion runs the model for the text typed now.
func (m Model) askSuggestion(seq int) tea.Cmd {
	if seq != m.suggestSeq || m.assistant == nil || m.current == nil || m.mode != modeInsert {
		return nil
	}
	a, chat, lines, typed := m.assistant, chatName(m.current), m.chatLines(), m.compose.Value()
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		text, err := a.Complete(ctx, chat, lines, typed)
		if err != nil {
			return suggestionMsg{seq: seq} // a missed suggestion isn't worth a message
		}
		return suggestionMsg{seq: seq, typed: typed, text: text}
	}
}

// showSuggestion keeps a suggestion that still fits what's typed.
func (m *Model) showSuggestion(msg suggestionMsg) {
	if msg.seq == m.suggestSeq && msg.typed == m.compose.Value() && m.mode == modeInsert {
		m.suggest = msg.text
	}
}

// acceptSuggestion adds the suggestion to the text (tab).
func (m *Model) acceptSuggestion() tea.Cmd {
	m.compose.SetValue(m.compose.Value() + m.suggest)
	m.compose.CursorEnd()
	m.fitCompose()
	return m.typedChanged() // and suggest how it goes on from there
}

// renderSuggestCompose draws the input with the suggestion greyed out after
// the cursor; only when the text is one line with room for it.
func (m Model) renderSuggestCompose() (string, bool) {
	value := m.compose.Value()
	if m.suggest == "" || strings.Contains(value, "\n") {
		return "", false
	}
	room := m.compose.Width() - lipgloss.Width(value) - 1
	if room < 2 {
		return "", false
	}
	cursor := lipgloss.NewStyle().Reverse(true).Foreground(pal.Rose)
	ghost := []rune(m.suggest)
	first, rest := " ", ""
	if len(ghost) > 0 {
		first, rest = string(ghost[0]), string(ghost[1:])
	}
	// the cursor sits on the suggestion's first character, as in shells
	return styleAccent.Render("❯ ") + styleBase.Render(value) + cursor.Render(first) +
		styleMuted.Render(ansi.Truncate(rest, room-1, "…")), true
}

// startDraft asks the model for a reply to sel (a in visual mode).
// draftRefusal says why sel can't get a reply draft now, or "".
func (m Model) draftRefusal(sel messages.Message) string {
	switch {
	case m.assistant == nil:
		return "reply drafts are off ([ai] in config.ini)"
	case strings.TrimSpace(m.compose.Value()) != "" && m.compose.Value() != m.lastDraft:
		return "the input box isn't empty; send or clear it first"
	case sel.FromMe:
		return "pick a message from someone else to draft a reply to"
	}
	return ""
}

// askGist asks what the reply should say (a in visual mode); the model
// can't know your plans, so a few words make a much better draft.
func (m Model) askGist(sel messages.Message) (tea.Model, tea.Cmd) {
	if why := m.draftRefusal(sel); why != "" {
		m.notice, m.noticeErr = why, true
		return m, nil
	}
	m.gist = true
	m.cmdline.Prompt = "reply saying: "
	m.cmdline.SetValue("")
	return m, m.cmdline.Focus()
}

// handleGist reads the gist; enter drafts (empty: the model guesses).
func (m Model) handleGist(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc":
		m.closeGist()
		return m, nil
	case "enter":
		hint := strings.TrimSpace(m.cmdline.Value())
		m.closeGist()
		if sel, ok := m.selected(); ok {
			return m.startDraft(sel, hint)
		}
		return m, nil
	}
	var cmd tea.Cmd
	m.cmdline, cmd = m.cmdline.Update(msg)
	return m, cmd
}

func (m *Model) closeGist() {
	m.gist = false
	m.cmdline.Blur()
	m.cmdline.Prompt = ":"
	m.cmdline.SetValue("")
}

func (m Model) renderGist() string {
	return m.cmdline.View() + styleDim.Render("  a few words (any language) · enter alone: let it guess · esc")
}

// startDraft asks the model for a reply to sel saying hint (may be "").
func (m Model) startDraft(sel messages.Message, hint string) (tea.Model, tea.Cmd) {
	if why := m.draftRefusal(sel); why != "" {
		m.notice, m.noticeErr = why, true
		return m, nil
	}
	// the conversation up to the message, not what came after it
	upTo := len(m.msgs) - 1
	for i, x := range m.msgs {
		if x.Id == sel.Id {
			upTo = i
		}
	}
	a, chat, name, group, lines := m.assistant, m.current.JID, chatName(m.current), isGroup(m.current.JID), m.linesUpTo(upTo)
	if len(lines) == 0 || lines[len(lines)-1].Who == "Me" {
		m.notice, m.noticeErr = "this message has no text to reply to", true
		return m, nil
	}
	m.notice, m.noticeErr = "Drafting a reply…", false
	return m, func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
		defer cancel()
		text, err := a.Draft(ctx, name, group, lines, hint)
		return draftMsg{chat: chat, to: sel, text: text, err: err}
	}
}

// showDraft puts a drafted reply in the input box, as a reply, to edit and
// send with enter.
func (m Model) showDraft(msg draftMsg) (tea.Model, tea.Cmd) {
	if msg.err != nil {
		m.notice, m.noticeErr = "Couldn't draft a reply: "+msg.err.Error(), true
		return m, nil
	}
	if m.current == nil || m.current.JID != msg.chat ||
		(strings.TrimSpace(m.compose.Value()) != "" && m.compose.Value() != m.lastDraft) {
		m.notice, m.noticeErr = "", false
		return m, nil // moved on meanwhile
	}
	m.notice, m.noticeErr = "Draft ready: edit it · enter sends · esc, v, a for another", false
	next, cmd := m.startReply(msg.to)
	nm := next.(Model)
	nm.lastDraft = msg.text
	nm.compose.SetValue(msg.text)
	nm.compose.CursorEnd()
	nm.fitCompose()
	return nm, cmd
}
