package ui

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/Srindot/whatsapp-tui/internal/emoji"
)

// Emoji while typing, two ways:
//   - ":cry" suggests matching emoji above the input box (tab or enter
//     picks); ":cry:" or ":cry " turns into 😢 by itself.
//   - ctrl+e opens a panel of all emoji, by category, with search.

const (
	emojiSuggestRows = 5
	emojiPanelRows   = 4 // rows of emoji in the panel
	emojiCell        = 4 // cells per emoji in the panel
	recentEmojiMax   = 32
)

// popular ones, for the Recent tab before you've used any
var starterEmoji = []string{"😂", "❤️", "👍", "😭", "🙏", "😊", "🔥", "😍", "🥲", "😅", "🎉", "🤣", "😢", "👀", "✨", "💀", "😘", "🥺", "😎", "🤔", "👌", "💯", "🙌", "😴"}

// emojiTabIcons stand for the panel's tabs: Recent, then emoji.Categories.
var emojiTabIcons = []string{"🕘", "😀", "👋", "🐻", "🍔", "🚗", "⚽", "💡", "💕", "🏁"}

// emojiSuggest is open while you type ":name".
type emojiSuggest struct {
	query  string
	cursor int
}

// emojiPanel is the ctrl+e panel.
type emojiPanel struct {
	tab    int // 0 is Recent, then emoji.Categories
	query  string
	cursor int
	offset int // first visible row
}

// ":name" being typed at the end; a space or colon before it so times
// (10:30) and links (https://) don't count
var (
	trailingEmoji = regexp.MustCompile(`(?:^|\s):([a-zA-Z0-9_+\-]{2,})$`)
	// ":name:" just closed, or ":name " just finished with a space
	finishedEmoji = regexp.MustCompile(`(?:^|\s)(:([a-zA-Z0-9_+\-]{2,})([: ]))$`)
)

// updateEmoji runs after an edit: it turns a finished ":name:" into its
// emoji and opens, narrows or closes the suggestions.
func (m *Model) updateEmoji() {
	v := m.compose.Value()
	if f := finishedEmoji.FindStringSubmatchIndex(v); f != nil {
		name, end := v[f[4]:f[5]], v[f[6]:f[7]]
		if char, ok := emoji.Lookup(name); ok {
			if end == ":" {
				end = ""
			}
			m.compose.SetValue(v[:f[2]] + char + end)
			m.useEmoji(char)
			m.fitCompose()
			m.emojiSug = nil
			return
		}
	}
	match := trailingEmoji.FindStringSubmatch(v)
	if match == nil || len(emoji.Search(match[1])) == 0 {
		m.emojiSug = nil
		return
	}
	if m.emojiSug == nil {
		m.emojiSug = &emojiSuggest{}
	}
	if m.emojiSug.query != match[1] {
		m.emojiSug.query, m.emojiSug.cursor = match[1], 0
	}
}

// handleEmojiSuggestKey handles keys while suggestions show; ok is false when
// the key is for the input box instead.
func (m *Model) handleEmojiSuggestKey(key string) (ok bool) {
	matches := emoji.Search(m.emojiSug.query)
	switch key {
	case "esc":
		m.emojiSug = nil
		return true
	case "ctrl+n", "down":
		m.emojiSug.cursor = (m.emojiSug.cursor + 1) % len(matches)
		return true
	case "ctrl+p", "up":
		m.emojiSug.cursor = (m.emojiSug.cursor - 1 + len(matches)) % len(matches)
		return true
	case "tab", "enter":
		e := matches[min(m.emojiSug.cursor, len(matches)-1)]
		v := m.compose.Value()
		m.compose.SetValue(v[:len(v)-len(":"+m.emojiSug.query)] + e.Char)
		m.useEmoji(e.Char)
		m.emojiSug = nil
		m.fitCompose()
		return true
	}
	return false
}

func (m Model) emojiSuggestRows() int {
	if m.emojiSug == nil {
		return 0
	}
	return min(len(emoji.Search(m.emojiSug.query)), emojiSuggestRows) + 1
}

func (m Model) renderEmojiSuggest(width int) string {
	matches := emoji.Search(m.emojiSug.query)
	lines := []string{styleDim.Render(" emoji · tab pick · ctrl+n/p move · esc close")}
	start := max(0, min(m.emojiSug.cursor-emojiSuggestRows+1, len(matches)-emojiSuggestRows))
	for i := start; i < len(matches) && i < start+emojiSuggestRows; i++ {
		sel := i == m.emojiSug.cursor
		fill := paint(lipgloss.NewStyle(), sel)
		marker := fill.Render("  ")
		if sel {
			marker = paint(styleAccent, sel).Render("▌ ")
		}
		e := matches[i]
		row := marker + fill.Render(e.Char+" ") + paint(styleBase, sel).Render(":"+e.Name()+":")
		if others := strings.Fields(e.Names)[1:]; len(others) > 0 {
			row += paint(styleMuted, sel).Render("  also :" + strings.Join(others, ": :") + ":")
		}
		lines = append(lines, fitRow(row, fill.Render(" "), width, fill))
	}
	return lipgloss.NewStyle().Width(width).MaxWidth(width).MaxHeight(m.emojiSuggestRows()).
		Render(strings.Join(lines, "\n"))
}

// ---------- the ctrl+e panel ----------

func (m *Model) toggleEmojiPanel() {
	if m.emojiPan != nil {
		m.emojiPan = nil
	} else {
		m.emojiPan = &emojiPanel{}
		m.emojiSug = nil
	}
	m.resize()
}

