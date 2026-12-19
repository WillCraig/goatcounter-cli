package cli

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
)

func TestPathsPagingTextAndJSON(t *testing.T) {
	var queries []url.Values
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/api/v0/paths" {
			t.Errorf("%s %s", r.Method, r.URL.Path)
		}
		if r.Header.Get("Authorization") != "Bearer tok" {
			t.Errorf("auth %q", r.Header.Get("Authorization"))
		}
		queries = append(queries, r.URL.Query())
		if len(queries) == 1 {
			ioWrite(w, `{"paths":[{"id":10,"path":"/a","title":"Alpha","event":false},{"id":11,"path":"/b","title":"","event":true}],"more":true}`)
			return
		}
		ioWrite(w, `{"paths":[{"id":12,"path":"/c","title":"Gamma","event":false}],"more":false}`)
	}))
	defer srv.Close()

	code, out, errOut := run(t, []string{"GOATCOUNTER_TOKEN=tok"}, "--url", srv.URL, "paths", "blog")
	if code != 0 {
		t.Fatal(errOut)
	}
	wantText := "10  /a  Alpha\n11  /b  (event)\n12  /c  Gamma\n"
	if out != wantText {
		t.Fatalf("text:\n%q\nwant:\n%q", out, wantText)
	}
	if len(queries) != 2 {
		t.Fatalf("requests %d", len(queries))
	}
	if queries[0].Get("limit") != "200" || queries[0].Has("after") {
		t.Fatalf("first query %s", queries[0].Encode())
	}
	if queries[1].Get("limit") != "200" || queries[1].Get("after") != "11" {
		t.Fatalf("second query %s", queries[1].Encode())
	}

	queries = nil
	code, out, errOut = run(t, []string{"GOATCOUNTER_TOKEN=tok"}, "--json", "--url", srv.URL, "paths", "blog")
	if code != 0 {
		t.Fatal(errOut)
	}
	if len(queries) != 2 {
		t.Fatalf("json requests %d", len(queries))
	}
	var doc struct {
		Paths []map[string]any `json:"paths"`
		More  bool             `json:"more"`
	}
	if err := json.Unmarshal([]byte(out), &doc); err != nil {
		t.Fatal(out)
	}
	if doc.More || len(doc.Paths) != 3 {
		t.Fatalf("doc %+v", doc)
	}
	want := []map[string]any{
		{"id": float64(10), "path": "/a", "title": "Alpha", "event": false},
		{"id": float64(11), "path": "/b", "title": "", "event": true},
		{"id": float64(12), "path": "/c", "title": "Gamma", "event": false},
	}
	for i := range want {
		if len(doc.Paths[i]) != 4 {
			t.Fatalf("path %d keys %v", i, doc.Paths[i])
		}
		for k, v := range want[i] {
			if doc.Paths[i][k] != v {
				t.Fatalf("path %d %s = %#v, want %#v", i, k, doc.Paths[i][k], v)
			}
		}
	}
}

func TestPathsEmpty(t *testing.T) {
	var calls int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if q := r.URL.Query(); q.Get("limit") != "200" || q.Has("after") {
			t.Errorf("query %s", q.Encode())
		}
		ioWrite(w, `{"paths":[],"more":false}`)
	}))
	defer srv.Close()

	code, out, errOut := run(t, []string{"GOATCOUNTER_TOKEN=tok"}, "--url", srv.URL, "paths", "blog")
	if code != 0 || out != "no paths\n" {
		t.Fatalf("code=%d out=%q err=%s", code, out, errOut)
	}
	code, out, errOut = run(t, []string{"GOATCOUNTER_TOKEN=tok"}, "--json", "--url", srv.URL, "paths", "blog")
	if code != 0 {
		t.Fatal(errOut)
	}
	if !strings.Contains(out, `"paths": []`) || !strings.Contains(out, `"more": false`) {
		t.Fatalf("json:\n%s", out)
	}
	var doc map[string]any
	if err := json.Unmarshal([]byte(out), &doc); err != nil {
		t.Fatal(out)
	}
	paths, ok := doc["paths"].([]any)
	if !ok || len(paths) != 0 || doc["more"] != false {
		t.Fatalf("doc %#v", doc)
	}
	if calls != 2 {
		t.Fatalf("calls %d", calls)
	}
}

