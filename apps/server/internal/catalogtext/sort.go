package catalogtext

import (
	"encoding/binary"
	"encoding/hex"
	"unicode"

	"golang.org/x/text/collate"
	"golang.org/x/text/language"
)

// SortVersion pins the publication-time collation data, not the UI language.
const SortVersion = "xtext-0.43.0-cldr23-unicode6.2.0-zh-order1"

// Sorter owns mutable collators and buffers for one background publisher.
// Keys are persisted during publication; interactive queries never collate.
type Sorter struct {
	name, id           *collate.Collator
	buffer, runeBuffer collate.Buffer
}

// NewSorter preserves Chinese name ordering and locale-aware ASCII ID ordering.
func NewSorter() *Sorter {
	return &Sorter{name: collate.New(language.Chinese), id: collate.New(language.English)}
}

// NameKey returns a durable, binary-comparable Chinese collation key.
func (s *Sorter) NameKey(value string) string {
	return hex.EncodeToString(s.NameKeyBytes(value))
}

// NameKeyBytes returns the compact collation key before its hex encoding.
func (s *Sorter) NameKeyBytes(value string) []byte {
	s.buffer.Reset()
	key := s.name.KeyFromString(&s.buffer, value)
	supplementary := map[uint32]bool{}
	for _, ch := range value {
		if ch > 0xffff && unicode.Is(unicode.Han, ch) {
			s.runeBuffer.Reset()
			weights := s.name.KeyFromString(&s.runeBuffer, string(ch))
			weight, _ := primaryWeight(weights)
			supplementary[weight] = true
		}
	}
	return chineseScriptOrder(key, supplementary)
}

// IDKey returns a durable, binary-comparable ID collation key.
func (s *Sorter) IDKey(value string) string { return s.key(s.id, value) }

// IDKeyBytes returns a transient key valid until the sorter's next call.
func (s *Sorter) IDKeyBytes(value string) []byte {
	s.buffer.Reset()
	return s.id.KeyFromString(&s.buffer, value)
}

func (s *Sorter) key(c *collate.Collator, value string) string {
	s.buffer.Reset()
	return hex.EncodeToString(c.KeyFromString(&s.buffer, value))
}

// The pinned CLDR23 table does not apply modern zh script reordering. Reorder
// its primary-weight bands only; retain all accent/case levels and contractions.
// This encoding is tied to SortVersion and verified against the UI oracle; it
// is not an implementation of every ICU/Unicode version's collation rules.
func chineseScriptOrder(key []byte, supplementary map[uint32]bool) []byte {
	out := make([]byte, 0, len(key)*2)
	for i := 0; i+1 < len(key); {
		if key[i] == 0 && key[i+1] == 0 {
			out = append(out, 0, 0, 0, 0)
			return append(out, key[i+2:]...)
		}
		weight, size := primaryWeight(key[i:])
		i += size
		switch {
		case supplementary[weight]:
			weight = 0x01800000 + weight
		case weight >= 0x160000 && weight < 0x170000:
			weight = 0x01000000 + weight
		case weight >= 0x15ef:
			weight = 0x02000000 + weight
		}
		out = binary.BigEndian.AppendUint32(out, weight)
	}
	return out
}

func primaryWeight(key []byte) (uint32, int) {
	if key[0]&0x80 != 0 {
		return uint32(key[0]&0x7f)<<16 | uint32(key[1])<<8 | uint32(key[2]), 3
	}
	return uint32(key[0])<<8 | uint32(key[1]), 2
}

// The pinned English collator assigns exactly one weight at each level
// to each byte in a resource ID. Keep the same full collation key for
// comparison with legacy/non-ASCII IDs. No locale-dependent data is saved.
const resourceAlphabet = "abcdefghijklmnopqrstuvwxyz0123456789_./-:"

var asciiWeights = func() [256][]byte {
	var table [256][]byte
	s := NewSorter()
	for _, b := range []byte(resourceAlphabet) {
		k := s.IDKeyBytes(string(b))
		if len(k) == 9 && k[2]|k[3]|k[6]|k[7] == 0 {
			table[b] = append([]byte(nil), k...)
		}
	}
	return table
}()

func (s *Sorter) ResourceIDKey(id string) string {
	n := len(id)
	key := make([]byte, n*5+4)
	for i := 0; i < n; i++ {
		v := asciiWeights[id[i]]
		if v == nil {
			return string(s.IDKeyBytes(id))
		}
		key[2*i], key[2*i+1] = v[0], v[1]
		key[2*n+2+2*i], key[2*n+3+2*i] = v[4], v[5]
		key[4*n+4+i] = v[8]
	}
	return string(key)
}

// Untranslated display names (especially recipe IDs) still use the Chinese
// name ordering. Its primary weights are four bytes after script reordering.
var asciiNameWeights = func() [256][]byte {
	var table [256][]byte
	s := NewSorter()
	for _, b := range []byte(resourceAlphabet) {
		k := s.NameKeyBytes(string(b))
		if len(k) == 13 && k[4]|k[5]|k[6]|k[7]|k[10]|k[11] == 0 {
			table[b] = k
		}
	}
	return table
}()

func (s *Sorter) ResourceNameKey(id string) string {
	n := len(id)
	key := make([]byte, n*7+6)
	for i := 0; i < n; i++ {
		v := asciiNameWeights[id[i]]
		if v == nil {
			return string(s.NameKeyBytes(id))
		}
		copy(key[4*i:], v[:4])
		key[4*n+4+2*i], key[4*n+5+2*i] = v[8], v[9]
		key[6*n+6+i] = v[12]
	}
	return string(key)
}
