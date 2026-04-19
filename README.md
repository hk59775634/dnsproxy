# dnsproxy

面向自研 VPN（Fake-IP 分流）的智能 DNS：并行查询 **国内 / 海外** 上游，用 [v2fly/geoip](https://github.com/v2fly/geoip) 的 **`cn.dat`** 判断国内解析是否命中大陆 IP；命中则优选国内结果（`DIRECT_DNS`），否则采用海外结果（`PROXY_DNS`）。可选加载 [v2fly/domain-list-community](https://github.com/v2fly/domain-list-community) 的 **`dlc.dat`** 中 `geosite:cn` 列表，用于映射 JSON 中的 `in_geosite_cn` 标记。

详细需求见 `docs/REQUIREMENTS.md`，架构见 `docs/ARCHITECTURE.md`，与 VPN 进程耦合与启动示例见 `docs/VPN_INTEGRATION.md`。

## 快速开始

```bash
./scripts/download-data.sh
make build
./bin/dnsproxy-linux-amd64 \
  --listen 127.0.0.1:5353 \
  --upstream-cn 180.76.76.76:53 \
  --upstream-os 1.1.1.1:53 \
  --cn-dat ./data/cn.dat \
  --geosite ./data/dlc.dat \
  --fake-ip \
  --control 127.0.0.1:8053
```

测试：

```bash
dig @127.0.0.1 -p 5353 +short A www.baidu.com
curl -s http://127.0.0.1:8053/api/v1/mappings | head
```

## 构建 Linux / Windows（amd64）

```bash
make build
# 输出: bin/dnsproxy-linux-amd64 , bin/dnsproxy-windows-amd64.exe
```

## 命令行参数

| 参数 | 说明 |
|------|------|
| `--listen` | DNS 监听地址（UDP+TCP），默认 `127.0.0.1:5353` |
| `--upstream-cn` | 国内 DNS（UDP），默认 `180.76.76.76:53` |
| `--upstream-os` | 海外 DNS（UDP），默认 `1.1.1.1:53` |
| `--cn-dat` | **必填**，`cn.dat` 路径 |
| `--geosite` | 可选，`dlc.dat` 路径 |
| `--geosite-tag` | geosite 列表名，默认 `cn` |
| `--geosite-boost` | 已加载 geosite 时，域名命中列表且国内上游有 A/AAAA 则优选国内（默认 `true`；`false` 为仅 `cn.dat` 命中） |
| `--timeout` | 单上游超时 |
| `--fake-ip` | 启用 Fake-IP（`198.18.0.2`–`198.19.255.254` 与 ULA IPv6 子集） |
| `--control` | 可选 HTTP 控制面（仅建议 `127.0.0.1:端口`） |
| `--log-level` | `debug|info|warn|error` |

## 许可证

使用第三方数据与库时请遵守各自许可证（`cn.dat` / `dlc.dat` 及 `v2ray-core` 相关组件）。
