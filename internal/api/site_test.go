package api

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestGetSite(t *testing.T) {
	const token = "tok-get-site"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Errorf("method %s", r.Method)
		}
		if r.URL.Path != "/api/v0/sites/7" || r.URL.RawQuery != "" {
			t.Errorf("url %s?%s", r.URL.Path, r.URL.RawQuery)
		}
		if r.Header.Get("Authorization") != "Bearer "+token {
			t.Errorf("auth %q", r.Header.Get("Authorization"))
		}
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"id":7,"parent":3,"code":"blog","cname":"stats.example.com","link_domain":"https://example.com","received_data":true}`)
	}))
	defer srv.Close()

	site, err := (&Client{HTTP: srv.Client()}).GetSite(context.Background(), srv.URL, token, 7)
	if err != nil {
		t.Fatal(err)
	}
	if site.ID != 7 || site.Parent == nil || *site.Parent != 3 || site.Code != "blog" || site.Cname == nil || *site.Cname != "stats.example.com" || site.LinkDomain != "https://example.com" || !site.ReceivedData {
		t.Fatalf("site: %+v", site)
	}
}

func TestGetSiteAuthError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Errorf("method %s", r.Method)
		}
		w.WriteHeader(http.StatusForbidden)
		io.WriteString(w, `{"error":"no site-read"}`)
	}))
	defer srv.Close()

	_, err := (&Client{HTTP: srv.Client()}).GetSite(context.Background(), srv.URL, "tok", 7)
	var se *StatusError
	if !asStatus(err, &se) || se.Status != http.StatusForbidden {
		t.Fatalf("err %#v", err)
	}
}

func TestUpdateSitePATCHOnlyLinkDomain(t *testing.T) {
	const token = "tok-update-site"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost || r.Method == http.MethodPut {
			t.Fatalf("site update used %s", r.Method)
		}
		if r.Method != http.MethodPatch {
			t.Errorf("method %s", r.Method)
		}
		if r.URL.Path != "/api/v0/sites/7" || r.URL.RawQuery != "" {
			t.Errorf("url %s?%s", r.URL.Path, r.URL.RawQuery)
		}
		if r.Header.Get("Authorization") != "Bearer "+token {
			t.Errorf("auth %q", r.Header.Get("Authorization"))
		}
		var body map[string]json.RawMessage
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		if len(body) != 1 {
			t.Fatalf("body keys %v", body)
		}
		var link string
		if err := json.Unmarshal(body["link_domain"], &link); err != nil {
			t.Fatal(err)
		}
		if link != "https://new.example" {
			t.Fatalf("link_domain %q", link)
		}
		for _, key := range []string{"code", "cname", "settings", "parent"} {
			if _, ok := body[key]; ok {
				t.Fatalf("unexpected key %q in body", key)
			}
		}
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"id":7,"parent":3,"code":"blog","cname":"stats.example.com","link_domain":"https://new.example","received_data":true}`)
	}))
	defer srv.Close()

	site, err := (&Client{HTTP: srv.Client()}).UpdateSite(context.Background(), srv.URL, token, 7, "https://new.example")
	if err != nil {
		t.Fatal(err)
	}
	if site.ID != 7 || site.LinkDomain != "https://new.example" || site.Code != "blog" {
		t.Fatalf("site: %+v", site)
	}
}

func TestUpdateSiteRetries429(t *testing.T) {
	prev := rateLimitMissingWait
	rateLimitMissingWait = 0
	t.Cleanup(func() { rateLimitMissingWait = prev })

	var calls int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPatch {
			t.Fatalf("method %s", r.Method)
		}
		var body map[string]json.RawMessage
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		if len(body) != 1 || string(body["link_domain"]) != `"https://new.example"` {
			t.Fatalf("retry body %v", body)
		}
		calls++
		if calls == 1 {
			w.Header().Set("X-Rate-Limit-Reset", "0")
			w.WriteHeader(http.StatusTooManyRequests)
			io.WriteString(w, `{"error":"slow down"}`)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"id":7,"link_domain":"https://new.example"}`)
	}))
	defer srv.Close()

	site, err := (&Client{HTTP: srv.Client()}).UpdateSite(context.Background(), srv.URL, "tok", 7, "https://new.example")
	if err != nil {
		t.Fatal(err)
	}
	if calls != 2 || site.ID != 7 || site.LinkDomain != "https://new.example" {
		t.Fatalf("calls=%d site=%+v", calls, site)
	}
}
