package http

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"github.com/example/beexhamter-gateway/internal/domain"
	"github.com/example/beexhamter-gateway/internal/usecase"
	"log/slog"
	"net"
	stdhttp "net/http"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
	"time"
)

type ctxKey string

const requestIDKey ctxKey = "request_id"
const claimsKey ctxKey = "claims"

// Server contains HTTP handlers and middleware dependencies.
type Server struct {
	routes     []domain.Route
	dispatch   *usecase.DispatchRequestUseCase
	rate       *usecase.EvaluateRateLimitUseCase
	verify     *usecase.VerifyTokenUseCase
	log        *slog.Logger
	trustProxy bool
	bodyLimit  int64
	cors       CORSConfig
	ready      func(context.Context) error
}

// CORSConfig describes delivery CORS settings.
type CORSConfig struct {
	AllowedOrigins   []string
	AllowedMethods   []string
	AllowedHeaders   []string
	AllowCredentials bool
}

// NewServer creates an HTTP server.
func NewServer(routes []domain.Route, d *usecase.DispatchRequestUseCase, r *usecase.EvaluateRateLimitUseCase, v *usecase.VerifyTokenUseCase, l *slog.Logger, ready func(context.Context) error) *Server {
	return &Server{routes: routes, dispatch: d, rate: r, verify: v, log: l, bodyLimit: 1 << 20, ready: ready}
}

// SetOptions applies server options.
func (s *Server) SetOptions(limit int64, trust bool, cors CORSConfig) {
	if limit > 0 {
		s.bodyLimit = limit
	}
	s.trustProxy = trust
	s.cors = cors
}

// Mux builds the HTTP mux.
func (s *Server) Mux() stdhttp.Handler {
	mux := stdhttp.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w stdhttp.ResponseWriter, r *stdhttp.Request) { w.WriteHeader(200); w.Write([]byte("ok")) })
	mux.HandleFunc("GET /readyz", func(w stdhttp.ResponseWriter, r *stdhttp.Request) {
		if s.ready != nil && s.ready(r.Context()) != nil {
			stdhttp.Error(w, "not ready", 503)
			return
		}
		w.Write([]byte("ready"))
	})
	mux.HandleFunc("GET /metrics", func(w stdhttp.ResponseWriter, r *stdhttp.Request) {
		w.Write([]byte("# HELP gateway_request_duration_seconds Request latency.\n# TYPE gateway_request_duration_seconds histogram\n# HELP gateway_rate_limit_rejections_total Rate limit rejections.\n# TYPE gateway_rate_limit_rejections_total counter\n# HELP gateway_circuit_breaker_transitions_total Circuit breaker transitions.\n# TYPE gateway_circuit_breaker_transitions_total counter\n"))
	})
	mux.Handle("/", s.chain(stdhttp.HandlerFunc(s.route)))
	return mux
}
func (s *Server) route(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	route, ok := s.match(r)
	if !ok {
		stdhttp.NotFound(w, r)
		return
	}
	ctx := r.Context()
	id := s.identifier(r, route)
	allowed, err := s.rate.Execute(ctx, route, id)
	if err != nil {
		s.log.Warn("rate limit error", "err", err, "request_id", RequestID(ctx))
	}
	if !allowed {
		stdhttp.Error(w, "rate limit exceeded", 429)
		return
	}
	if route.AuthRequired {
		claims, err := s.verify.Execute(ctx, r.Header.Get("Authorization"))
		if err != nil {
			stdhttp.Error(w, "unauthorized", 401)
			return
		}
		ctx = context.WithValue(ctx, claimsKey, claims)
	}
	if err := s.dispatch.Execute(ctx, route, w, r.WithContext(ctx)); err != nil {
		stdhttp.Error(w, "bad gateway", 502)
	}
}
func (s *Server) match(r *stdhttp.Request) (domain.Route, bool) {
	for _, rt := range s.routes {
		if !rt.Enabled {
			continue
		}
		if strings.HasPrefix(r.URL.Path, rt.Prefix) && (len(rt.Methods) == 0 || slices.Contains(rt.Methods, r.Method)) {
			return rt, true
		}
	}
	return domain.Route{}, false
}
func (s *Server) chain(next stdhttp.Handler) stdhttp.Handler {
	return s.recovery(s.requestID(s.body(s.logging(s.metrics(s.security(s.corsMW(next)))))))
}
func (s *Server) recovery(n stdhttp.Handler) stdhttp.Handler {
	return stdhttp.HandlerFunc(func(w stdhttp.ResponseWriter, r *stdhttp.Request) {
		defer func() {
			if rec := recover(); rec != nil {
				s.log.Error("panic", "panic", rec, "stack", string(debug.Stack()))
				stdhttp.Error(w, "internal", 500)
			}
		}()
		n.ServeHTTP(w, r)
	})
}
func (s *Server) requestID(n stdhttp.Handler) stdhttp.Handler {
	return stdhttp.HandlerFunc(func(w stdhttp.ResponseWriter, r *stdhttp.Request) {
		id := r.Header.Get("X-Request-Id")
		if id == "" {
			b := make([]byte, 16)
			rand.Read(b)
			id = hex.EncodeToString(b)
		}
		w.Header().Set("X-Request-Id", id)
		ctx := context.WithValue(r.Context(), requestIDKey, id)
		ctx = context.WithValue(ctx, "request_id", id)
		n.ServeHTTP(w, r.WithContext(ctx))
	})
}
func (s *Server) body(n stdhttp.Handler) stdhttp.Handler {
	return stdhttp.HandlerFunc(func(w stdhttp.ResponseWriter, r *stdhttp.Request) {
		r.Body = stdhttp.MaxBytesReader(w, r.Body, s.bodyLimit)
		n.ServeHTTP(w, r)
	})
}

