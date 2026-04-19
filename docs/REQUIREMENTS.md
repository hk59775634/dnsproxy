# dnsproxy 开发需求说明

## 1. 背景与目标

为自研 VPN 客户端（masque-go / WireGuard / OpenConnect）提供 **分流场景下的智能 DNS**：在 **Fake-IP 必选** 的前提下，对同一域名并行查询 **国内上游** 与 **海外上游**；若国内上游解析结果中存在 **属于中国大陆的 IP**（依据 [v2fly/geoip](https://github.com/v2fly/geoip) 发布的 `cn.dat`），则 **采用国内解析结果**（优先直连）；否则 **采用海外解析结果**（经 VPN 访问）。目标是在路由器、移动端与桌面端统一部署，使用户访问国内外站点时延迟路径尽量合理。

## 2. 数据源（权威引用）

| 数据 | 来源 | 用途 |
|------|------|------|
| 域名集合（geosite） | [v2fly/domain-list-community](https://github.com/v2fly/domain-list-community) 构建的 `dlc.dat`（release 资产） | 可选：域名分类、日志标签、后续策略扩展（如白名单/灰名单） |
| 大陆 IP 库 | [v2fly/geoip](https://github.com/v2fly/geoip) 的 `cn.dat` | **必选**：判断解析得到的 IP 是否属于中国大陆 CIDR |

下载地址（以各仓库 `releases/latest` 为准）：

- `cn.dat`：`https://github.com/v2fly/geoip/releases/latest/download/cn.dat`
- `dlc.dat`：`https://github.com/v2fly/domain-list-community/releases/latest/download/dlc.dat`

## 3. 功能需求

### 3.1 P0（当前里程碑）

- 监听 **UDP/TCP** DNS（同一端口），可配置绑定地址。
- 配置 **国内 DNS 上游**、**海外 DNS 上游**（UDP `host:port`）。
- 对 **A / AAAA** 查询：对两上游 **并行** 查询，超时可配置。
- 从应答中提取 A/AAAA，使用 **`cn.dat` 构建的 GeoIP 匹配器**：若国内上游结果中 **至少一个 IP 命中大陆 CIDR**，则选用 **国内上游完整应答** 作为优选；否则选用 **海外上游完整应答**。
- **Fake-IP**：对 A/AAAA 返回池中地址，维护 **假地址 →（域名、真实地址列表、TTL、决策标签）** 映射；同一域名在 TTL 内尽量复用同一假地址（IPv4/IPv6 分池）。
- 非 A/AAAA：默认 **转发至海外上游**（可后续改为可配置）。
- 当提供 `dlc.dat` 时，默认启用 **`geosite-boost`**：若域名命中配置的 geosite 列表（默认 `cn`）且国内上游已返回任意 A/AAAA，则 **视为大陆优选**（缓解部分大陆 CDN IP 尚未落入 `cn.dat` 的边界情况）；可用 `--geosite-boost=false` 关闭，回到 **仅 `cn.dat` IP 命中** 的严格模式。
- 命令行参数完整、`-h` 可读；日志可配置级别（建议 stderr）。

### 3.2 P1（后续迭代）

- DoH/DoT 上游、缓存（按上游分桶）、热更新 `cn.dat` / `dlc.dat`。
- 与 VPN 进程 **控制面 API**（本机 HTTP 或 Unix socket）：查询/失效映射、与路由引擎对齐。
- OpenWrt procd 脚本、Android/iOS 随隧道生命周期启停示例。

### 3.3 非目标（当前版本不承诺）

- 保证「任意站点全局最优 CDN」；DNS 仅解决 **直连 vs 隧道** 路径下的 **合理性与一致性**。
- 完整替代 sing-box/clash 的路由引擎。

## 4. 算法规格（与产品描述一致）

对每条 A/AAAA 请求（`qname` 规范化）：

1. `R_cn = Query(upstream_cn)`，`R_os = Query(upstream_os)`（并行，`timeout` 内完成或视为失败）。
2. 从 `R_cn` 提取 IP 集合 `S_cn`。若 `S_cn` 中存在 `ip` 满足 `MatchCN(ip) == true`，则 `decision = DIRECT_DNS`，`chosen = R_cn`。
3. 否则 `decision = PROXY_DNS`，`chosen = R_os`（若海外失败则回退国内或返回 SERVFAIL，行为可配置，默认：**海外失败则回退国内**）。
4. 若启用 Fake-IP：向客户端返回 **池中假地址**，并写入映射：`fake -> {qname, reals from chosen, decision, expiry}`。

## 5. 数据文件校验

- 启动时若指定 `--cn-dat`，文件必须存在且可解析为 V2Ray `GeoIPList` protobuf；解析失败则 **拒绝启动**。
- `dlc.dat` 可选；若指定则解析 `GeoSiteList`，并加载列表名 `cn`（大小写不敏感）用于可选特性或日志（当前实现见 `README`）。

## 6. 交付物

- 本仓库源码与 `README.md`。
- `docs/ARCHITECTURE.md`、`docs/VPN_INTEGRATION.md`（与 VPN 深度耦合与启动方式）。
- Linux / Windows amd64 可执行文件构建命令（见 `Makefile` 或 `scripts/build.sh`）。

## 7. 验收标准（MVP）

- 在提供有效 `cn.dat` 与双上游时，对典型国内域名：决策为 `DIRECT_DNS`；对仅海外可解析优的域名：决策为 `PROXY_DNS`。
- `dig @127.0.0.1 -p <port> +tcp` 与 UDP 均可查询。
- Fake-IP 模式下，控制面可列出当前映射（若启用 `--control`）。
