<template>
  <OxidnsSchemaValueEditor v-if="pluginArgs" :key="pluginArgs.id" :node="pluginArgs.value" :schema="fieldSchema('args')"
    :label="label + '.args'" :scope-title="fieldSchema('args')?.label || '插件参数'" focused removable :disabled="disabled"
    :footer-actions="pluginArgs.value.type === 'object' && fieldsFor(pluginArgs.value).length > 0"
    @change="emit('change')" @navigate="emit('navigate', $event)" @remove="removeEntry(node.entries.indexOf(pluginArgs))">
    <template #header>
      <span class="text-xs font-medium text-muted-foreground">{{ fieldSchema('args')?.label || '插件参数' }}</span>
      <FieldHelp :label="label + '.args'" :text="fieldHelp('args')" />
    </template>
  </OxidnsSchemaValueEditor>
  <component :is="pluginArgs ? 'details' : 'div'" ref="editor" class="oxi-schema-value min-w-0" :data-value-type="node.type" :class="{ 'flex flex-col gap-2': footerActions, 'space-y-2': !footerActions, 'mt-3 border-t border-border': pluginArgs, 'oxi-field-row': focused && removable && !complex(node) && !showType }">
    <summary v-if="pluginArgs" class="cursor-pointer py-3 text-[13px] text-muted-foreground hover:text-foreground">
      插件信息与操作 <code class="ml-1 text-xs wrap-anywhere">{{ scopeTitle }}</code>
    </summary>
    <div :class="footerActions && 'order-last border-t border-border pt-1'" v-if="$slots.header || complex(node) || focused" class="oxi-schema-header flex min-w-0 flex-wrap items-center gap-x-2 gap-y-1">
      <div class="flex min-w-0 flex-1 items-center gap-1">
        <slot name="header"><span class="text-xs font-medium">{{ scopeTitle || schema?.label || '参数' }}</span></slot>
      </div>
      <div v-if="(complex(node) || focused) && !collapsed" role="group" :aria-label="`${label} 参数操作`" class="oxi-schema-actions flex min-w-0 flex-wrap items-center gap-1" :class="{ 'max-md:basis-full': !focused, 'ml-auto': inlineAddress }">
        <OxidnsParameterPicker v-if="node.type === 'object' && missingFields.length && !inlineFields" :inline="focused" :fields="missingFields" :label="label" :scope-title="scopeTitle || schema?.label || label" :compact-mobile="inlineAddress" :disabled="disabled" @select="addField" />
        <Button v-if="focused && node.type === 'object' && schema?.additionalProperties" type="button" variant="outline" class="oxi-native-control text-xs" :disabled="disabled" :aria-label="label + ' 添加字段'" @click="addUnknown"><Plus class="size-3.5" />添加</Button>
        <Button v-if="!focused && node.type === 'object'" type="button" variant="ghost" class="oxi-native-control text-xs text-muted-foreground" :disabled="disabled" :aria-label="`${label} 添加自定义字段`" @click="addUnknown"><Plus class="size-3.5" />自定义字段</Button>
        <Button v-if="node.type === 'array'" type="button" variant="outline" class="oxi-native-control" :disabled="disabled" :aria-label="`${label} 添加条目`" @click="addItem"><Plus class="size-3.5" />添加条目</Button>
        <DropdownMenu v-if="focused" :modal="true">
          <DropdownMenuTrigger as-child><Button type="button" variant="ghost" size="icon" class="oxi-native-icon text-muted-foreground" :disabled="disabled" :aria-label="`${label} 更多操作`"><Ellipsis class="size-3.5" /></Button></DropdownMenuTrigger>
          <DropdownMenuContent align="end">
            <slot name="itemActions" />
            <DropdownMenuItem v-if="fields.some(field => field.node)" class="oxi-native-control" :disabled="disabled" @select="showFieldTypes = !showFieldTypes">
              <Braces class="size-3.5" />{{ showFieldTypes ? '收起字段类型' : '编辑字段类型' }}
            </DropdownMenuItem>
            <DropdownMenuItem v-if="inlineAddress" class="oxi-native-control" :disabled="disabled" :aria-label="`${label} 完整条目设置`" @select="emit('navigate', node.id)"><ChevronRight class="size-3.5" />完整条目设置</DropdownMenuItem>
            <DropdownMenuItem v-if="node.type === 'object' && !schema?.additionalProperties" class="oxi-native-control" :disabled="disabled" :aria-label="`${label} 添加自定义字段`" @select="addUnknown"><Plus class="size-3.5" />添加自定义字段</DropdownMenuItem>
            <DropdownMenuItem v-if="!typeLocked" class="oxi-native-control" :disabled="disabled" :aria-label="`${label} 更改值类型`" @select="showType = !showType"><Braces class="size-3.5" />更改值类型</DropdownMenuItem>
            <DropdownMenuItem v-if="removable" class="oxi-native-control" variant="destructive" :disabled="disabled" :aria-label="`${label} 删除字段`" @select="emit('remove')"><Trash2 class="size-3.5" />删除字段</DropdownMenuItem>
          </DropdownMenuContent>
        </DropdownMenu>
        <Button v-else-if="!typeLocked" type="button" variant="ghost" size="icon" class="oxi-native-icon text-muted-foreground" :disabled="disabled" :aria-label="`${label} 更改值类型`" :aria-expanded="showType" @click="showType = !showType"><Braces class="size-3.5" /></Button>
      </div>
    </div>
    <template v-if="!collapsed">
    <div v-if="node.type !== 'object' && node.type !== 'array'" class="flex min-w-0 items-start gap-2">
      <Input v-if="node.type === 'string' && sensitive" type="password" autocomplete="new-password" :model-value="node.scalar" :disabled="disabled" :aria-label="`${label} 值`" class="oxi-native-control min-w-0 flex-1 font-mono text-xs" @update:model-value="node.scalar = String($event); emit('change')" />
      <Select v-else-if="schema?.enum?.length && !showType && node.type === schema.type" :model-value="node.scalar" :disabled="disabled" @update:model-value="node.scalar = String($event); emit('change')">
        <SelectTrigger class="oxi-native-control min-w-0 flex-1 font-mono text-xs" :aria-label="`${label} 值`"><SelectValue /></SelectTrigger>
        <SelectContent>
          <SelectItem v-for="option in enumValues" :key="String(option)" :value="String(option)">{{ option }}</SelectItem>
        </SelectContent>
      </Select>
      <Textarea v-else-if="node.type === 'string'" :model-value="node.scalar" :rows="node.scalar.includes('\n') ? 3 : 1" :disabled="disabled" :aria-label="`${label} 值`" class="oxi-native-control min-w-0 flex-1 font-mono text-xs" @update:model-value="node.scalar = String($event); emit('change')" />
      <Input v-else-if="node.type === 'number'" :model-value="node.scalar" :disabled="disabled" inputmode="decimal" :aria-label="`${label} 值`" class="oxi-native-control min-w-0 flex-1 font-mono text-xs" @update:model-value="node.scalar = String($event); emit('change')" />
      <Select v-else-if="node.type === 'boolean'" :model-value="node.scalar" :disabled="disabled" @update:model-value="node.scalar = String($event); emit('change')">
        <SelectTrigger class="oxi-native-control min-w-0 flex-1" :aria-label="`${label} 值`"><SelectValue /></SelectTrigger>
        <SelectContent><SelectItem value="true">true · 是</SelectItem><SelectItem value="false">false · 否</SelectItem></SelectContent>
      </Select>
      <span v-else class="flex min-h-9 flex-1 items-center font-mono text-xs text-muted-foreground">null</span>
      <Button v-if="!focused && !typeLocked" type="button" variant="ghost" size="icon" class="oxi-native-icon shrink-0 text-muted-foreground" :disabled="disabled" :aria-label="`${label} 更改值类型`" :aria-expanded="showType" @click="showType = !showType"><Braces class="size-3.5" /></Button>
    </div>
    <div v-if="!typeLocked && (showType || (!focused && (!schema || node.type !== schema.type)))" class="flex flex-wrap items-center gap-2">
      <Select :model-value="node.type" :disabled="disabled" @update:model-value="changeType(String($event) as ConfigValueType)">
        <SelectTrigger class="oxi-native-control w-28" :aria-label="`${label} 类型`"><SelectValue /></SelectTrigger>
        <SelectContent><SelectItem v-for="option in configValueTypes" :key="option.value" :value="option.value">{{ option.label }}</SelectItem></SelectContent>
      </Select>
      <FieldHelp :label="`${label} 值类型`" text="按原生配置选择文本、数字、布尔值、列表或对象。环境变量引用使用文本类型。更改类型会清空该字段当前值；只切换表单与 YAML 不会改变值。" />
    </div>

    <div v-if="node.type === 'object' && (fields.length || node.entries.some(entry => showEntry(entry.key)) || missingSuggestedFields.length)" class="grid min-w-0" :class="[focused ? 'gap-2' : 'gap-3', layout === 'plugin' && (focused ? 'lg:grid-cols-2' : 'md:grid-cols-2')]">
      <div v-if="fields.length" class="col-span-full min-w-0">
        <template v-for="field in fields" :key="field.key">
          <div v-if="!extra(field.key) || expanded || field.node" :data-oxi-field="field.path.join('.')"
            class="grid min-w-0 grid-cols-[minmax(0,36%)_minmax(0,1fr)] items-center gap-1 max-[360px]:grid-cols-1 border-b border-border/60 py-1 last:border-b-0 md:grid-cols-[minmax(11rem,32%)_minmax(0,1fr)] md:gap-3">
            <div class="flex min-w-0 items-center justify-between gap-1">
              <div class="min-w-0">
                <div class="text-[13px] wrap-anywhere">{{ field.label }}<span v-if="field.schema.required" class="ml-1 text-[11px] text-warning-accent">{{ field.node ? '必填' : '必填 · 待填写' }}</span></div>
                <code class="block text-[11px] wrap-anywhere text-muted-foreground max-md:hidden">{{ field.key }}</code>
              </div>
              <FieldHelp :label="`${label}.${field.key}`" :text="fieldHelp(field.key)" />
            </div>
            <div class="flex min-w-0 items-center">
              <OxidnsDirectInput class="flex-1" :label="`${label}.${field.key} 值`" :schema="field.schema" :value="field.node?.scalar" :removable="field.removable"
                :disabled="disabled" :sensitive="field.sensitive" @change="direct?.change(field, $event)" />
              <Button v-if="field.node && showFieldTypes" variant="ghost" size="icon" class="oxi-native-icon shrink-0 text-muted-foreground" :disabled="disabled"
                :aria-label="`${label}.${field.key} 编辑值类型`" title="编辑值类型" @click="emit('navigate', field.node.id)"><Braces class="size-3.5" /></Button>
            </div>
          </div>
        </template>
        <button v-if="hasExtra" type="button" class="flex min-h-11 items-center gap-1 text-xs text-primary-accent md:pointer-fine:min-h-9" :aria-expanded="expanded"
          :aria-label="label + ' 更多连接参数'" @click="expanded = !expanded">
          <ChevronDown class="size-3.5" :class="expanded && 'rotate-180'" />{{ expanded ? '收起未设置项' : '更多连接参数' }}
        </button>
      </div>
      <template v-for="(entry, index) in node.entries" :key="entry.id">
      <div v-if="showEntry(entry.key)" :data-oxi-row="entry.id" class="min-w-0" :class="entryClasses(entry.key, entry.value)">
        <div v-if="navigateEntry(entry.key, entry.value) && !isOpen(entry.id)" class="oxi-schema-group-link flex min-w-0 items-center gap-1 rounded-md border border-border bg-muted/30 px-1 py-1 md:px-2">
          <button type="button" class="oxi-native-control flex min-w-11 shrink-0 items-center justify-center rounded-md text-xs text-primary-accent hover:bg-accent focus-visible:ring-2 focus-visible:ring-primary-accent focus-visible:outline-none disabled:opacity-50" :aria-label="`${label}.${entry.key} 就地编辑`" :aria-expanded="false" :disabled="disabled" @click="toggle(entry.id)">
            <ChevronRight class="size-4" />展开
          </button>
          <div class="min-w-0 flex-1">
            <div class="flex min-w-0 items-center gap-1.5">
              <span v-if="knownField(entry.key)" class="truncate text-xs font-medium">{{ knownField(entry.key)?.label || entry.key }}</span>
              <Input v-else :model-value="entry.key" :disabled="disabled" :aria-label="`${label} 字段名 ${index + 1}`" placeholder="字段名" class="oxi-native-control min-w-0 flex-1 font-mono text-xs" @update:model-value="entry.key = String($event); emit('change')" />
              <FieldHelp :label="`${label}.${entry.key}`" :text="fieldHelp(entry.key)" />
            </div>
            <div class="flex min-w-0 flex-wrap items-baseline gap-x-2 text-[11px] text-muted-foreground"><code class="break-all">{{ entry.key }}</code><span class="num">{{ countSummary(entry.value, fieldSchema(entry.key)) }}</span></div>
          </div>
          <Button type="button" variant="ghost" size="icon" class="oxi-native-icon shrink-0 text-muted-foreground" :disabled="disabled" :aria-label="`${label}.${entry.key} 编辑分组`" title="单独编辑分组" @click="emit('navigate', entry.value.id)"><ArrowUpRight class="size-3.5" /></Button>
          <DropdownMenu :modal="true">
            <DropdownMenuTrigger as-child><Button type="button" variant="ghost" size="icon" class="oxi-native-icon text-muted-foreground" :disabled="disabled" :aria-label="`${label}.${entry.key} 更多操作`"><Ellipsis class="size-3.5" /></Button></DropdownMenuTrigger>
            <DropdownMenuContent align="end"><DropdownMenuItem class="oxi-native-control" variant="destructive" :disabled="disabled" :aria-label="`${label} 删除字段 ${entry.key}`" @select="removeEntry(index)"><Trash2 class="size-3.5" />删除分组</DropdownMenuItem></DropdownMenuContent>
          </DropdownMenu>
        </div>
        <OxidnsSchemaValueEditor v-else :node="entry.value" :schema="fieldSchema(entry.key)" :label="`${label}.${entry.key}`" :scope-title="knownField(entry.key)?.label || entry.key" :focused="focused" :removable="focused" :collapsed="!focused && complex(entry.value) && !inlineEntry(entry.key, entry.value) && !isOpen(entry.id)" :depth="focused ? 0 : depth + 1" :auto-expand-depth="autoExpandDepth" :disabled="disabled" @change="emit('change')" @navigate="emit('navigate', $event)" @remove="removeEntry(index)">
          <template #header>
            <button v-if="navigateEntry(entry.key, entry.value)" type="button" class="oxi-native-control flex min-w-11 shrink-0 items-center justify-center rounded-md text-xs text-primary-accent hover:bg-accent focus-visible:ring-2 focus-visible:ring-primary-accent focus-visible:outline-none disabled:opacity-50" :aria-label="`${label}.${entry.key} 就地编辑`" :aria-expanded="true" :disabled="disabled" @click="toggle(entry.id)">
              <ChevronDown class="size-4" />收起
            </button>
            <button v-if="!focused && complex(entry.value) && !inlineEntry(entry.key, entry.value)" type="button" class="oxi-native-icon inline-flex shrink-0 items-center justify-center rounded-md text-muted-foreground outline-none hover:bg-accent focus-visible:ring-2 focus-visible:ring-primary-accent disabled:opacity-50" :disabled="disabled" :aria-label="`${label}.${entry.key} 展开参数`" :aria-expanded="isOpen(entry.id)" @click="toggle(entry.id)"><ChevronDown class="size-3.5" :class="{ '-rotate-90': !isOpen(entry.id) }" /></button>
            <div v-if="knownField(entry.key)" class="min-w-0 flex-1">
              <span class="block text-xs font-medium">{{ knownField(entry.key)?.label || entry.key }}<span v-if="knownField(entry.key)?.required" class="ml-2 text-[11px] font-normal text-warning-accent">必填</span></span>
              <code v-if="knownField(entry.key)?.label && knownField(entry.key)?.label !== entry.key" class="block truncate text-[11px] text-muted-foreground" :title="entry.key">{{ entry.key }}</code>
            </div>
            <Input v-else :model-value="entry.key" :disabled="disabled" :aria-label="`${label} 字段名 ${index + 1}`" placeholder="字段名" class="oxi-native-control min-w-0 flex-1 font-mono text-xs" @update:model-value="entry.key = String($event); emit('change')" />
            <FieldHelp :label="`${label}.${entry.key}`" :text="fieldHelp(entry.key)" />
            <Button v-if="!focused" type="button" variant="ghost" size="icon" class="oxi-native-icon shrink-0 text-muted-foreground hover:text-destructive-accent" :disabled="disabled" :aria-label="`${label} 删除字段 ${entry.key}`" @click="removeEntry(index)"><Trash2 class="size-3.5" /></Button>
          </template>
        </OxidnsSchemaValueEditor>
        <p v-if="knownField(entry.key)?.hint && !focused" class="mt-1 mb-0 text-xs leading-relaxed text-muted-foreground">{{ knownField(entry.key)?.hint }}</p>
        <div v-if="!focused && complex(entry.value) && !inlineEntry(entry.key, entry.value) && !isOpen(entry.id)" class="ml-10 text-[11px] text-muted-foreground num">{{ countSummary(entry.value, fieldSchema(entry.key)) }}</div>
      </div>
      </template>
      <div v-for="field in missingSuggestedFields" :key="field.key" class="flex min-w-0 items-center gap-2 border-t border-border py-1" :class="{ 'col-span-full': layout === 'plugin' }">
        <div class="min-w-0 flex-1"><span class="text-xs font-medium">{{ field.schema.label || field.key }}</span><code class="ml-2 break-all text-[11px] text-muted-foreground max-md:hidden">{{ field.key }}</code><span v-if="!inlineFields || field.schema.required" class="mt-1 block text-[11px]" :class="field.schema.required ? 'text-warning-accent' : 'text-muted-foreground'">{{ field.schema.required ? '必填 · 待填写' : '未配置' }}</span></div>
        <FieldHelp :label="`${label}.${field.key}`" :text="fieldHelp(field.key)" />
        <Button type="button" variant="outline" class="oxi-native-control shrink-0 gap-1 text-xs" :disabled="disabled" :aria-label="`${label}.${field.key} 添加参数`" @click="addField(field.key)"><Plus class="size-3.5" />{{ inlineFields ? '添加' : '添加参数' }}</Button>
      </div>
    </div>

    <div v-else-if="node.type === 'array'" class="min-w-0 space-y-2">
      <div v-for="(item, index) in node.items" :key="item.id" :data-oxi-row="item.id" class="min-w-0 rounded-md border border-border py-2" :class="depth === 0 ? 'px-3' : 'px-2 max-md:border-x-0 max-md:px-0'">
        <OxidnsSchemaValueEditor :node="item" :schema="schema?.items" :label="`${label}[${index + 1}]`" :scope-title="`${scopeTitle || schema?.label || '条目'} ${index + 1}`" :focused="focused" :inline-address="compactUpstream(item)" :collapsed="(focused && item.type === 'array') || (foldable(item) && !isOpen(item.id))" :depth="focused ? 0 : depth + 1" :auto-expand-depth="autoExpandDepth" :disabled="disabled" @change="emit('change')" @navigate="emit('navigate', $event)">
          <template v-if="compactUpstream(item)" #itemActions>
            <DropdownMenuItem class="min-h-11 md:hidden" :disabled="disabled || index === 0" @select="move(index, -1)"><ArrowUp />上移</DropdownMenuItem>
            <DropdownMenuItem class="min-h-11 md:hidden" :disabled="disabled || index === node.items.length - 1" @select="move(index, 1)"><ArrowDown />下移</DropdownMenuItem>
            <DropdownMenuItem class="min-h-11 md:hidden" variant="destructive" :disabled="disabled" @select="node.items.splice(index, 1); emit('change')"><Trash2 />删除这条上游</DropdownMenuItem>
          </template>
          <template #header>
            <div class="oxi-schema-item-header flex min-w-0 flex-1 flex-wrap items-center gap-1">
              <div class="oxi-schema-item-summary flex min-w-0 flex-1 items-center gap-1">
                <button v-if="foldable(item)" type="button" class="oxi-native-icon inline-flex shrink-0 items-center justify-center rounded-md text-muted-foreground outline-none hover:bg-accent focus-visible:ring-2 focus-visible:ring-primary-accent disabled:opacity-50" :disabled="disabled" :aria-label="`${label}[${index + 1}] 展开参数`" :aria-expanded="isOpen(item.id)" @click="toggle(item.id)"><ChevronDown class="size-3.5" :class="{ '-rotate-90': !isOpen(item.id) }" /></button>
                <template v-if="compactUpstream(item)">
                  <span class="shrink-0 text-xs text-muted-foreground num">{{ index + 1 }}</span>
                  <Input :model-value="upstreamAddress(item)?.scalar" :disabled="disabled" :aria-label="`${label}[${index + 1}].addr 值`" placeholder="上游地址（必填）" class="oxi-native-control min-w-0 flex-1 font-mono text-xs" @update:model-value="updateUpstreamAddress(item, $event)" />
                  <FieldHelp :label="`${label}[${index + 1}].addr`" :text="schema?.items?.properties?.addr?.help || '此上游的 DNS 服务器地址；协议和可选参数以对应插件文档为准。'" />
                </template>
                <template v-else>
                  <span class="mr-auto min-w-0 truncate text-xs text-muted-foreground num">{{ index + 1 }}{{ complex(item) ? ` · ${itemSummary(item)}` : '' }}</span>
                  <FieldHelp v-if="schema?.items?.help" :label="`${label}[${index + 1}]`" :text="schema.items.help" />
                </template>
                <Button v-if="focused && item.type === 'array'" type="button" variant="ghost" class="oxi-native-control shrink-0 gap-1 text-xs" :disabled="disabled" :aria-label="`${label}[${index + 1}] 编辑分组`" @click="emit('navigate', item.id)">编辑分组<ChevronRight class="size-3.5" /></Button>
              </div>
              <div class="oxi-schema-item-actions ml-auto flex shrink-0 items-center justify-end gap-0.5" :class="{ 'max-md:basis-full': !focused || foldable(item), 'max-md:hidden': compactUpstream(item) }" role="group" :aria-label="`${label} 条目 ${index + 1} 操作`">
                <Button type="button" variant="ghost" size="icon" class="oxi-native-icon shrink-0" :disabled="disabled || index === 0" :aria-label="`${label} 上移条目 ${index + 1}`" @click="move(index, -1)"><ArrowUp class="size-3.5" /></Button>
                <Button type="button" variant="ghost" size="icon" class="oxi-native-icon shrink-0" :disabled="disabled || index === node.items.length - 1" :aria-label="`${label} 下移条目 ${index + 1}`" @click="move(index, 1)"><ArrowDown class="size-3.5" /></Button>
                <Button type="button" variant="ghost" size="icon" class="oxi-native-icon shrink-0 text-muted-foreground hover:text-destructive-accent" :disabled="disabled" :aria-label="`${label} 删除条目 ${index + 1}`" @click="node.items.splice(index, 1); emit('change')"><Trash2 class="size-3.5" /></Button>
              </div>
            </div>
          </template>
        </OxidnsSchemaValueEditor>
      </div>
    </div>
    </template>
  </component>