func TestPathsInitialAfter(t *testing.T) {
	var queries []url.Values
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		queries = append(queries, r.URL.Query())
		ioWrite(w, `{"paths":[{"id":51,"path":"/after","title":"After","event":false}],"more":false}`)
	}))
	defer srv.Close()

	code, out, errOut := run(t, []string{"GOATCOUNTER_TOKEN=tok"}, "--json", "--url", srv.URL, "paths", "blog", "--after", "50")
	if code != 0 {
		t.Fatal(errOut)
	}
	if len(queries) != 1 || queries[0].Get("limit") != "200" || queries[0].Get("after") != "50" {
		t.Fatalf("queries %v", queries)
	}
	if !strings.Contains(out, `"id": 51`) || !strings.Contains(out, `"path": "/after"`) {
		t.Fatalf("out:\n%s", out)
	}
}

func TestPathsMaxPages(t *testing.T) {
	var queries []url.Values
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		queries = append(queries, r.URL.Query())
		id := 1000 + len(queries) - 1
		ioWrite(w, `{"paths":[{"id":`+strconv.Itoa(id)+`,"path":"/p","title":"","event":false}],"more":true}`)
	}))
	defer srv.Close()

	code, out, errOut := run(t, []string{"GOATCOUNTER_TOKEN=tok"}, "--json", "--url", srv.URL, "paths", "blog")
	if code != 0 {
		t.Fatal(errOut)
	}
	if len(queries) != statsMaxPages || len(queries) != 100 {
		t.Fatalf("requests %d, want 100", len(queries))
	}
	for i, q := range queries {
		if q.Get("limit") != "200" {
			t.Fatalf("request %d limit %q", i, q.Get("limit"))
		}
		if i == 0 {
			if q.Has("after") {
				t.Fatalf("first request had after: %s", q.Encode())
			}
			continue
		}
		wantAfter := strconv.Itoa(1000 + i - 1)
		if q.Get("after") != wantAfter {
			t.Fatalf("request %d after %q, want %q", i, q.Get("after"), wantAfter)
		}
	}
	var doc struct {
		Paths []apiPath `json:"paths"`
		More  bool      `json:"more"`
	}
	if err := json.Unmarshal([]byte(out), &doc); err != nil {
		t.Fatal(out)
	}
	if !doc.More || len(doc.Paths) != 100 || doc.Paths[0].ID != 1000 || doc.Paths[99].ID != 1099 {
		t.Fatalf("more=%v len=%d first=%d last=%d", doc.More, len(doc.Paths), doc.Paths[0].ID, doc.Paths[len(doc.Paths)-1].ID)
	}
}

type apiPath struct {
	ID    int64  `json:"id"`
	Path  string `json:"path"`
	Title string `json:"title"`
	Event bool   `json:"event"`
}