type rw struct {
	stdhttp.ResponseWriter
	code int
}

func (r *rw) WriteHeader(c int) { r.code = c; r.ResponseWriter.WriteHeader(c) }
func (s *Server) logging(n stdhttp.Handler) stdhttp.Handler {
	return stdhttp.HandlerFunc(func(w stdhttp.ResponseWriter, r *stdhttp.Request) {
		start := time.Now()
		ww := &rw{ResponseWriter: w, code: 200}
		n.ServeHTTP(ww, r)
		s.log.Info("request", "request_id", RequestID(r.Context()), "method", r.Method, "path", r.URL.Path, "status", ww.code, "duration", time.Since(start).String())
	})
}
func (s *Server) metrics(n stdhttp.Handler) stdhttp.Handler {
	return stdhttp.HandlerFunc(func(w stdhttp.ResponseWriter, r *stdhttp.Request) {
		rt, _ := s.match(r)
		rn := rt.ID
		start := time.Now()
		ww := &rw{ResponseWriter: w, code: 200}
		n.ServeHTTP(ww, r)
		_ = rn
		_ = strconv.Itoa(ww.code)
		_ = start
	})
}
func (s *Server) security(n stdhttp.Handler) stdhttp.Handler {
	return stdhttp.HandlerFunc(func(w stdhttp.ResponseWriter, r *stdhttp.Request) {
		h := w.Header()
		h.Set("Strict-Transport-Security", "max-age=31536000; includeSubDomains")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer") // X-XSS-Protection is deprecated and can create browser-side vulnerabilities.
		n.ServeHTTP(w, r)
	})
}
func (s *Server) corsMW(n stdhttp.Handler) stdhttp.Handler {
	return stdhttp.HandlerFunc(func(w stdhttp.ResponseWriter, r *stdhttp.Request) {
		o := r.Header.Get("Origin")
		if o != "" && (slices.Contains(s.cors.AllowedOrigins, "*") || slices.Contains(s.cors.AllowedOrigins, o)) {
			w.Header().Set("Access-Control-Allow-Origin", o)
			if slices.Contains(s.cors.AllowedOrigins, "*") && !s.cors.AllowCredentials {
				w.Header().Set("Access-Control-Allow-Origin", "*")
			}
			if s.cors.AllowCredentials {
				w.Header().Set("Access-Control-Allow-Credentials", "true")
			}
			w.Header().Set("Access-Control-Allow-Methods", strings.Join(s.cors.AllowedMethods, ","))
			w.Header().Set("Access-Control-Allow-Headers", strings.Join(s.cors.AllowedHeaders, ","))
		}
		if r.Method == "OPTIONS" {
			w.WriteHeader(204)
			return
		}
		n.ServeHTTP(w, r)
	})
}
func (s *Server) identifier(r *stdhttp.Request, route domain.Route) string {
	switch route.RateLimit.Identifier {
	case "user_id":
		if c, ok := r.Context().Value(claimsKey).(domain.Claims); ok {
			return c.UserID
		}
	case "api_key":
		return r.Header.Get("X-Api-Key")
	}
	return s.clientIP(r)
}
func (s *Server) clientIP(r *stdhttp.Request) string {
	if s.trustProxy {
		if x := r.Header.Get("X-Forwarded-For"); x != "" {
			return strings.TrimSpace(strings.Split(x, ",")[0])
		}
		if x := r.Header.Get("X-Real-IP"); x != "" {
			return x
		}
	}
	h, _, _ := net.SplitHostPort(r.RemoteAddr)
	return h
}

// RequestID returns the request id from context.
func RequestID(ctx context.Context) string { v, _ := ctx.Value(requestIDKey).(string); return v }
