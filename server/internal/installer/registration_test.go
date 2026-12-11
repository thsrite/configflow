package installer

import (
	"regexp"
	"strings"
	"testing"
)

// registrationFailure extracts the shell's literal and checks it against the
// diagnostic at the Agent registration call site, including any future suffix.
func registrationFailure(t *testing.T) string {
	t.Helper()
	_, after, ok := strings.Cut(agentRegistration, "grep -Fq '")
	fragment, _, closed := strings.Cut(after, "'")
	if !ok || !closed || fragment == "" {
		t.Fatal("missing registration failure matcher")
	}
	source := readFile(t, "../../../backend/agents/go-agent/main.go")
	fatal := regexp.MustCompile(`(?s)cfg\.RegisterAgent\(\); err != nil \{.*?return fail\("([^"]+)"`).FindStringSubmatch(source)
	if len(fatal) != 2 || !strings.Contains(fatal[1], fragment) {
		t.Fatalf("Agent registration diagnostic %q does not contain shell matcher %q", fatal, fragment)
	}
	return fragment
}

func TestRegistrationReadsOnlyNewFailures(t *testing.T) {
	for _, scenario := range []string{"old", "partial", "new", "rotated"} {
		t.Run(scenario, func(t *testing.T) {
			script := writeTemp(t, "register.sh", `set -eu
INIT_SYSTEM=openrc
cf_ui() { :; }
sleep() {
    [ "$mode" = old ] || [ "$mode" = partial ] || exit 42
    echo '{"agent_id":"registered"}' > "$cfg"
}
cfg="$1/config"
log="$1/log"
mode=$2
echo '{}' > "$cfg"
printf '%s\n' "$3" "$3" > "$log"
if [ "$mode" = partial ]; then printf %s "$3" > "$log"; fi
`+agentRegistration+`
mark_agent_registration "$log" > "$1/mark"
case "$mode" in
    rotated) mv "$log" "$log.old"; echo "$3" > "$log" ;;
    new) echo "$3" >> "$log" ;;
esac
wait_agent_registration "$cfg" configflow-agent "$log" "$1/mark"
`)
			r := runShell(t, "sh", script, runOptions{args: []string{t.TempDir(), scenario, registrationFailure(t)}})
			want := 1
			if scenario == "old" || scenario == "partial" {
				want = 0
			}
			if r.code != want {
				t.Fatalf("exit %d, want %d: %s", r.code, want, r.stderr)
			}
		})
	}
}

func TestRegistrationIgnoresEarlierJournalFailure(t *testing.T) {
	script := writeTemp(t, "journal.sh", `set -eu
INIT_SYSTEM=systemd
cfg="$1/config"
failure=$2
echo '{}' > "$cfg"
date() { [ "$1" = '+@%s.%6N' ] && echo '@1000.123456'; }
journalctl() {
    case "$*" in
        '-u configflow-agent --since @1000.123456 --no-pager') echo 'Starting Agent' ;;
        *) echo "$failure" ;;
    esac
}
sleep() { echo '{"agent_id":"registered"}' > "$cfg"; }
cf_ui() { :; }
`+agentRegistration+`
mark_agent_registration "" > "$1/mark"
wait_agent_registration "$cfg" configflow-agent "" "$1/mark"
`)
	result := runShell(t, "sh", script, runOptions{args: []string{t.TempDir(), registrationFailure(t)}})
	if result.code != 0 {
		t.Fatal(result.stderr)
	}
}
