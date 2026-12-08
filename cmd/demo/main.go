// demo runs the interface on made-up chats, without a WhatsApp account:
// for trying it out and for the README's screenshots.
//
//	go run ./cmd/demo
//
// Nothing is sent anywhere; messages you write only appear on screen.
package main

import (
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"google.golang.org/protobuf/proto"

	"github.com/Srindot/whatsapp-tui/internal/messages"
	"github.com/Srindot/whatsapp-tui/internal/termimg"
	"github.com/Srindot/whatsapp-tui/internal/ui"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "demo:", err)
		os.Exit(1)
	}
}

func run() error {
	dir, err := os.MkdirTemp("", "whatsapp-tui-demo")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	photo := filepath.Join(dir, "photo.png")
	if err := drawPhoto(photo); err != nil {
		return err
	}

	now := time.Now()
	chats, history := demoData(now)
	commands := make(chan messages.Command, 8)
	opts := ui.Options{
		Theme:           "rose-pine",
		PaintBackground: true,
		Images:          termimg.Detect("auto"),
		Media:           media{photo: photo},
	}
	if opts.Images == termimg.ModeKitty {
		kitty, err := termimg.NewKitty(os.Stdout)
		if err != nil {
			opts.Images = termimg.ModeBlocks
		} else {
			opts.Kitty = kitty
			defer kitty.Close()
		}
	}
	b := &backend{history: history}
	opts.Actions = b
	p := tea.NewProgram(ui.New(commands, chats, opts), tea.WithAltScreen(), tea.WithMouseCellMotion())
	b.ui = ui.NewHandler(p.Send)
	go func() {
		b.ui.SetStatus(messages.SessionStatus{Connected: true})
		for c := range commands {
			switch c.Name {
			case "select":
				b.mu.Lock()
				b.ui.NewScreen(slices.Clone(b.history[c.Params[0]]))
				b.mu.Unlock()
			case "send":
				b.add(messages.Message{ChatId: c.Params[0], Text: c.Params[1]})
			}
		}
	}()
	_, err = p.Run()
	return err
}

// backend keeps the demo chats in memory and answers the interface.
type backend struct {
	mu      sync.Mutex
	history map[string][]messages.Message
	ui      *ui.Handler
}

// add shows a message you sent.
func (b *backend) add(msg messages.Message) {
	msg.Id, msg.FromMe, msg.Status = fmt.Sprint(time.Now().UnixNano()), true, messages.StatusRead
	msg.Timestamp = uint64(time.Now().Unix())
	b.mu.Lock()
	b.history[msg.ChatId] = append(b.history[msg.ChatId], msg)
	b.mu.Unlock()
	b.ui.NewMessage(msg)
}

// change edits a stored message and redraws its chat.
func (b *backend) change(m messages.Message, edit func(*messages.Message)) {
	b.mu.Lock()
	defer b.mu.Unlock()
	msgs := b.history[m.ChatId]
	for i := range msgs {
		if msgs[i].Id == m.Id {
			edit(&msgs[i])
		}
	}
	b.ui.NewScreen(slices.Clone(msgs))
}

var errDemo = errors.New("not available in the demo")

func (b *backend) SendReply(_ context.Context, chat, text string, q messages.Message, _ []string) error {
	quoted := q.ContactId
	if q.FromMe {
		quoted = ""
	}
	b.add(messages.Message{ChatId: chat, Text: text, QuotedID: q.Id, QuotedSender: quoted, QuotedText: q.Text})
	return nil
}

func (b *backend) SendReaction(_ context.Context, m messages.Message, emoji string) error {
	b.change(m, func(msg *messages.Message) {
		msg.Reactions = slices.DeleteFunc(msg.Reactions, func(r messages.Reaction) bool { return r.Sender == "" })
		if emoji != "" {
			msg.Reactions = append(msg.Reactions, messages.Reaction{Emoji: emoji})
		}
	})
	return nil
}

func (b *backend) EditMessage(_ context.Context, m messages.Message, text string, _ []string) error {
	b.change(m, func(msg *messages.Message) { msg.Text, msg.Edited = text, true })
	return nil
}

func (b *backend) VotePoll(_ context.Context, m messages.Message, choice []string) error {
	b.change(m, func(msg *messages.Message) {
		poll := *msg.Poll // the screen still shows the old one
		poll.Options = slices.Clone(poll.Options)
		msg.Poll = &poll
		for i := range poll.Options {
			o := &poll.Options[i]
			o.Voters = slices.DeleteFunc(slices.Clone(o.Voters), func(v string) bool { return v == "You" })
			o.Mine = slices.Contains(choice, o.Name)
			if o.Mine {
				o.Voters = append([]string{"You"}, o.Voters...)
			}
		}
	})
	return nil
}

