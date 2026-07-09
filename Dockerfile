FROM golang:1.24-alpine AS build
WORKDIR /src
COPY . .
RUN go test ./... && go build -o /out/gateway ./cmd/gateway

FROM alpine:3.20
RUN adduser -D -H gateway
COPY --from=build /out/gateway /usr/local/bin/gateway
USER gateway
EXPOSE 8080
HEALTHCHECK --interval=30s --timeout=3s CMD wget -qO- http://127.0.0.1:8080/healthz || exit 1
ENTRYPOINT ["/usr/local/bin/gateway"]