</template>

<script setup lang="ts">
import { computed, inject, nextTick, ref, watch } from 'vue'
import { ArrowDown, ArrowUp, ArrowUpRight, Braces, ChevronDown, ChevronRight, Ellipsis, Plus, Trash2 } from '@lucide/vue'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Textarea } from '@/components/ui/textarea'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger } from '@/components/ui/dropdown-menu'
import FieldHelp from '@/components/common/FieldHelp.vue'
import { directEditorKey } from '@/lib/oxidnsDirectFields'
import OxidnsDirectInput from './OxidnsDirectInput.vue'
import OxidnsParameterPicker from './OxidnsParameterPicker.vue'
import { appendConfigEntry, configValueTypes, defaultConfigNode, valueToConfigNode, type ConfigValueNode, type ConfigValueType } from '@/lib/oxidnsConfigEditor'
import { visibleField } from '@/lib/oxidnsVisibility'
import type { OxidnsSchema } from '@/lib/oxidnsSchema'

const props = withDefaults(defineProps<{ node: ConfigValueNode; schema?: OxidnsSchema; label: string; scopeTitle?: string; collapsed?: boolean; depth?: number; disabled?: boolean; layout?: 'default' | 'plugin'; autoExpandDepth?: number; focused?: boolean; footerActions?: boolean; removable?: boolean; inlineAddress?: boolean; typeLocked?: boolean }>(), { depth: 0, disabled: false, collapsed: false, layout: 'default', autoExpandDepth: 0, focused: false, removable: false, inlineAddress: false, typeLocked: false })
const emit = defineEmits<{ (event: 'change'): void; (event: 'navigate', nodeId: string): void; (event: 'remove'): void }>()
const editor = ref<HTMLElement>()
const showType = ref(false)
const showFieldTypes = ref(false)
const pluginArgs = computed(() => {
  if (!props.focused || props.layout !== 'plugin' || props.node.type !== 'object') return
  const args = props.node.entries.filter(entry => entry.key === 'args')
  if (args.length === 1 && complex(args[0].value)) return args[0]
})
const direct = inject(directEditorKey, null)
const opened = ref(new Set<string>())
watch(() => props.node.id, () => {
  // Open standard wrappers, leaving optional features and long lists folded.
  const wrappers = props.focused && direct && props.node.type === 'object'
    ? props.node.entries.filter(entry => ['全局参数.api.http', '全局参数.network.outbound', '全局参数.network.outbound.profiles'].includes(props.label + '.' + entry.key)).map(entry => entry.id)
    : []
  const expand = props.depth < props.autoExpandDepth && (props.node.type !== 'array' || props.node.items.length <= 4)
  opened.value = new Set(expand ? [...props.node.entries.map(entry => entry.id), ...props.node.items.map(item => item.id)] : wrappers)
}, { immediate: true })
const fieldsFor = (node: ConfigValueNode) => direct?.fields(node.id) ?? []
const fields = computed(() => props.focused && props.node.type === 'object'
  ? fieldsFor(props.node).filter(field => !props.inlineAddress || field.key !== 'addr') : [])
