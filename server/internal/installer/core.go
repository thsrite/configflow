package installer

import (
	"errors"
	"path"
	"strings"
)

// Port of backend/agents/core_install_script.py: the standalone,
// fixed-layout Mihomo + OxiDNS core installer.

// GenerateCoreInstallScript is generate_core_install_script(installer_forwarding):
// the core-only installer; no Agent identity or access token is used.
// installerForwarding is for the core phase of an installer that enables and
// persists IPv4 forwarding itself.
func GenerateCoreInstallScript(installerForwarding bool) (string, error) {
	return PanelCoreInstallScript(installerForwarding, "")
}

// PanelCoreInstallScript renders the core installer with the panel release endpoint.
func PanelCoreInstallScript(installerForwarding bool, panel string) (string, error) {
	values := map[string]string{"panel_core_download": ""}
	if panel != "" {
		values["panel_core_download"] = `    if download_release ` + shlexQuote(strings.TrimRight(panel, "/")+"/api/agents/core-download/") + `"${1##*/}" "$2"; then return 0; fi
`
	}

	for _, release := range CoreReleases {
		values[release.Service+"_version"] = release.Version
		base, _, _ := strings.Cut(release.Assets["linux-arm64"].URL, "/releases/download/")
		values[release.Service+"_release_base"] = base + "/releases/download"
		for _, arch := range []string{"amd64", "arm64", "armv7"} {
			key := "linux-" + arch
			if release.Service == "mihomo" && arch == "amd64" {
				key += "-v1"
			}
			asset := release.Assets[key]
			prefix := release.Service + "_" + arch
			values[prefix+"_asset"] = path.Base(asset.URL)
			values[prefix+"_sha"] = asset.SHA256
		}
	}
	text := substitute(installCoresTemplate, values)
	if installerForwarding {
		if strings.Count(text, coreForwardingBlock) != 1 {
			return "", errors.New("install-cores.sh forwarding block changed; review the installer-managed text")
		}
		text = replaceOnce(text, coreForwardingBlock, installerForwardingBlock)
	}
	return WithInstallOutput(text), nil
}
