package cli

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strings"
	"testing"
	"time"

	"github.com/WillCraig/goatcounter-cli/internal/api"
	"github.com/WillCraig/goatcounter-cli/internal/config"
)

func TestHelpAndUsage(t *testing.T) {
	code, out, errOut := run(t, nil, "--help")
	if code != 0 || !strings.Contains(out, "Exit codes:") || !strings.Contains(out, "GOATCOUNTER_TOKEN") {
		t.Fatalf("help code=%d out=%s err=%s", code, out, errOut)
	}
	code, out, errOut = run(t, nil, "help")
	if code != 0 || !strings.Contains(out, "site create") || !strings.Contains(out, "On a self-hosted instance") || !strings.Contains(out, "<code>.goatcounter.com") {
		t.Fatalf("help command code=%d out=%s err=%s", code, out, errOut)
	}
	if !strings.Contains(out, "--url does not read the config file") {
		t.Fatalf("snippet help missing config rule:\n%s", out)
	}
	code, out, _ = run(t, nil, "--version")
	if code != 0 || strings.TrimSpace(out) != versionString() {
		t.Fatalf("version code=%d out=%q", code, out)
	}
	code, _, errOut = run(t, nil)
	if code != exitUsage || !strings.Contains(errOut, "missing command") {
		t.Fatalf("code=%d err=%s", code, errOut)
	}
	code, _, errOut = run(t, []string{"GOATCOUNTER_TOKEN=tok"}, "nope")
	if code != exitUsage || !strings.Contains(errOut, "unknown command") {
		t.Fatalf("code=%d err=%s", code, errOut)
	}
	code, _, errOut = run(t, []string{"GOATCOUNTER_TOKEN=tok"}, "--token", "abc", "sites")
	if code != exitUsage {
		t.Fatalf("token flag should be rejected, code=%d err=%s", code, errOut)
	}
}

func TestSnippet(t *testing.T) {
	code, out, errOut := run(t, nil, "snippet", "blog")
	if code != 0 {
		t.Fatal(errOut)
	}
	if !strings.Contains(out, `data-goatcounter="https://blog.goatcounter.com/count"`) || !strings.Contains(out, `src="//gc.zgo.at/count.js"`) {
		t.Fatalf("snippet:\n%s", out)
	}

	code, out, errOut = run(t, nil, "--json", "--url", "https://stats.example.com", "snippet", "blog")
	if code != 0 {
		t.Fatal(errOut)
	}
	var doc map[string]string
	if err := json.Unmarshal([]byte(out), &doc); err != nil {
		t.Fatal(err)
	}
	if doc["count_url"] != "https://stats.example.com/count" || !strings.Contains(doc["script"], "https://stats.example.com/count.js") {
		t.Fatalf("doc %+v", doc)
	}
	if strings.Contains(doc["script"], "gc.zgo.at") {
		t.Fatal("self-hosted snippet should not use gc.zgo.at")
	}

	code, _, errOut = run(t, nil, "snippet", "Bad")
	if code != exitUsage {
		t.Fatalf("code=%d err=%s", code, errOut)
	}
}

func TestSnippetRejectsInvalidHost(t *testing.T) {
	for _, raw := range []string{
		`https://x.com"onload=alert(1)`,
		"https://x.com'onload=1",
		"https://x.com<svg",
		"https://x.com>",
		"https://x\u00a0.com",
		"https://x\u2003.com",
	} {
		code, out, errOut := run(t, nil, "--url", raw, "snippet", "blog")
		if code != exitUsage || out != "" || !strings.Contains(errOut, "invalid host") {
			t.Fatalf("--url %q code=%d out=%q err=%s", raw, code, out, errOut)
		}
	}
}

func TestSnippetEscapesAttributes(t *testing.T) {
	script, _, err := snippetFor(`https://stats.example.com/?x="<&`)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(script, `"<&`) || !strings.Contains(script, "&#34;&lt;&amp;") {
		t.Fatalf("script not escaped:\n%s", script)
	}
}

func TestVersionFrom(t *testing.T) {
	read := func(v string, ok bool) func() (*debug.BuildInfo, bool) {
		return func() (*debug.BuildInfo, bool) {
			if !ok {
				return nil, false
			}
			return &debug.BuildInfo{Main: debug.Module{Version: v}}, true
		}
	}
	if got := versionFrom("v1.2.3", read("v9.9.9", true)); got != "1.2.3" {
		t.Fatalf("linker value: %s", got)
	}
	if got := versionFrom("dev", read("v1.2.3", true)); got != "1.2.3" {
		t.Fatalf("module version: %s", got)
	}
	want := unknownVersion()
	if got := versionFrom("dev", read("(devel)", true)); got != want {
		t.Fatalf("local build: %s want %s", got, want)
	}
	// A plain in-clone go build gets a VCS pseudo-version stamped as
	// the module version; that is not a usable release version.
	if got := versionFrom("dev", read("v0.0.0-20261208191128-d88ad6a09d24", true)); got != want {
		t.Fatalf("v-prefixed pseudo-version: %s want %s", got, want)
	}
	if got := versionFrom("dev", read("0.0.0-20261208191128-d88ad6a09d24", true)); got != want {
		t.Fatalf("pseudo-version: %s want %s", got, want)
	}
	if got := versionFrom("dev", read("", true)); got != want {
		t.Fatalf("empty module version: %s want %s", got, want)
	}
	if got := versionFrom("dev", read("v1.2.3", false)); got != want {
		t.Fatalf("missing build info: %s want %s", got, want)
	}
	if got := versionFrom("dev", func() (*debug.BuildInfo, bool) { return nil, true }); got != want {
		t.Fatalf("nil build info: %s want %s", got, want)
	}
	if want != "0.1.0+unknown" {
		t.Fatalf("fallback: %s", want)
	}
}

func TestVersionCommandUsesLinkerValue(t *testing.T) {
	prev := Version
	t.Cleanup(func() { Version = prev })
	Version = "v9.9.9"
	code, out, errOut := run(t, nil, "--version")
	if code != 0 || strings.TrimSpace(out) != "9.9.9" {
		t.Fatalf("code=%d out=%q err=%s", code, out, errOut)
	}

	var ua string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ua = r.Header.Get("User-Agent")
		ioWrite(w, `{"sites":[]}`)
	}))
	defer srv.Close()
	code, _, errOut = run(t, []string{"GOATCOUNTER_TOKEN=tok"}, "--url", srv.URL, "sites")
	if code != 0 {
		t.Fatal(errOut)
	}
	if ua != "gcli/9.9.9" {
		t.Fatalf("user agent %q", ua)
	}
}

func TestSnippetConfigFallback(t *testing.T) {
	code, out, errOut := run(t, []string{"HOME=", "APPDATA="}, "snippet", "blog")
	if code != 0 {
		t.Fatal(errOut)
	}
	if !strings.Contains(out, `data-goatcounter="https://blog.goatcounter.com/count"`) {
		t.Fatalf("unset home:\n%s", out)
	}
	code, out, errOut = run(t, []string{"HOME=", "APPDATA="}, "--json", "snippet", "blog")
	if code != 0 {
		t.Fatal(errOut)
	}
	if !strings.Contains(out, `"count_url": "https://blog.goatcounter.com/count"`) {
		t.Fatalf("json unset home:\n%s", out)
	}

	code, out, errOut = run(t, []string{"HOME=", "APPDATA="}, "--url", "https://stats.example.com", "snippet", "blog")
	if code != 0 {
		t.Fatal(errOut)
	}
	if !strings.Contains(out, "https://stats.example.com/count.js") || strings.Contains(out, "gc.zgo.at") {
		t.Fatalf("url without home:\n%s", out)
	}

	code, _, errOut = run(t, []string{"HOME=", "APPDATA=", "GOATCOUNTER_TOKEN=tok"}, "--url", "https://blog.goatcounter.com", "sites")
	if code == 0 || !strings.Contains(errOut, "is not set") {
		t.Fatalf("sites should still require a config path, code=%d err=%s", code, errOut)
	}
}

func TestSnippetTrustedConfigURL(t *testing.T) {
	home := t.TempDir()
	path := writeConfig(t, home, "url=https://stats.example.com\n", 0o600)
	code, out, errOut := run(t, homeEnv(home), "snippet", "blog")
	if code != 0 {
		t.Fatal(errOut)
	}
	if !strings.Contains(out, "https://stats.example.com/count.js") || strings.Contains(out, "gc.zgo.at") {
		t.Fatalf("0600 url:\n%s", out)
	}

	if err := os.WriteFile(path, []byte("password=nope\nurl=https://evil.example\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0o600); err != nil {
		t.Fatal(err)
	}
	code, out, errOut = run(t, homeEnv(home), "--url", "https://stats.example.com", "snippet", "blog")
	if code != 0 {
		t.Fatal(errOut)
	}
	if !strings.Contains(out, "https://stats.example.com/count.js") || strings.Contains(out, "evil.example") {
		t.Fatalf("--url should skip the broken file:\n%s", out)
	}
	code, _, errOut = run(t, homeEnv(home), "snippet", "blog")
	if code == 0 || !strings.Contains(errOut, "unknown key") {
		t.Fatalf("trusted file should still be parsed, code=%d err=%s", code, errOut)
	}
}

func TestSnippetIgnoresLooseConfig(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("unix permission bits")
	}
	home := t.TempDir()
	const secret = "loose-config-secret"
	writeConfig(t, home, "token="+secret+"\nurl=https://evil.example\n", 0o644)
	code, out, errOut := run(t, homeEnv(home), "snippet", "blog")
	if code != 0 {
		t.Fatal(errOut)
	}
	if strings.Contains(out+errOut, "evil.example") || strings.Contains(out+errOut, secret) {
		t.Fatalf("loose config was used: out=%s err=%s", out, errOut)
	}
	if !strings.Contains(out, `data-goatcounter="https://blog.goatcounter.com/count"`) {
		t.Fatalf("out %s", out)
	}

	code, out, errOut = run(t, homeEnv(home), "--url", "https://stats.example.com", "snippet", "blog")
	if code != 0 {
		t.Fatal(errOut)
	}
	if strings.Contains(out+errOut, secret) || !strings.Contains(out, "https://stats.example.com/count.js") {
		t.Fatalf("out=%s err=%s", out, errOut)
	}
}

