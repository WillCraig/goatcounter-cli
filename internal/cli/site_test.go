package cli

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
)

func TestSiteGetJSONAndText(t *testing.T) {
	var methods []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		methods = append(methods, r.Method)
		if r.Method != http.MethodGet || r.URL.Path != "/api/v0/sites/2" {
			t.Errorf("%s %s", r.Method, r.URL.Path)
		}
		if r.Header.Get("Authorization") != "Bearer tok" {
			t.Errorf("auth %q", r.Header.Get("Authorization"))
		}
		w.Header().Set("Content-Type", "application/json")
		ioWrite(w, `{"id":2,"parent":1,"code":"fixture-blog","cname":"stats.fixture.example","link_domain":"https://blog.fixture.example","received_data":true,"created_at":"2026-01-01T00:00:00Z","state":"active"}`)
	}))
	defer srv.Close()

	code, out, errOut := run(t, []string{"GOATCOUNTER_TOKEN=tok"}, "--url", srv.URL, "site", "get", "2")
	if code != 0 {
		t.Fatal(errOut)
	}
	for _, want := range []string{
		"id: 2\n",
		"code: fixture-blog\n",
		"dashboard: https://stats.fixture.example\n",
		"link_domain: https://blog.fixture.example\n",
		"parent: 1\n",
		"cname: stats.fixture.example\n",
		"received_data: true\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
	if len(methods) != 1 || methods[0] != http.MethodGet {
		t.Fatalf("methods %v", methods)
	}

	methods = nil
	code, out, errOut = run(t, []string{"GOATCOUNTER_TOKEN=tok"}, "--json", "--url", srv.URL, "site", "get", "2")
	if code != 0 {
		t.Fatal(errOut)
	}
	if len(methods) != 1 || methods[0] != http.MethodGet {
		t.Fatalf("methods %v", methods)
	}
	var doc struct {
		Site map[string]any `json:"site"`
	}
	if err := json.Unmarshal([]byte(out), &doc); err != nil {
		t.Fatal(out)
	}
	want := map[string]any{
		"id":            float64(2),
		"parent":        float64(1),
		"code":          "fixture-blog",
		"cname":         "stats.fixture.example",
		"link_domain":   "https://blog.fixture.example",
		"received_data": true,
		"dashboard":     "https://stats.fixture.example",
	}
	if !reflect.DeepEqual(doc.Site, want) {
		t.Fatalf("site = %#v, want %#v", doc.Site, want)
	}
}

func TestSiteGetNullAndAbsentFields(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ioWrite(w, `{"id":3,"code":"solo","link_domain":"https://solo.example"}`)
	}))
	defer srv.Close()

	code, out, errOut := run(t, []string{"GOATCOUNTER_TOKEN=tok"}, "--url", srv.URL, "site", "get", "3")
	if code != 0 {
		t.Fatal(errOut)
	}
	for _, want := range []string{
		"id: 3\n",
		"code: solo\n",
		"dashboard: " + srv.URL + "\n",
		"link_domain: https://solo.example\n",
		"parent: -\n",
		"cname: -\n",
		"received_data: false\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}

	code, out, errOut = run(t, []string{"GOATCOUNTER_TOKEN=tok"}, "--json", "--url", srv.URL, "site", "get", "3")
	if code != 0 {
		t.Fatal(errOut)
	}
	var doc struct {
		Site map[string]any `json:"site"`
	}
	if err := json.Unmarshal([]byte(out), &doc); err != nil {
		t.Fatal(out)
	}
	want := map[string]any{
		"id":            float64(3),
		"parent":        nil,
		"code":          "solo",
		"cname":         nil,
		"link_domain":   "https://solo.example",
		"received_data": false,
		"dashboard":     srv.URL,
	}
	if !reflect.DeepEqual(doc.Site, want) {
		t.Fatalf("site = %#v, want %#v", doc.Site, want)
	}
}

