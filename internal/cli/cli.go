// Package cli implements the gcli command line.
package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime/debug"
	"strconv"
	"strings"
	"time"

	gcli "github.com/WillCraig/goatcounter-cli"
	"github.com/WillCraig/goatcounter-cli/internal/api"
	"github.com/WillCraig/goatcounter-cli/internal/config"
)

// Version is the release version. The build stamps it with the
// git-derived MAJOR.MINOR.PATCH from scripts/version.ts via
// -X github.com/WillCraig/goatcounter-cli/internal/cli.Version.
// When it is still "dev", versionString uses the module version from
// runtime/debug.ReadBuildInfo so go install of a tagged module prints that
// version. A local go build with no stamp and no usable module version
// falls back to "MAJOR.MINOR.0+unknown" (from the checked-in VERSION
// file) instead of crashing when git history is missing. A VCS
// pseudo-version (v0.0.0-…) from a plain in-clone go build counts as
// no usable module version and also falls back.
var Version = "dev"

// unknownVersion reports the checked-in MAJOR.MINOR line with a clearly
// marked unknown PATCH, used when no git-derived version is available.
func unknownVersion() string {
	if mm := gcli.MajorMinor(); mm != "" {
		if parts := strings.Split(mm, "."); len(parts) == 2 {
			return parts[0] + "." + parts[1] + ".0+unknown"
		}
	}
	return "unknown"
}

// stripV removes the leading "v" from a tag-style version ("v0.1.11")
// so every report is MAJOR.MINOR.PATCH.
func stripV(s string) string {
	if len(s) > 2 && s[0] == 'v' && s[1] >= '0' && s[1] <= '9' {
		return s[1:]
	}
	return s
}

func versionString() string {
	return versionFrom(Version, debug.ReadBuildInfo)
}

func versionFrom(linked string, read func() (*debug.BuildInfo, bool)) string {
	if linked != "dev" {
		return stripV(linked)
	}
	info, ok := read()
	if ok && info != nil && info.Main.Version != "" && info.Main.Version != "(devel)" && !isPseudoVersion(info.Main.Version) {
		return stripV(info.Main.Version)
	}
	return unknownVersion()
}

// isPseudoVersion reports whether a module version is a VCS
// pseudo-version (v0.0.0-20260101000000-abcdef…) rather than a tagged
// release. A plain in-clone go build stamps one of these via VCS
// stamping; it is not the git-derived MAJOR.MINOR.PATCH, so callers
// treat it as unusable and fall back to unknownVersion.
func isPseudoVersion(v string) bool {
	return strings.HasPrefix(stripV(v), "0.0.0-")
}

// Export polling defaults. Tests shorten them.
var (
	exportPollInterval    = api.PollInterval
	exportPollTimeout     = api.PollTimeout
	exportDownloadTimeout = 5 * time.Minute
	// requestTimeout is the HTTP client timeout for every API call except the
	// export download, which uses exportDownloadTimeout.
	requestTimeout = 2 * time.Minute
)

const (
	exitOK    = 0
	exitAPI   = 1
	exitUsage = 2
	exitAuth  = 3
)

// Run executes one gcli invocation. environ is the process environment
// ("KEY=value" entries). The token is read only from that environment or the
// config file, never from args.
func Run(args []string, environ []string, stdout, stderr io.Writer) int {
	getenv := func(k string) string {
		prefix := k + "="
		for i := len(environ) - 1; i >= 0; i-- {
			if strings.HasPrefix(environ[i], prefix) {
				return environ[i][len(prefix):]
			}
		}
		return ""
	}
	opts, err := parseArgs(args)
	if err != nil {
		return fail(opts.JSON, "", err, stderr)
	}
	if opts.Help {
		fmt.Fprint(stdout, usageText)
		return exitOK
	}
	if opts.Version {
		fmt.Fprintln(stdout, versionString())
		return exitOK
	}

	// snippet with --url does not read the config file. Without --url, a
	// missing file, an unset HOME or APPDATA, or a group-readable file falls
	// through to the hosted default. A mode-0600 file still supplies url=.
	if opts.Command == "snippet" {
		var token string
		if opts.URL == "" {
			cfg, err := config.LoadSnippet(getenv)
			if err != nil {
				return fail(opts.JSON, "", err, stderr)
			}
			opts.ConfigURL = cfg.URL
			token = cfg.Token
		}
		if err := cmdSnippet(opts, stdout); err != nil {
			return fail(opts.JSON, token, err, stderr)
		}
		return exitOK
	}

	cfg, err := config.Load(getenv)
	if err != nil {
		return fail(opts.JSON, "", err, stderr)
	}
	opts.ConfigURL = cfg.URL

	switch opts.Command {
	case "sites", "site", "paths", "stats", "export", "whoami":
		if cfg.Token == "" {
			err = authErrf("no API token; set GOATCOUNTER_TOKEN or token= in %s (mode 0600)", cfg.Path)
			break
		}
		client := &api.Client{
			HTTP:      defaultHTTP(),
			UserAgent: "gcli/" + versionString(),
		}
		switch opts.Command {
		case "sites":
			err = cmdSites(client, opts, cfg.Token, stdout)
		case "whoami":
			err = cmdWhoami(client, opts, cfg.Token, stdout)
		case "site":
			switch opts.Args[0] {
			case "create":
				err = cmdSiteCreate(client, opts, cfg.Token, stdout)
			case "get":
				err = cmdSiteGet(client, opts, cfg.Token, stdout)
			case "update":
				err = cmdSiteUpdate(client, opts, cfg.Token, stdout)
			}
		case "paths":
			err = cmdPaths(client, opts, cfg.Token, stdout)
		case "stats":
			err = cmdStats(client, opts, cfg.Token, stdout)
		case "export":
			err = cmdExport(client, opts, cfg.Token, stdout, stderr)
		}
	default:
		err = usageErrf("unknown command %q", opts.Command)
	}
	if err != nil {
		return fail(opts.JSON, cfg.Token, err, stderr)
	}
	return exitOK
}

type options struct {
	JSON              bool
	Help              bool
	Version           bool
	URL               string
	ConfigURL         string
	LinkDomain        string
	From              string
	To                string
	Top               int
	TopSet            bool
	All               bool
	Previous          bool
	After             int64
	AfterSet          bool
	Out               string
	Path              string
	With              string
	WithPages         []string
	ExportID          int64
	ExportIDSet       bool
	StartFromHitID    int64
	StartFromHitIDSet bool
	Command           string
	Args              []string
}

