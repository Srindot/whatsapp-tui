// Package ai talks to a local Ollama server for typing suggestions and
// reply drafts. Nothing leaves the machine, and nothing is ever sent to a
// chat without you pressing enter.
package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
)

// Line is one message of the conversation given as context.
type Line struct {
	Who  string // sender name; "Me" for you
	Text string
}

// Client is an Ollama server running one model.
type Client struct {
	URL        string // e.g. http://127.0.0.1:11434
	Model      string // for typing suggestions: small and quick
	DraftModel string // for reply drafts; "" uses Model
	HTTP       *http.Client
}

// New returns a client for model on the Ollama server at url.
func New(url, model string) *Client {
	return &Client{
		URL:   strings.TrimRight(url, "/"),
		Model: model,
		HTTP:  &http.Client{}, // callers set deadlines: loading a model can take minutes
	}
}

// keepAlive keeps the model loaded between suggestions, so they come quickly.
const keepAlive = "30m"

// contextLines is how much of the chat a request includes.
const contextLines = 12

func transcript(chat string, lines []Line) string {
	if len(lines) > contextLines {
		lines = lines[len(lines)-contextLines:]
	}
	var b strings.Builder
	fmt.Fprintf(&b, "WhatsApp chat: %s\n\n", chat)
	for _, l := range lines {
		text := strings.ReplaceAll(strings.TrimSpace(l.Text), "\n", " ")
		if text == "" {
			continue
		}
		fmt.Fprintf(&b, "%s: %s\n", l.Who, text)
	}
	return b.String()
}

// Complete suggests how the message you're typing goes on: the few words
// that follow typed (with their leading space, if any), or "".
func (c *Client) Complete(ctx context.Context, chat string, lines []Line, typed string) (string, error) {
	// a raw prompt the model simply continues, which also finishes a word
	// cut off mid-way
	prompt := transcript(chat, lines) + "Me: " + typed
	var resp struct {
		Response string `json:"response"`
	}
	err := c.post(ctx, "/api/generate", map[string]any{
		"model":      c.Model,
		"prompt":     prompt,
		"raw":        true,
		"stream":     false,
		"keep_alive": keepAlive,
		"options": map[string]any{
			"num_predict": 16,
			"temperature": 0.2,
			"stop":        []string{"\n"},
		},
	}, &resp)
	if err != nil {
		return "", err
	}
	return cleanCompletion(typed, resp.Response), nil
}

// cleanCompletion trims a raw continuation to a few words on one line.
func cleanCompletion(typed, out string) string {
	out, _, _ = strings.Cut(out, "\n")
	out = strings.TrimRight(out, " ")
	// at most 8 words; the last one may be cut off by the token limit
	words := strings.Fields(out)
	if len(words) == 0 {
		return ""
	}
	if len(words) > 8 {
		words = words[:8]
	}
	lead := ""
	if strings.HasPrefix(out, " ") && !strings.HasSuffix(typed, " ") {
		lead = " "
	}
	return lead + strings.Join(words, " ")
}

// draftLines is how much of the conversation a draft sees.
const draftLines = 40

// Draft writes your reply to the last message of lines (the conversation up
// to it, oldest first), for you to edit. In a group, others' messages carry
// their names. hint, if given, is the gist of what you want to say.
func (c *Client) Draft(ctx context.Context, chat string, group bool, lines []Line, hint string) (string, error) {
	if len(lines) == 0 || lines[len(lines)-1].Who == "Me" {
		return "", errors.New("nothing to reply to")
	}
	var resp struct {
		Message struct {
			Content string `json:"content"`
		} `json:"message"`
	}
	model := c.DraftModel
	if model == "" {
		model = c.Model
	}
	err := c.post(ctx, "/api/chat", map[string]any{
		"model":      model,
		"stream":     false,
		"keep_alive": keepAlive,
		"messages":   draftMessages(chat, group, lines, hint),
		"options":    map[string]any{"temperature": 0.5, "num_predict": 100},
	}, &resp)
	if err != nil {
		return "", err
	}
	text := cleanDraft(resp.Message.Content)
	if text == "" {
		return "", errors.New("the model returned nothing")
	}
	return text, nil
}

// draftMessages lays the chat out as a conversation the model takes part
// in: your messages are its own earlier turns, so its next turn is written
// as you rather than as an assistant describing a reply.
func draftMessages(chat string, group bool, lines []Line, hint string) []map[string]string {
	sys := "You are texting on WhatsApp as the user, in their chat with " + chat + ". " +
		"Write exactly what they would send next: same language and script (including Hinglish or other mixes), " +
		"same slang, casing, emoji habits and length. Usually one short message. " +
		"Answer what was actually said and don't sound like an assistant. " +
		"Only use emoji if the user does. Output only the message text."
	if group {
		sys += " This is a group chat; others' messages start with their name."
	}
	if hint = strings.TrimSpace(hint); hint != "" {
		sys += "\n\nWhat the user wants to say (write this as their message, in their words): " + hint
	} else {
		sys += " You don't know their plans or facts beyond the chat: never make them up. " +
			"If the reply depends on something you don't know, keep it to a short acknowledgement or question."
	}
	msgs := []map[string]string{{"role": "system", "content": sys}}
	if len(lines) > draftLines {
		lines = lines[len(lines)-draftLines:]
	}
	for _, l := range lines {
		text := strings.TrimSpace(l.Text)
		if text == "" {
			continue
		}
		role := "user"
		if l.Who == "Me" {
			role = "assistant"
		} else if group {
			text = l.Who + ": " + text
		}
		// consecutive messages from one side make one turn
		if last := msgs[len(msgs)-1]; last["role"] == role {
			last["content"] += "\n" + text
			continue
		}
		msgs = append(msgs, map[string]string{"role": role, "content": text})
	}
	return msgs
}

// cleanDraft strips what models wrap a message in.
func cleanDraft(s string) string {
	s = strings.TrimSpace(s)
	s = strings.TrimPrefix(s, "Me:")
	return strings.Trim(strings.TrimSpace(s), "\"“”")
}

// Warm loads the model into memory, so the first suggestion doesn't wait
// for it (loading can take a while).
func (c *Client) Warm(ctx context.Context) error {
	var resp struct{}
	return c.post(ctx, "/api/generate", map[string]any{"model": c.Model, "keep_alive": keepAlive, "stream": false}, &resp)
}

func (c *Client) post(ctx context.Context, path string, body, out any) error {
	data, err := json.Marshal(body)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.URL+path, bytes.NewReader(data))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return fmt.Errorf("ollama isn't reachable at %s: %w", c.URL, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		var e struct {
			Error string `json:"error"`
		}
		_ = json.NewDecoder(resp.Body).Decode(&e)
		if e.Error == "" {
			e.Error = resp.Status
		}
		return fmt.Errorf("ollama: %s", e.Error)
	}
	return json.NewDecoder(resp.Body).Decode(out)
}
