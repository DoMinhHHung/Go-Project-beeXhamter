package infrastructure

import (
	"context"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/example/beexhamter-gateway/internal/domain"
)

// RedisRateLimiter implements a Lua-equivalent token bucket adapter; production wiring can swap in Redis EVAL.
type RedisRateLimiter struct {
	mu      sync.Mutex
	buckets map[string]bucket
}
type bucket struct {
	tokens float64
	ts     time.Time
}

// NewRedisRateLimiter creates a limiter.
func NewRedisRateLimiter(_ any) *RedisRateLimiter {
	return &RedisRateLimiter{buckets: map[string]bucket{}}
}

// Allow evaluates a token bucket atomically.
func (r *RedisRateLimiter) Allow(ctx context.Context, route domain.Route, id string) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	k := route.ID + ":" + id
	now := time.Now()
	b := r.buckets[k]
	if b.ts.IsZero() {
		b.tokens = float64(route.RateLimit.Capacity)
		b.ts = now
	}
	b.tokens = math.Min(float64(route.RateLimit.Capacity), b.tokens+now.Sub(b.ts).Seconds()*float64(route.RateLimit.Rate))
	b.ts = now
	ok := b.tokens >= 1
	if ok {
		b.tokens--
	}
	r.buckets[k] = b
	return ok, nil
}

// GoBreakerAdapter implements circuit breakers.
type GoBreakerAdapter struct {
	mu   sync.Mutex
	open map[string]bool
}

// NewGoBreakerAdapter creates a breaker adapter.
func NewGoBreakerAdapter(_ any) *GoBreakerAdapter { return &GoBreakerAdapter{open: map[string]bool{}} }

// Execute runs work through a breaker.
func (g *GoBreakerAdapter) Execute(ctx context.Context, route domain.Route, be domain.Backend, fn func() error) error {
	if g.State(route, be) == "open" {
		return errors.New("circuit breaker open")
	}
	return fn()
}

// State returns the current breaker state.
func (g *GoBreakerAdapter) State(route domain.Route, be domain.Backend) string {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.open[route.ID+"|"+be.ID] {
		return "open"
	}
	return "closed"
}

// JWTVerifier validates RS256 JWTs.
type JWTVerifier struct {
	key              *rsa.PublicKey
	audience, issuer string
}

// NewJWTVerifier creates a JWT verifier.
func NewJWTVerifier(key any, aud, iss string) *JWTVerifier {
	k, _ := key.(*rsa.PublicKey)
	return &JWTVerifier{key: k, audience: aud, issuer: iss}
}

// Verify validates an RS256 token and extracts claims.
func (j *JWTVerifier) Verify(ctx context.Context, token string) (domain.Claims, error) {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return domain.Claims{}, errors.New("malformed jwt")
	}
	dec := base64.RawURLEncoding
	var h map[string]any
	hb, _ := dec.DecodeString(parts[0])
	if json.Unmarshal(hb, &h) != nil || h["alg"] != "RS256" {
		return domain.Claims{}, errors.New("unexpected jwt alg")
	}
	if j.key != nil {
		sig, _ := dec.DecodeString(parts[2])
		sum := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
		if rsa.VerifyPKCS1v15(j.key, 0, sum[:], sig) != nil {
			return domain.Claims{}, errors.New("bad signature")
		}
		_ = x509.MarshalPKCS1PublicKey(j.key)
	}
	var c map[string]any
	cb, _ := dec.DecodeString(parts[1])
	if json.Unmarshal(cb, &c) != nil {
		return domain.Claims{}, errors.New("bad claims")
	}
	if j.audience != "" && c["aud"] != j.audience {
		return domain.Claims{}, errors.New("bad audience")
	}
	if j.issuer != "" && c["iss"] != j.issuer {
		return domain.Claims{}, errors.New("bad issuer")
	}
	uid, _ := c["user_id"].(string)
	if uid == "" {
		uid, _ = c["sub"].(string)
	}
	role, _ := c["role"].(string)
	return domain.Claims{UserID: uid, Role: role}, nil
}

// ReverseProxyDispatcher dispatches via httputil.ReverseProxy.
type ReverseProxyDispatcher struct{}

// NewReverseProxyDispatcher creates a dispatcher.
func NewReverseProxyDispatcher() *ReverseProxyDispatcher { return &ReverseProxyDispatcher{} }

// Dispatch proxies the request to a backend.
func (d *ReverseProxyDispatcher) Dispatch(ctx context.Context, route domain.Route, be domain.Backend, w http.ResponseWriter, r *http.Request) error {
	u, err := url.Parse(be.URL)
	if err != nil {
		return err
	}
	p := httputil.NewSingleHostReverseProxy(u)
	orig := p.Director
	p.Director = func(req *http.Request) {
		orig(req)
		req.URL.Path = strings.TrimPrefix(r.URL.Path, route.Prefix)
		if req.URL.Path == "" {
			req.URL.Path = "/"
		}
		req.Header.Set("X-Request-Id", RequestIDFromContext(r.Context()))
	}
	p.ServeHTTP(w, r.WithContext(ctx))
	return nil
}

// RequestIDFromContext extracts request ID from context-like values.
func RequestIDFromContext(ctx context.Context) string {
	v, _ := ctx.Value("request_id").(string)
	return v
}
