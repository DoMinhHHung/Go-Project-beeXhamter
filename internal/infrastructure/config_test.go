package infrastructure

import "testing"

func TestValidateConfigCollectsErrors(t *testing.T) {
	c := Config{CORS: CORSConfig{AllowedOrigins: []string{"*"}, AllowCredentials: true}, Routes: []RouteConfig{{ID: "r", Enabled: true, RateLimit: RateLimitConfig{Enabled: true, Identifier: "bad"}}, {ID: "r"}}}
	err := ValidateConfig(&c)
	if err == nil {
		t.Fatal("want errors")
	}
}
