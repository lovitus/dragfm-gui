# Issue #3 当前交付游标

## 2026-12-25 切换 macOS arm64 hosted runner 至 macos-26 推进全 8 项收口

- 2026-12-25 再次基于 `61484c4` 触发 [51706563653](https://github.com/lovitus/dragfm-gui/actions/runs/51706563653)（第 6 次运行），`build-macos-arm64`（job `159843006651`）仍在 `macos-15` 排队 15 分钟后 0 步取消。经用户确认，本批仅将工作流中的 macOS arm64 hosted runner 由缩容的 `macos-15` 切换至主力免费池 `macos-26`（保留 `MACOSX_DEPLOYMENT_TARGET=11.0` 与 `macos-15-intel`），同时清理已于 `51014504868` 完成的 `0db4ba6` 一次性对照入口，并合入 [HANDOFF.md](HANDOFF.md) 与本文档更新；产品应用代码较 `61484c4` 无变动。
- 下一步：在新的 `macos-26` hosted 运行取得同一次 run、同一 attempt（attempt 1）的全部 8 项成功收据（含 `PACKAGED_ACCEPTANCE.json`），拉回外盘核对 `PROVENANCE.json`、`SHA256SUMS`、二进制 SHA-256、Mach-O arm64 与 `codesign`，并用本次解包成品补完本机双阶段隔离交互验收，随后回填 PR #4 与 Issue #3。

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
