// Package api is a small GoatCounter API v0 client.
package api

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// rateLimitMissingWait is how long to sleep on HTTP 429 when
// X-Rate-Limit-Reset is absent. Tests shorten it.
var rateLimitMissingWait = time.Second

const rateLimitMaxReset = 30

// MaxBodyBytes is the cap for a JSON API body and for a CSV embedded in
// --json. A streamed export download does not use it. Tests may lower it.
var MaxBodyBytes int64 = 32 << 20

const defaultUserAgent = "gcli"

// StatusError is an HTTP response that is not a successful API call.
type StatusError struct {
	Status int
	Method string
	Path   string
	Msg    string
}

func (e *StatusError) Error() string {
	if e.Msg == "" {
		return fmt.Sprintf("%s %s: HTTP %d", e.Method, e.Path, e.Status)
	}
	return fmt.Sprintf("%s %s: %s", e.Method, e.Path, e.Msg)
}

// Site is the subset of goatcounter.Site this CLI uses.
type Site struct {
	ID           int64   `json:"id"`
	Parent       *int64  `json:"parent"`
	Code         string  `json:"code"`
	Cname        *string `json:"cname"`
	LinkDomain   string  `json:"link_domain"`
	ReceivedData bool    `json:"received_data"`
}

// Path is one row from GET /api/v0/paths.
type Path struct {
	ID    int64  `json:"id"`
	Path  string `json:"path"`
	Title string `json:"title"`
	Event bool   `json:"event"`
}

// PathsPage is the /api/v0/paths payload the CLI keeps.
type PathsPage struct {
	Paths []Path `json:"paths"`
	More  bool   `json:"more"`
}

// DayStat is one element of the stats array on totals and hits.
// Day is kept exactly as the API sent it.
type DayStat struct {
	Day     string `json:"day"`
	Hourly  []int  `json:"hourly,omitempty"`
	Daily   int    `json:"daily"`
	Weekly  int    `json:"weekly,omitempty"`
	Monthly int    `json:"monthly,omitempty"`
}

// Hit is one row from /api/v0/stats/hits.
type Hit struct {
	Count  int       `json:"count"`
	PathID int64     `json:"path_id"`
	Path   string    `json:"path"`
	Event  bool      `json:"event"`
	Title  string    `json:"title"`
	Max    int       `json:"max"`
	Stats  []DayStat `json:"stats"`
}

// Ref is one row from /api/v0/stats/toprefs.
type Ref struct {
	Name      string `json:"name"`
	Count     int    `json:"count"`
	RefScheme string `json:"ref_scheme"`
}

// Total is the /api/v0/stats/total payload the CLI keeps.
type Total struct {
	Total       int       `json:"total"`
	TotalEvents int       `json:"total_events"`
	TotalUTC    int       `json:"total_utc"`
	Stats       []DayStat `json:"stats"`
}

// HitsPage is the /api/v0/stats/hits payload the CLI keeps.
type HitsPage struct {
	Hits  []Hit `json:"hits"`
	Total int   `json:"total"`
	More  bool  `json:"more"`
}

// RefsPage is the /api/v0/stats/toprefs payload the CLI keeps.
type RefsPage struct {
	Stats []Ref `json:"stats"`
	More  bool  `json:"more"`
}

// HitStat is one row from /api/v0/stats/{page}.
type HitStat struct {
	ID    string `json:"id,omitempty"`
	Name  string `json:"name"`
	Count int    `json:"count"`
}

// StatPage is the /api/v0/stats/{page} payload the CLI keeps.
type StatPage struct {
	Stats []HitStat `json:"stats"`
	More  bool      `json:"more"`
}

// Export is the export object returned by the API.
type Export struct {
	ID         int64   `json:"id"`
	Format     string  `json:"format"`
	FinishedAt *string `json:"finished_at"`
	Error      *string `json:"error"`
	NumRows    *int    `json:"num_rows"`
	LastHitID  *int64  `json:"last_hit_id"`
}

// Client talks to one GoatCounter API base URL per call.
type Client struct {
	HTTP      *http.Client
	UserAgent string
}

func (c *Client) http() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return &http.Client{
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 5 {
				return errors.New("stopped after 5 redirects")
			}
			if req.URL.Host != via[0].URL.Host {
				return errors.New("refusing to follow a redirect to a different host")
			}
			return nil
		},
	}
}

