// Run through rt on the test server. Real Vue components with documented fixture
// data; no production API, DNS queries, or Agent changes are made by this check.
import assert from 'node:assert/strict'
import { createRequire } from 'node:module'
import { mkdtemp, mkdir, writeFile, symlink, rm } from 'node:fs/promises'
import { tmpdir } from 'node:os'
import { resolve, join } from 'node:path'

const root = process.cwd()
const output = resolve(root, '.ci-results/oxidns-matcher-names')
await mkdir(output, { recursive: true })
const frontend = resolve(root, 'frontend')
const require = createRequire(join(frontend, 'package.json'))
const { createServer } = await import(join(frontend, 'node_modules/vite/dist/node/index.js'))
const vue = (await import(join(frontend, 'node_modules/@vitejs/plugin-vue/dist/index.mjs'))).default
const tailwind = (await import(require.resolve('@tailwindcss/vite'))).default
const { chromium } = await import(process.env.CF_PLAYWRIGHT || join(process.env.HOME, 'cf-test/browser/node_modules/playwright/index.mjs'))
const directory = await mkdtemp(join(tmpdir(), 'configflow-insights-'))
await symlink(join(frontend, 'node_modules'), join(directory, 'node_modules'))
await writeFile(join(directory, 'index.html'), '<!doctype html><html lang="zh-CN" data-motion="off"><meta charset="utf-8"><title>OxiDNS 查询分析</title><meta name="viewport" content="width=device-width,initial-scale=1"><div id="app"></div><script type="module" src="/entry.js"></script></html>')
await writeFile(join(directory, 'style.css'), `@import '${frontend}/src/styles/theme.css';\n@import '${frontend}/src/styles/tokens.css';\n@source '${frontend}/src';\n`)
await writeFile(join(directory, 'entry.js'), `
import { createApp, h } from 'vue'
import './style.css'
import Insights from '@/components/agents/OxiDNSInsights.vue'
document.documentElement.dataset.theme = location.search.slice(1)
createApp({ render: () => h('main', { class: 'p-3 sm:p-6' }, [
  h('p', { class: 'mt-0 mb-3 text-sm text-muted-foreground' }, 'OxiDNS 面板 · 查询分析 · 示例数据'),
  h(Insights, { agentId: 'dns', instanceId: 'one', recorder: 'log', recorders: ['log'], collectedAt: '2026-12-10T04:00:00Z',
    autoRefresh: true, notes: { '192.0.2.1': '书房电脑', '192.0.2.2': '平板电脑' }, onDrill: value => { window.drill = value } })
]) }).mount('#app')
`)
// ruleDns can navigate to the generator. This fixture mounts only the analysis view.
await writeFile(join(directory, 'router.js'), 'export default {}')
await writeFile(join(directory, 'api.js'), `
export default { async get(url, { params }) {
  window.range = params
  const points = Array.from({length:60}, (_, i) => ({
    total: Math.round(90 + Math.sin(i/3)*18 + Math.cos(i*4)*12 + (i % 17 === 6 ? 60 : 0)),
    bucket_ms: Math.floor(params.since_ms / 60000) * 60000 + i * 60000, partial: i === 0,
    avg_ms: 12 + 4*Math.sin(i/4) + Math.sin(i) + (i === 23 || i === 40 ? 21 : 0), p95_ms: Math.round(28 + 8*Math.sin(i/4) + (i === 23 || i === 40 ? 56 : 0)),
    error_count: i === 23 ? 6 : 0, servfail_count: i === 40 ? 4 : 0, no_response_count: i === 23 ? 1 : 0
  }))
  const total = points.reduce((s, p) => s + p.total, 0)
  const counts = [1666, 1052, 842, 601, 357, 314, 263, 224, 119, 102, 87]
  const grouped = {
    top_clients: [...counts, total - counts.reduce((a,b) => a+b)].map((n, i) => ['192.0.2.' + (i+1), n]),
    top_qnames: counts.map((n,i) => [(['cdn','api','static','images','news','mail','docs','files','sync','music','media'][i]) + '.example.test.', n]),
    qtype: [['A',total-2340],['AAAA',2015],['HTTPS',266],['TXT',59]],
    rcode: [['No Error',total-481],['Non-Existent Domain',470],['_ERROR',6],['Server Failure',4],['_NO_RESPONSE',1]]
  }
  return { data: { recorder: 'log', sample_size: total, sample_truncated: false,
    rows: grouped[params.view]?.map(([key,count]) => ({key,count,share:count/total})),
    avg_ms: points.reduce((s,p) => s + p.avg_ms*p.total,0) / total, p50_ms: 11, p95_ms: 32, p99_ms: 91, max_ms: 1042,
    histogram: [10,20,50,100,300,1000,null].map((lt_ms,i) => ({lt_ms, count:[total-3191,2364,701,78,43,4,1][i]})),
    slow_top: [
      {qname:'updates.example.test.', count:5, avg_ms:268.4, max_ms:1042},
      {qname:'cloud.example.test.', count:13, avg_ms:86.15, max_ms:306},
      {qname:'live.example.test.', count:39, avg_ms:56.1, max_ms:258},
      {qname:'maps.example.test.', count:56, avg_ms:48.5, max_ms:190},
      {qname:'mail.example.test.', count:314, avg_ms:22.14, max_ms:134}
    ],
    sample_since_ms: params.since_ms + 500, sample_until_ms: params.until_ms - 1500, sample_limit: 10000,
    points, bucket_ms: 60000,
    matcher_info: {
      'qs.match.sequence_main.3.0.qtype': { kind: 'qtype', values: ['65', '255'], action: 'black_hole nodata' },
      'qs.match.sequence_main.4.0.qname': { kind: 'qname', rules: [{ name: '办公与协作', library_id: 'office' }], action: 'direct' },
      'qs.match.sequence_main.5.0.qname': { kind: 'qname', rules: [{ name: '影音服务', library_id: 'media' }], action: 'proxy' },
      'qs.match.sequence_main.6.0.ptr_ip': { kind: 'ptr_ip', inline: 3, action: 'goto reverse' },
      'qs.match.sequence_main.7.0.qname': { kind: 'qname', inline: 3, action: 'refused' }
    },
    stats: [
      { tag: 'qs.match.sequence_main.3.0.qtype', checked: 5500, matched: 306, query_total: 5500 },
      { tag: 'qs.match.sequence_main.4.0.qname', checked: 4082, matched: 3124, query_total: 3900 },
      { tag: 'qs.match.sequence_main.5.0.qname', checked: 760, matched: 645, query_total: 760 },
      { tag: 'qs.match.sequence_main.6.0.ptr_ip', checked: 115, matched: 20, query_total: 115 },
      { tag: 'qs.match.sequence_main.7.0.qname', checked: 95, matched: 7, query_total: 95 },
      { tag: 'qs.match.sequence_main.9.1.qname', checked: 88, matched: 0, query_total: 88 }
    ] } }
} }
`)
let server, browser
try {
  server = await createServer({ configFile: false, root: directory, plugins: [vue(), tailwind()],
    resolve: { alias: { '@/router': join(directory, 'router.js'), '@/api': join(directory, 'api.js'), '@': join(frontend, 'src') } },
    server: { host: '127.0.0.1', port: 0, fs: { allow: [directory, frontend] } }, logLevel: 'warn' })
  await server.listen()
  browser = await chromium.launch({ headless: true })
  for (const width of [1220, 1360, 375, 320]) {
    const page = await browser.newPage({ viewport: { width, height: 950 }, reducedMotion: 'reduce', timezoneId: 'Asia/Shanghai', locale: 'zh-CN' })
    page.setDefaultTimeout(10000)
    page.on('pageerror', error => console.error(error.message))
    await page.goto(`http://127.0.0.1:${server.httpServer.address().port}/?${width === 375 ? 'dark' : 'light'}`)
    const matcher = page.getByRole('button', { name: '查看命中记录 办公与协作' })
    await matcher.waitFor()
    await page.evaluate(() => document.fonts.ready)
    assert.ok(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth))
    if (width < 640) {
      const periods = page.getByRole('group', { name: '查询时间范围' })
      const sizes = await periods.getByRole('button').evaluateAll(els => els.map(e => e.getBoundingClientRect().toJSON()))
      assert.equal(sizes.length, 5)
      assert.ok(sizes.every(b => b.width >= 44 && b.height >= 44 && b.y === sizes[0].y), JSON.stringify(sizes))
    }
    if (width === 1220) await page.locator('main').screenshot({ path: resolve(root, 'doc/img/guide/oxidns-insights.png') })
    if (width !== 1220) {
      const card = page.locator('section').filter({ has: matcher })
      assert.match(await card.innerText(), /办公与协作/)
      assert.match(await card.innerText(), /未识别/)
      const row = matcher.locator('xpath=ancestor::tr')
      const area = await matcher.boundingBox()
      assert.ok(area.height >= 44 && area.width >= 44)
      assert.ok(area.width >= (await row.boundingBox()).width - 2)
      assert.equal(await card.locator('thead').isVisible(), width >= 640)
      await page.screenshot({ fullPage: true, path: join(output, width + '.png') })
      const edit = row.getByRole('link', { name: /编辑规则/ })
      const box = await edit.boundingBox()
      assert.ok(box.width >= 44 && box.height >= 44)
      assert.equal(await edit.getAttribute('href'), '/rule-library?rule=office&section=settings')
      await edit.click({ trial: true })
      const action = row.getByText('直连 DNS')
      await action.scrollIntoViewIfNeeded()
      const cell = await action.boundingBox()
      await page.mouse.click(cell.x + cell.width / 2, cell.y + cell.height / 2)
      assert.equal(await page.evaluate(() => window.drill.matcher_tag), 'qs.match.sequence_main.4.0.qname')
      if (width === 1360) {
        await page.close()
        continue
      }
    }
    const line = page.locator('[aria-label^="查询趋势，"] path')
    const original = await line.getAttribute('d')
    await page.getByRole('radio', { name: 'P95 延迟' }).click()
    assert.notEqual(await line.getAttribute('d'), original)
    const checkView = async name => {
      assert.ok(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth))
      await page.mouse.move(0, 0)
      if (width === 1220) await page.locator('main').screenshot({ path: resolve(root, 'doc/img/guide/oxidns-insights-' + name + '.png') })
    }
    const checkDrill = async (name, key, value) => {
      const button = page.getByRole('button', { name: '查看查询记录 ' + name, exact: true })
      await button.click()
      assert.ok((await button.boundingBox()).height >= 44)
      const result = await page.evaluate(() => ({ drill: window.drill, range: window.range }))
      assert.equal(result.drill[key], value)
      assert.equal(result.drill.since_ms, result.range.since_ms)
      assert.equal(result.drill.until_ms, result.range.until_ms)
    }
    await page.getByRole('radio', { name: '排行', exact: true }).click()
    await checkDrill('api.example.test.', 'qname_exact', 'api.example.test.')
    await checkView('ranking')
    await page.getByRole('button', {name:'客户端排行查看更多'}).click()
    await checkDrill('192.0.2.11', 'client_ip', '192.0.2.11')
    await page.getByRole('radio', { name: '类型与响应' }).click()
    await checkDrill('AAAA', 'qtype', 'AAAA')
    await checkDrill('SERVFAIL', 'rcode', 'Server Failure')
    await checkDrill('未收到应答', 'rcode_bucket', '_NO_RESPONSE')
    await checkView('codes')
    await page.getByRole('radio', { name: '延迟与慢查询' }).click()
    await checkDrill('cloud.example.test.', 'qname_exact', 'cloud.example.test.')
    await checkView('latency')
    await page.getByRole('radio', {name:'匹配器'}).click()
    await matcher.waitFor()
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
    assert.equal(await page.evaluate(() => window.drill.matcher_tag), 'qs.match.sequence_main.4.0.qname')
    await page.getByRole('button', { name: '指定日期' }).click()
    assert.ok(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth))
    await page.getByLabel('开始时间').fill('2026-12-07T09:00:12')
    await page.getByLabel('结束时间').fill('2026-12-08T10:00:12')
    await page.getByText('应用范围').click()
    await page.getByRole('alert').waitFor()
    await page.getByLabel('结束时间').fill('2026-12-07T10:00:12')
    await page.getByText('应用范围').click()
    await matcher.waitFor()
    const range = await page.evaluate(() => window.range)
    assert.equal(range.since_ms, Date.parse('2026-12-07T01:00:12Z'))
    assert.equal(range.until_ms, Date.parse('2026-12-07T02:00:12Z') - 1)
    await page.close()
  }
  console.log('OxiDNS insights desktop + mobile checks passed')
} finally {
  await browser?.close()
  await server?.close()
  await rm(directory, { recursive: true, force: true })
}
