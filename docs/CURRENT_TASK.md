# Issue #3 当前交付游标

## 2026-12-26 跨 NAT 直连短路、需求 M OS 级零暂存证明与 Codex 复审收口批次

- **已验证前序基线（`3fe4b4c` / run `51924047216`，attempt 1，8/8 全绿）**：
  - 外盘目录：`dragfm-gui/issue3-3fe4b4c-run51924047216/`；`SHA256SUMS` 5/5 OK（`b6903961...`），解包二进制 `619f3aa30983c95564c16c7ec2763398820411eb1213d1cdf11e944d32b0d621`（`Mach-O 64-bit arm64`，`codesign` 通过），Go unit `437` / race `436`。
  - `ssh-core` 证明：`51920839245` 记录 `a39656f` 在 NAT `iptables DROP` 下命中 `DIRECT_NAT_BLACKHOLE_SLOW`；`51924047216` 实测 4 次直连黑洞仅耗时 `3.03s`，且 `TestHostedControllerMemoryRelayOSZeroStaging`（`strace -f`，4 MiB / 259 次系统调用 / 7 线程 / 负对照捕获 3 类违规 / 真实中转 0 违规）通过。
  - 4 台授权真实 Linux 主机（3 台内网 CentOS 7 + 1 台公网 Debian 9 VPS，仅一次性 `/tmp/dragfm-live-verify-*`，生产进程与网卡零变动，100% 清理）6 阶段实机加速复验（`.dragfm-native-traversal-usbkcw8s/evidence/TRAVERSAL_SUMMARY.json`）全过：公网→内网 NAT 反转 `95.4s → 21.2s`（4.5×）、认证 SOCKS5 池 `194.9s → 62.8s`（3.1×）、SSH 跳板发现/跨重启缓存命中 `181.5s → 62.5s` / `162.5s → 40.6s`、控制机内存流 `144.8s → 23.6s`（6.1×）、官方 Hans v1.7.0 公网 ICMP 穿透 `184.4s → 55.0s`（3.4×）。
- **本批 Codex `reviewer` 独立跨模型复审修复（2 P1 + 4 P2 + 1 NIT）**：
  - **P1-1**：`installBinary` 接入 `Workspace.lockScript(false)` 共享目录锁、将哈希不匹配退出码改用 `75` 与 `flock` 退出码 `73` 解耦、保留 `errors.Join(ctx.Err(), err)` 双原因，且未确认退出（`ErrCommandExitUnconfirmed`）在 `start()` 与 `InstallHans()` 均保留工作区与恢复记录（联动 `Session.filesErr` 阻止 `Session.Close` 误删）。
  - **P1-2 / P2-1 / P2-2 / P2-3**：`directDirectionGuard` 不再以普通用户负缓存抑制提权或预检已提权直连；经 `initiator.Fork` 隔离可选探针连接防止超时波及父任务传输；使用 `python3 -I -B` / `python -S -B` 仅捕获 `(socket.timeout, OSError)` 并在无 Python 时 fail-open，移除模糊 Bash `rc=1` 与子串匹配；补齐空缓存实测与不可达源端未触发 `.helper-denied` 的正向/负向断言。
  - **P2-4**：`TestHostedControllerMemoryRelayOSZeroStaging` 显式断言 `Progress.Method == "controller-stream"` 与 4 MiB 进度、独立统计已解析系统调用并兼容多线程 `SIGURG`/`resumed` 行。
- **唯一下一步**：回到同一 Codex `reviewer` 会话确认 `APPROVE` 后提交推送跑通最终 8/8 hosted CI，合并 PR #4 至 `main`，并触发 `platforms.yml`（`all_platforms=true`）构建并原生验证全部 6 平台。

## 2026-12-26 候选 a39656f（macos-26）WAN 压缩直传优化、窄栏排版收口与 6 阶段实机穿透/提权验收闭环

