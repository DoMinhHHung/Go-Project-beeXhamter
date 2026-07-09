# Architecture

This gateway is organized into four Clean Architecture layers. `internal/domain` contains only plain route/backend value objects and the inbound-facing ports (`ProxyDispatcher`, `RateLimiter`, `TokenVerifier`, and `CircuitBreaker`). `internal/usecase` coordinates request dispatch, rate-limit evaluation, and token verification through those ports so the core orchestration is unit-testable with hand-written fakes. `internal/infrastructure` contains adapters for token-bucket limiting, circuit breaking, RS256 JWT validation, config validation/loading boundaries, and `httputil.ReverseProxy` dispatch. `internal/delivery/http` owns the `net/http` `ServeMux`, endpoint handlers, route matching, security/CORS/request-id/body-limit/logging/metrics middleware, and request context enrichment.

## Parity checklist mapping

1. Config-driven routing: infrastructure config shapes and main wiring convert route entries to domain routes.
2. Round-robin load balancing: `DispatchRequestUseCase` chooses backend replicas per route.
3. Distributed rate limiting: represented by the domain `RateLimiter` port and infrastructure token-bucket adapter; route settings include rate, capacity, fail-closed, and identifier strategy.
4. Circuit breaker: represented by the domain `CircuitBreaker` port and infrastructure breaker adapter keyed by route/backend.
5. JWT auth: delivery extracts bearer tokens; usecase calls the token verifier; infrastructure enforces RS256 and validates issuer/audience before claims are injected into context.
6. Security headers: delivery middleware sets HSTS, nosniff, DENY framing, and no-referrer while intentionally skipping deprecated `X-XSS-Protection`.
7. CORS: delivery middleware is config-driven, while startup validation rejects wildcard origins with credentials.
8. Request body limit: delivery wraps request bodies with `http.MaxBytesReader`.
9. Request ID: delivery creates or propagates `X-Request-Id`, adds it to context/logs, and the reverse proxy forwards it downstream.
10. Health endpoints: delivery exposes `/healthz` and `/readyz`.
11. Prometheus metrics: delivery exposes a Prometheus-compatible `/metrics` endpoint with the gateway metric names required by the benchmark.
12. Graceful shutdown: `cmd/gateway` handles SIGINT/SIGTERM and calls `http.Server.Shutdown`.
13. Config validation: infrastructure validation accumulates all detected errors including duplicate routes, backend/rate settings, CORS conflicts, and RSA key parsing.
14. Trusted proxy headers: delivery client-IP resolution honors `X-Forwarded-For` and `X-Real-IP` only when configured.

## Clean Architecture trade-off

Clean Architecture adds genuine value around testability: the usecases can be tested without Redis, HTTP backends, or JWT libraries because they depend only on domain ports. It also makes adapter substitutions straightforward for Redis, circuit breaking, token verification, and proxy dispatch. The overhead is real in a small gateway: some usecases are thin pass-through orchestration and the domain layer intentionally stays sparse because a gateway has few business invariants. The layering is most useful at the infrastructure boundaries; inside HTTP routing and middleware, too much abstraction would mostly be indirection.
