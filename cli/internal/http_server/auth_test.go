package http_server

import (
	"strings"
	"testing"
)

// TestIsValidInternalRedirect tests the OAuth redirect URL validation logic.
// This is a security test to prevent open redirect vulnerabilities.
func TestIsValidInternalRedirect(t *testing.T) {
	tests := []struct {
		name     string
		redirect string
		want     bool
	}{
		// Valid internal redirects
		{"simple relative path", "/chat", true},
		{"nested relative path", "/chat/settings/profile", true},
		{"relative with query params", "/chat?tab=settings", true},
		{"root path", "/", true},
		{"path with hash", "/chat#section", true},

		// Invalid redirects - absolute URLs
		{"https absolute URL", "https://evil.com", false},
		{"http absolute URL", "http://evil.com", false},
		{"ftp absolute URL", "ftp://evil.com", false},

		// Invalid redirects - protocol-relative URLs
		{"protocol-relative URL", "//evil.com", false},
		{"protocol-relative with path", "//evil.com/phishing", false},

		// Invalid redirects - no leading slash
		{"relative without slash", "chat", false},
		{"domain-like path", "evil.com/path", false},

		// Invalid redirects - backslash variants (browser normalization attacks)
		{"backslash at start", "\\evil.com", false},
		{"backslash in path", "/chat\\..\\evil", false},
		{"mixed slashes", "/path\\to\\evil", false},
		{"tab before protocol-relative host", "/\t/evil.com", false},
		{"carriage return before protocol-relative host", "/\r/evil.com", false},
		{"newline before protocol-relative host", "/\n/evil.com", false},
		{"delete control before protocol-relative host", "/\x7f/evil.com", false},

		// Edge cases
		{"empty string", "", false},
		{"just double slash", "//", false},
		{"javascript scheme", "javascript:alert(1)", false},
		{"data scheme", "data:text/html,<script>alert(1)</script>", false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := isValidInternalRedirect(tt.redirect)
			if got != tt.want {
				t.Errorf("isValidInternalRedirect(%q) = %v, want %v", tt.redirect, got, tt.want)
			}
		})
	}
}

func TestLoginHintNormalizesSeparators(t *testing.T) {
	for _, tt := range []struct{ input, want string }{
		{"_Foo__Bar_.@example.com", "foo_bar"},
		{"John -_ Doe", "john-doe"},
		{"john..", "john"},
		{"a_", ""},
		{strings.Repeat("a", 253) + "-b", strings.Repeat("a", 253)},
	} {
		if got := loginHint(tt.input); got != tt.want {
			t.Errorf("loginHint(%q) = %q, want %q", tt.input, got, tt.want)
		}
	}
}
