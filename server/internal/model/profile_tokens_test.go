package model

import (
	"bytes"
	"testing"
)

func TestStoredProfileTokensOnlyAcceptText(t *testing.T) {
	const raw = `{"p1":"synthetic-token","p2":123,"p3":false}`
	for _, member := range []bool{false, true} {
		var settings SystemConfig
		var err error
		if member {
			_, _, err = DecodeStoredMember(&settings, "profile_tokens", []byte(raw), "profile_tokens")
		} else {
			err = settings.UnmarshalJSON([]byte(`{"profile_tokens":` + raw + `}`))
		}
		if err != nil {
			t.Fatal(err)
		}
		for id, want := range map[string]string{"p1": "synthetic-token", "p2": "", "p3": ""} {
			if got, _ := settings.ProfileTokens.Get(id); got != want {
				t.Fatalf("member=%v id=%s: %q", member, id, got)
			}
		}
	}
	var empty SystemConfig
	if err := empty.UnmarshalJSON([]byte(`{"profile_tokens":{}}`)); err != nil {
		t.Fatal(err)
	}
	data, err := Marshal(empty)
	if err != nil || bytes.Contains(data, []byte("profile_tokens")) {
		t.Fatalf("empty settings %s: %v", data, err)
	}
}
