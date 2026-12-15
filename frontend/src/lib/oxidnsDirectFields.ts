import { appendConfigEntry, type ConfigValueNode } from './oxidnsConfigEditor'
import type { InjectionKey } from 'vue'
import { oxidnsGlobalSchema, oxidnsPluginCatalog, type OxidnsSchema } from './oxidnsSchema'
import { pluginFormArgs, visibleField } from './oxidnsVisibility'

type Part = string | number
export interface DirectField {
  id: string
  path: Part[]
  key: string
  label: string
  schema: OxidnsSchema
  node?: ConfigValueNode
  group: string
  upstream?: { address: string; index: number }
  parentId?: string
  sensitive: boolean
  removable: boolean
}
export interface DirectInstance {
  id: string
  label: string
  code: string
  type: string
  fields: DirectField[]
}
// The recursive editor and global search share the same paths, draft and undo rules.
export const directEditorKey: InjectionKey<{
  fields: (parentId: string) => DirectField[]
  change: (field: DirectField, value: string | undefined) => void
}> = Symbol('oxidnsDirectEditor')
export const standardFeatures = [
  {tag: 'lazy_cache', type: 'cache', label: '主缓存'},
  {tag: 'local_probe_cache', type: 'cache', label: '国内探测缓存'},
  {tag: 'query_recorder', type: 'query_recorder', label: '查询记录'},
  {tag: 'ip_selector', type: 'ip_selector', label: 'IP 优选'},
  {tag: 'ros_address_list', type: 'ros_address_list', label: 'RouterOS 地址列表'},
  {tag: 'ros_route', type: 'ros_route', label: 'RouterOS 主机路由'},
  {tag: 'dynamic_domains', type: 'dynamic_domain_set', label: '动态域名集'},
  {tag: 'learn_classified_domain', type: 'learn_domain', label: '域名学习'},
  {tag: 'adguard_rules', type: 'adguard_rule', label: 'AdGuard 规则'},
  {tag: 'rules_download', type: 'download', label: '规则自动更新'},
  {tag: 'custom_hosts', type: 'hosts', label: '自定义 Hosts'},
  {tag: 'forward_fallback', type: 'forward', label: '代理 DNS 备用上游'},
]
const forwardNames = new Map([['forward_local', '直连 DNS'], ['forward_remote', '代理 DNS'], ['forward_fallback', '备用 DNS']])
const child = (parent: ConfigValueNode | undefined, key: string) => parent?.entries.find(entry => entry.key === key)?.value
const own = (schema: OxidnsSchema, key: string) => schema.properties && Object.prototype.hasOwnProperty.call(schema.properties, key)
  ? schema.properties[key] : schema.additionalProperties
const scalar = (node: ConfigValueNode, key: string) => child(node, key)?.scalar || ''

