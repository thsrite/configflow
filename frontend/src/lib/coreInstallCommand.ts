const shellQuote = (value: string) => `'${value.replace(/'/g, `'"'"'`)}'`
export type CoreInstallTarget = 'both' | 'mihomo' | 'oxidns'
export const CORE_INSTALL_INTERFACE = '# ConfigFlow core installer interface: 1'
export const AGENT_CORE_INSTALL_INTERFACE = '# ConfigFlow Agent + core installer interface: 1'
export const DNS_HA_PREPARE_INTERFACE = '# ConfigFlow DNS HA preparation interface: 1'

/** The short URL identifies the exact server-generated script, including its install options. */
export function buildInstallCommand(url: string): string {
  return `(f=$(mktemp) || exit 1; trap 'rm -f "$f"' EXIT; url=${shellQuote(url)}; if command -v curl >/dev/null 2>&1; then curl -fsSL "$url" -o "$f"; else wget -O "$f" "$url"; fi || { rc=$?; echo '如提示 404：安装链接不存在或已过期，请在面板重新生成。' >&2; exit "$rc"; }; sh "$f")`
}
