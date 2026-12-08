package ui

import (
	"bytes"
	"fmt"
	"image/color"
	"image/jpeg"
	"regexp"
	"strconv"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"google.golang.org/protobuf/proto"

	"github.com/Srindot/whatsapp-tui/internal/messages"
	"github.com/Srindot/whatsapp-tui/internal/termimg"
)

var diacriticIndex = func() map[rune]int {
	m := map[rune]int{}
	for i, r := range termimgDiacritics() {
		m[r] = i
	}
	return m
}()

// placedImages decodes kitty Unicode placeholders in a screen the way kitty
// does (a cell without diacritics continues the cell on its left), and
// returns image id -> set of (row, col) cells shown.
func placedImages(t *testing.T, screen string) map[int]map[[2]int]bool {
	t.Helper()
	sgr := regexp.MustCompile("\x1b\\[([0-9;]*)m")
	out := map[int]map[[2]int]bool{}
	for _, line := range strings.Split(screen, "\n") {
		fg := -1
		prevID, prevRow, prevCol := -1, -1, -1
		rs := []rune(line)
		for i := 0; i < len(rs); i++ {
			if rs[i] == 0x1b {
				loc := sgr.FindStringSubmatchIndex(string(rs[i:]))
				if loc != nil && loc[0] == 0 {
					params := string(rs[i:])[loc[2]:loc[3]]
					if strings.HasPrefix(params, "38;2;") {
						p := strings.Split(params, ";")
						r, _ := strconv.Atoi(p[2])
						g, _ := strconv.Atoi(p[3])
						b, _ := strconv.Atoi(p[4])
						fg = r<<16 | g<<8 | b
					} else if params == "39" || params == "0" || params == "" {
						fg = -1
					}
					i += len([]rune(string(rs[i:])[:loc[1]])) - 1
					continue
				}
			}
			if rs[i] != 0x10EEEE {
				prevID = -1
				continue
			}
			row, col := -1, -1
			for i+1 < len(rs) {
				if d, ok := diacriticIndex[rs[i+1]]; ok {
					if row < 0 {
						row = d
					} else if col < 0 {
						col = d
					}
					i++
					continue
				}
				break
			}
			switch {
			case row < 0 && prevID == fg:
				row, col = prevRow, prevCol+1
			case col < 0 && prevID == fg && row == prevRow:
				col = prevCol + 1
			}
			if row < 0 || col < 0 || fg < 0 {
				t.Fatalf("placeholder cell without a position")
			}
			if out[fg] == nil {
				out[fg] = map[[2]int]bool{}
			}
			out[fg][[2]int{row, col}] = true
			prevID, prevRow, prevCol = fg, row, col
		}
	}
	return out
}