func parseArgs(args []string) (options, error) {
	opts := options{Top: 10}
	flags, pos, err := splitFlags(args)
	if err != nil {
		return opts, err
	}
	for i := 0; i < len(flags); i++ {
		f := flags[i]
		name, value, hasValue := strings.Cut(strings.TrimLeft(f, "-"), "=")
		// TrimLeft strips every leading dash, so --json and -json both work.
		// Require a single or double dash so a bare word is not a flag.
		if !strings.HasPrefix(f, "-") {
			return opts, usageErrf("internal parse error")
		}
		take := func() (string, error) {
			if hasValue {
				return value, nil
			}
			if i+1 >= len(flags) {
				return "", usageErrf("flag --%s needs a value", name)
			}
			i++
			return flags[i], nil
		}
		switch name {
		case "json":
			opts.JSON, err = parseBoolFlag(name, value, hasValue)
		case "help", "h":
			opts.Help, err = parseBoolFlag(name, value, hasValue)
		case "version":
			opts.Version, err = parseBoolFlag(name, value, hasValue)
		case "url":
			opts.URL, err = take()
		case "link-domain":
			opts.LinkDomain, err = take()
		case "from":
			opts.From, err = take()
		case "to":
			opts.To, err = take()
		case "top":
			var raw string
			raw, err = take()
			if err != nil {
				return opts, err
			}
			opts.Top, err = strconv.Atoi(raw)
			if err != nil {
				return opts, usageErrf("--top must be a number")
			}
			opts.TopSet = true
		case "after":
			var raw string
			raw, err = take()
			if err != nil {
				return opts, err
			}
			opts.After, err = parsePositiveID("after", raw)
			opts.AfterSet = err == nil
		case "out":
			opts.Out, err = take()
		case "all":
			opts.All, err = parseBoolFlag(name, value, hasValue)
		case "previous":
			opts.Previous, err = parseBoolFlag(name, value, hasValue)
		case "id":
			var raw string
			raw, err = take()
			if err != nil {
				return opts, err
			}
			opts.ExportID, err = parsePositiveID("id", raw)
			opts.ExportIDSet = err == nil
		case "start-from-hit-id":
			var raw string
			raw, err = take()
			if err != nil {
				return opts, err
			}
			opts.StartFromHitID, err = parsePositiveID("start-from-hit-id", raw)
			opts.StartFromHitIDSet = err == nil
		case "path":
			opts.Path, err = take()
			if err == nil && opts.Path == "" {
				err = usageErrf("--path needs a value")
			}
		case "with":
			if opts.With != "" {
				err = usageErrf("--with was set more than once")
				break
			}
			opts.With, err = take()
			if err != nil {
				return opts, err
			}
			opts.WithPages, err = parseWith(opts.With)
		default:
			err = usageErrf("unknown flag --%s", name)
		}
		if err != nil {
			return opts, err
		}
	}
	if opts.Help || opts.Version {
		if len(pos) > 0 && !opts.Help {
			return opts, usageErrf("--version does not take arguments")
		}
		return opts, nil
	}
	if len(pos) == 0 {
		return opts, usageErrf("missing command")
	}
	if pos[0] == "help" {
		opts.Help = true
		return opts, nil
	}
	opts.Command = pos[0]
	opts.Args = pos[1:]
	if err := validateCommand(opts); err != nil {
		return opts, err
	}
	return opts, nil
}

func parsePositiveID(flag, raw string) (int64, error) {
	n, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || n < 1 {
		return 0, usageErrf("--%s must be a positive integer", flag)
	}
	return n, nil
}

func parseSiteID(raw string) (int64, error) {
	n, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || n < 1 {
		return 0, usageErrf("site id must be a positive integer")
	}
	return n, nil
}

const siteUsage = "usage: gcli site create <code> [--link-domain URL] | gcli site get <id> [--json] [--url URL] | gcli site update <id> --link-domain URL [--json] [--url URL]"

func parseBoolFlag(name, value string, hasValue bool) (bool, error) {
	if !hasValue {
		return true, nil
	}
	switch strings.ToLower(value) {
	case "true", "1":
		return true, nil
	case "false", "0":
		return false, nil
	default:
		return false, usageErrf("--%s must be true or false", name)
	}
}

