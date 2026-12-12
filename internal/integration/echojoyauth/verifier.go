// Package echojoyauth verifies OIDC / Casdoor (and legacy EchoJoyAuth) access
// tokens offline using asymmetric signing keys published via JWKS (direct URL
// or OIDC Discovery).
package echojoyauth

import (
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"gpt-load/internal/platform/config"
)

const (
	maxJWKSBytes = 1 << 20
	// minRefresh throttles JWKS fetches triggered by an unknown kid, so a flood
	// of forged kids cannot hammer the auth service.
	minRefresh = 5 * time.Minute
	// discoveryTTL caches OIDC provider metadata (jwks_uri, issuer).
	discoveryTTL = 1 * time.Hour
	// failureRetry is the shorter wait after a failed fetch, so a brief auth
	// service outage does not reject every access token for minRefresh.
	failureRetry = 10 * time.Second
	fetchTimeout = 10 * time.Second
	clockLeeway  = 30 * time.Second
)

// allowedSigningAlgs lists the asymmetric JWT signing algorithms accepted for
// access tokens. Symmetric algorithms (HS*) and "none" are excluded to prevent
// algorithm-confusion attacks.
var allowedSigningAlgs = []string{
	jwt.SigningMethodRS256.Alg(),
	jwt.SigningMethodRS384.Alg(),
	jwt.SigningMethodRS512.Alg(),
	jwt.SigningMethodES256.Alg(),
	jwt.SigningMethodES384.Alg(),
	jwt.SigningMethodES512.Alg(),
	jwt.SigningMethodPS256.Alg(),
	jwt.SigningMethodPS384.Alg(),
	jwt.SigningMethodPS512.Alg(),
}

var (
	errUnknownKey    = errors.New("echojoyauth: unknown signing key")
	errNoSigningKeys = errors.New("echojoyauth: no usable signing keys in jwks")
	errInactive      = errors.New("echojoyauth: user is not active")
)

type claims struct {
	jwt.RegisteredClaims
	// IsForbidden is Casdoor's disabled-user flag.
	IsForbidden bool `json:"isForbidden,omitempty"`
	// Status is the legacy EchoJoyAuth status claim; when present, only "active" may call.
	Status string `json:"sts,omitempty"`
}

func (c *claims) isActive() bool {
	if c.IsForbidden {
		return false
	}
	if c.Status != "" && c.Status != "active" {
		return false
	}
	return true
}

type discoveryDocument struct {
	Issuer  string `json:"issuer"`
	JWKSURI string `json:"jwks_uri"`
}

// Verifier checks the signature, issuer, audience (when configured), expiry
// and user status of an OIDC / Casdoor (or legacy EchoJoyAuth) access token.
type Verifier struct {
	jwksURL  string
	issuer   string
	audience string
	http     *http.Client

	discMu        sync.RWMutex
	discovery     *discoveryDocument
	nextDiscovery time.Time

	mu        sync.RWMutex
	keys      map[string]crypto.PublicKey
	allKeys   []crypto.PublicKey
	nextFetch time.Time
}

func New(cfg config.AccessTokenConfig) *Verifier {
	return &Verifier{
		jwksURL:  strings.TrimSpace(cfg.JWKSURL),
		issuer:   strings.TrimSpace(cfg.Issuer),
		audience: strings.TrimSpace(cfg.Audience),
		http:     &http.Client{Timeout: fetchTimeout},
		keys:     make(map[string]crypto.PublicKey),
	}
}

// UserID returns the token's subject (user id).
func (v *Verifier) UserID(ctx context.Context, token string) (string, error) {
	expectedIssuer, err := v.expectedIssuer(ctx)
	if err != nil {
		return "", err
	}
	options := []jwt.ParserOption{
		jwt.WithValidMethods(allowedSigningAlgs),
		jwt.WithExpirationRequired(),
		jwt.WithLeeway(clockLeeway),
	}
	if expectedIssuer != "" {
		options = append(options, jwt.WithIssuer(expectedIssuer))
	}
	if v.audience != "" {
		options = append(options, jwt.WithAudience(v.audience))
	}
	var parsed claims
	_, err = jwt.ParseWithClaims(token, &parsed, func(t *jwt.Token) (any, error) {
		kid, _ := t.Header["kid"].(string)
		return v.key(ctx, kid)
	}, options...)
	if err != nil {
		return "", err
	}
	if !parsed.isActive() {
		return "", errInactive
	}
	subject := strings.TrimSpace(parsed.Subject)
	if subject == "" {
		return "", errors.New("echojoyauth: token has no subject")
	}
	return subject, nil
}

