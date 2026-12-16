package echojoyauth

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"math/big"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"gpt-load/internal/platform/config"
)

const testIssuer = "https://auth.example.com"

func ecJWK(pub *ecdsa.PublicKey, kid, use, alg string) map[string]string {
	coordBytes := (pub.Curve.Params().BitSize + 7) / 8
	crv := ""
	switch pub.Curve {
	case elliptic.P256():
		crv = "P-256"
	case elliptic.P384():
		crv = "P-384"
	case elliptic.P521():
		crv = "P-521"
	}
	entry := map[string]string{
		"kty": "EC", "crv": crv,
		"x": base64.RawURLEncoding.EncodeToString(pub.X.FillBytes(make([]byte, coordBytes))),
		"y": base64.RawURLEncoding.EncodeToString(pub.Y.FillBytes(make([]byte, coordBytes))),
	}
	if kid != "" {
		entry["kid"] = kid
	}
	if use != "" {
		entry["use"] = use
	}
	if alg != "" {
		entry["alg"] = alg
	}
	return entry
}

func rsaJWK(pub *rsa.PublicKey, kid, use, alg string) map[string]string {
	entry := map[string]string{
		"kty": "RSA",
		"n":   base64.RawURLEncoding.EncodeToString(pub.N.Bytes()),
		"e":   base64.RawURLEncoding.EncodeToString(big.NewInt(int64(pub.E)).Bytes()),
	}
	if kid != "" {
		entry["kid"] = kid
	}
	if use != "" {
		entry["use"] = use
	}
	if alg != "" {
		entry["alg"] = alg
	}
	return entry
}

func newTestVerifier(t *testing.T, audience string) (*Verifier, *ecdsa.PrivateKey, *atomic.Int32) {
	t.Helper()
	private, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	fetches := &atomic.Int32{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fetches.Add(1)
		_ = json.NewEncoder(w).Encode(map[string]any{"keys": []map[string]string{
			ecJWK(&private.PublicKey, "k1", "sig", "ES256"),
		}})
	}))
	t.Cleanup(server.Close)
	return New(config.AccessTokenConfig{JWKSURL: server.URL, Issuer: testIssuer, Audience: audience}), private, fetches
}

func sign(t *testing.T, key any, method jwt.SigningMethod, kid string, claims jwt.MapClaims) string {
	t.Helper()
	token := jwt.NewWithClaims(method, claims)
	if kid != "" {
		token.Header["kid"] = kid
	}
	signed, err := token.SignedString(key)
	if err != nil {
		t.Fatal(err)
	}
	return signed
}

func validClaims() jwt.MapClaims {
	return jwt.MapClaims{
		"sub": "user-1", "iss": testIssuer, "aud": []string{"lingying"}, "isForbidden": false,
		"exp": time.Now().Add(time.Hour).Unix(),
	}
}

func TestVerifierReturnsTheSubjectOfAValidToken(t *testing.T) {
	verifier, private, fetches := newTestVerifier(t, "lingying")

	for range 2 {
		userID, err := verifier.UserID(context.Background(), sign(t, private, jwt.SigningMethodES256, "k1", validClaims()))
		if err != nil || userID != "user-1" {
			t.Fatalf("UserID = (%q, %v), want user-1", userID, err)
		}
	}
	if fetches.Load() != 1 {
		t.Fatalf("JWKS fetched %d times, want 1 (cached)", fetches.Load())
	}
}

