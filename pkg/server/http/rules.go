package http

import (
	"context"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync/atomic"

	"github.com/rakunlabs/ada"
)

type RouterHandler interface {
	Handle(pattern string, handler http.Handler, middlewares ...func(http.Handler) http.Handler)
	ServeHTTP(w http.ResponseWriter, r *http.Request)
}

// RuleRouter is a routing table keyed by host and entrypoint. It is built once
// and then treated as immutable; dynamic updates swap a whole new RuleRouter
// through a RuleSwitch.
type RuleRouter struct {
	ruleMux map[RuleSelection]RouterHandler

	entrypoint string
}

type RuleSelection struct {
	Host       string
	Entrypoint string
}

func NewRuleRouter() *RuleRouter {
	return &RuleRouter{
		ruleMux: make(map[RuleSelection]RouterHandler),
	}
}

// Serve implements the http.Handler interface with changing entrypoint selection.
func (s RuleRouter) Serve(entrypoint string) http.Handler {
	s.entrypoint = entrypoint
	return &s
}

func (s *RuleRouter) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.serve(s.entrypoint, w, r)
}

func (s *RuleRouter) serve(entrypoint string, w http.ResponseWriter, r *http.Request) {
	found := s.match(hostSanitizer(r.Host), entrypoint)
	if found == nil {
		notFound(w)

		return
	}

	found.ServeHTTP(w, r)
}

// match selects the handler for host in order: exact host, the longest
// wildcard host ("*.example.com" matches "api.example.com" and
// "a.b.example.com"), then the host-less rule.
func (s *RuleRouter) match(host, entrypoint string) RouterHandler {
	if host != "" {
		if v := s.ruleMux[RuleSelection{Host: host, Entrypoint: entrypoint}]; v != nil {
			return v
		}

		for i := strings.IndexByte(host, '.'); i > 0; {
			if v := s.ruleMux[RuleSelection{Host: "*" + host[i:], Entrypoint: entrypoint}]; v != nil {
				return v
			}

			next := strings.IndexByte(host[i+1:], '.')
			if next < 0 {
				break
			}

			i += next + 1
		}
	}

	return s.ruleMux[RuleSelection{Entrypoint: entrypoint}]
}

func (s *RuleRouter) SetRule(selection RuleSelection) {
	selection.Host = hostSanitizer(selection.Host)
	if _, ok := s.ruleMux[selection]; !ok {
		s.ruleMux[selection] = newDecodedMux()
	}
}

// decodedMux selects routes on the decoded path, so an encoded slash counts
// as a separator: GET /admin%2Fusers is routed through "/admin/*" and the
// middlewares guarding it. ada.Mux on its own keeps "%2F" inside a segment,
// which would hand that request to a broader route such as "/*" while an
// upstream that decodes %2F still serves /admin/users. Routes here are path
// rules for a proxy, not resource names, so they follow the decoded form.
//
// Handlers still get the request URL as received, so the escaped path is
// what is forwarded upstream.
type decodedMux struct {
	*ada.Mux
}

func newDecodedMux() decodedMux {
	return decodedMux{Mux: ada.NewMux()}
}

func (m decodedMux) Handle(pattern string, handler http.Handler, middlewares ...func(http.Handler) http.Handler) {
	m.Mux.Handle(pattern, restoreURL(handler), middlewares...)
}

func (m decodedMux) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.RawPath == "" {
		m.Mux.ServeHTTP(w, r)

		return
	}

	u := *r.URL
	u.RawPath = ""

	r2 := r.WithContext(context.WithValue(r.Context(), originalURLKey{}, r.URL))
	r2.URL = &u

	m.Mux.ServeHTTP(w, r2)
}

type originalURLKey struct{}

// restoreURL puts back the URL decodedMux matched without, keeping only the
// copy's path values and pattern.
func restoreURL(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if orig, ok := r.Context().Value(originalURLKey{}).(*url.URL); ok {
			u := *orig
			r.URL = &u
		}

		next.ServeHTTP(w, r)
	})
}

func (s *RuleRouter) GetMux(r RuleSelection) RouterHandler {
	r.Host = hostSanitizer(r.Host)
	return s.ruleMux[r]
}

// RuleSwitch serves requests from the currently stored RuleRouter, allowing
// the routing table to be replaced atomically while servers keep running.
type RuleSwitch struct {
	current atomic.Pointer[RuleRouter]
}

func NewRuleSwitch() *RuleSwitch {
	s := &RuleSwitch{}
	s.current.Store(NewRuleRouter())

	return s
}

func (s *RuleSwitch) Store(r *RuleRouter) {
	s.current.Store(r)
}

func (s *RuleSwitch) Load() *RuleRouter {
	return s.current.Load()
}

// Serve returns an http.Handler for the entrypoint that always routes with the
// latest stored RuleRouter.
func (s *RuleSwitch) Serve(entrypoint string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.current.Load().serve(entrypoint, w, r)
	})
}

func notFound(w http.ResponseWriter) {
	w.WriteHeader(http.StatusNotFound)
	_, _ = w.Write([]byte("404 not found - turna"))
}

// hostSanitizer returns the host without port, lower case and without a
// trailing dot, as host names are case insensitive and "example.com." is
// the same host as "example.com".
func hostSanitizer(host string) string {
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	} else if !strings.HasPrefix(host, "[") {
		host = strings.SplitN(host, ":", 2)[0]
	}

	return strings.TrimSuffix(strings.ToLower(host), ".")
}
