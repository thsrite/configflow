// Originally generated from the archived Python installer. Maintain release pins here.

package installer

const (
	coreForwardingBlock               = "    forwarding=$(cat /proc/sys/net/ipv4/ip_forward 2>/dev/null || true)\n    if [ \"$forwarding\" = 1 ]; then\n        printf '%s\\n' 'IPv4 转发：当前为 1；重启后的持久化状态尚未验证。'\n        cf_note forwarding 'IPv4 转发：当前已开启；重启后是否保持尚未确认。'\n    else\n        if [ \"$forwarding\" = 0 ]; then forwarding_status='当前为 0'; else forwarding_status='状态无法读取'; fi\n        printf '%s\\n' \"IPv4 转发：${forwarding_status}。这不影响本机 TUN 的选择；仅当此 Linux/LXC 承担旁路网关或路由转发时需要开启。\" \\\n            '旁路网关修复：在该 Linux/LXC 内执行 sysctl -w net.ipv4.ip_forward=1，并把 net.ipv4.ip_forward=1 写入 /etc/sysctl.d/99-configflow-forward.conf；检查其他 sysctl 文件是否将其改回 0，重启后用 sysctl net.ipv4.ip_forward 验证。PVE 仅做二层网桥时不因此需要开启宿主机转发。'\n        cf_note forwarding \"IPv4 转发：${forwarding_status}，持久化未验证；作为旁路网关时需开启，修复步骤见详细日志。\"\n    fi\n"
	installerForwardingBlock          = "    forwarding=$(cat /proc/sys/net/ipv4/ip_forward 2>/dev/null || true)\n    case \"$forwarding\" in\n        1) printf '%s\\n' 'IPv4 转发：当前为 1，安装器将在 Agent 步骤持久化（/etc/sysctl.d/99-configflow-aio-forward.conf）。' ;;\n        0) printf '%s\\n' 'IPv4 转发：当前为 0，安装器将在 Agent 步骤开启并持久化（/etc/sysctl.d/99-configflow-aio-forward.conf）。' ;;\n        *) printf '%s\\n' 'IPv4 转发：状态无法读取，安装器将在 Agent 步骤再次检查并开启。' ;;\n    esac\n"
	AgentCoreInstallInterface         = "# ConfigFlow Agent + core installer interface: 1"
	DNSHAPreparationInterface         = "# ConfigFlow DNS HA preparation interface: 1"
	agentInitDetection                = "if [ -d /run/systemd/system ] && command -v systemctl >/dev/null 2>&1; then\n    INIT_SYSTEM=\"systemd\"\nelif command -v rc-service >/dev/null 2>&1 && command -v rc-update >/dev/null 2>&1; then\n    INIT_SYSTEM=\"openrc\"\nelif command -v systemctl >/dev/null 2>&1; then\n    INIT_SYSTEM=\"systemd\"\nelse\n    echo \"需要 systemd 或 OpenRC；自定义运行环境请显式配置停止、启动、状态命令。\"\n    exit 1\nfi"
	coreInitDetection                 = "if [ -d /run/systemd/system ] && command -v systemctl >/dev/null 2>&1; then\n    INIT_SYSTEM=\"systemd\"\nelif [ -x /sbin/openrc-run ] && command -v rc-service >/dev/null 2>&1 && command -v rc-update >/dev/null 2>&1; then\n    INIT_SYSTEM=\"openrc\"\nelse\n    echo \"需要正在使用的 systemd 或 OpenRC；容器请先配置 init 服务管理器。\" >&2\n    exit 1\nfi"
	aioForwardingHead                 = "# Included only in the ordinary Shell cohost installer, never the gateway wizard.\n"
	aioForwardingRoot                 = "$AGENT_ROOT/mihomo/"
	AIOForwardingHookComment          = "# The installer commits this file only after both Agents start successfully.\n"
	StandaloneForwardingHookComment   = "# The installer commits this file only after the Agent starts successfully.\n"
	StandaloneForwardingHook          = "/opt/configflow-agent/enable-ipv4-forwarding.sh"
	StandaloneForwardingUnsupported   = "仅使用 systemd 或 OpenRC 的 Mihomo 单独安装可开启并持久化 IPv4 转发"
	InstallerForwardingEnvironment    = "CONFIGFLOW_INSTALLER_FORWARDING=persist\nexport CONFIGFLOW_INSTALLER_FORWARDING\n"
	InstallerForwardingEnvironmentEnd = "unset CONFIGFLOW_INSTALLER_FORWARDING\n"
	standaloneGatewayRecordRefusal    = "if [ -e \"$AGENT_DIR/linux-gateway.json\" ] || [ -L \"$AGENT_DIR/linux-gateway.json\" ]; then\n    fail \"检测到 Linux 网关记录，单独安装不会接管网关管理的 IPv4 转发；本次未改动 Agent。请在面板勾选「不开启 IPv4 转发」后重新生成安装命令；如这台设备是路由器的代理网关，可在面板 Agent 页这台设备的卡片上开启并持久化 IPv4 转发。\"\nfi\n"
	standaloneForwardingPrepare       = "cf_step \"检查 IPv4 转发持久化\"\nSTAGE_DIR=$(mktemp -d \"$AGENT_DIR/.ipv4-forward.XXXXXX\")\nprepare_ipv4_forwarding\ncf_step_done \"IPv4 转发持久化检查通过\"\n"
	standaloneForwardingCleanup       = "    if [ \"$IPV4_FORWARDING_READY\" = 1 ]; then\n        cleanup_ipv4_forwarding \"$agent_status\"\n        if [ -n \"$STAGE_DIR\" ]; then rm -rf \"$STAGE_DIR\" || true; fi\n    fi\n"
	StaleScript                       = "#!/bin/sh\nprintf '%s\\n' 'ConfigFlow 已更新，这条安装命令是更新前生成的，对应旧版安装脚本。' '请回到面板重新生成安装命令后再执行；本次没有做任何改动。' >&2\nexit 1\n"
)