func TestVerifierSupportsCasdoorTokensAndRejectsForbidden(t *testing.T) {
	rsaKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	ec384Key, err := ecdsa.GenerateKey(elliptic.P384(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	encKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}

	const casdoorIssuer = "https://auth.echojoy.cn"
	const clientID = "8f284754d9969026ba4b"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"keys": []map[string]string{
				// Casdoor-style RSA JWK (with omitted use/alg to test permissive parsing)
				rsaJWK(&rsaKey.PublicKey, "cert-built-in", "", ""),
				ecJWK(&ec384Key.PublicKey, "ec-384", "sig", "ES384"),
				// Encryption key must be ignored
				rsaJWK(&encKey.PublicKey, "enc-1", "enc", "RS256"),
			},
		})
	}))
	t.Cleanup(server.Close)

	verifier := New(config.AccessTokenConfig{
		JWKSURL:  server.URL,
		Issuer:   casdoorIssuer,
		Audience: clientID,
	})

	casdoorClaims := func() jwt.MapClaims {
		return jwt.MapClaims{
			"sub":         "7d0c1f9e-0000-4000-8000-000000000000",
			"iss":         casdoorIssuer,
			"aud":         []string{clientID},
			"owner":       "echojoy",
			"name":        "alice",
			"isForbidden": false,
			"exp":         time.Now().Add(time.Hour).Unix(),
		}
	}

	// RS256 succeeds
	rs256Tok := sign(t, rsaKey, jwt.SigningMethodRS256, "cert-built-in", casdoorClaims())
	if userID, err := verifier.UserID(context.Background(), rs256Tok); err != nil || userID != "7d0c1f9e-0000-4000-8000-000000000000" {
		t.Fatalf("RS256 UserID = (%q, %v), want user uuid", userID, err)
	}

	// PS256 with the same RSA key succeeds
	ps256Tok := sign(t, rsaKey, jwt.SigningMethodPS256, "cert-built-in", casdoorClaims())
	if userID, err := verifier.UserID(context.Background(), ps256Tok); err != nil || userID != "7d0c1f9e-0000-4000-8000-000000000000" {
		t.Fatalf("PS256 UserID = (%q, %v), want user uuid", userID, err)
	}

	// ES384 succeeds
	es384Tok := sign(t, ec384Key, jwt.SigningMethodES384, "ec-384", casdoorClaims())
	if userID, err := verifier.UserID(context.Background(), es384Tok); err != nil || userID != "7d0c1f9e-0000-4000-8000-000000000000" {
		t.Fatalf("ES384 UserID = (%q, %v), want user uuid", userID, err)
	}

	// Legacy "sts" claim is ignored when isForbidden is false
	withLegacySts := casdoorClaims()
	withLegacySts["sts"] = "banned"
	if userID, err := verifier.UserID(context.Background(), sign(t, rsaKey, jwt.SigningMethodRS256, "cert-built-in", withLegacySts)); err != nil || userID != "7d0c1f9e-0000-4000-8000-000000000000" {
		t.Fatalf("legacy sts ignored UserID = (%q, %v), want user uuid", userID, err)
	}

	// isForbidden=true is rejected
	forbidden := casdoorClaims()
	forbidden["isForbidden"] = true
	if _, err := verifier.UserID(context.Background(), sign(t, rsaKey, jwt.SigningMethodRS256, "cert-built-in", forbidden)); err == nil {
		t.Fatal("expected forbidden Casdoor user to be rejected")
	}

	// Encryption-only JWK is ignored
	if _, err := verifier.UserID(context.Background(), sign(t, encKey, jwt.SigningMethodRS256, "enc-1", casdoorClaims())); err == nil {
		t.Fatal("expected use=enc JWK to be rejected")
	}

	// Missing kid with multiple signing keys is rejected as ambiguous
	if _, err := verifier.UserID(context.Background(), sign(t, rsaKey, jwt.SigningMethodRS256, "", casdoorClaims())); err == nil {
		t.Fatal("expected missing kid with multiple keys to be rejected")
	}
}

func TestVerifierAllowsMissingKidWithSingleKeyAndOIDCDiscovery(t *testing.T) {
	rsaKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	var srvURL string
	discFetches := &atomic.Int32{}
	jwksFetches := &atomic.Int32{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/.well-known/openid-configuration":
			discFetches.Add(1)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"issuer":   srvURL,
				"jwks_uri": srvURL + "/.well-known/jwks",
			})
		case "/.well-known/jwks":
			jwksFetches.Add(1)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"keys": []map[string]string{
					rsaJWK(&rsaKey.PublicKey, "only-key", "sig", "RS256"),
				},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)
	srvURL = server.URL

	verifier := New(config.AccessTokenConfig{
		Issuer:   srvURL,
		Audience: "client-1",
	})

	tok := sign(t, rsaKey, jwt.SigningMethodRS256, "", jwt.MapClaims{
		"sub": "user-oidc",
		"iss": srvURL,
		"aud": []string{"client-1"},
		"exp": time.Now().Add(time.Hour).Unix(),
	})

	for range 2 {
		userID, err := verifier.UserID(context.Background(), tok)
		if err != nil || userID != "user-oidc" {
			t.Fatalf("UserID = (%q, %v), want user-oidc", userID, err)
		}
	}
	if discFetches.Load() != 1 || jwksFetches.Load() != 1 {
		t.Fatalf("discovery fetches = %d, jwks fetches = %d, want 1 and 1", discFetches.Load(), jwksFetches.Load())
	}
}

