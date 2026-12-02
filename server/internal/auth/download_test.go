package auth

import (
	"testing"

	"configflow/internal/httpx"
)

func TestReplaceEmbeddedTokens(t *testing.T) {
	const main, scoped = "123456", "synthetic-profile-token"
	const disposition = `inline; filename="copied?token=123456"`
	others := []string{main, "other value/+", "http", "123456 with space"}
	for _, tc := range []struct{ name, body, want string }{
		{"node fields", "password: 123456\nuuid: 12345678-1234-4123-8123-123456789012\nport: 12345\ntype: http",
			"password: 123456\nuuid: 12345678-1234-4123-8123-123456789012\nport: 12345\ntype: http"},
		{"first parameter", "url: https://example.com/feed?token=123456", "url: https://example.com/feed?token=" + scoped},
		{"next parameter", "url: https://example.com/feed?format=surge&token=123456#group", "url: https://example.com/feed?format=surge&token=" + scoped + "#group"},
		{"consecutive parameters", "?token=123456&token=http", "?token=" + scoped + "&token=" + scoped},
		{"template delimiters", "\"?token=123456\" '&token=123456' ?token=123456,\t?token=123456\r\n&token=123456\u3000x",
			"\"?token=" + scoped + "\" '&token=" + scoped + "' ?token=" + scoped + ",\t?token=" + scoped + "\r\n&token=" + scoped + "\u3000x"},
		{"longer credentials", "?token=1234567&token=123456-ab&token=123456/extra&token=123456%20more", "?token=1234567&token=123456-ab&token=123456/extra&token=123456%20more"},
		{"other fields", "token=123456 ?access_token=123456&other=123456 ?TOKEN=123456 https://example.com", "token=123456 ?access_token=123456&other=123456 ?TOKEN=123456 https://example.com"},
		{"other profile raw", "?token=other value/+", "?token=" + scoped},
		{"other profile QueryEscape", "?token=other+value%2F%2B", "?token=" + scoped},
		{"other profile Quote", "&token=other%20value%2F%2B", "&token=" + scoped},
		{"longest raw value", "?token=123456 with space&x=1", "?token=" + scoped + "&x=1"},
		{"already scoped", "?token=" + scoped, "?token=" + scoped},
	} {
		t.Run(tc.name, func(t *testing.T) {
			response := httpx.Text(200, tc.body).WithHeader("Content-Disposition", disposition)
			replaceEmbeddedTokens(response, scoped, others)
			if got := string(response.Body()); got != tc.want {
				t.Errorf("body %q, want %q", got, tc.want)
			}
			if got := response.Header().Get("Content-Disposition"); got != disposition {
				t.Errorf("Content-Disposition %q, want %q", got, disposition)
			}
		})
	}
}
