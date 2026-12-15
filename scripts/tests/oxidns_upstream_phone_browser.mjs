// Run through rt on the test server. Real Vue components with documented fixture
// data; no production API, DNS queries, or Agent changes are made by this check.
import assert from 'node:assert/strict'
import { createRequire } from 'node:module'
import { mkdtemp, mkdir, writeFile, symlink, rm } from 'node:fs/promises'
import { tmpdir } from 'node:os'
import { resolve, join } from 'node:path'

const root = process.cwd()
const frontend = resolve(root, 'frontend')
const require = createRequire(join(frontend, 'package.json'))
const { createServer } = await import(join(frontend, 'node_modules/vite/dist/node/index.js'))
const vue = (await import(join(frontend, 'node_modules/@vitejs/plugin-vue/dist/index.mjs'))).default
const tailwind = (await import(require.resolve('@tailwindcss/vite'))).default
const { parse } = require('yaml')
const { chromium } = await import(process.env.CF_PLAYWRIGHT ||
  resolve(process.env.HOME, 'cf-test/browser/node_modules/playwright/index.mjs'))
const directory = await mkdtemp(join(tmpdir(), 'configflow-upstream-phone-'))
const output = resolve(root, '.ci-results/oxidns-upstream-phone')
await mkdir(output, { recursive: true })
await symlink(join(frontend, 'node_modules'), join(directory, 'node_modules'))
await writeFile(join(directory, 'index.html'), '<!doctype html><html lang="zh-CN" data-motion="off"><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>OxiDNS 上游设置</title><div id="app"></div><script type="module" src="/entry.js"></script></html>')
await writeFile(join(directory, 'style.css'), `@import '${frontend}/src/styles/theme.css';\n@import '${frontend}/src/styles/tokens.css';\n@source '${frontend}/src';\n`)
const values = {
  worker_threads: 2,
  custom_hosts_format: 'standard', custom_hosts: '192.0.2.20 printer.example.com printer\n192.0.2.30 nas.example.com nas',
  local_dns: '- addr: 223.5.5.5\n- addr: 119.29.29.29\n- addr: https://doh.pub/dns-query\n  bootstrap: 119.29.29.29:53\n- addr: 180.76.76.76',
  local_strategy: 'round_robin', local_groups: [{ size: 2, concurrent: 2 }, { size: 2, concurrent: 2 }],
  remote_dns: 'https://dns.example.org/long-dns-query-path-to-check-horizontal-scrolling',
  remote_concurrent: 1, remote_ttl: 1, fallback_dns: '', fallback_concurrent: 2,
}
await writeFile(join(directory, 'entry.js'), `
import { createApp, h } from 'vue'
import './style.css'
import Settings from '@/components/generate/OxidnsSettings.vue'
import { agentApi, profileApi, oxidnsApi } from '@/api'
const params = new URLSearchParams(location.search)
document.documentElement.dataset.theme = params.get('theme') || 'light'
document.documentElement.dataset.accent = params.get('accent') || 'clay'
const values = ${JSON.stringify(values)}
const response = data => Promise.resolve({ data })
Object.assign(oxidnsApi, {
  getSettings: () => response({ config_mode: 'native', native_config: JSON.stringify({
    runtime: {worker_threads: 2}, log: {level: 'info', file: 'logs/oxidns.log', rotation: {type: 'daily', max_files: 7}},
    api: {http: {listen: '127.0.0.1:9199'}},
    network: {outbound: {default: 'office', profiles: {office: {resolver: {timeout: '2s', nameservers: [{addr: '192.0.2.53'}]}}}}},
    extension: {note: 'keep', enabled: false, zero: 0},
    plugins: [{tag: 'forward_local', type: 'forward', args: {concurrent: 2, upstreams: [{addr: '223.5.5.5'}, {addr: '119.29.29.29'}]}},
      {tag: 'forward_remote', type: 'forward', args: {concurrent: 1, upstreams: [{addr: 'https://doh.pub/dns-query'}]}},
      {tag: 'filter_edns', type: 'edns_filter', args: {}},
      {tag: 'server_udp', type: 'udp_server', args: {listen: '127.0.0.1:5353', entry: 'sequence_main'}},
      {tag: 'lazy_cache', type: 'cache', args: {size: 2048}},
      {tag: 'sequence_main', type: 'sequence', args: [{exec: '$lazy_cache'}, {exec: '$forward_local'}]},
      {tag: 'private_list', type: 'domain_set', args: {files: ['rules/local.txt']}},
      {tag: 'query_recorder', type: 'query_recorder', args: {path: 'queries.db', retention_days: 7}}],
  }), additional_files: [] }),
  prepareEditor: settings => response({ settings }),
  readCommonSettings: () => response({ values, capabilities: {} }),
  applyNativeSettings: (settings, native_config) => response({ settings: { ...settings, native_config }, values, capabilities: {}, notices: [] }),
  applyCommonSettings: (settings, changes) => response({ settings, values: Object.assign(values, changes), capabilities: {} }),
  validateSettings: () => response({ valid: true, issues: [] }),
})
profileApi.list = () => response([{ id: 'test', name: '家庭网络', is_default: true }])
agentApi.summaries = () => response([{ id: 'dns', name: '客厅网关', status: 'online', profile_id: 'test', service_type: 'oxidns' }])
createApp({ render: () => h(Settings, { open: true, profileId: 'test' }) }).mount('#app')
`)

