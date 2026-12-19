package game

import "testing"

func TestHearTopicSaysWhy(t *testing.T) {
	d := Compile(hotel(t))
	all := func(string) bool { return true }
	for _, c := range []struct{ phrase, topic, rule, word string }{
		{"key", "key", "id", "key"},
		{"The brass key?", "key", "name", "brass key"},
		{"where's the brass key?", "key", "in phrase", "brass key"},
		{"where is the key", "key", "in phrase", "key"},
		{"who are you?", "clerk", "about you", "who are you"},
		{"the weather", "", "", ""},
	} {
		h, _, err := d.HearTopic("clerk", c.phrase, all)
		if err != nil {
			t.Fatal(err)
		}
		if h.Topic != c.topic || h.Rule != c.rule || h.Word != c.word {
			t.Errorf("%q: got %+v, want %s by %s (%s)", c.phrase, h, c.topic, c.rule, c.word)
		}
	}
	// A topic the party doesn't know is reported apart.
	h, unknown, err := d.HearTopic("clerk", "where is the key", func(id string) bool { return id != "key" })
	if err != nil {
		t.Fatal(err)
	}
	if h.Topic == "key" || unknown.Topic != "key" {
		t.Fatalf("heard %+v, unknown %+v", h, unknown)
	}
}
