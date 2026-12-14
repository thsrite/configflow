package httpx

import (
	"bytes"
	"encoding/json"
	"encoding/json/jsontext"
	"errors"
	"io"
	"slices"
	"unicode/utf8"

	"configflow/internal/redact"
)

// responsePosition tracks both the byte offset and the next container in
// document order. ends records the position immediately after each container.
type responsePosition struct{ offset, container int }
type responseDocument struct {
	text []byte
	ends []responsePosition
}

func indexResponse(raw []byte) responseDocument {
	doc := responseDocument{text: raw}
	// Count actual containers, excluding brackets in strings. Allocate the
	// index once even for large arrays of small objects.
	count := 0
	for i := 0; i < len(raw); i++ {
		switch raw[i] {
		case '"':
			i = doc.stringEnd(i) - 1
		case '{', '[':
			count++
		}
	}
	doc.ends = make([]responsePosition, 0, count)
	var stack []int
	for i := 0; i < len(raw); i++ {
		switch raw[i] {
		case '"':
			i = doc.stringEnd(i) - 1
		case '{', '[':
			stack = append(stack, len(doc.ends))
			doc.ends = append(doc.ends, responsePosition{})
		case '}', ']':
			index := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			doc.ends[index] = responsePosition{i + 1, len(doc.ends)}
		}
	}
	return doc
}

func (d *responseDocument) stringEnd(i int) int {
	for i++; ; i++ {
		switch d.text[i] {
		case '\\':
			i++
		case '"':
			return i + 1
		}
	}
}

// member skips the separators between tokens of a validated object or array.
func (d *responseDocument) member(i int) int {
	for ; i < len(d.text); i++ {
		switch d.text[i] {
		case ' ', '\r', '\n', '\t', ',', ':':
		default:
			return i
		}
	}
	return i
}
func (d *responseDocument) next(p responsePosition) responsePosition {
	switch d.text[p.offset] {
	case '{', '[':
		p = d.ends[p.container]
	case '"':
		p.offset = d.stringEnd(p.offset)
	default:
		for p.offset < len(d.text) && !isScalarEnd(d.text[p.offset]) {
			p.offset++
		}
	}
	p.offset = d.member(p.offset)
	return p
}
func isScalarEnd(c byte) bool {
	switch c {
	case ',', ']', '}', ' ', '\t', '\n', '\r':
		return true
	}
	return false
}

func (d *responseDocument) first(p responsePosition) responsePosition {
	return responsePosition{d.member(p.offset + 1), p.container + 1}
}

func (s *responseRedactor) stringAt(start int) string {
	return s.decodeString(s.doc.text[start:s.doc.stringEnd(start)])
}

func (s *responseRedactor) decodeString(raw []byte) string {
	// The input is valid JSON. AppendUnquote retains replacement characters for invalid Unicode.
	if !bytes.ContainsRune(raw, '\\') && utf8.Valid(raw) {
		unquoted := raw[1 : len(raw)-1]
		if cached, ok := s.cache[string(unquoted)]; ok && cached == string(unquoted) {
			return cached
		}
		return string(unquoted)
	}
	text, _ := jsontext.AppendUnquote(nil, raw)
	return string(text)
}

type responseField struct {
	index responsePosition
	plain bool
}

// An object needs a sort before emission. Only the active objects' member
// ranges are retained; arrays and scalar tokens go straight to the encoder.
type responseObject struct {
	keys     []string
	original map[string]responsePosition
	output   map[string]responseField
}

type responseRedactor struct {
	doc      responseDocument
	encoder  *jsontext.Encoder
	secrets  redact.Secrets
	cache    map[string]string
	sortKeys bool
	objects  []*responseObject
	ctx      *Ctx
	status   int
}

func transformResponse(text []byte, secrets redact.Secrets, sortKeys bool, c *Ctx, status int) ([]byte, error) {
	if c != nil && bytes.Equal(bytes.TrimSpace(text), []byte("null")) {
		return text, nil
	}
	if !json.Valid(text) {
		return nil, errors.New("invalid JSON response")
	}
	return transformValidResponse(text, secrets, sortKeys, c, status)
}

func transformValidResponse(text []byte, secrets redact.Secrets, sortKeys bool, c *Ctx, status int) ([]byte, error) {
	doc := indexResponse(text)
	var out bytes.Buffer
	out.Grow(len(text) + 1)
	s := responseRedactor{doc: doc, ctx: c, status: status, secrets: secrets, sortKeys: sortKeys, cache: map[string]string{},
		// The output is pre-sized. Use the streaming writer so jsontext does not
		// reserve additional space in the completed bytes.Buffer.
		encoder: jsontext.NewEncoder(struct{ io.Writer }{&out}, jsontext.EscapeForJS(true), jsontext.AllowDuplicateNames(true))}
	if err := s.value(responsePosition{offset: doc.member(0)}, 0, c == nil, false); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(out.Bytes(), []byte{'\n'}), nil
}

