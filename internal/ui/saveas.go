package ui

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/Srindot/whatsapp-tui/internal/config"
	"github.com/Srindot/whatsapp-tui/internal/messages"
)

// askSaveAs asks where to save sel's media (S), starting from the download
// folder and the file's own name.
func (m Model) askSaveAs(sel messages.Message) (tea.Model, tea.Cmd) {
	if len(sel.Media) == 0 {
		m.notice, m.noticeErr = "this message has no downloadable media", true
		return m, nil
	}
	m.saveAs = &sel
	m.notice = ""
	m.cmdline.Prompt = "save as: "
	m.cmdline.SetValue(tildePath(filepath.Join(downloadDir(), messages.MediaFileName(sel))))
	m.cmdline.CursorEnd()
	return m, m.cmdline.Focus()
}

func (m *Model) closeSaveAs() {
	if m.saveAs == nil {
		return
	}
	m.saveAs = nil
	m.cmdline.Blur()
	m.cmdline.SetValue("")
	m.cmdline.Prompt = ":"
}

func (m Model) handleSaveAs(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc", "ctrl+c":
		m.closeSaveAs()
		return m, nil
	case "enter":
		target := strings.TrimSpace(m.cmdline.Value())
		sel := *m.saveAs
		m.closeSaveAs()
		if target == "" {
			return m, nil
		}
		return m, m.saveMediaAs(sel, target)
	}
	var cmd tea.Cmd
	m.cmdline, cmd = m.cmdline.Update(msg)
	return m, cmd
}

// saveMediaAs saves sel's media at target: into it when it's a folder (an
// existing one, or ending in /), else as that file. It never overwrites.
func (m Model) saveMediaAs(sel messages.Message, target string) tea.Cmd {
	a := m.actions
	folder := strings.HasSuffix(target, "/")
	path := config.ExpandPath(target)
	if st, err := os.Stat(path); err == nil && st.IsDir() {
		folder = true
	}
	return m.action("", func(ctx context.Context) (string, error) {
		if a == nil {
			return "", errors.New("downloads aren't available")
		}
		if folder {
			saved, err := a.SaveMedia(ctx, sel.Id, path)
			if err != nil {
				return "", err
			}
			return "Saved " + tildePath(saved), nil
		}
		src, err := a.MediaPath(ctx, sel.Id)
		if err != nil {
			return "", err
		}
		if err := copyNew(src, path); err != nil {
			return "", err
		}
		return "Saved " + tildePath(path), nil
	})
}

// copyNew copies src to a new file dst, making its folder.
func copyNew(src, dst string) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if errors.Is(err, os.ErrExist) {
		return fmt.Errorf("%s already exists: pick another name", tildePath(dst))
	}
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		os.Remove(dst)
		return err
	}
	return out.Close()
}
