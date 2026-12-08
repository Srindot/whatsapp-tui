package emoji

import "testing"

func TestLookup(t *testing.T) {
	for name, want := range map[string]string{"cry": "😢", "joy": "😂", "sob": "😭", "heart": "❤️", "+1": "👍", "thumbsup": "👍", "fire": "🔥", "CRY": "😢"} {
		if got, ok := Lookup(name); !ok || got != want {
			t.Errorf("Lookup(%q) = %q, %v; want %q", name, got, ok, want)
		}
	}
	if _, ok := Lookup("notanemoji"); ok {
		t.Error("found a made-up name")
	}
}

func TestSearch(t *testing.T) {
	got := Search("cry")
	if len(got) < 3 || got[0].Char != "😢" {
		t.Fatalf("Search(cry) starts %v", got[:min(3, len(got))])
	}
	found := func(q, char string) bool {
		for _, e := range Search(q) {
			if e.Char == char {
				return true
			}
		}
		return false
	}
	if !found("sad", "😢") {
		t.Error("sad doesn't find 😢 (by tag)")
	}
	if !found("tear", "🥲") {
		t.Error("tear doesn't find 🥲 (a later word of its name)")
	}
	if Search("") != nil || len(Search("zzzzqqq")) != 0 {
		t.Error("empty or nonsense query found something")
	}
}

func TestCategories(t *testing.T) {
	total := 0
	for c := range Categories {
		n := len(InCategory(c))
		if n == 0 {
			t.Errorf("category %s is empty", Categories[c])
		}
		total += n
	}
	if total != len(all) {
		t.Errorf("categories hold %d of %d emoji", total, len(all))
	}
	if InCategory(0)[0].Name() != "grinning" {
		t.Errorf("smileys start with %s", InCategory(0)[0].Name())
	}
}
