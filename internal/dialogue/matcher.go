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

const (
	maxRedirects    = 16
	maxOptionals    = 16
	maxGroupNesting = 64
)

var (
	pattern             = regexp.MustCompile(`^[a-z0-9_#*()\[\]| ]+$`)
	literal             = regexp.MustCompile(`^[a-z0-9]+( [a-z0-9]+)*$`)
	questionContraction = regexp.MustCompile(`\b(where|what|who|how)['’]s\b`)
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
	rules, err := parseRules(source, topics)
	if err != nil {
		return nil, err
	}
	bot := rivescript.New(&rivescript.Config{Strict: true, Depth: max(maxRedirects, maxOptionals)})
	bot.Quiet = true
	if err := bot.Stream(source); err != nil {
		return nil, err
	}
	if err := bot.SortReplies(); err != nil {
		return nil, err
	}
	matcher := &Matcher{bot: bot, outputs: rules.outputs}
	for _, name := range rules.order {
		t := rules.triggers[name]
		expected, err := redirectOutput(name, rules.triggers)
		if err != nil {
			return nil, fmt.Errorf("line %d: %w", t.line, err)
		}
		if t.redirect == "" {
			continue
		}
		// RiveScript matches the redirect text against the sorted rules.
		// A competing pattern can win over the named literal trigger.
		actual, err := matcher.reply(t.redirect)
		if err != nil {
			return nil, fmt.Errorf("line %d: redirect to %q: %w", t.line, t.redirect, err)
		}
		if actual != expected {
			return nil, fmt.Errorf("line %d: redirect to %q matches %q, expected %q", t.line, t.redirect, actual, expected)
		}
	}
	return matcher, nil
}

func (m *Matcher) Match(question string) Match {
	question = questionContraction.ReplaceAllString(strings.ToLower(question), "${1} is")
	out, err := m.reply(question)
	if err != nil {
		return Match{}
	}
	match := m.outputs[out]
	match.Choices = slices.Clone(match.Choices)
	return match
}

func (m *Matcher) reply(question string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	const session = "matcher"
	defer m.bot.ClearUservars(session)
	return m.bot.Reply(session, question)
}

type trigger struct {
	line     int
	output   string
	redirect string
}

type scriptRules struct {
	triggers map[string]trigger
	outputs  map[string]Match
	order    []string
}

func parseRules(source string, topics []string) (*scriptRules, error) {
	rules := &scriptRules{triggers: map[string]trigger{}, outputs: map[string]Match{}}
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
			if err := validateOptionals(value); err != nil {
				return nil, fmt.Errorf("line %d: %w", i+1, err)
			}
			if _, exists := rules.triggers[value]; exists {
				return nil, fmt.Errorf("line %d: duplicate trigger %q", i+1, value)
			}
			current = value
			rules.triggers[current] = trigger{line: i + 1}
			rules.order = append(rules.order, current)
		case '-', '@':
			t := rules.triggers[current]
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
				rules.outputs[value] = match
			}
			rules.triggers[current] = t
		default:
			return nil, fmt.Errorf("line %d: unsupported RiveScript directive", i+1)
		}
	}
	if len(rules.triggers) == 0 {
		return nil, fmt.Errorf("script has no triggers")
	}
	return rules, nil
}

func redirectOutput(name string, triggers map[string]trigger) (string, error) {
	seen := map[string]bool{}
	for steps := 0; steps <= maxRedirects; steps++ {
		t, exists := triggers[name]
		if !exists {
			return "", fmt.Errorf("redirect to unknown trigger %q", name)
		}
		if seen[name] {
			return "", fmt.Errorf("redirect cycle at trigger %q", name)
		}
		if t.output != "" {
			return t.output, nil
		}
		if t.redirect == "" {
			return "", fmt.Errorf("trigger %q has no reply or redirect", name)
		}
		seen[name] = true
		name = t.redirect
	}
	return "", fmt.Errorf("more than %d redirects", maxRedirects)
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
		if len(closing) > maxGroupNesting {
			return false
		}
	}
	return len(closing) == 0
}

func validateOptionals(pattern string) error {
	parts := strings.Split(pattern, "[")[1:]
	if len(parts) > maxOptionals {
		return fmt.Errorf("trigger has more than %d optionals", maxOptionals)
	}
	for _, part := range parts {
		body, _, closed := strings.Cut(part, "]")
		if !closed || strings.ContainsAny(body, "()") {
			return fmt.Errorf("invalid nested optional")
		}
		for choice := range strings.SplitSeq(body, "|") {
			if strings.TrimSpace(choice) == "" {
				return fmt.Errorf("empty optional choice")
			}
		}
	}
	return nil
}
