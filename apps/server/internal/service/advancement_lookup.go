package service

import "context"

type AdvancementSourceMatch struct {
	SourceID   string         `json:"sourceId"`
	SourceName string         `json:"sourceName"`
	Item       ModContentItem `json:"item"`
}
type AdvancementSourceLookup struct {
	Sources []AdvancementSourceMatch `json:"sources"`
	HasMore bool                     `json:"hasMore"`
}

func (a *API) LocateAdvancementSources(ctx context.Context, packID, key, exclude string) (AdvancementSourceLookup, error) {
	result := AdvancementSourceLookup{Sources: []AdvancementSourceMatch{}}
	if err := a.ready(); err != nil {
		return result, err
	}
	if !catalogIDPattern.MatchString(key) || len(key) > 256 || len(exclude) > 128 {
		return result, ErrInvalidArgument
	}
	if _, err := a.repo.GetPack(ctx, packID); err != nil {
		return result, err
	}
	const bound = 8
	candidates, err := a.repo.LocateAdvancementSources(ctx, packID, key, exclude, bound+1)
	if err != nil {
		return result, err
	}
	result.HasMore = len(candidates) > bound
	for _, row := range candidates[:min(bound, len(candidates))] {
		result.Sources = append(result.Sources, AdvancementSourceMatch{SourceID: row.Record.ModID, SourceName: row.SourceName, Item: toModContentItem(row.Record)})
	}
	return result, nil
}