func TestStickerGridShowsWholeStickers(t *testing.T) {
	// styles must not break the placeholders, as in a real terminal
	lipgloss.SetColorProfile(termenv.TrueColor)
	defer lipgloss.SetColorProfile(termenv.Ascii)
	var out bytes.Buffer
	kitty, err := termimg.NewKitty(&out)
	if err != nil {
		t.Fatal(err)
	}
	defer kitty.Close()
	fs := &fakeStickers{stickers: stickerMsgs(24, messages.MediaSticker)}
	src := &fakeMedia{dir: t.TempDir(), mediaPath: "../termimg/testdata/anim_alpha_lossless.webp"}
	for _, h := range []int{24, 40} {
		m := New(make(chan messages.Command, 20), []*messages.Conversation{{JID: "c@s.whatsapp.net", Name: "C", LastMsgTime: 1}},
			Options{SidebarWidth: 38, Images: termimg.ModeKitty, Kitty: kitty, Media: src, Stickers: fs, Clipboard: fakeClip{}})
		m.img.cellW, m.img.cellH = 9, 19
		next, _ := m.Update(tea.WindowSizeMsg{Width: 110, Height: h})
		m = next.(Model)
		m, _ = keys(t, m, "enter")
		m, cmds := keys(t, m, "s")
		m = drain(t, m, tea.Batch(cmds...))

		perRow, rows := m.stickerGrid()
		for step := 0; step < 6; step++ { // browse down past the first screen
			view := m.View()
			if n := strings.Count(view, "\n") + 1; n != h {
				t.Fatalf("height %d, step %d: view has %d lines", h, step, n)
			}
			checkImagesIntact(t, view, fmt.Sprintf("height %d, step %d", h, step))
			imgs := placedImages(t, view)
			if len(imgs) == 0 {
				t.Fatalf("height %d: no stickers drawn", h)
			}
			for id, cells := range imgs {
				// every image must show all of its rows and columns
				maxR, maxC := 0, 0
				for c := range cells {
					maxR, maxC = max(maxR, c[0]), max(maxC, c[1])
				}
				if len(cells) != (maxR+1)*(maxC+1) || !cells[[2]int{0, 0}] {
					t.Fatalf("height %d, step %d: image %d is cut (%d of %dx%d cells)", h, step, id, len(cells), maxR+1, maxC+1)
				}
			}
			// the selected sticker's frame is on screen and its corners line up
			plain := stripANSI(view)
			if strings.Count(plain, "╭") != 1 || strings.Count(plain, "╰") != 1 {
				t.Fatalf("height %d, step %d (cursor %d, %d per row, %d rows): selection not fully visible",
					h, step, m.stk.cursor[tabStickers], perRow, rows)
			}
			if col := frameColumns(plain); len(col) != 1 {
				t.Fatalf("height %d, step %d: frame edges misaligned: left edges at columns %v", h, step, col)
			}
			m, cmds = keys(t, m, "j")
			m = drain(t, m, tea.Batch(cmds...))
		}
	}
}

func termimgDiacritics() []rune { return termimg.Diacritics() }

// checkImagesIntact fails unless every image in screen is drawn as one
// rectangle: image row r on screen line top+r, image column c at screen
// column left+c. (A wrapped line tears an image into strips.)
func checkImagesIntact(t *testing.T, screen, what string) {
	t.Helper()
	sgr := regexp.MustCompile("^\x1b\\[[0-9;]*m")
	origin := map[int][2]int{} // image id -> screen (line, col) of its cell (0, 0)
	for li, line := range strings.Split(screen, "\n") {
		fg, col := -1, 0
		prevID, prevRow, prevCol := -1, -1, -1
		rs := []rune(line)
		for i := 0; i < len(rs); i++ {
			if loc := sgr.FindStringIndex(string(rs[i:])); loc != nil {
				params := strings.TrimSuffix(strings.TrimPrefix(string(rs[i:])[:loc[1]], "\x1b["), "m")
				if p := strings.Split(params, ";"); len(p) == 5 && p[0] == "38" && p[1] == "2" {
					r, _ := strconv.Atoi(p[2])
					g, _ := strconv.Atoi(p[3])
					b, _ := strconv.Atoi(p[4])
					fg = r<<16 | g<<8 | b
				} else if params == "39" || params == "0" || params == "" {
					fg = -1
				}
				i += len([]rune(string(rs[i:])[:loc[1]])) - 1
				continue
			}
			if rs[i] != 0x10EEEE {
				prevID = -1
				col += ansi.StringWidth(string(rs[i]))
				continue
			}
			row, c := -1, -1
			for i+1 < len(rs) {
				d, ok := diacriticIndex[rs[i+1]]
				if !ok {
					break
				}
				if row < 0 {
					row = d
				} else if c < 0 {
					c = d
				}
				i++
			}
			if row < 0 && prevID == fg {
				row, c = prevRow, prevCol+1
			}
			if row < 0 || c < 0 {
				t.Fatalf("%s: line %d, column %d: image cell with no position (a torn image)", what, li, col)
			}
			want := [2]int{li - row, col - c}
			if o, ok := origin[fg]; !ok {
				origin[fg] = want
			} else if o != want {
				t.Fatalf("%s: image %d row %d col %d is at line %d column %d, apart from the rest of it",
					what, fg, row, c, li, col)
			}
			prevID, prevRow, prevCol = fg, row, c
			col++
		}
	}
}