func validateCommand(opts options) error {
	switch opts.Command {
	case "sites":
		if len(opts.Args) != 0 {
			return usageErrf("sites takes no arguments")
		}
		if opts.LinkDomain != "" || opts.From != "" || opts.To != "" || opts.TopSet || opts.All || opts.Previous || opts.AfterSet || opts.Out != "" || opts.Path != "" || opts.With != "" || opts.ExportIDSet || opts.StartFromHitIDSet {
			return usageErrf("sites accepts only --json and --url")
		}
	case "whoami":
		if len(opts.Args) != 0 {
			return usageErrf("whoami takes no arguments")
		}
		if opts.LinkDomain != "" || opts.From != "" || opts.To != "" || opts.TopSet || opts.All || opts.Previous || opts.AfterSet || opts.Out != "" || opts.Path != "" || opts.With != "" {
			return usageErrf("whoami accepts only --json and --url")
		}
	case "site":
		if len(opts.Args) < 1 {
			return usageErrf("%s", siteUsage)
		}
		switch opts.Args[0] {
		case "create":
			if len(opts.Args) != 2 {
				return usageErrf("%s", siteUsage)
			}
			if err := checkCode(opts.Args[1]); err != nil {
				return err
			}
			if opts.LinkDomain != "" {
				if err := checkLink(opts.LinkDomain); err != nil {
					return err
				}
			}
			if opts.From != "" || opts.To != "" || opts.TopSet || opts.All || opts.Previous || opts.AfterSet || opts.Out != "" || opts.Path != "" || opts.With != "" || opts.ExportIDSet || opts.StartFromHitIDSet {
				return usageErrf("site create accepts --json, --url, and --link-domain")
			}
		case "get":
			if len(opts.Args) != 2 {
				return usageErrf("%s", siteUsage)
			}
			if _, err := parseSiteID(opts.Args[1]); err != nil {
				return err
			}
			if opts.LinkDomain != "" {
				return usageErrf("site get does not accept --link-domain")
			}
			if opts.From != "" || opts.To != "" || opts.TopSet || opts.All || opts.Previous || opts.AfterSet || opts.Out != "" || opts.Path != "" || opts.With != "" || opts.ExportIDSet || opts.StartFromHitIDSet {
				return usageErrf("site get accepts only --json and --url")
			}
		case "update":
			if len(opts.Args) != 2 {
				return usageErrf("%s", siteUsage)
			}
			if _, err := parseSiteID(opts.Args[1]); err != nil {
				return err
			}
			if opts.LinkDomain == "" {
				return usageErrf("site update requires --link-domain URL")
			}
			if err := checkLink(opts.LinkDomain); err != nil {
				return err
			}
			if opts.From != "" || opts.To != "" || opts.TopSet || opts.All || opts.Previous || opts.AfterSet || opts.Out != "" || opts.Path != "" || opts.With != "" || opts.ExportIDSet || opts.StartFromHitIDSet {
				return usageErrf("site update accepts --json, --url, and --link-domain")
			}
		default:
			return usageErrf("unknown site subcommand %q; %s", opts.Args[0], siteUsage)
		}
	case "snippet":
		if len(opts.Args) != 1 {
			return usageErrf("usage: gcli snippet <code>")
		}
		if err := checkCode(opts.Args[0]); err != nil {
			return err
		}
		if opts.LinkDomain != "" || opts.From != "" || opts.To != "" || opts.TopSet || opts.All || opts.Previous || opts.AfterSet || opts.Out != "" || opts.Path != "" || opts.With != "" || opts.ExportIDSet || opts.StartFromHitIDSet {
			return usageErrf("snippet accepts only --json and --url")
		}
	case "paths":
		if len(opts.Args) != 1 {
			return usageErrf("usage: gcli paths <code> [--after ID] [--json] [--url URL]")
		}
		if err := checkCode(opts.Args[0]); err != nil {
			return err
		}
		if opts.LinkDomain != "" || opts.From != "" || opts.To != "" || opts.TopSet || opts.All || opts.Previous || opts.Out != "" || opts.Path != "" || opts.With != "" || opts.ExportIDSet || opts.StartFromHitIDSet {
			return usageErrf("paths accepts --json, --url, and --after")
		}
	case "stats":
		if len(opts.Args) != 1 {
			return usageErrf("usage: gcli stats <code> [--from YYYY-MM-DD] [--to YYYY-MM-DD] [--top N] [--all] [--path PATH] [--with LIST] [--previous]")
		}
		if err := checkCode(opts.Args[0]); err != nil {
			return err
		}
		if opts.All && opts.TopSet {
			return usageErrf("--all and --top cannot be used together")
		}
		if opts.Top < 1 || opts.Top > 100 {
			return usageErrf("--top must be from 1 to 100")
		}
		start, err := day(opts.From, false)
		if err != nil {
			return err
		}
		end, err := day(opts.To, true)
		if err != nil {
			return err
		}
		// Both values are fixed-width UTC RFC3339, so string order is date order.
		if start != "" && end != "" && start > end {
			return usageErrf("--from must not be after --to (inverted date range)")
		}
		if opts.Previous && (opts.From == "" || opts.To == "") {
			return usageErrf("--previous requires both --from and --to")
		}
		if opts.LinkDomain != "" || opts.AfterSet || opts.Out != "" || opts.ExportIDSet || opts.StartFromHitIDSet {
			return usageErrf("stats accepts --json, --url, --from, --to, --top, --all, --path, --with, and --previous")
		}
	case "export":
		if len(opts.Args) != 1 {
			return usageErrf("usage: gcli export <code> [--out FILE] [--id N] [--start-from-hit-id N]")
		}
		if err := checkCode(opts.Args[0]); err != nil {
			return err
		}
		if opts.ExportIDSet && opts.StartFromHitIDSet {
			return usageErrf("--id and --start-from-hit-id cannot be used together")
		}
		if opts.LinkDomain != "" || opts.From != "" || opts.To != "" || opts.TopSet || opts.All || opts.Previous || opts.AfterSet || opts.Path != "" || opts.With != "" {
			return usageErrf("export accepts --json, --url, --out, --id, and --start-from-hit-id")
		}
	default:
		return usageErrf("unknown command %q", opts.Command)
	}
	return nil
}

func parseWith(raw string) ([]string, error) {
	if strings.TrimSpace(raw) == "" {
		return nil, usageErrf("--with has an empty page name")
	}
	allowed := map[string]bool{
		"browsers": true, "systems": true, "locations": true,
		"languages": true, "sizes": true, "campaigns": true,
	}
	seen := map[string]bool{}
	var pages []string
	for _, part := range strings.Split(raw, ",") {
		name := strings.TrimSpace(part)
		switch {
		case name == "":
			return nil, usageErrf("--with has an empty page name")
		case name == "toprefs":
			return nil, usageErrf("--with toprefs is invalid; referrers are already included")
		case !allowed[name]:
			return nil, usageErrf("--with page %q is not one of browsers, systems, locations, languages, sizes, campaigns", name)
		case seen[name]:
			return nil, usageErrf("--with lists %q more than once", name)
		}
		seen[name] = true
		pages = append(pages, name)
	}
	return pages, nil
}

func checkCode(code string) error {
	if len(code) < 2 || len(code) > 50 {
		return usageErrf("site code must be 2 to 50 characters")
	}
	for i := 0; i < len(code); i++ {
		c := code[i]
		switch {
		case c >= 'a' && c <= 'z', c >= '0' && c <= '9':
		case c == '-' && i > 0 && i < len(code)-1:
		default:
			return usageErrf("site code %q must be a lowercase hostname label", code)
		}
	}
	return nil
}

func checkLink(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return usageErrf("--link-domain must be an http or https URL")
	}
	return nil
}

// day converts YYYY-MM-DD into the RFC3339 value the API expects.
// endOfDay selects 23:59:59Z. An empty input returns "" and no error.
func day(s string, endOfDay bool) (string, error) {
	if s == "" {
		return "", nil
	}
	t, err := time.Parse("2006-01-02", s)
	if err != nil {
		return "", usageErrf("date %q must be YYYY-MM-DD", s)
	}
	if endOfDay {
		t = t.Add(23*time.Hour + 59*time.Minute + 59*time.Second)
	}
	return t.UTC().Format(time.RFC3339), nil
}

