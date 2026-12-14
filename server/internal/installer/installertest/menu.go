package installertest

import "strings"

// menuBaseline restores the recorded interactive CLI for the old release oracle.
func menuBaseline(text string) string {
	text = strings.ReplaceAll(text, `[ "$choice" != 1 ] || cf_ui `, `cf_ui `)
	if !strings.Contains(text, "OxiDNS 高可用：自动准备环境并安装") {
		text = strings.ReplaceAll(text, `choice=1
for cf_argument do
    case "$cf_argument" in
        --verbose|-v) ;;
        --uninstall) choice=2 ;;
        --cancel) choice=3 ;;
        *) cf_error "未知参数：$cf_argument"; exit 2 ;;
    esac
done`, `for cf_argument do
    case "$cf_argument" in --verbose|-v) ;; *) cf_error "未知参数：$cf_argument"; exit 2 ;; esac
done`)
	}
	for _, action := range []string{"安装或升级 Go Agent（包含事务发布与失败回滚）", "安装 Mihomo 核心及 Agent", "安装 OxiDNS 核心及 Agent"} {
		text = strings.ReplaceAll(text, `cf_ui "`+action+`"`, strings.ReplaceAll(`cf_ui "1) {action}"
cf_ui "2) 卸载 Agent"
cf_ui "3) 取消"
cf_prompt '请输入选项 [1-3]: '
read -r choice < /dev/tty`, "{action}", action))
	}
	old := `if [ "${_CF_NESTED:-0}" -eq 0 ]; then
    cf_ui "1) {installation_action}"
    cf_ui "2) 卸载两个 Agent（保留两个核心、核心配置及发布记录）"
    cf_ui "3) 取消"
    cf_prompt '请输入选项 [1-3]: '
fi
read -r choice < /dev/tty`
	if strings.Contains(text, `cp "$GATEWAY_STAGE/configflow-agent"`) {
		old = strings.ReplaceAll(old, "read -r choice < /dev/tty", "choice=1 # Gateway setup already selected install in the web wizard")
	}
	for _, action := range []string{"安装或升级两个独立 Agent", "安装 Mihomo 与 OxiDNS 以及对应 Agent"} {
		text = strings.ReplaceAll(text, `cf_ui "`+action+`"`, strings.ReplaceAll(old, "{installation_action}", action))
	}
	return text
}
