// Package catalogresolver contains pure rules for resolving resource
// contributions. Persistence and source discovery belong to the host.
package catalogresolver

import "sort"

// Truth records whether a source or definition is known to participate.
// Unknown is deliberately distinct from false.
type Truth uint8

const (
	Unknown Truth = iota
	False
	True
)

// SourceOrder is an evidence-backed precedence position. Scheme identifies
// the loader/rule set that assigned Rank; ranks from different schemes cannot
// be compared.
type SourceOrder struct {
	Scheme string
	Rank   int64
	Known  bool
}

// Contribution is one definition candidate from one source.
type Contribution struct {
	Key        string
	Definition string
	SourceID   string
	Enabled    Truth
	Condition  Truth
	Order      SourceOrder
}

// Decision reports the only safe winner, or why no winner can be asserted.
type Decision struct {
	Key        string
	Definition string
	SourceID   string
	State      string // selected, excluded, or unknown
	Reason     string
}

// ResolveOverlay selects one definition only when participation and relative
// source order are proven. It never falls back to parse time, IDs, or input
// slice order.
func ResolveOverlay(candidates []Contribution) []Decision {
	byKey := make(map[string][]Contribution)
	for _, candidate := range candidates {
		if candidate.Key == "" || candidate.Definition == "" || candidate.SourceID == "" {
			continue
		}
		byKey[candidate.Key] = append(byKey[candidate.Key], candidate)
	}
	keys := make([]string, 0, len(byKey))
	for key := range byKey {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	out := make([]Decision, 0, len(keys))
	for _, key := range keys {
		items := byKey[key]
		eligible := make([]Contribution, 0, len(items))
		unresolved := false
		for _, item := range items {
			switch {
			case item.Enabled == False || item.Condition == False:
				continue
			case item.Enabled != True || item.Condition != True:
				unresolved = true
			default:
				eligible = append(eligible, item)
			}
		}
		if unresolved {
			out = append(out, Decision{Key: key, State: "unknown", Reason: "participation or source order is unknown"})
			continue
		}
		if len(eligible) == 0 {
			out = append(out, Decision{Key: key, State: "excluded", Reason: "no proven active definition"})
			continue
		}
		if len(eligible) == 1 {
			winner := eligible[0]
			out = append(out, Decision{Key: key, Definition: winner.Definition, SourceID: winner.SourceID, State: "selected", Reason: "only proven active definition"})
			continue
		}
		for _, item := range eligible {
			if !item.Order.Known || item.Order.Scheme == "" {
				unresolved = true
				break
			}
		}
		if unresolved {
			out = append(out, Decision{Key: key, State: "unknown", Reason: "competing source order is unknown"})
			continue
		}
		scheme := eligible[0].Order.Scheme
		for _, item := range eligible[1:] {
			if item.Order.Scheme != scheme {
				unresolved = true
				break
			}
		}
		if unresolved {
			out = append(out, Decision{Key: key, State: "unknown", Reason: "source order schemes are incomparable"})
			continue
		}
		sort.Slice(eligible, func(i, j int) bool { return eligible[i].Order.Rank > eligible[j].Order.Rank })
		if len(eligible) > 1 && eligible[0].Order.Rank == eligible[1].Order.Rank {
			out = append(out, Decision{Key: key, State: "unknown", Reason: "source precedence is tied"})
			continue
		}
		winner := eligible[0]
		out = append(out, Decision{Key: key, Definition: winner.Definition, SourceID: winner.SourceID, State: "selected", Reason: "highest proven source precedence"})
	}
	return out
}
