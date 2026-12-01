package auth

import (
	"bytes"
	"strings"
	"testing"

	"configflow/internal/logx"
)

func TestO9FromEnvReplacesUnsafeSigningKeys(t *testing.T) {
	t.Setenv("ADMIN_USERNAME", "synthetic-admin")
	t.Setenv("ADMIN_PASSWORD", "synthetic-password")
	tests := []struct{ name, value, reason string }{
		{"unset", "", msgJWTSecretUnset},
		{"compose-placeholder", "your-unique-secret-key-at-least-32-chars", msgJWTSecretPlaceholder},
		{"docs-placeholder", "replace-with-at-least-32-random-characters", msgJWTSecretPlaceholder},
		{"short", "synthetic-short-secret", msgJWTSecretShort},
		{"31-bytes", strings.Repeat("a", 31), msgJWTSecretShort},
		{"32-bytes", strings.Repeat("b", 32), ""},
		{"utf8-bytes", strings.Repeat("密", 11), ""},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Setenv("JWT_SECRET_KEY", test.value)
			var output bytes.Buffer
			root, err := logx.Setup(logx.Config{Level: logx.Warning, Console: &output})
			if err != nil {
				t.Fatal(err)
			}
			defer root.Close()
			first, second := FromEnv(), FromEnv()
			previous := Configure(first)
			defer Configure(previous)
			token, err := GenerateToken("synthetic-admin")
			if err != nil {
				t.Fatal(err)
			}
			Configure(second)
			verified, err := VerifyToken(token)
			if err != nil {
				t.Fatal(err)
			}
			if verified.Failed() != (test.reason != "") {
				t.Error("session persistence does not match the signing key policy")
			}
			if test.reason == "" {
				if first.SecretKey != test.value || second.SecretKey != test.value || output.Len() != 0 {
					t.Fatal("valid key changed or warned")
				}
				return
			}
			if len(first.SecretKey) < 32 || first.SecretKey == test.value || first.SecretKey == second.SecretKey {
				t.Error("unsafe key was reused")
			}
			// The stored key replaces it at startup (UsePanelAccounts); only a
			// key that cannot be stored is warned about, by TemporarySecretWarning.
			if first.UnsafeSecretReason != test.reason || output.Len() != 0 {
				t.Errorf("reason %q, output %q", first.UnsafeSecretReason, output.String())
			}
		})
	}
}

func TestO9TemporarySigningKeyWarningOnlyWhenLoginEnabled(t *testing.T) {
	for _, credentials := range []struct {
		name, username, password string
		warning                  bool
	}{
		{"disabled", "", "", false},
		{"username-only", "synthetic-admin", "", false},
		{"password-only", "", "synthetic-password", false},
		{"enabled", "synthetic-admin", "synthetic-password", true},
	} {
		for _, key := range []struct{ name, value string }{
			{"unset", ""}, {"placeholder", "your-unique-secret-key-at-least-32-chars"}, {"short", "synthetic-short-key"},
		} {
			t.Run(credentials.name+"/"+key.name, func(t *testing.T) {
				t.Setenv("ADMIN_USERNAME", credentials.username)
				t.Setenv("ADMIN_PASSWORD", credentials.password)
				t.Setenv("JWT_SECRET_KEY", key.value)
				var output bytes.Buffer
				root, err := logx.Setup(logx.Config{Level: logx.Warning, Console: &output})
				if err != nil {
					t.Fatal(err)
				}
				defer root.Close()
				first, second := FromEnv(), FromEnv()
				if len(first.SecretKey) < 32 || first.SecretKey == key.value || first.SecretKey == second.SecretKey {
					t.Fatal("unsafe key policy changed when logging was disabled")
				}
				first.TemporarySecretWarning()
				if credentials.warning {
					for _, want := range []string{"WARNING", first.UnsafeSecretReason, "JWT_SECRET_KEY"} {
						if !strings.Contains(output.String(), want) {
							t.Fatalf("missing %q in %s", want, output.String())
						}
					}
					if strings.Contains(output.String(), first.SecretKey) {
						t.Fatal("warning disclosed key")
					}
				} else if output.Len() != 0 {
					t.Fatalf("disabled login emitted a misleading login warning: %s", output.String())
				}
				if first.AdminUsername != credentials.username || first.AdminPassword != credentials.password {
					t.Fatal("login settings changed")
				}
			})
		}
	}
}