func (b *backend) SaveMedia(context.Context, string, string) (string, error) { return "", errDemo }
func (b *backend) MediaPath(context.Context, string) (string, error)         { return "", errDemo }
func (b *backend) ResendMessage(context.Context, string) error               { return errDemo }
func (b *backend) DirectChat(context.Context, string) string                 { return "" }
func (b *backend) ChatName(context.Context, string) string                   { return "" }
func (b *backend) ChatInfo(context.Context, string) (messages.ChatInfo, error) {
	return messages.ChatInfo{}, errDemo
}

// media serves the one demo photo for every image message.
type media struct{ photo string }

func (m media) DownloadMedia(context.Context, string) (string, error)  { return m.photo, nil }
func (m media) ProfilePicture(context.Context, string) (string, error) { return "", nil }

const (
	trip   = "120363000000000001@g.us"
	design = "120363000000000002@g.us"
	maya   = "15550000001@s.whatsapp.net"
	leo    = "15550000002@s.whatsapp.net"
	priya  = "15550000003@s.whatsapp.net"
	sam    = "15550000004@s.whatsapp.net"
	mom    = "15550000005@s.whatsapp.net"
	jonas  = "15550000006@s.whatsapp.net"
	aiko   = "15550000007@s.whatsapp.net"
	omar   = "15550000008@s.whatsapp.net"
	dev    = "15550000009@s.whatsapp.net"
)

func demoData(now time.Time) ([]*messages.Conversation, map[string][]messages.Message) {
	ago := func(d time.Duration) uint64 { return uint64(now.Add(-d).Unix()) }
	from := func(chat, who, name string) messages.Message {
		return messages.Message{ChatId: chat, ContactId: who, ContactName: name, ContactShort: name}
	}

	var tripMsgs []messages.Message
	add := func(m messages.Message, id, text string, at time.Duration) {
		m.Id, m.Text, m.Timestamp = id, text, ago(at)
		tripMsgs = append(tripMsgs, m)
	}
	me := messages.Message{ChatId: trip, FromMe: true, Status: messages.StatusRead}
	add(from(trip, maya, "Maya"), "t1", "Okay it's official, the cabin is booked 🎉", 3*time.Hour)
	add(from(trip, leo, "Leo"), "t2", "LET'S GO", 3*time.Hour-time.Minute)
	add(from(trip, priya, "Priya"), "t3", "Friday to Sunday right? I'll take the day off", 3*time.Hour-2*time.Minute)
	add(me, "t4", "Yes! I can drive, the car fits five", 2*time.Hour)
	tripMsgs[len(tripMsgs)-1].Reactions = []messages.Reaction{{Sender: maya, Emoji: "❤️"}, {Sender: leo, Emoji: "🙌"}}
	add(from(trip, maya, "Maya"), "t5", "Here's the view from the deck, apparently", 90*time.Minute)
	photoMsg, _ := proto.Marshal(&waE2E.Message{ImageMessage: &waE2E.ImageMessage{
		Width: proto.Uint32(1200), Height: proto.Uint32(675), Mimetype: proto.String("image/png"),
	}})
	tripMsgs[len(tripMsgs)-1].MediaType, tripMsgs[len(tripMsgs)-1].Media = messages.MediaImage, photoMsg
	tripMsgs[len(tripMsgs)-1].Reactions = []messages.Reaction{{Sender: priya, Emoji: "😍"}, {Sender: sam, Emoji: "😍"}, {Emoji: "🔥"}}
	add(from(trip, sam, "Sam"), "t6", "I'm not coming back from this", 85*time.Minute)
	poll := from(trip, priya, "Priya")
	poll.MediaType = messages.MediaPoll
	poll.Poll = &messages.Poll{Question: "Dinner on Saturday?", Max: 1, Options: []messages.PollOption{
		{Name: "Cook at the cabin", Voters: []string{"You", "Maya", "Sam"}, Mine: true},
		{Name: "Pizza in town", Voters: []string{"Leo"}},
		{Name: "Barbecue by the lake", Voters: []string{"Priya"}},
	}}
	add(poll, "t7", "[POLL] Dinner on Saturday?", 40*time.Minute)
	reply := from(trip, leo, "Leo")
	reply.QuotedID, reply.QuotedSender, reply.QuotedText = "t4", "", "Yes! I can drive, the car fits five"
	add(reply, "t8", "Shotgun. I'm bringing the playlist", 20*time.Minute)
	add(from(trip, maya, "Maya"), "t9", "@15550000003 can you bring the board games?", 6*time.Minute)
	tripMsgs[len(tripMsgs)-1].Mentions = map[string]string{"15550000003": "Priya"}
	add(from(trip, priya, "Priya"), "t10", "Already packed 😌", 2*time.Minute)

	chat := func(id string, ms ...messages.Message) []messages.Message {
		for i := range ms {
			ms[i].ChatId, ms[i].Id = id, fmt.Sprintf("%s-%d", id, i)
		}
		return ms
	}
	in := func(text string, at time.Duration) messages.Message {
		return messages.Message{Text: text, Timestamp: ago(at)}
	}
	out := func(text string, at time.Duration) messages.Message {
		return messages.Message{Text: text, Timestamp: ago(at), FromMe: true, Status: messages.StatusRead}
	}
	history := map[string][]messages.Message{
		trip: tripMsgs,
		mom: chat(mom,
			in("Did you eat?", 50*time.Minute),
			out("Yes ma, pasta 🍝", 45*time.Minute),
			in("Call me this weekend ❤️", 30*time.Minute)),
		jonas: chat(jonas,
			out("Are we still on for climbing tomorrow?", 5*time.Hour),
			in("Yes! 7pm at the gym", 4*time.Hour),
			in("Bring chalk, I'm out", 4*time.Hour)),
	}

	conv := func(jid, name, preview string, at time.Duration, unread uint16) *messages.Conversation {
		return &messages.Conversation{JID: jid, Name: name, Preview: preview, LastMsgTime: int64(ago(at)), Unread: unread}
	}
	chats := []*messages.Conversation{
		conv(trip, "Cabin trip 🏔️", "Priya: Already packed 😌", 2*time.Minute, 0),
		conv(mom, "Mom", "Call me this weekend ❤️", 30*time.Minute, 1),
		conv(design, "Design team", "Aiko: new mockups are in the folder", 70*time.Minute, 12),
		conv(jonas, "Jonas", "Bring chalk, I'm out", 4*time.Hour, 0),
		conv(aiko, "Aiko", "📷 Photo", 6*time.Hour, 0),
		conv(omar, "Omar", "You: see you at 8", 26*time.Hour, 0),
		conv(dev, "Dev", "haha that bug again", 30*time.Hour, 0),
		conv(sam, "Sam", "You: sent the tickets", 50*time.Hour, 0),
	}
	chats[0].IsPinned, chats[1].IsPinned = true, true
	chats[2].Mentioned = true
	return chats, history
}

