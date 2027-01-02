package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os/exec"
	"runtime"

	"github.com/le-marais/claimsgen/internal/infrastructure/web"
)

// Replaced in tests, which have no browser and must not block.
var (
	openBrowser = startBrowser
	serve       = http.Serve
)

// startBrowser asks the operating system to open url in the default browser.
func startBrowser(url string) error {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	case "darwin":
		cmd = exec.Command("open", url)
	default:
		cmd = exec.Command("xdg-open", url)
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() { _ = cmd.Wait() }() // only to release the process
	return nil
}

// listen listens on a port of this machine only. When the port was not asked
// for by number and is taken, as when claimsgen is opened twice, it takes any
// free one.
func listen(port int, asked bool) (net.Listener, error) {
	ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
	if err == nil || asked {
		return ln, err
	}
	free, freeErr := net.Listen("tcp", "127.0.0.1:0")
	if freeErr != nil {
		return nil, errors.Join(err, freeErr)
	}
	return free, nil
}

func runUI(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("ui", flag.ContinueOnError)
	fs.SetOutput(stderr)
	port := fs.Int("port", 8080, "port to listen on")
	noOpen := fs.Bool("no-open", false, "do not open the page in the browser")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	asked := false
	fs.Visit(func(f *flag.Flag) { asked = asked || f.Name == "port" })
	ln, err := listen(*port, asked)
	if err != nil {
		fmt.Fprintf(stderr, "claimsgen: cannot listen on port %d (%v); try another --port\n", *port, err)
		return 1
	}
	url := "http://" + ln.Addr().String()
	fmt.Fprintf(stdout, "claimsgen ui: %s\n", url)
	if !*noOpen {
		if err := openBrowser(url); err != nil {
			fmt.Fprintln(stdout, "Open that address in your browser.")
		}
	}
	fmt.Fprintln(stdout, "Close this window or press Ctrl+C to stop claimsgen.")
	if err := serve(ln, web.NewServer()); err != nil {
		fmt.Fprintf(stderr, "claimsgen: %v\n", err)
		return 1
	}
	return 0
}
