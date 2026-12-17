package http

import (
	stdhttp "net/http"
	"net/http/httptest"
	"testing"

	"github.com/rakunlabs/ada"
)

func TestRuleRouterNestedWildcardRoute(t *testing.T) {
	for _, specificFirst := range []bool{true, false} {
		t.Run(map[bool]string{true: "specific first", false: "fallback first"}[specificFirst], func(t *testing.T) {
			inner := ada.NewMux()
			ok := func(w stdhttp.ResponseWriter, _ *stdhttp.Request) {
				w.WriteHeader(stdhttp.StatusNoContent)
			}
			inner.GET("/auth", ok)
			inner.GET("/auth/", ok)
			inner.GET("/auth/v1/info", ok)
			middleware := func(next stdhttp.Handler) stdhttp.Handler {
				inner.NotFound(next.ServeHTTP)
				return inner
			}

			router := NewRuleRouter()
			selection := RuleSelection{Entrypoint: "web"}
			router.SetRule(selection)
			mux := router.GetMux(selection)
			registerSpecific := func() {
				mux.Handle("/auth/*", middleware(stdhttp.NotFoundHandler()))
			}
			registerFallback := func() {
				mux.Handle("/*", stdhttp.HandlerFunc(func(w stdhttp.ResponseWriter, _ *stdhttp.Request) {
					w.WriteHeader(stdhttp.StatusTeapot)
				}))
			}
			if specificFirst {
				registerSpecific()
				registerFallback()
			} else {
				registerFallback()
				registerSpecific()
			}

			for _, tc := range []struct {
				path string
				code int
			}{
				{path: "/auth", code: stdhttp.StatusTeapot},
				{path: "/auth/", code: stdhttp.StatusNoContent},
				{path: "/auth/v1/info", code: stdhttp.StatusNoContent},
			} {
				rec := httptest.NewRecorder()
				req := httptest.NewRequest(stdhttp.MethodGet, tc.path, nil)
				router.Serve("web").ServeHTTP(rec, req)

				if rec.Code != tc.code {
					t.Fatalf("%s status = %d, want %d; body=%q", tc.path, rec.Code, tc.code, rec.Body.String())
				}
			}
		})
	}
}

func TestRuleRouterRootWildcardIncludesRoot(t *testing.T) {
	router := NewRuleRouter()
	selection := RuleSelection{Entrypoint: "web"}
	router.SetRule(selection)
	router.GetMux(selection).Handle("/*", stdhttp.HandlerFunc(func(w stdhttp.ResponseWriter, _ *stdhttp.Request) {
		w.WriteHeader(stdhttp.StatusNoContent)
	}))

	rec := httptest.NewRecorder()
	router.Serve("web").ServeHTTP(rec, httptest.NewRequest(stdhttp.MethodGet, "/", nil))
	if rec.Code != stdhttp.StatusNoContent {
		t.Fatalf("status = %d, want %d; body=%q", rec.Code, stdhttp.StatusNoContent, rec.Body.String())
	}
}

// An encoded slash is a separator when a rule is selected, so a path guarded
// by "/admin/*" can not reach the broader "/*" rule by spelling its slashes
// as %2F. The handler, and so the upstream, still gets the path as sent.
func TestRuleRouterEncodedSlash(t *testing.T) {
	router := NewRuleRouter()
	selection := RuleSelection{Entrypoint: "web"}
	router.SetRule(selection)
	mux := router.GetMux(selection)

	echo := func(name string) stdhttp.Handler {
		return stdhttp.HandlerFunc(func(w stdhttp.ResponseWriter, r *stdhttp.Request) {
			_, _ = w.Write([]byte(name + " " + r.URL.EscapedPath() + " " + r.PathValue("id")))
		})
	}
	mux.Handle("/admin/*", echo("admin"))
	mux.Handle("/items/{id}", echo("item"))
	mux.Handle("/*", echo("public"))

	for _, tc := range []struct{ target, want string }{
		{"/admin/users", "admin /admin/users "},
		{"/admin%2Fusers", "admin /admin%2Fusers "},
		{"/admin%2fusers", "admin /admin%2fusers "},
		{"/x/..%2Fadmin", "public /x/..%2Fadmin "},
		{"/items/a", "item /items/a a"},
		{"/items/a%2Fb", "public /items/a%2Fb "},
		{"/caf%C3%A9%2Fx", "public /caf%C3%A9%2Fx "},
	} {
		rec := httptest.NewRecorder()
		router.Serve("web").ServeHTTP(rec, httptest.NewRequest(stdhttp.MethodGet, tc.target, nil))

		if got := rec.Body.String(); got != tc.want {
			t.Errorf("%s = %q, want %q", tc.target, got, tc.want)
		}
	}
}

// A middleware mounted on a rule may route again with its own ada.Mux, which
// sees the escaped path: the auth UI sends URL client IDs as one segment.
func TestRuleRouterEncodedSlashReachesInnerMux(t *testing.T) {
	inner := ada.NewMux()
	inner.GET("/auth/v1/oauth/clients/{id}", func(w stdhttp.ResponseWriter, r *stdhttp.Request) {
		_, _ = w.Write([]byte(r.PathValue("id")))
	})

	router := NewRuleRouter()
	selection := RuleSelection{Entrypoint: "web"}
	router.SetRule(selection)
	router.GetMux(selection).Handle("/auth/*", inner)

	rec := httptest.NewRecorder()
	router.Serve("web").ServeHTTP(rec, httptest.NewRequest(stdhttp.MethodGet, "/auth/v1/oauth/clients/https%3A%2F%2Fclaude.ai%2Fx", nil))

	if got := rec.Body.String(); rec.Code != stdhttp.StatusOK || got != "https://claude.ai/x" {
		t.Fatalf("status %d, id %q", rec.Code, got)
	}
}

// Host names are case insensitive and may end with a dot.
func TestRuleRouterHostNormalization(t *testing.T) {
	router := NewRuleRouter()
	for _, host := range []string{"Example.com", "*.Wild.example.com"} {
		selection := RuleSelection{Host: host, Entrypoint: "web"}
		router.SetRule(selection)
		router.GetMux(selection).Handle("/*", stdhttp.HandlerFunc(func(w stdhttp.ResponseWriter, _ *stdhttp.Request) {
			w.WriteHeader(stdhttp.StatusNoContent)
		}))
	}

	for _, host := range []string{"example.com", "EXAMPLE.COM:8080", "example.com.", "api.wild.example.com", "API.Wild.Example.com."} {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(stdhttp.MethodGet, "/", nil)
		req.Host = host
		router.Serve("web").ServeHTTP(rec, req)
		if rec.Code != stdhttp.StatusNoContent {
			t.Errorf("host %q: status = %d", host, rec.Code)
		}
	}
}
