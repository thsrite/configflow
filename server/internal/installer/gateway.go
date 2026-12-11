package installer

import (
	"context"
	"os"
	"path/filepath"
	"strings"

	"configflow/internal/agents/upgrades"
	"configflow/internal/resource"
	"configflow/internal/weburl"
)

// Port of backend/agents/gateway_install_script.py: the pinned, opt-in
// Linux gateway core installer.

type textItem struct{ key, value string }

// ReleaseAsset is one CORE_RELEASES asset.
type ReleaseAsset struct{ URL, SHA256 string }

// CoreRelease is one CORE_RELEASES entry.
type CoreRelease struct {
	Service string
	Version string
	Assets  map[string]ReleaseAsset
}

// AgentsStaticDir is the directory download_agent_binary serves:
// $AGENTS_STATIC_DIR (default /opt/configflow/static/agents), or
// backend/static/agents when that does not exist.
func AgentsStaticDir() string {
	directory, set := os.LookupEnv("AGENTS_STATIC_DIR")
	if !set {
		directory = "/opt/configflow/static/agents"
	}
	if _, err := os.Stat(directory); err != nil {
		directory = resource.FromEnv().Backend("static/agents")
	}
	return directory
}

// LocalAgentChecksums is local_agent_checksums(): the SHA256 of the
// binaries served by agents.download_agent_binary.
func LocalAgentChecksums() (map[string]string, error) {
	directory := AgentsStaticDir()
	if value, set := os.LookupEnv("AGENTS_STATIC_DIR"); set && value == "" {
		// Path('') is '.', which exists (os.path.exists('') in the download
		// route is False, hence AgentsStaticDir's default there).
		directory = "."
	}
	return localAgentChecksums(directory, []string{"linux-amd64", "linux-arm64"})
}

func localAgentChecksums(directory string, arches []string) (map[string]string, error) {
	checksums := map[string]string{}
	for _, arch := range arches {
		binary := filepath.Join(directory, "configflow-agent-"+arch)
		info, err := os.Stat(binary)
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		digest, err := upgrades.InstallerChecksum(context.Background(), binary)
		if err != nil {
			return nil, err
		}
		checksums[arch] = digest
	}
	return checksums, nil
}

// httpURL is _http_url(value, name).
func httpURL(value, name string) (string, error) {
	if weburl.HasControl(value) {
		return "", invalidInput(name + " must be an HTTP(S) URL")
	}
	parsed, err := weburl.Parse(value)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Hostname() == "" || weburl.HasCredentials(parsed) || parsed.Fragment != "" {
		return "", invalidInput(name + " must be an HTTP(S) URL without credentials or fragment")
	}
	return strings.TrimRight(value, "/"), nil
}

// GatewayInstallOptions contains the native gateway renderer input.
// A nil AgentChecksums hashes the local binaries; a non-nil empty map explicitly
// supplies no checksums. Callers supply both Agent ports.
type GatewayInstallOptions struct {
	ServerURL         string
	AgentName         string
	AgentIP           string
	BinaryDownloadURL string
	MihomoAgentPort   int
	OxidnsAgentPort   int
	EnrollmentURL     string
	EnrollmentToken   string
	AgentChecksums    map[string]string
	InstallationID    string
	FullTun           bool
}

func isSHA256Hex(s string) bool {
	if len(s) != 64 {
		return false
	}
	for i := 0; i < len(s); i++ {
		if !(s[i] >= '0' && s[i] <= '9' || s[i] >= 'a' && s[i] <= 'f') {
			return false
		}
	}
	return true
}

