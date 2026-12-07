<div align="center">

# git-slate

**零真源凭证的推送式部署工具，支持通过 `git slate` 调用**

[![Go](https://img.shields.io/badge/Go-1.22+-00ADD8?logo=go&logoColor=white)](https://go.dev/)
[![Platform](https://img.shields.io/badge/Platform-Windows%20%7C%20macOS%20%7C%20Linux-lightgrey)](#installation)
[![i18n](https://img.shields.io/badge/i18n-%E7%AE%80%E4%BD%93%E4%B8%AD%E6%96%87%20%7C%20English-blue)](#i18n)

简体中文 | [English](docs/quickstart.en.md)

</div>

---

## 为什么做 git-slate？

传统的服务器与隔离内网交付通常存在两种不健康的做法：

| 常见做法 | 核心问题 |
|---|---|
| 手动打包 `scp` 上传 | 同一台机器残留多个拷贝，版本不可确认、回滚困难、多人协作极易覆盖 |
| 在交付机直接 `git clone / remote add` | 交付机残留真源 Token/密钥，一旦失陷攻击者可反向读取甚至篡改公司源码仓库 |

`git-slate` 采用**开发机中转 + 推送式原子部署**：

```mermaid
flowchart LR
    Origin["源码真源 (云效 / GitLab)<br/>仅开发机只读校验 tag"] -->|git fetch| Dev["开发机 (git-slate CLI / Desktop)"]
    Dev -->|"git archive | ssh (ForwardAgent=no)"| Host["交付机 (零 git / 零真源凭证)<br/>仅需 POSIX sh + tar"]
```

## 核心特性

- **交付机零真源凭证、零额外依赖**：交付机不装 `git`、不装 `git-slate`，只需 POSIX `sh` 与 `tar`；绝不外传 `origin` 地址或任何凭证，所有 SSH 强制 `-o ForwardAgent=no`。
- **原子发布与自动回滚**：`git archive` 流式解包至 `releases/<tag>-<sha>/`，支持 `preflight`（切换前检查）、`current` 软链原子切换、`restart` 与 `healthcheck`（失败自动切回上一版本并重启）。
- **多内网可达性一等公民**：操作前并行 5 秒 SSH 探测，清晰区分`可达`、`不可达（灰色跳过，不计失败）`与`认证失败`；切换内网后再次 `release` 自动只补发未覆盖机器；不可达机器展示本地缓存并标注"非实时"。
- **CLI 与桌面 GUI 双发行版**：同仓库、共享纯 Go `core/service` 服务层；工程师用 `git slate <cmd>`，非 CS 同事用桌面版（Wails v2 + Vue 3 + shadcn-vue）。
- **中英双语（`zh-CN` / `en`）**：单一 TOML 文案目录嵌入二进制，CLI 与 GUI 共用，支持 `--lang` / `GIT_SLATE_LANG` / 设置页即时切换。

---

## Installation

### 桌面版

从 Releases 页面下载对应平台安装包（内置独立控制台版 `git-slate` CLI）：
- **Windows**：`git-slate-desktop-*-windows-amd64-setup.exe`（用户级安装至 `%LOCALAPPDATA%`，无需管理员弹窗，可选将 `bin\` 加入用户 PATH）。
- **macOS**：`git-slate-desktop-*-darwin.dmg`（设置页提供一键创建 `~/.local/bin/git-slate` 软链接）。

### 命令行版（CLI）

**Linux / macOS**：
```sh
GIT_SLATE_VERSION=v0.1.0 sh packaging/install.sh
# 内网镜像源：GIT_SLATE_BASE_URL=https://mirror.corp/git-slate GIT_SLATE_VERSION=v0.1.0 sh packaging/install.sh
```

**Windows (PowerShell)**：
```powershell
.\packaging\install.ps1 -Version v0.1.0
```

**从源码构建**：
```sh
go build -o bin/git-slate ./cmd/git-slate
```

---

## Quick Start

### 1. 在项目根目录快速生成 `git-slate.toml`

执行 `git slate init` 自动生成配置模板（提交入仓库、团队共用，**不含任何密钥**，发布打包时自动排除）：

```toml
[environments.prod]
keep_releases = 5
shared_files = [".env"]
required_shared = [".env"]
exclude = ["tests/**", "docs/dev/**"]
preflight = ["node", "scripts/smoke.js"]
install = ["npm", "ci", "--omit=dev"]
restart = ["systemctl", "--user", "restart", "app"]
healthcheck = { cmd = ["curl", "-fsS", "http://127.0.0.1:8080/health"], retries = 10, interval_sec = 3 }

[[environments.prod.targets]]
name = "node-a1"
ssh = "deploy@10.1.0.11"
base = "/srv/app"
group = "web"
network = "site-a"

[[environments.prod.targets]]
name = "node-b1"
ssh = "deploy@10.2.0.11"
base = "/srv/app"
group = "web"
network = "site-b"
```

### 2. 初始化交付机与查看状态

```sh
# 1) 幂等写入受限公钥（默认带 restrict，可选 --from 限制网段）并创建目录
git slate setup-host node-a1 --pubkey ~/.ssh/id_ed25519.pub

# 2) 自检本机环境（Git、SSH、署名、配置与 PATH）
git slate doctor

# 3) 查看环境状态（自动并行探测可达性）
git slate status prod
```

### 3. 发布与回滚

```sh
# 发布已推送至 origin 的 tag 到当前可达的机器（不可达机器自动跳过）
git slate release prod v1.0.0

# 切换到另一个内网后，再次执行自动只补发尚未更新的机器
git slate release prod v1.0.0 --only-pending

# 回滚到上一个保留版本
git slate rollback node-a1

# 只读审计交付机是否存在遗留凭证（脱敏输出，不自动删除）
git slate check-host node-a1
```

---

## 命令速查与退出码

| 命令 | 说明 |
|---|---|
| `git slate init` | 在当前目录快捷生成 `git-slate.toml` 配置模板 |
| `git slate setup-host <target>` | 幂等写入带 `restrict` 的公钥并初始化目录 |
| `git slate release <env> <tag>` | 发布已推至 `origin` 的 tag 到当前可达机器 |
| `git slate status [env]` | 查看实时状态与漂移；不可达展示缓存并标"非实时" |
| `git slate log <target>` | 查看交付机 `.git-slate/history.log` 发布历史 |
| `git slate rollback <target> [<tag>]` | 原子切回上一版或指定保留版本并重启校验 |
| `git slate check-host <target>` | 只读脱敏审计交付机残留凭证 |
| `git slate adopt <target>` | 将旧目录备份为 `.bak-<ts>` 并安全纳入新布局 |
| `git slate doctor` | 自检本机环境与 `git slate` 集成状态 |
| `git slate gui` | 启动桌面版图形界面 |

所有命令支持 `--json`（便于脚本/CI 集成）与 `--lang zh-CN|en`；非交互终端确认操作需显式传入 `--yes`。

| 退出码 | 含义 |
|---|---|
| `0` | 成功（含部分不可达机器被跳过，JSON 单列 `skipped_unreachable`） |
| `2` | 参数、配置或本机环境错误 |
| `3` | 硬检查未通过（工作区不干净、tag 不在 `origin`、未设 git 署名） |
| `4` | 网络或远端错误（含所选机器全部不可达、认证失败、锁冲突） |
| `5` | 无变化（可达机器均已是目标版本） |
| `6` | 切换前失败（`current` 未变，旧版本继续运行） |
| `7` | 切换后失败并已自动回滚 |
| `8` | 回滚失败（最高严重级别，需人工介入） |

---

## 交付机目录布局与安全边界

```text
<base>/
├── releases/<tag>-<sha>/      # 每次发布的解包目录
├── current -> releases/...    # 原子切换软链
├── shared/                    # 运维手工维护的 .env 等持久化文件
└── .git-slate/
    ├── history.log            # 追加式纯文本记录（时间/发布者/动作/tag/sha/结果）
    ├── logs/                  # 目录 0700，日志 0600，忽略 HUP 支持断线续看
    └── lock/                  # mkdir 原子并发锁
```

- **安全边界说明**：
  - `history.log` 中的发布者取自本机 `git config user.name/email`，**自报不防伪**，版本溯源以真源 `origin` tag 为准。
  - 远端构建日志落盘至 `.git-slate/logs/`，可能包含构建脚本自身打印的敏感输出，已通过 `0700`/`0600` 权限与回显脱敏降低风险。
  - 帮助说明：查看命令行帮助请用 `git slate -h` 或 `git slate help <cmd>`（`git slate --help` 会被 Git 转为 `git help slate`；随包附 `git-slate.zh-CN.html` 与 `git-slate.en.html`，绝不写入 Git 安装目录）。

---

## Development

```sh
# 运行全部单元测试、i18n 一致性测试、架构边界测试与 Git 子命令测试
go test ./...

# 生成双语 HTML 帮助
go run ./cmd/git-slate/gendocs

# 构建前端并编译桌面版
cd frontend && pnpm install --frozen-lockfile && pnpm build
cd .. && go build -tags desktop,production -o bin/git-slate-desktop ./cmd/desktop
```
