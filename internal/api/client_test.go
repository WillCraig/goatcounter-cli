package api

import (
	"compress/gzip"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestListSitesAuthAndURL(t *testing.T) {
	const token = "tok-list-sites"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.String() != "/api/v0/sites" {
			t.Errorf("url %s", r.URL)
		}
		if r.Header.Get("Authorization") != "Bearer "+token {
			t.Errorf("auth %q", r.Header.Get("Authorization"))
		}
		if strings.Contains(r.URL.String(), token) {
			t.Error("token leaked into the URL")
		}
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"sites":[{"id":3,"code":"blog","link_domain":"https://blog.example"}]}`)
	}))
	defer srv.Close()

	sites, err := (&Client{HTTP: srv.Client()}).ListSites(context.Background(), srv.URL, token)
	if err != nil {
		t.Fatal(err)
	}
	if len(sites) != 1 || sites[0].Code != "blog" || sites[0].ID != 3 {
		t.Fatalf("sites: %+v", sites)
	}
}

func TestCreateSite(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPut {
			t.Errorf("method %s", r.Method)
		}
		var body map[string]string
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		if body["code"] != "blog" || body["link_domain"] != "https://example.com" {
			t.Fatalf("body: %+v", body)
		}
		if _, ok := body["token"]; ok {
			t.Fatal("token in body")
		}
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"id":9,"code":"blog","link_domain":"https://example.com"}`)
	}))
	defer srv.Close()

	site, err := (&Client{HTTP: srv.Client()}).CreateSite(context.Background(), srv.URL, "tok", "blog", "https://example.com")
	if err != nil {
		t.Fatal(err)
	}
	if site.ID != 9 {
		t.Fatalf("site: %+v", site)
	}
}

