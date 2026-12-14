#!/usr/bin/env node
// 矮屏桌面紧凑化（Tailwind 变体 short:）在真实页面上的效果：只在「宽度 ≥ 1024、高度 < 900、主要用
// 鼠标或触控板」时收紧大标题、统计大数字和卡片留白；普通桌面、手机、平板触屏不变。
// 在测试服务器的仓库根目录运行（先 cf-test typecheck 准备前端依赖）。启动 Go 面板（独立临时数据目录，
// 合成数据）和 Vite，不接触真实配置或设备：
//   rt -e PLAYWRIGHT_MODULE=<playwright/index.mjs> --back .ci-results/short-screen -- node scripts/tests/short_screen_density_browser.mjs
import assert from 'node:assert/strict'
import { mkdtemp, mkdir, rm, writeFile } from 'node:fs/promises'
import { spawn, execFile } from 'node:child_process'
import { createServer as tcpServer } from 'node:net'
import { tmpdir } from 'node:os'
import { resolve, join } from 'node:path'
import { pathToFileURL } from 'node:url'
import { promisify } from 'node:util'

const root = process.cwd()
const output = resolve(root, '.ci-results/short-screen')
const temporary = await mkdtemp(join(tmpdir(), 'configflow-short-'))
const freePort = () => new Promise((yes, no) => {
  const server = tcpServer()
  server.once('error', no)
  server.listen(0, '127.0.0.1', () => { const { port } = server.address(); server.close(() => yes(port)) })
})

const viewports = [
  { name: 'short-hidpi-laptop', width: 1467, height: 771, scale: 2, touch: false, short: true },
  { name: 'desktop-1080p', width: 1920, height: 960, scale: 1, touch: false, short: false },
  { name: 'desktop-1440x900', width: 1440, height: 900, scale: 1, touch: false, short: false },
  { name: 'ipad-landscape', width: 1180, height: 820, scale: 2, touch: true, short: false },
  { name: 'phone', width: 390, height: 844, scale: 3, touch: true, short: false },
]
const pages = [
  { name: 'dashboard', path: '/dashboard' },
  { name: 'oxidns', path: '/oxidns' },
  { name: 'subscriptions', path: '/subscriptions' },
  { name: 'rule-library', path: '/rule-library' },
]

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
      ADMIN_USERNAME: '', ADMIN_PASSWORD: '', JWT_SECRET_KEY: 'isolated-short-screen-test', CONFIGFLOW_BACKEND_HOST: '127.0.0.1', CONFIGFLOW_BACKEND_PORT: String(apiPort) },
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

  for (const viewport of viewports) {
    const context = await browser.newContext({ viewport: { width: viewport.width, height: viewport.height }, deviceScaleFactor: viewport.scale,
      hasTouch: viewport.touch, isMobile: viewport.touch && viewport.width < 800, colorScheme: 'light', reducedMotion: 'reduce' })
    const page = await context.newPage()
    for (const target of pages) {
      await page.goto(`http://127.0.0.1:${webPort}${target.path}`)
      await page.locator('main h1').first().waitFor({ state: 'attached' })
      await page.waitForTimeout(800)
      const metrics = await page.evaluate(() => {
        const size = el => el ? parseFloat(getComputedStyle(el).fontSize) : null
        const h1 = document.querySelector('main h1')
        const stat = document.querySelector('main .font-display.leading-none')
        const main = document.querySelector('#main-content > div')
        return {
          short: matchMedia('(width >= 1024px) and (height < 900px) and (pointer: fine)').matches,
          pointerFine: matchMedia('(pointer: fine)').matches,
          h1: size(h1), h1Visible: !!h1 && h1.getBoundingClientRect().width > 1,
          stat: size(stat),
          mainPaddingTop: main ? parseFloat(getComputedStyle(main).paddingTop) : null,
          horizontalOverflow: document.documentElement.scrollWidth > innerWidth,
        }
      })
      report.push({ viewport: viewport.name, page: target.name, ...metrics })
      assert.equal(metrics.short, viewport.short, `${viewport.name}: short media match`)
      assert.equal(metrics.horizontalOverflow, false, `${viewport.name}/${target.name}: no horizontal overflow`)
      if (metrics.h1Visible) {
        const expected = viewport.short ? 28 : viewport.width < 640 ? 16 : viewport.width < 768 ? 26 : 34
        assert.equal(metrics.h1, expected, `${viewport.name}/${target.name}: h1 ${metrics.h1}px, want ${expected}px`)
      }
      if (viewport.short) assert.equal(metrics.mainPaddingTop, 16, `${viewport.name}: main padding`)
      await page.screenshot({ path: join(output, `${viewport.name}-${target.name}.png`) })
    }
    await context.close()
  }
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
