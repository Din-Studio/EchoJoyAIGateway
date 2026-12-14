// Package config loads static process configuration and defines shared dynamic setting shapes.
package config

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/joho/godotenv"
	"golang.org/x/net/http/httpguts"

	"gpt-load/internal/platform/utils"
)

const (
	defaultHost                    = "127.0.0.1"
	defaultPort                    = 3001
	defaultGracefulShutdownSeconds = 10
	defaultReadTimeoutSeconds      = 60
	defaultIdleTimeoutSeconds      = 120
	defaultDatabaseMaxOpenConns    = 10
	defaultDatabaseMaxIdleConns    = 5
	defaultRedisKeyPrefix          = "gl"
	defaultResponseBindingTTL      = 720 * time.Hour
	minResponseBindingTTL          = time.Minute
)

// RedisPoolSize caps the connections in use per Redis node. The go-redis
// cluster client defaults to 5 per CPU, 10 on a 2-vCPU instance, which
// hundreds of in-flight streams exhaust: callers then queue past the
// shared-state timeout and requests fail.
const RedisPoolSize = 128

// ServerConfig contains process-level HTTP server settings.
type ServerConfig struct {
	Host                    string
	Port                    int
	GracefulShutdownTimeout int
	ReadTimeout             int
	IdleTimeout             int
}

// LogConfig contains process-wide logger settings.
type LogConfig struct {
	Level  string
	Format string
}

// DatabasePoolConfig contains PostgreSQL connection-pool limits.
type DatabasePoolConfig struct {
	MaxOpenConnections int
	MaxIdleConnections int
}

// DefaultDatabasePoolConfig returns the default PostgreSQL pool limits.
func DefaultDatabasePoolConfig() DatabasePoolConfig {
	return DatabasePoolConfig{
		MaxOpenConnections: defaultDatabaseMaxOpenConns,
		MaxIdleConnections: defaultDatabaseMaxIdleConns,
	}
}

// ClusterConfig contains the Redis settings every gateway instance shares.
// REDIS_ADDRS is required; a single instance is a one-replica cluster.
type ClusterConfig struct {
	RedisAddrs     []string
	RedisPassword  string
	RedisTLS       bool
	RedisKeyPrefix string
	// RedisMinIdleConns keeps connections per Redis node open ahead of
	// demand, so a burst of requests does not dial under the shared-state
	// timeout. 0 opens connections only on demand.
	RedisMinIdleConns int
	InstanceID        string
	// ResponseBindingTTL bounds how long Responses ownership stays in Redis.
	ResponseBindingTTL time.Duration
}

// Config contains static environment configuration for the application process.
type Config struct {
	UpstreamUserAgentFallback string
	ClientIPHeader            string
	TrustedProxies            []string
	Server                    ServerConfig
	DatabaseDSN               string
	DatabasePool              DatabasePoolConfig
	EncryptionKey             string
	AuthKey                   string
	Log                       LogConfig
	ModelsDevAutoSyncOverride *bool
	Cluster                   ClusterConfig
	LingyingBilling           LingyingBillingConfig
	AccessToken               AccessTokenConfig
}

// LingyingBillingConfig is the Lingying gateway billing callback endpoint.
// BaseURL and Token are set together or neither is.
type LingyingBillingConfig struct {
	BaseURL string
	Token   string
	// DeliveryBatchSize is how many usage reports one batch delivery carries.
	DeliveryBatchSize int
}

// maxLingyingDeliveryBatchSize is the most reports Lingying accepts in one batch.
const maxLingyingDeliveryBatchSize = 100

// AccessTokenConfig verifies OIDC / Casdoor (and legacy EchoJoyAuth) access
// tokens, which a data-plane request may present instead of an access key.
// Leaving both JWKSURL and Issuer empty turns access tokens off. When JWKSURL
// is unset, Issuer must be an http(s) URL so jwks_uri can be resolved via OIDC
// Discovery; Audience is optional.
type AccessTokenConfig struct {
	JWKSURL  string
	Issuer   string
	Audience string
}

// Settings is the dynamic settings shape shared by system and group layers.
// Values use the standard JSON-decoded representation: map[string]any, []any,
// and scalar values. Concrete fields are introduced with their consumers.
type Settings = map[string]any

