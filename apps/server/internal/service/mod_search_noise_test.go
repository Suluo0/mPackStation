package service

import (
	"context"
	"testing"

	"mpackstation/internal/provider"
)

// 复刻平台对中文返回热门条目的现象：真实 fixture 召回之后再塞无关高下载项。
type noisyModSearchAdapter struct {
	provider.Adapter
	queries []provider.SearchRequest
}

func (a *noisyModSearchAdapter) Search(ctx context.Context, q provider.SearchRequest) (provider.SearchResult, error) {
	a.queries = append(a.queries, q)
	r, err := a.Adapter.Search(ctx, q)
	if err != nil {
		return r, err
	}
	r.Items = append(r.Items, provider.Project{ID: "book", Slug: "bookshelf", Name: "Bookshelf", Summary: "An open source library for other mods!", Downloads: 999999999})
	if q.Query == "配方" {
		r.Items = append(r.Items, provider.Project{ID: "summary", Slug: "recipe-helper", Name: "Recipe Helper", Summary: "处理配方冲突"})
	}
	return r, nil
}

func TestModSearchPrefixAndPinyinExcludeProviderNoise(t *testing.T) {
	for _, query := range []string{"通用", "通用机", "通用机械", "tongyongjixie", "tyjx"} {
		t.Run(query, func(t *testing.T) {
			app := modSearchFixtureApp(t, "neoforge", "1.21.1")
			base, err := provider.NewModrinthFixture([]byte(`{"projects":[
				{"id":"mek","slug":"mekanism","name":"Mekanism","loaders":["neoforge"],"downloads":1},
				{"id":"addon","slug":"mekanism-create","name":"Mekanism Create Integration","loaders":["neoforge"],"downloads":999999}
			]}`))
			if err != nil {
				t.Fatal(err)
			}
			adapter := &noisyModSearchAdapter{Adapter: base}
			app.SetProviderRegistry(provider.NewRegistry(adapter))
			result, err := app.ModSearchAll(context.Background(), packIDOf(t, app), ModSearchInput{Query: query})
			if err != nil {
				t.Fatal(err)
			}
			if len(result.Items) != 2 || result.Items[0].Slug != "mekanism" || result.Total != 2 {
				t.Fatalf("results = %v total=%d, want main before addon and no Bookshelf", slugs(result.Items), result.Total)
			}
			if len(adapter.queries) != 1 || adapter.queries[0].Query != "mekanism" || adapter.queries[0].Loader != "neoforge" || adapter.queries[0].MCVersion != "1.21.1" {
				t.Fatalf("provider query = %#v, want mekanism with current pack filters", adapter.queries)
			}
		})
	}
}

func TestModSearchNoiseFilterKeepsSummaryAndDiscovery(t *testing.T) {
	app := modSearchFixtureApp(t, "neoforge", "1.21.1")
	base, err := provider.NewModrinthFixture([]byte(`{"projects":[]}`))
	if err != nil {
		t.Fatal(err)
	}
	app.SetProviderRegistry(provider.NewRegistry(&noisyModSearchAdapter{Adapter: base}))
	for _, tc := range []struct {
		query, slug string
		count       int
	}{
		{"无关查询", "", 0}, {"配方", "recipe-helper", 1}, {"", "bookshelf", 1},
	} {
		result, err := app.ModSearchAll(context.Background(), packIDOf(t, app), ModSearchInput{Query: tc.query})
		if err != nil {
			t.Fatal(err)
		}
		if len(result.Items) != tc.count || result.Total != tc.count || (tc.count > 0 && result.Items[0].Slug != tc.slug) {
			t.Fatalf("query %q = %v total=%d", tc.query, slugs(result.Items), result.Total)
		}
	}
}

func TestModSearchProjectIDDirectLookupSurvivesCandidateFiltering(t *testing.T) {
	app := modSearchFixtureApp(t, "neoforge", "1.21.1")
	base, err := provider.NewModrinthFixture([]byte(`{"projects":[{"id":"direct-id","slug":"some-other-slug","name":"Direct Project","loaders":["neoforge"]}]}`))
	if err != nil {
		t.Fatal(err)
	}
	app.SetProviderRegistry(provider.NewRegistry(&noisyModSearchAdapter{Adapter: base}))
	result, err := app.ModSearchAll(context.Background(), packIDOf(t, app), ModSearchInput{Query: "direct-id"})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Items) != 1 || result.Items[0].ID != "direct-id" {
		t.Fatalf("direct lookup = %v, want exact project ID without noise", slugs(result.Items))
	}
}