// RenderGatewayInstall is generate_gateway_install_script.
func RenderGatewayInstall(o GatewayInstallOptions) (string, error) {
	serverURL, err := httpURL(o.ServerURL, "server_url")
	if err != nil {
		return "", err
	}
	download := o.BinaryDownloadURL
	if download == "" {
		download = serverURL + "/api/agents/download"
	}
	binaryDownloadURL, err := httpURL(download, "binary_download_url")
	if err != nil {
		return "", err
	}
	if o.AgentIP != "" {
		address, err := parseIPv4(o.AgentIP)
		if err != nil {
			return "", invalidInput("Gateway Agent address must be an IPv4 address")
		}
		if isLoopback(address) || isMulticast(address) || isUnspecified(address) || isLinkLocal(address) {
			return "", invalidInput("Gateway Agent address must be a usable LAN IPv4 address")
		}
	}
	if (o.EnrollmentURL != "") != (o.EnrollmentToken != "") {
		return "", invalidInput("Both enrollment_url and enrollment_token are required together")
	}
	enrollmentURL := o.EnrollmentURL
	if enrollmentURL != "" {
		if enrollmentURL, err = httpURL(enrollmentURL, "enrollment_url"); err != nil {
			return "", err
		}
		a, err := weburl.Parse(enrollmentURL)
		if err != nil {
			return "", invalidInput(err.Error())
		}
		b, err := weburl.Parse(serverURL)
		if err != nil {
			return "", invalidInput(err.Error())
		}
		if a.Scheme != b.Scheme || a.User.String() != b.User.String() || a.Host != b.Host {
			return "", invalidInput("Enrollment endpoint must use the ConfigFlow server origin")
		}
	}
	if o.EnrollmentToken != "" && !IsSessionToken(o.EnrollmentToken) {
		return "", invalidInput("Invalid installation-session token")
	}
	checksums := o.AgentChecksums
	if checksums == nil {
		if checksums, err = LocalAgentChecksums(); err != nil {
			return "", err
		}
	}
	if len(checksums) == 0 {
		return "", invalidInput(msgAgentBinaryUnavailable)
	}
	for arch, digest := range checksums {
		if (arch != "linux-amd64" && arch != "linux-arm64") || !isSHA256Hex(digest) {
			return "", invalidInput("Invalid Agent architecture or SHA256 digest")
		}
	}
	aioOptions := DefaultAIOOptions(serverURL, o.AgentName)
	aioOptions.AgentIP = o.AgentIP
	aioOptions.BinaryDownloadURL = binaryDownloadURL
	if o.MihomoAgentPort != 0 {
		aioOptions.MihomoAgentPort = o.MihomoAgentPort
	}
	if o.OxidnsAgentPort != 0 {
		aioOptions.OxidnsAgentPort = o.OxidnsAgentPort
	}
	aioOptions.MihomoServiceBinary = "/usr/local/bin/mihomo"
	aioOptions.OxidnsServiceBinary = "/usr/local/bin/oxidns"
	aioOptions.NonInteractive = true
	aioOptions.VerifiedAgentPath = "$GATEWAY_STAGE/configflow-agent"
	aioOptions.InstallationID = o.InstallationID
	if o.InstallationID != "" {
		aioOptions.InstallationToken = o.EnrollmentToken
	}
	aioOptions.ManageIPv4Forwarding = o.FullTun
	aioOptions.ManageTun = o.FullTun
	aioOptions.TunPrepareAssumeEnabled = o.FullTun
	if o.FullTun {
		aioOptions.InstallationDescription = "为上一步准备好的 Mihomo 和 OxiDNS 安装 Agent，开启并持久化 IPv4 转发、准备 TUN；不改核心配置、不重启核心。"
	} else {
		aioOptions.InstallationDescription = "为上一步准备好的 Mihomo 和 OxiDNS 安装 Agent，不改核心配置、不重启核心。"
	}
	aio, err := RenderAIOInstall(aioOptions)
	if err != nil {
		return "", err
	}
	values := map[string]string{
		"core_base_shell":            shlexQuote(strings.TrimRight(serverURL, "/") + "/api/agents/core-download"),
		"aio_script":                 aio,
		"agent_install_dependencies": strings.TrimRight(AgentInstallDependencies, "\n"),
		"binary_download_url_shell":  shlexQuote(binaryDownloadURL),
		"enrollment_url_shell":       shlexQuote(enrollmentURL),
		"enrollment_token_shell":     shlexQuote(o.EnrollmentToken),
		"agent_amd64_sha_shell":      shlexQuote(checksums["linux-amd64"]),
		"agent_arm64_sha_shell":      shlexQuote(checksums["linux-arm64"]),
	}
	table := SelectiveText
	if o.FullTun {
		table = FullTunText
	}
	for _, item := range table {
		values[item.key] = item.value
	}
	for _, release := range CoreReleases {
		values[release.Service+"_version_shell"] = shlexQuote(release.Version)
		for _, arch := range []string{"amd64", "arm64"} {
			asset := release.Assets["linux-"+arch]
			values[release.Service+"_"+arch+"_url_shell"] = shlexQuote(asset.URL)
			values[release.Service+"_"+arch+"_sha_shell"] = shlexQuote(asset.SHA256)
		}
	}
	return WithInstallOutput(substitute(installGatewayTemplate, values)), nil
}

// ShellAgentChecksums returns the checksums for architectures served to ordinary installers.
func ShellAgentChecksums() (map[string]string, error) {
	directory := AgentsStaticDir()
	if !filepath.IsAbs(directory) {
		directory = filepath.Join(resource.FromEnv().Path("backend"), directory)
	}
	return localAgentChecksums(directory, []string{"linux-amd64", "linux-arm64", "linux-armv7"})
}
