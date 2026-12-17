package server

import (
	"net"
	"net/http"
	"slices"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Path is where Handler serves MCP.
const Path = "/mcp"

// MaxRequestBytes bounds an MCP request body: a document of
// parse.MaxSourceBytes, JSON-escaped, fits inside.
const MaxRequestBytes = 8 << 20

// HTTPOptions configure Handler.
type HTTPOptions struct {
	// AllowedHosts, when set, are the only Host header values accepted,
	// with or without a port; others get 403. Requests that arrive on a
	// loopback address are also checked by the SDK's DNS rebinding
	// protection.
	AllowedHosts []string
	// AllowedOrigins are origins, such as https://app.example.com, trusted
	// beyond the server's own. A request whose Origin is another site gets
	// 403, as the MCP specification requires.
	AllowedOrigins []string
}

// Handler serves s over MCP's streamable HTTP transport at Path, statelessly,
// with a health check at GET /healthz.
func Handler(s *mcp.Server, o HTTPOptions) (http.Handler, error) {
	origins := http.NewCrossOriginProtection()
	for _, origin := range o.AllowedOrigins {
		if err := origins.AddTrustedOrigin(origin); err != nil {
			return nil, err
		}
	}
	var h http.Handler = origins.Handler(mcp.NewStreamableHTTPHandler(
		func(*http.Request) *mcp.Server { return s },
		&mcp.StreamableHTTPOptions{Stateless: true, MaxRequestBodyBytes: MaxRequestBytes},
	))
	if len(o.AllowedHosts) > 0 {
		h = hosts(o.AllowedHosts, h)
	}
	mux := http.NewServeMux()
	mux.Handle(Path, h)
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = w.Write([]byte("ok\n"))
	})
	return mux, nil
}

func hosts(allowed []string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host := r.Host
		if h, _, err := net.SplitHostPort(host); err == nil {
			host = h
		}
		if !slices.ContainsFunc(allowed, func(a string) bool { return strings.EqualFold(a, host) || strings.EqualFold(a, r.Host) }) {
			http.Error(w, "Forbidden: Host not allowed", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// IsLoopback reports whether a listen address binds only a loopback
// interface, such as 127.0.0.1:3000 or [::1]:3000.
func IsLoopback(addr string) bool {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return false
	}
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}