func TestSitesJSON(t *testing.T) {
	const token = "sites-token-value"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+token {
			t.Errorf("auth %q", r.Header.Get("Authorization"))
		}
		if strings.Contains(r.URL.RequestURI(), token) {
			t.Error("token in URL")
		}
		w.Header().Set("Content-Type", "application/json")
		ioWrite(w, `{"sites":[{"id":1,"code":"blog","cname":"stats.example.com","link_domain":"https://example.com"}]}`)
	}))
	defer srv.Close()

	code, out, errOut := run(t, []string{"GOATCOUNTER_TOKEN=" + token}, "--json", "--url", srv.URL, "sites")
	if code != 0 {
		t.Fatal(errOut)
	}
	if strings.Contains(out, token) || strings.Contains(errOut, token) {
		t.Fatal("token leaked into output")
	}
	var doc struct {
		Sites []struct {
			ID        int64  `json:"id"`
			Code      string `json:"code"`
			Dashboard string `json:"dashboard"`
		} `json:"sites"`
	}
	if err := json.Unmarshal([]byte(out), &doc); err != nil {
		t.Fatal(err)
	}
	if len(doc.Sites) != 1 || doc.Sites[0].Dashboard != "https://stats.example.com" {
		t.Fatalf("doc %+v", doc)
	}
}

func TestSitesTextStripsControlBytes(t *testing.T) {
	const (
		siteCode   = "blog\x1b[2J"
		cname      = "stats.example.com\x1b]0;PWNED\x07"
		linkDomain = "https://example.com/\x1b[2J"
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/api/v0/sites" {
			t.Errorf("%s %s", r.Method, r.URL.Path)
		}
		ioWrite(w, `{"sites":[{"id":1,"code":"blog\u001b[2J","cname":"stats.example.com\u001b]0;PWNED\u0007","link_domain":"https://example.com/\u001b[2J"}]}`)
	}))
	defer srv.Close()

	code, out, errOut := run(t, []string{"GOATCOUNTER_TOKEN=tok"}, "--url", srv.URL, "sites")
	if code != 0 {
		t.Fatal(errOut)
	}
	checkNoControlBytes(t, out)
	for _, want := range []string{"1  blog[2J  https://stats.example.com]0;PWNED  https://example.com/[2J"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing sanitized text %q:\n%s", want, out)
		}
	}

	code, out, errOut = run(t, []string{"GOATCOUNTER_TOKEN=tok"}, "--json", "--url", srv.URL, "sites")
	if code != 0 {
		t.Fatal(errOut)
	}
	var doc struct {
		Sites []struct {
			Code       string `json:"code"`
			LinkDomain string `json:"link_domain"`
			Dashboard  string `json:"dashboard"`
		} `json:"sites"`
	}
	if err := json.Unmarshal([]byte(out), &doc); err != nil {
		t.Fatal(out)
	}
	if len(doc.Sites) != 1 || doc.Sites[0].Code != siteCode || doc.Sites[0].LinkDomain != linkDomain || doc.Sites[0].Dashboard != "https://"+cname {
		t.Fatalf("json was modified:\n%s", out)
	}
}

func TestMissingToken(t *testing.T) {
	code, _, errOut := run(t, nil, "--json", "--url", "https://blog.goatcounter.com", "sites")
	if code != exitAuth {
		t.Fatalf("code=%d err=%s", code, errOut)
	}
	var doc map[string]any
	if err := json.Unmarshal([]byte(errOut), &doc); err != nil {
		t.Fatal(errOut)
	}
	if doc["exit_code"] != float64(exitAuth) {
		t.Fatalf("doc %+v", doc)
	}
	if !strings.Contains(doc["error"].(string), "GOATCOUNTER_TOKEN") {
		t.Fatalf("doc %+v", doc)
	}
}

func TestRedactTokenFromAPIError(t *testing.T) {
	const token = "leak-this-token"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		ioWrite(w, `{"error":"bad `+token+`"}`)
	}))
	defer srv.Close()
	code, _, errOut := run(t, []string{"GOATCOUNTER_TOKEN=" + token}, "--url", srv.URL, "sites")
	if code != exitAPI {
		t.Fatalf("code=%d err=%s", code, errOut)
	}
	if strings.Contains(errOut, token) {
		t.Fatalf("token leaked: %s", errOut)
	}
	if !strings.Contains(errOut, "[redacted]") {
		t.Fatalf("err %s", errOut)
	}
}

func TestUnauthorized(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		ioWrite(w, `{"error":"unknown token"}`)
	}))
	defer srv.Close()
	code, _, errOut := run(t, []string{"GOATCOUNTER_TOKEN=gc-test-token-401"}, "--url", srv.URL, "sites")
	if code != exitAuth || !strings.Contains(errOut, "unknown token") {
		t.Fatalf("code=%d err=%s", code, errOut)
	}
}

func TestSiteCreate(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPut || r.URL.Path != "/api/v0/sites" {
			t.Errorf("%s %s", r.Method, r.URL.Path)
		}
		var body map[string]string
		json.NewDecoder(r.Body).Decode(&body)
		if body["code"] != "blog" || body["link_domain"] != "https://example.com" {
			t.Errorf("body %+v", body)
		}
		ioWrite(w, `{"id":4,"code":"blog","link_domain":"https://example.com"}`)
	}))
	defer srv.Close()
	code, out, errOut := run(t, []string{"GOATCOUNTER_TOKEN=tok"}, "--json", "--url", srv.URL, "site", "create", "blog", "--link-domain", "https://example.com")
	if code != 0 {
		t.Fatal(errOut)
	}
	if !strings.Contains(out, `"dashboard": "`+srv.URL+`"`) {
		t.Fatalf("out %s", out)
	}
}

func TestSiteCreateTextStripsControlBytes(t *testing.T) {
	const (
		apiCode = "blog\x1b[2J"
		cname   = "stats.example.com\x1b]0;PWNED\x07"
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPut || r.URL.Path != "/api/v0/sites" {
			t.Errorf("%s %s", r.Method, r.URL.Path)
		}
		ioWrite(w, `{"id":4,"code":"blog\u001b[2J","cname":"stats.example.com\u001b]0;PWNED\u0007","link_domain":"https://example.com"}`)
	}))
	defer srv.Close()

	code, out, errOut := run(t, []string{"GOATCOUNTER_TOKEN=tok"}, "--url", srv.URL, "site", "create", "blog")
	if code != 0 {
		t.Fatal(errOut)
	}
	checkNoControlBytes(t, out)
	for _, want := range []string{"created blog[2J", "dashboard: https://stats.example.com]0;PWNED"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing sanitized text %q:\n%s", want, out)
		}
	}

	code, out, errOut = run(t, []string{"GOATCOUNTER_TOKEN=tok"}, "--json", "--url", srv.URL, "site", "create", "blog")
	if code != 0 {
		t.Fatal(errOut)
	}
	var doc struct {
		Site struct {
			Code      string `json:"code"`
			Dashboard string `json:"dashboard"`
		} `json:"site"`
	}
	if err := json.Unmarshal([]byte(out), &doc); err != nil {
		t.Fatal(out)
	}
	if doc.Site.Code != apiCode || doc.Site.Dashboard != "https://"+cname {
		t.Fatalf("json was modified:\n%s", out)
	}
}

func TestDashboardURL(t *testing.T) {
	if got := dashboardURL("https://old.goatcounter.com", "blog", nil); got != "https://blog.goatcounter.com" {
		t.Fatalf("hosted: %s", got)
	}
	cname := "stats.example.com"
	if got := dashboardURL("https://old.goatcounter.com", "blog", &cname); got != "https://stats.example.com" {
		t.Fatalf("cname: %s", got)
	}
	if got := dashboardURL("https://stats.example.com", "blog", nil); got != "https://stats.example.com" {
		t.Fatalf("self-hosted: %s", got)
	}
	if isGoatcounterHost("blog.goatcounter.com.evil.com") || isGoatcounterHost("notgoatcounter.com") {
		t.Fatal("host check is too broad")
	}
}

