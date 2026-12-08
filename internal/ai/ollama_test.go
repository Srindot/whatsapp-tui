package ai

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestCleanCompletion(t *testing.T) {
	for _, c := range []struct{ typed, out, want string }{
		{"I might be a bit l", "ate, sorry\nArjun: ok", "ate, sorry"},
		{"see you", " there at 8", " there at 8"},
		{"see you ", "there", "there"},
		{"ok", "   ", ""},
		{"so", " one two three four five six seven eight nine ten", " one two three four five six seven eight"},
	} {
		if got := cleanCompletion(c.typed, c.out); got != c.want {
			t.Errorf("cleanCompletion(%q, %q) = %q, want %q", c.typed, c.out, got, c.want)
		}
	}
}

func TestCompleteAndDraft(t *testing.T) {
	var prompts []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		switch r.URL.Path {
		case "/api/generate":
			prompts = append(prompts, body["prompt"].(string))
			_ = json.NewEncoder(w).Encode(map[string]string{"response": " at 8\nArjun: cool"})
		case "/api/chat":
			_ = json.NewEncoder(w).Encode(map[string]any{"message": map[string]string{"content": "Me: \"sounds good!\""}})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	c := New(srv.URL, "m")
	lines := []Line{{"Arjun", "dinner?"}, {"Me", "where"}}
	got, err := c.Complete(context.Background(), "Arjun", lines, "see you")
	if err != nil || got != " at 8" {
		t.Fatalf("Complete = %q, %v", got, err)
	}
	if !strings.HasSuffix(prompts[0], "Arjun: dinner?\nMe: where\nMe: see you") {
		t.Fatalf("prompt:\n%s", prompts[0])
	}
	d, err := c.Draft(context.Background(), "Arjun", false, lines[:1], "")
	if err != nil || d != "sounds good!" {
		t.Fatalf("Draft = %q, %v", d, err)
	}
	if _, err := c.Draft(context.Background(), "Arjun", false, lines, ""); err == nil {
		t.Fatal("drafted a reply to your own message")
	}
	if _, err := New("http://127.0.0.1:1", "m").Complete(context.Background(), "x", nil, "hi"); err == nil {
		t.Fatal("no error without a server")
	}
}

func TestDraftMessagesAsConversation(t *testing.T) {
	lines := []Line{
		{"Arjun", "dinner?"}, {"Priya", "yes!"},
		{"Me", "haan bro"}, {"Me", "kidhar?"},
		{"Arjun", "thai place at 8"},
	}
	msgs := draftMessages("Hostel", true, lines, "")
	roles := ""
	for _, m := range msgs {
		roles += m["role"][:1]
	}
	if roles != "suau" {
		t.Fatalf("roles %q: %v", roles, msgs)
	}
	if msgs[1]["content"] != "Arjun: dinner?\nPriya: yes!" || msgs[2]["content"] != "haan bro\nkidhar?" {
		t.Fatalf("turns %v", msgs)
	}
	if !strings.Contains(msgs[0]["content"], "group chat") || !strings.Contains(msgs[0]["content"], "never make them up") {
		t.Fatalf("system prompt:\n%s", msgs[0]["content"])
	}
	// one-to-one: no names in the turns; a gist replaces the guessing rules
	one := draftMessages("Arjun", false, lines, "coming at 9")
	if one[1]["content"] != "dinner?\nyes!" {
		t.Fatalf("1:1 turn %q", one[1]["content"])
	}
	if !strings.Contains(one[0]["content"], "coming at 9") || strings.Contains(one[0]["content"], "never make them up") {
		t.Fatalf("system prompt with gist:\n%s", one[0]["content"])
	}
}
