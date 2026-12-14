<template>
  <header class="cf-page-header relative mb-6 flex flex-wrap items-end gap-4 short:mb-4 max-md:mb-4" :class="hideTitle && 'cf-page-header--untitled'">
    <div v-if="$slots['title-extra'] || (mobile && mobileHelp && !hideTitle)" class="cf-page-heading flex min-w-0 flex-[1_1_240px] items-center gap-3">
      <h1 :class="cn('font-display m-0 shrink-0 text-[34px] leading-[1.12] text-foreground short:text-[28px] max-md:text-[26px]', hideTitle && 'sr-only')">
        {{ phone && phoneTitle ? phoneTitle : title }}
      </h1>
      <span v-if="mobile && mobileHelp && !hideTitle" class="cf-compact-help"><FieldHelp :label="title" :text="mobileHelp" /></span>
      <slot name="title-extra" />
    </div>
    <h1
      v-else
      :class="cn('font-display m-0 min-w-0 flex-[1_1_240px] text-[34px] leading-[1.12] text-foreground short:text-[28px] max-md:text-[26px]', hideTitle && 'sr-only')"
    >
      {{ phone && phoneTitle ? phoneTitle : title }}
    </h1>

    <div v-if="$slots.actions || hideTitle" class="cf-page-actions flex min-w-0 max-w-full flex-wrap items-center gap-2 max-md:w-full">
      <MobileGroupNav v-if="hideTitle && navPath" inline :active-path="navPath" :subscription-aggregation-enabled="!!aggregation" />
      <!-- 标题隐藏时，页面说明跟着操作按钮放，不单独占一行 -->
      <span v-if="hideTitle && mobileHelp" class="cf-compact-help"><FieldHelp :label="title" :text="mobileHelp" /></span>
      <slot name="actions" />
    </div>
  </header>
</template>

<script setup lang="ts">
import { computed, inject } from 'vue'
import { useMediaQuery } from '@vueuse/core'
import { CURRENT_NAV_PATH, NAV_AGGREGATION, MOBILE_TAB_PATHS, isNavPath } from '@/navigation'
import { cn } from '@/lib/utils'
import MobileGroupNav from '@/components/shell/MobileGroupNav.vue'
import FieldHelp from './FieldHelp.vue'

defineProps<{ title: string; phoneTitle?: string; mobileHelp?: string }>()
const mobile = useMediaQuery('(max-width: 767px)')
const phone = useMediaQuery('(max-width: 639px)')
// 由应用外壳提供；单独挂载（如测试）时为空，按不在导航里处理
const navPath = inject(CURRENT_NAV_PATH, null)
const aggregation = inject(NAV_AGGREGATION, null)

/**
 * 分组切换按钮显示当前页名时，保留读屏标题。底栏直达页保留可见标题。
 */
const hideTitle = computed(() => {
  return phone.value && !!navPath && isNavPath(navPath.value) &&
    (navPath.value === '/rules' || !MOBILE_TAB_PATHS.some(path => path === navPath.value))
})
</script>