// SelectiveText is SELECTIVE_TEXT.
var SelectiveText = []textItem{
	{"header_note", "No forwarding or TUN interception here."},
	{"agent_min_patch", "25"},
	{"agent_min_version", "1.8.25-go"},
	{"journal_precheck", ""},
	{"failure_note", "尚未应用网关转发，请不要修改客户端网关。"},
	{"forwarding_comment", "# Forwarding belongs to the explicit gateway apply, which saves and restores it;\n# the environment check must not tell the user to persist it by hand."},
	{"forwarding_owner_env", "CONFIGFLOW_FORWARDING_OWNER=gateway "},
	{"next_steps", "请回到 ConfigFlow 安装向导，继续发布 Mihomo、发布 OxiDNS，再检查并应用网关转发。"},
	{"gateway_note", "安装脚本未写入 TUN/转发配置，原有配置已保留；完成网页验证前不要修改客户端网关/DNS。"},
}

// FullTunText is FULL_TUN_TEXT.
var FullTunText = []textItem{
	{"header_note", "Full-TUN router split: forwarding is persisted and TUN prepared by the AIO step."},
	{"agent_min_patch", "40"},
	{"agent_min_version", "1.8.40-go"},
	{"journal_precheck", "\nif [ -e /opt/configflow-agent/mihomo/linux-gateway.json ] || [ -L /opt/configflow-agent/mihomo/linux-gateway.json ]; then fail '这台 Linux 仍在使用旧版主路由分流（Linux 网关接管），已停止安装。如需改用完整 TUN，请先在 ConfigFlow 配置生成页的 Linux 网关中撤销接管。'; fi"},
	{"failure_note", "完成网页检查前不要修改主路由。"},
	{"forwarding_comment", "# The AIO step persists IPv4 forwarding and prepares TUN for the full-TUN router split."},
	{"forwarding_owner_env", ""},
	{"next_steps", "请回到 ConfigFlow 安装向导，继续发布 Mihomo、发布 OxiDNS，再检查转发与 TUN。"},
	{"gateway_note", "IPv4 转发已开启并持久化，TUN 已准备；发布 Mihomo 配置后才开始接管。完成网页检查前不要修改主路由。"},
}

// CoreReleases is CORE_RELEASES (services in order).
var CoreReleases = []CoreRelease{
	{Service: "mihomo", Version: "v1.19.32", Assets: map[string]ReleaseAsset{
		"linux-amd64":    {URL: "https://github.com/MetaCubeX/mihomo/releases/download/v1.19.32/mihomo-linux-amd64-compatible-v1.19.32.gz", SHA256: "ba3ce607747a07f948fc35780e108a4a7c7f552a38b9bd4d115f313ebcb89c20"},
		"linux-arm64":    {URL: "https://github.com/MetaCubeX/mihomo/releases/download/v1.19.32/mihomo-linux-arm64-v1.19.32.gz", SHA256: "9dd862e28b46ff7d775f169cceebc28deccaa0a9e804237d421cd2571e0caba0"},
		"linux-amd64-v1": {URL: "https://github.com/MetaCubeX/mihomo/releases/download/v1.19.32/mihomo-linux-amd64-v1-v1.19.32.gz", SHA256: "306f81e723e60ce6b828899a6fe83e1d00e9ecefb2dc8d4d849312a5bc00efdc"},
		"linux-armv7":    {URL: "https://github.com/MetaCubeX/mihomo/releases/download/v1.19.32/mihomo-linux-armv7-v1.19.32.gz", SHA256: "f622cbe903ba1a11d30e9071d1c5373929c675b854856ff3e7f977255a25bb66"},
	}},
	{Service: "oxidns", Version: "v1.7.1", Assets: map[string]ReleaseAsset{
		"linux-amd64": {URL: "https://github.com/svenshi/oxidns/releases/download/v1.7.1/oxidns-x86_64-unknown-linux-musl.tar.gz", SHA256: "6c82984e477d70d0c9259a6c7997496e248c78a384b2b7585908bba7f4af854c"},
		"linux-arm64": {URL: "https://github.com/svenshi/oxidns/releases/download/v1.7.1/oxidns-aarch64-unknown-linux-musl.tar.gz", SHA256: "2e58721f840c3a4f1b92ed953857f14a65d2e825f8072917c262f7e34e2f21bd"},
		"linux-armv7": {URL: "https://github.com/svenshi/oxidns/releases/download/v1.7.1/oxidns-armv7-unknown-linux-musleabihf.tar.gz", SHA256: "ea9c078d5eb2bbddf0b545e5959c687bb5b5a4e6e7b8ba326deb4386fd4e54bd"},
	}},
}
