#!/usr/bin/env node
// 通过 rt 在测试机运行，使用独立的 Go 数据目录和合成节点、设备。
// PLAYWRIGHT_MODULE 指向 Playwright 入口，截图写到 .ci-results/mobile-compact。
import assert from 'node:assert/strict'
import { mkdtemp, mkdir, rm, writeFile } from 'node:fs/promises'
import { spawn, execFile } from 'node:child_process'
import { createServer as tcpServer } from 'node:net'
import { tmpdir } from 'node:os'
import { resolve, join } from 'node:path'
import { pathToFileURL } from 'node:url'
import { promisify } from 'node:util'

const root = process.cwd()
const output = resolve(root, '.ci-results/mobile-compact')
const temporary = await mkdtemp(join(tmpdir(), 'configflow-mobile-'))
const freePort = () => new Promise((yes, no) => {
  const server = tcpServer()
  server.once('error', no)
  server.listen(0, '127.0.0.1', () => { const { port } = server.address(); server.close(() => yes(port)) })
})

const pages = ['nodes','rules','profiles','logs','domain-discovery','proxy-groups','client-devices','subscriptions','subscription-aggregation',
  'rule-library','routers','system-settings','setup','dashboard','agents','generate','oxidns','mihomo']

let backend, vite, browser
let backendLog = ''
const report = []
try {
  await mkdir(output, { recursive: true })
  const binary = join(temporary, 'configflow')
  await promisify(execFile)('go', ['build', '-o', binary, './cmd/configflow'], { cwd: resolve(root, 'server'), maxBuffer: 1 << 24 })
  const apiPort = await freePort()
  backend = spawn(binary, [], {
    cwd: resolve(root, 'server'),
    env: { ...process.env, DATA_DIR: join(temporary, 'data'), LOG_FILE: join(temporary, 'api.log'), LOG_LEVEL: 'WARNING',
      ADMIN_USERNAME: '', ADMIN_PASSWORD: '', JWT_SECRET_KEY: 'isolated-mobile-compact-test', CONFIGFLOW_BACKEND_HOST: '127.0.0.1', CONFIGFLOW_BACKEND_PORT: String(apiPort) },
    stdio: ['ignore', 'pipe', 'pipe'],
  })
  backend.stdout.on('data', c => { backendLog += c })
  backend.stderr.on('data', c => { backendLog += c })
  for (let i = 0; ; i++) {
    try { if ((await fetch(`http://127.0.0.1:${apiPort}/api/auth/status`)).ok) break } catch {}
    if (i > 150 || backend.exitCode !== null) throw new Error(`backend not ready: ${backendLog}`)
    await new Promise(r => setTimeout(r, 200))
  }
  const { createServer } = await import(pathToFileURL(resolve(root, 'frontend/node_modules/vite/dist/node/index.js')))
  const webPort = await freePort()
  vite = await createServer({ root: resolve(root, 'frontend'), configFile: resolve(root, 'frontend/vite.config.mts'), logLevel: 'error',
    server: { host: '127.0.0.1', port: webPort, strictPort: true, proxy: { '/api': { target: `http://127.0.0.1:${apiPort}`, changeOrigin: true } } } })
  await vite.listen()
  const { chromium } = await import(pathToFileURL(process.env.PLAYWRIGHT_MODULE))
  browser = await chromium.launch({ headless: true })

  const nodes = ['香港', '香港', '东京', '东京', '新加坡', '新加坡', '洛杉矶', '洛杉矶', '伦敦', '法兰克福'].map((city, i) => ({
    id: String(i), name: city + ' · 0' + (1 + i % 2), enabled: true, proxy_string: 'trojan://demo@192.0.2.' + (i + 1) + ':443',
  }))
  const agents = ['客厅网关', '书房路由', '备用网关', '测试机'].map((name, i) => ({
    id: 'demo-' + i, name, host: '192.0.2.' + (i + 1), status: i === 3 ? 'offline' : 'online',
    service_type: i % 2 ? 'mihomo' : 'oxidns', enabled: true, port: 8080,
    system_metrics: { cpu: { usage_percent: 12 }, memory: { used_percent: 36 }, network: { speed_recv: 3200000, speed_sent: 230000 } },
    content_sync: { status: i === 1 ? 'changed' : 'synced' }, profile_id: 'default', profile_name: 'Default',
  }))
  const errors = []
  for (const width of [375, 320, 430, 640, 1280]) {
    const context = await browser.newContext({ viewport: { width, height: 812 }, hasTouch: width < 1000,
      isMobile: width < 640, colorScheme: width === 430 ? 'dark' : 'light', reducedMotion: 'reduce', locale: 'zh-CN' })
    const page = await context.newPage()
    page.on('pageerror', e => errors.push(e.message))
    await page.route('**/api/nodes', route => route.fulfill({ json: nodes }))
    await page.route('**/api/nodes/latency', route => route.fulfill({ json: { results: Object.fromEntries(nodes.map(({ id }, i) =>
      [JSON.stringify(['node', id]), { latency: [26,31,54,62,79,88,158,174,201,212][i] }])) } }))
    await page.route(/\/api\/agents(\?.*)?$/, route => route.fulfill({ json: agents }))
    await page.route('**/api/settings/subscription-aggregation', route => route.fulfill({ json: { enabled: true } }))
    await page.route('**/api/logs/tail*', route => route.fulfill({ json: { logs: ['设备状态已更新', '规则检查完成', '生成配置完成']
      .map((message, i) => '2026-12-01 10:20:0' + i + ',000 - backend.events - INFO - ' + message) } }))
    await page.route('**/api/setup', route => route.fulfill({ json: { sessions: [], suggested: false, subscriptions: [], nodes } }))
    await page.route('**/api/auth/status', route => route.fulfill({ json: { authEnabled: false, accountSource: 'env' } }))
    await page.route('**/api/server-domain', route => route.fulfill({ json: { server_domain: 'https://config.example.org' } }))
    await page.route('**/api/agents/*/rule-sync', route => route.fulfill({ json: { success: true,
      settings: { library: false, rules: false }, state: { status: 'disabled', message: '' }, baseline_ready: true } }))
    await page.route('**/api/agents/*/client-notes', route => route.fulfill({ json: { success: true, notes: {} } }))
    await page.route('**/api/agents/*/mihomo/flow', route => route.fulfill({ json: { success: true,
      data: { connections: 17, paths: [], uploadTotal: 7600000, downloadTotal: 21800000, memory: 53400000 } } }))
    await page.route('**/api/agents/*/mihomo/proxies', route => route.fulfill({ json: { success: true, data: { proxies: {
      '自动选择': { name: '自动选择', type: 'Selector', all: ['香港'], now: '香港' },
      '香港': { name: '香港', type: 'Trojan', history: [{ delay: 42 }] },
    } } } }))
    await page.route('**/api/agents/*/mihomo/proxy/delay*', route => route.fulfill({ json: { success: true, data: { delay: 42 } } }))
    await page.route('**/api/agents/*/mihomo/version', route => route.fulfill({ json: { success: true, data: { version: '1.19.0' } } }))
    await page.route('**/api/agents/*/mihomo/configs', route => route.fulfill({ json: { success: true, data: { mode: 'rule' } } }))
    await page.route('**/api/agents/*/oxidns/overview*', route => route.fulfill({ json: {
      success: true, agent: agents[0], collected_at: new Date().toISOString(),
      core: { status: 'ok', version: '1.7.1', uptime_ms: 6300000, instance_id: 'demo' },
      recorders: ['query_recorder'], statistics: { started_at_ms: Date.now() - 6300000, generation: 'demo', partial: false, reason: 'startup' },
      metrics: { requests_total: 2645, failed_total: 3, avg_latency_ms: 8.3, cache_hit_rate: 78, inflight: 2 },
      caches: [], servers: [], upstreams: [], rankings: null,
    } }))
    await page.addInitScript(theme => localStorage.setItem('configflow-theme', theme), width === 430 ? 'dark' : 'light')
    for (const name of pages) {
      await page.goto('http://127.0.0.1:' + webPort + '/' + name)
      await page.locator('main h1').first().waitFor({ state: 'attached', timeout: 12000 }).catch(() => errors.push(name + ' missing h1'))
      await page.waitForTimeout(350)
      await page.evaluate(() => document.fonts.ready)
      const metrics = await page.evaluate(() => {
        const header = document.querySelector('main .cf-page-header')
        const trigger = header?.querySelector('[data-group-nav-trigger]')
        const main = document.querySelector('main')
        return {
          title: document.querySelector('main h1')?.textContent.trim(),
          header: header?.offsetHeight,
          trigger: trigger?.offsetHeight,
          overflow: Math.max(document.documentElement.scrollWidth - innerWidth, main ? main.scrollWidth - main.clientWidth : 0),
          small: [...document.querySelectorAll('main .cf-page-actions button')].filter(el => el.offsetWidth && (el.offsetHeight < 44 || el.offsetWidth < 44)).map(el => el.getAttribute('aria-label') || el.innerText),
        }
      })
      report.push({ width, name, ...metrics })
      if (width < 640 && metrics.trigger && metrics.header > 48) errors.push(width + '/' + name + ' wrapped header')
      if (width < 640 && ['mihomo', 'oxidns', 'system-settings'].includes(name)) {
        const tabs = page.locator('main [data-variant="page"]').first()
        await tabs.waitFor()
        const clipped = await tabs.evaluate(el => el.scrollWidth > el.clientWidth + 1)
        if (clipped) errors.push(width + '/' + name + ' clipped tabs')
      }
      if (width < 640 && name === 'rules') {
        for (const selector of ['.rule-menu', '.rule-grename button', '.rule-gchev button']) {
          const button = page.locator(selector).first()
          await button.scrollIntoViewIfNeeded()
          const target = await button.evaluate(el => {
            const rect = el.getBoundingClientRect()
            const centerX = rect.x + rect.width / 2
            const centerY = rect.y + rect.height / 2
            // 命中测试覆盖透明热区及被相邻网格项遮住的边缘。
            const hit = (x, y) => el.contains(document.elementFromPoint(x, y))
            const offsets = Array.from({ length: 44 }, (_, index) => index - 21.5)
            return offsets.every(x => offsets.every(y => hit(centerX + x, centerY + y)))
          })
          assert.ok(target, width + 'px ' + selector + ' requires a 44px touch target')
        }
      }
      if (name === 'subscription-aggregation' && metrics.title !== '订阅聚合') errors.push('unexpected aggregation redirect')
      if (name === 'dashboard' && metrics.title !== '数据统计') errors.push('unexpected dashboard redirect')
      if (metrics.overflow > 1 || (width < 640 && metrics.small.length)) errors.push(width + '/' + name + ' layout')
      if (width < 640 && ['nodes','rules','generate','system-settings','profiles'].includes(name) && metrics.trigger !== 44) errors.push(width + '/' + name + ' switch')
      if (width <= 375 || width === 430) await page.screenshot({ path: join(output, width + '-' + name + '.png') })
      if (name === 'nodes') {
        const switcher = page.getByRole('combobox', { name: '当前配置空间' }).first()
        await switcher.press('ArrowDown')
        await page.getByRole('listbox').waitFor()
        assert.ok(await page.locator('main').evaluate(el => el.closest('[inert]') !== null))
        await page.keyboard.press('Escape')
        await page.waitForFunction(() => document.activeElement.getAttribute('aria-label') === '当前配置空间')
        assert.ok(await page.locator('main').evaluate(el => !el.closest('[inert]')))
      }
      if (name === 'system-settings') {
        await page.getByRole('button', { name: '跳转分区' }).click()
        await page.getByRole('menuitem', { name: '第三方依赖' }).click()
        await page.waitForFunction(() => document.activeElement.matches('#settings-dependencies h2'))
      }
      if (width < 640 && name === 'nodes' && metrics.trigger) {
        const filters = page.getByRole('button', { name: '筛选节点' })
        await filters.click()
        await page.getByRole('group', { name: '按地区筛选' }).waitFor()
        await filters.click()
        await page.locator('main [data-group-nav-trigger]').click()
        await page.getByRole('button', { name: '关闭页面切换' }).click()
        await page.getByRole('button', { name: '更多', exact: true }).click()
        await page.getByRole('heading', { name: '更多页面' }).waitFor()
        await page.waitForTimeout(300)
        await page.screenshot({ path: join(output, width + '-more.png') })
        await page.getByRole('dialog').getByRole('link', { name: '配置空间' }).click()
        await page.waitForURL('**/profiles')
        await page.locator('main [data-group-nav-trigger]').filter({ hasText: '配置空间' }).waitFor()
      }
    }
    await context.close()
  }
  assert.deepEqual([...new Set(errors)], [])
  console.log(JSON.stringify({ cases: report.length, output }))
} finally {
  await writeFile(join(output, 'report.json'), JSON.stringify(report, null, 2) + '\n').catch(() => {})
  await browser?.close()
  await vite?.close()
  if (backend && backend.exitCode === null) {
    const exited = new Promise(r => backend.once('exit', r))
    backend.kill()
    await exited
  }
  await rm(temporary, { recursive: true, force: true })
}