const keys = computed(() => new Set(fields.value.map(field => field.key)))
const primaryKeys = new Set(['bootstrap', 'dial_addr'])
const extra = (key: string) => props.inlineAddress && !primaryKeys.has(key)
const expanded = ref(false)
const hasExtra = computed(() => fields.value.some(field => extra(field.key) && (!field.node || expanded.value)))
const sensitive = computed(() => /(?:^|\.)(?:(?:[a-z_]+_)?(?:password|passwd|secret|token)|api_key|authorization|socks5)$/i.test(props.label))
const showEntry = (key: string) => !(pluginArgs.value && key === 'args') && !keys.value.has(key) && (!props.inlineAddress || key !== 'addr') && visibleField(props.schema, key)
const missingFields = computed(() => Object.entries(props.schema?.properties ?? {}).filter(([key]) => showEntry(key) && !props.node.entries.some(entry => entry.key === key)).map(([key, schema]) => ({ key, schema })))
const suggestedScalarKeys = new Set(['worker_threads', 'level', 'file', 'concurrent'])
// The complete editor shows available groups and lists in place. Other consumers keep their compact picker.
const inlineFields = computed(() => props.focused && !!direct)
const missingSuggestedFields = computed(() => {
  if (inlineFields.value) return missingFields.value
  if (!props.focused) return []
  return missingFields.value.filter(field => field.schema.required ||
    (suggestedScalarKeys.has(field.key) && !['object', 'array'].includes(field.schema.type)))
})
const enumValues = computed(() => {
  const options = props.schema?.enum ?? []
  return props.node.scalar && !options.some(value => String(value) === props.node.scalar) ? [props.node.scalar, ...options] : options
})
const complex = (node: ConfigValueNode) => node.type === 'object' || node.type === 'array'
const countSummary = (node: ConfigValueNode, schema?: OxidnsSchema) => node.type === 'object' ? `${node.entries.filter(entry => visibleField(schema, entry.key)).length} 个参数` : `${node.items.length} 个条目`
const knownField = (key: string) => props.schema?.properties?.[key]
const fieldSchema = (key: string) => knownField(key) ?? props.schema?.additionalProperties
function fieldHelp(key: string) {
  const schema = fieldSchema(key)
  return (props.focused && schema?.hint ? schema.hint + '\n' : '') + (schema?.help || '扩展参数。字段名、值类型与含义以对应 OxiDNS 插件文档为准；切换 YAML 会保留该字段。') + (schema?.required ? '\n此参数为官方文档中的必填项。' : '')
}
function itemSummary(node: ConfigValueNode) {
  const title = node.entries.find(entry => ['addr', 'tag', 'exec', 'path', 'name', 'domain'].includes(entry.key) && entry.value.type === 'string')
  return title?.value.scalar || countSummary(node, props.schema?.items)
}
const upstreamAddress = (node: ConfigValueNode) => node.entries.find(entry => entry.key === 'addr')?.value
function foldable(item: ConfigValueNode) {
  if (!props.focused) return complex(item)
  // Keep addresses and short lists immediately editable. Long sequences can
  // contain hundreds of steps, so mount only the step being edited.
  return props.node.items.length > 4 && item.type === 'object' && !compactUpstream(item)
}
function compactUpstream(node: ConfigValueNode) {
  const addr = upstreamAddress(node)
  if (!props.focused || !/(?:^|\.)upstreams$/.test(props.label) || node.type !== 'object') return false
  // Keep the same address input mounted from the first keystroke on a new entry.
  if (!addr) return fieldsFor(node).some(field => field.key === 'addr' && field.schema.type === 'string')
  return node.entries.filter(entry => entry.key === 'addr').length === 1 && addr.type === 'string' && !addr.scalar.includes('\n')
}
function updateUpstreamAddress(node: ConfigValueNode, value: string | number) {
  const addr = upstreamAddress(node)
  if (props.disabled) return
  if (!addr) {
    const field = fieldsFor(node).find(item => item.key === 'addr')
    if (field) direct?.change(field, String(value))
    return
  }
  if (addr.type !== 'string') return
  addr.scalar = String(value)
  emit('change')
}
const inlineEntry = (key: string, node?: ConfigValueNode) => (props.layout === 'plugin' && key === 'args') || (props.focused && key === 'upstreams' && node?.type === 'array')
const navigateEntry = (key: string, node: ConfigValueNode) => props.focused && complex(node) && !inlineEntry(key, node)
function entryClasses(key: string, node: ConfigValueNode) {
  if (props.focused && complex(node)) return 'col-span-full border-t border-border pt-1'
  if (props.focused) return ''
  if (inlineEntry(key, node)) return 'border-t border-border pt-3 md:col-span-2'
  if (complex(node)) return props.depth === 0 ? 'rounded-md border border-border p-2 md:col-span-full' : 'border-t border-border pt-2'
  return props.layout === 'plugin' && !['tag', 'type'].includes(key) ? 'md:col-span-2' : ''
}
function isOpen(id: string) {
  return opened.value.has(id)
}
function reveal(id: string) {
  // Keep adjacent object groups open, but mount just one step of a long sequence.
  if (props.focused && props.node.type === 'array') opened.value.clear()
  opened.value.add(id)
}
function toggle(id: string) {
  if (opened.value.has(id)) opened.value.delete(id)
  else reveal(id)
}
function added(id: string) {
  reveal(id)
  emit('change')
  if (!props.focused) return
  nextTick(() => {
    const row = editor.value?.querySelector<HTMLElement>(`[data-oxi-row="${id}"]`)
    if (editor.value instanceof HTMLDetailsElement) editor.value.open = true
    row?.scrollIntoView?.({ block: 'nearest' })
    row?.querySelector<HTMLElement>('input:not([type=hidden]), textarea, [role=combobox]')?.focus({ preventScroll: true })
  })
}
function initialNode(schema?: OxidnsSchema) {
  return schema && Object.prototype.hasOwnProperty.call(schema, 'default') ? valueToConfigNode(schema.default) : defaultConfigNode(schema?.type ?? 'string')
}
function changeType(type: ConfigValueType) {
  if (props.disabled || props.typeLocked || type === props.node.type) return
  Object.assign(props.node, { ...defaultConfigNode(type), id: props.node.id })
  emit('change')
}
function addField(key: string) {
  if (props.disabled || !visibleField(props.schema, key) || !knownField(key) || props.node.entries.some(entry => entry.key === key)) return
  const entry = appendConfigEntry(props.node, key)
  entry.value = initialNode(knownField(key))
  added(entry.id)
}
function addUnknown() {
  if (props.disabled) return
  const entry = appendConfigEntry(props.node, 'field')
  if (props.schema?.additionalProperties) entry.value = initialNode(props.schema.additionalProperties)
  added(entry.id)
}
function addItem() {
  if (props.disabled) return
  const node = initialNode(props.schema?.items)
  props.node.items.push(node)
  added(node.id)
}
function move(index: number, offset: number) {
  if (props.disabled || index + offset < 0 || index + offset >= props.node.items.length) return
  const [item] = props.node.items.splice(index, 1)
  props.node.items.splice(index + offset, 0, item)
  emit('change')
}
function removeEntry(index: number) {
  if (props.disabled) return
  props.node.entries.splice(index, 1)
  emit('change')
}
</script>

<style>
.oxi-schema-actions:has(> .oxi-inline-picker) {
  flex-basis: 100%;
}
.oxi-field-row {
  display: grid;
  grid-template-columns: clamp(6.25rem, 38%, 13rem) minmax(0, 1fr) auto;
  align-items: center;
  column-gap: var(--cf-sp-1);
}
.oxi-field-row > .oxi-schema-header {
  display: contents;
}
.oxi-field-row > .oxi-schema-header > .oxi-schema-actions {
  grid-column: 3;
  grid-row: 1;
}
.oxi-field-row > .oxi-schema-header + div {
  grid-column: 2;
  grid-row: 1;
  margin: 0;
}
.oxi-native-control { min-height: 36px; height: auto; }
.oxi-native-icon { width: 36px; height: 36px; }
@media (max-width: 767px), (pointer: coarse) {
  .oxi-native-control { min-height: 44px; }
  .oxi-native-icon { width: 44px; height: 44px; }
}
</style>
