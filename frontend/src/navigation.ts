import type { InjectionKey, Ref } from 'vue'

/** 全站导航的唯一来源：按作用域分组，桌面 rail 与移动端底栏共用。 */

export type NavScope = 'overview' | 'resource' | 'profile' | 'system'

export interface NavItem {
  path: string
  label: string
  icon: string
  /** 功能开关控制的入口，关闭时不渲染 */
  flag?: 'subscriptionAggregation'
}

export interface NavGroup {
  scope: NavScope
  /** 移动端底栏标签 */
  tabLabel: string
  tabIcon: string
  /** 桌面 rail 分组标题；overview 无标题 */
  title?: string
  /** 分组作用域说明，供作用域横幅使用 */
  hint?: string
  items: NavItem[]
}

/** 当前所在的导航页面路径，由应用外壳提供；不在外壳里（如单独挂载）时为空 */
export const CURRENT_NAV_PATH: InjectionKey<Readonly<Ref<string>>> = Symbol('current-nav-path')

/** 是否为导航里的页面（手机上已由分组按钮或底栏写明所在页） */
export const isNavPath = (path: string) => NAV_GROUPS.some(group => group.items.some(item => item.path === path))

/** 页头切换菜单与顶层导航共用订阅聚合的显示状态。 */
export const NAV_AGGREGATION: InjectionKey<Readonly<Ref<boolean>>> = Symbol('nav-aggregation')

/**
 * 底栏直达页面上的手机切换按钮只列与它相关的页面，不列整个分组；
 * 其余页面仍可从底栏「更多」进入。其他页面的切换按钮列整个分组，但不重复底栏已有的页面。
 */
export const MOBILE_RELATED_PAGES: Record<string, { label: string; paths: string[] }> = {
  '/rules': { label: '规则', paths: ['/rules', '/rule-library', '/proxy-groups', '/domain-discovery'] },
  // Agent 没有密切相关的页面：只剩自己，不显示切换按钮
  '/agents': { label: 'Agent', paths: ['/agents'] }
}

export const navItemOf = (path: string): NavItem | undefined =>
  NAV_GROUPS.flatMap(group => group.items).find(item => item.path === path)

/** 手机底栏直达的页面；其余页面收进底栏「更多」 */
export const MOBILE_TAB_PATHS = ['/dashboard', '/oxidns', '/mihomo', '/rules', '/agents'] as const

export const NAV_GROUPS: NavGroup[] = [
  {
    scope: 'overview',
    tabLabel: '总览',
    tabIcon: 'DataAnalysis',
    items: [
      { path: '/dashboard', label: '数据统计', icon: 'DataAnalysis' },
      { path: '/oxidns', label: 'OxiDNS 面板', icon: 'Monitor' },
      { path: '/mihomo', label: 'Mihomo 面板', icon: 'Gauge' }
    ]
  },
  {
    scope: 'resource',
    tabLabel: '资源',
    tabIcon: 'Files',
    title: '共享资源',
    hint: '所有配置共用的订阅、节点、聚合与规则库',
    items: [
      { path: '/subscriptions', label: '订阅来源', icon: 'Link' },
      { path: '/nodes', label: '节点库', icon: 'Connection' },
      {
        path: '/subscription-aggregation',
        label: '订阅聚合',
        icon: 'Share',
        flag: 'subscriptionAggregation'
      },
      { path: '/rule-library', label: '规则库', icon: 'FolderOpened' }
    ]
  },
  {
    scope: 'profile',
    tabLabel: '当前配置',
    tabIcon: 'Postcard',
    title: '当前配置',
    hint: '仅属于本配置空间',
    items: [
      { path: '/proxy-groups', label: '策略组', icon: 'Grid' },
      { path: '/rules', label: '策略规则', icon: 'Document' },
      { path: '/client-devices', label: '客户端设备', icon: 'Devices' },
      { path: '/domain-discovery', label: '域名发现', icon: 'Radar' },
      { path: '/routers', label: '上游路由', icon: 'Router' },
      { path: '/generate', label: '配置生成', icon: 'Download' }
    ]
  },
  {
    scope: 'system',
    tabLabel: '系统',
    tabIcon: 'Setting',
    title: '系统',
    items: [
      { path: '/system-settings', label: '系统设置', icon: 'Setting' },
      { path: '/profiles', label: '配置空间', icon: 'Boxes' },
      { path: '/agents', label: 'Agent', icon: 'Monitor' },
      { path: '/logs', label: '日志', icon: 'Tickets' }
    ]
  }
]

const PATH_SCOPE = new Map<string, NavScope>(
  NAV_GROUPS.flatMap(group => group.items.map(item => [item.path, group.scope] as const))
)

// All OxiDNS monitor pages highlight the dedicated overview entry.
export const navigationPath = (path: string): string =>
  /^\/agents\/[^/]+\/oxidns\/?$/.test(path) ? '/oxidns' : path

export const scopeOfPath = (path: string): NavScope | undefined => PATH_SCOPE.get(navigationPath(path))

export const groupOfScope = (scope: NavScope): NavGroup | undefined =>
  NAV_GROUPS.find(group => group.scope === scope)

export const labelOfPath = (path: string): string | undefined =>
  navigationPath(path) !== path ? 'OxiDNS 面板' :
    NAV_GROUPS.flatMap(group => group.items).find(item => item.path === path)?.label