// Load reads process configuration from the environment. Every secret comes
// from an environment variable; the process never writes local files. A local
// .env file is loaded when present, but existing environment variables always win.
func Load() (*Config, error) {
	_ = godotenv.Load()
	upstreamUserAgentFallback := os.Getenv("UPSTREAM_USER_AGENT_FALLBACK")
	if !httpguts.ValidHeaderFieldValue(upstreamUserAgentFallback) {
		return nil, fmt.Errorf("UPSTREAM_USER_AGENT_FALLBACK must be a valid HTTP header value")
	}
	upstreamUserAgentFallback = strings.TrimSpace(upstreamUserAgentFallback)
	clientIPHeader := strings.TrimSpace(os.Getenv("CLIENT_IP_HEADER"))
	var trustedProxies []string
	if value := strings.TrimSpace(os.Getenv("TRUSTED_PROXIES")); value != "" {
		trustedProxies = strings.Split(value, ",")
	}
	if _, err := utils.NewClientIPResolver(clientIPHeader, trustedProxies); err != nil {
		return nil, err
	}

	port, err := parsePositiveInt("PORT", defaultPort)
	if err != nil {
		return nil, err
	}
	if port > 65535 {
		return nil, fmt.Errorf("PORT must be between 1 and 65535")
	}

	shutdownTimeout, err := parsePositiveInt("GRACEFUL_SHUTDOWN_TIMEOUT", defaultGracefulShutdownSeconds)
	if err != nil {
		return nil, err
	}
	readTimeout, err := parsePositiveInt("READ_TIMEOUT", defaultReadTimeoutSeconds)
	if err != nil {
		return nil, err
	}
	idleTimeout, err := parsePositiveInt("IDLE_TIMEOUT", defaultIdleTimeoutSeconds)
	if err != nil {
		return nil, err
	}
	databaseMaxOpenConnections, err := parsePositiveInt(
		"DATABASE_MAX_OPEN_CONNECTIONS",
		defaultDatabaseMaxOpenConns,
	)
	if err != nil {
		return nil, err
	}
	databaseMaxIdleConnections, err := parsePositiveInt(
		"DATABASE_MAX_IDLE_CONNECTIONS",
		defaultDatabaseMaxIdleConns,
	)
	if err != nil {
		return nil, err
	}
	if databaseMaxIdleConnections > databaseMaxOpenConnections {
		return nil, fmt.Errorf(
			"DATABASE_MAX_IDLE_CONNECTIONS must be less than or equal to DATABASE_MAX_OPEN_CONNECTIONS",
		)
	}

	cluster, err := parseClusterConfig()
	if err != nil {
		return nil, err
	}
	databaseDSN, err := requirePostgreSQLDSN(os.Getenv("DATABASE_DSN"))
	if err != nil {
		return nil, err
	}
	authKey := os.Getenv("AUTH_KEY")
	if authKey == "" {
		return nil, fmt.Errorf("AUTH_KEY is required")
	}
	if strings.IndexFunc(authKey, unicode.IsSpace) >= 0 {
		return nil, fmt.Errorf("AUTH_KEY must not contain whitespace")
	}
	encryptionKey := os.Getenv("ENCRYPTION_KEY")
	if encryptionKey == "" {
		return nil, fmt.Errorf("ENCRYPTION_KEY is required")
	}

	logFormat := valueOrDefault("LOG_FORMAT", "text")
	if logFormat != "text" && logFormat != "json" {
		return nil, fmt.Errorf("LOG_FORMAT must be text or json")
	}
	modelsDevAutoSyncOverride, err := parseOptionalBool("MODELS_DEV_AUTO_SYNC_ENABLED")
	if err != nil {
		return nil, err
	}
	lingyingBilling, err := parseLingyingBillingConfig()
	if err != nil {
		return nil, err
	}
	accessToken, err := parseAccessTokenConfig()
	if err != nil {
		return nil, err
	}

	return &Config{
		UpstreamUserAgentFallback: upstreamUserAgentFallback,
		ClientIPHeader:            clientIPHeader,
		TrustedProxies:            trustedProxies,
		Server: ServerConfig{
			Host:                    valueOrDefault("HOST", defaultHost),
			Port:                    port,
			GracefulShutdownTimeout: shutdownTimeout,
			ReadTimeout:             readTimeout,
			IdleTimeout:             idleTimeout,
		},
		DatabaseDSN: databaseDSN,
		DatabasePool: DatabasePoolConfig{
			MaxOpenConnections: databaseMaxOpenConnections,
			MaxIdleConnections: databaseMaxIdleConnections,
		},
		EncryptionKey: encryptionKey,
		AuthKey:       authKey,
		Log: LogConfig{
			Level:  valueOrDefault("LOG_LEVEL", "info"),
			Format: logFormat,
		},
		ModelsDevAutoSyncOverride: modelsDevAutoSyncOverride,
		Cluster:                   cluster,
		LingyingBilling:           lingyingBilling,
		AccessToken:               accessToken,
	}, nil
}