// previousRange returns the equal-length UTC window immediately before the
// inclusive --from..--to window, serialized like day().
func previousRange(from, to string) (string, string, error) {
	fromDay, err := time.Parse("2006-01-02", from)
	if err != nil {
		return "", "", usageErrf("date %q must be YYYY-MM-DD", from)
	}
	toDay, err := time.Parse("2006-01-02", to)
	if err != nil {
		return "", "", usageErrf("date %q must be YYYY-MM-DD", to)
	}
	days := int(toDay.Sub(fromDay)/(24*time.Hour)) + 1
	prevTo := fromDay.AddDate(0, 0, -1)
	prevFrom := prevTo.AddDate(0, 0, -(days - 1))
	start := prevFrom.UTC().Format(time.RFC3339)
	end := prevTo.Add(23*time.Hour + 59*time.Minute + 59*time.Second).UTC().Format(time.RFC3339)
	return start, end, nil
}

func cmdSites(client *api.Client, opts options, token string, stdout io.Writer) error {
	base, err := resolveBase("", opts)
	if err != nil {
		return err
	}
	sites, err := client.ListSites(context.Background(), base, token)
	if err != nil {
		return err
	}
	rows := make([]siteRow, 0, len(sites))
	for _, s := range sites {
		rows = append(rows, siteRowFrom(base, s))
	}
	if opts.JSON {
		return writeJSON(stdout, map[string]any{"sites": rows})
	}
	if len(rows) == 0 {
		fmt.Fprintln(stdout, "no sites")
		return nil
	}
	for _, row := range rows {
		fmt.Fprintf(stdout, "%d  %s  %s  %s\n", row.ID, safeText(row.Code), safeText(row.Dashboard), safeText(row.LinkDomain))
	}
	return nil
}

func cmdWhoami(client *api.Client, opts options, token string, stdout io.Writer) error {
	base, err := resolveBase("", opts)
	if err != nil {
		return err
	}
	info, err := client.Me(context.Background(), base, token)
	if err != nil {
		return err
	}
	perms := permissionList(info.Permissions)
	if opts.JSON {
		return writeJSON(stdout, map[string]any{
			"name":        info.Name,
			"sites":       info.Sites,
			"permissions": perms,
		})
	}
	fmt.Fprintf(stdout, "name: %s\n", safeText(info.Name))
	if len(info.Sites) == 0 {
		fmt.Fprintln(stdout, "sites:")
	} else {
		fmt.Fprintf(stdout, "sites: %s\n", formatSiteIDs(info.Sites))
	}
	for _, p := range perms {
		fmt.Fprintln(stdout, p)
	}
	return nil
}

// permissionList decodes GoatCounter's permission bitfield.
// Named bits stay in FormatPermissions order. Any other set bit is appended
// as its integer value, lowest bit first.
func permissionList(bits uint64) []any {
	known := [...]struct {
		bit  uint64
		name string
	}{
		{1 << 1, "count"},
		{1 << 2, "export"},
		{1 << 3, "site-read"},
		{1 << 4, "site-create"},
		{1 << 5, "site-update"},
		{1 << 6, "stats"},
	}
	out := make([]any, 0)
	var mask uint64
	for _, k := range known {
		mask |= k.bit
		if bits&k.bit != 0 {
			out = append(out, k.name)
		}
	}
	unknown := bits &^ mask
	for i := 0; i < 64; i++ {
		bit := uint64(1) << i
		if unknown&bit != 0 {
			out = append(out, bit)
		}
	}
	return out
}

func formatSiteIDs(ids []int64) string {
	parts := make([]string, len(ids))
	for i, id := range ids {
		parts[i] = strconv.FormatInt(id, 10)
	}
	return strings.Join(parts, ", ")
}

func cmdSiteCreate(client *api.Client, opts options, token string, stdout io.Writer) error {
	code := opts.Args[1]
	base, err := resolveBase("", opts)
	if err != nil {
		return err
	}
	site, err := client.CreateSite(context.Background(), base, token, code, opts.LinkDomain)
	if err != nil {
		return err
	}
	if site.Code == "" {
		site.Code = code
	}
	row := siteRowFrom(base, site)
	if opts.JSON {
		return writeJSON(stdout, map[string]any{"site": row})
	}
	fmt.Fprintf(stdout, "created %s\ndashboard: %s\n", safeText(row.Code), safeText(row.Dashboard))
	return nil
}

func cmdSiteGet(client *api.Client, opts options, token string, stdout io.Writer) error {
	id, err := parseSiteID(opts.Args[1])
	if err != nil {
		return err
	}
	base, err := resolveBase("", opts)
	if err != nil {
		return err
	}
	site, err := client.GetSite(context.Background(), base, token, id)
	if err != nil {
		return err
	}
	row := siteDetailRowFrom(base, site)
	if opts.JSON {
		return writeJSON(stdout, map[string]any{"site": row})
	}
	writeSiteDetail(stdout, row)
	return nil
}

func cmdSiteUpdate(client *api.Client, opts options, token string, stdout io.Writer) error {
	id, err := parseSiteID(opts.Args[1])
	if err != nil {
		return err
	}
	base, err := resolveBase("", opts)
	if err != nil {
		return err
	}
	site, err := client.UpdateSite(context.Background(), base, token, id, opts.LinkDomain)
	if err != nil {
		return err
	}
	row := siteDetailRowFrom(base, site)
	if opts.JSON {
		return writeJSON(stdout, map[string]any{"site": row})
	}
	writeSiteDetail(stdout, row)
	return nil
}

func writeSiteDetail(w io.Writer, row siteDetailRow) {
	parent := "-"
	if row.Parent != nil {
		parent = strconv.FormatInt(*row.Parent, 10)
	}
	cname := "-"
	if row.Cname != nil && *row.Cname != "" {
		cname = safeText(*row.Cname)
	}
	fmt.Fprintf(w, "id: %d\ncode: %s\ndashboard: %s\nlink_domain: %s\nparent: %s\ncname: %s\nreceived_data: %t\n",
		row.ID, safeText(row.Code), safeText(row.Dashboard), safeText(row.LinkDomain), parent, cname, row.ReceivedData)
}

func cmdSnippet(opts options, stdout io.Writer) error {
	code := opts.Args[0]
	base, err := resolveBase(code, opts)
	if err != nil {
		return err
	}
	script, countURL, err := snippetFor(base)
	if err != nil {
		return err
	}
	if opts.JSON {
		return writeJSON(stdout, map[string]string{
			"code":      code,
			"count_url": countURL,
			"script":    script,
		})
	}
	fmt.Fprintln(stdout, script)
	return nil
}

const pathsLimit = 200

type pathsOut struct {
	Paths []api.Path `json:"paths"`
	More  bool       `json:"more"`
}

