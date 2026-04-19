# 架构说明

## 1. 模块划分

```
cmd/dnsproxy          # CLI 入口：参数解析、日志、组装各组件
internal/
  geoip/              # 加载 cn.dat，构建 v2ray GeoIPMatcher
  geosite/            # 可选加载 dlc.dat 中 geosite:cn 域名列表
  resolver/           # 并行上游查询、决策 DIRECT vs PROXY、Fake-IP 封装
  server/             # UDP/TCP DNS 服务器（miekg/dns）
  control/            # 可选 HTTP 控制面（映射调试 / 供 VPN 查询）
```

## 2. 请求路径

```mermaid
flowchart LR
  Client[系统/应用 DNS 查询] --> Srv[server: UDP/TCP]
  Srv --> R[resolver]
  R --> UC[upstream CN]
  R --> UO[upstream OS]
  R --> M[geoip cn.dat Matcher]
  R --> F[fakeip 池与映射表]
  Srv --> Client
```

## 3. Fake-IP 与映射

- **IPv4 池**：默认 `198.18.0.0/15`（与常见代理栈兼容；需在 VPN 侧将该段路由进隧道或按产品策略排除）。
- **IPv6 池**：默认 `fc00::/18` 子集内顺序分配（实验性；若与 ULA 冲突可通过参数调整）。
- 映射表键为 **分配的假地址**；值包含 **原始 qname（FQDN 带点）**、**真实 IP 列表**、**决策**、**过期时间**。
- 同一 **(qname, 记录类型 A/AAAA)** 在有效期内复用同一假地址，减少应用层连接缓存抖动。

## 4. 与 geosite（dlc.dat）的关系

- **`cn.dat`**：对国内上游返回的 IP 做大陆 CIDR 判定（主规则）。
- **`dlc.dat` / `geosite:cn`**：匹配前将 DNS 查询名 **去掉末尾点** 再送入索引（与 `domain:` 类规则后缀语义一致）。
- **`geosite-boost`（默认开启，且仅在加载了 geosite 时生效）**：若域名命中 `cn` 列表且国内上游已返回 A/AAAA，则 **视为大陆优选**，避免部分大陆 CDN IP 尚未落入 `cn.dat` 时出现「国内站走错海外解析」的体验问题；可用 `--geosite-boost=false` 回到 **仅 IP 命中** 的严格模式。

## 5. 依赖选型

- **DNS 协议**：`github.com/miekg/dns`。
- **cn.dat / dlc.dat 解析**：`github.com/v2fly/v2ray-core/v5` 的 `routercommon` protobuf + `app/router` 中 `GeoIPMatcher` / `DomainMatcher`（避免自研 protobuf 与树结构重复劳动）。

## 6. 并发与资源

- 每条查询独立 context，受 `--timeout` 约束。
- GeoIP 匹配器只读，无锁查询；映射表使用读写锁或分片（当前：单 RWMutex + map，后续可按 QPS 优化）。