func (c *Client) userAgent() string {
	if c.UserAgent != "" {
		return c.UserAgent
	}
	return defaultUserAgent
}

// ListSites calls GET /api/v0/sites.
func (c *Client) ListSites(ctx context.Context, base, token string) ([]Site, error) {
	var out struct {
		Sites []Site `json:"sites"`
	}
	if err := c.getJSON(ctx, base, token, "/api/v0/sites", nil, &out); err != nil {
		return nil, err
	}
	if out.Sites == nil {
		out.Sites = []Site{}
	}
	return out.Sites, nil
}

// Paths calls GET /api/v0/paths. limit is sent when positive and after is
// sent only when positive, so the first page omits after.
func (c *Client) Paths(ctx context.Context, base, token string, limit int, after int64) (PathsPage, error) {
	q := url.Values{}
	if limit > 0 {
		q.Set("limit", strconv.Itoa(limit))
	}
	if after > 0 {
		q.Set("after", strconv.FormatInt(after, 10))
	}
	var out PathsPage
	if err := c.getJSON(ctx, base, token, "/api/v0/paths", q, &out); err != nil {
		return PathsPage{}, err
	}
	if out.Paths == nil {
		out.Paths = []Path{}
	}
	return out, nil
}

// TokenInfo is the API token returned by GET /api/v0/me.
// The user object, including email, is not kept.
type TokenInfo struct {
	Name        string  `json:"name"`
	Permissions uint64  `json:"permissions"`
	Sites       []int64 `json:"sites"`
}

// Me calls GET /api/v0/me and returns the token name, permission bitfield, and site ids.
func (c *Client) Me(ctx context.Context, base, token string) (TokenInfo, error) {
	var out struct {
		Token TokenInfo `json:"token"`
	}
	if err := c.getJSON(ctx, base, token, "/api/v0/me", nil, &out); err != nil {
		return TokenInfo{}, err
	}
	if out.Token.Sites == nil {
		out.Token.Sites = []int64{}
	}
	return out.Token, nil
}

// CreateSite calls PUT /api/v0/sites.
func (c *Client) CreateSite(ctx context.Context, base, token, code, linkDomain string) (Site, error) {
	body := map[string]string{"code": code}
	if linkDomain != "" {
		body["link_domain"] = linkDomain
	}
	var site Site
	if err := c.sendJSON(ctx, http.MethodPut, base, token, "/api/v0/sites", nil, body, &site, http.StatusOK); err != nil {
		return Site{}, err
	}
	return site, nil
}

// GetSite calls GET /api/v0/sites/{id}.
func (c *Client) GetSite(ctx context.Context, base, token string, id int64) (Site, error) {
	var site Site
	path := "/api/v0/sites/" + strconv.FormatInt(id, 10)
	if err := c.getJSON(ctx, base, token, path, nil, &site); err != nil {
		return Site{}, err
	}
	return site, nil
}

// UpdateSite calls PATCH /api/v0/sites/{id} with only link_domain set.
// PATCH updates just the fields sent; it never replaces the site with
// POST or PUT, which would blank omitted fields.
func (c *Client) UpdateSite(ctx context.Context, base, token string, id int64, linkDomain string) (Site, error) {
	body := struct {
		LinkDomain string `json:"link_domain"`
	}{LinkDomain: linkDomain}
	var site Site
	path := "/api/v0/sites/" + strconv.FormatInt(id, 10)
	if err := c.sendJSON(ctx, http.MethodPatch, base, token, path, nil, body, &site, http.StatusOK); err != nil {
		return Site{}, err
	}
	return site, nil
}

// Total calls GET /api/v0/stats/total.
// path, when set, is sent unchanged as include_paths with path_by_name.
func (c *Client) Total(ctx context.Context, base, token, start, end, path string) (Total, error) {
	q := url.Values{}
	setRange(q, start, end)
	setPath(q, path)
	var out Total
	if err := c.getJSON(ctx, base, token, "/api/v0/stats/total", q, &out); err != nil {
		return Total{}, err
	}
	return out, nil
}

