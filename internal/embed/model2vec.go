// Package embed turns a sentence into a vector with a Model2Vec static
// embedding model, such as minishlab/potion-base-8M. A static model is a
// table with one vector per token: a sentence's vector is the mean of its
// tokens' vectors, so encoding needs no neural network, runs in microseconds
// and gives the same answer every time.
//
// The model directory holds the three files Model2Vec publishes:
// config.json, tokenizer.json (a BERT WordPiece tokenizer) and
// model.safetensors (the table, as float32).
package embed

import (
	"encoding/binary"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

// Model is a loaded static embedding model. It is safe for concurrent use.
type Model struct {
	vocab   map[string]int32
	unk     int32
	prefix  string
	maxWord int
	dim     int
	table   []float32
}

// Load reads a Model2Vec model directory.
func Load(dir string) (*Model, error) {
	var config struct {
		ModelType string `json:"model_type"`
		Normalize *bool  `json:"normalize"`
	}
	if err := readJSON(filepath.Join(dir, "config.json"), &config); err != nil {
		return nil, err
	}
	if config.ModelType != "model2vec" {
		return nil, fmt.Errorf("%s: model_type is %q, want model2vec", dir, config.ModelType)
	}
	var tok struct {
		Normalizer struct {
			Type      string `json:"type"`
			Lowercase bool   `json:"lowercase"`
		} `json:"normalizer"`
		PreTokenizer struct {
			Type string `json:"type"`
		} `json:"pre_tokenizer"`
		Model struct {
			Type    string           `json:"type"`
			Unk     string           `json:"unk_token"`
			Prefix  string           `json:"continuing_subword_prefix"`
			MaxWord int              `json:"max_input_chars_per_word"`
			Vocab   map[string]int32 `json:"vocab"`
		} `json:"model"`
	}
	if err := readJSON(filepath.Join(dir, "tokenizer.json"), &tok); err != nil {
		return nil, err
	}
	if tok.Model.Type != "WordPiece" || tok.Normalizer.Type != "BertNormalizer" || !tok.Normalizer.Lowercase || tok.PreTokenizer.Type != "BertPreTokenizer" {
		return nil, fmt.Errorf("%s: only lowercase BERT WordPiece tokenizers are supported", dir)
	}
	unk, ok := tok.Model.Vocab[tok.Model.Unk]
	if !ok {
		return nil, fmt.Errorf("%s: unknown token %q is not in the vocabulary", dir, tok.Model.Unk)
	}
	rows, dim, table, err := readTable(filepath.Join(dir, "model.safetensors"))
	if err != nil {
		return nil, err
	}
	for word, id := range tok.Model.Vocab {
		if id < 0 || int(id) >= rows {
			return nil, fmt.Errorf("%s: token %q has id %d, outside the %d-row table", dir, word, id, rows)
		}
	}
	m := &Model{vocab: tok.Model.Vocab, unk: unk, prefix: tok.Model.Prefix, maxWord: tok.Model.MaxWord, dim: dim, table: table}
	if m.maxWord <= 0 {
		m.maxWord = 100
	}
	return m, nil
}

func readJSON(path string, v any) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(data, v); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	return nil
}

// readTable reads the single float32 tensor named "embeddings" from a
// safetensors file: an 8-byte little-endian header length, a JSON header,
// then the raw data.
func readTable(path string) (rows, dim int, table []float32, err error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return 0, 0, nil, err
	}
	if len(data) < 8 {
		return 0, 0, nil, fmt.Errorf("%s: too short", path)
	}
	n := binary.LittleEndian.Uint64(data)
	if n > uint64(len(data)-8) {
		return 0, 0, nil, fmt.Errorf("%s: header runs past the end of the file", path)
	}
	var header map[string]json.RawMessage
	if err := json.Unmarshal(data[8:8+n], &header); err != nil {
		return 0, 0, nil, fmt.Errorf("%s: header: %w", path, err)
	}
	var t struct {
		Dtype   string   `json:"dtype"`
		Shape   []int    `json:"shape"`
		Offsets []uint64 `json:"data_offsets"`
	}
	raw, ok := header["embeddings"]
	if !ok {
		return 0, 0, nil, fmt.Errorf("%s: no tensor named embeddings", path)
	}
	if err := json.Unmarshal(raw, &t); err != nil {
		return 0, 0, nil, fmt.Errorf("%s: embeddings: %w", path, err)
	}
	if t.Dtype != "F32" || len(t.Shape) != 2 || len(t.Offsets) != 2 || t.Shape[0] <= 0 || t.Shape[1] <= 0 {
		return 0, 0, nil, fmt.Errorf("%s: embeddings must be a 2-D F32 tensor", path)
	}
	body := data[8+n:]
	start, end := t.Offsets[0], t.Offsets[1]
	// Divide rather than multiply the shape, so a huge shape can't wrap around.
	if start > end || end > uint64(len(body)) || (end-start)%4 != 0 {
		return 0, 0, nil, fmt.Errorf("%s: embeddings data does not match its shape", path)
	}
	elements, nRows, nCols := (end-start)/4, uint64(t.Shape[0]), uint64(t.Shape[1])
	if elements%nCols != 0 || elements/nCols != nRows {
		return 0, 0, nil, fmt.Errorf("%s: embeddings data does not match its shape", path)
	}
	table = make([]float32, t.Shape[0]*t.Shape[1])
	for i := range table {
		table[i] = math.Float32frombits(binary.LittleEndian.Uint32(body[start+uint64(i)*4:]))
	}
	return t.Shape[0], t.Shape[1], table, nil
}

