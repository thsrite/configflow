package installertest

import (
	_ "embed"
	"encoding/json"
	"regexp"
	"strings"
	"sync"
)

//go:embed release-download.json
var releaseDelta []byte

//go:embed registration.json
var registrationDelta []byte

var releaseReplacer = sync.OnceValue(func() *strings.Replacer {
	return deltaReplacer(releaseDelta)
})
var registrationReplacer = sync.OnceValue(func() *strings.Replacer { return deltaReplacer(registrationDelta) })

func deltaReplacer(data []byte) *strings.Replacer {
	var pairs [][2]string
	if err := json.Unmarshal(data, &pairs); err != nil {
		panic(err)
	}
	var flat []string
	for _, pair := range pairs {
		flat = append(flat, pair[0], pair[1])
	}
	return strings.NewReplacer(flat...)
}

var panelDownloadLine = regexp.MustCompile(`(?m)^    if download_release .*?/api/agents/core-download/'?"\$\{1##\*/\}" "\$2"; then return 0; fi\n|^CORE_BASE=.*?/api/agents/core-download'?\n`)

func releaseBaseline(text string) string {
	return releaseReplacer().Replace(panelDownloadLine.ReplaceAllString(text, ""))
}
