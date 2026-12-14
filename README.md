# sgcc-go · 网上国网电费监控（Go 重写）

单二进制 + Docker 部署，arm64 小主机优先。监控 + 交费记录两个页面，
每日 06:25（Asia/Shanghai）QQ 邮箱日报。一个账号绑定多个户号，
登录一次自动同步全部户号。

## 快速开始（Docker）

镜像由 GitHub Actions 构建并推送到 GHCR（arm64/amd64 多架构），
仓库自带 `docker-compose.yml` 直接拉取：

```bash
docker compose up -d
```

更新版本：`docker compose pull && docker compose up -d`。
本地构建：把 compose 里的 `image:` 换成 `build: .` 后
`docker compose up -d --build`。

浏览器打开 `http://<小主机IP>:8080`：

1. **首次设置**：设控制台访问密码，填 QQ 邮箱和 SMTP 授权码。
   - QQ 授权码获取：QQ 邮箱网页版 → 设置 → 账户 → POP3/IMAP/SMTP 服务
     → 开启 SMTP 服务 → 生成授权码（不是 QQ 密码）。
   - 授权码只保存在本机 `data/config.enc`（AES-256-GCM 加密）。
2. **登录**：国网小程序登录接口校验微信 jsCode（pidCode），浏览器
   环境无法直接完成短信登录（实测 0204 获取信息失败）。请用
   ProxyPin 等工具抓包微信「网上国网」小程序打开首页的请求，
   导出 HAR 后在登录页上传导入；HAR 只在本机解析，登录态加密
   保存并自动托管刷新，过期时日报邮件会提醒重新导入。
3. 登录后自动首次同步：户号列表、余额、上期电费、近 12 个月月账单、
   近一年交费记录。

## 功能

- **监控页**：多户号切换；余额/应交、昨日用电、上月用电、年度用电、
  当月总电量、谷/峰电量卡片；近 12 个月电量+电费图；近 30 天日用电
  谷/平/峰/尖堆叠图；立即同步、测试邮件。
- **交费记录页**：按户号分页列表（近一年，增量入库去重）。
- **每日邮件**：06:25 同步后一封汇总全部户号；余额低于阈值（默认
  20 元）或有应交金额时标题加提醒；同步失败/登录过期同样发邮件告警。
- 数据存 SQLite（`data/sgcc.db`），历史无限积累。

## 已知限制（诚实标注）

- **日用电谷/峰分时**：小程序包内没有此接口（官方提示详细数据在
  App 内）。代码已隔离在 `daily_tou.go`，解析字段按 95598 网页端
  （dayElePq/thisVPq/thisNPq/thisPPq/thisTPq）实现并有单元测试，
  但接口尚未用真实登录验证。验证前日图表只展示已积累数据，
  余额/月电量/交费记录不受影响。
- 登录请求中的 `pidCode` 在小程序里是微信 jsCode，本机环境无此值，
  目前传空；是否被服务端接受需首次真实登录确认。

## 本地运行（不用 Docker）

```bash
go build -o sgcc-go .
SGCC_DATA_DIR=./data ./sgcc-go   # http://localhost:8080
```

环境变量：`SGCC_ADDR`（默认 `:8080`）、`SGCC_DATA_DIR`（默认 `./data`）、
`SGCC_PASSPHRASE`（可选，配置加密口令）。

## 安全

- 凭据/token 只存本地加密配置，日志不输出 token/密码/授权码。
- 控制台有访问密码；仍建议只在内网使用，不要直接暴露公网。
