// Command edgeproxy is the combined test stack's edge
// (scripts/ci/e2e-combined.sh): the one address through which a browser,
// the tests and the radio's API reach radio.example.test,
// pager.example.test, auth.example.test and mail.example.test on one host,
// each a loopback port of its own. A cookie shared on example.test needs
// real names, not addresses, and no DNS on a test host has them.
//
// It's an HTTP proxy for the browser and the tests: an absolute request
// (GET http://radio.example.test/...) is forwarded, and a CONNECT, which
// Playwright's request contexts send even for http, is tunnelled. And
// it's a reverse proxy by Host for whoever reaches it as an origin, as the
// radio's API reaches Authentik's public address from its container. Only
// the names it's given are reached; anything else is answered 421.
//
//	edgeproxy -listen 127.0.0.1:18700 -listen 172.17.0.1:18700 \
//	  -route radio.example.test=127.0.0.1:18702 -route ...
//
// For tests only.
package main

import (
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httputil"
	"strings"
	"time"
)

type list []string

func (l *list) String() string     { return strings.Join(*l, ",") }
func (l *list) Set(v string) error { *l = append(*l, v); return nil }

func main() {
	var listens, routes list
	flag.Var(&listens, "listen", "an address to listen on (repeatable)")
	flag.Var(&routes, "route", "name=host:port (repeatable)")
	flag.Parse()
	to := map[string]string{}
	for _, r := range routes {
		name, addr, ok := strings.Cut(r, "=")
		if !ok {
			log.Fatalf("edgeproxy: -route %q: want name=host:port", r)
		}
		to[strings.ToLower(name)] = addr
	}
	if len(listens) == 0 || len(to) == 0 {
		log.Fatal("edgeproxy: -listen and -route are needed")
	}
	h := &edge{to: to}
	errs := make(chan error)
	for _, l := range listens {
		srv := &http.Server{Addr: l, Handler: h, ReadHeaderTimeout: 10 * time.Second}
		go func() { errs <- srv.ListenAndServe() }()
	}
	log.Fatal(<-errs)
}

type edge struct{ to map[string]string }

// target is where a request's name goes: the absolute URL's host, else the
// Host header's, without a port (the browser's default, 80, or one given).
func (e *edge) target(r *http.Request) (string, bool) {
	host := r.Host
	if r.URL.Host != "" {
		host = r.URL.Host
	}
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	addr, ok := e.to[strings.ToLower(host)]
	return addr, ok
}

func (e *edge) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	addr, ok := e.target(r)
	if !ok {
		http.Error(w, "not a name this edge serves", http.StatusMisdirectedRequest)
		return
	}
	if r.Method == http.MethodConnect {
		tunnel(w, addr)
		return
	}
	host := r.Host
	if r.URL.Host != "" {
		host = r.URL.Host
	}
	(&httputil.ReverseProxy{
		Rewrite: func(p *httputil.ProxyRequest) {
			p.Out.URL.Scheme, p.Out.URL.Host = "http", addr
			p.Out.Host = host
			p.SetXForwarded()
			p.Out.Header.Set("X-Forwarded-Proto", "http")
			p.Out.Header.Set("X-Forwarded-Host", host)
		},
		FlushInterval: -1,
	}).ServeHTTP(w, r)
}

// tunnel joins the client to addr, byte for byte.
func tunnel(w http.ResponseWriter, addr string) {
	up, err := net.DialTimeout("tcp", addr, 10*time.Second)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	hj, ok := w.(http.Hijacker)
	if !ok {
		up.Close()
		http.Error(w, "can't tunnel", http.StatusInternalServerError)
		return
	}
	down, buf, err := hj.Hijack()
	if err != nil {
		up.Close()
		return
	}
	fmt.Fprint(down, "HTTP/1.1 200 Connection established\r\n\r\n")
	if n := buf.Reader.Buffered(); n > 0 {
		b, _ := buf.Reader.Peek(n)
		_, _ = up.Write(b)
	}
	done := make(chan struct{}, 2)
	go func() { _, _ = io.Copy(up, down); done <- struct{}{} }()
	go func() { _, _ = io.Copy(down, up); done <- struct{}{} }()
	<-done
	up.Close()
	down.Close()
}
