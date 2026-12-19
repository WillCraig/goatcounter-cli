package cli

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

func TestStatsAllPagesUntilMoreClears(t *testing.T) {
	var mu sync.Mutex
	var inflight, maxInflight int
	var hitsCalls, refCalls, browserCalls, sizeCalls int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		inflight++
		if inflight > maxInflight {
			maxInflight = inflight
		}
		mu.Unlock()
		defer func() {
			mu.Lock()
			inflight--
			mu.Unlock()
		}()

		q := r.URL.Query()
		if q.Get("path_by_name") != "" || q.Get("include_paths") != "" {
			t.Errorf("%s should be site-wide, query %s", r.URL.Path, r.URL.RawQuery)
		}
		switch r.URL.Path {
		case "/api/v0/stats/total":
			ioWrite(w, `{"total":9,"total_events":1,"total_utc":8}`)
		case "/api/v0/stats/hits":
			hitsCalls++
			if q.Get("limit") != "100" {
				t.Errorf("hits limit %s", q.Get("limit"))
			}
			switch q.Get("exclude_paths") {
			case "":
				ioWrite(w, `{"hits":[{"count":4,"path_id":1,"path":"/a","title":"A"},{"count":3,"path_id":2,"path":"/b"}],"total":7,"more":true}`)
			case "1,2":
				ioWrite(w, `{"hits":[{"count":1,"path_id":3,"path":"/c"}],"total":1,"more":false}`)
			default:
				t.Errorf("exclude_paths %q", q.Get("exclude_paths"))
				http.NotFound(w, r)
			}
		case "/api/v0/stats/toprefs":
			refCalls++
			if q.Get("limit") != "100" {
				t.Errorf("refs limit %s", q.Get("limit"))
			}
			switch q.Get("offset") {
			case "":
				ioWrite(w, `{"stats":[{"name":"Google","count":2},{"name":"News","count":1}],"more":true}`)
			case "2":
				ioWrite(w, `{"stats":[{"name":"Direct","count":1}],"more":false}`)
			default:
				t.Errorf("refs offset %q", q.Get("offset"))
			}
		case "/api/v0/stats/browsers":
			browserCalls++
			switch q.Get("offset") {
			case "":
				ioWrite(w, `{"stats":[{"name":"Firefox","count":4},{"id":"x","name":"","count":1}],"more":true}`)
			case "2":
				ioWrite(w, `{"stats":[{"name":"Safari","count":1}],"more":false}`)
			default:
				t.Errorf("browsers offset %q", q.Get("offset"))
			}
		case "/api/v0/stats/sizes":
			sizeCalls++
			ioWrite(w, `{"stats":[{"name":"phone","count":1},{"name":"tablet","count":1},{"name":"desktop","count":1},{"name":"desktophd","count":1},{"name":"unknown","count":1}],"more":true}`)
		default:
			t.Errorf("unexpected %s", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	args := []string{"GOATCOUNTER_TOKEN=tok"}
	code, out, errOut := run(t, args, "--url", srv.URL, "stats", "blog", "--all", "--with", "browsers,sizes")
	if code != 0 {
		t.Fatal(errOut)
	}
	if strings.Contains(out, "raise --top") {
		t.Fatalf("hint printed:\n%s", out)
	}
	for _, want := range []string{"/a", "/b", "/c", "Google", "News", "Direct", "Firefox", "Safari", "phone", "desktophd"} {
		if !strings.Contains(out, want) {
			t.Errorf("text missing %s\n%s", want, out)
		}
	}
	if hitsCalls != 2 || refCalls != 2 || browserCalls != 2 || sizeCalls != 1 || maxInflight != 1 {
		t.Fatalf("hits=%d refs=%d browsers=%d sizes=%d inflight=%d", hitsCalls, refCalls, browserCalls, sizeCalls, maxInflight)
	}

	code, out, errOut = run(t, args, "--json", "--url", srv.URL, "stats", "blog", "--all", "--with", "browsers,sizes")
	if code != 0 {
		t.Fatal(errOut)
	}
	var doc map[string]any
	if err := json.Unmarshal([]byte(out), &doc); err != nil {
		t.Fatal(err)
	}
	if _, ok := doc["refs"]; ok {
		t.Fatal("refs key should not be added")
	}
	if doc["total"] != float64(9) || doc["more_pages"] != false || doc["more_referrers"] != false {
		t.Fatalf("doc %+v", doc)
	}
	pages, _ := doc["pages"].([]any)
	refs, _ := doc["referrers"].([]any)
	if len(pages) != 3 || len(refs) != 3 {
		t.Fatalf("pages %d refs %d", len(pages), len(refs))
	}
	breakdowns, _ := doc["breakdowns"].(map[string]any)
	browsers, _ := breakdowns["browsers"].(map[string]any)
	sizes, _ := breakdowns["sizes"].(map[string]any)
	if browsers["more"] != false || sizes["more"] != true {
		t.Fatalf("breakdowns %+v", breakdowns)
	}
	sizeRows, _ := sizes["rows"].([]any)
	if len(sizeRows) != 5 {
		t.Fatalf("sizes %+v", sizes)
	}
	browserRows, _ := browsers["rows"].([]any)
	if len(browserRows) != 3 {
		t.Fatalf("browsers %+v", browsers)
	}
	nameless, _ := browserRows[1].(map[string]any)
	if nameless["name"] != "" || nameless["id"] != "x" {
		t.Fatalf("nameless %+v", nameless)
	}
	if hitsCalls != 4 {
		t.Fatalf("json run should page hits again, hits=%d", hitsCalls)
	}
}

func TestStatsAllUsageAndDefaultLimit(t *testing.T) {
	var hits int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		switch r.URL.Path {
		case "/api/v0/stats/total":
			ioWrite(w, `{"total":1,"total_events":0,"total_utc":1}`)
		case "/api/v0/stats/hits":
			hits++
			if q.Get("limit") != "2" || q.Get("exclude_paths") != "" {
				t.Errorf("hits query %s", r.URL.RawQuery)
			}
			ioWrite(w, `{"hits":[{"count":1,"path_id":1,"path":"/"}],"more":true}`)
		case "/api/v0/stats/toprefs":
			if q.Get("offset") != "" {
				t.Errorf("offset %s", q.Get("offset"))
			}
			ioWrite(w, `{"stats":[{"name":"Google","count":1}],"more":true}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	code, out, errOut := run(t, []string{"GOATCOUNTER_TOKEN=tok"}, "--url", srv.URL, "stats", "blog", "--top", "2")
	if code != 0 {
		t.Fatal(errOut)
	}
	if hits != 1 || !strings.Contains(out, "more pages exist; raise --top") || !strings.Contains(out, "more referrers exist; raise --top") {
		t.Fatalf("hits=%d out:\n%s", hits, out)
	}

	code, _, errOut = run(t, []string{"GOATCOUNTER_TOKEN=tok"}, "stats", "blog", "--all", "--top", "2")
	if code != exitUsage || !strings.Contains(errOut, "--all and --top") {
		t.Fatalf("code=%d err=%s", code, errOut)
	}
	code, _, errOut = run(t, []string{"GOATCOUNTER_TOKEN=tok"}, "sites", "--all")
	if code != exitUsage || !strings.Contains(errOut, "sites accepts only") {
		t.Fatalf("code=%d err=%s", code, errOut)
	}
	code, _, errOut = run(t, nil, "stats", "blog", "--path", "")
	if code != exitUsage || !strings.Contains(errOut, "--path") {
		t.Fatalf("code=%d err=%s", code, errOut)
	}
	code, out, _ = run(t, nil, "--help")
	if !strings.Contains(out, "match the path field") {
		t.Fatalf("help missing path note:\n%s", out)
	}
}

func TestStatsAllPathReferrersAndPageCap(t *testing.T) {
	statsMaxPages = 2
	t.Cleanup(func() { statsMaxPages = 100 })

	var hits, refs, browsers int
	var sawTopRefs bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		switch r.URL.Path {
		case "/api/v0/stats/total":
			if q.Get("path_by_name") != "true" || q.Get("include_paths") != "/posts/hello world" {
				t.Errorf("total query %s", r.URL.RawQuery)
			}
			ioWrite(w, `{"total":2,"total_events":0,"total_utc":2}`)
		case "/api/v0/stats/hits":
			hits++
			if q.Get("exclude_paths") != "" || q.Get("include_paths") != "/posts/hello world" || q.Get("limit") != "100" {
				t.Errorf("hits query %s", r.URL.RawQuery)
			}
			ioWrite(w, `{"hits":[{"count":2,"path_id":42,"path":"/posts/hello world"}],"more":false}`)
		case "/api/v0/stats/hits/42":
			refs++
			switch q.Get("offset") {
			case "":
				ioWrite(w, `{"refs":[{"name":"One","count":1},{"name":"Two","count":1}],"more":true}`)
			case "2":
				ioWrite(w, `{"refs":[{"name":"Three","count":1}],"more":true}`)
			default:
				t.Errorf("path ref offset %q", q.Get("offset"))
			}
		case "/api/v0/stats/browsers":
			browsers++
			if q.Get("include_paths") != "/posts/hello world" {
				t.Errorf("browsers query %s", r.URL.RawQuery)
			}
			switch q.Get("offset") {
			case "":
				ioWrite(w, `{"stats":[{"name":"Firefox","count":1},{"name":"Safari","count":1}],"more":true}`)
			case "2":
				ioWrite(w, `{"stats":[{"name":"Other","count":1}],"more":true}`)
			default:
				t.Errorf("browsers offset %q", q.Get("offset"))
			}
		case "/api/v0/stats/toprefs":
			sawTopRefs = true
			http.NotFound(w, r)
		default:
			t.Errorf("unexpected %s", r.URL.Path)
		}
	}))
	defer srv.Close()

	code, out, errOut := run(t, []string{"GOATCOUNTER_TOKEN=tok"}, "--json", "--url", srv.URL, "stats", "blog", "--all", "--path", "/posts/hello world", "--with", "browsers")
	if code != 0 {
		t.Fatal(errOut)
	}
	if sawTopRefs {
		t.Fatal("site-wide toprefs was called")
	}
	if hits != 1 || refs != 2 || browsers != 2 {
		t.Fatalf("hits=%d refs=%d browsers=%d", hits, refs, browsers)
	}
	if strings.Contains(out, "raise --top") {
		t.Fatalf("hint in json? %s", out)
	}
	var doc map[string]any
	if err := json.Unmarshal([]byte(out), &doc); err != nil {
		t.Fatal(err)
	}
	if doc["more_referrers"] != true {
		t.Fatalf("more_referrers %+v", doc["more_referrers"])
	}
	referrers, _ := doc["referrers"].([]any)
	if len(referrers) != 3 {
		t.Fatalf("referrers %+v", doc["referrers"])
	}
	breakdowns := doc["breakdowns"].(map[string]any)
	browsersDoc := breakdowns["browsers"].(map[string]any)
	if browsersDoc["more"] != true {
		t.Fatalf("browsers %+v", browsersDoc)
	}
	if _, ok := doc["refs"]; ok {
		t.Fatal("refs key")
	}
}

func TestStatsAllPathHitsPageUntilMoreClears(t *testing.T) {
	var hits, refs int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		switch r.URL.Path {
		case "/api/v0/stats/total":
			ioWrite(w, `{"total":3,"total_events":0,"total_utc":3}`)
		case "/api/v0/stats/hits":
			hits++
			if q.Get("path_by_name") != "true" || q.Get("include_paths") != "/posts/hello" || q.Get("limit") != "100" {
				t.Errorf("hits query %s", r.URL.RawQuery)
			}
			switch q.Get("exclude_paths") {
			case "":
				ioWrite(w, `{"hits":[{"count":2,"path_id":42,"path":"/posts/hello","title":"Hello"}],"more":true}`)
			case "42":
				ioWrite(w, `{"hits":[{"count":1,"path_id":43,"path":"/posts/hello/2"}],"more":false}`)
			default:
				t.Errorf("exclude_paths %q", q.Get("exclude_paths"))
				http.NotFound(w, r)
			}
		case "/api/v0/stats/hits/42":
			refs++
			ioWrite(w, `{"refs":[{"name":"Google","count":3}],"more":false}`)
		default:
			t.Errorf("unexpected %s %s", r.URL.Path, r.URL.RawQuery)
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	args := []string{"--url", srv.URL, "stats", "blog", "--all", "--path", "/posts/hello"}
	code, out, errOut := run(t, []string{"GOATCOUNTER_TOKEN=tok"}, args...)
	if code != 0 {
		t.Fatal(errOut)
	}
	if hits != 2 || refs != 1 {
		t.Fatalf("hits=%d refs=%d", hits, refs)
	}
	if !strings.Contains(out, "/posts/hello  Hello") || !strings.Contains(out, "/posts/hello/2") || strings.Contains(out, "raise --top") {
		t.Fatalf("text:\n%s", out)
	}

	code, out, errOut = run(t, []string{"GOATCOUNTER_TOKEN=tok"}, append([]string{"--json"}, args...)...)
	if code != 0 {
		t.Fatal(errOut)
	}
	var doc map[string]any
	if err := json.Unmarshal([]byte(out), &doc); err != nil {
		t.Fatal(err)
	}
	pages, _ := doc["pages"].([]any)
	if len(pages) != 2 || doc["more_pages"] != false {
		t.Fatalf("pages %+v more_pages %+v", pages, doc["more_pages"])
	}
}

func TestStatsAll414StopsWithActionableError(t *testing.T) {
	const token = "gc-secret-414-token"
	for _, body := range []struct {
		name        string
		contentType string
		reply       string
	}{
		{"html", "text/html", `<html><body>PROXY_MARKER request line too long ` + token + `</body></html>`},
		{"json", "application/json", `{"error":"PROXY_MARKER ` + token + `"}`},
	} {
		for _, asJSON := range []bool{false, true} {
			name := body.name + "/text"
			if asJSON {
				name = body.name + "/json"
			}
			t.Run(name, func(t *testing.T) {
				var hits, total, refs int
				srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					q := r.URL.Query()
					switch r.URL.Path {
					case "/api/v0/stats/total":
						total++
						ioWrite(w, `{"total":4,"total_events":0,"total_utc":4}`)
					case "/api/v0/stats/hits":
						hits++
						switch q.Get("exclude_paths") {
						case "":
							ioWrite(w, `{"hits":[{"count":4,"path_id":1,"path":"/a"},{"count":3,"path_id":2,"path":"/b"}],"more":true}`)
						case "1,2":
							ioWrite(w, `{"hits":[{"count":2,"path_id":3,"path":"/c"},{"count":1,"path_id":4,"path":"/d"}],"more":true}`)
						case "1,2,3,4":
							w.Header().Set("Content-Type", body.contentType)
							w.WriteHeader(http.StatusRequestURITooLong)
							io.WriteString(w, body.reply)
						default:
							t.Errorf("exclude_paths %q", q.Get("exclude_paths"))
							http.NotFound(w, r)
						}
					default:
						refs++
						t.Errorf("unexpected %s after 414", r.URL.Path)
						http.NotFound(w, r)
					}
				}))
				defer srv.Close()

				args := []string{"--url", srv.URL, "stats", "blog", "--all"}
				if asJSON {
					args = append([]string{"--json"}, args...)
				}
				code, out, errOut := run(t, []string{"GOATCOUNTER_TOKEN=" + token}, args...)
				if code != exitAPI {
					t.Fatalf("code=%d err=%s", code, errOut)
				}
				if strings.TrimSpace(out) != "" {
					t.Fatalf("stdout not empty: %q", out)
				}
				for _, want := range []string{"HTTP 414", "exclude_paths", "request-line", "--top", "narrower date range"} {
					if !strings.Contains(errOut, want) {
						t.Errorf("error missing %q: %s", want, errOut)
					}
				}
				for _, unwanted := range []string{"PROXY_MARKER", "<html", "<body", token} {
					if strings.Contains(errOut, unwanted) {
						t.Errorf("error leaked %q: %s", unwanted, errOut)
					}
				}
				if hits != 3 || total != 1 || refs != 0 {
					t.Fatalf("hits=%d total=%d refs=%d", hits, total, refs)
				}
				if asJSON {
					var doc map[string]any
					if err := json.Unmarshal([]byte(errOut), &doc); err != nil {
						t.Fatalf("json stderr: %v\n%s", err, errOut)
					}
					if doc["exit_code"] != float64(exitAPI) || !strings.Contains(doc["error"].(string), "exclude_paths") {
						t.Fatalf("doc %+v", doc)
					}
				}
			})
		}
	}
}

func TestStatsAllRateLimit(t *testing.T) {
	var mu sync.Mutex
	var inflight, maxInflight, hits, toprefs int
	var retried bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		inflight++
		if inflight > maxInflight {
			maxInflight = inflight
		}
		mu.Unlock()
		defer func() {
			mu.Lock()
			inflight--
			mu.Unlock()
		}()
		q := r.URL.Query()
		switch r.URL.Path {
		case "/api/v0/stats/total":
			ioWrite(w, `{"total":1,"total_events":0,"total_utc":1}`)
		case "/api/v0/stats/hits":
			hits++
			if q.Get("exclude_paths") == "1" && !retried {
				retried = true
				w.Header().Set("X-Rate-Limit-Reset", "0")
				w.WriteHeader(http.StatusTooManyRequests)
				ioWrite(w, `{"error":"rate"}`)
				return
			}
			if q.Get("exclude_paths") == "" {
				ioWrite(w, `{"hits":[{"count":1,"path_id":1,"path":"/a"}],"more":true}`)
				return
			}
			if q.Get("exclude_paths") != "1" {
				t.Errorf("exclude %q", q.Get("exclude_paths"))
			}
			ioWrite(w, `{"hits":[{"count":1,"path_id":2,"path":"/b"}],"more":false}`)
		case "/api/v0/stats/toprefs":
			toprefs++
			ioWrite(w, `{"stats":[],"more":false}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	code, out, errOut := run(t, []string{"GOATCOUNTER_TOKEN=tok"}, "--url", srv.URL, "stats", "blog", "--all")
	if code != 0 {
		t.Fatal(errOut)
	}
	if !strings.Contains(out, "/a") || !strings.Contains(out, "/b") || strings.Contains(out, "raise --top") {
		t.Fatalf("out:\n%s", out)
	}
	if hits != 3 || toprefs != 1 || maxInflight != 1 {
		t.Fatalf("hits=%d toprefs=%d inflight=%d", hits, toprefs, maxInflight)
	}

	hits, toprefs = 0, 0
	blocked := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		switch r.URL.Path {
		case "/api/v0/stats/total":
			ioWrite(w, `{"total":1,"total_events":0,"total_utc":1}`)
		case "/api/v0/stats/hits":
			hits++
			if q.Get("exclude_paths") == "" {
				ioWrite(w, `{"hits":[{"count":1,"path_id":1,"path":"/a"}],"more":true}`)
				return
			}
			w.Header().Set("X-Rate-Limit-Reset", "45")
			w.WriteHeader(http.StatusTooManyRequests)
		case "/api/v0/stats/toprefs":
			toprefs++
			t.Error("toprefs started after a rate-limit failure")
		default:
			t.Errorf("unexpected %s", r.URL.Path)
		}
	}))
	defer blocked.Close()

	code, out, errOut = run(t, []string{"GOATCOUNTER_TOKEN=tok"}, "--json", "--url", blocked.URL, "stats", "blog", "--all")
	if code != exitAPI || !strings.Contains(errOut, "45") || strings.TrimSpace(out) != "" {
		t.Fatalf("code=%d out=%q err=%s", code, out, errOut)
	}
	if hits != 2 || toprefs != 0 {
		t.Fatalf("hits=%d toprefs=%d", hits, toprefs)
	}
}
