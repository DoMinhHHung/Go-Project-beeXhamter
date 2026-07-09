package usecase

import (
	"context"
	"github.com/example/beexhamter-gateway/internal/domain"
	"net/http"
	"net/http/httptest"
	"testing"
)

type disp struct{ ids []string }

func (d *disp) Dispatch(ctx context.Context, r domain.Route, b domain.Backend, w http.ResponseWriter, req *http.Request) error {
	d.ids = append(d.ids, b.ID)
	w.WriteHeader(204)
	return nil
}

type br struct{}

func (br) Execute(ctx context.Context, r domain.Route, b domain.Backend, fn func() error) error {
	return fn()
}
func (br) State(domain.Route, domain.Backend) string { return "closed" }

type lim struct{}

func (lim) Allow(context.Context, domain.Route, string) (bool, error) { return false, nil }

type ver struct{}

func (ver) Verify(context.Context, string) (domain.Claims, error) {
	return domain.Claims{UserID: "u"}, nil
}
func TestDispatchRoundRobin(t *testing.T) {
	d := &disp{}
	u := NewDispatchRequestUseCase(d, br{})
	r := domain.Route{ID: "r", Backends: []domain.Backend{{ID: "a"}, {ID: "b"}}}
	for i := 0; i < 3; i++ {
		u.Execute(context.Background(), r, httptest.NewRecorder(), httptest.NewRequest("GET", "/", nil))
	}
	if got := d.ids; got[0] != "a" || got[1] != "b" || got[2] != "a" {
		t.Fatalf("bad rr %v", got)
	}
}
func TestRateLimitUseCase(t *testing.T) {
	ok, _ := NewEvaluateRateLimitUseCase(lim{}).Execute(context.Background(), domain.Route{RateLimit: domain.RateLimitConfig{Enabled: true}}, "id")
	if ok {
		t.Fatal("want rejected")
	}
}
func TestVerifyTokenUseCase(t *testing.T) {
	c, err := NewVerifyTokenUseCase(ver{}).Execute(context.Background(), "Bearer x")
	if err != nil || c.UserID != "u" {
		t.Fatal(err)
	}
}
