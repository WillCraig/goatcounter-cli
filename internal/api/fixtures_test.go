package api

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

// TestFixturesDecode pins the API wire format with schema-derived payloads
// from testdata. Each case decodes through the same shape the client uses
// and asserts concrete non-zero values for every field the CLI consumes, so
// renaming or removing a consumed JSON key makes a test fail instead of
// silently producing a zero value.
func TestFixturesDecode(t *testing.T) {
	tests := []struct {
		name  string
		file  string
		check func(t *testing.T, raw []byte)
	}{
		{
			name: "stats total",
			file: "stats_total.json",
			check: func(t *testing.T, raw []byte) {
				var got Total
				unmarshalFixture(t, raw, &got)
				if got.Total != 42 || got.TotalEvents != 5 || got.TotalUTC != 37 {
					t.Fatalf("totals: %+v", got)
				}
				if len(got.Stats) != 2 {
					t.Fatalf("stats: %+v", got.Stats)
				}
				first := got.Stats[0]
				if first.Day != "2026-12-01" || first.Daily != 6 || first.Weekly != 14 || first.Monthly != 18 {
					t.Fatalf("first day: %+v", first)
				}
				if len(first.Hourly) != 24 || first.Hourly[8] != 1 || first.Hourly[9] != 2 || first.Hourly[12] != 3 {
					t.Fatalf("first day hourly: %+v", first.Hourly)
				}
				second := got.Stats[1]
				if second.Day != "2026-12-02" || second.Daily != 4 || second.Hourly != nil || second.Weekly != 0 || second.Monthly != 0 {
					t.Fatalf("second day: %+v", second)
				}
			},
		},
		{
			name: "stats hits",
			file: "stats_hits.json",
			check: func(t *testing.T, raw []byte) {
				var got HitsPage
				unmarshalFixture(t, raw, &got)
				if got.Total != 11 || !got.More || len(got.Hits) != 2 {
					t.Fatalf("hits page: %+v", got)
				}
				first := got.Hits[0]
				if first.Count != 9 || first.PathID != 101 || first.Path != "/docs/start" || first.Event || first.Title != "Getting started" || first.Max != 4 {
					t.Fatalf("first hit: %+v", first)
				}
				if len(first.Stats) != 2 {
					t.Fatalf("first hit stats: %+v", first.Stats)
				}
				d0 := first.Stats[0]
				if d0.Day != "2026-12-01" || d0.Daily != 4 || d0.Weekly != 7 || d0.Monthly != 9 {
					t.Fatalf("first hit day 0: %+v", d0)
				}
				if len(d0.Hourly) != 24 || d0.Hourly[8] != 1 || d0.Hourly[9] != 2 {
					t.Fatalf("first hit day 0 hourly: %+v", d0.Hourly)
				}
				d1 := first.Stats[1]
				if d1.Day != "2026-12-02" || d1.Daily != 5 || d1.Weekly != 0 || d1.Monthly != 0 || len(d1.Hourly) != 24 {
					t.Fatalf("first hit day 1: %+v", d1)
				}
				second := got.Hits[1]
				if second.Count != 2 || second.PathID != 202 || second.Path != "/signup" || !second.Event || second.Title != "Signup click" || second.Max != 2 {
					t.Fatalf("second hit: %+v", second)
				}
				if len(second.Stats) != 1 || second.Stats[0].Day != "2026-12-01" || second.Stats[0].Daily != 2 || len(second.Stats[0].Hourly) != 24 || second.Stats[0].Hourly[10] != 2 {
					t.Fatalf("second hit stats: %+v", second.Stats)
				}
			},
		},
		{
			name: "stats toprefs",
			file: "stats_toprefs.json",
			check: func(t *testing.T, raw []byte) {
				var got RefsPage
				unmarshalFixture(t, raw, &got)
				want := []Ref{
					{Name: "Google", Count: 21, RefScheme: "g"},
					{Name: "github.com", Count: 7, RefScheme: "h"},
					{Name: "newsletter", Count: 3, RefScheme: "c"},
					{Name: "Other", Count: 1, RefScheme: "o"},
				}
				if !got.More || !reflect.DeepEqual(got.Stats, want) {
					t.Fatalf("toprefs: %+v", got)
				}
			},
		},
		{
			name: "stats hits path refs",
			file: "stats_hits_path_refs.json",
			check: func(t *testing.T, raw []byte) {
				var wire struct {
					Refs []Ref `json:"refs"`
					More bool  `json:"more"`
				}
				unmarshalFixture(t, raw, &wire)
				got := RefsPage{Stats: wire.Refs, More: wire.More}
				want := []Ref{
					{Name: "Google", Count: 6, RefScheme: "g"},
					{Name: "news.example", Count: 2, RefScheme: "h"},
					{Name: "launch-post", Count: 1, RefScheme: "c"},
				}
				if !got.More || !reflect.DeepEqual(got.Stats, want) {
					t.Fatalf("path refs: %+v", got)
				}
			},
		},
		{
			name: "stats browsers page",
			file: "stats_browsers.json",
			check: func(t *testing.T, raw []byte) {
				var got StatPage
				unmarshalFixture(t, raw, &got)
				want := []HitStat{
					{ID: "Firefox", Name: "Firefox", Count: 20},
					{ID: "Chrome", Name: "Chrome", Count: 12},
					{Name: "Unknown", Count: 5},
				}
				if !got.More || !reflect.DeepEqual(got.Stats, want) {
					t.Fatalf("browsers page: %+v", got)
				}
				if got.Stats[2].ID != "" {
					t.Fatalf("missing id became %q", got.Stats[2].ID)
				}
			},
		},
		{
			name: "paths page",
			file: "paths.json",
			check: func(t *testing.T, raw []byte) {
				var got PathsPage
				unmarshalFixture(t, raw, &got)
				want := []Path{
					{ID: 101, Path: "/docs/start", Title: "Getting started", Event: false},
					{ID: 102, Path: "/signup", Title: "", Event: true},
				}
				if !got.More || !reflect.DeepEqual(got.Paths, want) {
					t.Fatalf("paths page: %+v", got)
				}
			},
		},
		{
			name: "export finished",
			file: "export_finished.json",
			check: func(t *testing.T, raw []byte) {
				var got Export
				unmarshalFixture(t, raw, &got)
				if got.ID != 77 || got.Format != "csv" {
					t.Fatalf("export identity: %+v", got)
				}
				if got.FinishedAt == nil || *got.FinishedAt != "2026-12-18T10:01:00Z" {
					t.Fatalf("finished_at: %+v", got.FinishedAt)
				}
				if got.NumRows == nil || *got.NumRows != 12 {
					t.Fatalf("num_rows: %+v", got.NumRows)
				}
				if got.LastHitID == nil || *got.LastHitID != 345 {
					t.Fatalf("last_hit_id: %+v", got.LastHitID)
				}
				if got.Error != nil {
					t.Fatalf("error: %+v", got.Error)
				}
				if !got.Finished() || got.Failed() != "" {
					t.Fatalf("finished=%v failed=%q", got.Finished(), got.Failed())
				}
			},
		},
		{
			name: "export failed",
			file: "export_failed.json",
			check: func(t *testing.T, raw []byte) {
				var got Export
				unmarshalFixture(t, raw, &got)
				if got.ID != 78 || got.Format != "csv" {
					t.Fatalf("export identity: %+v", got)
				}
				if got.FinishedAt == nil || *got.FinishedAt != "2026-12-18T10:02:00Z" {
					t.Fatalf("finished_at: %+v", got.FinishedAt)
				}
				if got.Error == nil || *got.Error != "fixture export failed" {
					t.Fatalf("error: %+v", got.Error)
				}
				if got.NumRows == nil || *got.NumRows != 7 {
					t.Fatalf("num_rows: %+v", got.NumRows)
				}
				if got.LastHitID == nil || *got.LastHitID != 456 {
					t.Fatalf("last_hit_id: %+v", got.LastHitID)
				}
				if !got.Finished() || got.Failed() != "fixture export failed" {
					t.Fatalf("finished=%v failed=%q", got.Finished(), got.Failed())
				}
			},
		},
		{
			name: "me token",
			file: "me.json",
			check: func(t *testing.T, raw []byte) {
				var got struct {
					Token TokenInfo `json:"token"`
				}
				unmarshalFixture(t, raw, &got)
				if got.Token.Name != "fixture-token" || got.Token.Permissions != 126 || !reflect.DeepEqual(got.Token.Sites, []int64{1, 2}) {
					t.Fatalf("token: %+v", got.Token)
				}
			},
		},
		{
			name: "sites list",
			file: "sites.json",
			check: func(t *testing.T, raw []byte) {
				var got struct {
					Sites []Site `json:"sites"`
				}
				unmarshalFixture(t, raw, &got)
				if len(got.Sites) != 2 {
					t.Fatalf("sites: %+v", got.Sites)
				}
				first := got.Sites[0]
				if first.ID != 1 || first.Parent != nil || first.Code != "fixture-site" || first.Cname != nil || first.LinkDomain != "https://fixture.example" || !first.ReceivedData {
					t.Fatalf("first site: %+v", first)
				}
				second := got.Sites[1]
				if second.ID != 2 || second.Parent == nil || *second.Parent != 1 || second.Code != "fixture-blog" || second.LinkDomain != "https://blog.fixture.example" || second.ReceivedData {
					t.Fatalf("second site: %+v", second)
				}
				if second.Cname == nil || *second.Cname != "stats.fixture.example" {
					t.Fatalf("second site cname: %+v", second.Cname)
				}
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			raw, err := os.ReadFile(filepath.Join("testdata", tt.file))
			if err != nil {
				t.Fatalf("read fixture: %v", err)
			}
			tt.check(t, raw)
		})
	}
}

func unmarshalFixture(t *testing.T, raw []byte, dest any) {
	t.Helper()
	if err := json.Unmarshal(raw, dest); err != nil {
		t.Fatalf("json.Unmarshal: %v", err)
	}
}
