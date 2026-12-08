package store

import (
	"context"
	"database/sql/driver"
	"errors"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Suluo0/mPackStation/modules/resourcefs"
	"modernc.org/sqlite"
	"mpackstation/internal/catalogtext"
)

// ErrCatalogSearchBudget reports an incomplete query, never a partial page.
var ErrCatalogSearchBudget = errors.New("catalog search execution budget exceeded")

const catalogRegexDuration = 500 * time.Millisecond
const catalogRegexTerms = 250000

var catalogRegexSlots = make(chan struct{}, 2)
var catalogRegexSessions sync.Map
var catalogRegexSequence atomic.Int64

func catalogNormalizeSearchText(value string) string {
	if expression := catalogtext.NormalizeRegexQuery(value); strings.HasPrefix(expression, "/") {
		return expression
	}
	return catalogQueryNormalize(value)
}

func catalogQueryHasRegex(q resourcefs.Query) bool {
	if strings.HasPrefix(q.Text, "/") || strings.HasPrefix(q.OutputText, "/") {
		return true
	}
	for _, filter := range q.Filters {
		if filter.Field == "text" && strings.HasPrefix(filter.Text, "/") {
			return true
		}
	}
	return false
}

func init() {
	sqlite.MustRegisterScalarFunction("mps_catalog_regexp", 3, func(_ *sqlite.FunctionContext, args []driver.Value) (driver.Value, error) {
		id, ok := args[0].(int64)
		if !ok {
			return nil, ErrInvalidArgument
		}
		index, ok := args[1].(int64)
		if !ok {
			return nil, ErrInvalidArgument
		}
		text, ok := args[2].(string)
		if !ok {
			return nil, ErrInvalidArgument
		}
		entry, ok := catalogRegexSessions.Load(id)
		if !ok {
			return nil, ErrInvalidArgument
		}
		matched, err := entry.(*catalogRegexSession).match(int(index), text)
		if matched {
			return int64(1), err
		}
		return int64(0), err
	})
}

type catalogRegexSession struct {
	id       int64
	ctx      context.Context
	original context.Context
	cancel   context.CancelFunc
	patterns map[string]int
	matchers []*catalogtext.Regex
	mu       sync.Mutex
	err      error
	terms    int
	maxTerms int
}

func newCatalogRegexSession(ctx context.Context, q resourcefs.Query) (*catalogRegexSession, error) {
	expressions := []string{}
	if strings.HasPrefix(q.OutputText, "/") {
		expressions = append(expressions, q.OutputText)
	}
	if strings.HasPrefix(q.Text, "/") {
		expressions = append(expressions, q.Text)
	}
	for _, filter := range q.Filters {
		if filter.Field == "text" && strings.HasPrefix(filter.Text, "/") {
			expressions = append(expressions, filter.Text)
		}
	}
	if len(expressions) == 0 {
		return nil, nil
	}
	queryCtx, cancel := context.WithTimeout(ctx, catalogRegexDuration)
	select {
	case catalogRegexSlots <- struct{}{}:
	case <-queryCtx.Done():
		cancel()
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, ErrCatalogSearchBudget
	}
	s := &catalogRegexSession{id: catalogRegexSequence.Add(1), ctx: queryCtx, original: ctx, cancel: cancel, patterns: map[string]int{}, maxTerms: catalogRegexTerms}
	for _, expression := range expressions {
		if _, exists := s.patterns[expression]; exists {
			continue
		}
		s.patterns[expression] = len(s.matchers)
		s.matchers = append(s.matchers, catalogtext.CompileRegex(expression[1:]))
		if queryCtx.Err() != nil {
			s.close()
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			return nil, ErrCatalogSearchBudget
		}
	}
	catalogRegexSessions.Store(s.id, s)
	return s, nil
}

func (s *catalogRegexSession) close() {
	catalogRegexSessions.Delete(s.id)
	s.cancel()
	<-catalogRegexSlots
}

func (s *catalogRegexSession) match(index int, text string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.err != nil {
		return false, s.err
	}
	if s.original.Err() != nil {
		s.err = s.original.Err()
	} else if s.ctx.Err() != nil || s.terms >= s.maxTerms {
		s.err = ErrCatalogSearchBudget
	} else if index < 0 || index >= len(s.matchers) {
		s.err = ErrInvalidArgument
	}
	if s.err != nil {
		return false, s.err
	}
	s.terms++
	matched, err := s.matchers[index].Match(text)
	if err != nil || s.ctx.Err() != nil {
		s.err = ErrCatalogSearchBudget
	}
	if s.original.Err() != nil {
		s.err = s.original.Err()
	}
	return matched, s.err
}

func (s *catalogRegexSession) failure(err error) error {
	if err == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.original.Err() != nil {
		return s.original.Err()
	}
	if s.err != nil {
		return s.err
	}
	if s.ctx.Err() != nil {
		return ErrCatalogSearchBudget
	}
	return err
}

func (b *catalogMatchBuilder) regex(expression string) string {
	if b.regexSession == nil {
		return "SELECT NULL AS key_id,3 AS score WHERE 0"
	}
	index := b.regexSession.patterns[expression]
	matcher := b.regexSession.matchers[index]
	if !matcher.Valid() {
		return "SELECT NULL AS key_id,3 AS score WHERE 0"
	}
	sessionID := b.bind("regex_session", b.regexSession.id)
	patternID := b.bind("regex_pattern", int64(index))
	from, candidate := "catalog_query_terms t", ""
	if literal := matcher.RequiredLiteral(); literal != "" {
		from = "catalog_query_fts JOIN catalog_query_terms t ON t.id=catalog_query_fts.rowid"
		tokens := append([]string{catalogQueryScopeToken(b.pack, b.generation)}, catalogQueryGrams(literal, false)...)
		candidate = "catalog_query_fts MATCH " + b.bind("regex_match", strings.Join(tokens, " AND ")) + " AND "
	}
	return "SELECT t.key_id,3 AS score FROM " + from + " WHERE " + candidate + "t.pack_id=:pack AND t.generation_id=:generation AND mps_catalog_regexp(" + sessionID + "," + patternID + ",t.value)=1 GROUP BY t.key_id"
}

// Only fixed SQL columns are supplied by callers; request data stays bound.
func (b *catalogMatchBuilder) regexValue(expression, column string) string {
	if b.regexSession == nil {
		return "0"
	}
	index, ok := b.regexSession.patterns[expression]
	if !ok || !b.regexSession.matchers[index].Valid() {
		return "0"
	}
	return "mps_catalog_regexp(" + b.bind("regex_session", b.regexSession.id) + "," + b.bind("regex_pattern", int64(index)) + "," + column + ")=1"
}

// Keep the execution version in the cursor contract without changing persisted
// projection versions; upgrading this matcher must invalidate old cursors.
func catalogRegexFingerprintVersion() string {
	return catalogtext.RegexVersion + ":" + strconv.Itoa(catalogRegexTerms)
}
