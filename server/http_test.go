package server_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/spooky-labs/spooky-gherkin/server"
)

func post(t *testing.T, h http.Handler, method string, header map[string]string) (*http.Response, map[string]any) {
	t.Helper()
	body := `{"jsonrpc":"2.0","id":1,"method":"` + method + `","params":{"_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28","io.modelcontextprotocol/clientCapabilities":{}}}}`
	r := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:3000"+server.Path, strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Accept", "application/json, text/event-stream")
	r.Header.Set("MCP-Protocol-Version", "2026-07-28")
	r.Header.Set("Mcp-Method", method)
	for k, v := range header {
		r.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	res := w.Result()
	b, _ := io.ReadAll(res.Body)
	text := string(b)
	if i := strings.Index(text, "data: "); i >= 0 {
		text = strings.TrimSpace(text[i+len("data: "):])
	}
	var out map[string]any
	_ = json.Unmarshal([]byte(text), &out)
	return res, out
}

func handler(t *testing.T, o server.HTTPOptions) http.Handler {
	t.Helper()
	h, err := server.Handler(server.New(server.Options{}), o)
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func TestHTTP(t *testing.T) {
	h := handler(t, server.HTTPOptions{})
	if res, out := post(t, h, "server/discover", nil); res.StatusCode != http.StatusOK || path(out, "result", "supportedVersions", 0) != "2026-07-28" {
		t.Errorf("discover: %d %v", res.StatusCode, out)
	}
	// The specification: an Origin header that is present and invalid gets 403.
	if res, _ := post(t, h, "server/discover", map[string]string{"Origin": "https://evil.example"}); res.StatusCode != http.StatusForbidden {
		t.Errorf("cross-site Origin: %d", res.StatusCode)
	}
	if res, _ := post(t, h, "server/discover", map[string]string{"Origin": "http://127.0.0.1:3000"}); res.StatusCode != http.StatusOK {
		t.Errorf("same-origin Origin: %d", res.StatusCode)
	}
	// A request at protocol version 2026-07-28 whose Mcp-Method header and
	// body disagree is rejected: 400 with -32020.
	if res, out := post(t, h, "server/discover", map[string]string{"Mcp-Method": "tools/list"}); res.StatusCode != http.StatusBadRequest || path(out, "error", "code") != -32020.0 {
		t.Errorf("header mismatch: %d %v", res.StatusCode, out)
	}
	// Methods of capabilities the server does not declare.
	for _, method := range []string{"prompts/list", "resources/list", "resources/templates/list", "completion/complete"} {
		if _, out := post(t, h, method, nil); path(out, "error", "code") != -32601.0 {
			t.Errorf("%s: %v", method, out)
		}
	}
	for _, c := range []struct {
		method, target string
		want           int
	}{
		{http.MethodGet, server.Path, http.StatusMethodNotAllowed},
		{http.MethodGet, "/healthz", http.StatusOK},
		{http.MethodGet, "/other", http.StatusNotFound},
	} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(c.method, "http://127.0.0.1:3000"+c.target, nil))
		if w.Code != c.want {
			t.Errorf("%s %s: %d, want %d", c.method, c.target, w.Code, c.want)
		}
	}
}

func TestAllowedHostsAndOrigins(t *testing.T) {
	h := handler(t, server.HTTPOptions{AllowedHosts: []string{"gherkin.internal"}, AllowedOrigins: []string{"https://app.example"}})
	for _, c := range []struct {
		host, origin string
		want         int
	}{
		{"gherkin.internal", "", http.StatusOK},
		{"gherkin.internal:8080", "", http.StatusOK},
		{"evil.example", "", http.StatusForbidden},
		{"gherkin.internal", "https://app.example", http.StatusOK},
		{"gherkin.internal", "https://evil.example", http.StatusForbidden},
	} {
		body := `{"jsonrpc":"2.0","id":1,"method":"server/discover","params":{"_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28","io.modelcontextprotocol/clientCapabilities":{}}}}`
		r := httptest.NewRequest(http.MethodPost, "http://"+c.host+server.Path, strings.NewReader(body))
		for k, v := range map[string]string{"Content-Type": "application/json", "Accept": "application/json, text/event-stream", "MCP-Protocol-Version": "2026-07-28", "Mcp-Method": "server/discover"} {
			r.Header.Set(k, v)
		}
		if c.origin != "" {
			r.Header.Set("Origin", c.origin)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != c.want {
			t.Errorf("Host %s, Origin %q: %d, want %d", c.host, c.origin, w.Code, c.want)
		}
	}
}

func TestIsLoopback(t *testing.T) {
	for addr, want := range map[string]bool{
		"127.0.0.1:3000": true, "[::1]:3000": true, "localhost:3000": true,
		":3000": false, "0.0.0.0:3000": false, "10.0.0.1:3000": false, "nonsense": false,
	} {
		if got := server.IsLoopback(addr); got != want {
			t.Errorf("IsLoopback(%q) = %v", addr, got)
		}
	}
}