func TestStatsQuery(t *testing.T) {
	const token = "tok-stats"
	seen := map[string]bool{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+token {
			t.Errorf("auth %q", r.Header.Get("Authorization"))
		}
		seen[r.URL.Path] = true
		q := r.URL.Query()
		if q.Get("start") != "2026-11-01T00:00:00Z" || q.Get("end") != "2026-11-07T23:59:59Z" || q.Get("path_by_name") != "" || q.Get("include_paths") != "" {
			t.Errorf("%s query %s", r.URL.Path, r.URL.RawQuery)
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v0/stats/total":
			io.WriteString(w, `{"total":12,"total_events":2,"total_utc":11}`)
		case "/api/v0/stats/hits":
			if q.Get("limit") != "3" {
				t.Errorf("limit %s", q.Get("limit"))
			}
			io.WriteString(w, `{"hits":[{"count":8,"path_id":1,"path":"/","title":"Home","event":false}],"total":8,"more":true}`)
		case "/api/v0/stats/toprefs":
			io.WriteString(w, `{"stats":[{"name":"Google","count":4,"ref_scheme":"g"}],"more":false}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	c := &Client{HTTP: srv.Client()}
	ctx := context.Background()
	total, err := c.Total(ctx, srv.URL, token, "2026-11-01T00:00:00Z", "2026-11-07T23:59:59Z", "")
	if err != nil || total.Total != 12 || total.TotalEvents != 2 {
		t.Fatalf("total %+v err %v", total, err)
	}
	hits, err := c.Hits(ctx, srv.URL, token, "2026-11-01T00:00:00Z", "2026-11-07T23:59:59Z", 3, "", nil)
	if err != nil || len(hits.Hits) != 1 || !hits.More || hits.Hits[0].Path != "/" {
		t.Fatalf("hits %+v err %v", hits, err)
	}
	refs, err := c.TopRefs(ctx, srv.URL, token, "2026-11-01T00:00:00Z", "2026-11-07T23:59:59Z", 3, 0)
	if err != nil || len(refs.Stats) != 1 || refs.Stats[0].Name != "Google" {
		t.Fatalf("refs %+v err %v", refs, err)
	}
	for _, p := range []string{"/api/v0/stats/total", "/api/v0/stats/hits", "/api/v0/stats/toprefs"} {
		if !seen[p] {
			t.Errorf("missing %s", p)
		}
	}
}

func TestDailySeriesKeptAsReturned(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v0/stats/total":
			io.WriteString(w, `{"total":5,"total_events":1,"total_utc":4,"stats":[{"day":"2019-08-10","hourly":[0,9,0],"daily":3,"weekly":8},{"day":"not-a-utc-bucket","daily":1}]}`)
		case "/api/v0/stats/hits":
			io.WriteString(w, `{"hits":[{"count":3,"path_id":9,"path":"/","title":"Home","max":3,"stats":[{"day":"2019-08-10","hourly":[0,9,0],"daily":3}]}],"total":3,"more":false}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	c := &Client{HTTP: srv.Client()}
	ctx := context.Background()
	total, err := c.Total(ctx, srv.URL, "tok", "2019-08-10T00:00:00Z", "2019-08-11T23:59:59Z", "")
	if err != nil {
		t.Fatal(err)
	}
	if total.TotalUTC != 4 || len(total.Stats) != 2 {
		t.Fatalf("total %+v", total)
	}
	if total.Stats[0].Day != "2019-08-10" || total.Stats[0].Daily != 3 || total.Stats[0].Weekly != 8 || len(total.Stats[0].Hourly) != 3 || total.Stats[0].Hourly[1] != 9 {
		t.Fatalf("day0 %+v", total.Stats[0])
	}
	if total.Stats[1].Day != "not-a-utc-bucket" || total.Stats[1].Daily != 1 || total.Stats[1].Hourly != nil {
		t.Fatalf("day1 %+v", total.Stats[1])
	}
	hits, err := c.Hits(ctx, srv.URL, "tok", "", "", 10, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(hits.Hits) != 1 || hits.Hits[0].Max != 3 || len(hits.Hits[0].Stats) != 1 || hits.Hits[0].Stats[0].Day != "2019-08-10" {
		t.Fatalf("hits %+v", hits)
	}
}

func TestStatPage(t *testing.T) {
	const token = "tok-stats-page"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+token {
			t.Errorf("auth %q", r.Header.Get("Authorization"))
		}
		if r.URL.Path != "/api/v0/stats/browsers" {
			t.Errorf("path %s", r.URL.Path)
		}
		q := r.URL.Query()
		if q.Get("start") != "2026-11-01T00:00:00Z" || q.Get("end") != "2026-11-07T23:59:59Z" || q.Get("limit") != "4" {
			t.Errorf("query %s", r.URL.RawQuery)
		}
		io.WriteString(w, `{"stats":[{"id":"Firefox","name":"Firefox","count":4},{"name":"Unknown","count":1}],"more":true}`)
	}))
	defer srv.Close()

	page, err := (&Client{HTTP: srv.Client()}).StatPage(context.Background(), srv.URL, token, "browsers", "2026-11-01T00:00:00Z", "2026-11-07T23:59:59Z", 4, 0, "")
	if err != nil {
		t.Fatal(err)
	}
	if !page.More || len(page.Stats) != 2 || page.Stats[0].ID != "Firefox" || page.Stats[1].ID != "" || page.Stats[1].Name != "Unknown" {
		t.Fatalf("page %+v", page)
	}
}

func TestRateLimitRetries(t *testing.T) {
	prev := rateLimitMissingWait
	rateLimitMissingWait = 0
	t.Cleanup(func() { rateLimitMissingWait = prev })

	var calls int
	var mu sync.Mutex
	var inflight int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		inflight++
		if inflight > 1 {
			t.Errorf("overlapping requests")
		}
		calls++
		n := calls
		mu.Unlock()
		defer func() {
			mu.Lock()
			inflight--
			mu.Unlock()
		}()
		if n < 3 {
			w.Header().Set("X-Rate-Limit-Reset", "0")
			w.WriteHeader(http.StatusTooManyRequests)
			io.WriteString(w, `{"error":"slow down"}`)
			return
		}
		io.WriteString(w, `{"sites":[]}`)
	}))
	defer srv.Close()

	sites, err := (&Client{HTTP: srv.Client()}).ListSites(context.Background(), srv.URL, "tok")
	if err != nil {
		t.Fatal(err)
	}
	if len(sites) != 0 || calls != 3 {
		t.Fatalf("sites=%d calls=%d", len(sites), calls)
	}
}

func TestRateLimitGivesUpAfterTwoRetries(t *testing.T) {
	var calls int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.Header().Set("X-Rate-Limit-Reset", "0")
		w.WriteHeader(http.StatusTooManyRequests)
		io.WriteString(w, `{"error":"slow down"}`)
	}))
	defer srv.Close()
	_, err := (&Client{HTTP: srv.Client()}).ListSites(context.Background(), srv.URL, "tok")
	if err == nil {
		t.Fatal("expected error")
	}
	var se *StatusError
	if !asStatus(err, &se) || se.Status != http.StatusTooManyRequests {
		t.Fatalf("err %v", err)
	}
	if calls != 3 {
		t.Fatalf("calls %d", calls)
	}
}

