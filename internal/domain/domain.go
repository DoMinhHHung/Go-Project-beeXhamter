package domain

import (
	"context"
	"net/http"
	"time"
)

// Backend represents a backend replica URL for a route.
type Backend struct {
	ID  string
	URL string
}

// RateLimitConfig describes token bucket settings for a route.
type RateLimitConfig struct {
	Enabled    bool
	Rate       int
	Capacity   int
	FailClosed bool
	Identifier string
}

// CircuitBreakerConfig describes circuit breaker settings for a route backend.
type CircuitBreakerConfig struct {
	MaxRequests uint32
	Interval    time.Duration
	Timeout     time.Duration
}

// Route represents gateway routing configuration.
type Route struct {
	ID           string
	Prefix       string
	Methods      []string
	Backends     []Backend
	RateLimit    RateLimitConfig
	AuthRequired bool
	Enabled      bool
}

// ProxyDispatcher dispatches a request to a selected backend.
type ProxyDispatcher interface {
	Dispatch(ctx context.Context, route Route, backend Backend, w http.ResponseWriter, r *http.Request) error
}

// RateLimiter evaluates whether a request is allowed by a limiter.
type RateLimiter interface {
	Allow(ctx context.Context, route Route, identifier string) (bool, error)
}

// TokenVerifier validates a bearer token and returns authenticated claims.
type TokenVerifier interface {
	Verify(ctx context.Context, token string) (Claims, error)
}

// CircuitBreaker executes backend work behind a circuit breaker.
type CircuitBreaker interface {
	Execute(ctx context.Context, route Route, backend Backend, fn func() error) error
	State(route Route, backend Backend) string
}

// Claims contains authenticated user attributes.
type Claims struct {
	UserID string
	Role   string
}
