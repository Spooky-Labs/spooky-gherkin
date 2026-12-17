package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestNewestFindsANewMajorVersion(t *testing.T) {
	latest := map[string]string{
		"/github.com/cucumber/gherkin/go/v42/@latest":  "v42.0.1",
		"/github.com/cucumber/gherkin/go/v43/@latest":  "v43.1.1",
		"/github.com/cucumber/messages/go/v35/@latest": "v35.0.0",
	}
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		v, ok := latest[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(`{"Version":"` + v + `"}`))
	}))
	defer fake.Close()
	proxy = fake.URL
	for _, c := range []struct{ path, wantPath, wantVersion string }{
		{"github.com/cucumber/gherkin/go/v42", "github.com/cucumber/gherkin/go/v43", "v43.1.1"},
		{"github.com/cucumber/gherkin/go/v43", "github.com/cucumber/gherkin/go/v43", "v43.1.1"},
		{"github.com/cucumber/messages/go/v35", "github.com/cucumber/messages/go/v35", "v35.0.0"},
	} {
		p, v, err := newest(c.path)
		if err != nil || p != c.wantPath || v != c.wantVersion {
			t.Errorf("newest(%s) = %s %s %v, want %s %s", c.path, p, v, err, c.wantPath, c.wantVersion)
		}
	}
	if _, _, err := newest("github.com/cucumber/unknown/go/v1"); err == nil {
		t.Error("a module the proxy does not have is not an error")
	}
}