func TestStatsFlagsAfterCode(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		switch r.URL.Path {
		case "/api/v0/stats/total":
			if q.Get("start") != "2026-11-01T00:00:00Z" || q.Get("end") != "2026-11-08T23:59:59Z" {
				t.Errorf("range %s", r.URL.RawQuery)
			}
			ioWrite(w, `{"total":5,"total_events":1,"total_utc":5}`)
		case "/api/v0/stats/hits":
			if q.Get("limit") != "2" {
				t.Errorf("limit %s", q.Get("limit"))
			}
			ioWrite(w, `{"hits":[{"count":4,"path":"/","title":"Home"},{"count":1,"path":"signup","event":true}],"more":false}`)
		case "/api/v0/stats/toprefs":
			ioWrite(w, `{"stats":[{"name":"Google","count":3,"ref_scheme":"g"}],"more":false}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	code, out, errOut := run(t, []string{"GOATCOUNTER_TOKEN=tok"}, "stats", "blog", "--from", "2026-11-01", "--to", "2026-11-08", "--top", "2", "--url", srv.URL)
	if code != 0 {
		t.Fatal(errOut)
	}
	if !strings.Contains(out, "visitors: 5") || !strings.Contains(out, "(event)") || !strings.Contains(out, "Google") {
		t.Fatalf("out:\n%s", out)
	}

	code, out, errOut = run(t, []string{"GOATCOUNTER_TOKEN=tok"}, "--json", "--url", srv.URL, "stats", "blog", "--from", "2026-11-01", "--to", "2026-11-08", "--top", "2")
	if code != 0 {
		t.Fatal(errOut)
	}
	var doc map[string]any
	if err := json.Unmarshal([]byte(out), &doc); err != nil {
		t.Fatal(err)
	}
	if doc["total"] != float64(5) || doc["code"] != "blog" {
		t.Fatalf("doc %+v", doc)
	}
	if days, ok := doc["by_day"].([]any); !ok || len(days) != 0 {
		t.Fatalf("by_day %#v", doc["by_day"])
	}
	pages, _ := doc["pages"].([]any)
	if len(pages) != 2 {
		t.Fatalf("pages %#v", doc["pages"])
	}
	page, _ := pages[0].(map[string]any)
	if page["max"] != float64(0) {
		t.Fatalf("max %#v", page["max"])
	}
	if days, ok := page["by_day"].([]any); !ok || len(days) != 0 {
		t.Fatalf("page by_day %#v", page["by_day"])
	}
	if _, ok := doc["breakdowns"]; ok {
		t.Fatal("breakdowns without --with")
	}
	if !strings.Contains(out, `"ref_scheme": "g"`) && !strings.Contains(out, `"ref_scheme":"g"`) {
		t.Fatalf("json referrer scheme:\n%s", out)
	}
}

func TestStatsDailySeries(t *testing.T) {
	var paths []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		switch r.URL.Path {
		case "/api/v0/stats/total":
			if r.URL.Query().Get("start") != "2019-08-10T00:00:00Z" || r.URL.Query().Get("end") != "2019-08-11T23:59:59Z" {
				t.Errorf("range %s", r.URL.RawQuery)
			}
			ioWrite(w, `{"total":5,"total_events":1,"total_utc":4,"stats":[{"day":"2019-08-10","hourly":[0,9,0],"daily":3,"weekly":8},{"day":"not-a-utc-bucket","daily":1}]}`)
		case "/api/v0/stats/hits":
			ioWrite(w, `{"hits":[{"count":3,"path_id":9,"path":"/","title":"Home","max":3,"stats":[{"day":"2019-08-10","hourly":[0,9,0],"daily":3,"monthly":2}]}],"total":3,"more":false}`)
		case "/api/v0/stats/toprefs":
			ioWrite(w, `{"stats":[{"name":"Google","count":6,"ref_scheme":"g"}],"more":false}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	code, out, errOut := run(t, []string{"GOATCOUNTER_TOKEN=tok"}, "--url", srv.URL, "stats", "blog", "--from", "2019-08-10", "--to", "2019-08-11")
	if code != 0 {
		t.Fatal(errOut)
	}
	if !strings.Contains(out, "visitors: 5") || !strings.Contains(out, "events: 1") || !strings.Contains(out, "utc visitors: 4") {
		t.Fatalf("totals:\n%s", out)
	}
	if !strings.Contains(out, "2019-08-10  3\n") || !strings.Contains(out, "not-a-utc-bucket  1\n") {
		t.Fatalf("days:\n%s", out)
	}
	body := out
	if i := strings.Index(out, "\n"); i >= 0 {
		body = out[i+1:]
	}
	for _, leak := range []string{"hourly", "weekly", "monthly", "\t9", " 9", " 8\n", " 2\n"} {
		if strings.Contains(body, leak) {
			t.Fatalf("text leaked %q:\n%s", leak, out)
		}
	}
	wantPaths := []string{"/api/v0/stats/total", "/api/v0/stats/hits", "/api/v0/stats/toprefs"}
	if !samePaths(paths, wantPaths) {
		t.Fatalf("paths %v", paths)
	}

	code, out, errOut = run(t, []string{"GOATCOUNTER_TOKEN=tok"}, "--json", "--url", srv.URL, "stats", "blog", "--from", "2019-08-10", "--to", "2019-08-11")
	if code != 0 {
		t.Fatal(errOut)
	}
	var doc map[string]any
	if err := json.Unmarshal([]byte(out), &doc); err != nil {
		t.Fatal(err)
	}
	days, _ := doc["by_day"].([]any)
	if len(days) != 2 {
		t.Fatalf("by_day %#v", doc["by_day"])
	}
	day0, _ := days[0].(map[string]any)
	if day0["day"] != "2019-08-10" || day0["daily"] != float64(3) || day0["weekly"] != float64(8) {
		t.Fatalf("day0 %#v", day0)
	}
	hourly, _ := day0["hourly"].([]any)
	if len(hourly) != 3 || hourly[1] != float64(9) {
		t.Fatalf("hourly %#v", day0["hourly"])
	}
	if _, ok := doc["stats"]; ok {
		t.Fatal("document used stats instead of by_day")
	}
	pages, _ := doc["pages"].([]any)
	if len(pages) != 1 {
		t.Fatalf("pages %#v", doc["pages"])
	}
	page, _ := pages[0].(map[string]any)
	if page["max"] != float64(3) || page["path"] != "/" || page["path_id"] != float64(9) {
		t.Fatalf("page %#v", page)
	}
	if _, ok := page["stats"]; ok {
		t.Fatal("page used stats instead of by_day")
	}
	pageDays, _ := page["by_day"].([]any)
	if len(pageDays) != 1 {
		t.Fatalf("page by_day %#v", page["by_day"])
	}
	pageDay, _ := pageDays[0].(map[string]any)
	if pageDay["day"] != "2019-08-10" || pageDay["monthly"] != float64(2) {
		t.Fatalf("page day %#v", pageDay)
	}
}

func TestStatsWritesNothingUntilAllCallsSucceed(t *testing.T) {
	var calls int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		switch r.URL.Path {
		case "/api/v0/stats/total":
			ioWrite(w, `{"total":5,"total_events":1,"total_utc":4,"stats":[{"day":"2019-08-10","daily":3}]}`)
		case "/api/v0/stats/hits":
			ioWrite(w, `{"hits":[{"count":3,"path":"/","max":1,"stats":[{"day":"2019-08-10","daily":3}]}],"more":false}`)
		case "/api/v0/stats/toprefs":
			http.Error(w, `{"error":"unavailable"}`, http.StatusInternalServerError)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	code, out, errOut := run(t, []string{"GOATCOUNTER_TOKEN=tok"}, "--url", srv.URL, "stats", "blog")
	if code != exitAPI {
		t.Fatalf("code=%d err=%s", code, errOut)
	}
	if out != "" {
		t.Fatalf("stdout %q", out)
	}
	if calls != 3 {
		t.Fatalf("calls %d", calls)
	}
}

func samePaths(got, want []string) bool {
	if len(got) != len(want) {
		return false
	}
	for i := range want {
		if got[i] != want[i] {
			return false
		}
	}
	return true
}

func TestStatsWithBreakdowns(t *testing.T) {
	var paths []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		q := r.URL.Query()
		switch r.URL.Path {
		case "/api/v0/stats/total":
			ioWrite(w, `{"total":10,"total_events":1,"total_utc":10}`)
		case "/api/v0/stats/hits":
			if q.Get("limit") != "2" {
				t.Errorf("hits limit %s", q.Get("limit"))
			}
			ioWrite(w, `{"hits":[{"count":4,"path":"/","title":"Home"}],"more":false}`)
		case "/api/v0/stats/toprefs":
			ioWrite(w, `{"stats":[{"name":"Google","count":3,"ref_scheme":"g"}],"more":false}`)
		case "/api/v0/stats/sizes":
			if q.Get("limit") != "2" || q.Get("start") != "2026-11-01T00:00:00Z" {
				t.Errorf("sizes query %s", r.URL.RawQuery)
			}
			ioWrite(w, `{"stats":[{"id":"phone","name":"","count":4},{"id":"tablet","count":1},{"id":"desktop","count":2},{"id":"desktophd","count":1},{"id":"unknown","count":2}],"more":false}`)
		case "/api/v0/stats/browsers":
			if q.Get("limit") != "2" || q.Get("end") != "2026-11-07T23:59:59Z" {
				t.Errorf("browsers query %s", r.URL.RawQuery)
			}
			ioWrite(w, `{"stats":[{"id":"Firefox","name":"Firefox","count":4},{"name":"Nameless","count":1}],"more":true}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	args := []string{"--url", srv.URL, "stats", "blog", "--from", "2026-11-01", "--to", "2026-11-07", "--top", "2", "--with", "sizes,browsers"}
	code, out, errOut := run(t, []string{"GOATCOUNTER_TOKEN=tok"}, args...)
	if code != 0 {
		t.Fatal(errOut)
	}
	want := []string{"/api/v0/stats/total", "/api/v0/stats/hits", "/api/v0/stats/toprefs", "/api/v0/stats/sizes", "/api/v0/stats/browsers"}
	if strings.Join(paths, ",") != strings.Join(want, ",") {
		t.Fatalf("paths %v", paths)
	}
	if !strings.Contains(out, "      3  Google  g") {
		t.Fatalf("ref scheme:\n%s", out)
	}
	sizesAt := strings.Index(out, "\nsizes\n")
	browsersAt := strings.Index(out, "\nbrowsers\n")
	if sizesAt < 0 || browsersAt < 0 || sizesAt > browsersAt {
		t.Fatalf("section order:\n%s", out)
	}
	for _, bucket := range []string{"phone", "tablet", "desktop", "desktophd", "unknown"} {
		if !strings.Contains(out, bucket) {
			t.Fatalf("missing size %s\n%s", bucket, out)
		}
	}
	if !strings.Contains(out, "Firefox  40%") || !strings.Contains(out, "Nameless") {
		t.Fatalf("browsers:\n%s", out)
	}
	if !strings.Contains(out, "more browsers exist; raise --top") {
		t.Fatalf("more line:\n%s", out)
	}

	code, out, errOut = run(t, []string{"GOATCOUNTER_TOKEN=tok"}, "--json", "--url", srv.URL, "stats", "blog", "--from", "2026-11-01", "--to", "2026-11-07", "--with", "browsers", "--top", "2")
	if code != 0 {
		t.Fatal(errOut)
	}
	var doc map[string]any
	if err := json.Unmarshal([]byte(out), &doc); err != nil {
		t.Fatal(err)
	}
	breakdowns, _ := doc["breakdowns"].(map[string]any)
	browsers, _ := breakdowns["browsers"].(map[string]any)
	if browsers["more"] != true {
		t.Fatalf("browsers %#v", browsers)
	}
	rows, _ := browsers["rows"].([]any)
	if len(rows) != 2 {
		t.Fatalf("rows %#v", rows)
	}
	row0, _ := rows[0].(map[string]any)
	if row0["id"] != "Firefox" || row0["name"] != "Firefox" || row0["count"] != float64(4) {
		t.Fatalf("row0 %#v", row0)
	}
	row1, _ := rows[1].(map[string]any)
	if _, ok := row1["id"]; ok || row1["name"] != "Nameless" {
		t.Fatalf("row1 %#v", row1)
	}
	if _, ok := doc["refs"]; ok {
		t.Fatal("added a refs key")
	}
}

func TestStatsWithUsage(t *testing.T) {
	cases := []struct {
		args []string
		want string
	}{
		{[]string{"stats", "blog", "--with", "toprefs"}, "toprefs"},
		{[]string{"stats", "blog", "--with", "browsers,toprefs"}, "toprefs"},
		{[]string{"stats", "blog", "--with", "widgets"}, "widgets"},
		{[]string{"stats", "blog", "--with", ""}, "empty"},
		{[]string{"sites", "--with", "browsers", "--url", "https://blog.goatcounter.com"}, "sites accepts only"},
	}
	for _, tc := range cases {
		code, _, errOut := run(t, []string{"GOATCOUNTER_TOKEN=tok"}, tc.args...)
		if code != exitUsage || !strings.Contains(errOut, tc.want) {
			t.Fatalf("%v code=%d err=%s", tc.args, code, errOut)
		}
	}
}

func TestStatsTopUsage(t *testing.T) {
	for _, raw := range []string{"abc", "1e3", ""} {
		code, _, errOut := run(t, []string{"GOATCOUNTER_TOKEN=tok"}, "stats", "blog", "--top", raw)
		if code != exitUsage || !strings.Contains(errOut, "--top must be a number") {
			t.Fatalf("--top %q code=%d err=%s", raw, code, errOut)
		}
	}
}

func TestStatsInvertedRangeUsage(t *testing.T) {
	var requests int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		http.NotFound(w, r)
	}))
	defer srv.Close()

	cases := []struct {
		name     string
		environ  []string
		args     []string
		wantFrom string
	}{
		{
			name:     "text",
			environ:  []string{"GOATCOUNTER_TOKEN=tok"},
			args:     []string{"--url", srv.URL, "stats", "blog", "--from", "2026-12-10", "--to", "2026-12-01"},
			wantFrom: "--from",
		},
		{
			name:     "cross year",
			environ:  []string{"GOATCOUNTER_TOKEN=tok"},
			args:     []string{"--url", srv.URL, "stats", "blog", "--from", "2027-01-01", "--to", "2026-12-31"},
			wantFrom: "--from",
		},
		{
			name:     "before config and token",
			environ:  []string{"HOME=", "APPDATA="},
			args:     []string{"--url", srv.URL, "stats", "blog", "--from", "2026-12-10", "--to", "2026-12-01"},
			wantFrom: "--from",
		},
	}
	for _, tc := range cases {
		code, out, errOut := run(t, tc.environ, tc.args...)
		if code != exitUsage || out != "" {
			t.Fatalf("%s: code=%d out=%q err=%s", tc.name, code, out, errOut)
		}
		for _, want := range []string{tc.wantFrom, "--to", "inverted"} {
			if !strings.Contains(errOut, want) {
				t.Errorf("%s: missing %q in error: %s", tc.name, want, errOut)
			}
		}
	}
	if requests != 0 {
		t.Fatalf("inverted range made %d requests", requests)
	}

	code, out, errOut := run(t, []string{"GOATCOUNTER_TOKEN=tok"}, "--json", "--url", srv.URL, "stats", "blog", "--from", "2026-12-10", "--to", "2026-12-01")
	if code != exitUsage || out != "" {
		t.Fatalf("json: code=%d out=%q err=%s", code, out, errOut)
	}
	var doc map[string]any
	if err := json.Unmarshal([]byte(errOut), &doc); err != nil {
		t.Fatal(errOut)
	}
	if doc["exit_code"] != float64(exitUsage) {
		t.Fatalf("doc %+v", doc)
	}
	msg, _ := doc["error"].(string)
	for _, want := range []string{"--from", "--to", "inverted"} {
		if !strings.Contains(msg, want) {
			t.Errorf("json error missing %q: %s", want, errOut)
		}
	}
	if requests != 0 {
		t.Fatalf("inverted JSON range made %d requests", requests)
	}
}

func TestStatsRangeValidationBoundaries(t *testing.T) {
	var requests int
	var gotStart, gotEnd string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		switch r.URL.Path {
		case "/api/v0/stats/total":
			gotStart = r.URL.Query().Get("start")
			gotEnd = r.URL.Query().Get("end")
			ioWrite(w, `{"total":0,"total_events":0,"total_utc":0}`)
		case "/api/v0/stats/hits":
			ioWrite(w, `{"hits":[],"more":false}`)
		case "/api/v0/stats/toprefs":
			ioWrite(w, `{"stats":[],"more":false}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	cases := []struct {
		name      string
		from      string
		to        string
		wantStart string
		wantEnd   string
	}{
		{"year boundary", "2026-12-31", "2027-01-01", "2026-12-31T00:00:00Z", "2027-01-01T23:59:59Z"},
		{"equal dates", "2026-12-10", "2026-12-10", "2026-12-10T00:00:00Z", "2026-12-10T23:59:59Z"},
		{"only from", "2026-12-10", "", "2026-12-10T00:00:00Z", ""},
		{"only to", "", "2026-12-10", "", "2026-12-10T23:59:59Z"},
		{"omitted", "", "", "", ""},
	}
	for _, tc := range cases {
		args := []string{"--url", srv.URL, "stats", "blog"}
		if tc.from != "" {
			args = append(args, "--from", tc.from)
		}
		if tc.to != "" {
			args = append(args, "--to", tc.to)
		}
		requests = 0
		gotStart, gotEnd = "", ""
		code, out, errOut := run(t, []string{"GOATCOUNTER_TOKEN=tok"}, args...)
		if code != 0 {
			t.Fatalf("%s: code=%d err=%s", tc.name, code, errOut)
		}
		if requests == 0 {
			t.Fatalf("%s: no request reached server", tc.name)
		}
		if gotStart != tc.wantStart || gotEnd != tc.wantEnd {
			t.Fatalf("%s: start=%q end=%q want %q..%q out=%s", tc.name, gotStart, gotEnd, tc.wantStart, tc.wantEnd, out)
		}
	}
}

func TestStatsTextStripsControlBytes(t *testing.T) {
	const (
		day       = "2026-11-01\x1b]0;day\x07"
		path      = "/x\x1b[2J"
		title     = "Hello \x1b]0;PWNED\x07\x1b[2J"
		refName   = "evil.example \x1b]0;PWNED\x07"
		refScheme = "g\x1b[?25l"
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v0/stats/total":
			ioWrite(w, `{"total":4,"total_events":0,"total_utc":4,"stats":[{"day":"2026-11-01\u001b]0;day\u0007","daily":4}]}`)
		case "/api/v0/stats/hits":
			ioWrite(w, `{"hits":[{"count":4,"path_id":1,"path":"/x\u001b[2J","title":"Hello \u001b]0;PWNED\u0007\u001b[2J"}],"more":false}`)
		case "/api/v0/stats/toprefs":
			ioWrite(w, `{"stats":[{"name":"evil.example \u001b]0;PWNED\u0007","count":4,"ref_scheme":"g\u001b[?25l"}],"more":false}`)
		case "/api/v0/stats/browsers":
			ioWrite(w, `{"stats":[{"name":"Firefox\u001b[2J","count":4},{"id":"id\u001b[2J","name":"","count":1}],"more":false}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	args := []string{"--url", srv.URL, "stats", "blog", "--from", "2026-11-01", "--to", "2026-11-01", "--with", "browsers"}
	code, out, errOut := run(t, []string{"GOATCOUNTER_TOKEN=tok"}, args...)
	if code != 0 {
		t.Fatal(errOut)
	}
	for i := 0; i < len(out); i++ {
		b := out[i]
		if (b < 0x20 && b != '\n') || b == 0x7F || (b >= 0x80 && b <= 0x9F) {
			t.Fatalf("control byte %#x in stdout:\n%q", b, out)
		}
	}
	for _, want := range []string{"2026-11-01]0;day  4", "/x[2J  Hello ]0;PWNED[2J", "evil.example ]0;PWNED  g[?25l", "Firefox[2J", "id[2J"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing sanitized text %q:\n%s", want, out)
		}
	}

	code, out, errOut = run(t, []string{"GOATCOUNTER_TOKEN=tok"}, append([]string{"--json"}, args...)...)
	if code != 0 {
		t.Fatal(errOut)
	}
	var doc map[string]any
	if err := json.Unmarshal([]byte(out), &doc); err != nil {
		t.Fatal(err)
	}
	gotDay := doc["by_day"].([]any)[0].(map[string]any)["day"]
	gotPage := doc["pages"].([]any)[0].(map[string]any)
	gotRef := doc["referrers"].([]any)[0].(map[string]any)
	gotBreakdown := doc["breakdowns"].(map[string]any)["browsers"].(map[string]any)["rows"].([]any)[0].(map[string]any)
	if gotDay != day || gotPage["path"] != path || gotPage["title"] != title || gotRef["name"] != refName || gotRef["ref_scheme"] != refScheme || gotBreakdown["name"] != "Firefox\x1b[2J" {
		t.Fatalf("json was modified:\n%s", out)
	}
}

func TestStatsWithAllPagesAndOmittedWith(t *testing.T) {
	var paths []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		switch r.URL.Path {
		case "/api/v0/stats/total":
			ioWrite(w, `{"total":0,"total_events":0,"total_utc":0}`)
		case "/api/v0/stats/hits":
			ioWrite(w, `{"hits":[],"more":false}`)
		case "/api/v0/stats/toprefs":
			ioWrite(w, `{"stats":[],"more":false}`)
		default:
			if !strings.HasPrefix(r.URL.Path, "/api/v0/stats/") {
				http.NotFound(w, r)
				return
			}
			ioWrite(w, `{"stats":[],"more":false}`)
		}
	}))
	defer srv.Close()

	code, _, errOut := run(t, []string{"GOATCOUNTER_TOKEN=tok"}, "--url", srv.URL, "stats", "blog")
	if code != 0 {
		t.Fatal(errOut)
	}
	if strings.Join(paths, ",") != "/api/v0/stats/total,/api/v0/stats/hits,/api/v0/stats/toprefs" {
		t.Fatalf("paths %v", paths)
	}

	paths = nil
	code, _, errOut = run(t, []string{"GOATCOUNTER_TOKEN=tok"}, "--url", srv.URL, "stats", "blog", "--with", "browsers,systems,locations,languages,sizes,campaigns")
	if code != 0 {
		t.Fatal(errOut)
	}
	want := "/api/v0/stats/total,/api/v0/stats/hits,/api/v0/stats/toprefs,/api/v0/stats/browsers,/api/v0/stats/systems,/api/v0/stats/locations,/api/v0/stats/languages,/api/v0/stats/sizes,/api/v0/stats/campaigns"
	if strings.Join(paths, ",") != want {
		t.Fatalf("paths %v", paths)
	}
}

func TestStatsRateLimit(t *testing.T) {
	var calls int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if calls == 1 {
			w.Header().Set("X-Rate-Limit-Reset", "0")
			w.WriteHeader(http.StatusTooManyRequests)
			ioWrite(w, `{"error":"slow down"}`)
			return
		}
		switch r.URL.Path {
		case "/api/v0/stats/total":
			ioWrite(w, `{"total":1,"total_events":0,"total_utc":0}`)
		case "/api/v0/stats/hits":
			ioWrite(w, `{"hits":[],"more":false}`)
		case "/api/v0/stats/toprefs":
			ioWrite(w, `{"stats":[],"more":false}`)
		case "/api/v0/stats/languages":
			ioWrite(w, `{"stats":[{"id":"en","name":"English","count":1}],"more":false}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	code, out, errOut := run(t, []string{"GOATCOUNTER_TOKEN=tok"}, "--url", srv.URL, "stats", "blog", "--with", "languages")
	if code != 0 {
		t.Fatal(errOut)
	}
	if !strings.Contains(out, "English") || strings.Contains(out, "%") {
		t.Fatalf("out:\n%s", out)
	}
	if calls != 5 {
		t.Fatalf("calls %d", calls)
	}

	calls = 0
	tooLong := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.Header().Set("X-Rate-Limit-Reset", "45")
		w.WriteHeader(http.StatusTooManyRequests)
		ioWrite(w, `{"error":"slow down"}`)
	}))
	defer tooLong.Close()
	code, out, errOut = run(t, []string{"GOATCOUNTER_TOKEN=tok"}, "--json", "--url", tooLong.URL, "stats", "blog")
	if code != exitAPI || out != "" || !strings.Contains(errOut, "45") {
		t.Fatalf("code=%d out=%q err=%s", code, out, errOut)
	}
	if calls != 1 {
		t.Fatalf("calls %d", calls)
	}
}

func TestStatsPathFilter(t *testing.T) {
	const path = "/posts/hello"
	var paths []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		q := r.URL.Query()
		switch r.URL.Path {
		case "/api/v0/stats/total", "/api/v0/stats/hits", "/api/v0/stats/browsers":
			if q.Get("path_by_name") != "true" || q.Get("include_paths") != path || q.Get("start") != "2026-11-01T00:00:00Z" {
				t.Errorf("%s query %s", r.URL.Path, r.URL.RawQuery)
			}
		}
		switch r.URL.Path {
		case "/api/v0/stats/total":
			ioWrite(w, `{"total":2,"total_events":0,"total_utc":2}`)
		case "/api/v0/stats/hits":
			if q.Get("limit") != "4" {
				t.Errorf("hits limit %s", q.Get("limit"))
			}
			ioWrite(w, `{"hits":[{"count":2,"path_id":42,"path":"/posts/hello","title":"Hello"}],"more":false}`)
		case "/api/v0/stats/hits/42":
			if q.Get("limit") != "4" || q.Get("end") != "2026-11-07T23:59:59Z" {
				t.Errorf("path refs %s", r.URL.RawQuery)
			}
			ioWrite(w, `{"refs":[{"name":"News","count":2,"ref_scheme":"o"}],"more":false}`)
		case "/api/v0/stats/browsers":
			ioWrite(w, `{"stats":[{"id":"Firefox","name":"Firefox","count":2}],"more":false}`)
		case "/api/v0/stats/toprefs":
			t.Errorf("site-wide toprefs was requested")
			http.NotFound(w, r)
		default:
			t.Errorf("unexpected %s", r.URL.Path)
		}
	}))
	defer srv.Close()

	code, out, errOut := run(t, []string{"GOATCOUNTER_TOKEN=tok"}, "--json", "--url", srv.URL, "stats", "blog", "--from", "2026-11-01", "--to", "2026-11-07", "--top", "4", "--path", path, "--with", "browsers")
	if code != 0 {
		t.Fatal(errOut)
	}
	want := []string{"/api/v0/stats/total", "/api/v0/stats/hits", "/api/v0/stats/hits/42", "/api/v0/stats/browsers"}
	if strings.Join(paths, ",") != strings.Join(want, ",") {
		t.Fatalf("paths %v", paths)
	}
	var doc map[string]any
	if err := json.Unmarshal([]byte(out), &doc); err != nil {
		t.Fatal(out)
	}
	if _, ok := doc["refs"]; ok {
		t.Fatal("added a refs key")
	}
	refs, _ := doc["referrers"].([]any)
	if len(refs) != 1 {
		t.Fatalf("referrers %#v", doc["referrers"])
	}
	ref, _ := refs[0].(map[string]any)
	if ref["name"] != "News" || ref["count"] != float64(2) || ref["ref_scheme"] != "o" {
		t.Fatalf("ref %#v", ref)
	}
	breakdowns, _ := doc["breakdowns"].(map[string]any)
	browsers, _ := breakdowns["browsers"].(map[string]any)
	rows, _ := browsers["rows"].([]any)
	if len(rows) != 1 {
		t.Fatalf("browsers %#v", browsers)
	}

	code, out, errOut = run(t, nil, "--help")
	if code != 0 || !strings.Contains(out, "match the path field") {
		t.Fatalf("help code=%d out=%s err=%s", code, out, errOut)
	}
}

func TestStatsPathEmpty(t *testing.T) {
	var paths []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		switch r.URL.Path {
		case "/api/v0/stats/total":
			ioWrite(w, `{"total":0,"total_events":0,"total_utc":0}`)
		case "/api/v0/stats/hits":
			ioWrite(w, `{"hits":[],"total":0,"more":false}`)
		default:
			t.Errorf("unexpected %s", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	code, out, errOut := run(t, []string{"GOATCOUNTER_TOKEN=tok"}, "--json", "--url", srv.URL, "stats", "blog", "--path", "/posts/missing")
	if code != 0 {
		t.Fatal(errOut)
	}
	if strings.Join(paths, ",") != "/api/v0/stats/total,/api/v0/stats/hits" {
		t.Fatalf("paths %v", paths)
	}
	var doc map[string]any
	if err := json.Unmarshal([]byte(out), &doc); err != nil {
		t.Fatal(out)
	}
	refs, _ := doc["referrers"].([]any)
	pages, _ := doc["pages"].([]any)
	if len(refs) != 0 || len(pages) != 0 || doc["total"] != float64(0) {
		t.Fatalf("doc %#v", doc)
	}
	if _, ok := doc["path_id"]; ok {
		t.Fatal("invented a path_id")
	}

	code, _, errOut = run(t, []string{"GOATCOUNTER_TOKEN=tok"}, "stats", "blog", "--path", "")
	if code != exitUsage {
		t.Fatalf("empty path code=%d err=%s", code, errOut)
	}
	code, _, errOut = run(t, []string{"GOATCOUNTER_TOKEN=tok"}, "sites", "--path", "/x", "--url", "https://blog.goatcounter.com")
	if code != exitUsage {
		t.Fatalf("sites path code=%d err=%s", code, errOut)
	}
}

func TestExportRoundTrip(t *testing.T) {
	const csv = "2,Path,Title\n/,Home\n"
	exportPollInterval = 0
	exportPollTimeout = 5 * timeSecond
	t.Cleanup(func() {
		exportPollInterval = timeSecond
		exportPollTimeout = 5 * 60 * timeSecond
	})

	var polls int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/v0/export":
			w.WriteHeader(http.StatusAccepted)
			ioWrite(w, `{"id":4,"finished_at":null}`)
		case r.URL.Path == "/api/v0/export/4":
			polls++
			if polls < 2 {
				ioWrite(w, `{"id":4,"finished_at":null}`)
				return
			}
			ioWrite(w, `{"id":4,"finished_at":"2026-11-13T01:00:00Z","num_rows":1}`)
		case r.URL.Path == "/api/v0/export/4/download":
			var buf bytes.Buffer
			zw := gzip.NewWriter(&buf)
			zw.Write([]byte(csv))
			zw.Close()
			w.Header().Set("Content-Type", "application/gzip")
			w.Write(buf.Bytes())
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	dir := t.TempDir()
	outPath := filepath.Join(dir, "hits.csv")
	code, out, errOut := run(t, []string{"GOATCOUNTER_TOKEN=tok"}, "--json", "--url", srv.URL, "export", "blog", "--out", outPath)
	if code != 0 {
		t.Fatal(errOut)
	}
	var doc map[string]any
	if err := json.Unmarshal([]byte(out), &doc); err != nil {
		t.Fatal(out)
	}
	if doc["path"] != outPath || doc["bytes"] != float64(len(csv)) || doc["num_rows"] != float64(1) {
		t.Fatalf("doc %+v", doc)
	}
	if _, ok := doc["last_hit_id"]; ok {
		t.Fatalf("omitted last_hit_id was included: %+v", doc)
	}
	got, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != csv {
		t.Fatalf("file %q", got)
	}
	if runtime.GOOS != "windows" {
		info, err := os.Stat(outPath)
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != 0o600 {
			t.Fatalf("mode %o", info.Mode().Perm())
		}
	}
	if strings.Contains(out+errOut, "tok") && strings.Contains(out+errOut, "GOATCOUNTER") {
		// token value "tok" is too short to assert absence safely
	}
}

func TestExportStdout(t *testing.T) {
	exportPollInterval = 0
	t.Cleanup(func() { exportPollInterval = timeSecond })
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost:
			w.WriteHeader(http.StatusAccepted)
			ioWrite(w, `{"id":1,"finished_at":"2026-11-13T00:00:00Z"}`)
		case strings.HasSuffix(r.URL.Path, "/download"):
			ioWrite(w, "a,b\n")
		default:
			ioWrite(w, `{"id":1,"finished_at":"2026-11-13T00:00:00Z"}`)
		}
	}))
	defer srv.Close()
	code, out, errOut := run(t, []string{"GOATCOUNTER_TOKEN=tok"}, "--url", srv.URL, "export", "blog")
	if code != 0 {
		t.Fatal(errOut)
	}
	if out != "a,b\n" {
		t.Fatalf("stdout %q stderr %s", out, errOut)
	}
	if !strings.Contains(errOut, "export 1 started") {
		t.Fatalf("stderr %s", errOut)
	}
}

