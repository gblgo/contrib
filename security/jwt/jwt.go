// Copyright 2026-present lutme. All rights reserved.
// Use of this source code is governed by a MIT style
// license that can be found in the LICENSE file.

// Package jwt authenticates Bearer tokens before GBL calls authorization guards.
// Import the package and enable gbl.security.jwt. Only issuers need a private key.
package jwt

import (
	"context"
	"crypto/rsa"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"os"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/gblgo/gbl"
	"github.com/gblgo/gbl/boot"
	"github.com/gblgo/gbl/requestscope"
	sdk "github.com/golang-jwt/jwt/v5"
)

// ErrUnavailable indicates that the application has no active verification key.
var ErrUnavailable = errors.New("jwt: component unavailable")

// ErrInvalidToken hides signature and claim details from callers.
var ErrInvalidToken = errors.New("jwt: invalid token")

// ErrSigningDisabled is returned on verification-only services.
var ErrSigningDisabled = errors.New("jwt: signing requires a private key")

type options struct {
	Issuer, Audience, Algorithm string
	PublicKey                   string `yaml:"public-key"`
	PrivateKey                  string `yaml:"private-key"`
	Expiration                  time.Duration
	Exclude                     []string
}

// service holds immutable keys and validation settings for a single application.
type service struct {
	options
	public  *rsa.PublicKey
	private *rsa.PrivateKey
	parser  *sdk.Parser
}

var active atomic.Pointer[service]

type claimsKey struct{}

// Apply the same size limit at issuance and verification.
const maxTokenBytes = 16 << 10

func init() { boot.Register("security.jwt", configure) }

// configure validates the trust boundary before any keys are opened.
func configure(cfg boot.Config) (boot.Component, error) {
	o := options{Algorithm: "RS256", Expiration: 2 * time.Hour}
	if err := cfg.Bind("", &o); err != nil {
		return boot.Component{}, err
	}
	if o.Algorithm != "RS256" || strings.TrimSpace(o.Issuer) == "" || strings.TrimSpace(o.Audience) == "" || o.PublicKey == "" || o.Expiration < time.Second {
		return boot.Component{}, errors.New("jwt: require RS256, issuer, audience, public-key and a positive expiration of at least one second")
	}
	for _, path := range o.Exclude {
		if !strings.HasPrefix(path, "/") || strings.ContainsAny(path, "*?#") {
			return boot.Component{}, errors.New("jwt: exclude requires exact route templates")
		}
	}
	s := &service{options: o}
	return boot.Component{
		RequestContext: true,
		Authenticate:   s.authenticate,
		Start:          s.start,
		Close: func(context.Context) error {
			active.CompareAndSwap(s, nil)
			return nil
		},
	}, nil
}

// start verifies that a configured signing key belongs to the trusted public key.
func (s *service) start(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	data, err := os.ReadFile(s.PublicKey)
	if err != nil {
		return fmt.Errorf("jwt: read public key: %w", err)
	}
	s.public, err = sdk.ParseRSAPublicKeyFromPEM(data)
	if err != nil || s.public.N.BitLen() < 2048 {
		return errors.New("jwt: require an RSA public key of at least 2048 bits")
	}
	if s.PrivateKey != "" {
		data, err = os.ReadFile(s.PrivateKey)
		if err != nil {
			return fmt.Errorf("jwt: read private key: %w", err)
		}
		s.private, err = sdk.ParseRSAPrivateKeyFromPEM(data)
		clear(data)
		if err != nil || !s.public.Equal(&s.private.PublicKey) {
			return errors.New("jwt: invalid or mismatched private key")
		}
	}
	s.parser = sdk.NewParser(
		sdk.WithValidMethods([]string{"RS256"}),
		sdk.WithIssuer(s.Issuer),
		sdk.WithAudience(s.Audience),
		sdk.WithExpirationRequired(),
		sdk.WithIssuedAt(),
		sdk.WithStrictDecoding(),
		sdk.WithJSONNumber(),
	)
	if !active.CompareAndSwap(nil, s) {
		return errors.New("jwt: already started")
	}
	gbl.Info("JWT authentication enabled", "signing", s.private != nil)
	return nil
}

// Sign issues an access token for a nonempty subject. Custom data cannot
// override the issuer, audience, subject, or lifetime of the token.
func Sign[T ~string | ~int | ~int8 | ~int16 | ~int32 | ~int64 | ~uint | ~uint8 | ~uint16 | ~uint32 | ~uint64](subject T, extra ...map[string]any) (string, error) {
	s := active.Load()
	if s == nil {
		return "", ErrUnavailable
	}
	if s.private == nil {
		return "", ErrSigningDisabled
	}
	id := fmt.Sprint(subject)
	if strings.TrimSpace(id) == "" {
		return "", errors.New("jwt: empty subject")
	}
	claims := sdk.MapClaims{}
	for _, fields := range extra {
		for key, value := range fields {
			switch key {
			case "sub", "iss", "aud", "iat", "exp", "nbf":
				return "", errors.New("jwt: reserved claim")
			}
			claims[key] = value
		}
	}
	now := time.Now()
	claims["sub"], claims["iss"], claims["aud"] = id, s.Issuer, s.Audience
	claims["iat"], claims["exp"] = now.Unix(), now.Add(s.Expiration).Unix()
	raw, err := sdk.NewWithClaims(sdk.SigningMethodRS256, claims).SignedString(s.private)
	if err != nil {
		return "", err
	}
	if len(raw) > maxTokenBytes {
		return "", errors.New("jwt: token exceeds 16 KiB")
	}
	return raw, nil
}

// Verify checks a compact token using the same constraints as the HTTP guard.
func Verify(raw string) (map[string]any, error) {
	s := active.Load()
	if s == nil {
		return nil, ErrUnavailable
	}
	if len(raw) == 0 || len(raw) > maxTokenBytes {
		return nil, ErrInvalidToken
	}
	token, err := s.parser.Parse(raw, func(*sdk.Token) (any, error) { return s.public, nil })
	if err != nil || !token.Valid {
		return nil, ErrInvalidToken
	}
	claims, ok := token.Claims.(sdk.MapClaims)
	if !ok {
		return nil, ErrInvalidToken
	}
	sub, err := claims.GetSubject()
	if err != nil || strings.TrimSpace(sub) == "" {
		return nil, ErrInvalidToken
	}
	return claims, nil
}

// authenticate binds only verified claims. Repeated credentials are ambiguous.
func (s *service) authenticate(c *gbl.Context) {
	if slices.Contains(s.Exclude, c.RoutePattern()) {
		return
	}
	headers := c.HeaderValues("Authorization")
	if len(headers) == 1 {
		scheme, raw, ok := strings.Cut(headers[0], " ")
		if ok && strings.EqualFold(scheme, "Bearer") {
			if claims, err := Verify(raw); err == nil {
				c.WithContext(context.WithValue(c.Context(), claimsKey{}, claims))
				c.Set("gbl.security.subject", claims["sub"])
				return
			}
		}
	}
	gbl.Warn("JWT authentication failed", "route", c.RoutePattern(), "method", c.Method())
	c.AbortWithStatusJSON(http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
}

// Subject returns the verified subject, or an empty string outside an authenticated request.
func Subject() string {
	claims, _ := requestscope.Context().Value(claimsKey{}).(map[string]any)
	sub, _ := claims["sub"].(string)
	return sub
}

// Claims returns a shallow copy of the current request's verified claims.
func Claims() map[string]any {
	claims, _ := requestscope.Context().Value(claimsKey{}).(map[string]any)
	return maps.Clone(claims)
}
