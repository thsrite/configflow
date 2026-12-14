# OxiDNS 原生配置覆盖记录

## 对照基准

- 官方文档：[全局配置](https://oxidns.org/configuration/global/)、[插件总览](https://oxidns.org/plugin-reference/overview/)及各插件字段说明。
- 官方源码：[svenshi/oxidns，acc6155beec9c99bb77e3c792a681a84dcb7cb12](https://github.com/svenshi/oxidns/tree/acc6155beec9c99bb77e3c792a681a84dcb7cb12)。该提交的 Cargo 包版本为 **1.7.1**。
- 对照日期：2026-12-14。
- 字段目录：`frontend/src/lib/oxidnsSchema.ts`，全局与每个插件均带中文说明和官方文档入口。

## 覆盖范围

| 范围 | 数量 | 表达方式 |
| --- | ---: | --- |
| server | 4 | UDP、TCP / DoT、HTTP / DoH / HTTP3、QUIC / DoQ |
| executor | 37 | 编排、转发、缓存、响应处理、观测、系统联动和维护 |
| matcher | 21 | 请求、响应、环境、时间、限速、组合与表达式 |
| provider | 6 | 静态/动态域名、AdGuard、GeoSite、IP、GeoIP |
| 官方插件合计 | **68** | 每种类型都有对应表单字段目录 |
| 插件具名字段路径 | **299** | 包括数组内对象、TLS、缓存、持久地址等嵌套路径 |
| 全局具名字段路径 | **39** | runtime、log、network、api、include；动态 profile 名按通配路径计数 |
| 单个 DNS 上游参数 | **17** | 同一份字段目录供模板上游卡片与完整配置复用 |

字段路径数量包含容器字段，例如 `cache` 和 `cache.enabled` 分别计数；不重复计算数组中的多条实例。数组、字符串及无参数插件本身不算具名字段，但均包含在 68 种插件中。

## 从 1.6.1 升级

[1.7.0 发布说明](https://github.com/svenshi/oxidns/releases/tag/v1.7.0)列出了以下新增功能和行为变化。[1.7.1](https://github.com/svenshi/oxidns/releases/tag/v1.7.1) 沿用相同的 YAML 字段和默认值。旧草稿不会自动补入新字段。先升级目标设备上的 OxiDNS，再启用新功能。

- 在「完整参数 → 分流规则」添加 `load_balance`，可按顺序轮询、等概率随机或按权重随机选择一个执行器。每个 `executors[].exec` 填唯一的执行器标签，不加 `$`。要在失败时切换备用，请另配 `fallback`。
- 在同一分组添加 `has_cname`，也可直接把它写在 `matches` 中。它只检查应答区有没有 CNAME 记录，不需要参数。
- 在「完整参数 → 特色功能」添加 `edns_filter`，并在执行链中用 `$标签` 引用。请求选项依次经过 `policy`、`allowlist` 和 `denylist`。默认在退出时恢复整份请求。要过滤 `ecs_handler` 新添的网段信息，请将过滤器放在它之后。
- 在「完整参数 → 分流规则」选择 Hosts 实例。省略 `format` 时继续按「域名规则 IP」读取。改成 `standard` 后，所有内联条目与文件都要按「IP 主机名 别名」排列，同名主机的地址会合并去重。常用设置会按当前格式提示写法，切换格式不会自动转换文本。
- 「特色功能」中的域名学习可将 `rule_kind` 设为 `registrable_domain`。例如查询 `api.example.co.uk` 会学习 `example.co.uk` 及其子域。公共后缀本身和未知后缀会跳过。
- 「常用设置 → 特色功能 → RouterOS 主机路由」支持 `scope`（1–255）和 `target_scope`（0–255）。两项都可留空。移除后，已有路由保留当前值，新路由采用 RouterOS 默认值。
- **检查备用等待时间。** 省略 `fallback.threshold` 仍默认等待 500 毫秒，明确填 0 现在可立即执行和采用备用结果。旧配置中填了 0 且希望保持原有延迟时，请在「常用设置 → DNS 上游」改为 500。
- `ecs_handler.forward: false` 移除原有 ECS 后，IN 类查询依次尝试固定的 `preset` 和 `send` 提供的客户端地址。其他查询类型不会生成 ECS。
- 缓存先恢复快照再开始服务。已有快照读取失败时，内存缓存仍可用，自动保存会暂停。修复或移走问题文件后，重载或重启可恢复持久化。

## 全局配置

- `runtime.worker_threads`。
- `log.level`、`file`、`rotation.type`、`rotation.max_files`。
- `network.outbound.default`、任意命名 `profiles`，以及 resolver 的 nameservers / dial_addr / ip_version / timeout / proxy、连接代理 socks5。
- `api.http` 的监听、完整 TLS / mTLS、Basic Auth、CORS、WebUI 目录与入口文件。
- `include` 文件列表。包含文件只合并 plugins，相对路径基于声明它的配置文件位置，最多递归八层。
- `plugins` 由插件编辑器管理，保留 tag、type、args 及扩展键。

## 原生值形态与兼容

- 保留 OxiDNS 的数组、对象、字符串和空值形态；例如 sequence 是规则数组，qname / qtype 等 matcher 是参数数组，string_exp 是字符串或分词数组。
- `api.http` 支持监听地址简写；resolver 支持 `system` 或对象，proxy 支持 `none` / `direct` 或对象，sequence.matches 支持字符串或数组。切换值类型和 YAML 时应保持已有值，不隐式覆盖。
- 环境变量占位符也属于原生字符串值，数字/布尔字段可切换类型输入 `${VAR}` 或 `${env:VAR:-default}`。
- 表单展示的默认值只是新增字段的建议；省略与显式设置不是同一含义。尤其关闭 lazy cache 时应删除 `lazy_cache_ttl`，不能生成 `0`。
- 协议、系统联动等能力仍取决于目标 OxiDNS 编译特性、操作系统、权限和外部服务。字段覆盖不代表所有设备都能运行所有插件。
- 核心升级不由字段目录自动执行；部署仍需目标二进制原生校验。源码版本号相同也不能代替特性集与实际行为验证。

## 使用与部署

1. 在配置生成页选择 OxiDNS，打开设置。常用设置、完整参数和 YAML 编辑同一份配置，统一保存。
2. 旧版迁移以原来生效的配置为准；未生效的完整配置草稿另存为可下载备份。原模板选项已合并到常用设置，不再提供独立模板工具；只更新主动修改的字段，未知值与手工插件保留。
3. 「完整参数」左侧按功能分类，右侧编辑当前分组；未配置功能也可直接添加。常用设置直接编辑实际参数，切换视图不重建配置树。点击「添加参数」或「添加自定义实例」，可按名称、参数键或用途搜索，查看说明后点选即添加；每个字段和折叠标题旁仍有小问号说明。
4. 「附加文件」支持文本编辑、文件上传和 YAML 列表。文件按字节保留，UTF-8 和 Base64 均可；单文件 16 MiB、总量 64 MiB、最多 256 个。
5. 相对资源路径需随配置打包；`include` 必须引用附加文件，打包时按官方顺序展开插件。嵌套的 `../` 只允许解析到包内路径，不支持目标机绝对路径或环境变量形式的外部 include。
6. 绝对路径和环境变量形式的证书、规则等资源由目标机器预先提供。运行数据库、缓存与动态域名文件不随配置替换；建议放在 `state/`。
7. 保存后可预览、完整下载，或使用 Agent 暂存校验、激活和回滚。规则选择与执行链由当前配置决定；常用设置直接修改同一草稿，读取实际值。无法安全映射的自定义结构会提示到完整参数编辑。

## 插件目录

| 类型 | 功能 | args 默认形态 | 具名字段路径 |
| --- | --- | --- | ---: |
| `udp_server` | UDP 入口 | object | 2 |
| `tcp_server` | TCP / DoT 入口 | object | 5 |
| `http_server` | HTTP / DoH 入口 | object | 10 |
| `quic_server` | DoQ 入口 | object | 5 |
| `sequence` | 规则执行链 | array | 2 |
| `fallback` | 主备切换 | object | 5 |
| `load_balance` | 负载均衡 | object | 4 |
| `forward` | DNS 转发 | object | 21 |
| `cache` | DNS 缓存 | object | 11 |
| `hosts` | 静态 Hosts | object | 4 |
| `arbitrary` | 静态 DNS 记录 | object | 3 |
| `response` | 构造完整响应 | object | 7 |
| `redirect` | 域名重定向 | object | 2 |
| `client_ip_from_ecs` | 从 ECS 读取来源 | array | 0 |
| `edns_filter` | EDNS 选项过滤 | object | 4 |
| `ecs_handler` | ECS 处理 | object | 5 |
| `forward_edns0opt` | 转发 EDNS0 选项 | object | 1 |
| `ttl` | TTL 改写 | object | 3 |
| `ip_selector` | IP 优选 | object | 16 |
| `prefer_ipv4` | 优先 IPv4 | object | 3 |
| `prefer_ipv6` | 优先 IPv6 | object | 3 |
| `black_hole` | 拦截响应 | object | 3 |
| `drop_resp` | 清空响应 | null | 0 |
| `reverse_lookup` | 反向查询缓存 | object | 3 |
| `query_summary` | 查询摘要 | object | 1 |
| `query_recorder` | 查询记录 | object | 8 |
| `metrics_collector` | 指标收集 | object | 1 |
| `debug_print` | 调试输出 | object | 1 |
| `sleep` | 异步等待 | object | 1 |
| `learn_domain` | 域名学习 | object | 10 |
| `http_request` | HTTP 回调 | object | 17 |
| `script` | 外部命令 | object | 7 |
| `ipset` | Linux ipset | object | 4 |
| `nftset` | Linux nftables | object | 18 |
| `ros_address_list` | RouterOS 地址列表 | object | 23 |
| `ros_route` | RouterOS 路由 | object | 28 |
| `upgrade` | 自动升级 | object | 16 |
| `download` | 文件下载 | object | 9 |
| `reload_provider` | 重新载入规则 | array | 0 |
| `reload` | 重新载入全部配置 | null | 0 |
| `cron` | 定时任务 | object | 6 |
| `qname` | 查询域名 | array | 0 |
| `question` | 完整问题匹配 | array | 0 |
| `qtype` | 查询类型 | array | 0 |
| `qclass` | 查询类别 | array | 0 |
| `client_ip` | 客户端 IP | array | 0 |
| `ptr_ip` | PTR 地址 | array | 0 |
| `resp_ip` | 响应 IP | array | 0 |
| `cname` | CNAME 目标 | array | 0 |
| `rcode` | 响应码 | array | 0 |
| `has_resp` | 已有响应 | null | 0 |
| `has_cname` | 包含 CNAME | null | 0 |
| `has_wanted_ans` | 包含所需记录 | null | 0 |
| `mark` | 上下文标记 | array | 0 |
| `env` | 环境变量 | array | 0 |
| `time` | 时间条件 | object | 6 |
| `random` | 概率匹配 | array | 0 |
| `rate_limiter` | 客户端限速 | object | 4 |
| `string_exp` | 字符串表达式 | string | 0 |
| `any_match` | 任一条件 | array | 0 |
| `_true` | 恒为真 | null | 0 |
| `_false` | 恒为假 | null | 0 |
| `domain_set` | 域名集合 | object | 3 |
| `dynamic_domain_set` | 动态域名集合 | object | 5 |
| `geosite` | GeoSite 数据库 | object | 2 |
| `adguard_rule` | AdGuard 规则 | object | 2 |
| `ip_set` | IP 集合 | object | 3 |
| `geoip` | GeoIP 数据库 | object | 2 |

## 可复现检查

在任务 worktree 根目录运行以下命令，测试由远端服务器执行。

```sh
cf-test frontend tests/oxidns-schema.test.ts tests/oxidns-feature-navigation.test.ts tests/oxidns-common-settings-fields.test.ts
rt -- bash -ec 'cd server && go test -race ./internal/oxidns'
```

前端测试核对固定版本、插件目录、字段路径、导航分组和常用设置。它还会读取 `server/internal/oxidns/schemas/` 下的 `global.json` 和 `plugins.json`，核对前后端插件清单与本版涉及的主要字段。Go 测试覆盖配置校验和编辑。实际部署时还需用目标核心执行 `oxidns check -c <配置文件>`。