func cmdPaths(client *api.Client, opts options, token string, stdout io.Writer) error {
	code := opts.Args[0]
	base, err := resolveBase(code, opts)
	if err != nil {
		return err
	}
	rows := []api.Path{}
	more := false
	after := opts.After
	ctx := context.Background()
	for page := 0; page < statsMaxPages; page++ {
		got, err := client.Paths(ctx, base, token, pathsLimit, after)
		if err != nil {
			return err
		}
		rows = append(rows, got.Paths...)
		if !got.More || len(got.Paths) == 0 {
			break
		}
		if page == statsMaxPages-1 {
			more = true
			break
		}
		after = got.Paths[len(got.Paths)-1].ID
	}
	if opts.JSON {
		return writeJSON(stdout, pathsOut{Paths: rows, More: more})
	}
	if len(rows) == 0 {
		fmt.Fprintln(stdout, "no paths")
		return nil
	}
	for _, p := range rows {
		label := safeText(p.Path)
		if p.Title != "" {
			label += "  " + safeText(p.Title)
		}
		if p.Event {
			label += "  (event)"
		}
		fmt.Fprintf(stdout, "%d  %s\n", p.ID, label)
	}
	return nil
}

func cmdStats(client *api.Client, opts options, token string, stdout io.Writer) error {
	code := opts.Args[0]
	base, err := resolveBase(code, opts)
	if err != nil {
		return err
	}
	start, err := day(opts.From, false)
	if err != nil {
		return err
	}
	end, err := day(opts.To, true)
	if err != nil {
		return err
	}
	ctx := context.Background()
	total, err := client.Total(ctx, base, token, start, end, opts.Path)
	if err != nil {
		return err
	}
	var previous *statsPrevious
	if opts.Previous {
		prevStart, prevEnd, err := previousRange(opts.From, opts.To)
		if err != nil {
			return err
		}
		prevTotal, err := client.Total(ctx, base, token, prevStart, prevEnd, opts.Path)
		if err != nil {
			return err
		}
		previous = &statsPrevious{
			From:        prevStart,
			To:          prevEnd,
			Total:       prevTotal.Total,
			TotalEvents: prevTotal.TotalEvents,
			TotalUTC:    prevTotal.TotalUTC,
		}
	}
	hits, err := collectHits(ctx, client, base, token, start, end, opts)
	if err != nil {
		return err
	}
	refs, err := collectRefs(ctx, client, base, token, start, end, opts, pathIDOf(hits.Hits))
	if err != nil {
		return err
	}
	var breakdowns map[string]breakdown
	if len(opts.WithPages) > 0 {
		breakdowns = make(map[string]breakdown, len(opts.WithPages))
		for _, page := range opts.WithPages {
			got, err := collectBreakdown(ctx, client, base, token, start, end, page, opts)
			if err != nil {
				return err
			}
			breakdowns[page] = got
		}
	}
	pages := pagesFrom(hits.Hits)
	referrers := refs.Stats
	if referrers == nil {
		referrers = []api.Ref{}
	}
	out := statsOut{
		Code:          code,
		URL:           base,
		From:          opts.From,
		To:            opts.To,
		Total:         total.Total,
		TotalEvents:   total.TotalEvents,
		TotalUTC:      total.TotalUTC,
		ByDay:         daysOrEmpty(total.Stats),
		Pages:         pages,
		MorePages:     hits.More,
		Referrers:     referrers,
		MoreReferrers: refs.More,
		Breakdowns:    breakdowns,
		Previous:      previous,
	}
	if opts.JSON {
		return writeJSON(stdout, out)
	}
	writeStatsText(stdout, out, opts.WithPages, opts.All)
	return nil
}

func daysOrEmpty(days []api.DayStat) []api.DayStat {
	if days == nil {
		return []api.DayStat{}
	}
	return days
}

func pagesFrom(hits []api.Hit) []statsPage {
	if len(hits) == 0 {
		return []statsPage{}
	}
	pages := make([]statsPage, len(hits))
	for i, h := range hits {
		pages[i] = statsPage{
			Count:  h.Count,
			PathID: h.PathID,
			Path:   h.Path,
			Event:  h.Event,
			Title:  h.Title,
			Max:    h.Max,
			ByDay:  daysOrEmpty(h.Stats),
		}
	}
	return pages
}

func writeStatsText(w io.Writer, out statsOut, withPages []string, all bool) {
	fmt.Fprintf(w, "%s  %s\n", out.Code, out.URL)
	if out.From != "" || out.To != "" {
		fmt.Fprintf(w, "%s .. %s\n", blank(out.From), blank(out.To))
	}
	fmt.Fprintf(w, "visitors: %d\nevents: %d\nutc visitors: %d\n", out.Total, out.TotalEvents, out.TotalUTC)
	if out.Previous != nil {
		fmt.Fprintf(w, "previous %s .. %s\n", out.Previous.From, out.Previous.To)
		fmt.Fprintf(w, "previous visitors: %d\nprevious events: %d\nprevious utc visitors: %d\n", out.Previous.Total, out.Previous.TotalEvents, out.Previous.TotalUTC)
	}
	for _, d := range out.ByDay {
		fmt.Fprintf(w, "%s  %d\n", safeText(d.Day), d.Daily)
	}
	fmt.Fprintf(w, "\npages\n")
	if len(out.Pages) == 0 {
		fmt.Fprintln(w, "  (none)")
	}
	for _, p := range out.Pages {
		label := safeText(p.Path)
		if p.Title != "" {
			label += "  " + safeText(p.Title)
		}
		if p.Event {
			label += "  (event)"
		}
		fmt.Fprintf(w, "  %7d  %s\n", p.Count, label)
	}
	if out.MorePages && !all {
		fmt.Fprintln(w, "  more pages exist; raise --top")
	}
	fmt.Fprintln(w, "\nreferrers")
	if len(out.Referrers) == 0 {
		fmt.Fprintln(w, "  (none)")
	}
	for _, r := range out.Referrers {
		fmt.Fprintf(w, "  %7d  %s%s\n", r.Count, safeText(r.Name), schemeSuffix(safeText(r.RefScheme)))
	}
	if out.MoreReferrers && !all {
		fmt.Fprintln(w, "  more referrers exist; raise --top")
	}
	for _, page := range withPages {
		b := out.Breakdowns[page]
		fmt.Fprintf(w, "\n%s\n", page)
		if len(b.Rows) == 0 {
			fmt.Fprintln(w, "  (none)")
		}
		for _, row := range b.Rows {
			name := safeText(row.Name)
			if name == "" {
				name = safeText(row.ID)
			}
			fmt.Fprintf(w, "  %7d  %s%s\n", row.Count, name, percentSuffix(row.Count, out.TotalUTC))
		}
		if b.More && !all {
			fmt.Fprintf(w, "  more %s exist; raise --top\n", page)
		}
	}
}

