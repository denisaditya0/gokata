package main

import (
	"errors"
	"flag"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"

	"github.com/denisaditya0/gokata/web"
)

func main() { os.Exit(run(os.Args[1:])) }

func run(args []string) int {
	fs := flag.NewFlagSet("gokata-web", flag.ContinueOnError)
	addr := fs.String("addr", "127.0.0.1:8081", "listen address (loopback by default)")
	api := fs.String("api", "http://127.0.0.1:8080", "gokata REST API base URL")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	base, err := validateAPI(*api)
	if err != nil {
		fmt.Fprintf(os.Stderr, "gokata-web: --api must be an absolute http(s) URL without a path, query or credentials: %v\n", err)
		return 2
	}
	if !loopback(*addr) {
		fmt.Fprintln(os.Stderr, "gokata-web: WARNING: non-loopback bind without authentication; put auth and TLS in front of this server")
	}
	fmt.Fprintf(os.Stderr, "gokata-web: serving on %s from %s\n", *addr, base)
	if err := http.ListenAndServe(*addr, webui.New(base)); err != nil {
		fmt.Fprintf(os.Stderr, "gokata-web: %v\n", err)
		return 1
	}
	return 0
}

func loopback(addr string) bool {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		host = addr
	}
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func validateAPI(value string) (string, error) {
	if strings.ContainsAny(value, "?#") {
		return "", errors.New("query and fragment are not allowed")
	}
	parsed, err := url.Parse(value)
	if err != nil {
		return "", err
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return "", errors.New("scheme must be http or https")
	}
	if parsed.Host == "" {
		return "", errors.New("missing host")
	}
	if parsed.User != nil {
		return "", errors.New("credentials are not allowed")
	}
	if parsed.Path != "" && parsed.Path != "/" {
		return "", errors.New("path is not allowed")
	}
	if parsed.RawQuery != "" || parsed.Fragment != "" {
		return "", errors.New("query and fragment are not allowed")
	}
	return strings.TrimRight(value, "/"), nil
}