// Hits calls GET /api/v0/stats/hits.
// exclude is sent as comma-separated path IDs in exclude_paths.
func (c *Client) Hits(ctx context.Context, base, token, start, end string, limit int, path string, exclude []int64) (HitsPage, error) {
	q := url.Values{}
	setRange(q, start, end)
	setPath(q, path)
	if limit > 0 {
		q.Set("limit", strconv.Itoa(limit))
	}
	setIDs(q, "exclude_paths", exclude)
	var out HitsPage
	if err := c.getJSON(ctx, base, token, "/api/v0/stats/hits", q, &out); err != nil {
		return HitsPage{}, err
	}
	if out.Hits == nil {
		out.Hits = []Hit{}
	}
	return out, nil
}

// StatPage calls GET /api/v0/stats/{page}.
func (c *Client) StatPage(ctx context.Context, base, token, page, start, end string, limit, offset int, path string) (StatPage, error) {
	q := url.Values{}
	setRange(q, start, end)
	setPath(q, path)
	if limit > 0 {
		q.Set("limit", strconv.Itoa(limit))
	}
	if offset > 0 {
		q.Set("offset", strconv.Itoa(offset))
	}
	var out StatPage
	if err := c.getJSON(ctx, base, token, "/api/v0/stats/"+page, q, &out); err != nil {
		return StatPage{}, err
	}
	if out.Stats == nil {
		out.Stats = []HitStat{}
	}
	return out, nil
}

// PathRefs calls GET /api/v0/stats/hits/{pathID}.
func (c *Client) PathRefs(ctx context.Context, base, token string, pathID int64, start, end string, limit, offset int) (RefsPage, error) {
	q := url.Values{}
	setRange(q, start, end)
	if limit > 0 {
		q.Set("limit", strconv.Itoa(limit))
	}
	if offset > 0 {
		q.Set("offset", strconv.Itoa(offset))
	}
	var raw struct {
		Refs []Ref `json:"refs"`
		More bool  `json:"more"`
	}
	path := "/api/v0/stats/hits/" + strconv.FormatInt(pathID, 10)
	if err := c.getJSON(ctx, base, token, path, q, &raw); err != nil {
		return RefsPage{}, err
	}
	if raw.Refs == nil {
		raw.Refs = []Ref{}
	}
	return RefsPage{Stats: raw.Refs, More: raw.More}, nil
}

// TopRefs calls GET /api/v0/stats/toprefs.
func (c *Client) TopRefs(ctx context.Context, base, token, start, end string, limit, offset int) (RefsPage, error) {
	q := url.Values{}
	setRange(q, start, end)
	if limit > 0 {
		q.Set("limit", strconv.Itoa(limit))
	}
	if offset > 0 {
		q.Set("offset", strconv.Itoa(offset))
	}
	var out RefsPage
	if err := c.getJSON(ctx, base, token, "/api/v0/stats/toprefs", q, &out); err != nil {
		return RefsPage{}, err
	}
	if out.Stats == nil {
		out.Stats = []Ref{}
	}
	return out, nil
}

type exportCreateBody struct {
	Format         string `json:"format"`
	StartFromHitID int64  `json:"start_from_hit_id,omitempty"`
}

// StartExport calls POST /api/v0/export with format csv.
// startFromHitID is sent only when it is greater than zero.
func (c *Client) StartExport(ctx context.Context, base, token string, startFromHitID int64) (Export, error) {
	var out Export
	body := exportCreateBody{Format: "csv", StartFromHitID: startFromHitID}
	err := c.sendJSON(ctx, http.MethodPost, base, token, "/api/v0/export", nil, body, &out, http.StatusAccepted, http.StatusOK)
	if err != nil {
		return Export{}, err
	}
	return out, nil
}

// GetExport calls GET /api/v0/export/{id}.
func (c *Client) GetExport(ctx context.Context, base, token string, id int64) (Export, error) {
	var out Export
	path := "/api/v0/export/" + strconv.FormatInt(id, 10)
	if err := c.getJSON(ctx, base, token, path, nil, &out); err != nil {
		return Export{}, err
	}
	return out, nil
}

// ExportGoneError means the export file is no longer on the server.
type ExportGoneError struct {
	ID     int64
	Detail string
}

func (e *ExportGoneError) Error() string {
	return fmt.Sprintf("export %d file is gone: %s", e.ID, e.Detail)
}

