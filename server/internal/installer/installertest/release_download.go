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

//go:embed reinstall.json
var reinstallDelta []byte
var reinstallReplacer = sync.OnceValue(func() *strings.Replacer { return deltaReplacer(reinstallDelta) })

func reinstallBaseline(text string) string {
	text = reinstallReplacer().Replace(text)
	const start = "if [ \"$INIT_SYSTEM\" = systemd ]; then\n    unit_path=/etc/systemd/system/configflow-agent.service\n"
	i := strings.Index(text, start)
	if i < 0 {
		return text
	}
	prefix, rest := text[:i], text[i+len(start):]
	unit, rest, ok := strings.Cut(rest, "\nelse\n    unit_path=/etc/init.d/configflow-agent\n")
	if !ok {
		return text
	}
	rc, rest, ok := strings.Cut(rest, "\nfi\n# Stop the previous")
	if !ok {
		return text
	}
	const source = `cat > "$AGENT_ROLLBACK_DIR/unit"`
	const install = `    cp "$AGENT_ROLLBACK_DIR/unit" "$unit_path"`
	rest = strings.Replace(rest, install, strings.Replace(unit, source, "cat > /etc/systemd/system/configflow-agent.service", 1), 1)
	rest = strings.Replace(rest, install, strings.Replace(rc, source, "cat > /etc/init.d/configflow-agent", 1), 1)
	return prefix + "# Stop the previous" + rest
}