func TestVerifierRejectsInvalidTokens(t *testing.T) {
	verifier, private, _ := newTestVerifier(t, "lingying")
	with := func(key string, value any) jwt.MapClaims {
		claims := validClaims()
		if value == nil {
			delete(claims, key)
		} else {
			claims[key] = value
		}
		return claims
	}
	other, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	for _, test := range []struct {
		name  string
		token string
	}{
		{"expired", sign(t, private, jwt.SigningMethodES256, "k1", with("exp", time.Now().Add(-2*time.Minute).Unix()))},
		{"no exp", sign(t, private, jwt.SigningMethodES256, "k1", with("exp", nil))},
		{"wrong issuer", sign(t, private, jwt.SigningMethodES256, "k1", with("iss", "someone-else"))},
		{"wrong audience", sign(t, private, jwt.SigningMethodES256, "k1", with("aud", []string{"other"}))},
		{"forbidden user", sign(t, private, jwt.SigningMethodES256, "k1", with("isForbidden", true))},
		{"no subject", sign(t, private, jwt.SigningMethodES256, "k1", with("sub", nil))},
		{"foreign signature", sign(t, other, jwt.SigningMethodES256, "k1", validClaims())},
		{"unknown kid", sign(t, private, jwt.SigningMethodES256, "k2", validClaims())},
		{"HS256", sign(t, []byte("secret"), jwt.SigningMethodHS256, "k1", validClaims())},
		{"garbage", "eyJ.not.a-token"},
	} {
		t.Run(test.name, func(t *testing.T) {
			if userID, err := verifier.UserID(context.Background(), test.token); err == nil {
				t.Fatalf("UserID = %q, want an error", userID)
			}
		})
	}
}

func TestVerifierWithoutAudienceAcceptsAnyAudience(t *testing.T) {
	verifier, private, _ := newTestVerifier(t, "")
	claims := validClaims()
	claims["aud"] = []string{"any-product"}

	if userID, err := verifier.UserID(context.Background(), sign(t, private, jwt.SigningMethodES256, "k1", claims)); err != nil || userID != "user-1" {
		t.Fatalf("UserID = (%q, %v), want user-1", userID, err)
	}
}

func TestVerifierFetchesTheJWKSEvenIfTheRequestIsCanceled(t *testing.T) {
	verifier, private, _ := newTestVerifier(t, "lingying")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	if userID, err := verifier.UserID(ctx, sign(t, private, jwt.SigningMethodES256, "k1", validClaims())); err != nil || userID != "user-1" {
		t.Fatalf("UserID = (%q, %v), want user-1", userID, err)
	}
}

func TestVerifierRetriesAFailedJWKSFetchSooner(t *testing.T) {
	verifier, private, _ := newTestVerifier(t, "lingying")
	verifier.jwksURL = "http://127.0.0.1:0/unreachable"
	token := sign(t, private, jwt.SigningMethodES256, "k1", validClaims())

	if _, err := verifier.UserID(context.Background(), token); err == nil {
		t.Fatal("UserID succeeded without a JWKS")
	}
	if wait := time.Until(verifier.nextFetch); wait > failureRetry {
		t.Fatalf("next fetch in %v, want at most %v after a failure", wait, failureRetry)
	}
}

func TestVerifierRetriesEmptyJWKSSooner(t *testing.T) {
	private, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"keys": []any{}})
	}))
	t.Cleanup(server.Close)

	verifier := New(config.AccessTokenConfig{JWKSURL: server.URL, Issuer: testIssuer, Audience: "lingying"})
	if _, err := verifier.UserID(context.Background(), sign(t, private, jwt.SigningMethodES256, "k1", validClaims())); err == nil {
		t.Fatal("UserID succeeded with empty JWKS")
	}
	if wait := time.Until(verifier.nextFetch); wait > failureRetry {
		t.Fatalf("next fetch in %v, want at most %v after an empty JWKS", wait, failureRetry)
	}
}
