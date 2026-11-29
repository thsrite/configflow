import { parse, stringify } from 'yaml'

const core = { version: '1.2', schema: 'core', maxAliasCount: -1 } as const

export function loadYaml(text: string): unknown {
  return parse(text, { ...core, merge: true })
}

export function loadOxidnsYaml(text: string): unknown {
  return parse(text, core)
}

export function dumpYaml(value: unknown): string {
  return stringify(value, {
    indent: 2,
    lineWidth: 0,
    aliasDuplicateObjects: false,
    // Go 会把裸写的 -0o17 等字符串解析成数字。
    defaultStringType: 'QUOTE_DOUBLE',
    defaultKeyType: 'PLAIN',
  })
}