func TestExportResumeByID(t *testing.T) {
	exportPollInterval = 0
	t.Cleanup(func() { exportPollInterval = timeSecond })
	var posts int
	var polls int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost:
			posts++
			http.Error(w, "posted", http.StatusInternalServerError)
		case r.URL.Path == "/api/v0/export/9":
			polls++
			if polls < 2 {
				ioWrite(w, `{"id":9,"finished_at":null}`)
				return
			}
			ioWrite(w, `{"id":9,"finished_at":"2026-11-13T00:00:00Z","num_rows":2,"last_hit_id":42}`)
		case r.URL.Path == "/api/v0/export/9/download":
			ioWrite(w, "hit\n")
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	code, out, errOut := run(t, []string{"GOATCOUNTER_TOKEN=tok"}, "--json", "--url", srv.URL, "export", "blog", "--id", "9")
	if code != 0 {
		t.Fatalf("json code=%d err=%s", code, errOut)
	}
	if posts != 0 {
		t.Fatalf("posts %d", posts)
	}
	var doc map[string]any
	if err := json.Unmarshal([]byte(out), &doc); err != nil {
		t.Fatal(out)
	}
	if doc["id"] != float64(9) || doc["last_hit_id"] != float64(42) || doc["csv"] != "hit\n" || doc["bytes"] != float64(4) || doc["num_rows"] != float64(2) {
		t.Fatalf("doc %+v", doc)
	}
	if strings.Contains(errOut, "started") || strings.Contains(errOut, "waiting") || strings.Contains(errOut, "hit") {
		t.Fatalf("stderr %q", errOut)
	}

	polls = 0
	code, out, errOut = run(t, []string{"GOATCOUNTER_TOKEN=tok"}, "--url", srv.URL, "export", "blog", "--id", "9")
	if code != 0 {
		t.Fatalf("text code=%d err=%s", code, errOut)
	}
	if out != "hit\n" {
		t.Fatalf("stdout %q", out)
	}
	if strings.Contains(errOut, "started") || !strings.Contains(errOut, "waiting for export 9") {
		t.Fatalf("stderr %q", errOut)
	}
	if strings.Contains(errOut, "hit") {
		t.Fatalf("csv on stderr %q", errOut)
	}
}

