import type { ConfigValueNode } from './oxidnsConfigEditor'
import type { OxidnsPluginDefinition, OxidnsSchema } from './oxidnsSchema'

// Only the complete form's per-instance schema carries this metadata.
// Keep the catalog, YAML tree, validation and completions independent of visibility.
interface FormSchema extends OxidnsSchema {
  hiddenKeys?: string[]
}

export function visibleField(schema: FormSchema | undefined, key: string) {
  return !schema?.hiddenKeys?.includes(key)
}

export function pluginFormArgs(plugin: ConfigValueNode, definition?: OxidnsPluginDefinition): FormSchema | undefined {
  if (!definition) return
  const schema = definition.args
  const args = plugin.entries.find(entry => entry.key === 'args')?.value
  const hiddenKeys: string[] = []
  function matches(key: string, expected: boolean | string) {
    const node = args?.entries.find(entry => entry.key === key)?.value
    if (!node) return schema.properties?.[key]?.default === expected
    return node.type === typeof expected && node.scalar === String(expected)
  }

  switch (definition.type) {
    case 'load_balance': {
      const executors = schema.properties?.executors
      if (!executors?.items || matches('strategy', 'weighted_random')) return schema
      const items: FormSchema = { ...executors.items, hiddenKeys: ['weight'] }
      return { ...schema, properties: { ...schema.properties, executors: { ...executors, items } } }
    }
    case 'learn_domain':
      if (!matches('phase', 'after')) hiddenKeys.push('success_only', 'answer_required')
      if (!matches('async', false)) hiddenKeys.push('timeout')
      break
    case 'http_request':
      if (!matches('async', true)) hiddenKeys.push('queue_size')
      break
    case 'ros_address_list':
    case 'ros_route':
      if (!matches('async', false)) hiddenKeys.push('wait_timeout')
      break
    case 'upgrade':
      if (!matches('asset', 'auto')) hiddenKeys.push('bundle')
      if (!matches('skip_webui', false)) hiddenKeys.push('webui_dir')
      break
  }
  return hiddenKeys.length ? { ...schema, hiddenKeys } : schema
}
