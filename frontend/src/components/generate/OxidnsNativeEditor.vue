<template>
  <section aria-label="OxiDNS 配置" class="flex min-h-0 min-w-0 flex-1 flex-col gap-3" :class="mobileNavigation && 'max-sm:gap-0'">
    <div class="flex shrink-0 flex-wrap items-center justify-between gap-2" :class="mobileNavigation && (mode === 'full' && structure ? 'max-sm:px-2' : 'max-sm:hidden')">
      <div class="flex items-center gap-1">
        <Button v-if="mode === 'full' && structure" type="button" size="sm" variant="outline" @click="structure = false">返回表单</Button>
        <Button v-if="mode === 'full' && structure" variant="outline" class="min-h-11 md:hidden" aria-label="目录" :aria-expanded="directoryOpen" @click="directoryOpen = !directoryOpen"><PanelLeft class="size-4" /><span>{{ directoryOpen ? '返回编辑' : '目录' }}</span></Button>
        <slot name="navigation"><h3 class="text-sm font-semibold max-sm:sr-only">配置编辑</h3></slot>
        <FieldHelp label="完整配置" :text="optionHelp('需要编辑常用设置之外的参数，或直接编写 YAML。', '三种入口编辑同一配置，统一保存；切换不丢草稿。仅主动修改的参数会写入，未知字段和值类型保留；表单修改会重新整理注释和排版。')" />
      </div>
      <OxidnsEditorModeToggle :class="mobileNavigation && 'max-sm:hidden'" :model-value="mode" :disabled="disabled || syncing" :options="[{ value: 'common', label: '常用设置', disabled: Boolean(slots.common) && (formDraftError || syncError) }, { value: 'full', label: '完整参数' }, { value: 'yaml', label: 'YAML', disabled: mode !== 'yaml' && (formDraftError || syncError) }]" label="配置编辑方式" @update:model-value="switchMode" />
    </div>
    <OxidnsYamlEditor v-if="mode === 'yaml'" :model-value="draft" :disabled="disabled" :invalid="Boolean(error)" @update:model-value="editYaml" />
    <div v-show="mode === 'common'" class="flex min-h-0 min-w-0 flex-1 flex-col">
      <slot name="common"><OxidnsCommonEditor v-if="mode === 'common'" v-model:section-id="commonSection" :global-node="globalTree" :plugin-nodes="plugins?.value.items ?? []" :disabled="disabled" :non-list-plugins="nonListPlugins" @change="$event ? commitGlobals() : commit()" @navigate="selectScope" @add-global="addGlobalFeature" @add-plugin="addPlugin" @add-args="addPluginArgs" /></slot>
    </div>
    <KeepAlive>
      <OxidnsDirectFields v-if="mode === 'full' && !structure" :root="tree" :created="createdNodes" :disabled="disabled" @change="changeDirect" @structure="selectScope" />
    </KeepAlive>
    <div v-if="mode === 'full' && structure" class="grid min-h-0 min-w-0 flex-1 overflow-hidden rounded-lg border border-border max-sm:rounded-none max-sm:border-x-0 md:grid-cols-[256px_minmax(0,1fr)]">
      <aside class="min-h-0 min-w-0 flex-col border-border bg-muted/30 md:flex md:border-r" :class="directoryOpen ? 'flex' : 'hidden'">
        <OxidnsConfigNavigation configured-first :items="navigationItems" :selected-id="selectedId" :disabled="disabled" class="min-h-0 flex-1 overflow-y-auto p-2" @select="selectScope" />
        <div class="flex shrink-0 flex-wrap items-center gap-1 border-t border-border p-2">
          <OxidnsParameterPicker :fields="standardChoices" label="标准功能" button-text="添加 / 恢复功能" :disabled="disabled || nonListPlugins || !reconcile" @select="addStandardFeature" />
          <OxidnsParameterPicker :fields="pluginChoices" label="原生插件" button-text="添加自定义实例" :disabled="disabled || nonListPlugins" @select="addPlugin" />
          <FieldHelp label="添加原生插件" :text="pluginAdditionHelp" />
        </div>
      </aside>
      <div ref="formScroll" class="min-h-0 min-w-0 overflow-y-auto px-3 py-1 md:p-4" :class="directoryOpen && 'max-md:hidden'" aria-label="当前配置分组">
        <nav v-if="!selectedCategory" class="mb-3 flex min-w-0 flex-wrap items-center gap-x-1 text-xs text-muted-foreground" aria-label="当前配置路径">
          <template v-for="(crumb, index) in breadcrumbs" :key="crumb.id">
            <ChevronRight v-if="index" class="size-3 shrink-0" />
            <button type="button" class="min-h-9 max-w-full truncate rounded px-1 text-left hover:bg-accent hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-primary-accent max-md:min-h-11" :title="crumb.title" :disabled="disabled" :aria-current="index === breadcrumbs.length - 1 ? 'location' : undefined" @click="selectScope(crumb.id)">{{ crumb.title }}</button>
          </template>
        </nav>
        <div v-if="selectedCategory" class="mb-1">
          <div class="flex flex-wrap items-center gap-1">
            <h4 class="text-sm font-semibold">{{ selectedCategory.label }}</h4>
            <FieldHelp :label="selectedCategory.label" :text="selectedCategory.help" />
            <OxidnsParameterPicker v-if="categoryPluginChoices.length" :fields="categoryPluginChoices" :label="selectedCategory.label" button-text="添加自定义实例" :disabled="disabled || nonListPlugins" class="ml-auto" @select="addPlugin" />
          </div>
          <p v-if="nonListPlugins && categoryPluginChoices.length" class="text-xs text-warning-accent">plugins 当前不是列表，原值已保留；请在扩展配置中修正类型后添加插件。</p>
          <p v-if="!editorRows.length" class="py-2 text-xs text-muted-foreground">此分类尚未配置，选择下方功能即可添加。</p>
        </div>
        <div v-if="selectedScope || selectedCategory" class="min-w-0 space-y-2">
          <section v-for="item in editorRows" :key="item.id" :class="selectedCategory && 'rounded-lg border border-border'" :data-current-scope="item.id === selectedId || undefined">
            <div v-if="selectedCategory" class="flex items-center rounded-lg px-2" :class="item.id === selectedId && 'rounded-b-none bg-muted/60'">
              <button type="button" class="flex min-h-11 min-w-0 flex-1 items-center gap-2 rounded-md px-1 py-1 text-left hover:bg-accent focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-primary-accent disabled:opacity-50"
                :aria-label="`编辑 ${item.label}`" :aria-expanded="item.id === 'globals' || item.id === 'plugins' ? undefined : item.id === selectedId"
                :disabled="disabled" @click="toggleScope(item.id)">
                <ChevronRight class="size-3.5 shrink-0 text-muted-foreground" :class="item.id === selectedId && 'rotate-90'" />
                <span class="min-w-0 flex-1 break-all text-[13px] font-medium">{{ item.label }}</span>
                <code v-if="item.code" class="max-w-[48%] truncate text-[11px] text-muted-foreground" :title="item.code">{{ item.code }}</code>
              </button>
              <FieldHelp v-if="item.help" :label="item.label + '功能'" :text="item.help" />
            </div>
            <OxidnsSchemaValueEditor v-if="selectedScope && item.id === selectedId" :class="selectedCategory && 'px-2 pb-2 md:px-3 md:pb-3'" :key="selectedScope.id" :node="selectedScope.node" :schema="selectedScope.schema" :label="selectedScope.label" :scope-title="selectedScope.title" :layout="selectedScope.pluginRoot ? 'plugin' : 'default'" :focused="true" :type-locked="selectedId === 'globals'" :removable="Boolean(selectedScope.parentId && !selectedScope.pluginRoot)" :disabled="disabled" @change="selectedScope.global ? commitGlobals() : commit()" @navigate="selectScope" @remove="removeSelectedScope">
              <template #header>
                <div class="flex min-w-0 flex-1 flex-wrap items-center gap-1.5">
                  <h4 class="min-w-0 flex-1 basis-24 break-all text-sm font-semibold" :class="selectedCategory && 'sr-only'">{{ selectedScope.title }}</h4>
                  <span v-if="usesReverseLookupDefaults" class="text-[11px] font-normal text-muted-foreground">使用默认参数</span><FieldHelp v-if="usesReverseLookupDefaults" label="反向查询缓存默认参数" :text="optionHelp('反查缓存使用空参数 args: {}，仍是合法配置。', '默认容量 65535、TTL 7200 秒，不直接回答 PTR。需要时开启 handle_ptr；插件还需在执行链中引用才参与处理。')" />
                  <FieldHelp v-if="!selectedCategory" :label="`${selectedScope.title}分组`" :text="selectedScope.schema?.help || '扩展分组，所有原生字段和值类型均保留。'" />
                  <a :href="selectedScope.documentation" target="_blank" rel="noopener noreferrer" class="inline-flex min-h-9 min-w-11 shrink-0 items-center gap-1 text-xs text-primary-accent underline-offset-4 hover:underline max-md:min-h-11">文档<ExternalLink class="size-3" /></a>
                  <div v-if="selectedPluginIndex >= 0" class="ml-auto flex shrink-0 items-center gap-0.5">
                    <Button variant="ghost" size="icon" class="oxi-native-icon" :disabled="disabled || selectedPluginIndex === 0" :aria-label="`上移原生插件 ${selectedPluginIndex + 1}`" @click="movePlugin(selectedPluginIndex, -1)"><ArrowUp class="size-3.5" /></Button>
                    <Button variant="ghost" size="icon" class="oxi-native-icon" :disabled="disabled || selectedPluginIndex === (plugins?.value.items.length ?? 0) - 1" :aria-label="`下移原生插件 ${selectedPluginIndex + 1}`" @click="movePlugin(selectedPluginIndex, 1)"><ArrowDown class="size-3.5" /></Button>
                    <Button variant="ghost" size="icon" class="oxi-native-icon text-muted-foreground hover:text-destructive-accent" :disabled="disabled" :aria-label="`删除原生插件 ${selectedPluginIndex + 1}`" @click="removePlugin(selectedPluginIndex)"><Trash2 class="size-3.5" /></Button>
                  </div>
                  <p v-if="selectedPluginIndex >= 0 && !selectedManagedPlugin" class="basis-full text-xs text-muted-foreground">自定义实例需在监听入口或执行序列表单中配置引用，才会参与 DNS 处理。已有手工引用会保留。</p>
                </div>
              </template>
            </OxidnsSchemaValueEditor>
          </section>
          <details v-if="availableItems.length" :key="selectedCategory?.id" :open="!editorRows.length" class="group rounded-lg border border-border">
            <summary class="flex min-h-11 cursor-pointer list-none items-center gap-2 rounded-lg px-3 text-[13px] font-medium text-muted-foreground hover:bg-accent focus-visible:ring-2 focus-visible:ring-primary-accent focus-visible:outline-none">
              <ChevronRight class="size-3.5 group-open:rotate-90" />可添加 {{ availableItems.length }}
            </summary>
            <p v-if="categoryPluginChoices.length" class="px-3 pb-2 text-xs text-muted-foreground">标准功能自动补齐依赖和执行引用，自定义实例需在监听入口或执行序列表单中配置引用。</p>
            <div v-for="item in availableItems" :key="item.id" class="flex min-w-0 items-center gap-1 border-t border-border px-2">
              <button type="button" class="flex min-h-11 min-w-0 flex-1 items-center gap-2 rounded-md px-1 py-1 text-left hover:bg-accent focus-visible:ring-2 focus-visible:ring-primary-accent focus-visible:outline-none disabled:opacity-50" :aria-label="`添加 ${item.label}`" :disabled="disabled || item.disabled" @click="selectScope(item.id)">
                <Plus class="size-3.5 shrink-0 text-primary-accent" />
                <span class="min-w-0 flex-1 break-all text-xs font-medium">{{ item.label }}<code class="ml-2 text-[11px] font-normal text-muted-foreground">{{ item.code }}</code></span>
                <span class="shrink-0 text-[11px] text-muted-foreground">{{ item.id.startsWith('add:standard:') ? '添加 / 恢复' : item.id.startsWith('add:plugin:') ? '自定义实例' : '未配置' }}</span>
              </button>
              <FieldHelp v-if="item.help" :label="item.label + '功能'" :text="item.help" />
            </div>
          </details>
        </div>
        <div v-else class="space-y-3">
          <p v-if="nonListPlugins" class="text-xs text-warning-accent">plugins 不是列表，已保留在全局参数中；请修正类型后添加插件。</p>
          <p v-else-if="!plugins?.value.items.length" class="text-xs text-muted-foreground">尚无插件。选择类型添加，或切换 YAML 粘贴完整配置。</p>
          <button v-for="(plugin, index) in plugins?.value.items ?? []" :key="plugin.id" type="button" class="flex min-h-11 w-full min-w-0 items-center gap-3 rounded-md border border-border px-3 py-2 text-left hover:bg-accent focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-primary-accent disabled:opacity-50" :disabled="disabled" @click="selectScope(plugin.id)"><span class="num text-xs text-muted-foreground">{{ index + 1 }}</span><span class="min-w-0 flex-1"><span class="block truncate font-mono text-xs">{{ scalarField(plugin, 'tag') || `插件 ${index + 1}` }}</span><span class="block text-xs text-muted-foreground">{{ scalarField(plugin, 'type') || '未指定类型' }}</span></span><ChevronRight class="size-4 shrink-0" /></button>
          <div class="flex flex-wrap gap-2"><OxidnsParameterPicker :fields="standardChoices" label="总览标准功能" button-text="添加 / 恢复功能" :disabled="disabled || nonListPlugins || !reconcile" @select="addStandardFeature" /><OxidnsParameterPicker :fields="pluginChoices" label="插件总览" button-text="添加自定义实例" :disabled="disabled || nonListPlugins" @select="addPlugin" /></div>
        </div>
      </div>
    </div>
    <p v-if="syncing" role="status" class="shrink-0 text-sm text-muted-foreground">正在同步配置依赖…</p>
    <p v-else-if="linkedChange && !error" role="status" class="shrink-0 break-words text-sm text-muted-foreground">{{ linkedChange }}</p>
    <div v-if="error" class="flex shrink-0 flex-wrap items-center gap-2">
      <p role="alert" class="min-w-0 break-words text-sm text-destructive-accent">{{ error }}</p>
      <Button v-if="formDraftError && invalidScopeId && mode !== 'yaml'" variant="outline" size="sm" @click="selectScope(invalidScopeId)">返回未完成输入</Button>
      <template v-if="syncError">
        <Button v-for="(reference, index) in references" :key="index" variant="outline" size="sm" class="min-h-11" :disabled="disabled" @click="locateIssue(reference.path)">查看引用 {{ index + 1 }}</Button>
        <Button variant="outline" size="sm" class="min-h-11" :disabled="disabled" @click="commit">重试同步</Button>
        <Button variant="ghost" size="sm" class="min-h-11" :disabled="disabled" @click="discardNativeChanges">撤销未同步修改</Button>
      </template>
    </div>
  </section>
