// Run through rt on the test server. Real Vue components with documented fixture
// data; no production API, DNS queries, or Agent changes are made by this check.
import assert from 'node:assert/strict'
import { createRequire } from 'node:module'
import { mkdtemp, mkdir, readFile, writeFile, symlink, rm } from 'node:fs/promises'
import { tmpdir } from 'node:os'
import { resolve, join } from 'node:path'

import { spawn, execFile } from 'node:child_process'
import { createServer as tcpServer } from 'node:net'
import { promisify } from 'node:util'

const root = process.cwd()
const frontend = resolve(root, 'frontend')
const require = createRequire(join(frontend, 'package.json'))
const { createServer } = await import(join(frontend, 'node_modules/vite/dist/node/index.js'))
const vue = (await import(join(frontend, 'node_modules/@vitejs/plugin-vue/dist/index.mjs'))).default
const tailwind = (await import(require.resolve('@tailwindcss/vite'))).default
const { chromium } = await import(process.env.CF_PLAYWRIGHT ||
  resolve(process.env.HOME, 'cf-test/browser/node_modules/playwright/index.mjs'))
const directory = await mkdtemp(join(tmpdir(), 'configflow-oxidns-fields-'))
const output = resolve(root, '.ci-results/oxidns-fields')
await mkdir(output, { recursive: true })
await symlink(join(frontend, 'node_modules'), join(directory, 'node_modules'))
await writeFile(join(directory, 'index.html'), '<!doctype html><html lang="zh-CN" data-motion="off"><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>OxiDNS 完整参数</title><div id="app"></div><script type="module" src="/entry.js"></script></html>')
await writeFile(join(directory, 'style.css'), `@import '${frontend}/src/styles/theme.css';\n@import '${frontend}/src/styles/tokens.css';\n@source '${frontend}/src';\n`)
const fixture = JSON.parse(await readFile(join(root, 'scripts/tests/oxidns_fields_generation.json'), 'utf8'))
await writeFile(join(directory, 'entry.js'), `
import { createApp, h } from 'vue'
import './style.css'
import Settings from '@/components/generate/OxidnsSettings.vue'

const params = new URLSearchParams(location.search)
document.documentElement.dataset.theme = params.get('theme') || 'light'
document.documentElement.dataset.accent = params.get('accent') || 'clay'
createApp({ render: () => h(Settings, { open: true, profileId: 'default' }) }).mount('#app')
`)
const freePort = () => new Promise((yes, no) => {
  const server = tcpServer()
  server.once('error', no)
  server.listen(0, '127.0.0.1', () => { const { port } = server.address(); server.close(() => yes(port)) })
})