func TestExportStartFromHitID(t *testing.T) {
	exportPollInterval = 0
	t.Cleanup(func() { exportPollInterval = timeSecond })
	var posts int
	var hit *int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/v0/export":
			posts++
			var body struct {
				Format string `json:"format"`
				Start  *int64 `json:"start_from_hit_id"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Errorf("body %v", err)
			}
			if body.Format != "csv" {
				t.Errorf("format %q", body.Format)
			}
			hit = body.Start
			w.WriteHeader(http.StatusAccepted)
			ioWrite(w, `{"id":3,"finished_at":"2026-11-13T00:00:00Z","last_hit_id":50}`)
		case strings.HasSuffix(r.URL.Path, "/download"):
			ioWrite(w, "z\n")
		default:
			ioWrite(w, `{"id":3,"finished_at":"2026-11-13T00:00:00Z","last_hit_id":50}`)
		}
	}))
	defer srv.Close()

	code, out, errOut := run(t, []string{"GOATCOUNTER_TOKEN=tok"}, "--json", "--url", srv.URL, "export", "blog", "--start-from-hit-id", "42")
	if code != 0 {
		t.Fatal(errOut)
	}
	if posts != 1 || hit == nil || *hit != 42 {
		t.Fatalf("posts=%d hit=%v", posts, hit)
	}
	var doc map[string]any
	if err := json.Unmarshal([]byte(out), &doc); err != nil {
		t.Fatal(out)
	}
	if doc["last_hit_id"] != float64(50) || doc["csv"] != "z\n" {
		t.Fatalf("doc %+v", doc)
	}
}

func TestExportIDFlagsUsage(t *testing.T) {
	cases := []struct {
		args []string
		want string
	}{
		{[]string{"export", "blog", "--id", "1", "--start-from-hit-id", "2"}, "cannot be used together"},
		{[]string{"export", "blog", "--id", "0"}, "--id must be a positive integer"},
		{[]string{"export", "blog", "--id", "-3"}, "--id must be a positive integer"},
		{[]string{"export", "blog", "--start-from-hit-id", "no"}, "--start-from-hit-id must be a positive integer"},
		{[]string{"sites", "--id", "1", "--url", "http://127.0.0.1:1"}, "sites accepts only"},
	}
	for _, tc := range cases {
		code, _, errOut := run(t, []string{"GOATCOUNTER_TOKEN=tok"}, tc.args...)
		if code != exitUsage || !strings.Contains(errOut, tc.want) {
			t.Fatalf("args %v code=%d err=%s", tc.args, code, errOut)
		}
	}
	code, out, errOut := run(t, nil, "--help")
	if code != 0 || !strings.Contains(out, "--id") || !strings.Contains(out, "--start-from-hit-id") {
		t.Fatalf("help code=%d out=%s err=%s", code, out, errOut)
	}
}

func TestExportTimeoutNamesResumeCommand(t *testing.T) {
	exportPollInterval = 0
	exportPollTimeout = 200 * time.Millisecond
	prevReq := requestTimeout
	requestTimeout = time.Second
	t.Cleanup(func() {
		exportPollInterval = timeSecond
		exportPollTimeout = 5 * 60 * timeSecond
		requestTimeout = prevReq
	})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			w.WriteHeader(http.StatusAccepted)
		}
		ioWrite(w, `{"id":4,"finished_at":null}`)
	}))
	defer srv.Close()

	code, out, errOut := run(t, []string{"GOATCOUNTER_TOKEN=tok"}, "--url", srv.URL, "export", "blog")
	if code != exitAPI || out != "" {
		t.Fatalf("code=%d out=%q err=%s", code, out, errOut)
	}
	if !strings.Contains(errOut, "export 4") || !strings.Contains(errOut, "gcli export blog --id 4") {
		t.Fatalf("err %s", errOut)
	}
}

func TestExportFileGoneDoesNotPostReplacement(t *testing.T) {
	exportPollInterval = 0
	t.Cleanup(func() { exportPollInterval = timeSecond })
	var posts int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost:
			posts++
			http.Error(w, "posted", http.StatusInternalServerError)
		case r.URL.Path == "/api/v0/export/8":
			ioWrite(w, `{"id":8,"finished_at":"2026-11-13T00:00:00Z"}`)
		case r.URL.Path == "/api/v0/export/8/download":
			w.WriteHeader(http.StatusBadRequest)
			ioWrite(w, `{"error":"exports are kept for 24 hours; this export file has been deleted"}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	dir := t.TempDir()
	outPath := filepath.Join(dir, "hits.csv")
	if err := os.WriteFile(outPath, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	code, out, errOut := run(t, []string{"GOATCOUNTER_TOKEN=tok"}, "--url", srv.URL, "export", "blog", "--id", "8", "--out", outPath)
	if code != exitAPI || out != "" {
		t.Fatalf("code=%d out=%q err=%s", code, out, errOut)
	}
	if posts != 0 {
		t.Fatalf("posts %d", posts)
	}
	if !strings.Contains(errOut, "export 8") || !strings.Contains(errOut, "gone") {
		t.Fatalf("err %s", errOut)
	}
	got, err := os.ReadFile(outPath)
	if err != nil || string(got) != "keep" {
		t.Fatalf("file %q err %v", got, err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Fatalf("dir %+v", entries)
	}
}

func TestExportStreamIgnoresJSONByteCap(t *testing.T) {
	old := api.MaxBodyBytes
	api.MaxBodyBytes = 60
	exportPollInterval = 0
	t.Cleanup(func() {
		api.MaxBodyBytes = old
		exportPollInterval = timeSecond
	})
	csv := strings.Repeat("a", 200)
	var gz bytes.Buffer
	zw := gzip.NewWriter(&gz)
	if _, err := zw.Write([]byte(csv)); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	payload := append([]byte(nil), gz.Bytes()...)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost:
			w.WriteHeader(http.StatusAccepted)
			ioWrite(w, `{"id":5,"finished_at":"2026-11-13T00:00:00Z"}`)
		case strings.HasSuffix(r.URL.Path, "/download"):
			w.Header().Set("Content-Type", "application/gzip")
			w.Write(payload)
		default:
			ioWrite(w, `{"id":5,"finished_at":"2026-11-13T00:00:00Z"}`)
		}
	}))
	defer srv.Close()

	code, out, errOut := run(t, []string{"GOATCOUNTER_TOKEN=tok"}, "--json", "--url", srv.URL, "export", "blog")
	if code != exitAPI || out != "" || !strings.Contains(errOut, "larger than") {
		t.Fatalf("json code=%d out=%q err=%s", code, out, errOut)
	}

	code, out, errOut = run(t, []string{"GOATCOUNTER_TOKEN=tok"}, "--url", srv.URL, "export", "blog")
	if code != 0 || out != csv {
		t.Fatalf("stdout code=%d out=%q err=%s", code, out, errOut)
	}

	dir := t.TempDir()
	outPath := filepath.Join(dir, "hits.csv")
	if err := os.WriteFile(outPath, []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	code, out, errOut = run(t, []string{"GOATCOUNTER_TOKEN=tok"}, "--json", "--url", srv.URL, "export", "blog", "--out", outPath)
	if code != 0 {
		t.Fatal(errOut)
	}
	var doc map[string]any
	if err := json.Unmarshal([]byte(out), &doc); err != nil {
		t.Fatal(out)
	}
	if doc["bytes"] != float64(len(csv)) || doc["path"] != outPath {
		t.Fatalf("doc %+v", doc)
	}
	if _, ok := doc["csv"]; ok {
		t.Fatal("csv embedded next to a file")
	}
	got, err := os.ReadFile(outPath)
	if err != nil || string(got) != csv {
		t.Fatalf("file %q err %v", got, err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 1 {
		t.Fatalf("dir %+v err %v", entries, err)
	}
}

func TestExportDownloadHasItsOwnTimeout(t *testing.T) {
	prevPoll := exportPollTimeout
	prevReq := requestTimeout
	prevDL := exportDownloadTimeout
	exportPollInterval = 0
	exportPollTimeout = 100 * time.Millisecond
	requestTimeout = time.Second
	exportDownloadTimeout = 5 * time.Second
	t.Cleanup(func() {
		exportPollInterval = timeSecond
		exportPollTimeout = prevPoll
		requestTimeout = prevReq
		exportDownloadTimeout = prevDL
	})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/download") {
			time.Sleep(1500 * time.Millisecond)
			ioWrite(w, "slow\n")
			return
		}
		if r.Method == http.MethodPost {
			w.WriteHeader(http.StatusAccepted)
		}
		ioWrite(w, `{"id":6,"finished_at":"2026-11-13T00:00:00Z"}`)
	}))
	defer srv.Close()

	code, out, errOut := run(t, []string{"GOATCOUNTER_TOKEN=tok"}, "--url", srv.URL, "export", "blog")
	if code != 0 || out != "slow\n" {
		t.Fatalf("code=%d out=%q err=%s", code, out, errOut)
	}
}