let server, browser
const errors = []
try {
  server = await createServer({ configFile: false, root: directory, plugins: [vue(), tailwind()],
    resolve: { alias: { '@': join(frontend, 'src') } },
    server: { host: '127.0.0.1', port: 0, fs: { allow: [directory, frontend] } }, logLevel: 'warn' })
  await server.listen()
  const port = server.httpServer.address().port
  browser = await chromium.launch({ headless: true })
  for (const [width, theme, accent] of [[375, 'light', 'clay'], [320, 'dark', 'sky'], [639, 'light', 'kraft'], [640, 'dark', 'clay'], [1360, 'light', 'clay']]) {
    const page = await browser.newPage({ viewport: { width, height: width >= 1024 ? 1024 : 812 }, reducedMotion: 'reduce', locale: 'zh-CN', hasTouch: width < 640 })
    page.setDefaultTimeout(6000)
    page.on('pageerror', error => errors.push(error.message))
    page.on('response', response => { if (response.status() >= 400) errors.push(response.url()) })
    await page.goto(`http://127.0.0.1:${port}/?theme=${theme}&accent=${accent}`)
    const hostsTab = page.getByRole('tab', { name: 'Hosts', exact: true })
    await hostsTab.waitFor({timeout: 30000})
    assert.ok(await hostsTab.evaluate(el => el.getBoundingClientRect().right <= innerWidth))
    if (width < 768) {
      const categories = page.getByRole('button', { name: '全部设置分类' })
      await categories.click()
      await page.getByRole('menuitem', { name: '高级', exact: true }).click()
      const active = page.getByRole('tab', { name: '高级', selected: true })
      await active.waitFor()
      await page.waitForFunction(() => {
        const el = document.querySelector('[role=tab][aria-selected=true][data-value=advanced]') ||
          [...document.querySelectorAll('[role=tab][aria-selected=true]')].find(e => e.textContent === '高级')
        return el && el.getBoundingClientRect().right <= el.parentElement.getBoundingClientRect().right + 1
      })
      await categories.click()
      await page.getByRole('menuitem', { name: 'Hosts', exact: true }).click()
    } else await hostsTab.click()
    const hosts = page.getByRole('region', { name: '自定义 Hosts' })
    await hosts.waitFor()
    assert.equal(await page.locator('#oxi-custom_hosts').inputValue(), '192.0.2.20 printer.example.com printer')
    await page.getByText(/规则检查通过/).first().waitFor()
    await page.mouse.move(0, 0)
    await page.screenshot({ path: join(output, width + '-hosts.png') })
    await hosts.getByRole('button', { name: '添加条目' }).click()
    await hosts.getByLabel('自定义 Hosts第 3 项', { exact: true }).fill('192.0.2.40 tv.example.com')
    if (width < 640) {
      await hosts.getByRole('button', { name: '自定义 Hosts第 3 项操作' }).click()
      await page.getByRole('menuitem', { name: '删除', exact: true }).click()
    } else await hosts.getByRole('button', { name: '删除自定义 Hosts第 3 项' }).click()
    assert.equal(await hosts.locator('input').count(), 2)
    assert.equal(await hosts.evaluate(el => el.scrollWidth <= el.clientWidth), true)
    await page.getByRole('tab', { name: 'DNS 上游' }).click({ timeout: 30000 })
    const button = name => page.getByRole('button', { name, exact: true })
    const menu = name => page.getByRole('menuitem', { name, exact: true })
    const first = page.getByLabel('直连第 1 组第 1 项地址', { exact: true })
    await first.waitFor()
    await page.evaluate(() => document.fonts.ready)
    await page.screenshot({ path: join(output, width + '.png') })
    const check = async () => {
      const layout = await page.evaluate(() => {
        const region = document.querySelector('[aria-label="OxiDNS 常用设置"]')
        return [...region.querySelectorAll('button, input')].filter(el => el.offsetWidth && (
          el.getBoundingClientRect().right > innerWidth + 1 || el.offsetWidth < 44 || el.offsetHeight < 44
        ) && !el.closest('[role="tablist"]')).map(el => [el.getAttribute('aria-label') || el.innerText, el.offsetWidth, el.offsetHeight, el.getBoundingClientRect().right])
      })
      assert.deepEqual(layout, [], 'Check touch targets at ' + width + 'px')
    }
    assert.equal(await page.evaluate(() => document.documentElement.scrollWidth), width)
    const strategy = page.locator('[aria-controls="oxi-strategy-local"]')
    if (width < 640) {
      assert.equal(await first.evaluate(el => getComputedStyle(el).color === getComputedStyle(document.body).color), true)
      await check()
      assert.equal(await strategy.getAttribute('aria-expanded'), 'false')
      assert.match(await strategy.innerText(), /负载均衡 · 按组 · 轮询/)
      await strategy.click()
      await check()
      await page.screenshot({ path: join(output, width + '-strategy.png') })
      await strategy.click()
      await button('直连第 1 组第 1 项上游参数').click()
      await check()
      await page.screenshot({ path: join(output, width + '-expanded.png') })
      await button('直连第 1 组第 1 项上游参数').click()
      await button('直连第 1 组第 1 项操作').click()
      await menu('下移').click()
      assert.equal(await first.inputValue(), '119.29.29.29')
      await button('直连第 1 组第 1 项操作').click()
      await menu('移至第 2 组').click()
      assert.equal(await first.inputValue(), '223.5.5.5')
      await button('直连第 2 组操作').click()
      await menu('编辑 YAML').click()
      await page.getByLabel('直连第 2 组 YAML', { exact: true }).waitFor()
      const yaml = page.getByLabel('直连第 2 组 YAML', { exact: true })
      const valid = await yaml.inputValue()
      await yaml.fill('- addr: [broken')
      await button('条目').click()
      assert.equal(await yaml.inputValue(), '- addr: [broken')
      assert.equal(await button('保存草稿').isDisabled(), true)
      await yaml.fill(valid)
      await button('条目').click()
      await button('直连第 2 组操作').click()
      await menu('合入第 1 组并保留地址').click()
      await first.fill('192.0.2.53')
      await button('直连第 1 组第 2 项操作').click()
      await menu('删除').click()
      assert.equal(await first.inputValue(), '192.0.2.53')
      await page.getByRole('button', { name: /^代理 DNS/ }).click()
      await check()
      await page.getByRole('button', { name: /^备用 DNS/ }).click()
      await check()
      await button('设置内容，当前常用设置').click()
      await menu('附加文件').click()
      await button('设置内容，当前附加文件').click()
      await menu('常用设置').click()
    } else {
      assert.equal(await strategy.count(), 0)
      await button('下移直连第 1 组第 1 项').waitFor()
    }
    if (width < 640) {
      await button('设置内容，当前常用设置').click()
      await menu('完整参数').click()
    } else await button('完整参数').click()
    const panel = page.locator('[aria-label="当前配置分组"]')
    const edit = name => panel.getByRole('button', { name, exact: true })
    await edit('日志').click()
    await edit('全局参数.log.rotation 就地编辑').click()
    const count = page.getByLabel('全局参数.log.rotation.max_files 值', { exact: true })
    assert.equal(await count.inputValue(), '7')
    await page.mouse.move(0, 0)
    await page.screenshot({ path: join(output, width + '-log.png') })
    assert.equal(await panel.evaluate(el => el.scrollWidth <= el.clientWidth), true)
    await count.fill('5')
    await edit('全局参数.log.rotation 就地编辑').click()
    await edit('全局参数.log.rotation 就地编辑').click()
    assert.equal(await count.inputValue(), '5')
    await button('DNS 上游').click()
    await page.getByText(/规则检查通过/).first().waitFor()
    await edit('插件 1.args.upstreams[1] 更多连接参数').click()
    await page.screenshot({ path: join(output, width + '-add.png') })
    assert.equal(await panel.evaluate(el => el.scrollWidth <= el.clientWidth), true)
    await panel.locator('[aria-label="插件 1.args.upstreams[1].bootstrap 值"]').fill('119.29.29.29:53')
    await page.getByText(/规则检查通过/).first().waitFor()
    assert.equal(await page.locator('[role=alert]:visible').count(), 0)
    assert.equal(await panel.evaluate(el => el.scrollWidth <= el.clientWidth), true)
    await page.screenshot({ path: join(output, width + '-full.png') })
    // Reorder, verify the edited address and its parameters move together, then restore.
    const move = async (index, direction) => {
      if (width < 768) {
        await edit('插件 1.args.upstreams[' + index + '] 更多操作').click()
        await menu(direction).click()
      } else await edit('插件 1.args.upstreams ' + direction + '条目 ' + index).click()
    }
    await move(1, '下移')
    assert.equal(await panel.getByLabel('插件 1.args.upstreams[2].bootstrap 值', { exact: true }).inputValue(), '119.29.29.29:53')
    await move(2, '上移')
    await button('特色功能').click()
    await panel.getByText('插件信息与操作', { exact: false }).first().waitFor()
    await page.getByText(/规则检查通过/).first().waitFor()
    await page.screenshot({ path: join(output, width + '-edns.png') })
    const set = async (key, value) => {
      const input = panel.getByLabel(key + ' 值', { exact: true })
      await input.fill(value)
      assert.equal(await input.inputValue(), value)
      assert.equal(await panel.evaluate(el => el.scrollWidth <= el.clientWidth), true, key + ' overflows at ' + width)
    }
    const capture = async name => {
      await page.getByText(/规则检查通过/).first().waitFor()
      await page.mouse.move(0, 0)
      await page.screenshot({ path: join(output, width + '-' + name + '.png') })
    }
    await edit('查询记录').click()
    await set('插件 8.args.retention_days', '10')
    await capture('recorder')
    await button('运行设置').click()
    await edit('管理 API').click()
    await set('全局参数.api.http.listen', '127.0.0.1:9200')
    await edit('全局参数.api.http.webui 添加参数').click()
    await set('全局参数.api.http.webui.root', 'www')
    await capture('api')
    await button('监听服务').click()
    await set('插件 4.args.listen', '127.0.0.1:5354')
    await capture('listener')
    await button('缓存').click()
    await set('插件 5.args.size', '4096')
    await capture('cache')
    await button('分流规则').click()
    await set('插件 6.args[2].exec', '$forward_remote')
    await capture('routing')
    await button('规则资源').click()
    await edit('插件 7.args.files 就地编辑').click()
    await set('插件 7.args.files[1]', 'rules/example.txt')
    await capture('resource')
    await button('网络出站').click()
    await edit('全局参数.network.outbound.profiles.office 就地编辑').click()
    await edit('全局参数.network.outbound.profiles.office.resolver 就地编辑').click()
    await set('全局参数.network.outbound.profiles.office.resolver.timeout', '3s')
    await capture('network')
    await button('扩展配置').click()
    await set('全局参数.extension.note', 'updated')
    await capture('custom')
    if (width < 640) {
      await button('设置内容，当前完整参数').click()
      await menu('YAML').click()
    } else await page.locator('[aria-label="配置编辑方式"]').getByRole('button', { name: 'YAML', exact: true }).click()
    const doc = parse(await page.getByLabel('OxiDNS 完整配置 YAML', { exact: true }).inputValue())
    assert.equal(doc.log.rotation.max_files, 5)
    assert.deepEqual(doc.api.http, { listen: '127.0.0.1:9200', webui: { root: 'www' } })
    assert.deepEqual(doc.extension, {note: 'updated', enabled: false, zero: 0})
    assert.equal(doc.network.outbound.profiles.office.resolver.timeout, '3s')
    assert.deepEqual(doc.plugins.map(plugin => plugin.args), [
      {concurrent: 2, upstreams: [{addr: '223.5.5.5', bootstrap: '119.29.29.29:53'}, {addr: '119.29.29.29'}]},
      {concurrent: 1, upstreams: [{addr: 'https://doh.pub/dns-query'}]},
      {}, {listen: '127.0.0.1:5354', entry: 'sequence_main'}, {size: 4096},
      [{exec: '$lazy_cache'}, {exec: '$forward_remote'}], {files: ['rules/example.txt']}, {path: 'queries.db', retention_days: 10},
    ])
    await page.close()
    console.log('passed', width)
  }
  assert.deepEqual(errors, [])
} finally {
  await browser?.close()
  await server?.close()
  await rm(directory, { recursive: true, force: true })
}
