package cli

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/WillCraig/goatcounter-cli/internal/api"
)

const statsAllLimit = 100

// statsMaxPages stops a --all loop that never clears more.
// 100 pages at the API limit of 100 rows is 10,000 rows.
var statsMaxPages = 100

func statsLimit(opts options) int {
	if opts.All {
		return statsAllLimit
	}
	return opts.Top
}

func collectHits(ctx context.Context, client *api.Client, base, token, start, end string, opts options) (api.HitsPage, error) {
	limit := statsLimit(opts)
	if !opts.All {
		return client.Hits(ctx, base, token, start, end, limit, opts.Path, nil)
	}
	var (
		rows    []api.Hit
		exclude []int64
		last    api.HitsPage
	)
	for page := 0; page < statsMaxPages; page++ {
		got, err := client.Hits(ctx, base, token, start, end, limit, opts.Path, exclude)
		if err != nil {
			return api.HitsPage{}, hitsPageError(err, len(exclude))
		}
		last = got
		rows = append(rows, got.Hits...)
		if !got.More || page == statsMaxPages-1 {
			break
		}
		for _, h := range got.Hits {
			if h.PathID != 0 {
				exclude = append(exclude, h.PathID)
			}
		}
	}
	if rows == nil {
		rows = []api.Hit{}
	}
	last.Hits = rows
	return last, nil
}

func hitsPageError(err error, excluded int) error {
	var se *api.StatusError
	if errors.As(err, &se) && se.Status == http.StatusRequestURITooLong {
		return fmt.Errorf("stats --all: exclude_paths query (%d path ids) exceeded the server/proxy request-line limit (HTTP 414); use --top, a narrower date range, or raise the proxy limit", excluded)
	}
	return err
}

func collectRefs(ctx context.Context, client *api.Client, base, token, start, end string, opts options, pathID int64) (api.RefsPage, error) {
	limit := statsLimit(opts)
	fetch := func(offset int) (api.RefsPage, error) {
		if opts.Path != "" {
			if pathID == 0 {
				return api.RefsPage{Stats: []api.Ref{}}, nil
			}
			return client.PathRefs(ctx, base, token, pathID, start, end, limit, offset)
		}
		return client.TopRefs(ctx, base, token, start, end, limit, offset)
	}
	if !opts.All {
		return fetch(0)
	}
	return collectRefPages(fetch)
}

func collectRefPages(fetch func(int) (api.RefsPage, error)) (api.RefsPage, error) {
	var (
		rows []api.Ref
		last api.RefsPage
	)
	for page := 0; page < statsMaxPages; page++ {
		got, err := fetch(len(rows))
		if err != nil {
			return api.RefsPage{}, err
		}
		last = got
		rows = append(rows, got.Stats...)
		if !got.More || page == statsMaxPages-1 {
			break
		}
	}
	if rows == nil {
		rows = []api.Ref{}
	}
	last.Stats = rows
	return last, nil
}

func collectBreakdown(ctx context.Context, client *api.Client, base, token, start, end, page string, opts options) (breakdown, error) {
	limit := statsLimit(opts)
	fetch := func(offset int) (api.StatPage, error) {
		return client.StatPage(ctx, base, token, page, start, end, limit, offset, opts.Path)
	}
	if page == "sizes" || !opts.All {
		got, err := fetch(0)
		if err != nil {
			return breakdown{}, err
		}
		return breakdownFrom(got), nil
	}
	var (
		rows []breakdownRow
		last breakdown
	)
	for n := 0; n < statsMaxPages; n++ {
		got, err := fetch(len(rows))
		if err != nil {
			return breakdown{}, err
		}
		last = breakdownFrom(got)
		rows = append(rows, last.Rows...)
		if !got.More || n == statsMaxPages-1 {
			break
		}
	}
	if rows == nil {
		rows = []breakdownRow{}
	}
	last.Rows = rows
	return last, nil
}

func breakdownFrom(page api.StatPage) breakdown {
	rows := make([]breakdownRow, len(page.Stats))
	for i, row := range page.Stats {
		rows[i] = breakdownRow{ID: row.ID, Name: row.Name, Count: row.Count}
	}
	return breakdown{Rows: rows, More: page.More}
}

func pathIDOf(hits []api.Hit) int64 {
	if len(hits) == 0 {
		return 0
	}
	return hits[0].PathID
}