func (s *responseRedactor) str(value string) string {
	if result, ok := s.cache[value]; ok {
		return result
	}
	result := value
	if redact.ContainsEncodedSecret(value, s.secrets) {
		result = redact.Redacted
	}
	if len(value) <= 1024 && len(s.cache) < 4096 {
		s.cache[value] = result
	}
	return result
}

func (s *responseRedactor) value(index responsePosition, depth int, plain, settings bool) error {
	start := index.offset
	kind := s.doc.text[start]
	if !plain && depth >= responseMaxDepth && (kind == '{' || kind == '[') {
		return s.encoder.WriteToken(jsontext.String(redact.Redacted))
	}
	switch kind {
	case '"':
		v := s.stringAt(start)
		if !plain {
			v = s.str(v)
		}
		return s.encoder.WriteToken(jsontext.String(v))
	case '[':
		if err := s.encoder.WriteToken(jsontext.BeginArray); err != nil {
			return err
		}
		for i := s.doc.first(index); s.doc.text[i.offset] != ']'; i = s.doc.next(i) {
			if err := s.value(i, depth+1, plain, false); err != nil {
				return err
			}
		}
		return s.encoder.WriteToken(jsontext.EndArray)
	case '{':
		return s.object(index, depth, plain, settings)
	default:
		end := start
		for end < len(s.doc.text) && !isScalarEnd(s.doc.text[end]) {
			end++
		}
		return s.encoder.WriteValue(s.doc.text[start:end])
	}
}
func (s *responseRedactor) object(index responsePosition, depth int, plain, settings bool) error {
	for len(s.objects) <= depth {
		s.objects = append(s.objects, nil)
	}
	f := s.objects[depth]
	if f == nil {
		f = &responseObject{original: map[string]responsePosition{}, output: map[string]responseField{}}
		s.objects[depth] = f
	}
	clear(f.original)
	clear(f.output)
	f.keys = f.keys[:0]
	for i := s.doc.first(index); s.doc.text[i.offset] != '}'; {
		end := s.doc.stringEnd(i.offset)
		name := s.decodeString(s.doc.text[i.offset:end])
		value := responsePosition{s.doc.member(end), i.container}
		if _, seen := f.original[name]; !seen {
			f.keys = append(f.keys, name)
		}
		f.original[name] = value
		i = s.doc.next(value)
	}
	if s.sortKeys {
		slices.Sort(f.keys)
	}
	for _, name := range f.keys {
		key := name
		if !plain {
			if redact.SensitiveSystemConfigFields[key] {
				continue
			}
			key = s.str(key)
		}
		f.output[key] = responseField{f.original[name], plain}
	}
	if !plain && (depth == 0 || settings) {
		s.restore(f, settings)
	}
	f.keys = f.keys[:0]
	for k := range f.output {
		f.keys = append(f.keys, k)
	}
	slices.Sort(f.keys)
	if err := s.encoder.WriteToken(jsontext.BeginObject); err != nil {
		return err
	}
	for _, key := range f.keys {
		if err := s.encoder.WriteToken(jsontext.String(key)); err != nil {
			return err
		}
		field := f.output[key]

		nestedSettings := depth == 0 && key == "settings" && !plain && s.status == 200 && oxidnsSettingsEndpoints[s.ctx.Endpoint] && s.ctx.Request.Method == "POST"
		if err := s.value(field.index, depth+1, field.plain, nestedSettings); err != nil {
			return err
		}
	}
	return s.encoder.WriteToken(jsontext.EndObject)
}

// restore reinstates the same endpoint-specific original values after key
// collisions have been resolved. Plain values still receive canonical encoding.
func (s *responseRedactor) restore(f *responseObject, settings bool) {
	keep := func(key string, kind byte) {
		if index, present := f.original[key]; present && (kind == 0 || s.doc.text[index.offset] == kind) {
			f.output[key] = responseField{index, true}
		}
	}
	endpoint := s.ctx.Endpoint
	if s.status == 200 {
		if settings || oxidnsSettingsEndpoints[endpoint] && s.ctx.Request.Method != "POST" {
			for _, key := range oxidnsNativeKeys {
				keep(key, 0)
			}
		}
		if settings {
			return
		}
		if renderDraftEndpoints[endpoint] {
			keep("config", '"')
		}
		if oxidnsValuesEndpoints[endpoint] {
			keep("values", '{')
		}
		if endpoint == "profiles.access_token" {
			keep("access_token", '"')
		}
		if endpoint == "settings.handle_rule_fetch_proxy" {
			keep("rule_fetch_proxy", '"')
		}
	}
	success, present := f.original["success"]
	if settings || !present || s.doc.text[success.offset] != 't' {
		return
	}
	if tokenEndpoints[endpoint] && s.status >= 200 && s.status < 300 {
		keep("token", '"')
	}
	if artifactEndpoints[endpoint] && s.status == 200 {
		keep("content", '"')
	}
}