func TestRateLimitResetTooLong(t *testing.T) {
	var calls int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.Header().Set("X-Rate-Limit-Reset", "45")
		w.WriteHeader(http.StatusTooManyRequests)
		io.WriteString(w, `{"error":"slow down"}`)
	}))
	defer srv.Close()
	_, err := (&Client{HTTP: srv.Client()}).GetExport(context.Background(), srv.URL, "tok", 9)
	if err == nil || !strings.Contains(err.Error(), "45") {
		t.Fatalf("err %v", err)
	}
	if calls != 1 {
		t.Fatalf("calls %d", calls)
	}
}

func TestRateLimitMissingResetWaits(t *testing.T) {
	prev := rateLimitMissingWait
	rateLimitMissingWait = 20 * time.Millisecond
	t.Cleanup(func() { rateLimitMissingWait = prev })

	var calls int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if calls == 1 {
			w.WriteHeader(http.StatusTooManyRequests)
			io.WriteString(w, `{"error":"slow down"}`)
			return
		}
		io.WriteString(w, `{"sites":[]}`)
	}))
	defer srv.Close()
	start := time.Now()
	if _, err := (&Client{HTTP: srv.Client()}).ListSites(context.Background(), srv.URL, "tok"); err != nil {
		t.Fatal(err)
	}
	if calls != 2 {
		t.Fatalf("calls %d", calls)
	}
	if time.Since(start) < 20*time.Millisecond {
		t.Fatal("did not wait for a missing reset header")
	}
}

func TestPathFilterAndPathRefs(t *testing.T) {
	const path = "/posts/hello%20world"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		switch r.URL.Path {
		case "/api/v0/stats/total", "/api/v0/stats/hits", "/api/v0/stats/browsers":
			if q.Get("path_by_name") != "true" || q.Get("include_paths") != path {
				t.Errorf("%s query %s", r.URL.Path, r.URL.RawQuery)
			}
			if r.URL.Path == "/api/v0/stats/hits" && q.Get("limit") != "5" {
				t.Errorf("limit %s", q.Get("limit"))
			}
			switch r.URL.Path {
			case "/api/v0/stats/total":
				io.WriteString(w, `{"total":1,"total_events":0,"total_utc":1}`)
			case "/api/v0/stats/hits":
				io.WriteString(w, `{"hits":[{"count":1,"path_id":42,"path":"/posts/hello%20world"}],"more":false}`)
			default:
				io.WriteString(w, `{"stats":[{"id":"Firefox","name":"Firefox","count":1}],"more":false}`)
			}
		case "/api/v0/stats/hits/42":
			if q.Get("start") != "2026-11-01T00:00:00Z" || q.Get("limit") != "5" || q.Get("include_paths") != "" {
				t.Errorf("refs query %s", r.URL.RawQuery)
			}
			io.WriteString(w, `{"refs":[{"name":"News","count":1,"ref_scheme":"o"}],"more":true}`)
		default:
			t.Errorf("unexpected %s", r.URL.Path)
		}
	}))
	defer srv.Close()
	c := &Client{HTTP: srv.Client()}
	ctx := context.Background()
	if _, err := c.Total(ctx, srv.URL, "tok", "2026-11-01T00:00:00Z", "", path); err != nil {
		t.Fatal(err)
	}
	hits, err := c.Hits(ctx, srv.URL, "tok", "2026-11-01T00:00:00Z", "", 5, path, nil)
	if err != nil || len(hits.Hits) != 1 || hits.Hits[0].Path != path {
		t.Fatalf("hits %+v err %v", hits, err)
	}
	page, err := c.StatPage(ctx, srv.URL, "tok", "browsers", "2026-11-01T00:00:00Z", "", 5, 0, path)
	if err != nil || len(page.Stats) != 1 || page.Stats[0].ID != "Firefox" {
		t.Fatalf("page %+v err %v", page, err)
	}
	refs, err := c.PathRefs(ctx, srv.URL, "tok", hits.Hits[0].PathID, "2026-11-01T00:00:00Z", "", 5, 0)
	if err != nil || !refs.More || len(refs.Stats) != 1 || refs.Stats[0].Name != "News" || refs.Stats[0].RefScheme != "o" {
		t.Fatalf("refs %+v err %v", refs, err)
	}
}

