// Run through rt on the test server. Real Vue components with documented fixture
// data; no production API, DNS queries, or Agent changes are made by this check.
import assert from 'node:assert/strict'
import { createRequire } from 'node:module'
import { mkdtemp, writeFile, symlink, rm } from 'node:fs/promises'
import { tmpdir } from 'node:os'
import { resolve, join } from 'node:path'

const root = process.cwd()
const frontend = resolve(root, 'frontend')
const require = createRequire(join(frontend, 'package.json'))
const { createServer } = await import(join(frontend, 'node_modules/vite/dist/node/index.js'))
const vue = (await import(join(frontend, 'node_modules/@vitejs/plugin-vue/dist/index.mjs'))).default
const tailwind = (await import(require.resolve('@tailwindcss/vite'))).default
const { chromium } = await import(process.env.CF_PLAYWRIGHT || join(process.env.HOME, 'cf-test/browser/node_modules/playwright/index.mjs'))
const directory = await mkdtemp(join(tmpdir(), 'configflow-insights-'))
await symlink(join(frontend, 'node_modules'), join(directory, 'node_modules'))
await writeFile(join(directory, 'index.html'), '<!doctype html><html lang="zh-CN" data-motion="off"><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><div id="app"></div><script type="module" src="/entry.js"></script></html>')
await writeFile(join(directory, 'style.css'), `@import '${frontend}/src/styles/theme.css';\n@import '${frontend}/src/styles/tokens.css';\n@source '${frontend}/src';\n`)
await writeFile(join(directory, 'entry.js'), `
import { createApp, h } from 'vue'
import './style.css'
import Insights from '@/components/agents/OxiDNSInsights.vue'
document.documentElement.dataset.theme = location.search.slice(1)
createApp({ render: () => h('main', { class: 'p-3 sm:p-6' }, [
  h('p', { class: 'mt-0 mb-3 text-sm text-muted-foreground' }, 'OxiDNS 面板 · 查询分析 · 示例数据'),
  h(Insights, { agentId: 'dns', instanceId: 'one', recorder: 'log', recorders: ['log'], collectedAt: '2026-12-10T04:00:00Z',
    autoRefresh: true, onDrill: value => { window.drill = value } })
]) }).mount('#app')
`)
await writeFile(join(directory, 'api.js'), `
export default { async get(url, { params }) {
  window.range = params
  const points = Array.from({length:60}, (_, i) => ({
    total: Math.round(90 + Math.sin(i/3)*18 + Math.cos(i*4)*12 + (i % 17 === 6 ? 60 : 0)),
    bucket_ms: Math.floor(params.since_ms / 60000) * 60000 + i * 60000, partial: i === 0,
    avg_ms: 12 + 4*Math.sin(i/4) + Math.sin(i) + (i === 23 || i === 40 ? 21 : 0), p95_ms: 32,
    error_count: i === 23 ? 6 : 0, servfail_count: i === 40 ? 4 : 0, no_response_count: i === 23 ? 1 : 0
  }))
  return { data: { recorder: 'log', sample_size: points.reduce((s, p) => s+p.total,0), sample_truncated: false,
    sample_since_ms: params.since_ms + 500, sample_until_ms: params.until_ms - 1500, sample_limit: 10000,
    points, bucket_ms: 60000,
    stats: [
      { tag: 'match_adguard', checked: 5500, matched: 306, query_total: 5500 },
      { tag: 'match_direct', checked: 4082, matched: 3124, query_total: 3900 },
      { tag: 'match_proxy', checked: 760, matched: 645, query_total: 760 }
    ] } }
} }
`)
let server, browser
try {
  server = await createServer({ configFile: false, root: directory, plugins: [vue(), tailwind()],
    resolve: { alias: { '@/api': join(directory, 'api.js'), '@': join(frontend, 'src') } },
    server: { host: '127.0.0.1', port: 0, fs: { allow: [directory, frontend] } }, logLevel: 'warn' })
  await server.listen()
  browser = await chromium.launch({ headless: true })
  for (const width of [1220, 375]) {
    const page = await browser.newPage({ viewport: { width, height: 950 }, reducedMotion: 'reduce', timezoneId: 'Asia/Shanghai', locale: 'zh-CN' })
    page.setDefaultTimeout(10000)
    page.on('pageerror', error => console.error(error.message))
    await page.goto(`http://127.0.0.1:${server.httpServer.address().port}/?${width === 375 ? 'dark' : 'light'}`)
    const matcher = page.getByRole('button', { name: '查看命中记录 match_direct' })
    await matcher.waitFor()
    await page.evaluate(() => document.fonts.ready)
    assert.ok(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth))
    if (width === 1220) await page.locator('main').screenshot({ path: resolve(root, 'doc/img/guide/oxidns-insights.png') })
    const chart = page.locator('[aria-label^="查询趋势，"]')
    await chart.getByRole('button').nth(23).click()
    const initial = await page.evaluate(() => ({ drill: window.drill, range: window.range }))
    assert.equal(initial.drill.until_ms - initial.drill.since_ms, 59999)
    const box = await chart.boundingBox()
    await page.mouse.move(box.x + box.width / 2, box.y + 40)
    await page.mouse.down()
    await page.mouse.move(box.x + box.width * 0.75, box.y + 40, { steps: 10 })
    await page.mouse.up()
    await page.waitForFunction(until => window.range.until_ms < until, initial.range.until_ms)
    assert.deepEqual(await page.evaluate(() => window.drill), initial.drill)
    if (width === 375) {
      await page.getByRole('button', { name: '下一格', exact: true }).click()
      await page.getByRole('button', { name: '查看这格记录' }).click()
      assert.equal(await page.evaluate(() => window.drill.since_ms === window.range.since_ms), true)
    }
    await matcher.click()
    assert.equal(await page.evaluate(() => window.drill.matcher_tag), 'match_direct')
    await page.getByText('指定日期').click()
    assert.ok(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth))
    await page.getByLabel('开始时间').fill('2026-12-07T09:00')
    await page.getByLabel('结束时间').fill('2026-12-08T10:00')
    await page.getByText('应用范围').click()
    await page.getByRole('alert').waitFor()
    await page.getByLabel('结束时间').fill('2026-12-07T10:00')
    await page.getByText('应用范围').click()
    await matcher.waitFor()
    const range = await page.evaluate(() => window.range)
    assert.equal(range.since_ms, Date.parse('2026-12-07T01:00:00Z'))
    assert.equal(range.until_ms, Date.parse('2026-12-07T02:00:00Z') - 1)
    await page.close()
  }
  console.log('OxiDNS insights desktop + mobile checks passed')
} finally {
  await browser?.close()
  await server?.close()
  await rm(directory, { recursive: true, force: true })
}