// panelEmoji is what the panel shows: search results, or the open tab.
func (m Model) panelEmoji() []string {
	p := m.emojiPan
	if p.query != "" {
		var out []string
		for _, e := range emoji.Search(p.query) {
			out = append(out, e.Char)
		}
		return out
	}
	if p.tab == 0 {
		return m.recentEmoji()
	}
	var out []string
	for _, e := range emoji.InCategory(p.tab - 1) {
		out = append(out, e.Char)
	}
	return out
}

func (m Model) emojiPerRow() int {
	return max((m.rightWidth()-2)/emojiCell, 1)
}

func (m *Model) handleEmojiPanel(key string, runes []rune) {
	p := m.emojiPan
	items := m.panelEmoji()
	perRow := m.emojiPerRow()
	move := func(d int) {
		if len(items) == 0 {
			return
		}
		p.cursor = min(max(p.cursor+d, 0), len(items)-1)
		r := p.cursor / perRow
		if r < p.offset {
			p.offset = r
		}
		if r >= p.offset+emojiPanelRows {
			p.offset = r - emojiPanelRows + 1
		}
	}
	switch key {
	case "esc", "ctrl+e":
		m.emojiPan = nil
	case "tab", "shift+tab":
		n := len(emoji.Categories) + 1
		if key == "tab" {
			p.tab = (p.tab + 1) % n
		} else {
			p.tab = (p.tab - 1 + n) % n
		}
		p.query, p.cursor, p.offset = "", 0, 0
	case "right", "ctrl+f":
		move(1)
	case "left", "ctrl+b":
		move(-1)
	case "down", "ctrl+n":
		move(perRow)
	case "up", "ctrl+p":
		move(-perRow)
	case "backspace":
		if p.query != "" {
			r := []rune(p.query)
			p.query, p.cursor, p.offset = string(r[:len(r)-1]), 0, 0
		}
	case "enter":
		if len(items) > 0 {
			char := items[p.cursor]
			m.compose.InsertString(char)
			m.useEmoji(char)
			m.fitCompose()
		}
		m.emojiPan = nil
	default:
		if len(runes) > 0 && key != " " {
			p.query += string(runes)
			p.cursor, p.offset = 0, 0
		}
	}
	m.resize()
}

func (m Model) emojiPanelRows() int {
	if m.emojiPan == nil {
		return 0
	}
	return emojiPanelRows + 2 // tabs or search line, the grid, the name line
}

func (m Model) renderEmojiPanel(width int) string {
	p := m.emojiPan
	var head string
	if p.query != "" {
		head = styleFilter.Render(" search: ") + styleBase.Render(p.query) + styleAccent.Render("▏")
	} else {
		names := append([]string{"Recent"}, emoji.Categories...)
		var b strings.Builder
		b.WriteString(" ")
		for i, icon := range emojiTabIcons {
			if i == p.tab {
				b.WriteString(lipgloss.NewStyle().Background(colorSelBg).Render(" " + icon + " "))
			} else {
				b.WriteString(" " + icon + " ")
			}
		}
		head = b.String() + "  " + styleAccent.Bold(true).Render(names[p.tab])
	}
	lines := []string{ansi.Truncate(head, width, "…")}

	items := m.panelEmoji()
	perRow := m.emojiPerRow()
	for r := p.offset; r < p.offset+emojiPanelRows; r++ {
		var row strings.Builder
		row.WriteString(" ")
		for i := r * perRow; i < (r+1)*perRow && i < len(items); i++ {
			cell := items[i]
			// every emoji takes 2 cells in the terminal (keycaps measure 1 but draw 2)
			pad := strings.Repeat(" ", emojiCell-3)
			if i == p.cursor {
				row.WriteString(lipgloss.NewStyle().Background(colorSelBg).Render(" " + cell + pad))
			} else {
				row.WriteString(" " + cell + pad)
			}
		}
		lines = append(lines, row.String())
	}

	var name string
	switch {
	case len(items) == 0:
		name = styleMuted.Render(" no emoji match")
	default:
		name = styleBase.Render(" " + items[p.cursor] + "  :" + emojiName(items[p.cursor]) + ":")
	}
	hint := styleDim.Render("type to search · arrows move · tab category · enter insert · esc ")
	lines = append(lines, fitRow(name, hint, width, lipgloss.NewStyle()))
	return lipgloss.NewStyle().Width(width).MaxWidth(width).MaxHeight(m.emojiPanelRows()).
		Render(strings.Join(lines, "\n"))
}

// emojiName is char's main shortcode, or "".
func emojiName(char string) string {
	for c := range emoji.Categories {
		for _, e := range emoji.InCategory(c) {
			if e.Char == char {
				return e.Name()
			}
		}
	}
	return ""
}

// ---------- recently used ----------

// recentEmoji is what you used last, filled up with popular ones.
func (m Model) recentEmoji() []string {
	out := append([]string(nil), m.recent...)
	for _, e := range starterEmoji {
		if len(out) >= recentEmojiMax {
			break
		}
		if !contains(out, e) {
			out = append(out, e)
		}
	}
	return out
}

// useEmoji moves char to the front of the recent ones and saves them.
func (m *Model) useEmoji(char string) {
	list := []string{char}
	for _, e := range m.recent {
		if e != char && len(list) < recentEmojiMax {
			list = append(list, e)
		}
	}
	m.recent = list
	if m.recentPath == "" {
		return
	}
	if data, err := json.Marshal(list); err == nil {
		_ = os.MkdirAll(filepath.Dir(m.recentPath), 0o755)
		_ = os.WriteFile(m.recentPath, data, 0o644)
	}
}

func loadRecentEmoji(path string) []string {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var list []string
	_ = json.Unmarshal(data, &list)
	return list
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}
