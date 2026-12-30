// Package worldfile edits world.textproto one entity at a time, so the
// world editor's changes leave the rest of the file, its comments and its
// layout as the author wrote them.
package worldfile

import (
	"errors"
	"fmt"
	"strings"
)

// Block is one top-level entity in a world file: the bytes from the start
// of its first line to the end of the line its closing brace is on.
type Block struct {
	ID         string
	Start, End int
}

// Blocks finds every top-level `entity { ... }` in src, in file order.
func Blocks(src []byte) ([]Block, error) {
	var out []Block
	s := string(src)
	depth := 0
	start := -1
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '#':
			for i < len(s) && s[i] != '\n' {
				i++
			}
		case '"', '\'':
			j, err := skipString(s, i)
			if err != nil {
				return nil, err
			}
			i = j
		case '{':
			if depth == 0 {
				word := strings.TrimRight(strings.TrimSpace(s[lineStart(s, i):i]), ":")
				if strings.TrimSpace(word) != "entity" {
					return nil, fmt.Errorf("line %d: only entity blocks belong at the top of a world file", lineOf(s, i))
				}
				start = lineStart(s, i)
			}
			depth++
		case '}':
			depth--
			if depth < 0 {
				return nil, fmt.Errorf("line %d: a } closes nothing", lineOf(s, i))
			}
			if depth == 0 {
				end := i + 1
				for end < len(s) && s[end] != '\n' {
					end++
				}
				if end < len(s) {
					end++
				}
				out = append(out, Block{ID: blockID(s[start:end]), Start: start, End: end})
			}
		}
	}
	if depth != 0 {
		return nil, errors.New("the file ends inside an entity")
	}
	return out, nil
}

// Find returns the block of the entity with the id, or false.
func Find(blocks []Block, id string) (Block, bool) {
	for _, b := range blocks {
		if b.ID == id {
			return b, true
		}
	}
	return Block{}, false
}

// Replace puts text, one entity block, in place of the entity with the id.
func Replace(src []byte, id, text string) ([]byte, error) {
	blocks, err := Blocks(src)
	if err != nil {
		return nil, err
	}
	b, ok := Find(blocks, id)
	if !ok {
		return nil, fmt.Errorf("no entity %q in the file", id)
	}
	return splice(src, b.Start, b.End, text), nil
}

// Insert puts text, one entity block, after the entity with the id, or at
// the end of the file if after is "" or not found.
func Insert(src []byte, after, text string) ([]byte, error) {
	blocks, err := Blocks(src)
	if err != nil {
		return nil, err
	}
	at := len(src)
	if b, ok := Find(blocks, after); ok && after != "" {
		at = b.End
	} else if len(src) > 0 && src[len(src)-1] != '\n' {
		src = append(src, '\n')
		at = len(src)
	}
	return splice(src, at, at, text), nil
}

// Delete takes out the entity with the id.
func Delete(src []byte, id string) ([]byte, error) {
	blocks, err := Blocks(src)
	if err != nil {
		return nil, err
	}
	b, ok := Find(blocks, id)
	if !ok {
		return nil, fmt.Errorf("no entity %q in the file", id)
	}
	return splice(src, b.Start, b.End, ""), nil
}

func splice(src []byte, from, to int, text string) []byte {
	out := make([]byte, 0, len(src)-(to-from)+len(text))
	out = append(out, src[:from]...)
	out = append(out, text...)
	return append(out, src[to:]...)
}

// Part is one component's text in an entity block: Lead, the comment
// lines just above it, and Text, whole lines from the line its
// `component {` starts on to the end of the line it closes on. Text is ""
// for a component that shares a line with another.
type Part struct{ Lead, Text string }

// Components returns the parts of an entity block's components, in order.
func Components(block string) []Part {
	var out []Part
	depth, start := 0, -1
	for i := 0; i < len(block); i++ {
		switch block[i] {
		case '#':
			for i < len(block) && block[i] != '\n' {
				i++
			}
		case '"', '\'':
			j, err := skipString(block, i)
			if err != nil {
				return nil
			}
			i = j
		case '{':
			if depth == 1 {
				start = -1
				ls := lineStart(block, i)
				if strings.TrimRight(strings.TrimSpace(block[ls:i]), ":") == "component" {
					start = ls
				}
			}
			depth++
		case '}':
			depth--
			if depth == 1 {
				end := i + 1
				for end < len(block) && block[end] != '\n' {
					end++
				}
				if end < len(block) {
					end++
				}
				p := Part{}
				if start >= 0 && strings.TrimSpace(block[i+1:end]) == "" {
					p.Text = block[start:end]
					p.Lead = lead(block, start)
				}
				out = append(out, p)
			}
		}
	}
	return out
}

// lead is the run of comment-only lines that ends where the line at i
// starts.
func lead(s string, i int) string {
	from := i
	for from > 0 {
		prev := lineStart(s, from-1)
		if !strings.HasPrefix(strings.TrimSpace(s[prev:from]), "#") {
			break
		}
		from = prev
	}
	return s[from:i]
}

// blockID reads the entity's id: the first `id:` at the block's own depth.
func blockID(block string) string {
	depth := 0
	for i := 0; i < len(block); i++ {
		switch c := block[i]; {
		case c == '#':
			for i < len(block) && block[i] != '\n' {
				i++
			}
		case c == '"' || c == '\'':
			j, err := skipString(block, i)
			if err != nil {
				return ""
			}
			i = j
		case c == '{':
			depth++
		case c == '}':
			depth--
		case depth == 1 && strings.HasPrefix(block[i:], "id") && (i == 0 || !isWord(block[i-1])):
			rest := strings.TrimLeft(block[i+2:], " \t")
			if !strings.HasPrefix(rest, ":") {
				continue
			}
			rest = strings.TrimLeft(rest[1:], " \t")
			if rest == "" || (rest[0] != '"' && rest[0] != '\'') {
				continue
			}
			j, err := skipString(rest, 0)
			if err != nil {
				return ""
			}
			return unquote(rest[1:j])
		}
	}
	return ""
}

func isWord(c byte) bool {
	return c == '_' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9'
}

// skipString returns the index of the quote closing the string opened at i.
func skipString(s string, i int) (int, error) {
	q := s[i]
	for j := i + 1; j < len(s); j++ {
		switch s[j] {
		case '\\':
			j++
		case q:
			return j, nil
		case '\n':
			return 0, fmt.Errorf("line %d: a string runs past the end of its line", lineOf(s, i))
		}
	}
	return 0, fmt.Errorf("line %d: a string is never closed", lineOf(s, i))
}

// unquote reads the simple escapes an id could hold.
func unquote(s string) string {
	return strings.NewReplacer(`\"`, `"`, `\'`, `'`, `\\`, `\`).Replace(s)
}

func lineStart(s string, i int) int { return strings.LastIndexByte(s[:i], '\n') + 1 }

func lineOf(s string, i int) int { return strings.Count(s[:i], "\n") + 1 }
