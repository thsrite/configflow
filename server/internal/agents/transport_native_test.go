package agents

import (
	"bytes"
	"encoding/json"
	"testing"
	"unicode/utf8"

	"golang.org/x/text/encoding"
	textunicode "golang.org/x/text/encoding/unicode"
	"golang.org/x/text/encoding/unicode/utf32"
)

func FuzzNativeUnicodeTransport(f *testing.F) {
	for _, value := range []string{"", "中文", "a\xff\xe4\xb8", "literal\\u2028\u2028", "𝟙\x00"} {
		f.Add([]byte(value))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		original, err := json.Marshal(string(data))
		if err != nil {
			t.Fatal(err)
		}
		encodings := []encoding.Encoding{textunicode.UTF8BOM, textunicode.UTF16(textunicode.LittleEndian, textunicode.UseBOM), textunicode.UTF16(textunicode.BigEndian, textunicode.UseBOM), utf32.UTF32(utf32.LittleEndian, utf32.UseBOM), utf32.UTF32(utf32.BigEndian, utf32.UseBOM)}
		for _, enc := range encodings {
			wire, err := enc.NewEncoder().Bytes(original)
			if err != nil {
				t.Fatal(err)
			}
			decoded, ok := DecodeJSONBytes(wire)
			if !ok || !bytes.Equal([]byte(decoded), original) {
				t.Fatalf("Unicode transport lost JSON bytes: encoding=%v", enc)
			}
		}
	})
}

func referenceJSONEnvelope(data []byte) (string, bool) {
	enc, width, order := unicodeEncoding(data)
	if width == 1 && !utf8.Valid(bytes.TrimPrefix(data, []byte{0xef, 0xbb, 0xbf})) {
		return "", false
	}
	if len(data)%width != 0 {
		return "", false
	}
	if width == 4 {
		for i := 0; i < len(data); i += 4 {
			if order.Uint32(data[i:]) > utf8.MaxRune {
				return "", false
			}
		}
	}
	decoded, err := enc.NewDecoder().Bytes(data)
	return string(decoded), err == nil
}

func FuzzJSONPayload(f *testing.F) {
	for _, s := range []string{"", "[]", "\xef\xbb\xbf{}", "\xff\xfe1\x00", "\xfe\xff\xd8\x00", "\x00\x00\xfe\xff\x00\x11\x00\x00"} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, raw []byte) {
		want, ok := referenceJSONEnvelope(raw)
		got, valid := JSONPayload(raw)
		if ok != valid || want != string(got) {
			t.Fatalf("%x -> %q %v, want %q %v", raw, got, valid, want, ok)
		}
	})
}