func TestPathsEmptyMorePageStops(t *testing.T) {
	t.Run("after a row", func(t *testing.T) {
		var calls int
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			calls++
			if calls == 1 {
				ioWrite(w, `{"paths":[{"id":5,"path":"/x","title":"","event":false}],"more":true}`)
				return
			}
			if r.URL.Query().Get("after") != "5" {
				t.Errorf("second call after %q", r.URL.Query().Get("after"))
			}
			ioWrite(w, `{"paths":[],"more":true}`)
		}))
		defer srv.Close()

		code, out, errOut := run(t, []string{"GOATCOUNTER_TOKEN=tok"}, "--json", "--url", srv.URL, "paths", "blog")
		if code != 0 {
			t.Fatal(errOut)
		}
		if calls != 2 {
			t.Fatalf("calls %d, want 2", calls)
		}
		var doc struct {
			Paths []apiPath `json:"paths"`
			More  bool      `json:"more"`
		}
		if err := json.Unmarshal([]byte(out), &doc); err != nil {
			t.Fatal(out)
		}
		if doc.More || len(doc.Paths) != 1 || doc.Paths[0].ID != 5 {
			t.Fatalf("doc %+v", doc)
		}
	})

	t.Run("initial empty page", func(t *testing.T) {
		var calls int
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			calls++
			ioWrite(w, `{"paths":[],"more":true}`)
		}))
		defer srv.Close()

		code, out, errOut := run(t, []string{"GOATCOUNTER_TOKEN=tok"}, "--json", "--url", srv.URL, "paths", "blog")
		if code != 0 {
			t.Fatal(errOut)
		}
		if calls != 1 {
			t.Fatalf("calls %d, want 1", calls)
		}
		if !strings.Contains(out, `"paths": []`) || !strings.Contains(out, `"more": false`) {
			t.Fatalf("json:\n%s", out)
		}
	})
}

func TestPathsRateLimitAuthAndRedaction(t *testing.T) {
	const token = "paths-secret-token"
	var calls int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.URL.Path != "/api/v0/paths" || r.Method != http.MethodGet {
			t.Errorf("%s %s", r.Method, r.URL.Path)
		}
		if calls == 1 {
			w.Header().Set("X-Rate-Limit-Reset", "0")
			w.WriteHeader(http.StatusTooManyRequests)
			ioWrite(w, `{"error":"slow down"}`)
			return
		}
		ioWrite(w, `{"paths":[{"id":1,"path":"/ok","title":"","event":false}],"more":false}`)
	}))
	defer srv.Close()

	code, out, errOut := run(t, []string{"GOATCOUNTER_TOKEN=" + token}, "--url", srv.URL, "paths", "blog")
	if code != 0 {
		t.Fatal(errOut)
	}
	if calls != 2 || out != "1  /ok\n" {
		t.Fatalf("calls=%d out=%q", calls, out)
	}

	for _, status := range []int{http.StatusUnauthorized, http.StatusForbidden} {
		var authCalls int
		authSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			authCalls++
			w.WriteHeader(status)
			ioWrite(w, `{"error":"denied"}`)
		}))
		code, out, errOut := run(t, []string{"GOATCOUNTER_TOKEN=tok"}, "--url", authSrv.URL, "paths", "blog")
		authSrv.Close()
		if code != exitAuth || out != "" || authCalls != 1 {
			t.Fatalf("status %d: code=%d out=%q calls=%d err=%s", status, code, out, authCalls, errOut)
		}
	}

	var leakCalls int
	leakSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		leakCalls++
		if r.URL.Path != "/api/v0/paths" {
			t.Errorf("path %s", r.URL.Path)
		}
		w.WriteHeader(http.StatusInternalServerError)
		ioWrite(w, `{"error":"failed with `+token+`"}`)
	}))
	defer leakSrv.Close()
	code, out, errOut = run(t, []string{"GOATCOUNTER_TOKEN=" + token}, "--url", leakSrv.URL, "paths", "blog")
	if code != exitAPI || out != "" || leakCalls != 1 {
		t.Fatalf("leak code=%d out=%q calls=%d err=%s", code, out, leakCalls, errOut)
	}
	if strings.Contains(errOut, token) || !strings.Contains(errOut, "[redacted]") {
		t.Fatalf("token not redacted: %s", errOut)
	}

	var missingCalls int
	missingSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		missingCalls++
		ioWrite(w, `{"paths":[],"more":false}`)
	}))
	defer missingSrv.Close()
	home := t.TempDir()
	code, out, errOut = run(t, []string{"HOME=" + home, "APPDATA=" + home}, "--url", missingSrv.URL, "paths", "blog")
	if code != exitAuth || out != "" || missingCalls != 0 || !strings.Contains(errOut, "no API token") {
		t.Fatalf("missing token code=%d out=%q calls=%d err=%s", code, out, missingCalls, errOut)
	}
}

