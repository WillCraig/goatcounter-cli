package cli

import (
	"crypto/tls"
	"crypto/x509"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"testing"
)

// TestPostQuantumTLSDefaults guards the post-quantum posture recorded in
// SECURITY.md. It proves both halves:
//
//  1. The production default HTTP client (defaultHTTP) leaves Transport
//     nil, so the standard library's default transport and its TLS
//     defaults apply. If someone adds a custom Transport/tls.Config/
//     CurvePreferences to defaultHTTP, this fails.
//  2. A client that uses the standard library's default curve
//     preferences (CurvePreferences nil) completes a TLS 1.3 handshake
//     against a server restricted to only X25519MLKEM768. That group
//     is in the stdlib defaults only from Go 1.24 (see the go directive
//     in go.mod), so this fails on older toolchains. A classical-only
//     (X25519) client is tried first and must fail, which proves the
//     server really accepts nothing else — so the default client's
//     success can only mean it negotiated X25519MLKEM768.
//
// Go 1.24 does not export the negotiated group on
// tls.ConnectionState (its curveID is the unexported
// testingOnlyCurveID), so the only-server-accepts-MLKEM construction
// above is what pins the negotiated curve to X25519MLKEM768, on top
// of the asserted TLS 1.3 version.
//
// The server and the test-only client trust/curve config below are
// test code only; production code stays untouched. No network beyond
// loopback.
func TestPostQuantumTLSDefaults(t *testing.T) {
	if c := defaultHTTP(); c.Transport != nil {
		t.Fatalf("defaultHTTP().Transport = %T, want nil so stdlib TLS defaults apply", c.Transport)
	}

	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	srv.TLS = &tls.Config{
		CurvePreferences: []tls.CurveID{tls.X25519MLKEM768},
		MinVersion:       tls.VersionTLS13,
	}
	// The negative control below fails its handshake on purpose;
	// don't log that expected error.
	srv.Config.ErrorLog = log.New(io.Discard, "", 0)
	srv.StartTLS()
	defer srv.Close()

	cert := srv.Certificate()
	if cert == nil {
		t.Fatal("httptest server has no certificate")
	}
	pool := x509.NewCertPool()
	pool.AddCert(cert)

	newTestClient := func(curves []tls.CurveID) *http.Client {
		// Clone the stdlib default transport and set only the test
		// root trust (and, for the negative control, an explicit
		// classical-only curve list). CurvePreferences stays nil for
		// the default client so the stdlib defaults, which include
		// X25519MLKEM768 from Go 1.24, are what it offers.
		transport := http.DefaultTransport.(*http.Transport).Clone()
		transport.TLSClientConfig = &tls.Config{
			RootCAs:          pool,
			MinVersion:       tls.VersionTLS13,
			CurvePreferences: curves,
		}
		return &http.Client{Transport: transport}
	}

	// Negative control: a classical-only client must not be able to
	// handshake with a server that accepts only X25519MLKEM768.
	classical := newTestClient([]tls.CurveID{tls.X25519})
	resp, err := classical.Get(srv.URL)
	if err == nil {
		_ = resp.Body.Close()
		t.Fatal("X25519-only client handshook with X25519MLKEM768-only server; test server restriction is not effective")
	}

	def := newTestClient(nil)
	if got := def.Transport.(*http.Transport).TLSClientConfig.CurvePreferences; got != nil {
		t.Fatalf("test client CurvePreferences = %v, want nil (stdlib defaults)", got)
	}
	resp, err = def.Get(srv.URL)
	if err != nil {
		t.Fatalf("TLS handshake against X25519MLKEM768-only server failed: %v", err)
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, resp.Body)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want %d", resp.StatusCode, http.StatusOK)
	}
	if resp.TLS == nil {
		t.Fatal("response has no TLS connection state")
	}
	if resp.TLS.Version != tls.VersionTLS13 {
		t.Fatalf("TLS version = %#x, want %#x (TLS 1.3)", resp.TLS.Version, tls.VersionTLS13)
	}
	// The handshake succeeded against a server that accepts only
	// X25519MLKEM768 in TLS 1.3 (see the negative control above), so
	// the negotiated key-exchange group was X25519MLKEM768.
}
