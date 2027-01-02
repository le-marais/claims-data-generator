package main

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"testing"
)

// fakeUI replaces the browser and the server, and records the address each
// was given. The server asks the page for its title before it returns.
func fakeUI(t *testing.T, browserErr error) (opened, served *string) {
	t.Helper()
	opened, served = new(string), new(string)
	oldOpen, oldServe := openBrowser, serve
	t.Cleanup(func() { openBrowser, serve = oldOpen, oldServe })
	openBrowser = func(url string) error { *opened = url; return browserErr }
	serve = func(ln net.Listener, h http.Handler) error {
		*served = "http://" + ln.Addr().String()
		go func() { _ = http.Serve(ln, h) }()
		res, err := http.Get(*served)
		if err != nil {
			return err
		}
		body, err := io.ReadAll(res.Body)
		if err != nil {
			return err
		}
		if err := res.Body.Close(); err != nil {
			return err
		}
		if !bytes.Contains(body, []byte("<title>claimsgen</title>")) {
			return fmt.Errorf("the page is not claimsgen's: %.80s", body)
		}
		return ln.Close()
	}
	return opened, served
}

func TestUIOpensTheBrowser(t *testing.T) {
	for name, c := range map[string]struct {
		args       []string
		opens      bool
		browserErr error
		want       string
	}{
		"no command, as when double-clicked": {nil, true, nil, "Close this window"},
		"ui":                                 {[]string{"ui"}, true, nil, "http://127.0.0.1:"},
		"ui without the browser":             {[]string{"ui", "--no-open"}, false, nil, "http://127.0.0.1:"},
		"its flags with no command":          {[]string{"--no-open"}, false, nil, "http://127.0.0.1:"},
		"no browser to open":                 {[]string{"ui"}, true, errors.New("none"), "Open that address in your browser"},
	} {
		t.Run(name, func(t *testing.T) {
			opened, served := fakeUI(t, c.browserErr)
			var stdout, stderr bytes.Buffer
			if code := run(c.args, &stdout, &stderr); code != 0 {
				t.Fatalf("exit code = %d, stderr %s", code, stderr.String())
			}
			if *served == "" {
				t.Fatal("the page was not served")
			}
			want := ""
			if c.opens {
				want = *served
			}
			if *opened != want {
				t.Errorf("opened %q, want %q", *opened, want)
			}
			if !strings.Contains(stdout.String(), *served) || !strings.Contains(stdout.String(), c.want) {
				t.Errorf("stdout %q should include %q and %q", stdout.String(), *served, c.want)
			}
		})
	}
}

// A second double-click finds the default port taken and still gets a page. A
// port asked for by number is an error when it is taken.
func TestUIWhenThePortIsTaken(t *testing.T) {
	busy, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = busy.Close() }()
	port := busy.Addr().(*net.TCPAddr).Port

	ln, err := listen(port, false)
	if err != nil {
		t.Fatalf("default port taken: %v, want another port", err)
	}
	if got := ln.Addr().(*net.TCPAddr); got.Port == port || !got.IP.IsLoopback() {
		t.Errorf("listening on %v, want another loopback port", got)
	}
	_ = ln.Close()

	opened, _ := fakeUI(t, nil)
	var stdout, stderr bytes.Buffer
	if code := run([]string{"ui", "--port", fmt.Sprint(port)}, &stdout, &stderr); code != 1 {
		t.Errorf("exit code = %d, want 1 for a taken --port", code)
	}
	if *opened != "" || !strings.Contains(stderr.String(), "try another --port") {
		t.Errorf("opened %q, stderr %q", *opened, stderr.String())
	}
}

func TestVersionAndHelp(t *testing.T) {
	old := version
	defer func() { version = old }()
	version = "v9.8.7"
	for name, c := range map[string]struct {
		args []string
		want string
	}{
		"version":   {[]string{"version"}, "claimsgen v9.8.7\n"},
		"--version": {[]string{"--version"}, "claimsgen v9.8.7\n"},
		"help":      {[]string{"help"}, usage},
		"--help":    {[]string{"--help"}, usage},
		"-h":        {[]string{"-h"}, usage},
	} {
		t.Run(name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			if code := run(c.args, &stdout, &stderr); code != 0 || stderr.Len() > 0 {
				t.Fatalf("exit code = %d, stderr %q", code, stderr.String())
			}
			if stdout.String() != c.want {
				t.Errorf("stdout = %q, want %q", stdout.String(), c.want)
			}
		})
	}
}

// A build that was given no version still says something.
func TestVersionOfADevelopmentBuild(t *testing.T) {
	if got := versionText(); got == "" || strings.ContainsAny(got, "\n ") {
		t.Errorf("version = %q, want one word", got)
	}
}
