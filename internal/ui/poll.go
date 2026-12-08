package ui

import (
	"context"
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/Srindot/whatsapp-tui/internal/messages"
)

// voteState is the open vote panel (space on a poll in visual mode).
type voteState struct {
	msg    messages.Message
	cursor int
	chosen []bool
}

// pollRule says how many options may be chosen.
func pollRule(p *messages.Poll) string {
	switch p.Max {
	case 0:
		return "select one or more"
	case 1:
		return "select one"
	}
	return fmt.Sprintf("select up to %d", p.Max)
}

// pollBlock renders a poll inside its bubble: the question, then each option
// with its votes as a bar.
func pollBlock(p *messages.Poll, maxInner int) []string {
	w := min(maxInner, 44)
	lines := formatText("📊 "+p.Question, w, styleBase.Bold(true), nil)
	votes := p.Voters()
	summary := fmt.Sprintf("%s · %d vote", pollRule(p), votes)
	if votes != 1 {
		summary += "s"
	}
	lines = append(lines, styleMuted.Render(ansi.Truncate(summary, w, "…")))
	for _, o := range p.Options {
		mark, name := styleMuted.Render("○ "), styleBase
		if o.Mine {
			mark, name = lipgloss.NewStyle().Foreground(colorWarm).Render("● "), styleBase.Foreground(colorWarm)
		}
		count := fmt.Sprint(len(o.Voters))
		label := ansi.Truncate(o.Name, w-4-len(count), "…")
		gap := max(w-2-lipgloss.Width(label)-len(count), 1)
		lines = append(lines, mark+name.Render(label)+strings.Repeat(" ", gap)+styleDim.Render(count))

		barW := w - 2
		filled := 0
		if votes > 0 {
			filled = (len(o.Voters)*barW + votes/2) / votes
		}
		barColor := pal.Muted
		if o.Mine {
			barColor = colorWarm
		}
		lines = append(lines, "  "+lipgloss.NewStyle().Foreground(barColor).Render(strings.Repeat("━", filled))+
			styleMuted.Render(strings.Repeat("─", barW-filled)))
	}
	return lines
}

// openVote opens the vote panel on a poll, with your current vote ticked.
func (m Model) openVote(sel messages.Message) (tea.Model, tea.Cmd) {
	if sel.Poll == nil || len(sel.Poll.Options) == 0 {
		return m, nil
	}
	v := &voteState{msg: sel, chosen: make([]bool, len(sel.Poll.Options))}
	for i, o := range sel.Poll.Options {
		v.chosen[i] = o.Mine
		if o.Mine && v.cursor == 0 {
			v.cursor = i
		}
	}
	m.vote = v
	m.resize()
	m.scrollToSelection()
	return m, nil
}

func (m *Model) closeVote() {
	m.vote = nil
	m.resize()
	m.scrollToSelection()
}

// toggleVote ticks or unticks option i; a one-choice poll keeps one ticked.
func (v *voteState) toggle(i int) {
	if v.msg.Poll.Max == 1 {
		was := v.chosen[i]
		for j := range v.chosen {
			v.chosen[j] = false
		}
		v.chosen[i] = !was
		return
	}
	v.chosen[i] = !v.chosen[i]
}

func (m Model) handleVote(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	v := m.vote
	n := len(v.chosen)
	key := msg.String()
	switch key {
	case "esc", "q":
		m.closeVote()
	case "j", "down", "ctrl+n":
		v.cursor = min(v.cursor+1, n-1)
	case "k", "up", "ctrl+p":
		v.cursor = max(v.cursor-1, 0)
	case " ", "space", "x":
		v.toggle(v.cursor)
	case "enter":
		var choice []string
		for i, c := range v.chosen {
			if c {
				choice = append(choice, v.msg.Poll.Options[i].Name)
			}
		}
		hadVoted := false
		for _, o := range v.msg.Poll.Options {
			hadVoted = hadVoted || o.Mine
		}
		if len(choice) == 0 && !hadVoted {
			// nothing ticked: enter votes for the option under the cursor
			choice = []string{v.msg.Poll.Options[v.cursor].Name}
		}
		if max := v.msg.Poll.Max; max > 0 && len(choice) > max {
			m.notice, m.noticeErr = fmt.Sprintf("this poll allows %d choice(s); untick some with space", max), true
			return m, nil
		}
		target := v.msg
		m.closeVote()
		if m.actions == nil {
			m.notice, m.noticeErr = "voting isn't available", true
			return m, nil
		}
		a := m.actions
		label := "Voted"
		if len(choice) == 0 {
			label = "Vote withdrawn"
		}
		return m, m.action(label, func(ctx context.Context) (string, error) {
			return "", a.VotePoll(ctx, target, choice)
		})
	default:
		if len(key) == 1 && key >= "1" && key <= "9" {
			if i := int(key[0] - '1'); i < n {
				v.cursor = i
				v.toggle(i)
			}
		}
	}
	return m, nil
}

// voteRows is the height of the vote panel.
func (m Model) voteRows() int {
	if m.vote == nil {
		return 0
	}
	return len(m.vote.chosen) + 1
}

func (m Model) renderVotePanel(width int) string {
	v := m.vote
	hint := "poll · j/k move · space tick · enter vote · esc cancel"
	if v.msg.Poll.Max == 1 {
		hint = "poll · j/k move · enter vote · space tick · esc cancel"
	}
	lines := []string{styleDim.Render(" " + ansi.Truncate(hint, width-2, "…"))}
	for i, o := range v.msg.Poll.Options {
		sel := i == v.cursor
		fill := paint(lipgloss.NewStyle(), sel)
		marker := fill.Render("  ")
		if sel {
			marker = paint(styleAccent, sel).Render("▌ ")
		}
		box := "[ ] "
		if v.msg.Poll.Max == 1 {
			box = "( ) "
		}
		boxStyle := paint(styleMuted, sel)
		if v.chosen[i] {
			box = strings.Replace(box, " ", "x", 1)
			if v.msg.Poll.Max == 1 {
				box = "(•) "
			}
			boxStyle = paint(lipgloss.NewStyle().Foreground(colorWarm), sel)
		}
		num := paint(styleFilter, sel).Render(fmt.Sprint(i+1) + " ")
		if i >= 9 {
			num = paint(styleFilter, sel).Render("  ")
		}
		left := marker + num + boxStyle.Render(box) + paint(styleBase, sel).Render(o.Name)
		right := ""
		if len(o.Voters) > 0 {
			right = paint(styleMuted, sel).Render(strings.Join(o.Voters, ", ") + " ")
		}
		// the voters' names give way to the option itself
		room := width - lipgloss.Width(left) - 1
		if lipgloss.Width(right) > room {
			right = paint(styleMuted, sel).Render(ansi.Truncate(strings.Join(o.Voters, ", "), max(room-1, 0), "…") + " ")
		}
		lines = append(lines, fitRow(ansi.Truncate(left, width, "…"), right, width, fill))
	}
	return lipgloss.NewStyle().Width(width).MaxWidth(width).MaxHeight(m.voteRows()).
		Render(strings.Join(lines, "\n"))
}
