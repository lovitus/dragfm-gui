# dragfm-gui 交接文档（最初需求与诚实完成度）

> 更新日期：2026-12-26  
> 当前已闭环候选：`a39656facf167697189b8fba345cca1fc2fbc8f0`（tree `7e3e0dc8a8671bf094905d7fe017d2198a7d5065`，分支 `fix/issue-3-acceptance`，[PR #4](https://github.com/lovitus/dragfm-gui/pull/4) 保持 open draft，未合并、未发布）  
> 当前交付范围：**仅 macOS arm64**（其他平台/架构按用户决策延期，待用户确认 macOS arm64 可用后再启动构建与发布）。原 `dragfm` TUI 保留，旧 Fyne 原型保留但非主线。

---

## 一、macOS arm64 同次运行同尝试闭环摘要（`a39656f` / `51907338822`）

1. **完整 8/8 同次 run、同 attempt（attempt 1）通过**：
   - GitHub-hosted 运行 **[51907338822](https://github.com/lovitus/dragfm-gui/actions/runs/51907338822)**（`pull_request`，`attempt 1`，macOS arm64 使用 `macos-26`）：
     - `source`、`test`、`ssh / ssh-core`、`ssh / ssh-protected`、`ssh / ssh-transports`、`build-macos-arm64`、`package-macos-candidate`、`verify-packaged-macos-candidate` **全部 8 项 `success`**。
   - **本批改动与前置红→绿证明**：
     - WAN helper/Hans 部署优化（`internal/assets/assets.go` + `internal/remoteagent/remoteagent.go`）：流式直传已压缩 `.gz` 至远端 `gzip -dc` + `sha256sum` 校验后原子 `chmod 0700` + `mv -f`（校验不匹配退出 73 fail-closed 清理临时文件，未确认退出 `ErrCommandExitUnconfirmed` 不回退），`remoteHash` 优先远端 `sha256sum` 消除 ~17 MB SFTP 回读；运行 `51907338822` 内一次性 `c492dfe` 对照确认命中 `REMOTE_HASH_READBACK`（先红后绿）。
     - 窄栏终端标题排版修复（`frontend/src/styles.css`）：首项 `flex: none`、`gap: 8px`、末项 `display: block` 触发正常 `text-overflow: ellipsis`。
     - 历史红→绿记录完整保留（`51014504868` 的 `COMMAND_BLOCKED_BY_REFRESH`/`TASK_LABEL_HIDDEN`，`51721153121`→`51753098651` 的 `macos-26` 迁移与 `AX -25212` 预检修复）。
2. **外盘成品与收据逐字节一致核验（`51907338822`）**：
   - `SHA256SUMS` **5/5 OK**；固定清单 SHA-256：`f70cb1fc914ed433f77b0e9dd94dd7a566284d8c350b5b61612f4b4c60c59da3`（与 `PACKAGED_ACCEPTANCE.json` 的 `verified_manifest_sha256` 完全一致）。
   - `PROVENANCE.json` 与 `PACKAGED_ACCEPTANCE.json` 均绑定 `candidate_head=a39656facf167697189b8fba345cca1fc2fbc8f0`、`tree=7e3e0dc8a8671bf094905d7fe017d2198a7d5065`、`run=51907338822`、`attempt=1`。
   - `dragfm-gui-source.tar.gz` SHA-256：`80031d647df35e51306e1b81969ff989ff02bf8c9d56b24cbf42014179e4b99a`；
   - `dragfm-gui-darwin-arm64.tar.gz` SHA-256：`d0daa19a5e738b45385e446e3890601476c701453be72b2ab921d78083fc395c`；
   - 解包可执行文件 `unpacked/dragfm-gui/dragfm-gui` SHA-256：`0ad41db427919ca4b9d8ab8fc68a8110598cc34995ddacfc83b57d5a8a256a3b`（`Mach-O 64-bit executable arm64`，`codesign --verify --verbose=2` 通过、ad-hoc 签名）。
   - `PROVENANCE.json` / `PACKAGED_ACCEPTANCE.json`：Go unit **`432`** / race **`431`**、SSH `104+18+82=204`、原生与独立解包原生 **`27 / 4 / 4 / 8 / 7`**。
3. **截图目视、本机隔离验收与两轮真实多机 Linux（含公网穿透与提权）现场验证全部通过**：
   - 目视复核 `51907338822` 的 macOS 26 截图（`running-and-pending.png`、`history-and-terminal.png`）：左右双栏窄窗 `.terminal-title` 的 `>_ Shell` 与端点/路径间距清晰、`...` 省略截断正常，无拥挤或重叠。
   - 对 `0ad41db4...` 解包二进制完成本机双阶段隔离交互验收（Phase 1 `11/11` + Phase 2 `6/6` + `filesystem_verified: true`）。
   - **第二轮 6 阶段真实跨 NAT 穿透与提权实机验收（`0ad41db4...`）**：经用户授权在 3 台真实 Linux 主机（两台内网 CentOS 7 + 一台公网 Debian 9 VPS，全程隔离于一次性 `/tmp/dragfm-live-verify-*`，生产进程与网卡列表 100% 未变、临时目录与进程零残留）全部通过：
     - **公网→内网真实 NAT 反转**：`source-push` 被 NAT 阻断后自动反转 `direct · target-pull · rsync`（512 KiB SHA-256 一致）；
     - **内网 root 保护目录复制与安全移动**：`0700` 源目录 → `0555` 只读目标目录复制与哈希校验移动（`direct · source-push · rsync`），`0555:0` 目录权限与 `0600:0` 文件权限完整保留、源端哈希校验后删源；
     - **认证 SOCKS5 池 3 次中位测速排序**：内网低延迟与公网高延迟两台认证 SOCKS5 代理经 3 次探测自动优选低延迟代理（`socks-pool · SOCKS-FAST · source-push · rsync`，256 KiB SHA-256 一致）；
     - **SSH 跳板池发现、跨重启按主机对缓存复用与 `NoRelay` 失效**：首次经已登录公网主机完成 `jump-pool · WAN-G2 · source-push · rsync` 并持久化缓存；进程重启后免重探直接命中缓存复用（181.5s → 162.5s）；设置 `###允许跳板 false` 后缓存立即清空并回落 `controller-memory-relay · source-push · memory-stream`（控制机 `$TMPDIR` 零暂存）；
     - **官方 Hans v1.7.0 真实公网 ICMP 穿透**：经 `允许 Hans v5 ICMP 隧道` 显式确认后压缩直传部署官方 Hans v1.7.0，公网 VPS（临时 TUN server，`--require-v5` + 指纹固定）↔ NAT 后内网机（userspace SOCKS client）建立真实公网 ICMP 隧道并完成 `hans · server=WAN-G2-ISO · source-push · rsync`（128 KiB SHA-256 一致，结束后零残留进程与 TUN 接口）。
   - **第一轮 3 机基础实机验收（`c492dfe` / `16f0e441...`）**：已覆盖本机↔CentOS 7、双 CentOS 7 复制/目录合并/安全移动、真实 GNU Bash 4.2/5.0 登录 PTY 与编辑拒绝恢复、Running+Pending 取消交接、后台刷新期间连续命令、远端 `h`/`d`、重启恢复历史免重复 TOFU、真实 2-hop FlySSH 路由传输及公网 Ubuntu 20.04 下载。
   - **实机性能观察（非阻断）**：当两端直连双向均不可达（尤其目标端落入 NAT 黑洞触发 15s TCP 超时）时，直连阶段会依次尝试多组 `agent` + `system` 超时路径，进入 SOCKS/跳板/Hans 前耗时约 140–160s；后续可按需增加“方向级 TCP 可达性快速预检/短路”进一步压缩跨 NAT 回退时间。

---

## 二、最初需求与诚实完成度总账（对应 `USER_REQUIREMENTS.md` 与 Issue #3 A–P）

> 状态口径说明：
> - **受控已验**：已有对应源码实现、同 run 同 attempt（`51753098651`）hosted 回归/原生/解包/真实 SSH 证据与本机隔离解包验收（不含用户真实私有网络现场）。
> - **部分受控 / 有明确边界**：主链路已实现并通过受控验证，但存在明确记录的技术边界或未验条件。

| 编号 | 最初用户需求摘要 | 诚实完成度 | 已核实证据（`c492dfe` / `51753098651`） | 尚未验证 / 明确边界 |
|---|---|---|---|---|
| **A** | 双端点文件浏览：类 `ls -allt`（隐藏项、权限、大小、修改时间、最新优先）、大目录滚动、可局部编辑路径框、本机/SSH 切换 | **受控已验** | Hosted `build-macos-arm64` 与解包 `verify-packaged-macos-candidate`（27 项含 192 项大目录左右各 7 次真实 OS 滚轮、深处元数据/单选/双击/返回复位、OS 局部路径选区替换、mtime 排序）；本机隔离验收复核隐藏文件权限/大小/时间与双向导航。 | 历史外盘目录偶发底层 `open` 卡住的 OS 存储层根因仍未知（已改子进程隔离与超时恢复，记于 `postponed-tasks.md`）。 |
| **B** | 拖放目录与空白目标、复制/移动/取消、同名覆盖与目录合并、绝对路径解析、防整页误选 | **受控已验** | Hosted 与解包原生验收覆盖真实 OS 拖拽至具体目录与空白区、同名覆盖取消与确认、目录合并保留既有文件/符号链接/权限/mtime、防整页选中；本机隔离验收复核目录高亮、冲突取消、未打开子目录复制及 SHA-256。 | 用户真实远程多跳大目录生产数据未现场试用。 |
| **C** | 无选中 `Backspace` 返回上级、`d` 删除、`h` SHA-256、输入/终端原始按键语义、三主题切换、清晰布局与第三栏可达 | **受控+实机已验** | Hosted 与解包原生验收覆盖真实 OS 无选中 Backspace（含 Edit 菜单路由）、`d`/`h`、`Ctrl+Shift+T` 三主题截图、1080×680 最小窗口终端边界与第三栏左缘命中/点击；`a39656f`（`51907338822`）已修复窄栏 `.terminal-title` 拥挤并目视确认 `...` 省略截断清晰。 | — |
| **D** | 每栏持久登录 PTY（默认/指定 Shell、用户登录环境）、Shell↔文件栏 cwd 双向同步、命令/删除/传输后刷新、无残留提示符与编辑中拒绝注入 | **部分受控 / 有明确边界** | Hosted 与解包原生验收（Apple Bash profile/登录态、消失目录拒绝恢复与下一命令刷新、编辑中拒绝 `cd` 并一次执行原命令后恢复）；本机隔离验收（macOS zsh 登录配置、8 次连续导航零 `cd`/内部标记残留且末行完整 `NATIVE>`、160 字符长行分 3 行正确折行不越界、编辑中切路径弹出 `460×23px` `.terminal-error` 横幅且原命令只跑一次并恢复文件栏）；标准 GNU Bash 6 格真实登录对照与 fish PTY 回归通过。 | Apple 自带 `/bin/bash` 3.2 原生 login/logout 语义边界仍明示未完全等价（见 `postponed-tasks.md`）；任意用户自定义复杂 Shell 插件/提示符不可能由固定夹具穷尽。 |
| **E** | 全局单 worker、Running/Output/Pending/History 可见、取消、结构化脱敏短标题、详情与取消分离、重启恢复脱敏 History 不恢复 Pending、后台刷新期间同目录允许连续提交命令 | **受控已验** | `51014504868` 旧版对照命中 `COMMAND_BLOCKED_BY_REFRESH` 与 `TASK_LABEL_HIDDEN`；`51753098651` 前端 117 项、Go 423 / race 422、SSH 取消延迟与队列回归全过；macOS 26 截图核验 Running/Pending/History 文件名无截断；本机隔离验收实测 Pending 短标题无截断且点击详情不取消任务、传输完成触发自动刷新期间立即提交连续命令成功受理并合并显示新文件、取消交接与进程重启恢复历史（Pending 为空）。 | 真实多跳高延迟生产网络下的长命令持续流式输出与中断体验待用户现场确认。 |
| **F** | 单一无空行 Markdown、物理行号、不软换行、`#主机`/`#私钥`/`#socks池`、多跳整串为端点、`--keys` 逗号定位引用 vault 私钥、SOCKS 格式 | **受控已验** | Hosted 与解包原生 CodeMirror 物理行号、密码默认遮罩/显隐切换、脏草稿关闭保护、去空行保存与重连；本机隔离验收验证 `whiteSpace === 'pre'`（无软换行）、物理行号、遮罩切换与严格保存；Go 配置往返与语法回归覆盖多跳 `--keys` 与 SOCKS 特殊字符。 | — |
| **G** | 配置编辑可靠性（删字段即清除、改名/重排 ID 不串、改配置清缓存）、普通/root/sudo/私钥口令/指纹/默认路由、池管理与低暴露成功缓存 | **受控已验** | Hosted、解包原生与本机隔离验收核对连接页状态区分（`暂不作为跳板`、`仅端点，不用作跳板`、`本次已登录，可作为跳板候选`）且不主动扫描主机；`ssh-transports`（82 项）与 Go 单元/竞态回归覆盖编辑失效、缓存优先与失效重探。 | 用户真实多主机池与跳板拓扑待现场验收。 |
| **H** | 每次启动主密码、首次确认+明文 hint、Argon2id + XChaCha20-Poly1305、原子写入与当前用户权限、程序旁优先/系统回退、锁定与按选择保存凭据 | **受控已验** | Hosted 与解包 `NORMAL_STARTUP_VAULT`（7 项，普通无参数启动覆盖相邻优先、系统回退、错误密码、手动锁定与重启）与 vault 密文不含明文凭据校验；本机隔离验收复核密文不含主密码与两阶段重启。 | 便携路径在用户自定义只读目录/外接卷权限下的实机行为建议首测前备份现有 vault。 |
| **I** | 预检（绝对路径/冲突/空间/源快照/工具/架构）、同机判定（machine-id/指纹/身份歧义保守跨机）与同机 `cp`/`mv` | **受控已验** | `ssh-core`（104 项）含 `TestHostedClonedMachineIDCannotRedirectCopyOrMove`、`TestHostedSameSSHDChrootsCannotRedirectMove` 等；Go 预检与同机回归通过。 | 非受控异构远端发行版/受限环境待现场观察。 |
| **J** | 直接跨机 4 方向×权限（源普通推/目标普通拉/源提权推/目标提权拉）、`rsync`→FlySSH SCP→加密流→`tar+ncat`、随机高端口、私网明文判断与风险确认、免密→会话→保存密码 | **受控+实机已验** | `ssh-transports` 48 格真实 OpenSSH 传输矩阵 + `ssh-protected`（18 项）+ hosted/解包 Mac 受保护目录 scoped sudo 下载；实机验证公网→内网 NAT 自动反转 `target-pull · rsync`、内网 root `0700 → 0555` 保护复制与安全移动（权限与 SHA-256 完整保留）。 | 生产环境中非 root 用户的自定义 `sudoers` 密码策略未单独现场实测（hosted 已覆盖 scoped sudo 密码与拒绝提权保源）。 |
| **K** | SOCKS 池实际发起端 3 次 TCP 探测中位排序；SSH 跳板池真实握手、成功主机对缓存优先且失效重探 | **受控+实机已验** | `ssh-transports` 覆盖认证 SOCKS 与 SSH 跳板矩阵、缓存失效重探；实机验证双认证 SOCKS5 代理 3 次测速自动优选低延迟代理（`socks-pool · SOCKS-FAST · source-push · rsync`），以及 SSH 跳板发现、跨进程重启缓存命中复用与 `NoRelay` 失效清空。 | 直连双方向均不可达时进入池前的超时探测耗时偏长（可按需后续做方向级 TCP 快速预检优化）。 |
| **L** | 官方 Hans v1.7.0 release 二进制、单端高权 server + userspace SOCKS client、随机网段/强口令/固定指纹/require-v5、角色反转与首次影响确认 | **受控+实机已验** | `ssh-transports` 8 项真实 TCP 数据面；实机验证公网 Debian 9 VPS（临时 TUN server，`--require-v5` + 指纹固定）↔ NAT 后内网 CentOS 7（userspace SOCKS client）真实公网 ICMP 穿透传输（`hans · server=WAN-G2-ISO · source-push · rsync`，SHA-256 一致、零残留进程与 TUN）。 | 极端禁 ping（运营商丢弃全部 ICMP Echo）链路下按设计自然回落控制机内存流。 |
| **M** | 最终控制机有界内存流中转（禁止落盘）、目标同目录随机 partial/fsync/rename、目录逐项保留链接/权限/mtime/高权所有权 | **部分受控 / 明确未验 OS I/O 追踪** | 实现采用 `Source.Open` → 256 KiB 有界缓冲 → `Destination.CreateAtomic`；双保护队列、目录合并、取消与内容 SHA 已在 hosted 与本机验证。 | **控制机进程级 OS I/O 零暂存追踪明确未验**（见 `postponed-tasks.md`）；未注册普通工具 partial 的跨重启自动回收已延期。 |
| **N** | 跨机移动逐文件 SHA-256 与目录清单核对、源未变才删源、失败明确“已复制未移动”、取消与合法所有权标记资源清理 | **受控已验** | `ssh-core` 与 hosted/解包 Mac 原生覆盖源变化保源、同步失败保源、移动哈希门禁、5 秒取消上限、目录 `flock` 与合法标记清理；`postponed-tasks.md` 保留多重异常收尾 P3 延期说明。 | 真实断网/主机掉电场景无法保证立即远端清理（按设计仅回收具合法所有权标记资源）。 |
| **O** | 内嵌四种 Linux agent/官方 Hans（amd64/arm64/386/armv7）、版本化加密 stdin 凭据协议、SFTP 禁用时 POSIX 安全回退、复用 FlySSH 并保持 CLI 兼容 | **受控已验（多架构实机未穷举）** | `FLYSSH_COMPATIBILITY.json`（27 项全过）；构建脚本嵌入 4 架构产物；`ssh-core` 覆盖 SFTP/POSIX 回退、指纹变化阻断与 helper 生命周期。 | Linux 4 种目标 CPU 架构的真实异构物理机运行未逐一穷举（hosted SSH 集成在 x86_64 Linux 容器执行）。 |
| **P** | 当前 macOS arm64 单文件成品、`SHA256SUMS`、GPLv3/FlySSH/Hans 源码许可与可复现 workflow；其余平台用户确认后再发布 | **受控已验（macOS arm64 候选闭环）** | `51753098651`（attempt 1，8/8 全绿）产出完整 macOS arm64 候选包、源码归档、5 份许可证/说明、`SHA256SUMS`（5/5 OK）、`PROVENANCE.json`、`PACKAGED_ACCEPTANCE.json`（27/4/4/8/7）、Mach-O arm64、ad-hoc `codesign` 与本机隔离验收。 | 未配置 Apple Developer ID 签名/公证；其余 5 平台/架构按用户要求延期至 macOS arm64 人工确认后再构建；PR #4 未合并、未发布。 |

---

## 三、已核验产物与证据索引

- **候选源码**：commit `a39656facf167697189b8fba345cca1fc2fbc8f0` · tree `7e3e0dc8a8671bf094905d7fe017d2198a7d5065`
- **外盘已闭环候选包（来自 8/8 同 attempt 运行 `51907338822`）**：
  - 批次目录：`dragfm-gui/issue3-a39656f-run51907338822/`
  - `SHA256SUMS` 固定清单 SHA-256：`f70cb1fc914ed433f77b0e9dd94dd7a566284d8c350b5b61612f4b4c60c59da3`
  - `dragfm-gui-source.tar.gz` SHA-256：`80031d647df35e51306e1b81969ff989ff02bf8c9d56b24cbf42014179e4b99a`
  - `dragfm-gui-darwin-arm64.tar.gz` SHA-256：`d0daa19a5e738b45385e446e3890601476c701453be72b2ab921d78083fc395c`
  - 解包可执行文件 `unpacked/dragfm-gui/dragfm-gui` SHA-256：`0ad41db427919ca4b9d8ab8fc68a8110598cc34995ddacfc83b57d5a8a256a3b`（Mach-O 64-bit arm64，`codesign --verify --verbose=2` 通过）
  - 独立解包收据：`packaged-acceptance/PACKAGED_ACCEPTANCE.json`（`success: true`，`attempt: "1"`）
  - Hosted 原生截图与证据：`native-evidence/`（已目视核查 `running-and-pending.png`、`history-and-terminal.png` 窄栏标题修复）
- **私有目录证据（严禁提交至 Git）**：
  - 运行状态收据：`run-51907338822-status.json` 及历史 `run-51753098651-status.json`
  - 本机双阶段隔离交互验收汇总（`0ad41db4...`）：`.dragfm-native-c492dfe-kd0i896t/evidence/SUMMARY.json`（Phase 1 `11/11` + Phase 2 `6/6` + `filesystem_verified: true`）
  - 6 阶段实机穿透/提权/公网 Hans ICMP 验收汇总（`0ad41db4...`）：`.dragfm-native-traversal-ubzhole8/evidence/TRAVERSAL_SUMMARY.json` 与 `CLEANUP.json`（6/6 全过、生产进程与网卡零变动、临时目录与进程 100% 归零）
  - 首轮 3 机基础实机验收汇总（`16f0e441...`）：`.dragfm-native-live-c492dfe-yonkj_ir/evidence/LIVE_SUMMARY.json` 与 `CLEANUP.json`

---

## 四、唯一下一步

- 当前 **macOS arm64** 全链交付（`a39656f` 同一次 run、同一 attempt 全 8 项 hosted + 压缩直传先红后绿对照 + 外盘收据与签名核验 + 本机解包隔离验收 + 真实多机跨 NAT 穿透/提权/公网 Hans v1.7.0 ICMP 实机验收）已完整闭环。
- 待用户审阅并决定是否需要：（1）合入本地文档更新并合并 PR #4；（2）追加跨 NAT 直连方向快速短路优化或控制机 OS 级 I/O 追踪；（3）启动其余平台构建与发布。