// frameColumns returns the distinct columns of the frame's left edge
// (╭, │ and ╰), ignoring placeholder cells' zero-width diacritics.
func frameColumns(plain string) map[int]bool {
	cols := map[int]bool{}
	for _, line := range strings.Split(plain, "\n") {
		col := 0
		for _, r := range line {
			if _, ok := diacriticIndex[r]; ok {
				continue
			}
			if r == '╭' || r == '╰' {
				cols[col] = true
			}
			if r == '│' && col < 3 { // the first-column cell's left edge only
				cols[col] = true
			}
			col++
		}
	}
	return cols
}

// gifMsgs are GIFs with an embedded thumbnail, so they draw without ffmpeg.
func gifMsgs(t *testing.T, n int) []messages.Message {
	t.Helper()
	var thumb bytes.Buffer
	if err := jpeg.Encode(&thumb, fill(96, 54, color.RGBA{200, 120, 40, 255}), nil); err != nil {
		t.Fatal(err)
	}
	var out []messages.Message
	for i := 0; i < n; i++ {
		pm := &waE2E.Message{VideoMessage: &waE2E.VideoMessage{GifPlayback: proto.Bool(true),
			Width: proto.Uint32(480), Height: proto.Uint32(270), JPEGThumbnail: thumb.Bytes()}}
		typ, blob := messagesExtract(pm)
		out = append(out, messages.Message{Id: fmt.Sprintf("gif%d", i), ChatId: "x", MediaType: typ, Media: blob})
	}
	return out
}

func TestStickerAndGIFGridsFitTheScreen(t *testing.T) {
	lipgloss.SetColorProfile(termenv.TrueColor)
	defer lipgloss.SetColorProfile(termenv.Ascii)
	var out bytes.Buffer
	kitty, err := termimg.NewKitty(&out)
	if err != nil {
		t.Fatal(err)
	}
	defer kitty.Close()
	fs := &fakeStickers{stickers: stickerMsgs(30, messages.MediaSticker), gifs: gifMsgs(t, 30)}
	for _, w := range []int{60, 80, 85, 103, 110, 140, 200, 211} {
		for _, tab := range []string{"stickers", "gifs"} {
			m := New(make(chan messages.Command, 20), []*messages.Conversation{{JID: "c@s.whatsapp.net", Name: "C", LastMsgTime: 1}},
				Options{SidebarWidth: 38, Images: termimg.ModeKitty, Kitty: kitty, Media: &fakeMedia{dir: t.TempDir(), failDL: true},
					Stickers: fs, Clipboard: fakeClip{}})
			m.img.cellW, m.img.cellH = 9, 19
			next, _ := m.Update(tea.WindowSizeMsg{Width: w, Height: 50})
			m = next.(Model)
			m, _ = keys(t, m, "enter")
			m, cmds := keys(t, m, "s")
			m = drain(t, m, tea.Batch(cmds...))
			if tab == "gifs" {
				m, cmds = keys(t, m, "tab")
				m = drain(t, m, tea.Batch(cmds...))
			}
			view := m.View()
			for i, line := range strings.Split(view, "\n") {
				if lw := ansi.StringWidth(line); lw > w {
					t.Fatalf("width %d, %s: line %d is %d wide", w, tab, i, lw)
				}
			}
			checkImagesIntact(t, view, fmt.Sprintf("width %d, %s", w, tab))
			imgs := placedImages(t, view)
			if len(imgs) == 0 && tab == "gifs" {
				t.Fatalf("width %d, %s: nothing drawn", w, tab)
			}
			for id, cells := range imgs {
				maxR, maxC := 0, 0
				for c := range cells {
					maxR, maxC = max(maxR, c[0]), max(maxC, c[1])
				}
				if len(cells) != (maxR+1)*(maxC+1) {
					t.Fatalf("width %d, %s: image %d is broken up (%d of %dx%d cells)", w, tab, id, len(cells), maxR+1, maxC+1)
				}
			}
		}
	}
}