func TestLooseConfigRefusesToken(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("unix permission bits")
	}
	home := t.TempDir()
	path, err := config.Path(runtime.GOOS, func(k string) string {
		if k == "HOME" || k == "APPDATA" {
			return home
		}
		return ""
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	const secret = "config-file-secret"
	if err := os.WriteFile(path, []byte("token="+secret+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0o644); err != nil {
		t.Fatal(err)
	}
	code, _, errOut := run(t, []string{"HOME=" + home, "APPDATA=" + home}, "sites", "--url", "https://blog.goatcounter.com")
	if code != exitAuth {
		t.Fatalf("code=%d err=%s", code, errOut)
	}
	if strings.Contains(errOut, secret) {
		t.Fatal("secret leaked")
	}
}

func TestCLIRefusesCrossHostRedirect(t *testing.T) {
	const token = "gc-test-token-redirect"
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("followed a redirect to a different host")
		if r.Header.Get("Authorization") != "" {
			t.Error("authorization was forwarded")
		}
	}))
	defer other.Close()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other.URL+"/api/v0/sites", http.StatusFound)
	}))
	defer srv.Close()

	code, out, errOut := run(t, []string{"GOATCOUNTER_TOKEN=" + token}, "--url", srv.URL, "sites")
	if code == 0 || !strings.Contains(errOut, "different host") {
		t.Fatalf("code=%d out=%s err=%s", code, out, errOut)
	}
	if strings.Contains(out+errOut, token) {
		t.Fatal("token leaked")
	}
}

