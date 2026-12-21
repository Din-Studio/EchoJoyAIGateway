package redact

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func TestRedactorStringCoversCredentialShapes(t *testing.T) {
	redactor := New()
	tests := []struct {
		name  string
		input string
	}{
		{name: "OpenAI key", input: `error for sk-proj-abcdefghijklmnopqrstuvwxyz`},
		{name: "AccessKey", input: `token=gl-0123456789abcdef0123456789abcdef`},
		{name: "JSON field", input: `{"api_key":"custom-secret-value"}`},
		{name: "query field", input: `url?key=custom-secret-value&model=gpt-4o`},
		{name: "full URL query", input: `request failed at https://upstream.example/v1/responses?access_token=custom-secret-value&model=gpt-4o`},
		{name: "authorization", input: `Authorization: Bearer custom-secret-value`},
		{name: "cookie", input: `Cookie: session=custom-secret-value`},
		{name: "bare bearer", input: `provider returned Bearer custom-secret-value`},
		{name: "client secret", input: `client_secret=custom-secret-value`},
		{name: "reversible redaction token", input: `upstream echoed gld1_50_Td2RZbM74JpizRwe4m_ji9Fsg5B9vD97EUK_HoAC0ce7JdwNiA`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := redactor.String(tt.input)
			if got == tt.input || !strings.Contains(got, Placeholder) ||
				strings.Contains(got, "custom-secret-value") {
				t.Fatalf("String() = %q, want redacted placeholder", got)
			}
		})
	}
}

func TestExtractErrorMessageUsesOnlySafeMessageShapes(t *testing.T) {
	tests := []struct {
		name string
		body []byte
		want string
	}{
		{
			name: "nested JSON message",
			body: []byte(`{"error":{"message":"invalid credentials"}}`),
			want: "invalid credentials",
		},
		{
			name: "plain text message",
			body: []byte(`auth_unavailable: no auth available`),
			want: "auth_unavailable: no auth available",
		},
		{
			name: "failed response message",
			body: []byte(`{"type":"response.failed","response":{"error":{"message":"Selected model is at capacity."}}}`),
			want: "Selected model is at capacity.",
		},
		{name: "response content is not an error", body: []byte(`{"response":{"message":"do not retain"}}`)},
		{name: "unknown JSON", body: []byte(`{"debug":{"message":"do not retain"}}`)},
		{name: "HTML", body: []byte(`<html><body>do not retain</body></html>`)},
		{name: "binary", body: []byte("do not\x00retain")},
		{name: "JSON escaped control", body: []byte(`{"message":"do not\u0000retain"}`)},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := ExtractErrorMessage(test.body); got != test.want {
				t.Fatalf("ExtractErrorMessage() = %q, want %q", got, test.want)
			}
		})
	}
}

func TestRedactorDoesNotTreatAuthenticationTextAsCredentials(t *testing.T) {
	input := "Basic authentication failed"
	if got := New().String(input); got != input {
		t.Fatalf("String() = %q, want %q", got, input)
	}
}

func TestSanitizeErrorMessageTextPreservesDiagnosticPrefixes(t *testing.T) {
	for _, test := range []struct {
		name  string
		value string
		want  string
	}{
		{name: "redacted prefix", value: "[REDACTED] is invalid", want: "[REDACTED] is invalid"},
		{name: "provider prefix", value: "  [provider] request failed  ", want: "[provider] request failed"},
		{name: "JSON object", value: `{"message":"private diagnostic"}`},
		{name: "JSON array", value: `["private diagnostic"]`},
		{name: "HTML", value: " <html>private diagnostic</html>"},
		{name: "null byte", value: "private\x00diagnostic"},
		{name: "escape sequence", value: "private\x1b[31mdiagnostic"},
		{name: "C1 control", value: "private\u0085diagnostic"},
		{name: "invalid UTF-8", value: "private\xffdiagnostic"},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := SanitizeErrorMessageText(test.value); got != test.want {
				t.Fatalf("SanitizeErrorMessageText() = %q, want %q", got, test.want)
			}
		})
	}
}