// DownloadExport calls GET /api/v0/export/{id}/download and returns the CSV.
// A 202 means the file is still being generated. The body is gunzipped when
// GoatCounter serves gzip, and the result is capped at MaxBodyBytes.
func (c *Client) DownloadExport(ctx context.Context, base, token string, id int64) (csv []byte, pending bool, err error) {
	rc, pending, err := c.OpenExport(ctx, base, token, id)
	if err != nil || pending {
		return nil, pending, err
	}
	defer rc.Close()
	plain, err := readLimited(rc, MaxBodyBytes)
	if err != nil {
		return nil, false, fmt.Errorf("export %d: %w", id, err)
	}
	return plain, false, nil
}

// OpenExport calls GET /api/v0/export/{id}/download and returns a reader for
// the decompressed CSV. pending is true on 202 and rc is nil. The caller
// must Close rc. This reader is not capped at MaxBodyBytes. When ctx has a
// deadline longer than the client's Timeout, the request uses that deadline
// so a short client timeout does not cut the download off.
func (c *Client) OpenExport(ctx context.Context, base, token string, id int64) (rc io.ReadCloser, pending bool, err error) {
	path := "/api/v0/export/" + strconv.FormatInt(id, 10) + "/download"
	status, body, ctype, err := c.exchange(ctx, http.MethodGet, base, token, path, nil, httpClientForDeadline(c.http(), ctx))
	if err != nil {
		return nil, false, err
	}
	if status == http.StatusAccepted {
		discardClose(body)
		return nil, true, nil
	}
	if status != http.StatusOK {
		raw, _ := readSome(body, MaxBodyBytes)
		msg := formatAPIError(status, raw)
		if exportFileGone(status, msg) {
			return nil, false, &ExportGoneError{ID: id, Detail: msg}
		}
		return nil, false, &StatusError{Status: status, Method: http.MethodGet, Path: path, Msg: msg}
	}
	plain, err := decompressExport(body, ctype)
	if err != nil {
		return nil, false, fmt.Errorf("export %d: %w", id, err)
	}
	return plain, false, nil
}

func exportFileGone(status int, msg string) bool {
	if status == http.StatusGone {
		return true
	}
	if status != http.StatusBadRequest && status != http.StatusNotFound {
		return false
	}
	low := strings.ToLower(msg)
	return strings.Contains(low, "deleted") || strings.Contains(low, "no such file") || strings.Contains(low, "not exist")
}

func setRange(q url.Values, start, end string) {
	if start != "" {
		q.Set("start", start)
	}
	if end != "" {
		q.Set("end", end)
	}
}

func setPath(q url.Values, path string) {
	if path == "" {
		return
	}
	q.Set("path_by_name", "true")
	q.Set("include_paths", path)
}

func setIDs(q url.Values, key string, ids []int64) {
	if len(ids) == 0 {
		return
	}
	parts := make([]string, len(ids))
	for i, id := range ids {
		parts[i] = strconv.FormatInt(id, 10)
	}
	q.Set(key, strings.Join(parts, ","))
}

func (c *Client) getJSON(ctx context.Context, base, token, path string, q url.Values, dest any) error {
	return c.sendJSON(ctx, http.MethodGet, base, token, path, q, nil, dest, http.StatusOK)
}

func (c *Client) sendJSON(ctx context.Context, method, base, token, path string, q url.Values, body any, dest any, ok ...int) error {
	status, raw, _, err := c.do(ctx, method, base, token, pathWithQuery(path, q), body)
	if err != nil {
		return err
	}
	for _, want := range ok {
		if status == want {
			if dest == nil || len(raw) == 0 {
				return nil
			}
			if err := json.Unmarshal(raw, dest); err != nil {
				return fmt.Errorf("%s %s: invalid JSON: %w", method, path, err)
			}
			return nil
		}
	}
	return &StatusError{Status: status, Method: method, Path: path, Msg: formatAPIError(status, raw)}
}

func pathWithQuery(path string, q url.Values) string {
	if len(q) == 0 {
		return path
	}
	return path + "?" + q.Encode()
}

