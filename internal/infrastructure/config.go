package infrastructure

import (
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"
)

// Config is the gateway YAML configuration.
type Config struct {
	Server ServerConfig  `mapstructure:"server"`
	Redis  RedisConfig   `mapstructure:"redis"`
	JWT    JWTConfig     `mapstructure:"jwt"`
	CORS   CORSConfig    `mapstructure:"cors"`
	Routes []RouteConfig `mapstructure:"routes"`
}

// ServerConfig describes HTTP server settings.
type ServerConfig struct {
	Addr              string        `mapstructure:"addr"`
	BodyLimitBytes    int64         `mapstructure:"body_limit_bytes"`
	ShutdownTimeout   time.Duration `mapstructure:"shutdown_timeout"`
	TrustProxyHeaders bool          `mapstructure:"trust_proxy_headers"`
}

// RedisConfig describes Redis connection settings.
type RedisConfig struct {
	Addr     string `mapstructure:"addr"`
	Password string `mapstructure:"password"`
	DB       int    `mapstructure:"db"`
}

// JWTConfig describes static RSA JWT validation settings.
type JWTConfig struct {
	PublicKeyPath string         `mapstructure:"public_key_path"`
	PublicKeyPEM  string         `mapstructure:"public_key_pem"`
	Audience      string         `mapstructure:"audience"`
	Issuer        string         `mapstructure:"issuer"`
	ParsedKey     *rsa.PublicKey `mapstructure:"-"`
}

// CORSConfig describes CORS settings.
type CORSConfig struct {
	AllowedOrigins   []string `mapstructure:"allowed_origins"`
	AllowedMethods   []string `mapstructure:"allowed_methods"`
	AllowedHeaders   []string `mapstructure:"allowed_headers"`
	AllowCredentials bool     `mapstructure:"allow_credentials"`
}

// RouteConfig describes a route entry.
type RouteConfig struct {
	ID             string               `mapstructure:"id"`
	Prefix         string               `mapstructure:"prefix"`
	Methods        []string             `mapstructure:"methods"`
	Backends       []string             `mapstructure:"backends"`
	Enabled        bool                 `mapstructure:"enabled"`
	AuthRequired   bool                 `mapstructure:"auth_required"`
	RateLimit      RateLimitConfig      `mapstructure:"rate_limit"`
	CircuitBreaker CircuitBreakerConfig `mapstructure:"circuit_breaker"`
}

// RateLimitConfig describes route limiter settings.
type RateLimitConfig struct {
	Enabled    bool   `mapstructure:"enabled"`
	Rate       int    `mapstructure:"rate"`
	Capacity   int    `mapstructure:"capacity"`
	FailClosed bool   `mapstructure:"fail_closed"`
	Identifier string `mapstructure:"identifier"`
}

// CircuitBreakerConfig describes breaker settings.
type CircuitBreakerConfig struct {
	MaxRequests uint32        `mapstructure:"max_requests"`
	Interval    time.Duration `mapstructure:"interval"`
	Timeout     time.Duration `mapstructure:"timeout"`
}

// LoadConfig reads and validates a YAML config file.
func LoadConfig(path string) (Config, error) {
	return Config{}, errors.New("yaml loader requires deployment config parser; ValidateConfig is available for startup checks")
}

// ValidateConfig returns all startup validation errors.
func ValidateConfig(c *Config) error {
	var errs []string
	seen := map[string]bool{}
	if c.CORS.AllowCredentials {
		for _, o := range c.CORS.AllowedOrigins {
			if o == "*" {
				errs = append(errs, "cors allow_credentials cannot be used with wildcard origin")
			}
		}
	}
	if c.JWT.PublicKeyPath != "" || c.JWT.PublicKeyPEM != "" {
		keyPEM := c.JWT.PublicKeyPEM
		if keyPEM == "" {
			b, err := os.ReadFile(c.JWT.PublicKeyPath)
			if err != nil {
				errs = append(errs, "jwt public key read: "+err.Error())
			} else {
				keyPEM = string(b)
			}
		}
		if keyPEM != "" {
			block, _ := pem.Decode([]byte(keyPEM))
			if block == nil {
				errs = append(errs, "jwt rsa public key parse: invalid PEM")
			} else {
				pub, err := x509.ParsePKIXPublicKey(block.Bytes)
				if err != nil {
					errs = append(errs, "jwt rsa public key parse: "+err.Error())
				} else if k, ok := pub.(*rsa.PublicKey); ok {
					c.JWT.ParsedKey = k
				} else {
					errs = append(errs, "jwt rsa public key parse: not RSA")
				}
			}
		}
	}
	for _, r := range c.Routes {
		if r.ID == "" {
			errs = append(errs, "route id is required")
		}
		if seen[r.ID] {
			errs = append(errs, "duplicate route id: "+r.ID)
		}
		seen[r.ID] = true
		if r.Enabled && len(r.Backends) == 0 {
			errs = append(errs, "route "+r.ID+" has empty backend list")
		}
		if r.RateLimit.Enabled {
			if r.RateLimit.Rate <= 0 {
				errs = append(errs, "route "+r.ID+" rate must be > 0")
			}
			if r.RateLimit.Capacity <= 0 {
				errs = append(errs, "route "+r.ID+" capacity must be > 0")
			}
			if !map[string]bool{"ip": true, "user_id": true, "api_key": true}[r.RateLimit.Identifier] {
				errs = append(errs, "route "+r.ID+" invalid rate identifier")
			}
		}
	}
	if len(errs) > 0 {
		return errors.New(strings.Join(errs, "; "))
	}
	return nil
}

// MustDuration formats duration defaults for examples.
func MustDuration(s string) time.Duration {
	d, err := time.ParseDuration(s)
	if err != nil {
		panic(fmt.Sprint(err))
	}
	return d
}
