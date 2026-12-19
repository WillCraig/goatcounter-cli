package cli

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"testing"
)

type seenRequest struct {
	method string
	path   string
	query  url.Values
}

func TestStatsPreviousWindowAndRequests(t *testing.T) {
	var reqs []seenRequest
	totalCalls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reqs = append(reqs, seenRequest{method: r.Method, path: r.URL.Path, query: r.URL.Query()})
		switch r.URL.Path {
		case "/api/v0/stats/total":
			totalCalls++
			if totalCalls == 1 {
				ioWrite(w, `{"total":12,"total_events":2,"total_utc":11,"stats":[{"day":"2026-11-08","daily":12}]}`)
			} else {
				ioWrite(w, `{"total":7,"total_events":1,"total_utc":6,"stats":[{"day":"2026-11-01","daily":7}]}`)
			}
		case "/api/v0/stats/hits":
			ioWrite(w, `{"hits":[{"count":12,"path_id":1,"path":"/","title":"Home"}],"more":false}`)
		case "/api/v0/stats/toprefs":
			ioWrite(w, `{"stats":[{"name":"Google","count":4,"ref_scheme":"g"}],"more":false}`)
		case "/api/v0/stats/browsers":
			ioWrite(w, `{"stats":[{"id":"Firefox","name":"Firefox","count":4}],"more":false}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	env := []string{"GOATCOUNTER_TOKEN=tok"}
	base := []string{"--url", srv.URL, "stats", "blog", "--from", "2026-11-08", "--to", "2026-11-14", "--top", "3", "--with", "browsers"}
	code, out, errOut := run(t, env, append([]string{"--previous"}, base...)...)
	if code != 0 {
		t.Fatalf("code=%d err=%s", code, errOut)
	}
	_ = out

	wantPaths := []string{
		"/api/v0/stats/total",
		"/api/v0/stats/total",
		"/api/v0/stats/hits",
		"/api/v0/stats/toprefs",
		"/api/v0/stats/browsers",
	}
	if len(reqs) != len(wantPaths) {
		t.Fatalf("requests %+v", reqs)
	}
	for i, want := range wantPaths {
		if reqs[i].method != http.MethodGet || reqs[i].path != want {
			t.Fatalf("request %d = %+v, want GET %s", i, reqs[i], want)
		}
	}
	q := func(i int) url.Values {
		return reqs[i].query
	}
	cur := q(0)
	if cur.Get("start") != "2026-11-08T00:00:00Z" || cur.Get("end") != "2026-11-14T23:59:59Z" {
		t.Fatalf("current total query %s", cur.Encode())
	}
	if cur.Get("path_by_name") != "" || cur.Get("include_paths") != "" {
		t.Fatalf("current total had path query: %s", cur.Encode())
	}
	prev := q(1)
	if prev.Get("start") != "2026-11-01T00:00:00Z" || prev.Get("end") != "2026-11-07T23:59:59Z" {
		t.Fatalf("previous total query %s", prev.Encode())
	}
	if prev.Get("path_by_name") != "" || prev.Get("include_paths") != "" {
		t.Fatalf("previous total had path query: %s", prev.Encode())
	}
	for _, i := range []int{2, 3, 4} {
		got := q(i)
		if got.Get("start") != "2026-11-08T00:00:00Z" || got.Get("end") != "2026-11-14T23:59:59Z" {
			t.Fatalf("current call %d query %s", i, got.Encode())
		}
	}

	// Without --previous the request sequence is unchanged (no second total).
	reqs = nil
	totalCalls = 0
	code, out, errOut = run(t, env, base...)
	if code != 0 {
		t.Fatalf("no-previous code=%d err=%s", code, errOut)
	}
	if len(reqs) != 4 {
		t.Fatalf("without --previous requests %+v", reqs)
	}
	for i, want := range []string{"/api/v0/stats/total", "/api/v0/stats/hits", "/api/v0/stats/toprefs", "/api/v0/stats/browsers"} {
		if reqs[i].path != want {
			t.Fatalf("without --previous request %d = %s, want %s", i, reqs[i].path, want)
		}
	}
	if strings.Contains(out, "previous") {
		t.Fatalf("text mentioned previous without flag:\n%s", out)
	}
}

func TestStatsPreviousJSONAdditive(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v0/stats/total":
			if r.URL.Query().Get("start") == "2026-11-01T00:00:00Z" {
				ioWrite(w, `{"total":7,"total_events":1,"total_utc":6,"stats":[{"day":"2026-11-01","daily":7}]}`)
				return
			}
			ioWrite(w, `{"total":12,"total_events":2,"total_utc":11,"stats":[{"day":"2026-11-08","daily":12}]}`)
		case "/api/v0/stats/hits":
			ioWrite(w, `{"hits":[{"count":12,"path_id":1,"path":"/","title":"Home"}],"total":12,"more":false}`)
		case "/api/v0/stats/toprefs":
			ioWrite(w, `{"stats":[{"name":"Google","count":4,"ref_scheme":"g"}],"more":false}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	args := []string{"--json", "--url", srv.URL, "stats", "blog", "--from", "2026-11-08", "--to", "2026-11-14"}
	code, withoutOut, errOut := run(t, []string{"GOATCOUNTER_TOKEN=tok"}, args...)
	if code != 0 {
		t.Fatal(errOut)
	}
	var without map[string]any
	if err := json.Unmarshal([]byte(withoutOut), &without); err != nil {
		t.Fatal(withoutOut)
	}
	if _, ok := without["previous"]; ok {
		t.Fatalf("previous present without flag:\n%s", withoutOut)
	}

	code, withOut, errOut := run(t, []string{"GOATCOUNTER_TOKEN=tok"}, append([]string{"--previous"}, args...)...)
	if code != 0 {
		t.Fatal(errOut)
	}
	var with map[string]any
	if err := json.Unmarshal([]byte(withOut), &with); err != nil {
		t.Fatal(withOut)
	}
	prev, ok := with["previous"].(map[string]any)
	if !ok {
		t.Fatalf("previous missing:\n%s", withOut)
	}
	wantPrev := map[string]any{
		"from":         "2026-11-01T00:00:00Z",
		"to":           "2026-11-07T23:59:59Z",
		"total":        float64(7),
		"total_events": float64(1),
		"total_utc":    float64(6),
	}
	if !reflect.DeepEqual(prev, wantPrev) {
		t.Fatalf("previous = %#v, want %#v", prev, wantPrev)
	}
	delete(with, "previous")
	if !reflect.DeepEqual(with, without) {
		t.Fatalf("existing keys changed:\nwith=%#v\nwithout=%#v", with, without)
	}
}

func TestStatsPreviousPathApplied(t *testing.T) {
	const path = "/posts/hello"
	var reqs []seenRequest
	totalCalls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reqs = append(reqs, seenRequest{method: r.Method, path: r.URL.Path, query: r.URL.Query()})
		switch r.URL.Path {
		case "/api/v0/stats/total":
			totalCalls++
			q := r.URL.Query()
			if q.Get("path_by_name") != "true" || q.Get("include_paths") != path {
				t.Errorf("total %d missing path query: %s", totalCalls, r.URL.RawQuery)
			}
			if totalCalls == 1 {
				if q.Get("start") != "2026-11-08T00:00:00Z" || q.Get("end") != "2026-11-14T23:59:59Z" {
					t.Errorf("current total query %s", r.URL.RawQuery)
				}
				ioWrite(w, `{"total":2,"total_events":0,"total_utc":2}`)
			} else {
				if q.Get("start") != "2026-11-01T00:00:00Z" || q.Get("end") != "2026-11-07T23:59:59Z" {
					t.Errorf("previous total query %s", r.URL.RawQuery)
				}
				ioWrite(w, `{"total":5,"total_events":1,"total_utc":4}`)
			}
		case "/api/v0/stats/hits":
			q := r.URL.Query()
			if q.Get("path_by_name") != "true" || q.Get("include_paths") != path || q.Get("start") != "2026-11-08T00:00:00Z" {
				t.Errorf("hits query %s", r.URL.RawQuery)
			}
			ioWrite(w, `{"hits":[{"count":2,"path_id":42,"path":"/posts/hello","title":"Hello"}],"more":false}`)
		case "/api/v0/stats/hits/42":
			q := r.URL.Query()
			if q.Get("start") != "2026-11-08T00:00:00Z" || q.Get("end") != "2026-11-14T23:59:59Z" {
				t.Errorf("path refs query %s", r.URL.RawQuery)
			}
			ioWrite(w, `{"refs":[{"name":"News","count":2,"ref_scheme":"o"}],"more":false}`)
		case "/api/v0/stats/toprefs":
			t.Errorf("site-wide toprefs was requested")
			http.NotFound(w, r)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	code, out, errOut := run(t, []string{"GOATCOUNTER_TOKEN=tok"}, "--json", "--url", srv.URL, "stats", "blog", "--from", "2026-11-08", "--to", "2026-11-14", "--top", "4", "--path", path, "--previous")
	if code != 0 {
		t.Fatal(errOut)
	}
	want := []string{"/api/v0/stats/total", "/api/v0/stats/total", "/api/v0/stats/hits", "/api/v0/stats/hits/42"}
	if len(reqs) != len(want) {
		t.Fatalf("requests %+v", reqs)
	}
	for i, p := range want {
		if reqs[i].path != p {
			t.Fatalf("request %d = %s, want %s", i, reqs[i].path, p)
		}
	}
	var doc map[string]any
	if err := json.Unmarshal([]byte(out), &doc); err != nil {
		t.Fatal(out)
	}
	prev, _ := doc["previous"].(map[string]any)
	if prev["total"] != float64(5) || prev["total_events"] != float64(1) || prev["total_utc"] != float64(4) {
		t.Fatalf("previous %#v", prev)
	}
}

func TestStatsPreviousTextOutput(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v0/stats/total":
			if r.URL.Query().Get("start") == "2026-11-01T00:00:00Z" {
				ioWrite(w, `{"total":7,"total_events":1,"total_utc":6}`)
				return
			}
			ioWrite(w, `{"total":12,"total_events":2,"total_utc":11,"stats":[{"day":"2026-11-08","daily":12}]}`)
		case "/api/v0/stats/hits":
			ioWrite(w, `{"hits":[{"count":12,"path_id":1,"path":"/","title":"Home"}],"more":false}`)
		case "/api/v0/stats/toprefs":
			ioWrite(w, `{"stats":[{"name":"Google","count":4,"ref_scheme":"g"}],"more":false}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	args := []string{"--url", srv.URL, "stats", "blog", "--from", "2026-11-08", "--to", "2026-11-14"}
	code, withoutOut, errOut := run(t, []string{"GOATCOUNTER_TOKEN=tok"}, args...)
	if code != 0 {
		t.Fatal(errOut)
	}
	code, withOut, errOut := run(t, []string{"GOATCOUNTER_TOKEN=tok"}, append([]string{"--previous"}, args...)...)
	if code != 0 {
		t.Fatal(errOut)
	}
	curBlock := "visitors: 12\nevents: 2\nutc visitors: 11\n"
	prevBlock := "previous 2026-11-01T00:00:00Z .. 2026-11-07T23:59:59Z\nprevious visitors: 7\nprevious events: 1\nprevious utc visitors: 6\n"
	if !strings.Contains(withOut, curBlock+prevBlock) {
		t.Fatalf("text missing current+previous totals:\n%s", withOut)
	}
	if !strings.Contains(withOut, "2026-11-08  12\n") {
		t.Fatalf("text missing current day:\n%s", withOut)
	}
	if strings.Contains(withOut, "2026-11-01  7") {
		t.Fatalf("text synthesized previous days:\n%s", withOut)
	}
	wantWith := strings.Replace(withoutOut, curBlock, curBlock+prevBlock, 1)
	if withOut != wantWith {
		t.Fatalf("current-window text changed:\nwith:\n%s\nwithout:\n%s", withOut, withoutOut)
	}
}

func TestStatsPreviousUsageAndNoRequest(t *testing.T) {
	var requests int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		http.NotFound(w, r)
	}))
	defer srv.Close()

	cases := []struct {
		args []string
		want string
	}{
		{[]string{"stats", "blog", "--previous"}, "--from"},
		{[]string{"stats", "blog", "--from", "2026-11-08", "--previous"}, "--to"},
		{[]string{"stats", "blog", "--to", "2026-11-14", "--previous"}, "--from"},
		{[]string{"--url", srv.URL, "sites", "--previous"}, "sites accepts only"},
		{[]string{"--url", srv.URL, "whoami", "--previous"}, "whoami accepts only"},
		{[]string{"--url", srv.URL, "site", "create", "blog", "--previous"}, "site create accepts"},
		{[]string{"snippet", "blog", "--previous"}, "snippet accepts only"},
		{[]string{"--url", srv.URL, "export", "blog", "--previous"}, "export accepts"},
	}
	for _, tc := range cases {
		requests = 0
		code, out, errOut := run(t, []string{"GOATCOUNTER_TOKEN=tok"}, tc.args...)
		if code != exitUsage || out != "" || !strings.Contains(errOut, tc.want) {
			t.Fatalf("%v: code=%d out=%q err=%s", tc.args, code, out, errOut)
		}
		if requests != 0 {
			t.Fatalf("%v: made %d requests", tc.args, requests)
		}
	}

	// JSON mode reports the same usage error.
	code, out, errOut := run(t, []string{"GOATCOUNTER_TOKEN=tok"}, "--json", "stats", "blog", "--previous")
	if code != exitUsage || out != "" {
		t.Fatalf("json code=%d out=%q err=%s", code, out, errOut)
	}
	var doc map[string]any
	if err := json.Unmarshal([]byte(errOut), &doc); err != nil {
		t.Fatal(errOut)
	}
	if doc["exit_code"] != float64(exitUsage) {
		t.Fatalf("doc %+v", doc)
	}
}

func TestStatsPreviousRangeMath(t *testing.T) {
	cases := []struct {
		from, to string
		wantFrom string
		wantTo   string
	}{
		{"2026-11-08", "2026-11-14", "2026-11-01T00:00:00Z", "2026-11-07T23:59:59Z"},
		{"2026-11-08", "2026-11-08", "2026-11-07T00:00:00Z", "2026-11-07T23:59:59Z"},
		{"2026-03-01", "2026-03-07", "2026-02-22T00:00:00Z", "2026-02-28T23:59:59Z"},
		{"2024-03-01", "2024-03-03", "2024-02-27T00:00:00Z", "2024-02-29T23:59:59Z"},
		{"2026-01-01", "2026-01-03", "2025-12-29T00:00:00Z", "2025-12-31T23:59:59Z"},
		{"2027-01-01", "2027-01-01", "2026-12-31T00:00:00Z", "2026-12-31T23:59:59Z"},
	}
	for _, tc := range cases {
		gotFrom, gotTo, err := previousRange(tc.from, tc.to)
		if err != nil {
			t.Fatalf("%s..%s: %v", tc.from, tc.to, err)
		}
		if gotFrom != tc.wantFrom || gotTo != tc.wantTo {
			t.Fatalf("%s..%s: got %s..%s want %s..%s", tc.from, tc.to, gotFrom, gotTo, tc.wantFrom, tc.wantTo)
		}
	}
}

func TestStatsPreviousFailureWritesNothing(t *testing.T) {
	var calls int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.URL.Path == "/api/v0/stats/total" && r.URL.Query().Get("start") == "2026-11-01T00:00:00Z" {
			http.Error(w, `{"error":"unavailable"}`, http.StatusInternalServerError)
			return
		}
		switch r.URL.Path {
		case "/api/v0/stats/total":
			ioWrite(w, `{"total":12,"total_events":2,"total_utc":11}`)
		case "/api/v0/stats/hits":
			ioWrite(w, `{"hits":[],"more":false}`)
		case "/api/v0/stats/toprefs":
			ioWrite(w, `{"stats":[],"more":false}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	code, out, errOut := run(t, []string{"GOATCOUNTER_TOKEN=tok"}, "--url", srv.URL, "stats", "blog", "--from", "2026-11-08", "--to", "2026-11-14", "--previous")
	if code != exitAPI || out != "" {
		t.Fatalf("code=%d out=%q err=%s", code, out, errOut)
	}
	if calls != 2 {
		t.Fatalf("calls %d, want 2", calls)
	}
}
