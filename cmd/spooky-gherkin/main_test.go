package main

import (
	"context"
	"io"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func env(m map[string]string) func(string) string { return func(k string) string { return m[k] } }

func TestParseConfig(t *testing.T) {
	c, err := parseConfig(nil, env(nil), io.Discard)
	if err != nil || c.http != "" || c.callsPerMinute != 600 {
		t.Errorf("defaults: %+v %v", c, err)
	}
	c, err = parseConfig([]string{"-http", "0.0.0.0:8080"}, env(map[string]string{
		"MCP_ALLOWED_HOSTS": "a.internal, b.internal", "MCP_ALLOWED_ORIGINS": "https://x.example", "SPOOKY_GHERKIN_RATE_LIMIT": "0",
	}), io.Discard)
	if err != nil || !slices.Equal(c.allowedHosts, []string{"a.internal", "b.internal"}) || c.callsPerMinute != 0 || len(c.allowedOrigins) != 1 {
		t.Errorf("env: %+v %v", c, err)
	}
	for _, bad := range []struct {
		args []string
		env  map[string]string
		want string
	}{
		{[]string{"-http", ":8080"}, nil, "non-loopback"},
		{[]string{"-http", "0.0.0.0:8080"}, nil, "MCP_ALLOWED_HOSTS"},
		{nil, map[string]string{"SPOOKY_GHERKIN_RATE_LIMIT": "fast"}, "whole number"},
		{nil, map[string]string{"SPOOKY_GHERKIN_RATE_LIMIT": "-1"}, "whole number"},
		{[]string{"extra"}, nil, "unexpected argument"},
	} {
		if _, err := parseConfig(bad.args, env(bad.env), io.Discard); err == nil || !strings.Contains(err.Error(), bad.want) {
			t.Errorf("%v %v: %v, want an error with %q", bad.args, bad.env, err, bad.want)
		}
	}
}

// TestStdio builds the command and talks to it over stdio, as a local MCP
// client does.
func TestStdio(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "spooky-gherkin")
	if out, err := exec.Command("go", "build", "-o", bin, ".").CombinedOutput(); err != nil {
		t.Fatalf("go build: %v\n%s", err, out)
	}
	if out, err := exec.Command(bin, "-version").Output(); err != nil || !strings.Contains(string(out), "(Gherkin v43.") {
		t.Errorf("-version: %q %v", out, err)
	}
	client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil)
	cs, err := client.Connect(context.Background(), &mcp.CommandTransport{Command: exec.Command(bin)}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer cs.Close()
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: "gherkin_validate", Arguments: map[string]any{"source": "Feature: f\n"}})
	if err != nil || res.IsError {
		t.Fatalf("gherkin_validate over stdio: %v %v", err, res)
	}
}