func TestPathsUsageNoRequest(t *testing.T) {
	var requests int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		http.NotFound(w, r)
	}))
	defer srv.Close()

	prefix := []string{"--url", srv.URL}
	cases := []struct {
		args []string
		want string
	}{
		{[]string{"paths"}, "usage: gcli paths"},
		{[]string{"paths", "blog", "extra"}, "usage: gcli paths"},
		{[]string{"paths", "Bad"}, "lowercase hostname"},
		{[]string{"paths", "blog", "--after", "0"}, "--after must be a positive integer"},
		{[]string{"paths", "blog", "--after", "-1"}, "--after must be a positive integer"},
		{[]string{"paths", "blog", "--after", "abc"}, "--after must be a positive integer"},
		{[]string{"paths", "blog", "--after", "1.5"}, "--after must be a positive integer"},
		{[]string{"paths", "blog", "--top", "5"}, "paths accepts --json, --url, and --after"},
		{[]string{"paths", "blog", "--all"}, "paths accepts --json, --url, and --after"},
		{[]string{"paths", "blog", "--previous"}, "paths accepts --json, --url, and --after"},
		{[]string{"paths", "blog", "--with", "browsers"}, "paths accepts --json, --url, and --after"},
		{[]string{"sites", "--after", "5"}, "sites accepts only"},
		{[]string{"whoami", "--after", "5"}, "whoami accepts only"},
		{[]string{"site", "create", "blog", "--after", "5"}, "site create accepts"},
		{[]string{"site", "get", "2", "--after", "5"}, "site get accepts only"},
		{[]string{"site", "update", "2", "--link-domain", "https://example.com", "--after", "5"}, "site update accepts"},
		{[]string{"snippet", "blog", "--after", "5"}, "snippet accepts only"},
		{[]string{"stats", "blog", "--after", "5"}, "stats accepts"},
		{[]string{"export", "blog", "--after", "5"}, "export accepts"},
	}
	for _, tc := range cases {
		requests = 0
		args := append(append([]string{}, prefix...), tc.args...)
		code, out, errOut := run(t, []string{"GOATCOUNTER_TOKEN=tok"}, args...)
		if code != exitUsage || out != "" || !strings.Contains(errOut, tc.want) {
			t.Fatalf("%v: code=%d out=%q err=%s", tc.args, code, out, errOut)
		}
		if requests != 0 {
			t.Fatalf("%v: made %d requests", tc.args, requests)
		}
	}
}

func TestPathsTextStripsControlBytes(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ioWrite(w, `{"paths":[{"id":1,"path":"/x\u001b[2J","title":"Hello \u001b]0;PWNED\u0007","event":true}],"more":false}`)
	}))
	defer srv.Close()

	code, out, errOut := run(t, []string{"GOATCOUNTER_TOKEN=tok"}, "--url", srv.URL, "paths", "blog")
	if code != 0 {
		t.Fatal(errOut)
	}
	checkNoControlBytes(t, out)
	if want := "1  /x[2J  Hello ]0;PWNED  (event)\n"; out != want {
		t.Fatalf("out %q, want %q", out, want)
	}
	code, out, errOut = run(t, []string{"GOATCOUNTER_TOKEN=tok"}, "--json", "--url", srv.URL, "paths", "blog")
	if code != 0 {
		t.Fatal(errOut)
	}
	var doc struct {
		Paths []apiPath `json:"paths"`
	}
	if err := json.Unmarshal([]byte(out), &doc); err != nil {
		t.Fatal(out)
	}
	if len(doc.Paths) != 1 || doc.Paths[0].Path != "/x\x1b[2J" || doc.Paths[0].Title != "Hello \x1b]0;PWNED\x07" {
		t.Fatalf("json was modified: %q", out)
	}
}