func (c *Client) do(ctx context.Context, method, base, token, pathQuery string, body any) (int, []byte, string, error) {
	status, rc, ctype, err := c.exchange(ctx, method, base, token, pathQuery, body, c.http())
	if err != nil {
		return 0, nil, "", err
	}
	if rc == nil {
		return status, nil, ctype, nil
	}
	defer rc.Close()
	raw, err := readLimited(rc, MaxBodyBytes)
	if err != nil {
		return 0, nil, "", fmt.Errorf("%s %s: %w", method, pathQuery, err)
	}
	return status, raw, ctype, nil
}

// exchange performs one API call, retrying HTTP 429, and returns the body
// unread. The caller closes rc.
func (c *Client) exchange(ctx context.Context, method, base, token, pathQuery string, body any, hc *http.Client) (int, io.ReadCloser, string, error) {
	const maxRetries = 2
	for attempt := 0; ; attempt++ {
		resp, err := c.send(ctx, method, base, token, pathQuery, body, hc)
		if err != nil {
			return 0, nil, "", err
		}
		status := resp.StatusCode
		ctype := resp.Header.Get("Content-Type")
		if status != http.StatusTooManyRequests {
			return status, resp.Body, ctype, nil
		}
		reset, resetSet := parseReset(resp.Header.Get("X-Rate-Limit-Reset"))
		if resetSet && reset > rateLimitMaxReset {
			resp.Body.Close()
			return 0, nil, "", fmt.Errorf("%s %s: rate limit resets in %ds", method, pathQuery, reset)
		}
		if attempt >= maxRetries {
			return status, resp.Body, ctype, nil
		}
		discardClose(resp.Body)
		wait := rateLimitMissingWait
		if resetSet && reset >= 0 {
			wait = time.Duration(reset) * time.Second
		}
		if err := sleepCtx(ctx, wait); err != nil {
			return 0, nil, "", err
		}
	}
}

func (c *Client) send(ctx context.Context, method, base, token, pathQuery string, body any, hc *http.Client) (*http.Response, error) {
	if hc == nil {
		hc = c.http()
	}
	endpoint, err := endpointURL(base, pathQuery)
	if err != nil {
		return nil, err
	}
	var rdr io.Reader
	if body != nil {
		buf, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		rdr = bytes.NewReader(buf)
	}
	req, err := http.NewRequestWithContext(ctx, method, endpoint, rdr)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", c.userAgent())
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	return hc.Do(req)
}

func httpClientForDeadline(base *http.Client, ctx context.Context) *http.Client {
	if base == nil {
		base = http.DefaultClient
	}
	deadline, ok := ctx.Deadline()
	if !ok {
		return base
	}
	remain := time.Until(deadline)
	if remain <= 0 || base.Timeout == 0 || base.Timeout >= remain {
		return base
	}
	clone := *base
	clone.Timeout = remain
	return &clone
}

func parseReset(raw string) (int, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 0, false
	}
	secs, err := strconv.Atoi(raw)
	if err != nil || secs < 0 {
		return 0, false
	}
	return secs, true
}

