package usecase

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"sync/atomic"

	"github.com/example/beexhamter-gateway/internal/domain"
)

// DispatchRequestUseCase selects a backend and dispatches requests.
type DispatchRequestUseCase struct {
	dispatcher domain.ProxyDispatcher
	breaker    domain.CircuitBreaker
	counters   syncMap
}
type syncMap struct {
	m atomic.Pointer[map[string]*uint64]
}

// NewDispatchRequestUseCase creates a dispatch use case.
func NewDispatchRequestUseCase(d domain.ProxyDispatcher, b domain.CircuitBreaker) *DispatchRequestUseCase {
	m := map[string]*uint64{}
	s := syncMap{}
	s.m.Store(&m)
	return &DispatchRequestUseCase{dispatcher: d, breaker: b, counters: s}
}

// Execute dispatches a request using round-robin backend selection.
func (u *DispatchRequestUseCase) Execute(ctx context.Context, route domain.Route, w http.ResponseWriter, r *http.Request) error {
	if len(route.Backends) == 0 {
		return errors.New("no backends")
	}
	idx := u.next(route.ID, len(route.Backends))
	be := route.Backends[idx]
	return u.breaker.Execute(ctx, route, be, func() error { return u.dispatcher.Dispatch(ctx, route, be, w, r) })
}
func (u *DispatchRequestUseCase) next(id string, n int) int {
	p := u.counters.m.Load()
	c := (*p)[id]
	if c == nil {
		v := uint64(0)
		np := map[string]*uint64{}
		for k, val := range *p {
			np[k] = val
		}
		np[id] = &v
		u.counters.m.Store(&np)
		c = &v
	}
	return int(atomic.AddUint64(c, 1)-1) % n
}

// EvaluateRateLimitUseCase evaluates request rate limits.
type EvaluateRateLimitUseCase struct{ limiter domain.RateLimiter }

// NewEvaluateRateLimitUseCase creates a rate-limit use case.
func NewEvaluateRateLimitUseCase(l domain.RateLimiter) *EvaluateRateLimitUseCase {
	return &EvaluateRateLimitUseCase{limiter: l}
}

// Execute returns whether the request is allowed.
func (u *EvaluateRateLimitUseCase) Execute(ctx context.Context, route domain.Route, id string) (bool, error) {
	if !route.RateLimit.Enabled {
		return true, nil
	}
	return u.limiter.Allow(ctx, route, id)
}

// VerifyTokenUseCase verifies JWT bearer tokens.
type VerifyTokenUseCase struct{ verifier domain.TokenVerifier }

// NewVerifyTokenUseCase creates a token verification use case.
func NewVerifyTokenUseCase(v domain.TokenVerifier) *VerifyTokenUseCase {
	return &VerifyTokenUseCase{verifier: v}
}

// Execute validates a bearer token and returns claims.
func (u *VerifyTokenUseCase) Execute(ctx context.Context, auth string) (domain.Claims, error) {
	tok := strings.TrimSpace(strings.TrimPrefix(auth, "Bearer "))
	if tok == "" || tok == auth {
		return domain.Claims{}, errors.New("missing bearer token")
	}
	return u.verifier.Verify(ctx, tok)
}