// safeText strips C0 (0x00-0x1F), DEL, and C1 (0x80-0x9F) control
// characters from site-supplied text before it reaches the terminal.
func safeText(s string) string {
	return strings.Map(func(r rune) rune {
		if r <= 0x1F || (r >= 0x7F && r <= 0x9F) {
			return -1
		}
		return r
	}, s)
}

func schemeSuffix(scheme string) string {
	if scheme == "" {
		return ""
	}
	return "  " + scheme
}

func percentSuffix(count, totalUTC int) string {
	if totalUTC == 0 {
		return ""
	}
	pct := (count*100 + totalUTC/2) / totalUTC
	return fmt.Sprintf("  %d%%", pct)
}

func cmdExport(client *api.Client, opts options, token string, stdout, stderr io.Writer) error {
	code := opts.Args[0]
	base, err := resolveBase(code, opts)
	if err != nil {
		return err
	}
	deadline := time.Now().Add(exportPollTimeout)
	pollCtx, pollCancel := context.WithTimeout(context.Background(), exportPollTimeout+requestTimeout)
	defer pollCancel()

	var exp api.Export
	if opts.ExportIDSet {
		exp, err = client.GetExport(pollCtx, base, token, opts.ExportID)
	} else {
		exp, err = client.StartExport(pollCtx, base, token, opts.StartFromHitID)
	}
	if err != nil {
		return err
	}
	if exp.ID == 0 {
		if !opts.ExportIDSet {
			return fmt.Errorf("export response did not include an id")
		}
		exp.ID = opts.ExportID
	}
	if !opts.ExportIDSet && !opts.JSON {
		fmt.Fprintf(stderr, "export %d started\n", exp.ID)
	}
	noted := false
	noteWait := func() {
		if opts.JSON || noted {
			return
		}
		fmt.Fprintf(stderr, "waiting for export %d\n", exp.ID)
		noted = true
	}
	for !exp.Finished() {
		if msg := exp.Failed(); msg != "" {
			return fmt.Errorf("export %d: %s", exp.ID, msg)
		}
		if time.Now().After(deadline) {
			return exportStillRunning(exp.ID, code)
		}
		noteWait()
		if err := sleep(pollCtx, exportPollInterval); err != nil {
			return err
		}
		got, err := client.GetExport(pollCtx, base, token, exp.ID)
		if err != nil {
			return err
		}
		if got.ID == 0 {
			got.ID = exp.ID
		}
		exp = got
	}
	if msg := exp.Failed(); msg != "" {
		return fmt.Errorf("export %d: %s", exp.ID, msg)
	}

	var csv []byte
	var n int64
	for {
		var pending bool
		csv, n, pending, err = fetchExport(client, opts, base, token, exp.ID, stdout)
		if err != nil {
			return err
		}
		if !pending {
			break
		}
		if time.Now().After(deadline) {
			return exportStillRunning(exp.ID, code)
		}
		noteWait()
		if err := sleep(pollCtx, exportPollInterval); err != nil {
			return err
		}
	}
	result := map[string]any{
		"id":     exp.ID,
		"code":   code,
		"format": "csv",
		"bytes":  n,
	}
	if exp.NumRows != nil {
		result["num_rows"] = *exp.NumRows
	}
	if exp.LastHitID != nil {
		result["last_hit_id"] = *exp.LastHitID
	}
	if opts.Out != "" {
		result["path"] = opts.Out
		if opts.JSON {
			return writeJSON(stdout, result)
		}
		fmt.Fprintf(stdout, "%s\n", opts.Out)
		fmt.Fprintf(stderr, "wrote %d bytes to %s\n", n, opts.Out)
		return nil
	}
	if opts.JSON {
		result["csv"] = string(csv)
		return writeJSON(stdout, result)
	}
	fmt.Fprintf(stderr, "wrote %d bytes\n", n)
	return nil
}

func exportStillRunning(id int64, code string) error {
	return fmt.Errorf("export %d still running after %s; resume with: gcli export %s --id %d", id, exportPollTimeout, code, id)
}

func fetchExport(client *api.Client, opts options, base, token string, id int64, stdout io.Writer) (csv []byte, n int64, pending bool, err error) {
	dlCtx, cancel := context.WithTimeout(context.Background(), exportDownloadTimeout)
	defer cancel()
	if opts.JSON && opts.Out == "" {
		csv, pending, err = client.DownloadExport(dlCtx, base, token, id)
		if err != nil || pending {
			return nil, 0, pending, err
		}
		return csv, int64(len(csv)), false, nil
	}
	rc, pending, err := client.OpenExport(dlCtx, base, token, id)
	if err != nil || pending {
		return nil, 0, pending, err
	}
	defer rc.Close()
	if opts.Out != "" {
		n, err = writeExportFile(opts.Out, rc)
		return nil, n, false, err
	}
	n, err = io.Copy(stdout, rc)
	return nil, n, false, err
}

// writeExportFile writes r to a temporary file next to path and renames it
// into place only after the copy finishes. The temporary file is removed
// when the copy or the rename fails.
func writeExportFile(path string, r io.Reader) (int64, error) {
	f, err := os.CreateTemp(filepath.Dir(path), ".gcli-export-*")
	if err != nil {
		return 0, err
	}
	tmp := f.Name()
	keep := false
	defer func() {
		if !keep {
			f.Close()
			os.Remove(tmp)
		}
	}()
	if err := f.Chmod(0o600); err != nil {
		return 0, err
	}
	n, err := io.Copy(f, r)
	if err != nil {
		return 0, err
	}
	if err := f.Close(); err != nil {
		return 0, err
	}
	if err := replaceFile(tmp, path); err != nil {
		return 0, err
	}
	keep = true
	return n, nil
}