</template>

<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, ref, useSlots, watch } from 'vue'
import { ArrowDown, ArrowUp, ChevronRight, ExternalLink, PanelLeft, Plus, Trash2 } from '@lucide/vue'
import { Button } from '@/components/ui/button'
import OxidnsDirectFields from './OxidnsDirectFields.vue'
import { writeDirectField, type DirectField } from '@/lib/oxidnsDirectFields'
import OxidnsYamlEditor from './OxidnsYamlEditor.vue'
import FieldHelp from '@/components/common/FieldHelp.vue'
import { optionHelp } from '@/lib/optionCopy'
import OxidnsCommonEditor, { type OxidnsCommonSection } from './OxidnsCommonEditor.vue'
import OxidnsEditorModeToggle from './OxidnsEditorModeToggle.vue'
import OxidnsSchemaValueEditor from './OxidnsSchemaValueEditor.vue'
import OxidnsParameterPicker from './OxidnsParameterPicker.vue'
import OxidnsConfigNavigation, { type OxidnsNavigationItem } from './OxidnsConfigNavigation.vue'
import { oxidnsFeatureCategories, getOxidnsGlobalCategory, getOxidnsPluginCategory } from '@/lib/oxidnsFeatureNavigation'
import { appendConfigEntry, configNodeToValue, defaultConfigNode, parseConfigDocument, reconcileConfigNode, serializeConfigDocument, valueToConfigNode, type ConfigValueNode } from '@/lib/oxidnsConfigEditor'
import { pluginFormArgs, visibleField } from '@/lib/oxidnsVisibility'
import { oxidnsGlobalSchema, oxidnsPluginCatalog, type OxidnsSchema } from '@/lib/oxidnsSchema'
import { needsOxidnsReconciliation, type OxidnsNativeChangeResult, type OxidnsNativeReference } from '@/lib/oxidnsNativeChanges'

