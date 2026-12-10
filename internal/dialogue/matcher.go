// Package dialogue compiles a restricted RiveScript file into a topic matcher.
package dialogue

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"sync"

	"github.com/aichaos/rivescript-go"
)

const maxRedirects = 16

var (
	pattern = regexp.MustCompile(`^[a-z0-9_#*()\[\]| ]+$`)
	literal = regexp.MustCompile(`^[a-z0-9]+( [a-z0-9]+)*$`)
)

type Match struct {
	Topic   string
	Choices []string
}

// Matcher owns one NPC's rules and makes its interpreter safe to share across
// sessions. It never retains a player's input history between calls.
type Matcher struct {
	mu      sync.Mutex
	bot     *rivescript.RiveScript
	outputs map[string]Match
}

func Compile(source string, topics []string) (*Matcher, error) {
	if len(source) > 64<<10 {
		return nil, fmt.Errorf("script exceeds 64 KiB")
	}
	outputs, err := validate(source, topics)
	if err != nil {
		return nil, err
	}
	bot := rivescript.New(&rivescript.Config{Strict: true, Depth: maxRedirects})
	bot.Quiet = true
	if err := bot.Stream(source); err != nil {
		return nil, err
	}
	if err := bot.SortReplies(); err != nil {
		return nil, err
	}
	return &Matcher{bot: bot, outputs: outputs}, nil
}

func (m *Matcher) Match(question string) Match {
	m.mu.Lock()
	defer m.mu.Unlock()
	const session = "matcher"
	defer m.bot.ClearUservars(session)
	out, err := m.bot.Reply(session, question)
	if err != nil {
		return Match{}
	}
	match := m.outputs[out]
	match.Choices = slices.Clone(match.Choices)
	return match
}

type trigger struct {
	line     int
	output   string
	redirect string
}

func validate(source string, topics []string) (map[string]Match, error) {
	triggers := map[string]trigger{}
	outputs := map[string]Match{}
	order := []string{}
	current := ""
	for i, raw := range strings.Split(source, "\n") {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "//") || line == "! version = 2.0" {
			continue
		}
		value := strings.TrimSpace(line[1:])
		switch line[0] {
		case '+':
			if !pattern.MatchString(value) || !balanced(value) {
				return nil, fmt.Errorf("line %d: invalid trigger %q", i+1, value)
			}
			if _, exists := triggers[value]; exists {
				return nil, fmt.Errorf("line %d: duplicate trigger %q", i+1, value)
			}
			current = value
			triggers[current] = trigger{line: i + 1}
			order = append(order, current)
		case '-', '@':
			t := triggers[current]
			if current == "" || t.output != "" || t.redirect != "" {
				return nil, fmt.Errorf("line %d: a trigger must have exactly one reply or redirect", i+1)
			}
			if line[0] == '@' {
				if !literal.MatchString(value) {
					return nil, fmt.Errorf("line %d: redirects must name a literal trigger", i+1)
				}
				t.redirect = value
			} else {
				match, err := route(value, topics)
				if err != nil {
					return nil, fmt.Errorf("line %d: %w", i+1, err)
				}
				t.output = value
				outputs[value] = match
			}
			triggers[current] = t
		default:
			return nil, fmt.Errorf("line %d: unsupported RiveScript directive", i+1)
		}
	}
	if len(triggers) == 0 {
		return nil, fmt.Errorf("script has no triggers")
	}
	for _, name := range order {
		t := triggers[name]
		if err := validateRedirects(name, triggers); err != nil {
			return nil, fmt.Errorf("line %d: %w", t.line, err)
		}
	}
	return outputs, nil
}

func validateRedirects(name string, triggers map[string]trigger) error {
	seen := map[string]bool{}
	for steps := 0; steps <= maxRedirects; steps++ {
		t, exists := triggers[name]
		if !exists {
			return fmt.Errorf("redirect to unknown trigger %q", name)
		}
		if seen[name] {
			return fmt.Errorf("redirect cycle at trigger %q", name)
		}
		if t.output != "" {
			return nil
		}
		if t.redirect == "" {
			return fmt.Errorf("trigger %q has no reply or redirect", name)
		}
		seen[name] = true
		name = t.redirect
	}
	return fmt.Errorf("more than %d redirects", maxRedirects)
}

func route(value string, topics []string) (Match, error) {
	if value == "unmatched" {
		return Match{}, nil
	}
	if topic, ok := strings.CutPrefix(value, "topic:"); ok && slices.Contains(topics, topic) {
		return Match{Topic: topic}, nil
	}
	if list, ok := strings.CutPrefix(value, "clarify:"); ok {
		choices := strings.Split(list, ",")
		if len(choices) > 1 {
			seen := map[string]bool{}
			for _, topic := range choices {
				if seen[topic] || !slices.Contains(topics, topic) {
					return Match{}, fmt.Errorf("invalid clarification topic %q", topic)
				}
				seen[topic] = true
			}
			return Match{Choices: choices}, nil
		}
	}
	return Match{}, fmt.Errorf("unknown or invalid routing reply %q", value)
}

func balanced(value string) bool {
	var closing []byte
	for i := range len(value) {
		switch c := value[i]; c {
		case '(':
			closing = append(closing, ')')
		case '[':
			closing = append(closing, ']')
		case ')', ']':
			if len(closing) == 0 || closing[len(closing)-1] != c {
				return false
			}
			closing = closing[:len(closing)-1]
		}
	}
	return len(closing) == 0
}