func replaceFile(tmp, path string) error {
	err := os.Rename(tmp, path)
	if err == nil {
		return nil
	}
	if _, statErr := os.Stat(path); statErr != nil {
		return err
	}
	if rmErr := os.Remove(path); rmErr != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func sleep(ctx context.Context, d time.Duration) error {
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

type siteRow struct {
	ID         int64   `json:"id"`
	Code       string  `json:"code"`
	Cname      *string `json:"cname"`
	LinkDomain string  `json:"link_domain"`
	Dashboard  string  `json:"dashboard"`
}

func siteRowFrom(base string, s api.Site) siteRow {
	return siteRow{
		ID:         s.ID,
		Code:       s.Code,
		Cname:      s.Cname,
		LinkDomain: s.LinkDomain,
		Dashboard:  dashboardURL(base, s.Code, s.Cname),
	}
}

type siteDetailRow struct {
	ID           int64   `json:"id"`
	Parent       *int64  `json:"parent"`
	Code         string  `json:"code"`
	Cname        *string `json:"cname"`
	LinkDomain   string  `json:"link_domain"`
	ReceivedData bool    `json:"received_data"`
	Dashboard    string  `json:"dashboard"`
}

func siteDetailRowFrom(base string, s api.Site) siteDetailRow {
	return siteDetailRow{
		ID:           s.ID,
		Parent:       s.Parent,
		Code:         s.Code,
		Cname:        s.Cname,
		LinkDomain:   s.LinkDomain,
		ReceivedData: s.ReceivedData,
		Dashboard:    dashboardURL(base, s.Code, s.Cname),
	}
}

type statsPage struct {
	Count  int           `json:"count"`
	PathID int64         `json:"path_id"`
	Path   string        `json:"path"`
	Event  bool          `json:"event"`
	Title  string        `json:"title"`
	Max    int           `json:"max"`
	ByDay  []api.DayStat `json:"by_day"`
}

type breakdownRow struct {
	ID    string `json:"id,omitempty"`
	Name  string `json:"name"`
	Count int    `json:"count"`
}

type breakdown struct {
	Rows []breakdownRow `json:"rows"`
	More bool           `json:"more"`
}

type statsPrevious struct {
	From        string `json:"from"`
	To          string `json:"to"`
	Total       int    `json:"total"`
	TotalEvents int    `json:"total_events"`
	TotalUTC    int    `json:"total_utc"`
}

type statsOut struct {
	Code          string               `json:"code"`
	URL           string               `json:"url"`
	From          string               `json:"from,omitempty"`
	To            string               `json:"to,omitempty"`
	Total         int                  `json:"total"`
	TotalEvents   int                  `json:"total_events"`
	TotalUTC      int                  `json:"total_utc"`
	ByDay         []api.DayStat        `json:"by_day"`
	Pages         []statsPage          `json:"pages"`
	MorePages     bool                 `json:"more_pages"`
	Referrers     []api.Ref            `json:"referrers"`
	MoreReferrers bool                 `json:"more_referrers"`
	Breakdowns    map[string]breakdown `json:"breakdowns,omitempty"`
	Previous      *statsPrevious       `json:"previous,omitempty"`
}

func dashboardURL(apiBase, code string, cname *string) string {
	if cname != nil && *cname != "" {
		if strings.Contains(*cname, "://") {
			return *cname
		}
		return "https://" + *cname
	}
	if code != "" && isGoatcounterHost(hostOf(apiBase)) {
		return "https://" + code + ".goatcounter.com"
	}
	return strings.TrimRight(apiBase, "/")
}

func snippetFor(base string) (script, countURL string, err error) {
	u, err := url.Parse(base)
	if err != nil {
		return "", "", err
	}
	countURL = strings.TrimRight(base, "/") + "/count"
	src := strings.TrimRight(base, "/") + "/count.js"
	if isGoatcounterHost(u.Host) {
		src = "//gc.zgo.at/count.js"
	}
	script = "<script data-goatcounter=\"" + html.EscapeString(countURL) + "\"\n        async src=\"" + html.EscapeString(src) + "\"></script>"
	return script, countURL, nil
}

// resolveBase picks the API origin.
// --url wins, then the config file url, then https://<code>.goatcounter.com.
// sites and site create have no code, so they need --url or a config url.
func resolveBase(code string, opts options) (string, error) {
	raw := opts.URL
	if raw == "" {
		raw = opts.ConfigURL
	}
	if raw == "" {
		if code == "" {
			return "", usageErrf("set --url or url= in the config file (an existing site, or the self-hosted origin)")
		}
		return "https://" + code + ".goatcounter.com", nil
	}
	base, err := api.NormalizeBase(raw)
	if err != nil {
		return "", usageErrf("%s", err.Error())
	}
	return base, nil
}

func isGoatcounterHost(host string) bool {
	host = strings.ToLower(strings.TrimSuffix(host, "."))
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	return host == "goatcounter.com" || strings.HasSuffix(host, ".goatcounter.com")
}

func hostOf(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return u.Host
}

func blank(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

func writeJSON(w io.Writer, v any) error {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		return err
	}
	_, err := w.Write(buf.Bytes())
	return err
}

type usageError struct{ msg string }

func (e usageError) Error() string { return e.msg }

func usageErrf(format string, args ...any) error {
	return usageError{msg: fmt.Sprintf(format, args...)}
}

type authError struct{ msg string }

func (e authError) Error() string { return e.msg }

func authErrf(format string, args ...any) error {
	return authError{msg: fmt.Sprintf(format, args...)}
}

func fail(asJSON bool, token string, err error, stderr io.Writer) int {
	msg := redact(err.Error(), token)
	code := exitAPI
	var u usageError
	var a authError
	var se *api.StatusError
	switch {
	case errors.As(err, &u):
		code = exitUsage
		msg = redact(u.msg, token)
	case errors.As(err, &a):
		code = exitAuth
		msg = redact(a.msg, token)
	case errors.As(err, &se) && (se.Status == http.StatusUnauthorized || se.Status == http.StatusForbidden):
		code = exitAuth
	}
	if strings.Contains(err.Error(), "readable by group or other") || strings.Contains(err.Error(), "no API token") {
		code = exitAuth
	}
	if asJSON {
		_ = writeJSON(stderr, map[string]any{"error": msg, "exit_code": code})
		return code
	}
	fmt.Fprintln(stderr, "gcli: "+msg)
	if code == exitUsage {
		fmt.Fprintln(stderr, "Run gcli --help for usage.")
	}
	return code
}

func redact(msg, token string) string {
	// GoatCounter tokens are longer than common words. A short value would
	// erase itself out of words such as "token" in an error message.
	if len(token) < 8 || msg == "" {
		return msg
	}
	return strings.ReplaceAll(msg, token, "[redacted]")
}

// valueFlags are flags that consume the next argument.
var valueFlags = map[string]bool{
	"url": true, "link-domain": true, "from": true, "to": true, "top": true, "out": true, "path": true, "with": true,
	"id": true, "start-from-hit-id": true, "after": true,
}

// splitFlags pulls flags out from anywhere on the command line so
// `gcli stats code --from 2026-01-01` and `gcli --json stats code` both work.
func splitFlags(args []string) (flags, positionals []string, err error) {
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			positionals = append(positionals, args[i+1:]...)
			break
		}
		if a == "-" || !strings.HasPrefix(a, "-") {
			positionals = append(positionals, a)
			continue
		}
		flags = append(flags, a)
		name, _, hasValue := strings.Cut(strings.TrimLeft(a, "-"), "=")
		if hasValue || !valueFlags[name] {
			continue
		}
		if i+1 >= len(args) {
			return nil, nil, usageErrf("flag --%s needs a value", name)
		}
		i++
		flags = append(flags, args[i])
	}
	return flags, positionals, nil
}