type EditorView = 'common' | 'full' | 'yaml'
const props = withDefaults(defineProps<{ modelValue: string; disabled?: boolean; mobileNavigation?: boolean; initialView?: EditorView; reconcile?: (before: string, after: string, renames?: Record<string, string>, standardAdd?: string[]) => Promise<OxidnsNativeChangeResult> }>(), { disabled: false, initialView: 'common' })
const emit = defineEmits<{ (event: 'update:modelValue', value: string): void; (event: 'error', message: string): void; (event: 'view', value: EditorView): void; (event: 'pending', value: boolean): void }>()
const slots = useSlots()
const tree = ref(valueToConfigNode({}))
const globalTree = ref(valueToConfigNode({}))
const draft = ref('')
const mode = ref<EditorView>(props.initialView)
const commonSection = ref<OxidnsCommonSection>('runtime')
const error = ref('')
const linkedChange = ref('')
const syncing = ref(false)
const syncError = ref(false)
const references = ref<OxidnsNativeReference[]>([])
let syncVersion = 0
function setSyncing(value: boolean) { syncing.value = value; emit('pending', value) }
const formDraftError = ref(false)
const invalidScopeId = ref('')
const selectedId = ref('category:runtime')
const directoryOpen = ref(false)
const structure = ref(false)
const createdNodes = new Set<string>()
function changeDirect(field: DirectField, value: string | undefined) {
  if (props.disabled || !writeDirectField(tree.value, field, value, createdNodes)) return
  syncGlobals()
  void commit()
}
const formScroll = ref<HTMLElement>()
let lastEmitted: string | undefined
const acceptedTags = ref(new Map<string, string>())
const pendingStandardAdds = new Map<string, string>()
const plugins = computed(() => tree.value.entries.find(entry => entry.key === 'plugins' && entry.value.type === 'array'))
const nonListPlugins = computed(() => tree.value.entries.some(entry => entry.key === 'plugins' && entry.value.type !== 'array'))
const scalarField = (node: ConfigValueNode, key: string) => node.entries.find(entry => entry.key === key)?.value.scalar ?? ''
function rememberTags() { acceptedTags.value = new Map((plugins.value?.value.items ?? []).map(node => [node.id, scalarField(node, 'tag')])) }
function renamedTags() {
  return Object.fromEntries((plugins.value?.value.items ?? []).flatMap(node => {
    const previous = acceptedTags.value.get(node.id)
    const current = scalarField(node, 'tag')
    return previous && current && previous !== current ? [[previous, current]] : []
  }))
}
const pluginDefinition = (node: ConfigValueNode) => oxidnsPluginCatalog.find(plugin => plugin.type === scalarField(node, 'type'))
const standardFeatures = [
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
const managedPluginTags = new Set([...standardFeatures.map(feature => feature.tag),
  'forward_local', 'forward_remote', 'fallback', 'fallback_dns', 'adguard_block', 'adguard_reject',
  'server_udp', 'server_tcp', 'rules_reload', 'rules_refresh', 'rules_cron', 'china_dns', 'direct_ip',
  'default_direct_ip', 'sequence_main', 'remote_dns', 'local_probe', 'proxy_dns_seq', 'ip_requery_proxy',
])
const pluginAdditionHelp = optionHelp('日常新增优先用标准功能；需要独立参数时添加自定义实例。', '标准功能恢复保留参数并补齐依赖，无法联动会说明；备用 DNS 地址不恢复，需重新填写。自定义实例只创建插件，还需手动配置执行引用。')
const standardChoices = computed(() => standardFeatures.filter(feature => ![...acceptedTags.value.values()].includes(feature.tag) && !(plugins.value?.value.items ?? []).some(node => scalarField(node, 'tag') === feature.tag)).map(feature => ({key: feature.tag, schema: {type: 'string' as const, label: feature.label, help: feature.tag === 'forward_fallback' ? '填写有效备用地址后启用回退；不会恢复已删除的地址，直连 DNS 不变。' : `添加或恢复${feature.label}，自动补齐标准依赖和执行引用；保留的参数会恢复到表单。`}})))
const pluginChoices = [...oxidnsPluginCatalog.map(plugin => ({ key: plugin.type, schema: { type: 'string' as const, label: plugin.label, hint: plugin.hint, help: plugin.help } })), { key: '__custom__', schema: { type: 'string' as const, label: '自定义类型', help: '用于更新版本或第三方插件，添加后手动填写类型及参数。' } }]
function pluginSchema(node: ConfigValueNode): OxidnsSchema {
  return { type: 'object', help: pluginDefinition(node)?.help || '自定义插件类型。全部原生字段都会保留，请按对应文档设置参数。', properties: {
    tag: { type: 'string', label: '唯一标识', help: '其他插件通过 $tag 引用此插件。标识不得与其他插件重复。' },
    type: { type: 'string', label: '插件类型', help: '选择官方插件类型，或更改值类型后填写自定义类型。更改插件类型会保留已有参数，请按新插件文档调整。', enum: oxidnsPluginCatalog.map(plugin => plugin.type) },
    args: pluginFormArgs(node, pluginDefinition(node)) ?? { type: 'object', label: '参数', help: '按插件定义添加参数。支持对象、列表、文本等全部原生值类型。' },
  } }
}
type NavigationItem = OxidnsNavigationItem
type AddAction = { kind: 'global'; path: string[] } | { kind: 'plugin'; type: string } | {kind: 'standard'; tag: string}
interface Scope { id: string; node: ConfigValueNode; schema?: OxidnsSchema; label: string; title: string; nativePath: string; parentId?: string; ownerId?: string; global: boolean; pluginRoot?: boolean; documentation: string; identity: string }
// Navigation and forms share nodes, including unfinished inputs. Navigation never serializes them.
const directory = computed(() => {
  const scopes = new Map<string, Scope>()
  const additions = new Map<string, AddAction>()
  const root: Scope = { id: 'globals', node: globalTree.value, schema: oxidnsGlobalSchema, label: '全局参数', title: '全局参数', nativePath: '', global: true, documentation: 'https://oxidns.org/configuration/global/', identity: 'globals' }
  scopes.set(root.id, root)
  function descend(parent: Scope): NavigationItem[] {
    const children: NavigationItem[] = []
    const entries = parent.node.type === 'object' ? parent.node.entries.filter(entry => visibleField(parent.schema, entry.key)).map(entry => ({ key: entry.key, node: entry.value, schema: parent.schema?.properties?.[entry.key] ?? parent.schema?.additionalProperties }))
      : parent.node.type === 'array' ? parent.node.items.map((node, index) => ({ key: String(index + 1), node, schema: parent.schema?.items })) : []
    for (const entry of entries) {
      const isArray = parent.node.type === 'array'
      const summary = isArray ? ['addr', 'tag', 'exec', 'path', 'name', 'domain'].map(key => scalarField(entry.node, key)).find(Boolean) : ''
      const title = isArray ? `${entry.key} · ${summary || entry.schema?.label || '条目'}` : entry.schema?.label || entry.key
      const path = isArray ? `${parent.nativePath}[${entry.key}]` : [parent.nativePath, entry.key].filter(Boolean).join('.')
      const scope: Scope = { id: entry.node.id, node: entry.node, schema: entry.schema, label: isArray ? `${parent.label}[${entry.key}]` : `${parent.label}.${entry.key}`, title, nativePath: path, parentId: parent.id, ownerId: parent.id, global: parent.global, documentation: parent.documentation, identity: `${parent.identity}/${JSON.stringify(entry.key)}` }
      scopes.set(scope.id, scope)
      // Keep scalar scopes addressable after an object is changed to another native value type.
      if (entry.node.type !== 'object' && entry.node.type !== 'array' && parent.id !== 'globals' && !['object', 'array'].includes(entry.schema?.type || '')) continue
      const nested = descend(scope)
      // args is an implementation wrapper; put its meaningful groups below the plugin.
      if (parent.pluginRoot && entry.key === 'args') {
        for (const child of nested) scopes.get(child.id)!.parentId = parent.id
        children.push(...nested)
      } else children.push({ id: scope.id, label: title, code: path, help: entry.schema?.help, defaultExpanded: false, children: nested })
    }
    return children
  }
  const globalItems = descend(root)
  // Absent schema groups are navigation actions, never configuration nodes.
  function includeAvailableGlobals(items: NavigationItem[], node: ConfigValueNode | undefined, schema: OxidnsSchema, path: string[] = []) {
    if (node && node.type !== 'object') return
    for (const [key, field] of Object.entries(schema.properties ?? {})) {
      if (!['object', 'array'].includes(field.type)) continue
      const childPath = [...path, key]
      const existing = node?.entries.find(entry => entry.key === key)?.value
      let item = existing ? items.find(item => item.id === existing.id) : undefined
      if (!existing) {
        const id = `add:global:${JSON.stringify(childPath)}`
        additions.set(id, { kind: 'global', path: childPath })
        item = { id, label: field.label || key, code: childPath.join('.'), help: field.help, available: true, defaultExpanded: false, children: [] }
        items.push(item)
      }
      if (item && field.type === 'object') {
        item.children ??= []
        includeAvailableGlobals(item.children, existing, field, childPath)
      }
    }
  }
  includeAvailableGlobals(globalItems, globalTree.value, oxidnsGlobalSchema)
  const pluginItems = (plugins.value?.value.items ?? []).map((node, index) => {
    const tag = scalarField(node, 'tag')
    const scope: Scope = { id: node.id, node, schema: pluginSchema(node), label: `插件 ${index + 1}`, title: tag || `插件 ${index + 1}`, nativePath: `plugins[${index + 1}]`, parentId: `category:${getOxidnsPluginCategory(scalarField(node, 'type'))}`, global: false, pluginRoot: true, documentation: pluginDefinition(node)?.documentation || 'https://oxidns.org/plugin-reference/overview/', identity: `plugin:${tag ? JSON.stringify(tag) : index}` }
    scopes.set(scope.id, scope)
    return { id: scope.id, label: scope.title, code: `${scalarField(node, 'type') || '未指定类型'} · ${scope.nativePath}`, help: pluginDefinition(node)?.help || '自定义插件，全部原生参数均保留。', defaultExpanded: false, children: descend(scope) }
  })
  const categories: NavigationItem[] = oxidnsFeatureCategories.map(category => ({ id: `category:${category.id}`, label: category.label, help: category.help, kind: 'section', defaultExpanded: category.id === 'runtime', children: [] }))
  const category = (id: string) => categories.find(item => item.id === `category:${id}`)!
  for (const item of globalItems) {
    const action = additions.get(item.id)
    const scope = scopes.get(item.id)
    const key = action?.kind === 'global' ? action.path[0] : globalTree.value.entries.find(entry => entry.value.id === item.id)?.key || ''
    const group = category(getOxidnsGlobalCategory(key))
    group.children!.push(item)
    if (scope) scope.parentId = group.id
  }
  for (const item of pluginItems) category(getOxidnsPluginCategory(scalarField(scopes.get(item.id)!.node, 'type'))).children!.push(item)
  for (const choice of standardChoices.value) {
    const feature = standardFeatures.find(feature => feature.tag === choice.key)!
    const id = `add:standard:${feature.tag}`
    additions.set(id, {kind: 'standard', tag: feature.tag})
    category(getOxidnsPluginCategory(feature.type)).children!.push({id, label: `${feature.label} · 标准功能`, code: feature.tag, help: choice.schema.help, available: true, disabled: nonListPlugins.value || !props.reconcile})
  }
  const configuredTypes = new Set((plugins.value?.value.items ?? []).map(node => scalarField(node, 'type')))
  for (const definition of oxidnsPluginCatalog) {
    if (configuredTypes.has(definition.type)) continue
    const id = `add:plugin:${definition.type}`
    additions.set(id, { kind: 'plugin', type: definition.type })
    category(getOxidnsPluginCategory(definition.type)).children!.push({ id, label: definition.label, code: definition.type, help: `自定义实例：${definition.help} 需在监听入口或执行序列表单中配置引用。`, available: true, disabled: nonListPlugins.value })
  }
  for (const item of categories) {
    const available = item.children!.filter(child => child.available).length
    item.code = `${item.children!.length - available} 已配置 · ${available} 未配置`
  }
  category('advanced').children!.push(
    { id: 'globals', label: '全部全局参数', help: '查看全部顶层字段，或添加自定义扩展字段。' },
    { id: 'plugins', label: '全部插件 / 原始顺序', code: `${pluginItems.length} 个插件`, help: '查看完整插件列表。功能分类仅用于导航，不改变 YAML 中的原始插件顺序。' },
  )
  return { scopes, items: categories, additions }
})
const navigationItems = computed(() => directory.value.items)
const selectedScope = computed(() => directory.value.scopes.get(selectedId.value))
// Top-level instances share the category view. Nested paths from search and
// validation still open the exact field, even when its parents are collapsed.
const selectedCategory = computed(() => oxidnsFeatureCategories.find(category =>
  (selectedScope.value?.parentId ?? selectedId.value) === `category:${category.id}`))
const categoryItems = computed(() => navigationItems.value.find(item => item.id === `category:${selectedCategory.value?.id}`)?.children ?? [])
const availableItems = computed(() => categoryItems.value.filter(item => item.available))
const editorRows = computed<NavigationItem[]>(() => {
  if (selectedCategory.value) return categoryItems.value.filter(item => !item.available)
  const scope = selectedScope.value
  return scope ? [{ id: scope.id, label: scope.title }] : []
})
function toggleScope(id: string) {
  if (props.disabled) return
  if (id === 'globals' || id === 'plugins') return selectScope(id)
  selectedId.value = id === selectedId.value ? `category:${selectedCategory.value?.id}` : id
}
const categoryPluginChoices = computed(() => pluginChoices.filter(choice => getOxidnsPluginCategory(choice.key) === selectedCategory.value?.id))
const isCategory = (id: string) => oxidnsFeatureCategories.some(category => id === `category:${category.id}`)
const selectedManagedPlugin = computed(() => selectedScope.value?.pluginRoot && managedPluginTags.has(scalarField(selectedScope.value.node, 'tag')))
const usesReverseLookupDefaults = computed(() => {
  const scope = selectedScope.value
  const args = scope?.node.entries.find(entry => entry.key === 'args')?.value
  return scope?.pluginRoot && scalarField(scope.node, 'type') === 'reverse_lookup' && (!args || args.type === 'null' || (args.type === 'object' && !args.entries.length))
})
const selectedPluginIndex = computed(() => selectedScope.value?.pluginRoot ? (plugins.value?.value.items ?? []).findIndex(node => node.id === selectedId.value) : -1)
const breadcrumbs = computed(() => {
  const result: Array<{ id: string; title: string }> = []
  let scope = selectedScope.value
  if (!scope) return [{ id: selectedId.value, title: selectedCategory.value?.label || '全部插件 / 原始顺序' }]
  while (scope) {
    result.unshift({ id: scope.id, title: scope.title })
    const category = oxidnsFeatureCategories.find(category => scope!.parentId === `category:${category.id}`)
    if (category) { result.unshift({ id: `category:${category.id}`, title: category.label }); break }
    scope = scope.parentId ? directory.value.scopes.get(scope.parentId) : undefined
  }
  return result
})
function scrollToScope() {
  nextTick(() => {
    const container = formScroll.value
    if (!container) return
    const current = container.querySelector('[data-current-scope]')
    container.scrollTop = current ? container.scrollTop + current.getBoundingClientRect().top - container.getBoundingClientRect().top : 0
  })
}
function selectScope(id: string) {
  if (props.disabled) return
  const addition = directory.value.additions.get(id)
  if (addition) {
    if (addition.kind === 'standard') addStandardFeature(addition.tag)
    else if (addition.kind === 'plugin') addPlugin(addition.type)
    else addGlobalFeature(addition.path)
    return
  }
  if (id !== 'plugins' && !isCategory(id) && !directory.value.scopes.has(id)) return
  mode.value = 'full'
  structure.value = true
  selectedId.value = id
  directoryOpen.value = false
  scrollToScope()
}
watch(() => directory.value, current => {
  if (selectedId.value !== 'plugins' && !isCategory(selectedId.value) && !current.scopes.has(selectedId.value)) selectedId.value = 'category:runtime'
})
function report(message = '') { error.value = message; emit('error', message) }
function publish(text: string) { lastEmitted = text; emit('update:modelValue', text) }
function validate() {
  // Parameter semantics come from the shared server validator. Keep incomplete
  // but serializable values editable, including legitimate null/default forms.
  configNodeToValue(tree.value)
}
function locateIssue(path: Array<string | number>) {
  if (props.disabled || formDraftError.value) return
  let node = tree.value
  let scopeId = 'globals'
  for (const part of path) {
    const child = typeof part === 'number' ? node.items[part] : node.entries.find(entry => entry.key === part)?.value
    if (!child) break
    node = child
    if (directory.value.scopes.has(node.id)) scopeId = node.id
  }
  selectScope(scopeId)
}
function syncGlobals() { globalTree.value = { ...tree.value, entries: tree.value.entries.filter(entry => entry !== plugins.value) } }
function replaceTree(text: string) {
  pendingStandardAdds.clear()
  linkedChange.value = ''
  syncError.value = false
  references.value = []
  const identity = selectedScope.value?.identity
  const overview = selectedId.value === 'plugins' || isCategory(selectedId.value) ? selectedId.value : undefined
  tree.value = parseConfigDocument(text)
  createdNodes.clear()
  rememberTags()
  syncGlobals()
  selectedId.value = overview || [...directory.value.scopes.values()].find(scope => scope.identity === identity)?.id || 'category:runtime'
  formDraftError.value = false
  invalidScopeId.value = ''
}
function parseDraft() {
  try { replaceTree(draft.value); validate(); report(); return true }
  catch (failure: any) { report(String(failure.message || '请检查 YAML 格式。').replace('基础配置扩展必须是 YAML 对象；可清空文本表示不扩展。', '完整配置必须是 YAML 对象。')); return false }
}
function editYaml(text: string) { draft.value = text; publish(text); parseDraft() }
function firstInvalidNode(node: ConfigValueNode): string {
  const children = node.type === 'object' ? node.entries.map(entry => entry.value) : node.type === 'array' ? node.items : []
  for (const child of children) {
    try { configNodeToValue(child) } catch { return firstInvalidNode(child) }
  }
  return node.id
}
async function commit() {
  const version = ++syncVersion
  linkedChange.value = ''
  const retry = syncError.value || syncing.value
  syncError.value = false
  references.value = []
  let candidate: string
  try {
    candidate = serializeConfigDocument(tree.value)
    formDraftError.value = false
    invalidScopeId.value = ''
  }
  catch (failure: any) {
    setSyncing(false)
    const invalidId = firstInvalidNode(tree.value)
    invalidScopeId.value = directory.value.scopes.has(invalidId) ? invalidId : 'globals'
    formDraftError.value = true
    report(failure.message || '请修正配置内容。')
    return
  }
  if (props.reconcile && (retry || needsOxidnsReconciliation(configNodeToValue(parseConfigDocument(draft.value)), configNodeToValue(tree.value)))) {
    setSyncing(true)
    report()
    try {
      const renames = renamedTags()
      const standardAdd = (plugins.value?.value.items ?? []).filter(node => pendingStandardAdds.get(node.id) === scalarField(node, 'tag') && standardFeatures.some(feature => feature.tag === scalarField(node, 'tag') && feature.type === scalarField(node, 'type'))).map(node => scalarField(node, 'tag'))
      const result = await props.reconcile(draft.value, candidate, Object.keys(renames).length ? renames : undefined, standardAdd.length ? standardAdd : undefined)
      if (version !== syncVersion) return
      const value = configNodeToValue(parseConfigDocument(result.native_config))
      reconcileConfigNode(tree.value, value)
      syncGlobals()
      candidate = result.native_config
      linkedChange.value = result.notices?.join(' ') || ''
    } catch (failure: any) {
      if (version !== syncVersion) return
      syncError.value = true
      const data = failure.response?.data
      references.value = Array.isArray(data?.references) ? data.references.filter((item: any) => Array.isArray(item.path)) : []
      report(data?.message || failure.message || '同步配置依赖失败，请重试。')
      return
    } finally { if (version === syncVersion) setSyncing(false) }
  }
  draft.value = candidate
  pendingStandardAdds.clear()
  rememberTags()
  publish(candidate)
  report()
}
function discardNativeChanges() {
  ++syncVersion
  setSyncing(false)
  parseDraft()
}
function commitGlobals() {
  const plugin = plugins.value
  tree.value.entries = [...globalTree.value.entries.filter(entry => entry !== plugin), ...(plugin ? [plugin] : [])]
  commit()
  syncGlobals()
}
function switchMode(next: EditorView) {
  if (props.disabled || syncing.value || next === mode.value) return
  if (next === 'common' && slots.common && (formDraftError.value || syncError.value)) return
  if (next !== 'yaml' && mode.value === 'yaml') {
    // Valid YAML already updated the shared tree; avoid recreating IDs just for a view change.
    try { parseConfigDocument(draft.value) } catch { parseDraft(); return }
  } else if (next === 'yaml' && (formDraftError.value || syncError.value)) return
  directoryOpen.value = false
  mode.value = next
}
function showFull(target?: string) {
  if (props.disabled) return
  if (!target) {
    structure.value = false
    switchMode('full')
    return
  }
  const scope = [...directory.value.scopes.values()].find(scope => scope.nativePath === target
    || (scope.pluginRoot && scalarField(scope.node, 'tag') === target))
  selectScope(scope?.id || (target?.startsWith('category:') ? target : 'category:runtime'))
}
defineExpose({ showFull, locateIssue, switchMode })
watch(mode, value => emit('view', value), { immediate: true })
function addGlobalFeature(path: string[]) {
  if (props.disabled) return
  let current = globalTree.value
  let schema = oxidnsGlobalSchema
  // Resolve the full path before mutating; never coerce an existing scalar or null parent.
  for (const key of path) {
    const field = schema.properties?.[key]
    if (!field || current.type !== 'object') return
    const existing = current.entries.find(entry => entry.key === key)?.value
    current = existing ?? defaultConfigNode(field.type)
    schema = field
  }
  current = globalTree.value
  schema = oxidnsGlobalSchema
  for (const key of path) {
    const field = schema.properties![key]
    current = current.entries.find(entry => entry.key === key)?.value ?? appendConfigEntry(current, key, configNodeToValue(defaultConfigNode(field.type))).value
    schema = field
  }
  selectedId.value = current.id
  directoryOpen.value = false
  commitGlobals()
  scrollToScope()
}
function addPlugin(selectedType: string) {
  if (props.disabled || nonListPlugins.value) return
  if (selectedType !== '__custom__' && !oxidnsPluginCatalog.some(plugin => plugin.type === selectedType)) return
  const type = selectedType === '__custom__' ? '' : selectedType
  const definition = oxidnsPluginCatalog.find(plugin => plugin.type === type)
  const target = plugins.value ?? appendConfigEntry(tree.value, 'plugins', [])
  const used = new Set(target.value.items.map(plugin => scalarField(plugin, 'tag')))
  const base = managedPluginTags.has(type) ? `${type}_custom` : type || 'custom'
  let tag = base
  for (let i = 2; used.has(tag); i++) tag = `${base}_${i}`
  const plugin = valueToConfigNode({ tag, type, args: configNodeToValue(defaultConfigNode(definition?.args.type ?? 'object')) })
  target.value.items.push(plugin)
  syncGlobals()
  selectedId.value = plugin.id
  directoryOpen.value = false
  commit()
  scrollToScope()
}
function addStandardFeature(tag: string) {
  if (props.disabled || nonListPlugins.value || !props.reconcile) return
  const feature = standardFeatures.find(feature => feature.tag === tag)
  if (!feature || !standardChoices.value.some(choice => choice.key === tag)) return
  const target = plugins.value ?? appendConfigEntry(tree.value, 'plugins', [])
  const plugin = valueToConfigNode({tag, type: feature.type, args: {}})
  pendingStandardAdds.set(plugin.id, tag)
  target.value.items.push(plugin)
  syncGlobals()
  selectedId.value = plugin.id
  directoryOpen.value = false
  commit()
  scrollToScope()
}
function addPluginArgs(pluginId: string) {
  const plugin = plugins.value?.value.items.find(node => node.id === pluginId)
  if (props.disabled || !plugin || plugin.type !== 'object' || plugin.entries.some(entry => entry.key === 'args')) return
  appendConfigEntry(plugin, 'args', configNodeToValue(defaultConfigNode(pluginDefinition(plugin)?.args.type ?? 'object')))
  commit()
}
function movePlugin(index: number, offset: number) {
  if (props.disabled) return
  const items = plugins.value!.value.items
  if (index + offset < 0 || index + offset >= items.length) return
  const [item] = items.splice(index, 1)
  items.splice(index + offset, 0, item)
  commit()
}
function removePlugin(index: number) {
  if (props.disabled) return
  plugins.value!.value.items.splice(index, 1)
  selectedId.value = plugins.value!.value.items[index]?.id || plugins.value!.value.items[index - 1]?.id || 'plugins'
  commit()
}
function removeSelectedScope() {
  const scope = selectedScope.value
  const parent = scope?.ownerId && directory.value.scopes.get(scope.ownerId)
  if (props.disabled || !scope || !parent || scope.pluginRoot) return
  if (parent.node.type === 'object') {
    const index = parent.node.entries.findIndex(entry => entry.value.id === scope.id)
    if (index < 0) return
    parent.node.entries.splice(index, 1)
  } else if (parent.node.type === 'array') {
    const index = parent.node.items.findIndex(item => item.id === scope.id)
    if (index < 0) return
    parent.node.items.splice(index, 1)
  } else return
  selectedId.value = scope.parentId || parent.id
  scope.global ? commitGlobals() : commit()
}
watch(() => props.modelValue, text => {
  if (text === lastEmitted) { lastEmitted = undefined; return }
  ++syncVersion
  setSyncing(false)
  lastEmitted = undefined
  draft.value = text ?? ''
  if (!parseDraft()) {
    try { parseConfigDocument(draft.value) } catch { mode.value = 'yaml' }
  }
}, { immediate: true })
onBeforeUnmount(() => { ++syncVersion })
</script>