// Dim is the length of every vector Embed returns.
func (m *Model) Dim() int { return m.dim }

// Embed returns the unit-length mean of the sentence's token vectors, or a
// zero vector when no token is known.
func (m *Model) Embed(sentence string) []float32 {
	out := make([]float32, m.dim)
	count := 0
	for _, id := range m.IDs(sentence) {
		row := m.table[int(id)*m.dim : int(id+1)*m.dim]
		for i, v := range row {
			out[i] += v
		}
		count++
	}
	if count == 0 {
		return out
	}
	var sum float64
	for i := range out {
		out[i] /= float32(count)
		sum += float64(out[i]) * float64(out[i])
	}
	if sum > 0 {
		scale := float32(1 / math.Sqrt(sum))
		for i := range out {
			out[i] *= scale
		}
	}
	return out
}

// Known reports whether a whole word is in the vocabulary as one token.
func (m *Model) Known(word string) bool {
	_, ok := m.vocab[word]
	return ok
}

// IDs tokenizes a sentence the way the model's BERT tokenizer does and drops
// unknown tokens, as Model2Vec does before pooling.
func (m *Model) IDs(sentence string) []int32 {
	var ids []int32
	for _, word := range Words(sentence) {
		for _, id := range m.wordPiece(word) {
			if id != m.unk {
				ids = append(ids, id)
			}
		}
	}
	return ids
}

// Tokens returns the WordPiece tokens of a sentence, unknown ones included,
// for tests and diagnostics.
func (m *Model) Tokens(sentence string) []string {
	byID := map[int32]string{}
	for w, id := range m.vocab {
		byID[id] = w
	}
	var out []string
	for _, word := range Words(sentence) {
		for _, id := range m.wordPiece(word) {
			out = append(out, byID[id])
		}
	}
	return out
}

func (m *Model) wordPiece(word string) []int32 {
	runes := []rune(word)
	if len(runes) > m.maxWord {
		return []int32{m.unk}
	}
	var ids []int32
	for start := 0; start < len(runes); {
		end, found := len(runes), int32(-1)
		for ; end > start; end-- {
			piece := string(runes[start:end])
			if start > 0 {
				piece = m.prefix + piece
			}
			if id, ok := m.vocab[piece]; ok {
				found = id
				break
			}
		}
		if found < 0 {
			return []int32{m.unk}
		}
		ids = append(ids, found)
		start = end
	}
	return ids
}

// Words normalizes a sentence like BERT's uncased tokenizer (drop control
// characters, lowercase, strip accents, space out CJK ideographs) and splits
// it on whitespace and punctuation, keeping each punctuation mark as a word.
func Words(sentence string) []string {
	var b strings.Builder
	for _, r := range norm.NFD.String(strings.ToLower(clean(sentence))) {
		if unicode.Is(unicode.Mn, r) {
			continue
		}
		b.WriteRune(r)
	}
	var words []string
	var cur []rune
	flush := func() {
		if len(cur) > 0 {
			words = append(words, string(cur))
			cur = cur[:0]
		}
	}
	for _, r := range b.String() {
		switch {
		case unicode.IsSpace(r):
			flush()
		case isPunct(r) || isCJK(r):
			flush()
			words = append(words, string(r))
		default:
			cur = append(cur, r)
		}
	}
	flush()
	return words
}

func clean(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r == 0 || r == unicode.ReplacementChar:
		case r == '\t' || r == '\n' || r == '\r' || unicode.IsSpace(r):
			b.WriteRune(' ')
		case unicode.IsControl(r) || unicode.In(r, unicode.Cf):
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

func isPunct(r rune) bool {
	if r < 128 {
		return (r >= 33 && r <= 47) || (r >= 58 && r <= 64) || (r >= 91 && r <= 96) || (r >= 123 && r <= 126)
	}
	return unicode.IsPunct(r)
}

func isCJK(r rune) bool {
	return (r >= 0x4E00 && r <= 0x9FFF) || (r >= 0x3400 && r <= 0x4DBF) || (r >= 0x20000 && r <= 0x2A6DF) ||
		(r >= 0x2A700 && r <= 0x2B73F) || (r >= 0x2B740 && r <= 0x2B81F) || (r >= 0x2B820 && r <= 0x2CEAF) ||
		(r >= 0xF900 && r <= 0xFAFF) || (r >= 0x2F800 && r <= 0x2FA1F)
}