func defaultHTTP() *http.Client {
	return &http.Client{
		Timeout: requestTimeout,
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

const usageText = `gcli is a GoatCounter API client.

Usage:
  gcli [--json] [--url URL] <command> [arguments]

Commands:
  sites
      List sites on the account. Requires --url or url= in the config file,
      because the API is served by an existing site (or a self-hosted origin).

  whoami
      Show the API token's name, the site ids on that token, and its
      permissions. Requires --url or url= in the config file, same as sites.
      Does not print the account email.

  site create <code> [--link-domain URL]
      Create a site by sending PUT /api/v0/sites to the configured origin.
      On goatcounter.com, <code> becomes <code>.goatcounter.com.
      On a self-hosted instance, the same command creates the site on the
      origin from --url or url=.
      --link-domain is the site you are tracking, for example https://example.com.

  site get <id> [--json] [--url URL]
      Read one site by sending GET /api/v0/sites/<id> to the configured
      origin. Text prints id, code, dashboard, link_domain, parent, cname,
      and received_data. JSON is {"site": {...}} with those fields.
      parent and cname are null when the API does not set them.
      Requires --url or url= in the config file; there is no goatcounter.com
      fallback.

  site update <id> --link-domain URL [--json] [--url URL]
      Update one site's link_domain by sending PATCH /api/v0/sites/<id>
      with a JSON body containing only link_domain. It never uses POST or
      PUT, which replace the site and blank omitted fields. --link-domain
      is required and must be an http or https URL. Output matches
      site get. Requires --url or url= in the config file.

  snippet <code>
      Print the count.js script tag. No token and no network call.
      On goatcounter.com the script is loaded from gc.zgo.at.
      With a self-hosted --url, the script is loaded from that origin.
      --url does not read the config file. Without --url, a missing file,
      an unset HOME or APPDATA, or a file readable by group or other uses
      https://<code>.goatcounter.com. A mode-0600 file still supplies url=.

  paths <code> [--after ID] [--json] [--url URL]
      List paths from GET /api/v0/paths, one page at a time.
      Each call uses limit 200; --after starts at a positive path id and is
      omitted on the first call without it. While the API returns more, the
      next call sends after set to the last returned path id, up to 100
      requests. A page with no rows stops. Text prints id, path, title when
      non-empty, and (event) for events, or "no paths" when empty. JSON is
      {"paths":[{"id":...,"path":...,"title":...,"event":...}],"more":bool};
      more is true only when the 100-request cap left rows unread.

  stats <code> [--from YYYY-MM-DD] [--to YYYY-MM-DD] [--top N] [--all] [--path PATH] [--with LIST] [--previous]
      Total visitors, the daily series, top pages, and top referrers.
      Dates are inclusive UTC days. Omitted dates use the API default
      (about the last 7 days). --previous requires both --from and --to,
      fetches one extra total for the equal-length window just before
      --from, and prints or returns those totals as the previous window.
      --top is 1 to 100 and defaults to 10.
      --all repeats a call until every row is collected, or 100 pages.
      It cannot be combined with --top. Hits are paged with exclude_paths.
      Breakdowns and path referrers are paged with offset. sizes is not paged.
      Text prints visitors, events, utc visitors, and one day and daily
      count per line. Hourly counts are included in JSON only.
      --path limits the totals, pages, breakdowns, and referrers to one
      path. The value has to match the path field this command prints.
      Referrers are then that path's referrers, not the site-wide list.
      --with is a comma-separated list of browsers, systems, locations,
      languages, sizes, and campaigns. toprefs is already the referrers
      section. sizes is printed as the buckets the API returns.

  export <code> [--out FILE] [--id N] [--start-from-hit-id N]
      Start a CSV export, wait until it is ready, and download it.
      --id resumes export N and does not start another one.
      --start-from-hit-id posts start_from_hit_id so the file continues
      after that hit. It cannot be combined with --id.
      Without --out the CSV is written to stdout. With --out the bytes are
      written to a temporary file in the same directory and renamed into
      place when the download finishes. The file mode is 0600.
      If the export is still running after 5 minutes, the error includes
      gcli export <code> --id N. A deleted file is not replaced with a new
      export. JSON includes last_hit_id when the API sends it.
      GoatCounter allows a new export about once an hour, keeps the file
      for about 24 hours, and only stores individual pageviews when that
      setting is enabled.

Global flags:
  --json    Print one JSON document on stdout. Errors are JSON on stderr.
  --url     API origin. Use this for a self-hosted GoatCounter, or pass an
            existing https://<code>.goatcounter.com when listing or creating sites.
            A trailing /api/v0 is accepted and removed.
  --help    Show this text.
  --version Print the version.

The API token is GOATCOUNTER_TOKEN, or token= in the config file:
  ~/.config/goatcounter/config
  %APPDATA%\goatcounter\config
The file must be mode 0600 on Unix. Optional url= in that file is used when
--url is not set. snippet does not fail on a missing file, an unset HOME or
APPDATA, or a loose mode: it uses https://<code>.goatcounter.com, and --url
skips the file. Do not put the token in arguments, URLs, or the command line.

Host selection:
  --url, then url= in the config file, then https://<code>.goatcounter.com.
  On goatcounter.com with more than one site, leave url unset and pass --url
  only for "sites", "site create", "site get", "site update", and "whoami". A config url is for a self-hosted origin
  or a single site you always call.

Exit codes:
  0  success
  1  the API request failed, or the network failed
  2  the command line is wrong
  3  no token, the config file is readable by others, or the API returned 401 or 403
`
