# PLAN：WSLPilot — 剩余工作

> 更新日期：2026-12-11（界面 2.0 与 MyGo 1.0 迁移已实现）
> 本文只放**尚未完成的工作与待决定事项**。已实现的行为、格式与契约都在 `doc/en-us/`，这里不再重复。全部完成后删除本文件。

## 0. 已决定（2026-11-05）

产品名 WSLPilot；许可证 GPL-3.0；首个版本 0.1.0；图标定稿；wpbk 加密为可选项（已实现）；Volume 辅助镜像默认 `alpine:3.20`、
可在设置中更换（已实现）；自动更新密钥已生成（私钥在 GitHub secret 与 MySeriesData/WSLPilotKeys.txt，公钥在 `mygo.json`）。

## 1. 待实机验证

| 项目 | 说明 |
|---|---|
| 终端插件、托盘菜单、通知、计划任务实际触发 | 需要人工在原生窗口中操作一次（0.1.2 已用 `mygo-automation` 在原生窗口检查 Compose、Volume、备份、计划、设置与语言切换，并通过界面完成一次项目备份与 Volume 还原） |
| 应用内更新 | 用已安装的 0.1.1 升级到 0.1.3，验证“安装并重启”与自动安装 |
| 安装包中的窗口 | 原生检查用的是 `go build` 构建；安装后的版本需再看一次 Mica 与标题栏 |
| Windows 11 x64 真机 | CI 已在 x64 上测试与打包；安装、升级尚未在真机验证 |
| 已设为 sparse 的 VHDX 再压缩的效果 | 对照 `--compact` 前后大小 |

## 2. 代码签名（Authenticode）

目前 exe 与安装包未签名：首次运行时 Windows SmartScreen 会提示“未知发布者”，需要用户点“仍要运行”。消除提示需要用可信 CA 颁发的
代码签名证书签名（OV/EV 证书，或 Azure Trusted Signing 之类的云签名服务）；自签名证书不被 SmartScreen 信任，没有意义。
**待用户决定**是否购买证书或使用云签名服务；确定后在 `release.yml` 中加入签名步骤（证书或凭据放 GitHub secret）。
自动更新的完整性已由 MyGo 的 Ed25519 签名保证，不依赖 Authenticode。

## 3. 界面 2.0 与 MyGo 1.0 迁移（0.2.0 已实现）

设计稿已于 2026-12-11 确认（<https://claude.ai/artifact/MMTirYFbdSDBHJXLAA6UTt>，导出在 `design/`）；用户决定基于 `v1.0.0-beta.11` 迁移。
`internal/gui` 已按设计稿重写，行为与规则见 `doc/*/gui.md`、`architecture.md`、`upstream.md`（MyGo 1.0）。剩余：

| 项目 | 说明 |
|---|---|
| 原生窗口补充检查 | 侧边栏后面的 Mica 背景（自动化截图不含背景）、深色外观、Compose / 备份 / 计划页面与各对话框、托盘恢复后的显示；安装包构建。 |
| `MYGO_PARTIAL=0` | 1.0 仍读取该变量；需在托盘放置后重测局部重绘，确认不再需要时删除 `internal/earlyenv` 中的设置。 |
| MyGo 1.0 正式版 | 发布后升级（`go get` 本体与工具、`migrate-ui`、完整验证），并删除 `upstream.md` 中仅属于 beta 的记录（如 `command.Palette` 的未跟踪读取）。 |
| WSL 3.0.5.0 | 本机已更新到 WSL 3.0.5.0（界面提示“比测试过的版本新”）；需重新采集测试数据并运行实机测试后加入已测试列表。 |

## 4. 后续功能

- wpbk 仓库在界面中修改密码（`wpbk.Repo.ChangePassword` 已实现，界面入口未做）。
- M8 原生 Compose：上游发布 `wsl compose` / `wslc compose` 后实现 `compose.Native`，并提供确认后才执行、失败回滚的“迁移 Backend”向导
  （`compose.Migrate` 已实现）。在此之前项目始终使用 builtin。
- 计划卡片：Compose 项目目标显示其包含的目录与 Volume 数量（需要读取项目的 Compose 文件）。
- 计划编辑器：项目的外部 Volume 目前只提示；可加一键“加入计划”（备份对话框已有“单独备份”）。
- 后台代理（`wslpilot-agent`）的通知使用 Windows 显示语言，尚未读取 `settings.json` 的 `language`。
- MyGo 局部重绘问题：向 MyGo 报告（交换链内容丢失后仍按脏矩形提交，见 `doc/en-us/upstream.md`）；上游修复后删除 `internal/earlyenv` 的 `MYGO_PARTIAL=0`。