let server, browser, backend, backendLog = ''
const errors = []
try {
  const binary = join(directory, 'configflow')
  await promisify(execFile)('go', ['build', '-o', binary, './cmd/configflow'], { cwd: resolve(root, 'server'), maxBuffer: 1 << 24 })
  const apiPort = await freePort()
  backend = spawn(binary, [], {
    cwd: resolve(root, 'server'),
    env: { ...process.env, DATA_DIR: join(directory, 'data'), LOG_FILE: join(directory, 'api.log'), LOG_LEVEL: 'WARNING',
      ADMIN_USERNAME: '', ADMIN_PASSWORD: '', JWT_SECRET_KEY: 'isolated-oxidns-fields-test', CONFIGFLOW_BACKEND_HOST: '127.0.0.1', CONFIGFLOW_BACKEND_PORT: String(apiPort) },
    stdio: ['ignore', 'pipe', 'pipe'],
  })
  backend.stdout.on('data', c => { backendLog += c })
  backend.stderr.on('data', c => { backendLog += c })
  for (let i = 0; ; i++) {
    try { if ((await fetch(`http://127.0.0.1:${apiPort}/api/auth/status`)).ok) break } catch {}
    if (i > 150 || backend.exitCode !== null) throw new Error(`backend not ready: ${backendLog}`)
    await new Promise(r => setTimeout(r, 200))
  }
  const api = 'http://127.0.0.1:' + apiPort
  const settingsURL = api + '/api/profiles/default/oxidns/settings'
  server = await createServer({ configFile: false, root: directory, plugins: [vue(), tailwind()],
    resolve: { alias: { '@': join(frontend, 'src') } },
    server: { host: '127.0.0.1', port: 0, proxy: { '/api': { target: api, changeOrigin: true } }, fs: { allow: [directory, frontend] } }, logLevel: 'warn' })
  await server.listen()
  const port = server.httpServer.address().port
  browser = await chromium.launch({ headless: true })
  for (const [width, theme, accent] of [[375, 'light', 'clay'], [320, 'dark', 'sky'], [639, 'light', 'kraft'], [640, 'dark', 'clay'], [1360, 'light', 'clay']]) {
    const initial = await fetch(settingsURL, {
      method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(fixture.before),
    })
    assert.equal(initial.status, 200)
    const page = await browser.newPage({ viewport: { width, height: width >= 1024 ? 1024 : 812 }, reducedMotion: 'reduce', locale: 'zh-CN', hasTouch: width < 640 })
    page.setDefaultTimeout(6000)
    page.on('pageerror', error => errors.push(error.message))
    page.on('response', response => { if (response.status() >= 400) errors.push(response.url()) })
    await page.goto(`http://127.0.0.1:${port}/?theme=${theme}&accent=${accent}`)
    const button = name => page.getByRole('button', { name, exact: true })
    const field = path => page.locator('[data-oxi-field="' + path + '"] [data-oxi-input]:visible')
    const local = 'plugins.0.args.upstreams.0.bootstrap'
    const remote = 'plugins.1.args.upstreams.1.dial_addr'
    const first = 'plugins.0.args.concurrent'
    const second = 'plugins.1.args.concurrent'
    const search = page.getByLabel('搜索全部参数', { exact: true })
    async function openMode(name) {
      if (width < 640) {
        await page.getByRole('button', { name: /^设置内容，当前/ }).click()
        await page.getByRole('menuitem', { name, exact: true }).click()
      } else await page.locator('[aria-label="配置编辑方式"]').getByRole('button', { name, exact: true }).click()
    }
    async function shot(name) {
      await page.getByText(/规则检查通过/).first().waitFor()
      await page.evaluate(() => document.fonts.ready)
      await page.mouse.move(0, 0)
      await page.screenshot({ path: join(output, width + '-' + name + '.png') })
      const metrics = await page.evaluate(() => {
        const rects = [...document.querySelectorAll('[data-oxi-input]')].filter(el => el.getClientRects().length).map(el => el.getBoundingClientRect())
        return { width: document.documentElement.scrollWidth,
          overflow: rects.filter(rect => rect.right > innerWidth + 1 || rect.left < -1 || rect.width < 44 || rect.height < 35).length }
      })
      assert.deepEqual(metrics, { width, overflow: 0 })
    }
    try {
      await page.getByRole('tab', { name: 'DNS 上游' }).waitFor({ timeout: 30000 })
      await openMode('完整参数')
      await button('DNS 上游').click()
      await shot('form')
      assert.equal(await field(local).inputValue(), '192.0.2.1:53')
      // Touch an omitted setting then cancel it. Neither action may change a sibling.
      const extra = 'plugins.0.args.upstreams.0.dial_addr'
      await field(extra).fill('192.0.2.42')
      await page.locator('[data-oxi-field="' + extra + '"] button[title^="移除设置"]').click()
      assert.equal(await field(extra).inputValue(), '')
      assert.equal(await field(local).inputValue(), '192.0.2.1:53')
      await page.locator('[data-oxi-field="' + local + '"] button[title^="移除设置"]').click()
      await page.getByText(/规则检查通过/).first().waitFor()
      await openMode('YAML')
      const yaml = page.getByLabel('OxiDNS 完整配置 YAML', { exact: true })
      const removed = await yaml.inputValue()
      assert.doesNotMatch(removed, /\bbootstrap:/)
      assert.match(removed, /bootstrap_version:/)
      const rendered = await fetch(api + '/api/profiles/default/oxidns/render', {
        method: 'POST', headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ settings: { ...fixture.before, native_config: removed } }),
      })
      assert.equal(rendered.status, 200)
      const { config } = await rendered.json()
      assert.doesNotMatch(config, /\bbootstrap:/)
      assert.match(config, /bootstrap_version:/)
      await openMode('常用设置')
      await page.getByRole('tab', { name: 'DNS 上游' }).click()
      await page.getByRole('button', { name: /直连.*第 1 项上游参数/ }).first().click()
      const common = page.locator('input[aria-label*="直连"][aria-label$="项 bootstrap"]').first()
      assert.equal(await common.inputValue(), '')
      await openMode('完整参数')
      await button('DNS 上游').click()
      await field(local).fill(fixture.edits[local])
      await page.getByText(/规则检查通过/).first().waitFor()
      await search.fill('引导 DNS')
      assert.equal(await field(local).inputValue(), fixture.edits[local])
      assert.equal(await page.locator('[aria-label="参数搜索结果"] [data-oxi-input]').count(), 4)
      await shot('compare')
      await search.fill('并发数')
      await field(first).fill(String(fixture.edits[first]))
      await field(second).fill(String(fixture.edits[second]))
      await search.fill('连接 IP')
      await field(remote).fill(fixture.edits[remote])
      await shot('search')
      await search.fill('log.rotation.max_files')
      await field('log.rotation.max_files').fill(String(fixture.edits['log.rotation.max_files']))
      await page.getByText(/规则检查通过/).first().waitFor()
      await openMode('常用设置')
      await page.getByRole('tab', { name: 'DNS 上游' }).click()
      if (!(await common.isVisible())) await page.getByRole('button', { name: /直连.*第 1 项上游参数/ }).first().click()
      assert.equal(await common.inputValue(), fixture.edits[local])
      const saved = page.waitForResponse(res => res.url().endsWith('/oxidns/settings') && res.request().method() === 'POST')
      await button('保存草稿').click()
      const response = await saved
      assert.equal(response.status(), 200)
      const after = response.request().postDataJSON()
      const stored = await (await fetch(settingsURL)).json()
      assert.equal(stored.native_config, after.native_config)
      await writeFile(join(output, 'browser-settings.json'), JSON.stringify({ before: fixture.before, after }))
      console.log('verified browser save', width, theme)
    } catch (error) {
      await page.screenshot({ path: join(output, 'error.png') })
      console.log((await page.locator('body').innerText()).slice(0, 500), errors)
      throw error
    }
    await page.close()
  }
  assert.deepEqual(errors, [])
} finally {
  await browser?.close()
  await server?.close()
  if (backend && backend.exitCode === null) {
    const exited = new Promise(r => backend.once('exit', r))
    backend.kill()
    await exited
  }
  await rm(directory, { recursive: true, force: true })
}
