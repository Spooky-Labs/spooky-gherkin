// Command spooky-gherkin serves Gherkin tools over MCP: over stdio by
// default, or over streamable HTTP with -http.
//
//	spooky-gherkin                      # stdio
//	spooky-gherkin -http 127.0.0.1:3000 # http://127.0.0.1:3000/mcp
//
// Environment:
//
//	SPOOKY_GHERKIN_RATE_LIMIT  tool calls a minute, default 600; 0 for no limit
//	MCP_ALLOWED_HOSTS          comma-separated Host values accepted over HTTP;
//	                           required when -http binds a non-loopback address
//	MCP_ALLOWED_ORIGINS        comma-separated origins trusted over HTTP
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/spooky-labs/spooky-gherkin/parse"
	"github.com/spooky-labs/spooky-gherkin/server"
)

type config struct {
	http           string
	version        bool
	callsPerMinute int
	allowedHosts   []string
	allowedOrigins []string
}

func parseConfig(args []string, getenv func(string) string, stderr io.Writer) (config, error) {
	fs := flag.NewFlagSet("spooky-gherkin", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var c config
	fs.StringVar(&c.http, "http", "", "serve streamable HTTP at this address, such as 127.0.0.1:3000, instead of stdio")
	fs.BoolVar(&c.version, "version", false, "print the version and the Gherkin version, and exit")
	if err := fs.Parse(args); err != nil {
		return config{}, err
	}
	if fs.NArg() > 0 {
		return config{}, fmt.Errorf("unexpected argument %q", fs.Arg(0))
	}
	c.callsPerMinute = 600
	if v := getenv("SPOOKY_GHERKIN_RATE_LIMIT"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 0 {
			return config{}, fmt.Errorf("SPOOKY_GHERKIN_RATE_LIMIT must be a whole number of calls a minute, or 0 for no limit, not %q", v)
		}
		c.callsPerMinute = n
	}
	c.allowedHosts = list(getenv("MCP_ALLOWED_HOSTS"))
	c.allowedOrigins = list(getenv("MCP_ALLOWED_ORIGINS"))
	if c.http != "" && !server.IsLoopback(c.http) && len(c.allowedHosts) == 0 {
		return config{}, fmt.Errorf("-http %s binds a non-loopback address: set MCP_ALLOWED_HOSTS to the Host values clients use, so that DNS rebinding cannot reach the server", c.http)
	}
	return c, nil
}

func list(v string) []string {
	var out []string
	for _, s := range strings.Split(v, ",") {
		if s = strings.TrimSpace(s); s != "" {
			out = append(out, s)
		}
	}
	return out
}

func main() {
	c, err := parseConfig(os.Args[1:], os.Getenv, os.Stderr)
	if errors.Is(err, flag.ErrHelp) {
		return
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "spooky-gherkin:", err)
		os.Exit(2)
	}
	if c.version {
		fmt.Printf("spooky-gherkin %s (Gherkin %s)\n", server.Version, parse.GherkinVersion)
		return
	}
	log := slog.New(slog.NewJSONHandler(os.Stderr, nil))
	if err := run(c, log); err != nil {
		log.Error("spooky-gherkin stopped", "error", err)
		os.Exit(1)
	}
}

func run(c config, log *slog.Logger) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	s := server.New(server.Options{CallsPerMinute: c.callsPerMinute})
	if c.http == "" {
		return s.Run(ctx, &mcp.StdioTransport{})
	}
	h, err := server.Handler(s, server.HTTPOptions{AllowedHosts: c.allowedHosts, AllowedOrigins: c.allowedOrigins})
	if err != nil {
		return err
	}
	srv := &http.Server{
		Addr:              c.http,
		Handler:           h,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       120 * time.Second,
	}
	errc := make(chan error, 1)
	go func() { errc <- srv.ListenAndServe() }()
	log.Info("spooky-gherkin listening", "url", "http://"+c.http+server.Path, "version", server.Version, "gherkin", parse.GherkinVersion)
	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
	}
	shutdown, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdown); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
