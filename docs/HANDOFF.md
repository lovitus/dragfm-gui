# dragfm-gui 交接文档（最初需求与诚实完成度）

> 更新日期：2026-12-25  
> 当前已闭环候选：`c492dfe169a30694bbdd1f7c6c70d6a150406a50`（tree `321de7e4c8ea0266c7bd87b8bd42067a6d526a86`，分支 `fix/issue-3-acceptance`，[PR #4](https://github.com/lovitus/dragfm-gui/pull/4) 保持 open draft，未合并、未发布）  
> 当前交付范围：**仅 macOS arm64**（其他平台/架构按用户决策延期，待用户确认 macOS arm64 可用后再启动构建与发布）。原 `dragfm` TUI 保留，旧 Fyne 原型保留但非主线。

---

## 一、macOS arm64 同次运行同尝试闭环摘要

1. **完整 8/8 同次 run、同 attempt（attempt 1）通过**：
   - GitHub-hosted 运行 **[51753098651](https://github.com/lovitus/dragfm-gui/actions/runs/51753098651)**（`workflow_dispatch`，`attempt 1`，macOS arm64 使用 `macos-26`）：
     - `source`、`test`、`ssh / ssh-core`、`ssh / ssh-protected`、`ssh / ssh-transports`、`build-macos-arm64`、`package-macos-candidate`、`verify-packaged-macos-candidate` **全部 8 项 `success`**。
   - **前置红→绿记录完整保留**：
     - [51014504868](https://github.com/lovitus/dragfm-gui/actions/runs/51014504868) 记录 `0db4ba6` 撤回对照命中 `COMMAND_BLOCKED_BY_REFRESH` 与 `TASK_LABEL_HIDDEN`；
     - [51721153121](https://github.com/lovitus/dragfm-gui/actions/runs/51721153121)（`aff8995`）在 `macos-26` 暴露激活前空焦点 `AX -25212`（`kAXErrorNoValue`），`c492dfe` 仅放宽激活前预检（保留激活后严格焦点门禁），随后 [51748376640](https://github.com/lovitus/dragfm-gui/actions/runs/51748376640) 与 [51753098651](https://github.com/lovitus/dragfm-gui/actions/runs/51753098651) 均在 `macos-26` 完整通过。
     - 相比 `61484c4`，`c492dfe` 产品应用代码无改动，仅包含 `macos-26` runner 迁移、hosted 夹具兼容修复及交接文档。
2. **外盘成品与收据逐字节一致核验（`51753098651`）**：
   - `SHA256SUMS` **5/5 OK**；固定清单 SHA-256：`2f9576cec2d2626610a7fab0c91796594d024ef6308f7a2ebf6c4d226bbbb088`（与 `PACKAGED_ACCEPTANCE.json` 的 `verified_manifest_sha256` 完全一致）。
   - `PROVENANCE.json` 与 `PACKAGED_ACCEPTANCE.json` 均绑定 `commit=c492dfe169a30694bbdd1f7c6c70d6a150406a50`、`tree=321de7e4c8ea0266c7bd87b8bd42067a6d526a86`、`run=51753098651`、`attempt=1`。
   - `dragfm-gui-source.tar.gz` SHA-256：`71687e215bfe14e673363923c0d5c67f800efc3be4cbb9667b0c0eda32530f12`；
   - `dragfm-gui-darwin-arm64.tar.gz` SHA-256：`57b3ca5b7f1012ab2d7ca41c319bf2ad8b1d4e39c538f02e9f0e8ed02ca42d2f`；
   - 解包可执行文件 `unpacked/dragfm-gui/dragfm-gui` SHA-256：`16f0e4414bf751f2deb014c9bbf10a56e8086dca9b9ae9b88764d963482d420d`（与 `PROVENANCE.json`、`PACKAGED_ACCEPTANCE.json`、`native-evidence/BINARY_SHA256.txt` 四处完全一致），`Mach-O 64-bit executable arm64`，`codesign --verify --verbose=2` 通过（ad-hoc 签名）；5 个许可证/说明文件齐全。
   - `VALIDATION.json`：`npm_vulnerabilities: 0`、Go unit `423` / race `422`、真实 SSH `104+18+82=204`、hosted Mac 原生与独立解包原生均为 **`27 / 4 / 4 / 8 / 7`**；`OS_INPUT_ACTIONS` 记录 217 次焦点核对、63 次点击、75 次按键、22 次文本输入、15 次滚轮、2 次双击（8 次 click-state 事件）、8 次拖拽。
3. **截图目视、本机隔离验收与真实多机 Linux 现场验证全部通过**：
   - 目视复核 `51753098651` 的 macOS 26 截图（`running-and-pending.png`、`history-and-terminal.png`、`theme-dark.png`、`restore-window.png`）：Running/Pending/History 短文件名完整无截断、三主题对比度清晰、终端无越界遮挡第三栏。
   - 对 `51753098651` 解包二进制（`16f0e441...`）在全新隔离目录完成本机双阶段交互验收（Phase 1 `11/11` + Phase 2 `6/6` + 文件系统与密文校验全部通过）。
   - 经用户授权借用 3 台真实 Linux 主机（两台内网 CentOS 7 / GNU Bash 4.2 + 一台公网 Ubuntu 20.04 / GNU Bash 5.0，严格限定在一次性 `/tmp/dragfm-live-verify-*` 目录，未触碰任何生产应用且结束后 100% 清理）完成两阶段端到端实机验证（`phase1-lan` + `phase2-restart-wan-multihop` 全过）：
     - 本机 → 内网 CentOS 7（2 MiB + 嵌套目录/符号链接）：`direct · source-push · rsync`，SHA-256 与符号链接一致；
     - 双 SSH 内网跨机（CentOS 7 ↔ CentOS 7）：2 MiB 复制与 256 KiB 哈希校验安全移动均走 `direct · source-push · rsync`（源端校验后删源）；已有目录合并覆盖跳过风险/提权/Hans 弹窗后自动回落 **`controller-memory-relay · source-push · memory-stream`**，保留目标既有文件、符号链接与哈希；
     - 真实 GNU Bash 4.2 / 5.0 登录 PTY（`shopt -q login_shell` 均为真）、双向 cwd、零内部标记残留、编辑中切路径拒绝与恢复；
     - 真实远端 Running+Pending 同屏、取消交接（7.48s）、完成自动刷新期间连续远端命令受理并合并刷新、远端 `h`（SHA-256）与 `d`（确认删除）；
     - 进程重启恢复脱敏双 SSH 历史、Pending 为 0、已固定指纹主机免重复 TOFU 自动重连；
     - 真实 **2-hop FlySSH 多跳端点**（`LAN-A → LAN-B`，`--keys "live-key,live-key"`）浏览、登录 PTY 与 2 MiB 传输（`direct · source-push · rsync`）；
     - 真实公网 Ubuntu 20.04 登录 PTY、双向 cwd 与 512 KiB 下载（`direct · target-pull · rsync`，16.7s，SHA-256 一致）；
     - 控制机隔离 `$TMPDIR` 零暂存文件、vault 密文不含主密码与私钥、3 台主机生产进程零变动且临时目录与 agent 进程清理归零。
     - **实机公网性能观察（仅记录，非阻断）**：跨公网首次向远端部署 Linux helper 时，`remoteagent.remoteHash` 通过 SFTP 回读校验上传字节，严格保证控制端独立校验但高延迟公网链路耗时偏长（约 1–2 分钟），可作为后续优化项。

---

## 二、最初需求与诚实完成度总账（对应 `USER_REQUIREMENTS.md` 与 Issue #3 A–P）

> 状态口径说明：
> - **受控已验**：已有对应源码实现、同 run 同 attempt（`51753098651`）hosted 回归/原生/解包/真实 SSH 证据与本机隔离解包验收（不含用户真实私有网络现场）。
> - **部分受控 / 有明确边界**：主链路已实现并通过受控验证，但存在明确记录的技术边界或未验条件。

| 编号 | 最初用户需求摘要 | 诚实完成度 | 已核实证据（`c492dfe` / `51753098651`） | 尚未验证 / 明确边界 |
|---|---|---|---|---|
| **A** | 双端点文件浏览：类 `ls -allt`（隐藏项、权限、大小、修改时间、最新优先）、大目录滚动、可局部编辑路径框、本机/SSH 切换 | **受控已验** | Hosted `build-macos-arm64` 与解包 `verify-packaged-macos-candidate`（27 项含 192 项大目录左右各 7 次真实 OS 滚轮、深处元数据/单选/双击/返回复位、OS 局部路径选区替换、mtime 排序）；本机隔离验收复核隐藏文件权限/大小/时间与双向导航。 | 历史外盘目录偶发底层 `open` 卡住的 OS 存储层根因仍未知（已改子进程隔离与超时恢复，记于 `postponed-tasks.md`）。 |
| **B** | 拖放目录与空白目标、复制/移动/取消、同名覆盖与目录合并、绝对路径解析、防整页误选 | **受控已验** | Hosted 与解包原生验收覆盖真实 OS 拖拽至具体目录与空白区、同名覆盖取消与确认、目录合并保留既有文件/符号链接/权限/mtime、防整页选中；本机隔离验收复核目录高亮、冲突取消、未打开子目录复制及 SHA-256。 | 用户真实远程多跳大目录生产数据未现场试用。 |
| **C** | 无选中 `Backspace` 返回上级、`d` 删除、`h` SHA-256、输入/终端原始按键语义、三主题切换、清晰布局与第三栏可达 | **受控已验（含 1 项延期微调）** | Hosted 与解包原生验收覆盖真实 OS 无选中 Backspace（含 Edit 菜单路由）、`d`/`h`、`Ctrl+Shift+T` 三主题截图、1080×680 最小窗口终端边界与第三栏左缘命中/点击；本机隔离验收复核 Backspace/`h`/`d`。 | 窄窗口下右栏 `.terminal-title` 标题存在 `>_ SheNative SSH` 轻微文字拥挤（已记录在 `postponed-tasks.md`，正文与第三栏无遮挡）。 |
| **D** | 每栏持久登录 PTY（默认/指定 Shell、用户登录环境）、Shell↔文件栏 cwd 双向同步、命令/删除/传输后刷新、无残留提示符与编辑中拒绝注入 | **部分受控 / 有明确边界** | Hosted 与解包原生验收（Apple Bash profile/登录态、消失目录拒绝恢复与下一命令刷新、编辑中拒绝 `cd` 并一次执行原命令后恢复）；本机隔离验收（macOS zsh 登录配置、8 次连续导航零 `cd`/内部标记残留且末行完整 `NATIVE>`、160 字符长行分 3 行正确折行不越界、编辑中切路径弹出 `460×23px` `.terminal-error` 横幅且原命令只跑一次并恢复文件栏）；标准 GNU Bash 6 格真实登录对照与 fish PTY 回归通过。 | Apple 自带 `/bin/bash` 3.2 原生 login/logout 语义边界仍明示未完全等价（见 `postponed-tasks.md`）；任意用户自定义复杂 Shell 插件/提示符不可能由固定夹具穷尽。 |
| **E** | 全局单 worker、Running/Output/Pending/History 可见、取消、结构化脱敏短标题、详情与取消分离、重启恢复脱敏 History 不恢复 Pending、后台刷新期间同目录允许连续提交命令 | **受控已验** | `51014504868` 旧版对照命中 `COMMAND_BLOCKED_BY_REFRESH` 与 `TASK_LABEL_HIDDEN`；`51753098651` 前端 117 项、Go 423 / race 422、SSH 取消延迟与队列回归全过；macOS 26 截图核验 Running/Pending/History 文件名无截断；本机隔离验收实测 Pending 短标题无截断且点击详情不取消任务、传输完成触发自动刷新期间立即提交连续命令成功受理并合并显示新文件、取消交接与进程重启恢复历史（Pending 为空）。 | 真实多跳高延迟生产网络下的长命令持续流式输出与中断体验待用户现场确认。 |
| **F** | 单一无空行 Markdown、物理行号、不软换行、`#主机`/`#私钥`/`#socks池`、多跳整串为端点、`--keys` 逗号定位引用 vault 私钥、SOCKS 格式 | **受控已验** | Hosted 与解包原生 CodeMirror 物理行号、密码默认遮罩/显隐切换、脏草稿关闭保护、去空行保存与重连；本机隔离验收验证 `whiteSpace === 'pre'`（无软换行）、物理行号、遮罩切换与严格保存；Go 配置往返与语法回归覆盖多跳 `--keys` 与 SOCKS 特殊字符。 | — |
| **G** | 配置编辑可靠性（删字段即清除、改名/重排 ID 不串、改配置清缓存）、普通/root/sudo/私钥口令/指纹/默认路由、池管理与低暴露成功缓存 | **受控已验** | Hosted、解包原生与本机隔离验收核对连接页状态区分（`暂不作为跳板`、`仅端点，不用作跳板`、`本次已登录，可作为跳板候选`）且不主动扫描主机；`ssh-transports`（82 项）与 Go 单元/竞态回归覆盖编辑失效、缓存优先与失效重探。 | 用户真实多主机池与跳板拓扑待现场验收。 |
| **H** | 每次启动主密码、首次确认+明文 hint、Argon2id + XChaCha20-Poly1305、原子写入与当前用户权限、程序旁优先/系统回退、锁定与按选择保存凭据 | **受控已验** | Hosted 与解包 `NORMAL_STARTUP_VAULT`（7 项，普通无参数启动覆盖相邻优先、系统回退、错误密码、手动锁定与重启）与 vault 密文不含明文凭据校验；本机隔离验收复核密文不含主密码与两阶段重启。 | 便携路径在用户自定义只读目录/外接卷权限下的实机行为建议首测前备份现有 vault。 |
| **I** | 预检（绝对路径/冲突/空间/源快照/工具/架构）、同机判定（machine-id/指纹/身份歧义保守跨机）与同机 `cp`/`mv` | **受控已验** | `ssh-core`（104 项）含 `TestHostedClonedMachineIDCannotRedirectCopyOrMove`、`TestHostedSameSSHDChrootsCannotRedirectMove` 等；Go 预检与同机回归通过。 | 非受控异构远端发行版/受限环境待现场观察。 |
| **J** | 直接跨机 4 方向×权限（源普通推/目标普通拉/源提权推/目标提权拉）、`rsync`→FlySSH SCP→加密流→`tar+ncat`、随机高端口、私网明文判断与风险确认、免密→会话→保存密码 | **受控已验** | `ssh-transports` 48 格真实 OpenSSH 传输矩阵 + `ssh-protected`（18 项，含双端受保护、显式 root 私钥、scoped sudo）+ hosted 与解包 Mac 受保护目录 scoped sudo 下载与拒绝提权保源。 | 用户实际私有服务器防火墙/NAT/sudoers 策略未现场验收。 |
| **K** | SOCKS 池实际发起端 3 次 TCP 探测中位排序；SSH 跳板池真实握手、成功主机对缓存优先且失效重探 | **受控已验** | `ssh-transports` 覆盖认证 SOCKS 与 SSH 跳板 4×2×2 矩阵、`TestHostedReviewedRouteFailureRecovery`（6 项真实 iptables 阻断回退）、`TestHostedReviewedFailedRelayCacheReprobes`（3 项缓存失效重探）。 | 用户真实外网 SOCKS/多跳跳板链路未现场验收。 |
| **L** | 官方 Hans v1.7.0 release 二进制、单端高权 server + userspace SOCKS client、随机网段/强口令/固定指纹/require-v5、角色反转与首次影响确认 | **受控已验** | `ssh-transports` 覆盖 `TestHostedReviewedHansRolesAndMethods`（2 角色 × 4 方法 = 8 项真实 TCP 数据面），构建脚本固定官方 v1.7.0 校验和。 | 真实跨公网 ICMP 策略与内核防火墙环境未现场验收。 |
| **M** | 最终控制机有界内存流中转（禁止落盘）、目标同目录随机 partial/fsync/rename、目录逐项保留链接/权限/mtime/高权所有权 | **部分受控 / 明确未验 OS I/O 追踪** | 实现采用 `Source.Open` → 256 KiB 有界缓冲 → `Destination.CreateAtomic`；双保护队列、目录合并、取消与内容 SHA 已在 hosted 与本机验证。 | **控制机进程级 OS I/O 零暂存追踪明确未验**（见 `postponed-tasks.md`）；未注册普通工具 partial 的跨重启自动回收已延期。 |
| **N** | 跨机移动逐文件 SHA-256 与目录清单核对、源未变才删源、失败明确“已复制未移动”、取消与合法所有权标记资源清理 | **受控已验** | `ssh-core` 与 hosted/解包 Mac 原生覆盖源变化保源、同步失败保源、移动哈希门禁、5 秒取消上限、目录 `flock` 与合法标记清理；`postponed-tasks.md` 保留多重异常收尾 P3 延期说明。 | 真实断网/主机掉电场景无法保证立即远端清理（按设计仅回收具合法所有权标记资源）。 |
| **O** | 内嵌四种 Linux agent/官方 Hans（amd64/arm64/386/armv7）、版本化加密 stdin 凭据协议、SFTP 禁用时 POSIX 安全回退、复用 FlySSH 并保持 CLI 兼容 | **受控已验（多架构实机未穷举）** | `FLYSSH_COMPATIBILITY.json`（27 项全过）；构建脚本嵌入 4 架构产物；`ssh-core` 覆盖 SFTP/POSIX 回退、指纹变化阻断与 helper 生命周期。 | Linux 4 种目标 CPU 架构的真实异构物理机运行未逐一穷举（hosted SSH 集成在 x86_64 Linux 容器执行）。 |
| **P** | 当前 macOS arm64 单文件成品、`SHA256SUMS`、GPLv3/FlySSH/Hans 源码许可与可复现 workflow；其余平台用户确认后再发布 | **受控已验（macOS arm64 候选闭环）** | `51753098651`（attempt 1，8/8 全绿）产出完整 macOS arm64 候选包、源码归档、5 份许可证/说明、`SHA256SUMS`（5/5 OK）、`PROVENANCE.json`、`PACKAGED_ACCEPTANCE.json`（27/4/4/8/7）、Mach-O arm64、ad-hoc `codesign` 与本机隔离验收。 | 未配置 Apple Developer ID 签名/公证；其余 5 平台/架构按用户要求延期至 macOS arm64 人工确认后再构建；PR #4 未合并、未发布。 |

---

## 三、已核验产物与证据索引

- **候选源码**：commit `c492dfe169a30694bbdd1f7c6c70d6a150406a50` · tree `321de7e4c8ea0266c7bd87b8bd42067a6d526a86`
- **外盘已闭环候选包（来自 8/8 同 attempt 运行 `51753098651`）**：
  - 批次目录：`dragfm-gui/issue3-c492dfe-run51753098651/`
  - `SHA256SUMS` 固定清单 SHA-256：`2f9576cec2d2626610a7fab0c91796594d024ef6308f7a2ebf6c4d226bbbb088`
  - `dragfm-gui-source.tar.gz` SHA-256：`71687e215bfe14e673363923c0d5c67f800efc3be4cbb9667b0c0eda32530f12`
  - `dragfm-gui-darwin-arm64.tar.gz` SHA-256：`57b3ca5b7f1012ab2d7ca41c319bf2ad8b1d4e39c538f02e9f0e8ed02ca42d2f`
  - 解包可执行文件 `unpacked/dragfm-gui/dragfm-gui` SHA-256：`16f0e4414bf751f2deb014c9bbf10a56e8086dca9b9ae9b88764d963482d420d`（Mach-O 64-bit arm64，`codesign --verify --verbose=2` 通过）
  - 独立解包收据：`packaged-acceptance/PACKAGED_ACCEPTANCE.json`（`success: true`，`attempt: "1"`）
  - Hosted 原生截图与证据：`native-evidence/`（已目视核查 `running-and-pending.png`、`history-and-terminal.png`、`theme-dark.png`、`restore-window.png`）
- **私有目录证据（严禁提交至 Git）**：
  - 运行状态收据：`run-51753098651-status.json` 及历史 `macos-15` / `macos-26` 运行状态与失败日志
  - 本机双阶段隔离交互验收汇总：`.dragfm-native-c492dfe-k4ojsv9t/evidence/SUMMARY.json`（Phase 1：11/11；Phase 2：6/6；文件系统与密文核对通过）
  - 真实多机 Linux（内网 CentOS 7 ×2 + 公网 Ubuntu 20.04 + 2-hop FlySSH）实机验收汇总：`.dragfm-native-live-c492dfe-yonkj_ir/evidence/LIVE_SUMMARY.json` 与 `CLEANUP.json`（全项通过、生产进程零变动、临时目录 100% 清理）

---

## 四、唯一下一步

- 当前 **macOS arm64** 技术交付链（同一次 run、同一 attempt 全 8 项 hosted + 外盘收据与签名核验 + 本机解包隔离交互验收）已完整闭环。
- 待用户确认是否需要追加真实私有网络现场评估、M 的控制机 OS 级 I/O 追踪或其余平台构建；经用户明确批准后再决定 PR #4 合并与 release 发布。
