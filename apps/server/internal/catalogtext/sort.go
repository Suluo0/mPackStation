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
	name, id *collate.Collator
	buffer   collate.Buffer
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
	var runeBuffer collate.Buffer
	for _, ch := range value {
		if ch > 0xffff && unicode.Is(unicode.Han, ch) {
			runeBuffer.Reset()
			weights := s.name.KeyFromString(&runeBuffer, string(ch))
			weight, _ := primaryWeight(weights)
			supplementary[weight] = true
		}
	}
	return chineseScriptOrder(key, supplementary)
}

// IDKey returns a durable, binary-comparable ID collation key.
func (s *Sorter) IDKey(value string) string { return s.key(s.id, value) }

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
