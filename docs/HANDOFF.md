# dragfm-gui 交接文档（最初需求与诚实完成度）

> 更新日期：2026-12-25  
> 当前分支：`fix/issue-3-acceptance`（[PR #4](https://github.com/lovitus/dragfm-gui/pull/4) 保持 open draft，未合并、未发布；应用代码与 `61484c4b1a88aeabf4f4404fffcccdedabdce5fa` 一致，本批仅经用户确认将 macOS arm64 hosted runner 从 `macos-15` 切换至 `macos-26` 并合入本文档与游标更新）  
> 当前交付范围：**仅 macOS arm64**（其他平台/架构按用户决策延期，待用户确认 macOS arm64 可用后再启动构建与发布）。原 `dragfm` TUI 保留，旧 Fyne 原型保留但非主线。

---

## 一、当前核心状态与推进进度

1. **代码与受控验证无缺陷**：候选 `61484c4` 在 2026-12-22 至 2026-12-25 期间的 6 次 GitHub-hosted 运行中，所有代码测试、真实 OpenSSH 集成、macOS arm64 构建与原生窗口验收以及单平台打包均 **零代码失败**：
   - [51014504868](https://github.com/lovitus/dragfm-gui/actions/runs/51014504868)（PR 事件）：完成 `0db4ba6` 旧版对照红→绿（命中 `COMMAND_BLOCKED_BY_REFRESH` 与 `TASK_LABEL_HIDDEN`）以及 `source`、`test`、三组 `ssh`。
   - [51528530436](https://github.com/lovitus/dragfm-gui/actions/runs/51528530436)、[51540977574](https://github.com/lovitus/dragfm-gui/actions/runs/51540977574)、[51552742116](https://github.com/lovitus/dragfm-gui/actions/runs/51552742116)（均为 `workflow_dispatch` attempt 1）：**7/8 作业全部通过**（`source`、`test`、`ssh-core`、`ssh-protected`、`ssh-transports`、`build-macos-arm64`、`package-macos-candidate`）。
   - 已从 `51540977574` 拉取完整 candidate bundle 并核验：`SHA256SUMS` 5/5 OK、`PROVENANCE.json` 一致、`source_sha256`=`3c08d1ee357f4d90e770a0c11a1b20fe2563cee1525e47cc2030b57067576714`、解包二进制 `dragfm-gui`（Mach-O 64-bit arm64、`codesign --verify --verbose=2` 通过、ad-hoc 签名）SHA-256=`c7d14fa8be77bba1de92276c9b6dc20385aad771ccec2dc3865901d7550a5979`。
   - 已对该解包成品完成**两阶段本机隔离交互验收**（11 + 6 项全部通过）及 hosted 截图目视核查。
2. **Runner 迁移处理**：由于 `macos-15` 标准池连续 6 次运行（`51528530436`、`51540977574`、`51548064300`、`51552742116`、`51560610656`、`51706563653`）均在排队满 15 分钟后 0 步取消，经用户确认，已将 macOS arm64 hosted runner 切换至 GitHub 当前主力免费池 **`macos-26`**，正在获取同一次 run、同一 attempt（attempt 1）的全 8 项收据（含 `PACKAGED_ACCEPTANCE.json`）。

---

## 二、最初需求与诚实完成度总账（对应 `USER_REQUIREMENTS.md` 与 Issue #3 A–P）

> 状态口径说明：
> - **受控已验**：已有对应源码实现、GitHub-hosted 回归/原生/真实 SSH 证据与本机隔离解包验收（不含用户真实私有网络现场）。
> - **部分受控 / 有明确边界**：主链路已实现并通过受控验证，但存在明确记录的技术边界或未验条件。
> - **外部阻塞 / 尚未闭环**：受外部基础设施、用户真实环境或延期范围限制，尚未完成最终验收。

| 编号 | 最初用户需求摘要 | 诚实完成度 | 已核实证据（`61484c4` / 受控） | 尚未验证 / 明确边界 |
|---|---|---|---|---|
| **A** | 双端点文件浏览：类 `ls -allt`（隐藏项、权限、大小、修改时间、最新优先）、大目录滚动、可局部编辑路径框、本机/SSH 切换 | **受控已验** | Hosted `build-macos-arm64`（27 项含 192 项大目录左右各 7 次真实 OS 滚轮、深处元数据/单选/双击/返回复位、OS 局部路径选区替换、mtime 排序）；本机隔离验收复核隐藏文件权限/大小/时间与双向导航。 | 历史外盘目录偶发底层 `open` 卡住的 OS 存储层根因仍未知（已改子进程隔离与超时恢复，记于 `postponed-tasks.md`）。 |
| **B** | 拖放目录与空白目标、复制/移动/取消、同名覆盖与目录合并、绝对路径解析、防整页误选 | **受控已验** | Hosted `build-macos-arm64` 真实 OS 拖拽至具体目录与空白区、同名覆盖取消与确认、目录合并保留既有文件/符号链接/权限/mtime、防整页选中；本机隔离验收复核目录高亮、冲突取消、未打开子目录复制及 SHA-256。 | 用户真实远程多跳大目录生产数据未现场试用。 |
| **C** | 无选中 `Backspace` 返回上级、`d` 删除、`h` SHA-256、输入/终端原始按键语义、三主题切换、清晰布局与第三栏可达 | **受控已验（含 1 项延期微调）** | Hosted `build-macos-arm64` 真实 OS 无选中 Backspace（含 Edit 菜单路由）、`d`/`h`、`Ctrl+Shift+T` 三主题截图、1080×680 最小窗口终端边界与第三栏左缘命中/点击；本机隔离验收复核 Backspace/`h`/`d`。 | 窄窗口下右栏 `.terminal-title` 标题存在 `>_ SheNative SSH` 轻微文字拥挤（已记录在 `postponed-tasks.md`，正文与第三栏无遮挡，未为此另起微提交）。 |
| **D** | 每栏持久登录 PTY（默认/指定 Shell、用户登录环境）、Shell↔文件栏 cwd 双向同步、命令/删除/传输后刷新、无残留提示符与编辑中拒绝注入 | **部分受控 / 有明确边界** | Hosted `build-macos-arm64`（Apple Bash profile/登录态、消失目录拒绝恢复与下一命令刷新、编辑中拒绝 `cd` 并一次执行原命令后恢复）；本机隔离验收（macOS zsh 登录配置、8 次连续导航零 `cd`/内部标记残留且末行完整 `NATIVE>`、160 字符长行分 3 行 cleanly 折行不越界、编辑中切路径弹出 `460×23px` `.terminal-error` 横幅且原命令只跑一次并恢复文件栏）；标准 GNU Bash 6 格真实登录对照与 fish PTY 回归通过。 | Apple 自带 `/bin/bash` 3.2 原生 login/logout 语义边界仍明示未完全等价（见 `postponed-tasks.md`）；任意用户自定义复杂 Shell 插件/提示符不可能由固定夹具穷尽。 |
| **E** | 全局单 worker、Running/Output/Pending/History 可见、取消、结构化脱敏短标题、详情与取消分离、重启恢复脱敏 History 不恢复 Pending、后台刷新期间同目录允许连续提交命令 | **受控已验** | `51014504868` 旧版对照命中 `COMMAND_BLOCKED_BY_REFRESH` 与 `TASK_LABEL_HIDDEN`；前端 117 项、Go 423 / race 422、SSH 取消延迟与队列回归通过；hosted 截图核验 Running/Pending/History 文件名无截断；本机隔离验收实测 Pending 短标题无截断且点击详情不取消任务、传输完成触发自动刷新期间立即提交连续命令成功受理并合并显示新文件、取消交接与进程重启恢复历史（Pending 为空）。 | 真实多跳高延迟生产网络下的长命令持续流式输出与中断体验待用户现场确认。 |
| **F** | 单一无空行 Markdown、物理行号、不软换行、`#主机`/`#私钥`/`#socks池`、多跳整串为端点、`--keys` 逗号定位引用 vault 私钥、SOCKS 格式 | **受控已验** | Hosted `build-macos-arm64` CodeMirror 物理行号、密码默认遮罩/显隐切换、脏草稿关闭保护、去空行保存与重连；本机隔离验收验证 `whiteSpace === 'pre'`（无软换行）、物理行号、遮罩切换与严格保存；Go 配置往返与语法回归覆盖多跳 `--keys` 与 SOCKS 特殊字符。 | — |
| **G** | 配置编辑可靠性（删字段即清除、改名/重排 ID 不串、改配置清缓存）、普通/root/sudo/私钥口令/指纹/默认路由、池管理与低暴露成功缓存 | **受控已验** | Hosted `build-macos-arm64` 与本机隔离验收核对连接页状态区分（`暂不作为跳板`、`仅端点，不用作跳板`、`本次已登录，可作为跳板候选`）且不主动扫描主机；`ssh-transports`（82 项）与 Go 单元/竞态回归覆盖编辑失效、缓存优先与失效重探。 | 用户真实多主机池与跳板拓扑待现场验收。 |
| **H** | 每次启动主密码、首次确认+明文 hint、Argon2id + XChaCha20-Poly1305、原子写入与当前用户权限、程序旁优先/系统回退、锁定与按选择保存凭据 | **受控已验** | Hosted `NORMAL_STARTUP_VAULT`（7 项，普通无参数启动覆盖相邻优先、系统回退、错误密码、手动锁定与重启）与 vault 密文不含明文凭据校验；本机隔离验收复核密文不含主密码与两阶段重启。 | 便携路径在用户自定义只读目录/外接卷权限下的实机行为建议用户首测时备份现有 vault 后确认。 |
| **I** | 预检（绝对路径/冲突/空间/源快照/工具/架构）、同机判定（machine-id/指纹/身份歧义保守跨机）与同机 `cp`/`mv` | **受控已验** | `ssh-core`（104 项）含 `TestHostedClonedMachineIDCannotRedirectCopyOrMove`、`TestHostedSameSSHDChrootsCannotRedirectMove` 等；Go 预检与同机回归通过。 | 非受控异构远端发行版/受限环境待现场观察。 |
| **J** | 直接跨机 4 方向×权限（源普通推/目标普通拉/源提权推/目标提权拉）、`rsync`→FlySSH SCP→加密流→`tar+ncat`、随机高端口、私网明文判断与风险确认、免密→会话→保存密码 | **受控已验** | `ssh-transports` 48 格真实 OpenSSH 传输矩阵 + `ssh-protected`（18 项，含双端受保护、显式 root 私钥、scoped sudo）+ `build-macos-arm64` 本机受保护目录 scoped sudo 下载与拒绝提权保源。 | 用户实际私有服务器防火墙/NAT/sudoers 策略未现场验收。 |
| **K** | SOCKS 池实际发起端 3 次 TCP 探测中位排序；SSH 跳板池真实握手、成功主机对缓存优先且失效重探 | **受控已验** | `ssh-transports` 覆盖认证 SOCKS 与 SSH 跳板 4×2×2 矩阵、`TestHostedReviewedRouteFailureRecovery`（6 项真实 iptables 阻断回退）、`TestHostedReviewedFailedRelayCacheReprobes`（3 项缓存失效重探）。 | 用户真实外网 SOCKS/多跳跳板链路未现场验收。 |
| **L** | 官方 Hans v1.7.0 release 二进制、单端高权 server + userspace SOCKS client、随机网段/强口令/固定指纹/require-v5、角色反转与首次影响确认 | **受控已验** | `ssh-transports` 覆盖 `TestHostedReviewedHansRolesAndMethods`（2 角色 × 4 方法 = 8 项真实 TCP 数据面），构建脚本固定官方 v1.7.0 校验和。 | 真实跨公网 ICMP 策略与内核防火墙环境未现场验收。 |
| **M** | 最终控制机有界内存流中转（禁止落盘）、目标同目录随机 partial/fsync/rename、目录逐项保留链接/权限/mtime/高权所有权 | **部分受控 / 明确未验 OS I/O 追踪** | 实现采用 `Source.Open` → 256 KiB 有界缓冲 → `Destination.CreateAtomic`；双保护队列、目录合并、取消与内容 SHA 已在 hosted 与本机验证。 | **控制机进程级 OS I/O 零暂存追踪明确未验**（见 `postponed-tasks.md`）；未注册普通工具 partial 的跨重启自动回收已延期。 |
| **N** | 跨机移动逐文件 SHA-256 与目录清单核对、源未变才删源、失败明确“已复制未移动”、取消与合法所有权标记资源清理 | **受控已验** | `ssh-core` 与 `build-macos-arm64` 覆盖源变化保源、同步失败保源、移动哈希门禁、5 秒取消上限、目录 `flock` 与合法标记清理；`postponed-tasks.md` 保留多重异常收尾 P3 延期说明。 | 真实断网/主机掉电场景无法保证立即远端清理（按设计仅回收具合法所有权标记资源）。 |
| **O** | 内嵌四种 Linux agent/官方 Hans（amd64/arm64/386/armv7）、版本化加密 stdin 凭据协议、SFTP 禁用时 POSIX 安全回退、复用 FlySSH 并保持 CLI 兼容 | **受控已验（多架构实机未穷举）** | `FLYSSH_COMPATIBILITY.json`（27 项全过）；构建脚本嵌入 4 架构产物；`ssh-core` 覆盖 SFTP/POSIX 回退、指纹变化阻断与 helper 生命周期。 | Linux 4 种目标 CPU 架构的真实异构物理机运行未逐一穷举（hosted SSH 集成在 x86_64 Linux 容器执行）。 |
| **P** | 当前 macOS arm64 单文件成品、`SHA256SUMS`、GPLv3/FlySSH/Hans 源码许可与可复现 workflow；其余平台用户确认后再发布 | **外部阻塞（待同 run 第 8 项收口）** | `51540977574`（7/8）已产出并核验完整 macOS arm64 候选包、源码归档、许可证、5/5 `SHA256SUMS`、Mach-O arm64、ad-hoc `codesign` 与本机隔离验收。 | **唯一技术阻塞**：GitHub-hosted `macos-15` 容量受限导致同 run/同 attempt 的第 8 项 `verify-packaged-macos-candidate`（`PACKAGED_ACCEPTANCE.json`）尚未取得；另未配置 Apple Developer ID 签名/公证；其余 5 平台按用户要求暂不构建。 |

---

## 三、已核验产物与证据索引

- **候选源码**：commit `61484c4b1a88aeabf4f4404fffcccdedabdce5fa` · tree `14f5fd53e479e74f0b6f3f046ee3fd65cd696816`
- **外盘已核验候选包（来自 7/8 运行 `51540977574`，待 8/8 同 attempt 成品替换）**：
  - 批次目录：`dragfm-gui/issue3-61484c4-run51540977574/`
  - `dragfm-gui-source.tar.gz` SHA-256：`3c08d1ee357f4d90e770a0c11a1b20fe2563cee1525e47cc2030b57067576714`
  - 解包可执行文件 `unpacked/dragfm-gui/dragfm-gui` SHA-256：`c7d14fa8be77bba1de92276c9b6dc20385aad771ccec2dc3865901d7550a5979`（Mach-O 64-bit arm64，`codesign --verify --verbose=2` 通过）
  - Hosted 原生截图与证据：`native-evidence/`（已目视核查 `running-and-pending.png`、`history-and-terminal.png`、`theme-light.png`、`theme-dark.png`、`restore-window.png`）
- **私有目录证据（严禁提交至 Git）**：
  - 5 次运行的 `run-{51528530436,51540977574,51548064300,51552742116,51560610656}-status.json` 及对应取消 job 的 `*-annotations.json`
  - 本机双阶段隔离交互验收汇总：`.dragfm-native-61484c4-8xzlg0lv/evidence/SUMMARY.json`（Phase 1：11/11；Phase 2：6/6；文件系统与密文核对通过）

---

## 四、唯一下一步（解除阻塞后）

1. 在 GitHub-hosted `macos-15` runner 池错峰时段，基于同一分支提交 `61484c4` 重新触发一次完整 `validate-and-build`（`package_macos_candidate=true`）：
   ```sh
   gh workflow run build.yml --ref fix/issue-3-acceptance -f package_macos_candidate=true
   ```
2. 取得**同一次 run、同一 attempt（attempt 1）全部 8 项成功**后，下载该 run 的 `dragfm-gui-macos-arm64-candidate-bundle` 与 `dragfm-gui-macos-arm64-packaged-acceptance` 至外盘，核对 `PROVENANCE.json`、`SHA256SUMS`、`PACKAGED_ACCEPTANCE.json`、二进制 SHA-256、Mach-O arm64 与 `codesign`，并用该次解包成品复跑一次本机双阶段隔离验收脚本。
3. 完成后由用户在真实 macOS arm64 环境及目标 SSH 网络上试用反馈；经用户明确确认后，再决定是否合并 PR #4、构建其余平台或发布 release。
