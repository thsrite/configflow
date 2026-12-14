import { isMap, isScalar, isSeq, parseDocument } from 'yaml'
import { oxidnsGlobalSchema, oxidnsPluginCatalog, type OxidnsSchema } from './oxidnsSchema'

interface Choice { text: string; label?: string }
export interface YamlCompletion { from: number; to: number; choices: Choice[] }

const globalSchema: OxidnsSchema = {
  ...oxidnsGlobalSchema,
  properties: { ...oxidnsGlobalSchema.properties, plugins: { type: 'array', label: '插件', help: '' } },
}

function pluginSchema(type: unknown): OxidnsSchema {
  const plugin = oxidnsPluginCatalog.find(item => item.type === type)
  return {
    type: 'object', help: '', properties: {
      tag: { type: 'string', label: '插件标签', help: '' },
      type: { type: 'string', label: '插件类型', help: '', enum: oxidnsPluginCatalog.map(item => item.type) },
      args: plugin?.args ?? { type: 'object', label: '插件参数', help: '' },
    },
  }
}

// Insert a temporary scalar at the cursor. Walking the YAML nodes (never
// expanding aliases) handles both indentation and inline maps, even when
// the plugin type appears after its args.
export function oxidnsCompletions(source: string, cursor: number): YamlCompletion | undefined {
  if (source.length > 512 * 1024 || cursor < 0 || cursor > source.length) return
  const left = source.slice(source.lastIndexOf('\n', cursor - 1) + 1, cursor)
  const prefix = /[a-zA-Z0-9_]*$/.exec(left)![0]
  const before = left.slice(0, left.length - prefix.length)
  const key = /(?:^|[,{])\s*(?:-\s+)?$/.test(before)
  if (!key && !/:\s+$/.test(before)) return
  const from = cursor - prefix.length
  const to = cursor + /^[a-zA-Z0-9_]*/.exec(source.slice(cursor))![0].length
  const colon = key && !/^[ \t]*:/.test(source.slice(to))
  const marker = '__cf_oxi_completion__'
  const marked = source.slice(0, from) + marker + (colon ? ': ' : '') + source.slice(to)
  const hit = (node: unknown) => isScalar(node) && node.range?.[0] === from && node.value === marker
  const matches = (text: string) => text.toLowerCase().startsWith(prefix.toLowerCase())
  function find(node: unknown, schema: OxidnsSchema | undefined, depth: number, plugins = false): Choice[] | undefined {
    if (!schema || depth > 24) return
    if (isSeq(node)) {
      for (const item of node.items) {
        const child = plugins && isMap(item) ? pluginSchema(item.get('type')) : schema.items
        const found = find(item, child, depth + 1)
        if (found) return found
      }
    } else if (isMap(node)) {
      for (const pair of node.items) {
        if (key && hit(pair.key)) {
          return Object.entries(schema.properties ?? {})
            .filter(([name]) => matches(name) && !node.has(name))
            .map(([name, field]) => ({ text: name + (colon ? ': ' : ''), label: field.label }))
        }
        if (!isScalar(pair.key) || typeof pair.key.value !== 'string') continue
        const name = pair.key.value
        const child = schema.properties && Object.prototype.hasOwnProperty.call(schema.properties, name)
          ? schema.properties[name] : schema.additionalProperties
        if (!key && hit(pair.value)) {
          const values = child?.enum ?? (child?.type === 'boolean' ? ['true', 'false'] : [])
          return values.map(String).filter(matches).map(text => ({
            text, label: name === 'type' ? oxidnsPluginCatalog.find(item => item.type === text)?.label : child?.label,
          }))
        }
        const found = find(pair.value, child, depth + 1, depth === 0 && name === 'plugins')
        if (found) return found
      }
    }
  }
  try {
    const doc = parseDocument(marked, { logLevel: 'silent' })
    const choices = find(doc.contents, globalSchema, 0)
    if (choices?.length) return { from, to, choices }
  } catch {
    // The editor reports syntax errors separately. Never replace invalid input.
  }
}