- **已闭环候选**：[PR #4](https://github.com/lovitus/dragfm-gui/pull/4) 分支 `fix/issue-3-acceptance` 指向 `a39656facf167697189b8fba345cca1fc2fbc8f0`（tree `7e3e0dc8a8671bf094905d7fe017d2198a7d5065`），仅针对 **macOS arm64**，维持 open draft，未合并、未发布。详细需求对照与诚实完成度见 [HANDOFF.md](HANDOFF.md)。
- **本批优化与修复**：
  - `internal/assets/assets.go` & `internal/remoteagent/remoteagent.go`：新增 `LinuxAgentBundle`/`LinuxHansBundle` 与 `installBinary`，优先通过 SSH stdin 直接流式推送已压缩 `.gz` helper/Hans 并在远端 `gzip -dc` + `sha256sum` 校验通过后原子 `chmod 0700` + `mv -f`（校验不匹配退出 73 立即 fail-closed 清理临时文件，传输退出未确认 `ErrCommandExitUnconfirmed` 不回退；仅在远端缺少 `gzip`/`sha256sum` 等确认失败时回退 SFTP 原子写入）；同时 `remoteHash` 优先在远端执行 `sha256sum`，消除 ~17 MB WAN SFTP 往返读回。
  - `internal/remoteagent/{remote_hash_test.go,install_binary_test.go}`：补齐先红后绿行为回归（`.github/workflows/build.yml` 一次性 `c492dfe` 对照确认命中 `REMOTE_HASH_READBACK`）及压缩快路径/哈希不匹配 fail-closed/未确认退出不回退/无 exec 回退/取消不回退测试。
  - `frontend/src/styles.css`：修复窄栏 `.terminal-title` 标题与端点路径拥挤（首项 `flex: none`、间距 `gap: 8px`、末项 `display: block` 触发正常 `text-overflow: ellipsis`）。
- **同次运行、同尝试 8/8 通过**：[51907338822](https://github.com/lovitus/dragfm-gui/actions/runs/51907338822)（`pull_request`，`attempt 1`）**全部 8 项作业 `success`**（含 `c492dfe` `REMOTE_HASH_READBACK` 先红后绿对照、Go unit `432` / race `431`、SSH `104+18+82=204`、原生与独立解包原生 `27/4/4/8/7`）。
  - 外盘目录：`dragfm-gui/issue3-a39656f-run51907338822/`。核验 `SHA256SUMS` 5/5 OK（固定清单 SHA-256 `f70cb1fc914ed433f77b0e9dd94dd7a566284d8c350b5b61612f4b4c60c59da3`）、`PROVENANCE.json` 与 `PACKAGED_ACCEPTANCE.json` 同源一致、`dragfm-gui-source.tar.gz` SHA-256 `80031d647df35e51306e1b81969ff989ff02bf8c9d56b24cbf42014179e4b99a`、`dragfm-gui-darwin-arm64.tar.gz` SHA-256 `d0daa19a5e738b45385e446e3890601476c701453be72b2ab921d78083fc395c`、解包二进制 SHA-256 `0ad41db427919ca4b9d8ab8fc68a8110598cc34995ddacfc83b57d5a8a256a3b`（Mach-O 64-bit arm64、`codesign --verify --verbose=2` 通过）。
  - 目视核查 `running-and-pending.png` / `history-and-terminal.png`：窄栏 `.terminal-title` 间距清晰、长路径正常以 `...` 省略截断，无拥挤或重叠（已在 `postponed-tasks.md` 标为闭合）。
- **同一解包成品（`0ad41db4...`）本机隔离 + 6 阶段实机穿透/提权验收全过**：
  - 本机双阶段隔离交互验收（`.dragfm-native-c492dfe-kd0i896t/evidence/SUMMARY.json`）：Phase 1 `11/11` + Phase 2 `6/6` + `filesystem_verified: true`。
  - 授权 3 台真实 Linux 主机（两台不同内网段 CentOS 7 + 一台公网 Debian 9 VPS，仅在一次性 `/tmp/dragfm-live-verify-*` 操作，生产进程与网卡列表 100% 未变、临时目录与进程清理归零）6 阶段穿透与提权验收（`.dragfm-native-traversal-ubzhole8/evidence/TRAVERSAL_SUMMARY.json` & `CLEANUP.json`）：
    1. **公网→内网真实 NAT 反转**：`source-push` 被 NAT 阻断后自动反转 `direct · target-pull · rsync`（512 KiB SHA-256 一致）；
    2. **内网 root 保护目录权限与安全移动**：`0700` 源目录 → `0555` 只读目标目录复制与安全移动（`direct · source-push · rsync`），校验 `0555:0` 目录权限与 `0600:0` 文件权限原样保留、源端哈希校验后删源；
    3. **认证 SOCKS5 池 3 次中位测速排序**：双认证代理（低延迟内网 vs 高延迟公网）经 3 次探测自动优选低延迟代理完成 `socks-pool · SOCKS-FAST · source-push · rsync`（256 KiB SHA-256 一致）；
    4. **SSH 跳板池发现与跨进程重启按主机对缓存复用**：首次通过已登录公网主机完成 `jump-pool · WAN-G2 · source-push · rsync` 并持久化缓存至 `GetConnectionOverview()`；重启进程后免重探直接命中缓存复用（181.5s → 162.5s，SHA-256 一致）；
    5. **跳板缓存失效与控制机内存流兜底**：将跳板主机设为 `###允许跳板 false` 后缓存立即清空，跳过监听与 Hans 后回落 `controller-memory-relay · source-push · memory-stream`（控制机 `$TMPDIR` 零暂存、SHA-256 一致）；
    6. **官方 Hans v1.7.0 真实公网 ICMP 穿透**：经 `允许 Hans v5 ICMP 隧道` 显式确认后，压缩直传部署官方 Hans v1.7.0，在公网 VPS（临时 TUN server，`--require-v5` + 指纹固定）与 NAT 后内网机（userspace SOCKS client）间建立真实公网 ICMP 隧道并完成 `hans · server=WAN-G2-ISO · source-push · rsync`（128 KiB SHA-256 一致，结束后零残留进程与 TUN 接口）。
- **实机性能观察（非阻断、可按需后续优化）**：在两端直连双向均不可达（尤其目标端落入 NAT 黑洞触发 15s TCP 超时）时，直连阶段会依次尝试多组 `agent` + `system` 超时路径，进入 SOCKS/跳板/Hans 前存在约 140–160s 的直连探测耗时；若用户希望显著缩短跨 NAT 回退耗时，可后续增加“方向级 TCP 可达性快速预检/短路”优化。
- **唯一下一步**：等待用户审阅 `a39656f`（`0ad41db4...`）的 macOS arm64 全链闭环与实机穿透验收结果；经用户明确批准后再决定是否做跨 NAT 直连短路优化、合入文档更新、合并 PR #4、构建其余平台或发布 release。

## 2026-12-25 候选 c492dfe（macos-26）全 8 项同次运行同尝试闭环与本机解包验收

- **已闭环候选**：[PR #4](https://github.com/lovitus/dragfm-gui/pull/4) 分支 `fix/issue-3-acceptance` 指向 `c492dfe169a30694bbdd1f7c6c70d6a150406a50`（tree `321de7e4c8ea0266c7bd87b8bd42067a6d526a86`），仅针对 **macOS arm64**，维持 open draft，未合并、未发布。详细需求对照与诚实完成度见 [HANDOFF.md](HANDOFF.md)。
- **迁移与兼容修复闭环**：
  - 2026-12-25 第 6 次 `macos-15` 运行 [51706563653](https://github.com/lovitus/dragfm-gui/actions/runs/51706563653) 仍排队 15 分钟取消；经用户确认后，`aff8995` 将 macOS arm64 hosted runner 迁移至 `macos-26`（保留 `MACOSX_DEPLOYMENT_TARGET=11.0` 与 `macos-15-intel`）。
  - [51721153121](https://github.com/lovitus/dragfm-gui/actions/runs/51721153121)（`aff8995`）在 `macos-26` 上通过 `NORMAL_STARTUP_VAULT` 7/7 后，在 `exercise` 激活前预检暴露 `AX -25212`（`kAXErrorNoValue`）。`c492dfe` 仅允许 `build/ci/native_input.py` 激活前预检将 `kAXErrorNoValue` 视作未聚焦以触发激活，激活后严格焦点检查与全部权限门禁不变（产品应用代码较 `61484c4` 无变动）。
  - [51748376640](https://github.com/lovitus/dragfm-gui/actions/runs/51748376640) 在 `macos-26` 上首次完整跑通 `build-macos-arm64`（因 `ssh-core` 偶发 1 次夹具退出而跳过打包）。
- **最终同次运行、同尝试 8/8 通过**：[51753098651](https://github.com/lovitus/dragfm-gui/actions/runs/51753098651)（`workflow_dispatch`，attempt 1）**全部 8 项作业 `success`**（`source`、`test`、`ssh/core`、`ssh/protected`、`ssh/transports`、`build-macos-arm64`、`package-macos-candidate`、`verify-packaged-macos-candidate`）。
  - 外盘目录：`dragfm-gui/issue3-c492dfe-run51753098651/`。逐项核验 `SHA256SUMS` 5/5 OK、固定清单 SHA-256 `2f9576cec2d2626610a7fab0c91796594d024ef6308f7a2ebf6c4d226bbbb088`、`PROVENANCE.json` 与 `PACKAGED_ACCEPTANCE.json` 同源一致（`c492dfe` / `321de7e4` / run `51753098651` / attempt `1`）、`dragfm-gui-source.tar.gz` SHA-256 `71687e215bfe14e673363923c0d5c67f800efc3be4cbb9667b0c0eda32530f12`、`dragfm-gui-darwin-arm64.tar.gz` SHA-256 `57b3ca5b7f1012ab2d7ca41c319bf2ad8b1d4e39c538f02e9f0e8ed02ca42d2f`、解包二进制 SHA-256 `16f0e4414bf751f2deb014c9bbf10a56e8086dca9b9ae9b88764d963482d420d`（Mach-O 64-bit arm64、`codesign --verify --verbose=2` 通过、ad-hoc 签名）。
  - `VALIDATION.json` 与 `PACKAGED_ACCEPTANCE.json` 均记录 npm audit 0、Go unit 423 / race 422、SSH 104+18+82=204、原生与解包原生 27/4/4/8/7、OS 输入 217 次焦点核对 / 63 次点击 / 75 次按键 / 15 次滚轮 / 8 次拖放。
  - 已目视核查 `macos-26` 截图（`running-and-pending.png`、`history-and-terminal.png`、`theme-dark.png`、`restore-window.png`），并用该解包二进制在全新隔离目录 `.dragfm-native-c492dfe-k4ojsv9t` 完成两阶段本机交互验收（Phase 1 `11/11` + Phase 2 `6/6` + 文件系统与密文校验全部通过）。
  - **2026-12-26 真实多机 Linux 实机补充验收**：经用户授权借用 3 台真实 Linux 主机（两台内网 CentOS 7 / GNU Bash 4.2 + 一台公网 Ubuntu 20.04 / GNU Bash 5.0，仅在一次性 `/tmp/dragfm-live-verify-*` 操作并 100% 清理，生产进程零变动），用同一 `16f0e441...` 解包成品跑通两阶段实机验证（`.dragfm-native-live-c492dfe-yonkj_ir/evidence/LIVE_SUMMARY.json`）：覆盖本机↔CentOS 7、双 SSH 跨机复制/安全移动（`direct · source-push · rsync`）、已有目录合并覆盖跳过风险/提权/Hans 后自动回落 `controller-memory-relay · source-push · memory-stream`、真实 GNU Bash 4.2/5.0 登录 PTY 与编辑拒绝恢复、Running+Pending 取消交接与刷新期间连续命令、远端 `h`/`d`、重启恢复历史免重复 TOFU、真实 2-hop FlySSH 路由传输、公网 Ubuntu 20.04 下载（`direct · target-pull · rsync`）及控制机 `$TMPDIR` 零暂存。
- **唯一下一步**：等待用户审阅本批 macOS arm64 闭环及真实多机验证结果与剩余边界（M 的控制机 OS 级 I/O 追踪、Apple `/bin/bash` 3.2、签名公证及其余平台延期），经用户明确批准后再推进合并、其余平台构建或发布。

## 2026-12-24 候选 61484c4 核查、本机隔离验收与 hosted macos-15 容量阻塞

- **当前冻结候选**：[PR #4](https://github.com/lovitus/dragfm-gui/pull/4) 分支 `fix/issue-3-acceptance` 保持在 `61484c4b1a88aeabf4f4404fffcccdedabdce5fa`（tree `14f5fd53e479e74f0b6f3f046ee3fd65cd696816`），继续只针对 **macOS arm64**，未合并、未发布。详细需求对照与诚实完成度见 [HANDOFF.md](HANDOFF.md)。
- **51528530436 失败根因及 5 次 hosted 运行实录**：核查确认 [51528530436](https://github.com/lovitus/dragfm-gui/actions/runs/51528530436) 并非代码、测试或打包缺陷——前 7 项作业全部 `success`，仅第 8 项 `verify-packaged-macos-candidate`（job `159258521250`）在排队 15 分钟后 0 步执行即被 GitHub 取消，check-run 注释明确为 `The job was not acquired by Runner of type hosted even after multiple attempts` / `Due to capacity constraints, jobs targeting macOS arm64 runners may experience longer queue times.`。随后基于 `61484c4` 又连续执行 4 次完整 `validate-and-build`（attempt 1）：
  - [51540977574](https://github.com/lovitus/dragfm-gui/actions/runs/51540977574)：前 7/8 全过，第 8 项 `verify-packaged-macos-candidate`（`159300926641`）15m00s 容量取消；
  - [51548064300](https://github.com/lovitus/dragfm-gui/actions/runs/51548064300)：前 5/8 全过，`build-macos-arm64`（`159318894544`）15m01s 容量取消；
  - [51552742116](https://github.com/lovitus/dragfm-gui/actions/runs/51552742116)：前 7/8 全过，第 8 项 `verify-packaged-macos-candidate`（`159342433613`）15m01s 容量取消；
  - [51560610656](https://github.com/lovitus/dragfm-gui/actions/runs/51560610656)：前 5/8 全过，`build-macos-arm64`（`159358068315`）15m01s 容量取消。
  - 所有 5 次运行状态收据与取消 job 注释均留存于私有目录 `/Users/fanli/.codex/private/dragfm-issue3-ci-4242e15/`。
- **已验证的 61484c4 候选包与本机隔离交互验收（取自 51540977574，仅 7/8 技术证据，不冒充 8/8 hosted 解包通过）**：
  - 外盘目录：`dragfm-gui/issue3-61484c4-run51540977574`。核对 `SHA256SUMS` 5/5 OK、`PROVENANCE.json`（commit `61484c4`、tree `14f5fd53`、attempt 1）、`VALIDATION.json`（npm audit 0、Go unit 423 / race 422、SSH 104+18+82=204、Mac native 27/4/4/8/7、OS 输入 63 次点击/75 次按键/15 次滚轮/8 次拖放）、解包二进制 SHA-256 `c7d14fa8be77bba1de92276c9b6dc20385aad771ccec2dc3865901d7550a5979`、Mach-O 64-bit arm64、`codesign --verify --verbose=2` 通过。
  - 已目视检查 hosted 原生截图（`running-and-pending.png`、`history-and-terminal.png`、`theme-light.png`、`theme-dark.png`、`restore-window.png`）：Running/Pending/History 短文件名全部完整无截断，三主题对比度清晰，终端无越界遮挡第三栏；窄栏 `.terminal-title` 拥挤仍按 [postponed-tasks.md](../postponed-tasks.md) 保留为延期项。
  - 已使用该解包二进制在全新隔离目录（`.dragfm-native-61484c4-8xzlg0lv`，独立 zsh 登录环境与 vault）完成两阶段交互验收（11 + 6 项全过）：确认编辑中切路径触发可见 `.terminal-error` 拒绝横幅（`460×23px`）且回车仅执行原命令一次并恢复文件栏、消失目录安全恢复、8 次连续导航零 `cd`/内部标记残留且末尾 `NATIVE>` 完整、160 字符长输出分 3 行正确折行不越界、任务栏短标题无截断且详情/取消分离、传输完成自动刷新期间连续提交命令成功受理并合并显示新文件、进程重启恢复历史不恢复 Pending、Markdown 无软换行与物理行号及连接页状态文案正确。
- **唯一下一步**：待 GitHub-hosted `macos-15` runner 池容量恢复后，基于 `61484c4` 重新触发一次完整 `validate-and-build`（`package_macos_candidate=true`），取得同一次 run、同一 attempt（attempt 1）的全部 8 项收据（含 `PACKAGED_ACCEPTANCE.json`），拉回外盘复核摘要与本机解包复验后，交由用户进行真实环境试用确认。不采用跨 attempt `rerun --failed` 凑数，不在验收前合并或发布。

## 2026-12-22 任务栏和连续命令验收

- 当前候选以 [PR #4](https://github.com/lovitus/dragfm-gui/pull/4) 分支记录的提交为准。对应运行、成品摘要和本机结果回填到 [验收记录](https://github.com/lovitus/dragfm-gui/pull/4#issuecomment-7934074472)，按提交及运行次数区分。继续只构建 macOS arm64。
- `0db4ba6` 的 [50958124365](https://github.com/lovitus/dragfm-gui/actions/runs/50958124365) 通过全部八项作业。核对过收据与签名的 arm64 成品 SHA-256 为 `4ddf907919bd0b785e5d37ea11e19e07f88a8c80ca170531d46602e44380a5eb`。该版本本机隔离验收通过目录切换失败恢复、后续命令刷新、双向 cwd、Backspace、目录拖放、冲突取消、队列、重启历史、zsh 登录环境和连接状态。截图中长路径挤掉文件名，多次导航后的提示符仍需单独核对。
- `8e5409e` 的 [50963377981](https://github.com/lovitus/dragfm-gui/actions/runs/50963377981) 通过 hosted 验收，未完成本机验收。它从描述反推文件名，会误解含冒号的主机名及 POSIX 反斜杠。后续 `c1f882d` 的 [50969417477](https://github.com/lovitus/dragfm-gui/actions/runs/50969417477) 第一次在传输完成后拒绝了发往右栏的命令。第二次仅重跑失败作业，原生通过但打包拒绝跨次数的源码收据。两次结果均不能作为成品通过证据。
- 本批从端点路径生成脱敏短标题，保留完整描述，区分查看详情与取消。命令仅在已绑定的同一目录自动刷新时继续受理，完成通知重叠时合并补读。首次加载、导航、换主机及加载失败仍阻止提交。旧版对照要求实际出现命令未受理和任务标题不可见两项行为差异。
- 本批私有证据沿用下方目录，外盘批次为 `dragfm-gui/issue3-cwd-recovery`。下一步核对同次 hosted 对照、原生和解包验收，再用同一成品在新隔离目录复验并回填 [Issue #3 分项](https://github.com/lovitus/dragfm-gui/issues/3#issuecomment-7934283602)。

## 2026-12-22 终端目录确认与连接状态

- 本批从 `140408f` 继续。旧版 [50758326220](https://github.com/lovitus/dragfm-gui/actions/runs/50758326220) 的 8 项作业成功，合并引用 `4fcaaef` 的树与候选一致。归档、解包成品和收据复核一致，macOS arm64 二进制 SHA-256 为 `79a2af7b9caa0f40811c8e0622ec1fa666709b4d906068b5ce1fc76da250cf14`。上轮隔离验收涵盖双 PTY、Backspace、拖入目录、覆盖取消、复制、排队和取消。重启恢复只在 hosted 核对过。
- 旧版实测失败场景为文件栏读取空目录后，Shell 提示符钩子先移除该目录。Shell 留在原目录，文件栏恢复检查超时。新实现等待与本次切换对应的提示符，实际路径不匹配时走已有拒绝恢复流程。普通重复提示符不能确认切换，过期请求不得破坏更新的导航，等待结果期间仍可输入或关闭会话。
- 连接页分别展示停用、仅端点、未登录、本次登录、按主机对缓存及二者同时成立的状态。未修改连接选择策略。原有遮罩旧版对照曾因父提交不符直接退出，不能计为本次红例。移除已结束的历史对照入口，保留正向回归和 Apple Bash 登录检查。
- [50951464753](https://github.com/lovitus/dragfm-gui/actions/runs/50951464753) 的 `f56c517` 对照已命中 Bash、Fish、Zsh 的 `CD_FALSE_SUCCESS` 和连接页的 `UNVERIFIED_RELAY_LABEL`。原测试只要求写入成功，本次补查实际切换结果，保留目录重建后不自动跳转的断言并验证显式重试。前端 115 项、Go 常规 423 和竞态 422 项通过记录。首次 Mac 作业因 hosted 容量未获机器，第二次同一运行已通过原生窗口、下一条命令刷新和真实登录前后状态。打包拒绝了有高危公告的开发依赖 parse5 8.0.1，未生成分发包。
- 保留该次证据，移除已执行的临时对照入口。依照 jsdom 已允许的版本更新锁文件至 parse5 8.1.1 和其必需的 entities 9.0.0。保持原安全检查和所有正向回归。分发及解包验收必须取自修订后的同一提交、同次运行。
- 本批沿用下方私有目录，旧版隔离记录位于其 `.dragfm-native-cwd-old-*` 子目录。新成品目录为外盘 `dragfm-gui/issue3-cwd-recovery`。该轮验收结论见上方 `0db4ba6` 记录。

## 选择性恢复范围

- 入口为 `cmd/dragfm-wails`。验收范围按 [Issue #3](https://github.com/lovitus/dragfm-gui/issues/3) 的 A–P 和 [原始沟通需求](USER_REQUIREMENTS.md) 逐项核对。PR #4 保持草稿，先验证 macOS arm64。
- 从 `9fb0856` 恢复文件栏交互、排队删除校验、配置草稿及遮罩、登录环境、终端目录同步和受保护目标处理。独立保留 `34297c4` 的排序及测试。撤回 `c3a9649` 起实验性的本机传输扩展和相关验收变更。历史证据保留在 `ca4daf9`，中间版本 `e2bd974` 不作交付。
- 同批复审发现两项可观察的错误。目录消失后，旧请求会在后续提示符重新切换目录。配置中不允许转发的会话可能显示为候选。修正后分别检查真实终端的后续工作目录和连接页的策略显示，要求首次对照只接受指定行为失败。
- 可用旧成品 `da86824` 对应工作流 `50535611506`，仅与 `9fb0856` 的产品代码相同。其验证结果不适用于本次组合。没有向用户环境部署，没有合并或发布。
- 本批私有证据沿用 `/Users/fanli/.codex/private/dragfm-issue3-ci-4242e15/`，公开可重建产物使用外盘 `dragfm-gui/issue3-selective-recovery`。凭据及原始验收材料不得提交。
- 尚未核实的项目包括用户实际权限环境、各传输方法独立完成情况、控制机零落盘证据及完整 A–P 验收。工作流的总结果不能替代这些证据。