// drawPhoto paints a lake at sunset, standing in for a shared photo.
func drawPhoto(path string) error {
	const w, h = 1200, 675
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	mix := func(a, b color.RGBA, t float64) color.RGBA {
		l := func(x, y uint8) uint8 { return uint8(float64(x) + (float64(y)-float64(x))*t) }
		return color.RGBA{l(a.R, b.R), l(a.G, b.G), l(a.B, b.B), 255}
	}
	sky1, sky2 := color.RGBA{35, 33, 54, 255}, color.RGBA{234, 154, 151, 255}
	sun := color.RGBA{246, 193, 119, 255}
	far, near := color.RGBA{86, 82, 110, 255}, color.RGBA{42, 39, 63, 255}
	horizon := h * 62 / 100
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			c := mix(sky1, sky2, math.Pow(float64(y)/float64(horizon), 1.6))
			if d := math.Hypot(float64(x-w*62/100), float64(y-horizon+40)); d < 70 {
				c = sun
			}
			ridge := float64(horizon) - 110 - 60*math.Sin(float64(x)/150) - 30*math.Sin(float64(x)/47)
			if float64(y) > ridge {
				c = far
			}
			ridge2 := float64(horizon) - 40 - 50*math.Sin(float64(x)/210+2) - 15*math.Sin(float64(x)/33)
			if float64(y) > ridge2 {
				c = near
			}
			if y >= horizon { // the lake mirrors the sky, darker, with ripples
				my := 2*horizon - y - int(4*math.Sin(float64(y)/3+float64(x)/90))
				src := img.RGBAAt(x, max(my, 0))
				c = mix(src, color.RGBA{25, 23, 36, 255}, 0.45)
			}
			img.SetRGBA(x, y, c)
		}
	}
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	return png.Encode(f, img)
}