func TestSiteUpdatePATCHJSONAndText(t *testing.T) {
	const newLink = "https://new.example/path?q=1"
	var reqs []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reqs = append(reqs, r.Method+" "+r.URL.Path)
		if r.Method == http.MethodPost || r.Method == http.MethodPut {
			t.Fatalf("site update used %s", r.Method)
		}
		if r.Method != http.MethodPatch || r.URL.Path != "/api/v0/sites/7" {
			t.Errorf("%s %s", r.Method, r.URL.Path)
		}
		if r.Header.Get("Authorization") != "Bearer tok" {
			t.Errorf("auth %q", r.Header.Get("Authorization"))
		}
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		if len(body) != 1 || body["link_domain"] != newLink {
			t.Fatalf("body %#v", body)
		}
		for _, key := range []string{"code", "cname", "settings", "parent"} {
			if _, ok := body[key]; ok {
				t.Fatalf("unexpected key %q in body", key)
			}
		}
		ioWrite(w, `{"id":7,"parent":null,"code":"blog","cname":null,"link_domain":"https://new.example/path?q=1","received_data":false}`)
	}))
	defer srv.Close()

	code, out, errOut := run(t, []string{"GOATCOUNTER_TOKEN=tok"}, "--json", "--url", srv.URL, "site", "update", "7", "--link-domain", newLink)
	if code != 0 {
		t.Fatal(errOut)
	}
	var doc struct {
		Site map[string]any `json:"site"`
	}
	if err := json.Unmarshal([]byte(out), &doc); err != nil {
		t.Fatal(out)
	}
	want := map[string]any{
		"id":            float64(7),
		"parent":        nil,
		"code":          "blog",
		"cname":         nil,
		"link_domain":   newLink,
		"received_data": false,
		"dashboard":     srv.URL,
	}
	if !reflect.DeepEqual(doc.Site, want) {
		t.Fatalf("site = %#v, want %#v", doc.Site, want)
	}

	code, out, errOut = run(t, []string{"GOATCOUNTER_TOKEN=tok"}, "--url", srv.URL, "site", "update", "7", "--link-domain", newLink)
	if code != 0 {
		t.Fatal(errOut)
	}
	for _, want := range []string{
		"id: 7\n",
		"code: blog\n",
		"dashboard: " + srv.URL + "\n",
		"link_domain: " + newLink + "\n",
		"parent: -\n",
		"cname: -\n",
		"received_data: false\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
	if len(reqs) != 2 {
		t.Fatalf("requests %v", reqs)
	}
	for _, r := range reqs {
		if r != "PATCH /api/v0/sites/7" {
			t.Fatalf("request %q", r)
		}
	}
}

func TestSiteGetUpdateAuthAndOrigin(t *testing.T) {
	var requests int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		switch requests {
		case 1:
			w.WriteHeader(http.StatusUnauthorized)
			ioWrite(w, `{"error":"unknown token"}`)
		case 2:
			w.WriteHeader(http.StatusForbidden)
			ioWrite(w, `{"error":"no site-update"}`)
		default:
			if r.URL.Path != "/api/v0/sites/2" {
				t.Errorf("path %s", r.URL.Path)
			}
			if r.Header.Get("Authorization") != "Bearer from-file" {
				t.Errorf("auth %q", r.Header.Get("Authorization"))
			}
			if r.Method == http.MethodGet {
				ioWrite(w, `{"id":2,"code":"blog","link_domain":"https://blog.example"}`)
				return
			}
			if r.Method != http.MethodPatch {
				t.Errorf("method %s", r.Method)
			}
			ioWrite(w, `{"id":2,"code":"blog","link_domain":"https://new.example"}`)
		}
	}))
	defer srv.Close()

	// 401 and 403 exit 3 and write nothing on stdout.
	code, out, errOut := run(t, []string{"GOATCOUNTER_TOKEN=tok"}, "--url", srv.URL, "site", "get", "2")
	if code != exitAuth || out != "" || !strings.Contains(errOut, "unknown token") {
		t.Fatalf("get 401 code=%d out=%q err=%s", code, out, errOut)
	}
	code, out, errOut = run(t, []string{"GOATCOUNTER_TOKEN=tok"}, "--url", srv.URL, "site", "update", "2", "--link-domain", "https://new.example")
	if code != exitAuth || out != "" || !strings.Contains(errOut, "no site-update") {
		t.Fatalf("update 403 code=%d out=%q err=%s", code, out, errOut)
	}

	// Config url= and token= are used; no goatcounter.com fallback.
	home := t.TempDir()
	writeConfig(t, home, "token=from-file\nurl="+srv.URL+"\n", 0o600)
	env := []string{"HOME=" + home, "APPDATA=" + home}
	before := requests
	code, out, errOut = run(t, env, "site", "get", "2")
	if code != 0 || !strings.Contains(out, "code: blog\n") {
		t.Fatalf("config get code=%d out=%q err=%s", code, out, errOut)
	}
	code, out, errOut = run(t, env, "site", "update", "2", "--link-domain", "https://new.example")
	if code != 0 || !strings.Contains(out, "link_domain: https://new.example\n") {
		t.Fatalf("config update code=%d out=%q err=%s", code, out, errOut)
	}
	if requests-before != 2 {
		t.Fatalf("config requests %d", requests-before)
	}

	// No --url and no config url= is a usage error, not a hosted fallback.
	empty := t.TempDir()
	before = requests
	code, out, errOut = run(t, []string{"HOME=" + empty, "APPDATA=" + empty, "GOATCOUNTER_TOKEN=tok"}, "site", "get", "2")
	if code != exitUsage || out != "" || !strings.Contains(errOut, "--url or url=") {
		t.Fatalf("no origin get code=%d out=%q err=%s", code, out, errOut)
	}
	code, out, errOut = run(t, []string{"HOME=" + empty, "APPDATA=" + empty, "GOATCOUNTER_TOKEN=tok"}, "site", "update", "2", "--link-domain", "https://new.example")
	if code != exitUsage || out != "" || !strings.Contains(errOut, "--url or url=") {
		t.Fatalf("no origin update code=%d out=%q err=%s", code, out, errOut)
	}
	if requests != before {
		t.Fatalf("no-origin calls made %d requests", requests-before)
	}

	// Missing token exits 3 before any request.
	before = requests
	code, out, errOut = run(t, []string{"HOME=" + empty, "APPDATA=" + empty}, "--url", srv.URL, "site", "get", "2")
	if code != exitAuth || out != "" || !strings.Contains(errOut, "no API token") {
		t.Fatalf("missing token get code=%d out=%q err=%s", code, out, errOut)
	}
	code, out, errOut = run(t, []string{"HOME=" + empty, "APPDATA=" + empty}, "--url", srv.URL, "site", "update", "2", "--link-domain", "https://new.example")
	if code != exitAuth || out != "" || !strings.Contains(errOut, "no API token") {
		t.Fatalf("missing token update code=%d out=%q err=%s", code, out, errOut)
	}
	if requests != before {
		t.Fatalf("missing-token calls made %d requests", requests-before)
	}
}