func TestRedactorStringRedactsEntireAuthorizationValue(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{
			name:  "double quoted JSON bearer",
			input: `{"authorization":"Bearer custom-json-secret","safe":"kept"}`,
			want:  `{"authorization":"[REDACTED]","safe":"kept"}`,
		},
		{
			name:  "double quoted JSON basic",
			input: `{"Authorization":"Basic custom-json-secret","safe":"kept"}`,
			want:  `{"Authorization":"[REDACTED]","safe":"kept"}`,
		},
		{
			name:  "single quoted value",
			input: `{'authorization':'Token custom-single-secret','safe':'kept'}`,
			want:  `{'authorization':'[REDACTED]','safe':'kept'}`,
		},
		{
			name:  "basic header",
			input: "Authorization: Basic custom-header-secret\nX-Safe: kept",
			want:  "Authorization: [REDACTED]\nX-Safe: kept",
		},
	}

	redactor := New()
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := redactor.String(tt.input); got != tt.want {
				t.Fatalf("String() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestRedactorUsesExactKnownSecretForCustomPrefixes(t *testing.T) {
	const secret = "provider-secret-without-standard-prefix"
	got := New().String("upstream echoed "+secret+" twice "+secret, secret)
	if strings.Contains(got, secret) || strings.Count(got, Placeholder) != 2 {
		t.Fatalf("String() = %q, want both known-secret occurrences redacted", got)
	}
}

func TestRedactorPreservesControlledAccessKeyLocator(t *testing.T) {
	redactor := New()
	for _, locator := range []string{
		"access-key:1",
		"access-key:18446744073709551615",
		"access-key:unknown",
	} {
		if got := redactor.String(locator); got != locator {
			t.Errorf("String(%q) = %q, want controlled locator", locator, got)
		}
	}
	for _, unsafe := range []string{
		"access-key:0",
		"access-key:-1",
		"access-key:gl-client-access-secret-0002",
		"prefix access-key:1",
	} {
		if got := redactor.String(unsafe); got == unsafe ||
			!strings.Contains(got, Placeholder) {
			t.Errorf("String(%q) = %q, want redacted", unsafe, got)
		}
	}
}

func TestRedactorLeavesOrdinaryTextAndEmptySecretsAlone(t *testing.T) {
	inputs := []string{
		"model gpt-4o completed normally",
		`{"monkey":"banana","token_count":12}`,
	}
	for _, input := range inputs {
		if got := New().String(input, ""); got != input {
			t.Fatalf("String() = %q, want %q", got, input)
		}
	}
}

func TestRedactorBytesDoesNotAliasInput(t *testing.T) {
	input := []byte(`{"token":"custom-secret"}`)
	got := New().Bytes(input)
	if bytes.Equal(got, input) || !bytes.Contains(got, []byte(Placeholder)) {
		t.Fatalf("Bytes() = %q, want redacted copy", got)
	}
	if string(input) != `{"token":"custom-secret"}` {
		t.Fatalf("Bytes() mutated input: %q", input)
	}
}

func TestRedactorPreservesCompactJSONAfterURLQuery(t *testing.T) {
	input := `{"error":{"message":"You've reached your 5-hour usage limit. Your quota will reset when the current 5-hour window ends. To continue now, purchase extra usage or upgrade your plan: https://www.kimi.com/settings/subscription?tab=quota","type":"exceeded_current_quota_error"}}`
	got := New().String(input)
	if !json.Valid([]byte(got)) {
		t.Fatalf("redacted JSON is invalid: %s", got)
	}
	if strings.Contains(got, "tab=quota") {
		t.Fatalf("query parameter was not redacted: %s", got)
	}
	if !strings.Contains(got, `https://www.kimi.com/settings/subscription?[REDACTED]`) {
		t.Fatalf("expected redacted URL placeholder: %s", got)
	}
	if !strings.Contains(got, `"type":"exceeded_current_quota_error"`) {
		t.Fatalf("redactor truncated error.type field: %s", got)
	}
}

func TestRedactorURLQueryDoesNotLeakAcrossSemicolonOrComma(t *testing.T) {
	redactor := New()
	cases := []struct {
		name  string
		input string
	}{
		{
			name:  "semicolon query param",
			input: `upstream failed at https://api.example/v1/chat?model=foo;api_key=custom-secret-value`,
		},
		{
			name:  "aws sigv4 signed headers",
			input: `GET https://s3.example/obj?X-Amz-SignedHeaders=host;x-amz-date&X-Amz-Security-Token=custom-secret-value&X-Amz-Signature=deadbeef`,
		},
		{
			name:  "comma in scope before secret code",
			input: `redirect https://auth.example/cb?scope=openid,email&code=custom-secret-value`,
		},
		{
			name:  "semicolon bare param",
			input: `foo=bar;api_key=custom-secret-value`,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := redactor.String(tc.input)
			if strings.Contains(got, "custom-secret-value") || strings.Contains(got, "deadbeef") {
				t.Fatalf("String() leaked secret: %q", got)
			}
			if !strings.Contains(got, Placeholder) {
				t.Fatalf("String() missing placeholder: %q", got)
			}
		})
	}
}

func TestRedactorURLQueryIsIdempotentAcrossRepeatedCalls(t *testing.T) {
	redactor := New()
	cases := []struct {
		name  string
		input string
		want  string
	}{
		{
			name:  "kimi compact JSON URL",
			input: `{"error":{"message":"upgrade: https://www.kimi.com/settings/subscription?tab=quota","type":"exceeded_current_quota_error"}}`,
			want:  `{"error":{"message":"upgrade: https://www.kimi.com/settings/subscription?[REDACTED]","type":"exceeded_current_quota_error"}}`,
		},
		{
			name:  "bracketed URL",
			input: `see [https://example.com/path?token=secret-value]`,
			want:  `see [https://example.com/path?[REDACTED]]`,
		},
		{
			name:  "already redacted plus trailing query",
			input: `url https://example.com/path?[REDACTED]&token=secret-value`,
			want:  `url https://example.com/path?[REDACTED]`,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			once := redactor.String(tc.input)
			if once != tc.want {
				t.Fatalf("first pass = %q, want %q", once, tc.want)
			}
			twice := redactor.String(once)
			if twice != tc.want {
				t.Fatalf("second pass = %q, want %q", twice, tc.want)
			}
			thrice := redactor.String(twice)
			if thrice != tc.want {
				t.Fatalf("third pass = %q, want %q", thrice, tc.want)
			}
		})
	}
}
