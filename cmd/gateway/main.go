package main

import (
	"context"
	api "github.com/example/beexhamter-gateway/internal/delivery/http"
	"github.com/example/beexhamter-gateway/internal/domain"
	"github.com/example/beexhamter-gateway/internal/infrastructure"
	"github.com/example/beexhamter-gateway/internal/usecase"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
)

// main wires and runs the gateway.
func main() {
	path := os.Getenv("CONFIG")
	if path == "" {
		path = "config.yaml"
	}
	cfg, err := infrastructure.LoadConfig(path)
	if err != nil {
		panic(err)
	}
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	limiter := infrastructure.NewRedisRateLimiter(nil)
	breaker := infrastructure.NewGoBreakerAdapter(nil)
	dispatcher := infrastructure.NewReverseProxyDispatcher()
	verifier := infrastructure.NewJWTVerifier(cfg.JWT.ParsedKey, cfg.JWT.Audience, cfg.JWT.Issuer)
	routes := routes(cfg)
	srv := api.NewServer(routes, usecase.NewDispatchRequestUseCase(dispatcher, breaker), usecase.NewEvaluateRateLimitUseCase(limiter), usecase.NewVerifyTokenUseCase(verifier), logger, func(ctx context.Context) error { return nil })
	srv.SetOptions(cfg.Server.BodyLimitBytes, cfg.Server.TrustProxyHeaders, api.CORSConfig{AllowedOrigins: cfg.CORS.AllowedOrigins, AllowedMethods: cfg.CORS.AllowedMethods, AllowedHeaders: cfg.CORS.AllowedHeaders, AllowCredentials: cfg.CORS.AllowCredentials})
	hs := &http.Server{Addr: cfg.Server.Addr, Handler: srv.Mux()}
	go func() {
		if err := hs.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			logger.Error("server", "err", err)
		}
	}()
	ch := make(chan os.Signal, 1)
	signal.Notify(ch, syscall.SIGINT, syscall.SIGTERM)
	<-ch
	ctx, cancel := context.WithTimeout(context.Background(), cfg.Server.ShutdownTimeout)
	defer cancel()
	hs.Shutdown(ctx)
}
func routes(c infrastructure.Config) []domain.Route {
	out := []domain.Route{}
	for _, r := range c.Routes {
		bs := []domain.Backend{}
		for i, u := range r.Backends {
			bs = append(bs, domain.Backend{ID: r.ID + ":" + string(rune('a'+i)), URL: u})
		}
		out = append(out, domain.Route{ID: r.ID, Prefix: r.Prefix, Methods: r.Methods, Backends: bs, Enabled: r.Enabled, AuthRequired: r.AuthRequired, RateLimit: domain.RateLimitConfig{Enabled: r.RateLimit.Enabled, Rate: r.RateLimit.Rate, Capacity: r.RateLimit.Capacity, FailClosed: r.RateLimit.FailClosed, Identifier: r.RateLimit.Identifier}})
	}
	return out
}