func sleepCtx(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return nil
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

func endpointURL(base, pathQuery string) (string, error) {
	u, err := url.Parse(base)
	if err != nil {
		return "", fmt.Errorf("api url: %w", err)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return "", fmt.Errorf("api url %q must be http or https", base)
	}
	if u.Host == "" {
		return "", fmt.Errorf("api url %q has no host", base)
	}
	if u.User != nil {
		return "", errors.New("api url must not contain credentials")
	}
	ref, err := url.Parse(pathQuery)
	if err != nil {
		return "", err
	}
	return u.ResolveReference(ref).String(), nil
}

func formatAPIError(status int, body []byte) string {
	if status == http.StatusRequestURITooLong {
		return "HTTP 414: request URI too long (server/proxy request-line limit)"
	}
	body = bytes.TrimSpace(body)
	if len(body) == 0 {
		return fmt.Sprintf("HTTP %d", status)
	}
	var ae struct {
		Error  string              `json:"error"`
		Errors map[string][]string `json:"errors"`
	}
	if json.Unmarshal(body, &ae) == nil && (ae.Error != "" || len(ae.Errors) > 0) {
		if ae.Error != "" {
			return fmt.Sprintf("HTTP %d: %s", status, ae.Error)
		}
		parts := make([]string, 0, len(ae.Errors))
		keys := make([]string, 0, len(ae.Errors))
		for k := range ae.Errors {
			keys = append(keys, k)
		}
		sortStrings(keys)
		for _, k := range keys {
			parts = append(parts, k+": "+strings.Join(ae.Errors[k], "; "))
		}
		return fmt.Sprintf("HTTP %d: %s", status, strings.Join(parts, "; "))
	}
	msg := string(body)
	if len(msg) > 300 {
		msg = msg[:300]
	}
	return fmt.Sprintf("HTTP %d: %s", status, msg)
}

func sortStrings(s []string) {
	for i := 1; i < len(s); i++ {
		for j := i; j > 0 && s[j] < s[j-1]; j-- {
			s[j], s[j-1] = s[j-1], s[j]
		}
	}
}

func readLimited(r io.Reader, max int64) ([]byte, error) {
	if max < 0 {
		max = 0
	}
	out, err := io.ReadAll(io.LimitReader(r, max+1))
	if err != nil {
		return nil, err
	}
	if int64(len(out)) > max {
		return nil, fmt.Errorf("response is larger than %d bytes", max)
	}
	return out, nil
}

func readSome(rc io.ReadCloser, max int64) ([]byte, error) {
	if rc == nil {
		return nil, nil
	}
	defer rc.Close()
	out, err := readLimited(rc, max)
	if err != nil {
		return nil, nil
	}
	return out, nil
}

func discardClose(rc io.ReadCloser) {
	if rc == nil {
		return
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(rc, MaxBodyBytes))
	rc.Close()
}

func decompressExport(body io.ReadCloser, contentType string) (io.ReadCloser, error) {
	br := bufio.NewReader(body)
	magic, _ := br.Peek(2)
	gzipType := strings.Contains(strings.ToLower(contentType), "gzip")
	gzipMagic := len(magic) >= 2 && magic[0] == 0x1f && magic[1] == 0x8b
	if !gzipType && !gzipMagic {
		return &bodyReader{Reader: br, closer: body}, nil
	}
	zr, err := gzip.NewReader(br)
	if err != nil {
		body.Close()
		return nil, fmt.Errorf("gzip: %w", err)
	}
	return &gzipBody{zr: zr, body: body}, nil
}

type bodyReader struct {
	io.Reader
	closer io.Closer
}

func (b *bodyReader) Close() error { return b.closer.Close() }

type gzipBody struct {
	zr   *gzip.Reader
	body io.Closer
}

func (g *gzipBody) Read(p []byte) (int, error) { return g.zr.Read(p) }

func (g *gzipBody) Close() error {
	err := g.zr.Close()
	err2 := g.body.Close()
	if err != nil {
		return err
	}
	return err2
}

// Finished reports whether the export has a non-empty finished_at.
func (e Export) Finished() bool {
	return e.FinishedAt != nil && strings.TrimSpace(*e.FinishedAt) != "" && !strings.EqualFold(*e.FinishedAt, "null")
}

// Failed reports an export that finished with an error string.
func (e Export) Failed() string {
	if e.Error == nil {
		return ""
	}
	return strings.TrimSpace(*e.Error)
}

// NormalizeBase cleans a user-supplied API base URL.
// A trailing /api/v0 is removed so callers can pass either form.
func NormalizeBase(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", errors.New("empty api url")
	}
	if !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil {
		return "", fmt.Errorf("api url: %w", err)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return "", fmt.Errorf("api url %q must be http or https", raw)
	}
	if u.Host == "" {
		return "", fmt.Errorf("api url %q has no host", raw)
	}
	if strings.ContainsAny(u.Host, "\"'<>") || strings.IndexFunc(u.Host, unicode.IsSpace) >= 0 {
		return "", fmt.Errorf("api url %q has an invalid host", raw)
	}
	if u.User != nil {
		return "", errors.New("api url must not contain credentials")
	}
	u.Fragment = ""
	u.RawQuery = ""
	path := strings.TrimRight(u.Path, "/")
	if path == "/api/v0" || path == "/api" {
		path = ""
	}
	if path != "" {
		return "", fmt.Errorf("api url must be the site origin, not %q", u.Path)
	}
	u.Path = ""
	return u.String(), nil
}

// PollInterval is the default pause between export status checks.
const PollInterval = time.Second

// PollTimeout is how long an export may stay unfinished before giving up.
const PollTimeout = 5 * time.Minute
