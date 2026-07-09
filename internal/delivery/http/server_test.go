package http

import (
	"context"
	"github.com/example/beexhamter-gateway/internal/domain"
	"github.com/example/beexhamter-gateway/internal/usecase"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
)

type d struct{ url string }

func (d) Dispatch(ctx context.Context, r domain.Route, b domain.Backend, w http.ResponseWriter, req *http.Request) error {
	w.Write([]byte("ok"))
	return nil
}

type b struct{}

func (b) Execute(ctx context.Context, r domain.Route, be domain.Backend, fn func() error) error {
	return fn()
}
func (b) State(domain.Route, domain.Backend) string { return "closed" }

type l struct{}

func (l) Allow(context.Context, domain.Route, string) (bool, error) { return true, nil }

type v struct{}

func (v) Verify(context.Context, string) (domain.Claims, error) {
	return domain.Claims{UserID: "u"}, nil
}
func TestMiddlewareHeadersAndMetrics(t *testing.T) {
	rt := domain.Route{ID: "r", Prefix: "/api", Methods: []string{"GET"}, Enabled: true, Backends: []domain.Backend{{ID: "b"}}}
	s := NewServer([]domain.Route{rt}, usecase.NewDispatchRequestUseCase(d{}, b{}), usecase.NewEvaluateRateLimitUseCase(l{}), usecase.NewVerifyTokenUseCase(v{}), slog.Default(), nil)
	s.SetOptions(100, false, CORSConfig{AllowedOrigins: []string{"*"}, AllowedMethods: []string{"GET"}})
	req := httptest.NewRequest("GET", "/api/x", nil)
	req.Header.Set("Origin", "https://x")
	rr := httptest.NewRecorder()
	s.Mux().ServeHTTP(rr, req)
	if rr.Code != 200 || rr.Header().Get("X-Request-Id") == "" || rr.Header().Get("Strict-Transport-Security") == "" || rr.Header().Get("Access-Control-Allow-Origin") != "*" {
		t.Fatalf("missing middleware: %d %#v", rr.Code, rr.Header())
	}
	m := httptest.NewRecorder()
	s.Mux().ServeHTTP(m, httptest.NewRequest("GET", "/metrics", nil))
	if m.Code != 200 {
		t.Fatal("metrics missing")
	}
}