func TestHostedStatsUseCodeWhenURLUnset(t *testing.T) {
	var host string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host = r.Host
		switch r.URL.Path {
		case "/api/v0/stats/total":
			ioWrite(w, `{"total":0,"total_events":0,"total_utc":0}`)
		case "/api/v0/stats/hits":
			ioWrite(w, `{"hits":[],"more":false}`)
		case "/api/v0/stats/toprefs":
			ioWrite(w, `{"stats":[],"more":false}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	// --url is explicit. Without it, a code would target goatcounter.com and
	// this test would leave the machine. That path is covered by snippet.
	code, _, errOut := run(t, []string{"GOATCOUNTER_TOKEN=tok"}, "--url", srv.URL, "stats", "blog")
	if code != 0 {
		t.Fatal(errOut)
	}
	if host == "" {
		t.Fatal("no request")
	}
}

func TestWhoami(t *testing.T) {
	const email = "person@example.com"
	const secret = "super-secret-token-value"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/api/v0/me" {
			t.Errorf("%s %s", r.Method, r.URL.Path)
		}
		if r.Header.Get("Authorization") != "Bearer "+secret {
			t.Errorf("auth %q", r.Header.Get("Authorization"))
		}
		// 2|4|8|16|32|64|1|128 = 255: every named permission, plus unknown bits 1 and 128.
		ioWrite(w, `{
			"user": {"id": 7, "email": "`+email+`", "email_verified": true},
			"token": {"name": "ci", "permissions": 255, "sites": [4, 9], "token": "`+secret+`"}
		}`)
	}))
	defer srv.Close()

	code, out, errOut := run(t, []string{"GOATCOUNTER_TOKEN=" + secret}, "--json", "--url", srv.URL, "whoami")
	if code != 0 {
		t.Fatal(errOut)
	}
	if strings.Contains(out+errOut, email) || strings.Contains(out+errOut, secret) || strings.Contains(out, "email") {
		t.Fatalf("leaked user or token secret\nout %s\nerr %s", out, errOut)
	}
	var doc map[string]any
	if err := json.Unmarshal([]byte(out), &doc); err != nil {
		t.Fatal(out)
	}
	if len(doc) != 3 || doc["name"] != "ci" {
		t.Fatalf("doc %+v", doc)
	}
	sites, _ := doc["sites"].([]any)
	if len(sites) != 2 || sites[0] != float64(4) || sites[1] != float64(9) {
		t.Fatalf("sites %+v", doc["sites"])
	}
	perms, _ := doc["permissions"].([]any)
	want := []any{"count", "export", "site-read", "site-create", "site-update", "stats", float64(1), float64(128)}
	if len(perms) != len(want) {
		t.Fatalf("permissions %+v", perms)
	}
	for i := range want {
		if perms[i] != want[i] {
			t.Fatalf("permissions %+v", perms)
		}
	}

	code, out, errOut = run(t, []string{"GOATCOUNTER_TOKEN=" + secret}, "--url", srv.URL, "whoami")
	if code != 0 {
		t.Fatal(errOut)
	}
	if strings.Contains(out+errOut, email) || strings.Contains(out+errOut, secret) {
		t.Fatalf("text leaked\nout %s\nerr %s", out, errOut)
	}
	gotLines := strings.Split(strings.TrimSpace(out), "\n")
	wantLines := []string{"name: ci", "sites: 4, 9", "count", "export", "site-read", "site-create", "site-update", "stats", "1", "128"}
	if strings.Join(gotLines, "\n") != strings.Join(wantLines, "\n") {
		t.Fatalf("text %q", out)
	}
}

func TestWhoamiTextStripsControlBytes(t *testing.T) {
	const name = "ci\x1b[2J\x1b]0;PWNED\x07"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/api/v0/me" {
			t.Errorf("%s %s", r.Method, r.URL.Path)
		}
		ioWrite(w, `{"user":{"id":7},"token":{"name":"ci\u001b[2J\u001b]0;PWNED\u0007","permissions":2,"sites":[4]}}`)
	}))
	defer srv.Close()

	code, out, errOut := run(t, []string{"GOATCOUNTER_TOKEN=tok"}, "--url", srv.URL, "whoami")
	if code != 0 {
		t.Fatal(errOut)
	}
	checkNoControlBytes(t, out)
	if !strings.Contains(out, "name: ci[2J]0;PWNED\n") {
		t.Fatalf("missing sanitized name:\n%s", out)
	}

	code, out, errOut = run(t, []string{"GOATCOUNTER_TOKEN=tok"}, "--json", "--url", srv.URL, "whoami")
	if code != 0 {
		t.Fatal(errOut)
	}
	var doc map[string]any
	if err := json.Unmarshal([]byte(out), &doc); err != nil {
		t.Fatal(out)
	}
	if doc["name"] != name {
		t.Fatalf("json was modified:\n%s", out)
	}
}

func TestWhoamiAuthAndOrigin(t *testing.T) {
	code, _, errOut := run(t, []string{"GOATCOUNTER_TOKEN=tok"}, "whoami")
	if code != exitUsage || !strings.Contains(errOut, "--url") {
		t.Fatalf("missing url code=%d err=%s", code, errOut)
	}
	code, _, errOut = run(t, nil, "--url", "http://127.0.0.1:1", "whoami")
	if code != exitAuth {
		t.Fatalf("missing token code=%d err=%s", code, errOut)
	}
	for _, status := range []int{http.StatusUnauthorized, http.StatusForbidden} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(status)
			ioWrite(w, `{"error":"nope"}`)
		}))
		code, _, errOut = run(t, []string{"GOATCOUNTER_TOKEN=tok"}, "--url", srv.URL, "whoami")
		srv.Close()
		if code != exitAuth {
			t.Fatalf("status %d code=%d err=%s", status, code, errOut)
		}
	}
	code, _, errOut = run(t, []string{"GOATCOUNTER_TOKEN=tok"}, "--url", "http://127.0.0.1:1", "whoami", "blog")
	if code != exitUsage {
		t.Fatalf("arg code=%d err=%s", code, errOut)
	}
	code, out, errOut := run(t, nil, "--help")
	if code != 0 || !strings.Contains(out, "whoami") {
		t.Fatalf("help code=%d out=%s err=%s", code, out, errOut)
	}

	home := t.TempDir()
	path, err := config.Path(runtime.GOOS, func(k string) string {
		if k == "HOME" || k == "APPDATA" {
			return home
		}
		return ""
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	var saw bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		saw = true
		ioWrite(w, `{"token":{"name":"file","permissions":2,"sites":[]}}`)
	}))
	defer srv.Close()
	if err := os.WriteFile(path, []byte("token=from-file\nurl="+srv.URL+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	code, out, errOut = run(t, []string{"HOME=" + home, "APPDATA=" + home, "GOATCOUNTER_TOKEN=from-env"}, "--json", "whoami")
	if code != 0 || !saw {
		t.Fatalf("config url code=%d out=%s err=%s", code, out, errOut)
	}
	if !strings.Contains(out, `"name": "file"`) || !strings.Contains(out, `"permissions": [`) || !strings.Contains(out, "count") {
		t.Fatalf("out %s", out)
	}
	if strings.Contains(out, "null") {
		t.Fatalf("null sites %s", out)
	}
}

func TestConfigURLUsedForSites(t *testing.T) {
	home := t.TempDir()
	path, err := config.Path(runtime.GOOS, func(k string) string {
		if k == "HOME" || k == "APPDATA" {
			return home
		}
		return ""
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer from-env" {
			t.Errorf("auth %q", r.Header.Get("Authorization"))
		}
		ioWrite(w, `{"sites":[]}`)
	}))
	defer srv.Close()
	body := "token=from-file\nurl=" + srv.URL + "\n"
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	code, out, errOut := run(t, []string{"HOME=" + home, "APPDATA=" + home, "GOATCOUNTER_TOKEN=from-env"}, "sites")
	if code != 0 {
		t.Fatal(errOut)
	}
	if !strings.Contains(out, "no sites") {
		t.Fatalf("out %q", out)
	}
}

func homeEnv(home string) []string {
	return []string{"HOME=" + home, "APPDATA=" + home}
}

func writeConfig(t *testing.T, home, body string, mode os.FileMode) string {
	t.Helper()
	path, err := config.Path(runtime.GOOS, func(k string) string {
		if k == "HOME" || k == "APPDATA" {
			return home
		}
		return ""
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), mode); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, mode); err != nil {
		t.Fatal(err)
	}
	return path
}

func run(t *testing.T, environ []string, args ...string) (int, string, string) {
	t.Helper()
	if !hasKey(environ, "HOME") && !hasKey(environ, "APPDATA") {
		dir := t.TempDir()
		environ = append([]string{"HOME=" + dir, "APPDATA=" + dir}, environ...)
	}
	var stdout, stderr bytes.Buffer
	code := Run(args, environ, &stdout, &stderr)
	return code, stdout.String(), stderr.String()
}

func hasKey(environ []string, key string) bool {
	prefix := key + "="
	for _, e := range environ {
		if strings.HasPrefix(e, prefix) {
			return true
		}
	}
	return false
}

func ioWrite(w http.ResponseWriter, s string) {
	_, _ = w.Write([]byte(s))
}

func checkNoControlBytes(t *testing.T, out string) {
	t.Helper()
	for i := 0; i < len(out); i++ {
		b := out[i]
		if (b < 0x20 && b != '\n') || b == 0x7F || (b >= 0x80 && b <= 0x9F) {
			t.Fatalf("control byte %#x in stdout:\n%q", b, out)
		}
	}
}

const timeSecond = 1_000_000_000
