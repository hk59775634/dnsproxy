# 与自研 VPN 深度耦合：工作机制与启动命令

## 1. 在整体栈中的位置

自研客户端（masque-go / WG / OpenConnect）在建立隧道后，通常需要：

1. **系统 DNS** 指向本机或隧道内的 DNS 地址（仅 VPN 用户生效）。
2. **Fake-IP 地址段** 在路由表中被导向 **用户态隧道**（由你们的路由/策略模块实现）。
3. 应用在 **connect** 阶段使用假地址时，隧道栈通过 **假→真** 映射还原目标，并选择 **直连** 或 **走 VPN**。

dnsproxy 负责 **(1) 的解析侧** 与 **(3) 的映射来源**；**(2)** 必须由 VPN 客户端与 OS 路由协同完成，dnsproxy 不替代隧道实现。

## 2. 数据流（推荐）

1. 应用发起 DNS 查询 → dnsproxy（Fake-IP 模式返回 `198.18.x.x` 等）。
2. dnsproxy 将 `{fake, domain, realIPs, DIRECT|PROXY}` 写入内存表，并可选暴露到 **控制面 HTTP**。
3. 应用向 `fake` 发起 TCP/UDP 连接 → 内核将流量交给 TUN → VPN 引擎根据 **目的 IP 为假地址** 查表得到 `domain` 与 `realIPs`。
4. VPN 引擎根据 `DIRECT` / `PROXY`：
   - **DIRECT**：用 **真实 IP** 从 **物理出口** 建连（或策略路由的直连表）。
   - **PROXY**：用 **真实 IP** 经 **加密隧道** 建连。

**关键约束**：Fake-IP 段必须在 VPN 产品内 **全局一致**，且与局域网、CGNAT、部分企业 VPN 段 **不重叠**；若冲突需在配置中更换池。

## 3. 控制面 API（供深度耦合）

启用 `--control 127.0.0.1:8053` 后（仅建议绑定回环地址）：

| 方法 | 路径 | 说明 |
|------|------|------|
| GET | `/api/v1/mappings` | JSON：当前假地址映射（脱敏由上层网关负责） |
| GET | `/healthz` | 存活探测 |

生产环境建议：由 VPN 主进程 **反向连接** 或 **Unix socket + 鉴权**，本仓库提供最小 HTTP 实现作为集成参考。

## 4. 启动命令示例

### 4.1 开发者本机（Linux）

```bash
# 准备数据（见 scripts/download-data.sh）
./scripts/download-data.sh

./bin/dnsproxy-linux-amd64 \
  --listen 127.0.0.1:5353 \
  --upstream-cn 223.5.5.5:53 \
  --upstream-os 1.1.1.1:53 \
  --cn-dat ./data/cn.dat \
  --geosite ./data/dlc.dat \
  --geosite-boost \
  --fake-ip \
  --control 127.0.0.1:8053
```

测试：

```bash
dig @127.0.0.1 -p 5353 +short A www.baidu.com
curl -s http://127.0.0.1:8053/api/v1/mappings | head
```

### 4.2 Windows（测试）

```powershell
# 在解压目录，先下载 data 文件到 .\data
.\bin\dnsproxy-windows-amd64.exe `
  --listen 127.0.0.1:5353 `
  --upstream-cn 223.5.5.5:53 `
  --upstream-os 1.1.1.1:53 `
  --cn-dat .\data\cn.dat `
  --geosite .\data\dlc.dat `
  --fake-ip `
  --control 127.0.0.1:8053
```

使用 `nslookup -type=A www.baidu.com 127.0.0.1` 时注意 Windows 默认端口为 53；若使用 5353，需指定 DNS 工具支持的端口（如 `dig` Windows 版）。

### 4.3 OpenWrt（路由器）

- dnsproxy 监听 `127.0.0.1#5353`。
- `dnsmasq` 配置 `server=127.0.0.1#5353`，或 nft/iptables 将 53 重定向至 dnsproxy。
- `cn.dat` / `dlc.dat` 放到 `/etc/dnsproxy/`，由 **热更新脚本** 定期拉取校验 sha256（后续 procd 脚本可收录）。

### 4.4 Android / iOS

- 随 **VPNService / PacketTunnelProvider** 同进程或 sidecar 启动 dnsproxy，监听隧道内地址或 `127.0.0.1`。
- 系统设置 **Private DNS** 若开启可能绕过本地 DNS；产品需在 UI 层说明或检测。

## 5. 与 VPN 主进程集成方式（推荐顺序）

1. **进程内（Go）**：将 `internal/resolver` + `internal/server` 作为 library，由 masque-go 同一进程 `ListenUDP`（耦合最强，延迟最低）。
2. **Sidecar**：VPN 拉起 dnsproxy 子进程，通过 `--control` 或后续 Unix socket 拉映射。
3. **系统服务**：桌面平台注册 service，VPN 仅改路由与 DNS 指向。

## 6. 安全说明

- 控制面默认无鉴权：**禁止暴露到局域网/WAN**。
- 映射接口包含用户访问域名信息，属于敏感数据，日志与导出需符合产品隐私策略。
