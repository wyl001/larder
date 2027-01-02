# Larder

**收藏一切，随手找到。**

Larder 是一个本地优先的桌面资源库：把散落在文件系统、浏览器收藏夹和聊天记录里的文件、文件夹、网页和 Git 仓库收进一个库，用一个搜索框把它们找回来。

[![License](https://img.shields.io/badge/license-Apache--2.0-blue.svg)](LICENSE)
[![Go](https://img.shields.io/badge/go-1.27%2B-00ADD8.svg)](go.mod)

![Larder 列表视图：左侧导航、中间资源列表、右侧详情面板](docs/screenshots/list-light.png)

## 为什么是 Larder

- **收藏引用，而不是复制文件。** 本地资源只记录路径和必要元数据，不移动、不复制、不修改原文件；删除收藏不会删除原文件。
- **本地文件与网络资源同等对待。** 文件、文件夹、网页、Git 仓库、图片、视频放在同一个列表、同一套标签和同一个搜索框里。
- **本地优先。** 单文件 SQLite 数据库，无需账号，离线可用，不扫描硬盘，没有任何遥测。

## 功能

- 六种资源类型：文件、文件夹、网址、Git 仓库、图片、视频
- 快速收藏：全局快捷键呼出独立窗口，收藏链接、选择或拖入本地文件/文件夹后立即返回
- 快速搜索：全局快捷键呼出独立搜索窗口，跨全库搜索，↑↓ 选择，回车直接打开，不改变主窗口的筛选与排序
- 统一搜索：主窗口搜索框在当前视图内按名称、路径、网址、备注筛选，可与类型、集合、标签和排序叠加
- 常用视图：最近访问、最近收藏、失效文件；列表可按添加时间 / 最近访问 / 名称排序
- 多选与批量操作：批量分配标签 / 集合、批量刷新状态、批量移入回收站
- 集合与标签，列表 / 网格两种视图，右侧详情面板
- 删除先进入回收站，可恢复；永久删除需确认或清空回收站，任何删除都不触碰原始文件
- 本地文件失效检查，失效后仍保留记录并可重新定位
- 备份、恢复（替换整个收藏库）、导出与导入 JSON / CSV、导入浏览器书签 HTML
- 保存网址时尝试抓取页面标题与图标，离线或失败时不阻塞保存
- 托盘常驻，关闭主窗口后快捷键仍然可用

![Larder 网格视图（深色）](docs/screenshots/grid-dark.png)

## 平台支持

| 平台 | 状态 |
| --- | --- |
| macOS（Apple Silicon / Intel） | 已验证，可打包为 `.app` / `.dmg` |
| Windows | 已包含平台适配代码，尚未构建验证 |
| Linux | 未支持 |

0.1.1 是早期版本，数据格式与界面仍可能调整。

## 安装

从 [Releases](https://github.com/wyl001/larder/releases/latest) 下载 macOS 安装包。

从源码运行需要 [Go](https://go.dev/dl/) 1.27 或更新版本（`go.mod` 中的工具链会按需自动下载）：

```bash
git clone https://github.com/wyl001/larder.git
cd larder
go tool mygo dev
```

打包成本机应用：

```bash
scripts/package.sh                       # 本机的 .app 与 .dmg
scripts/package.sh -p darwin/universal   # Intel 与 Apple silicon 通用包
```

脚本会先跑 gofmt、`go mod tidy -diff`、`go vet`、单元测试与竞态检查，再调用 `go tool mygo build` 并校验产物。没有配置 Developer ID 时应用是 ad hoc 签名，只能在本机运行；对外分发前需要在 `mygo.json` 里配置 `macos.signingIdentity` 与公证。

## 使用

| 快捷键 | 作用 |
| --- | --- |
| `⌘⇧Space` / `Ctrl+Shift+Space` | 打开快速收藏窗口 |
| `⌘⇧F` / `Ctrl+Shift+F` | 打开快速搜索窗口 |
| `⌘F` / `Ctrl+F` | 聚焦主窗口搜索框 |

数据保存在：

- macOS：`~/Library/Application Support/Larder/`
- Windows：`%APPDATA%\Larder\`

其中 `larder.db` 是收藏库，`ui-state.json` 记录窗口与界面偏好。备份不包含原始文件；恢复会替换整个收藏库。JSON 导出可完整导回（集合、标签及其归属）；CSV 只含资源，缺少的集合与标签归属会在导入结果中说明；浏览器导出的 HTML 书签按标题、地址与文件夹层次导入。导入按引用与现有去重规则合并，复用已有记录时不会覆盖它的名称与备注。

## 开发

```text
main.go             应用装配：窗口、托盘、快捷键、后台打开收藏库
internal/domain     资源、集合、标签与查询的领域模型
internal/store      SQLite 连接、迁移、锁与维护
internal/service    业务规则：收藏、搜索、组织、备份、恢复、导出
internal/ui         原生界面：导航、列表、详情、对话框、快速窗口
internal/platform   文件对话框、打开与定位、托盘图标
internal/perf       测试用的固定数据集
```

```bash
go test ./...            # 单元测试
go test -race ./internal/...
```

界面截图由测试渲染，可随时重新生成。它一次写出浅色/深色的列表与网格四张，README 用的是其中的 `list-light.png` 与 `grid-dark.png`：

```bash
LARDER_SCREENSHOTS=1 LARDER_SCREENSHOTS_DEMO=1 \
LARDER_SCREENSHOT_DIR=/tmp/larder-shots \
go test ./internal/ui -run TestRenderScreenshots
```

## 路线图

- Windows 构建与真机验证
- 英文界面与国际化
- 基于 FTS5 的全文搜索
- 浏览器扩展（收藏网页的快捷入口）

## 参与贡献

欢迎 issue 与 pull request。提交前请确认 `gofmt -l .` 无输出、`go vet ./...` 与 `go test ./...` 通过。较大的改动建议先开 issue 讨论，避免方向不符。

## 许可证

[Apache-2.0](LICENSE)。

第三方组件：界面图标来自 [Lucide](https://lucide.dev)（ISC，见 [internal/ui/icons/LICENSE](internal/ui/icons/LICENSE)），桌面框架为 [MyGo](https://github.com/egoist/mygo)（MIT），数据库为 SQLite（public domain）。
