package dialogue

import (
	"reflect"
	"strings"
	"testing"
)

func TestMatchQuestion(t *testing.T) {
	matcher, err := Compile(`
+ where is the key
- topic:key

+ about the key and the bell
- clarify:key,bell

+ where did you leave it
@ tell me where the key is

+ tell me where the key is
@ where is the key
`, []string{"key", "bell"})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		question string
		want     Match
	}{
		{"WHERE IS THE KEY?", Match{Topic: "key"}},
		{"Where's the key?", Match{Topic: "key"}},
		{"Where’s the key?", Match{Topic: "key"}},
		{"Where did you leave it?", Match{Topic: "key"}},
		{"about the key and the bell", Match{Choices: []string{"key", "bell"}}},
		{"", Match{}},
		{"key", Match{}},
		{"elsewhere's the key", Match{}},
	} {
		if got := matcher.Match(tc.question); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("Match(%q) = %+v, want %+v", tc.question, got, tc.want)
		}
	}
}

func TestCompileRejectsInvalidRules(t *testing.T) {
	for _, tc := range []struct {
		name   string
		source string
		want   string
	}{
		{"directive", "! sub wheres = where is\n+ where is the key\n- topic:key", "unsupported RiveScript directive"},
		{"missing redirect", "+ where is the key\n@ tell me more", "redirect to unknown trigger"},
		{"shadowed redirect", `
+ where is the (key stored|key) now
- topic:key

+ hello
@ where is the key now

+ where is the key now
- topic:bell
`, `redirect to "where is the key now" matches "topic:key", expected "topic:bell"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := Compile(tc.source, []string{"key", "bell"}); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("want error containing %q, got %v", tc.want, err)
			}
		})
	}
}
