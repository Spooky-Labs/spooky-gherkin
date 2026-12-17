// Command checklatest fails unless every Cucumber module this module builds
// on is required at its latest release, so that spooky-gherkin always parses
// the newest Gherkin. CI runs it on every pull request and every day.
//
//	go run ./internal/checklatest
//
// A new major release of a Go module has a new module path (gherkin/go/v43
// becomes gherkin/go/v44), which neither "go list -u" nor Dependabot offers,
// so this asks the Go module proxy for the next major versions too.
package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"

	"golang.org/x/mod/semver"
)

var proxy = "https://proxy.golang.org"

var client = &http.Client{Timeout: 30 * time.Second}

var major = regexp.MustCompile(`^(.*)/v(\d+)$`)

type module struct {
	Path, Version string
	Indirect      bool
}

func main() {
	out, err := exec.Command("go", "list", "-m", "-json", "all").Output()
	if err != nil {
		fail("go list: %v", err)
	}
	behind := 0
	dec := json.NewDecoder(strings.NewReader(string(out)))
	for dec.More() {
		var m module
		if err := dec.Decode(&m); err != nil {
			fail("go list output: %v", err)
		}
		if !strings.HasPrefix(m.Path, "github.com/cucumber/") || m.Indirect {
			continue
		}
		latestPath, latest, err := newest(m.Path)
		if err != nil {
			fail("%s: %v", m.Path, err)
		}
		if latestPath == m.Path && semver.Compare(m.Version, latest) >= 0 {
			fmt.Printf("ok      %s %s\n", m.Path, m.Version)
			continue
		}
		behind++
		fmt.Printf("BEHIND  %s %s: the latest release is %s %s\n", m.Path, m.Version, latestPath, latest)
	}
	if behind > 0 {
		fail("%d Cucumber module(s) are not at their latest release: move the requirement (a new major version is a new import path), run scripts/fetch-testdata.sh, then go test ./...", behind)
	}
}

// newest returns the latest version of a module path's newest major version.
func newest(path string) (string, string, error) {
	best, version, err := latest(path)
	if err != nil {
		return "", "", err
	}
	if m := major.FindStringSubmatch(path); m != nil {
		n, _ := strconv.Atoi(m[2])
		for next := n + 1; ; next++ {
			p := fmt.Sprintf("%s/v%d", m[1], next)
			v, err := latestOrNone(p)
			if err != nil {
				return "", "", err
			}
			if v == "" {
				break
			}
			best, version = p, v
		}
	}
	return best, version, nil
}

func latest(path string) (string, string, error) {
	v, err := latestOrNone(path)
	if err == nil && v == "" {
		err = fmt.Errorf("the module proxy has no release of %s", path)
	}
	return path, v, err
}

// latestOrNone asks the module proxy for a path's latest version; "" when
// the path has none.
func latestOrNone(path string) (string, error) {
	res, err := client.Get(proxy + "/" + strings.ToLower(path) + "/@latest")
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	switch res.StatusCode {
	case http.StatusOK:
	case http.StatusNotFound, http.StatusGone:
		return "", nil
	default:
		return "", fmt.Errorf("%s answered %s", proxy, res.Status)
	}
	var info struct{ Version string }
	if err := json.NewDecoder(res.Body).Decode(&info); err != nil {
		return "", err
	}
	return info.Version, nil
}

func fail(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "checklatest: "+format+"\n", args...)
	os.Exit(1)
}