func (v *Verifier) expectedIssuer(ctx context.Context) (string, error) {
	if v.jwksURL != "" {
		return v.issuer, nil
	}
	doc, err := v.discover(ctx)
	if err != nil {
		return "", err
	}
	if iss := strings.TrimSpace(doc.Issuer); iss != "" {
		return iss, nil
	}
	return v.issuer, nil
}

func (v *Verifier) resolveJWKSURL(ctx context.Context) (string, error) {
	if v.jwksURL != "" {
		return v.jwksURL, nil
	}
	doc, err := v.discover(ctx)
	if err != nil {
		return "", err
	}
	jwksURI := strings.TrimSpace(doc.JWKSURI)
	if jwksURI == "" {
		return "", errors.New("echojoyauth: oidc discovery missing jwks_uri")
	}
	return jwksURI, nil
}

func (v *Verifier) discover(ctx context.Context) (*discoveryDocument, error) {
	now := time.Now()
	v.discMu.RLock()
	if v.discovery != nil && now.Before(v.nextDiscovery) {
		doc := *v.discovery
		v.discMu.RUnlock()
		return &doc, nil
	}
	v.discMu.RUnlock()

	v.discMu.Lock()
	defer v.discMu.Unlock()
	now = time.Now()
	if v.discovery != nil && now.Before(v.nextDiscovery) {
		doc := *v.discovery
		return &doc, nil
	}
	if v.discovery == nil && now.Before(v.nextDiscovery) {
		return nil, errors.New("echojoyauth: oidc discovery temporarily unavailable")
	}

	endpoint := strings.TrimRight(v.issuer, "/") + "/.well-known/openid-configuration"
	request, err := http.NewRequestWithContext(context.WithoutCancel(ctx), http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, fmt.Errorf("echojoyauth: build oidc discovery request: %w", err)
	}
	request.Header.Set("Accept", "application/json")
	response, err := v.http.Do(request)
	if err != nil {
		v.nextDiscovery = time.Now().Add(failureRetry)
		return nil, fmt.Errorf("echojoyauth: fetch oidc discovery: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		v.nextDiscovery = time.Now().Add(failureRetry)
		return nil, fmt.Errorf("echojoyauth: fetch oidc discovery: status %d", response.StatusCode)
	}
	var doc discoveryDocument
	if err := json.NewDecoder(io.LimitReader(response.Body, maxJWKSBytes)).Decode(&doc); err != nil {
		v.nextDiscovery = time.Now().Add(failureRetry)
		return nil, fmt.Errorf("echojoyauth: decode oidc discovery: %w", err)
	}
	if strings.TrimSpace(doc.Issuer) == "" {
		doc.Issuer = v.issuer
	}
	v.discovery = &doc
	v.nextDiscovery = time.Now().Add(discoveryTTL)
	copyDoc := doc
	return &copyDoc, nil
}

// key returns the public key for kid, refetching the JWKS on a miss at most
// once per minRefresh, or failureRetry after a failed fetch. The fetch outlives
// the request that triggered it, so a client disconnect cannot fail it.
func (v *Verifier) key(ctx context.Context, kid string) (crypto.PublicKey, error) {
	if key, ok := v.cachedKey(kid); ok {
		return key, nil
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	if key, ok := v.cachedKeyLocked(kid); ok {
		return key, nil
	}
	if time.Now().Before(v.nextFetch) {
		return nil, errUnknownKey
	}
	jwksURL, err := v.resolveJWKSURL(ctx)
	if err != nil {
		v.nextFetch = time.Now().Add(failureRetry)
		return nil, err
	}
	keys, allKeys, err := v.fetch(context.WithoutCancel(ctx), jwksURL)
	if err != nil {
		v.nextFetch = time.Now().Add(failureRetry)
		return nil, err
	}
	v.nextFetch = time.Now().Add(minRefresh)
	v.keys = keys
	v.allKeys = allKeys
	if key, ok := v.cachedKeyLocked(kid); ok {
		return key, nil
	}
	return nil, errUnknownKey
}

func (v *Verifier) cachedKey(kid string) (crypto.PublicKey, bool) {
	v.mu.RLock()
	defer v.mu.RUnlock()
	return v.cachedKeyLocked(kid)
}

func (v *Verifier) cachedKeyLocked(kid string) (crypto.PublicKey, bool) {
	if len(v.allKeys) == 0 {
		return nil, false
	}
	if kid != "" {
		key, ok := v.keys[kid]
		return key, ok
	}
	if len(v.allKeys) == 1 {
		return v.allKeys[0], true
	}
	return nil, false
}

type jwk struct {
	Kty string `json:"kty"`
	Use string `json:"use"`
	Kid string `json:"kid"`
	Alg string `json:"alg"`
	// RSA fields
	N string `json:"n"`
	E string `json:"e"`
	// EC fields
	Crv string `json:"crv"`
	X   string `json:"x"`
	Y   string `json:"y"`
}

func (v *Verifier) fetch(ctx context.Context, jwksURL string) (map[string]crypto.PublicKey, []crypto.PublicKey, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, jwksURL, nil)
	if err != nil {
		return nil, nil, err
	}
	request.Header.Set("Accept", "application/json")
	response, err := v.http.Do(request)
	if err != nil {
		return nil, nil, fmt.Errorf("echojoyauth: fetch jwks: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return nil, nil, fmt.Errorf("echojoyauth: fetch jwks: status %d", response.StatusCode)
	}
	var set struct {
		Keys []jwk `json:"keys"`
	}
	if err := json.NewDecoder(io.LimitReader(response.Body, maxJWKSBytes)).Decode(&set); err != nil {
		return nil, nil, fmt.Errorf("echojoyauth: decode jwks: %w", err)
	}
	keys := make(map[string]crypto.PublicKey, len(set.Keys))
	allKeys := make([]crypto.PublicKey, 0, len(set.Keys))
	for _, entry := range set.Keys {
		if entry.Use != "" && entry.Use != "sig" {
			continue
		}
		key, err := publicKey(entry)
		if err != nil {
			continue
		}
		if entry.Kid != "" {
			keys[entry.Kid] = key
		}
		allKeys = append(allKeys, key)
	}
	if len(allKeys) == 0 {
		return nil, nil, errNoSigningKeys
	}
	return keys, allKeys, nil
}

// publicKey decodes an RSA or EC (P-256/P-384/P-521) JWK.
func publicKey(entry jwk) (crypto.PublicKey, error) {
	switch entry.Kty {
	case "RSA":
		nb, err := base64.RawURLEncoding.DecodeString(entry.N)
		if err != nil || len(nb) == 0 {
			return nil, errors.New("invalid RSA modulus")
		}
		eb, err := base64.RawURLEncoding.DecodeString(entry.E)
		if err != nil || len(eb) == 0 || len(eb) > 4 {
			return nil, errors.New("invalid RSA exponent")
		}
		eVal := 0
		for _, b := range eb {
			eVal = (eVal << 8) | int(b)
		}
		if eVal <= 1 {
			return nil, fmt.Errorf("invalid RSA exponent %d", eVal)
		}
		return &rsa.PublicKey{
			N: new(big.Int).SetBytes(nb),
			E: eVal,
		}, nil
	case "EC":
		var curve elliptic.Curve
		switch entry.Crv {
		case "P-256":
			curve = elliptic.P256()
		case "P-384":
			curve = elliptic.P384()
		case "P-521":
			curve = elliptic.P521()
		default:
			return nil, fmt.Errorf("unsupported EC curve %q", entry.Crv)
		}
		x, err := base64.RawURLEncoding.DecodeString(entry.X)
		if err != nil {
			return nil, err
		}
		y, err := base64.RawURLEncoding.DecodeString(entry.Y)
		if err != nil {
			return nil, err
		}
		coordBytes := (curve.Params().BitSize + 7) / 8
		if len(x) > coordBytes || len(y) > coordBytes {
			return nil, errors.New("coordinate exceeds the curve field size")
		}
		key := &ecdsa.PublicKey{Curve: curve, X: new(big.Int).SetBytes(x), Y: new(big.Int).SetBytes(y)}
		if !key.Curve.IsOnCurve(key.X, key.Y) {
			return nil, errors.New("point is not on the curve")
		}
		return key, nil
	default:
		return nil, fmt.Errorf("unsupported JWK kty %q", entry.Kty)
	}
}