// parseLingyingBillingConfig reads LINGYING_BILLING_BASE_URL and
// LINGYING_BILLING_TOKEN, which must be set together, and
// LINGYING_USAGE_DELIVERY_BATCH_SIZE.
func parseLingyingBillingConfig() (LingyingBillingConfig, error) {
	batchSize, err := parsePositiveInt("LINGYING_USAGE_DELIVERY_BATCH_SIZE", maxLingyingDeliveryBatchSize)
	if err != nil {
		return LingyingBillingConfig{}, err
	}
	if batchSize > maxLingyingDeliveryBatchSize {
		return LingyingBillingConfig{}, fmt.Errorf("LINGYING_USAGE_DELIVERY_BATCH_SIZE must not exceed %d, the most reports Lingying accepts in one batch", maxLingyingDeliveryBatchSize)
	}
	value := LingyingBillingConfig{
		BaseURL:           strings.TrimSpace(os.Getenv("LINGYING_BILLING_BASE_URL")),
		Token:             strings.TrimSpace(os.Getenv("LINGYING_BILLING_TOKEN")),
		DeliveryBatchSize: batchSize,
	}
	if (value.BaseURL == "") != (value.Token == "") {
		return LingyingBillingConfig{}, errors.New("LINGYING_BILLING_BASE_URL and LINGYING_BILLING_TOKEN must be set together")
	}
	if value.BaseURL == "" {
		return value, nil
	}
	parsed, err := url.Parse(value.BaseURL)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return LingyingBillingConfig{}, errors.New("LINGYING_BILLING_BASE_URL must be an http or https URL")
	}
	return value, nil
}

// parseAccessTokenConfig reads ECHOJOY_AUTH_JWKS_URL, ECHOJOY_AUTH_ISSUER and
// ECHOJOY_AUTH_AUDIENCE.
func parseAccessTokenConfig() (AccessTokenConfig, error) {
	value := AccessTokenConfig{
		JWKSURL:  strings.TrimSpace(os.Getenv("ECHOJOY_AUTH_JWKS_URL")),
		Issuer:   strings.TrimSpace(os.Getenv("ECHOJOY_AUTH_ISSUER")),
		Audience: strings.TrimSpace(os.Getenv("ECHOJOY_AUTH_AUDIENCE")),
	}
	if value.JWKSURL == "" && value.Issuer == "" {
		return AccessTokenConfig{}, nil
	}
	if value.Issuer == "" {
		return AccessTokenConfig{}, errors.New("ECHOJOY_AUTH_JWKS_URL and ECHOJOY_AUTH_ISSUER must be set together")
	}
	if value.JWKSURL != "" {
		if !isHTTPURL(value.JWKSURL) {
			return AccessTokenConfig{}, errors.New("ECHOJOY_AUTH_JWKS_URL must be an http or https URL")
		}
		return value, nil
	}
	if !isHTTPURL(value.Issuer) {
		return AccessTokenConfig{}, errors.New("ECHOJOY_AUTH_JWKS_URL is required when ECHOJOY_AUTH_ISSUER is not an http or https URL")
	}
	return value, nil
}

func isHTTPURL(raw string) bool {
	parsed, err := url.Parse(raw)
	return err == nil && (parsed.Scheme == "http" || parsed.Scheme == "https") && parsed.Host != ""
}

// requirePostgreSQLDSN parses DATABASE_DSN and rejects an empty or
// non-PostgreSQL value.
func requirePostgreSQLDSN(rawDSN string) (string, error) {
	const message = "DATABASE_DSN is required and must be a PostgreSQL DSN"
	if strings.TrimSpace(rawDSN) == "" {
		return "", errors.New(message)
	}
	dsn, err := ParseDatabaseDSN(rawDSN)
	if errors.Is(err, errUnsupportedDatabaseScheme) {
		return "", errors.New(message)
	}
	if err != nil {
		return "", fmt.Errorf("%s: %w", message, err)
	}
	return dsn, nil
}