// Absent objects are paths, not draft nodes. Only existing list entries can be edited here.
export function directInstances(root: ConfigValueNode, created?: ReadonlySet<string>): DirectInstance[] {
  const result: DirectInstance[] = []
  function collect(instance: DirectInstance, node: ConfigValueNode | undefined, schema: OxidnsSchema,
    path: Part[], groups: string[], name: string, upstream?: DirectField['upstream'], parentId?: string) {
    if (node && node.type !== schema.type) return // null, placeholders and custom types use the generic value controls
    if (schema.type === 'array') {
      const items = schema.items
      if (items) node?.items.forEach((item, index) => {
        const entry = name + ' ' + (index + 1)
        collect(instance, item, items, [...path, index], [...groups, entry], entry,
          instance.type === 'forward' && path[path.length - 1] === 'upstreams' ? { address: scalar(item, 'addr'), index } : upstream)
      })
      return
    }
    if (schema.type === 'object') {
      const keys = new Set([...Object.keys(schema.properties ?? {}), ...(node?.entries.map(entry => entry.key) ?? [])])
      for (const key of keys) {
        const field = own(schema, key)
        if (!field || !visibleField(schema, key)) continue
        const title = field.label || key
        collect(instance, child(node, key), field, [...path, key],
          field.type === 'object' ? [...groups, schema.additionalProperties ? key : title] : groups,
          title, upstream, schema.properties && Object.prototype.hasOwnProperty.call(schema.properties, key) ? node?.id : undefined)
      }
      return
    }
    if (schema.type === 'null') return
    const key = String(path[path.length - 1])
    instance.fields.push({
      id: JSON.stringify(path), path, key, label: name, schema, node,
      group: groups.join(' / '), upstream,
      parentId,
      sensitive: /(?:^|_)(?:password|passwd|secret|token|api_key|authorization|socks5)$/i.test(key),
      removable: typeof path[path.length - 1] === 'string' && (!schema.required || !!(node && created?.has(node.id))),
    })
  }
  for (const [key, schema] of Object.entries(oxidnsGlobalSchema.properties ?? {})) {
    const node = child(root, key)
    const instance: DirectInstance = { id: key, code: key,
      label: schema.label || key, type: '', fields: [] }
    collect(instance, node, schema, [key], [], instance.label)
    result.push(instance)
  }
  child(root, 'plugins')?.items.forEach((plugin, index) => {
    const type = scalar(plugin, 'type')
    const code = scalar(plugin, 'tag') || '插件 ' + (index + 1)
    const definition = oxidnsPluginCatalog.find(item => item.type === type)
    const schema = pluginFormArgs(plugin, definition)
    const standard = standardFeatures.find(feature => feature.tag === code && feature.type === type)
    const label = standard?.label || (type === 'forward' && forwardNames.get(code))
      || (definition?.label && definition.label !== code ? definition.label + ' · ' + code : code)
    const instance: DirectInstance = { id: plugin.id, type, code, label, fields: [] }
    if (schema && plugin.type === 'object') collect(instance, child(plugin, 'args'), schema,
      ['plugins', index, 'args'], [], schema.label || '参数')
    result.push(instance)
  })
  return result
}

export function matchesDirectField(instance: DirectInstance, field: DirectField, query: string) {
  const normalize = (text: string) => text.toLowerCase().replace(/[\s.[\]]/g, '')
  const path = field.path.join('.')
  const metadata = [instance.label, instance.code, instance.type, field.group, field.label, field.key, path,
    instance.code + '.' + field.key].map(normalize)
  return query.trim().split(/\s+/).every(token => metadata.some(item => item.includes(normalize(token))))
}

// Keep the provenance on node IDs for this editor session only. An empty object already
// present in the user's YAML may activate a feature and must not be pruned.
export function writeDirectField(root: ConfigValueNode, field: DirectField, value: string | undefined, created: Set<string>) {
  if (value === field.node?.scalar || (value === undefined && !field.removable)) return false
  let current = root
  const parents: { node: ConfigValueNode; key: string }[] = []
  for (const part of field.path.slice(0, -1)) {
    if (typeof part === 'number') {
      if (current.type !== 'array' || !current.items[part]) return false
      current = current.items[part]
    } else {
      if (current.type !== 'object') return false
      parents.push({ node: current, key: part })
      if (!child(current, part)) {
        if (value === undefined) return false
        created.add(appendConfigEntry(current, part, {}).value.id)
      }
      current = child(current, part)!
    }
  }
  const key = field.path[field.path.length - 1]
  const leaf = typeof key === 'number' ? current.items[key] : child(current, key)
  if (leaf !== field.node) return false
  if (value === undefined) {
    if (!leaf) return false
    created.delete(leaf.id)
    current.entries = current.entries.filter(entry => entry.value !== leaf)
    for (const parent of parents.reverse()) {
      if (current.type !== 'object' || current.entries.length || !created.delete(current.id)) break
      parent.node.entries = parent.node.entries.filter(entry => entry.key !== parent.key)
      current = parent.node
    }
  } else if (leaf) {
    leaf.scalar = value
  } else if (typeof key === 'string' && current.type === 'object') {
    const entry = appendConfigEntry(current, key)
    created.add(entry.value.id)
    entry.value.type = field.schema.type
    entry.value.scalar = value
  } else return false
  return true
}
