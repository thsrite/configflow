import { describe, expect, it } from 'vitest'
import { dumpYaml, loadOxidnsYaml, loadYaml } from '@/lib/yamlText'
import baseline from './fixtures/yaml-text-baseline.json'

it.each([
  '0b10', '1_000', '+0x1F', '-0o17', '0o17', '017', '0x1F', '1e3', '.inf',
  'on', 'off', 'yes', 'no', 'y', 'n', 'True', '~', 'null', '2026-01-01',
  '1:20', '=', '<<', '', '8443', '000017',
])('节点和 OxiDNS 保存的字符串 %j 可原样读回', text => {
  const proxy = { type: 'trojan', password: text, 'reality-opts': { 'short-id': text } }
  const config = { api: { http: { auth: { password: text } } } }
  expect(loadYaml(dumpYaml(proxy))).toStrictEqual(proxy)
  expect(loadOxidnsYaml(dumpYaml(config))).toStrictEqual(config)
})

describe.each([
  { name: '普通 YAML', read: loadYaml, cases: baseline.plain },
  { name: 'OxiDNS', read: loadOxidnsYaml, cases: baseline.oxidns },
])('$name', ({ read, cases }) => {
  it.each(Object.entries(cases))('%s 读取和往返保留旧版的字段值', (_name, { input, value }) => {
    const parsed = read(input)
    expect(parsed).toStrictEqual(value)
    expect(read(dumpYaml(parsed))).toStrictEqual(value)
  })

  it.each(['addr: [', 'addr: example.com\naddr: 192.0.2.53'])('拒绝无效 YAML %s', input => {
    expect(() => read(input)).toThrow()
  })

  it('允许同一 DNS 条目被引用超过一百次', () => {
    const input = '- &dns {addr: example.com}\n' + '- *dns\n'.repeat(120)
    expect(read(input)).toEqual(Array(121).fill({ addr: 'example.com' }))
  })
})