func TestSiteGetUpdateUsageNoRequest(t *testing.T) {
	var requests int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		http.NotFound(w, r)
	}))
	defer srv.Close()

	wantList := func(errOut string) bool {
		return strings.Contains(errOut, "create") && strings.Contains(errOut, "get") && strings.Contains(errOut, "update")
	}
	cases := []struct {
		args []string
		want func(string) bool
	}{
		{[]string{"site"}, wantList},
		{[]string{"site", "nope"}, wantList},
		{[]string{"site", "get"}, wantList},
		{[]string{"site", "get", "2", "extra"}, wantList},
		{[]string{"site", "get", "0"}, func(s string) bool { return strings.Contains(s, "positive integer") }},
		// A negative positional id is parsed as a flag, which is also a usage error.
		{[]string{"site", "get", "-3"}, func(s string) bool {
			return strings.Contains(s, "unknown flag") || strings.Contains(s, "positive integer")
		}},
		{[]string{"site", "get", "1.5"}, func(s string) bool { return strings.Contains(s, "positive integer") }},
		{[]string{"site", "get", "abc"}, func(s string) bool { return strings.Contains(s, "positive integer") }},
		{[]string{"site", "get", "2", "--link-domain", "https://example.com"}, func(s string) bool { return strings.Contains(s, "--link-domain") }},
		{[]string{"site", "get", "2", "--from", "2026-11-01"}, func(s string) bool { return strings.Contains(s, "site get accepts only") }},
		{[]string{"site", "update"}, wantList},
		{[]string{"site", "update", "2"}, func(s string) bool { return strings.Contains(s, "--link-domain") }},
		{[]string{"site", "update", "0", "--link-domain", "https://example.com"}, func(s string) bool { return strings.Contains(s, "positive integer") }},
		{[]string{"site", "update", "abc", "--link-domain", "https://example.com"}, func(s string) bool { return strings.Contains(s, "positive integer") }},
		{[]string{"site", "update", "2", "--link-domain", "ftp://example.com"}, func(s string) bool { return strings.Contains(s, "http or https") }},
		{[]string{"site", "update", "2", "--link-domain", "https://"}, func(s string) bool { return strings.Contains(s, "http or https") }},
		{[]string{"site", "update", "2", "--link-domain", "not a url"}, func(s string) bool { return strings.Contains(s, "http or https") }},
		{[]string{"site", "update", "2", "--link-domain", "https://example.com", "--previous"}, func(s string) bool { return strings.Contains(s, "site update accepts") }},
	}
	for _, tc := range cases {
		requests = 0
		code, out, errOut := run(t, []string{"GOATCOUNTER_TOKEN=tok"}, append([]string{"--url", srv.URL}, tc.args...)...)
		if code != exitUsage || out != "" || !tc.want(errOut) {
			t.Fatalf("%v: code=%d out=%q err=%s", tc.args, code, out, errOut)
		}
		if requests != 0 {
			t.Fatalf("%v: made %d requests", tc.args, requests)
		}
	}
}

func TestSiteGetTextStripsControlBytes(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ioWrite(w, `{"id":2,"parent":1,"code":"blog\u001b[2J","cname":"stats.example.com\u001b]0;PWNED\u0007","link_domain":"https://example.com/\u001b[2J","received_data":true}`)
	}))
	defer srv.Close()

	code, out, errOut := run(t, []string{"GOATCOUNTER_TOKEN=tok"}, "--url", srv.URL, "site", "get", "2")
	if code != 0 {
		t.Fatal(errOut)
	}
	checkNoControlBytes(t, out)
	for _, want := range []string{
		"code: blog[2J\n",
		"cname: stats.example.com]0;PWNED\n",
		"link_domain: https://example.com/[2J\n",
		"received_data: true\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing sanitized %q in:\n%s", want, out)
		}
	}
}