func TestHitsExcludeAndOffsets(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v0/stats/hits":
			if q.Get("exclude_paths") != "1,2" || q.Get("limit") != "100" || q.Get("path_by_name") != "" {
				t.Errorf("hits query %s", r.URL.RawQuery)
			}
			io.WriteString(w, `{"hits":[{"count":1,"path_id":3,"path":"/c"}],"total":1,"more":false}`)
		case "/api/v0/stats/toprefs":
			if q.Get("offset") != "4" {
				t.Errorf("toprefs query %s", r.URL.RawQuery)
			}
			io.WriteString(w, `{"stats":[{"name":"News","count":1}],"more":false}`)
		case "/api/v0/stats/browsers":
			if q.Get("offset") != "2" || q.Get("include_paths") != "/posts/hello world" || q.Get("path_by_name") != "true" {
				t.Errorf("browsers query %s", r.URL.RawQuery)
			}
			io.WriteString(w, `{"stats":[{"name":"Firefox","count":2}],"more":false}`)
		case "/api/v0/stats/hits/42":
			if q.Get("offset") != "2" {
				t.Errorf("path refs query %s", r.URL.RawQuery)
			}
			io.WriteString(w, `{"refs":[{"name":"News","count":2,"ref_scheme":"o"}],"more":false}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	c := &Client{HTTP: srv.Client()}
	ctx := context.Background()
	hits, err := c.Hits(ctx, srv.URL, "tok", "", "", 100, "", []int64{1, 2})
	if err != nil || len(hits.Hits) != 1 || hits.Total != 1 {
		t.Fatalf("hits %+v err %v", hits, err)
	}
	refs, err := c.TopRefs(ctx, srv.URL, "tok", "", "", 100, 4)
	if err != nil || refs.Stats[0].Name != "News" {
		t.Fatalf("refs %+v err %v", refs, err)
	}
	page, err := c.StatPage(ctx, srv.URL, "tok", "browsers", "", "", 100, 2, "/posts/hello world")
	if err != nil || page.Stats[0].Name != "Firefox" {
		t.Fatalf("page %+v err %v", page, err)
	}
	pathRefs, err := c.PathRefs(ctx, srv.URL, "tok", 42, "", "", 100, 2)
	if err != nil || pathRefs.Stats[0].RefScheme != "o" || pathRefs.Stats[0].Name != "News" {
		t.Fatalf("path refs %+v err %v", pathRefs, err)
	}
}

func TestAPIError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		io.WriteString(w, `{"errors":{"code":["too short","reserved"]}}`)
	}))
	defer srv.Close()
	_, err := (&Client{HTTP: srv.Client()}).ListSites(context.Background(), srv.URL, "tok")
	if err == nil {
		t.Fatal("expected error")
	}
	var se *StatusError
	if !asStatus(err, &se) || se.Status != 400 {
		t.Fatalf("err %#v", err)
	}
	if !strings.Contains(err.Error(), "code: too short; reserved") {
		t.Fatalf("err %v", err)
	}
}

func TestRequestURITooLongHidesProxyBody(t *testing.T) {
	for _, tc := range []struct {
		name        string
		contentType string
		body        string
	}{
		{"html", "text/html", "<html><body>PROXY_HTML_MARKER request line too long</body></html>"},
		{"json", "application/json", `{"error":"PROXY_JSON_MARKER request line too long"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", tc.contentType)
				w.WriteHeader(http.StatusRequestURITooLong)
				io.WriteString(w, tc.body)
			}))
			defer srv.Close()

			_, err := (&Client{HTTP: srv.Client()}).ListSites(context.Background(), srv.URL, "tok")
			var se *StatusError
			if !asStatus(err, &se) || se.Status != http.StatusRequestURITooLong {
				t.Fatalf("err %#v", err)
			}
			msg := err.Error()
			if !strings.Contains(msg, "HTTP 414") || !strings.Contains(msg, "request URI too long") {
				t.Fatalf("msg %q", msg)
			}
			if strings.Contains(msg, "PROXY_") || strings.Contains(msg, "<html") {
				t.Fatalf("proxy body leaked into error: %q", msg)
			}
		})
	}
}

