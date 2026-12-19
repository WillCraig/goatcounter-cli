package api

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
)

func TestPathsQuery(t *testing.T) {
	const token = "tok-paths"
	var seen []url.Values
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Errorf("method %s", r.Method)
		}
		if r.URL.Path != "/api/v0/paths" {
			t.Errorf("path %s", r.URL.Path)
		}
		if r.Header.Get("Authorization") != "Bearer "+token {
			t.Errorf("auth %q", r.Header.Get("Authorization"))
		}
		seen = append(seen, r.URL.Query())
		w.Header().Set("Content-Type", "application/json")
		if len(seen) == 1 {
			io.WriteString(w, `{"paths":[{"id":1,"path":"/","title":"Home","event":false},{"id":2,"path":"/go","title":"","event":true}],"more":true}`)
			return
		}
		io.WriteString(w, `{"paths":[{"id":3,"path":"/next","title":"Next","event":false}],"more":false}`)
	}))
	defer srv.Close()

	c := &Client{HTTP: srv.Client()}
	ctx := context.Background()
	page, err := c.Paths(ctx, srv.URL, token, 200, 0)
	if err != nil {
		t.Fatal(err)
	}
	if !page.More || len(page.Paths) != 2 || page.Paths[0].ID != 1 || page.Paths[0].Path != "/" || page.Paths[0].Title != "Home" || page.Paths[0].Event || page.Paths[1].ID != 2 || !page.Paths[1].Event {
		t.Fatalf("page %+v", page)
	}
	next, err := c.Paths(ctx, srv.URL, token, 200, 2)
	if err != nil {
		t.Fatal(err)
	}
	if next.More || len(next.Paths) != 1 || next.Paths[0].ID != 3 || next.Paths[0].Path != "/next" {
		t.Fatalf("next %+v", next)
	}
	if len(seen) != 2 {
		t.Fatalf("requests %d", len(seen))
	}
	if seen[0].Get("limit") != "200" || seen[0].Has("after") {
		t.Fatalf("first query %s", seen[0].Encode())
	}
	if seen[1].Get("limit") != "200" || seen[1].Get("after") != "2" {
		t.Fatalf("second query %s", seen[1].Encode())
	}
}

func TestPathsEmptySlice(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"more":false}`)
	}))
	defer srv.Close()

	page, err := (&Client{HTTP: srv.Client()}).Paths(context.Background(), srv.URL, "tok", 200, 0)
	if err != nil {
		t.Fatal(err)
	}
	if page.Paths == nil || len(page.Paths) != 0 || page.More {
		t.Fatalf("page %+v", page)
	}
}