// parseClusterConfig reads the Redis variables. REDIS_DSN is a 1.x variable
// and is intentionally never read.
func parseClusterConfig() (ClusterConfig, error) {
	var addrs []string
	for _, raw := range strings.Split(os.Getenv("REDIS_ADDRS"), ",") {
		addr := strings.TrimSpace(raw)
		if addr != "" {
			addrs = append(addrs, addr)
		}
	}
	if len(addrs) == 0 {
		return ClusterConfig{}, fmt.Errorf("REDIS_ADDRS is required")
	}

	redisTLS, err := parseOptionalBool("REDIS_TLS")
	if err != nil {
		return ClusterConfig{}, err
	}
	keyPrefix := valueOrDefault("REDIS_KEY_PREFIX", defaultRedisKeyPrefix)
	if strings.ContainsFunc(keyPrefix, func(r rune) bool { return r == ' ' || r == '\t' || r == '\n' || r == '\r' }) ||
		strings.HasSuffix(keyPrefix, ":") {
		return ClusterConfig{}, fmt.Errorf("REDIS_KEY_PREFIX must not contain whitespace or end with a colon")
	}
	minIdleConns := 0
	if raw := strings.TrimSpace(os.Getenv("REDIS_MIN_IDLE_CONNS")); raw != "" {
		minIdleConns, err = strconv.Atoi(raw)
		if err != nil || minIdleConns < 0 || minIdleConns > RedisPoolSize {
			return ClusterConfig{}, fmt.Errorf("REDIS_MIN_IDLE_CONNS must be an integer from 0 to %d", RedisPoolSize)
		}
	}
	instanceID := strings.TrimSpace(os.Getenv("INSTANCE_ID"))
	if instanceID == "" {
		instanceID, err = defaultInstanceID()
		if err != nil {
			return ClusterConfig{}, err
		}
	}
	responseBindingTTL := defaultResponseBindingTTL
	if raw := strings.TrimSpace(os.Getenv("RESPONSE_BINDING_TTL")); raw != "" {
		responseBindingTTL, err = time.ParseDuration(raw)
		if err != nil || responseBindingTTL < minResponseBindingTTL {
			return ClusterConfig{}, fmt.Errorf("RESPONSE_BINDING_TTL must be a duration of at least 1m")
		}
	}
	return ClusterConfig{
		RedisAddrs:         addrs,
		RedisPassword:      os.Getenv("REDIS_PASSWORD"),
		RedisTLS:           redisTLS != nil && *redisTLS,
		RedisKeyPrefix:     keyPrefix,
		RedisMinIdleConns:  minIdleConns,
		InstanceID:         instanceID,
		ResponseBindingTTL: responseBindingTTL,
	}, nil
}

func defaultInstanceID() (string, error) {
	hostname, err := os.Hostname()
	if err != nil || strings.TrimSpace(hostname) == "" {
		hostname = "gpt-load"
	}
	var suffix [3]byte
	if _, err := rand.Read(suffix[:]); err != nil {
		return "", fmt.Errorf("generate INSTANCE_ID: %w", err)
	}
	return hostname + "-" + hex.EncodeToString(suffix[:]), nil
}

// errUnsupportedDatabaseScheme marks a DATABASE_DSN that is not a
// postgres:// or postgresql:// URL.
var errUnsupportedDatabaseScheme = errors.New("DATABASE_DSN uses unsupported database scheme")

// ParseDatabaseDSN validates DATABASE_DSN as a PostgreSQL URL and returns the
// trimmed DSN. Every other form, including bare file paths, is rejected.
func ParseDatabaseDSN(rawDSN string) (string, error) {
	dsn := strings.TrimSpace(rawDSN)
	if dsn == "" {
		return "", fmt.Errorf("DATABASE_DSN must not be empty")
	}
	parsed, err := url.Parse(dsn)
	if err != nil {
		// url.Error embeds the raw DSN (including the password); report only the cause.
		var urlErr *url.Error
		if errors.As(err, &urlErr) {
			err = urlErr.Err
		}
		return "", fmt.Errorf("DATABASE_DSN is invalid: %w", err)
	}
	switch strings.ToLower(parsed.Scheme) {
	case "postgres", "postgresql":
	default:
		return "", errUnsupportedDatabaseScheme
	}
	if err := validatePostgreSQLURL(parsed); err != nil {
		return "", err
	}
	return dsn, nil
}

func validatePostgreSQLURL(parsed *url.URL) error {
	if parsed.Hostname() == "" {
		return fmt.Errorf("DATABASE_DSN postgres URL must include a host")
	}
	databaseName := strings.TrimPrefix(parsed.Path, "/")
	if databaseName == "" || strings.Contains(databaseName, "/") {
		return fmt.Errorf("DATABASE_DSN postgres URL must include one database name")
	}
	if parsed.Fragment != "" {
		return fmt.Errorf("DATABASE_DSN postgres URL must not include a fragment")
	}
	if _, err := url.ParseQuery(parsed.RawQuery); err != nil {
		return fmt.Errorf("DATABASE_DSN has an invalid postgres query")
	}
	return nil
}

func parseOptionalBool(key string) (*bool, error) {
	value := os.Getenv(key)
	if value == "" {
		return nil, nil
	}
	parsed, err := strconv.ParseBool(value)
	if err != nil {
		return nil, fmt.Errorf("%s must be a boolean", key)
	}
	return &parsed, nil
}

func parsePositiveInt(key string, defaultValue int) (int, error) {
	value := os.Getenv(key)
	if value == "" {
		return defaultValue, nil
	}

	parsed, err := strconv.Atoi(value)
	if err != nil || parsed < 1 {
		return 0, fmt.Errorf("%s must be a positive integer", key)
	}
	return parsed, nil
}

func valueOrDefault(key, defaultValue string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return defaultValue
}