func TestExportGzip(t *testing.T) {
	const csv = "Path,Title\n/,Home\n"
	var polls int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/v0/export":
			var body map[string]string
			json.NewDecoder(r.Body).Decode(&body)
			if body["format"] != "csv" {
				t.Errorf("format %q", body["format"])
			}
			w.WriteHeader(http.StatusAccepted)
			io.WriteString(w, `{"id":7,"format":"csv","finished_at":null}`)
		case r.URL.Path == "/api/v0/export/7":
			polls++
			if polls == 1 {
				io.WriteString(w, `{"id":7,"finished_at":null}`)
				return
			}
			io.WriteString(w, `{"id":7,"finished_at":"2026-11-13T00:00:00Z","num_rows":1}`)
		case r.URL.Path == "/api/v0/export/7/download":
			var buf strings.Builder
			zw := gzip.NewWriter(&buf)
			zw.Write([]byte(csv))
			zw.Close()
			w.Header().Set("Content-Type", "application/gzip")
			w.Write([]byte(buf.String()))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	c := &Client{HTTP: srv.Client()}
	exp, err := c.StartExport(context.Background(), srv.URL, "tok", 0)
	if err != nil || exp.ID != 7 || exp.Finished() {
		t.Fatalf("start %+v %v", exp, err)
	}
	exp, err = c.GetExport(context.Background(), srv.URL, "tok", 7)
	if err != nil || exp.Finished() {
		t.Fatalf("first poll %+v %v", exp, err)
	}
	exp, err = c.GetExport(context.Background(), srv.URL, "tok", 7)
	if err != nil || !exp.Finished() || exp.NumRows == nil || *exp.NumRows != 1 {
		t.Fatalf("second poll %+v %v", exp, err)
	}
	got, pending, err := c.DownloadExport(context.Background(), srv.URL, "tok", 7)
	if err != nil || pending {
		t.Fatalf("download pending=%v err=%v", pending, err)
	}
	if string(got) != csv {
		t.Fatalf("csv %q", got)
	}
}

func TestDownloadPending(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusAccepted)
		io.WriteString(w, `{"error":"still being generated"}`)
	}))
	defer srv.Close()
	_, pending, err := (&Client{HTTP: srv.Client()}).DownloadExport(context.Background(), srv.URL, "tok", 1)
	if err != nil || !pending {
		t.Fatalf("pending=%v err=%v", pending, err)
	}
}

func TestNormalizeBase(t *testing.T) {
	got, err := NormalizeBase("https://stats.example.com/api/v0/")
	if err != nil || got != "https://stats.example.com" {
		t.Fatalf("got %q err %v", got, err)
	}
	if _, err := NormalizeBase("https://user:secret@stats.example.com"); err == nil {
		t.Fatal("credentials should be rejected")
	}
	if _, err := NormalizeBase("https://stats.example.com/extra"); err == nil {
		t.Fatal("path should be rejected")
	}
	got, err = NormalizeBase("stats.example.com")
	if err != nil || got != "https://stats.example.com" {
		t.Fatalf("got %q err %v", got, err)
	}
	for _, raw := range []string{
		`https://x.com"onload=alert(1)`,
		"https://x.com'onload=1",
		"https://x.com<svg",
		"https://x.com>",
		"https://x\u00a0.com",
		"https://x\u2003.com",
	} {
		if _, err := NormalizeBase(raw); err == nil {
			t.Errorf("invalid host accepted: %q", raw)
		}
	}
}

func TestRefuseCrossHostRedirect(t *testing.T) {
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("followed redirect to a different host")
		if r.Header.Get("Authorization") != "" {
			t.Error("authorization forwarded")
		}
	}))
	defer other.Close()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other.URL+"/api/v0/sites", http.StatusFound)
	}))
	defer srv.Close()

	client := srv.Client()
	client.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if req.URL.Host != via[0].URL.Host {
			return errString("refusing to follow a redirect to a different host")
		}
		return nil
	}
	_, err := (&Client{HTTP: client}).ListSites(context.Background(), srv.URL, "tok-redirect")
	if err == nil || !strings.Contains(err.Error(), "different host") {
		t.Fatalf("err %v", err)
	}
}

func TestZeroClientRefusesCrossHostRedirect(t *testing.T) {
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("followed redirect to a different host")
		if r.Header.Get("Authorization") != "" {
			t.Error("authorization forwarded")
		}
	}))
	defer other.Close()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other.URL+"/api/v0/sites", http.StatusFound)
	}))
	defer srv.Close()

	var client Client
	_, err := client.ListSites(context.Background(), srv.URL, "tok-redirect")
	if err == nil || !strings.Contains(err.Error(), "different host") {
		t.Fatalf("err %v", err)
	}
}

type errString string

func (e errString) Error() string { return string(e) }

func asStatus(err error, dest **StatusError) bool {
	se, ok := err.(*StatusError)
	if ok {
		*dest = se
	}
	return ok
}
