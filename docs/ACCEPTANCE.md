# 可复现验收与深度复审

以实际 release commit 为边界。`build.yml`、`ssh-integration.yml`、`platforms.yml` 可独立运行；`release.yml` 组合它们，并在独立 runner 解压后再验一次所有平台的成品。全部测试/build/release 使用 GitHub-hosted runners。测试生成的主机、账号密钥和文件是一次性隔离夹具，不使用用户机器、真实保险库或用户私有服务器。

当前优先 Mac arm64 的候选路径不调用六平台发布器：`build.yml` 汇合 source/test/原 Mac native/一次 SSH 三组，package-only 生成显式 Mac 包，独立 Mac runner 校验完整清单并运行真正解包成品。0d 的两条打包/提取红绿以及 4f 的最终 recorder 四格旧红新绿与真正解包主链均已有实际 hosted 工件，确切源码/产物见当前任务游标。recorder 边界表只验证真实工件输入，不当作 Linux 上的新 Mac 产品执行。原六平台门禁保留用于后续授权交付，以下历史映射不自动批准当前 A–P。

## 2026-12-06 当前证据范围

当前冻结成品为 `ae6bdcd`。Run `47618733128` 的 8 个作业通过，两个取消按钮指定旧红、14 项正控制和当前前端 94 项有实物证据。Mac 原生和真正解包的 26/4/4/8/7 组中新增普通和同名拖放取消验证。两种情况下实际点取消均未新建任务。本机原字节复验恢复了已有历史并重复两个动作，Pending 0、History 26 和实际文件摘要保持一致。候选在 `dist/candidates/ae6bdcd/`，顶层两项和原分发五项校验通过。

`0535c53` 已验证本机目录读取生命周期。撤请求取消实测旧读取仍在，新侧 unit/race 均通过，健康目录正控制成立。本机现场外盘显示权限错误，转到可读目录后双栏和 PTY 恢复。原生跨栏拖放完成 35,148 字节复制，实际落在另一栏未打开的子目录。文件 SHA-256 一致，原有目标文件保持原样。原始外盘等待原因继续跟踪。

前一 `c2fadc3` 通过 run `47609203544` 的 8 个作业，真正解包保留 `def36f3` 的 25/4/4/8/7 检查集合。J 的密码回退增加三项真实旧红新绿和隐式 root 备用密码的指定对照。本机现场验证隔离库解锁、重启后的 History 25/Pending 0、固定指纹 SSH、双栏文件和 PTY、合成文件 SHA-256。一开始恢复外盘保存路径时，列表读取再次等待，改到私有目录后恢复。下方 `def36f3` 取消实测仍是独立证据。

最新交付候选为 def36f3。GitHub-hosted run 47314085736 的 8 个作业成功，原生及真正解包检查集合、分发校验和最终收据均已核对。本机原字节成品的文件传输取消链于 2026-12-06 通过。系统激活候选窗口后，真实拖放显示同名目录确认，先完成 1024 个文件的合并复制，再在第二轮实际传输中确认第二项 Pending。取消第一项后，History 保留未确认的写入关闭与临时文件警告，第二项自动完成。远端内容与本机源 SHA-256 一致，原有目标文件仍存在，原 SSH Shell PID 一致并继续执行，原文件栏可进入刚复制的目录。详见 `CURRENT_TASK.md`。

普通 QueueTransfer 在途 SFTP 取消共用文件栏 transport 的问题已通过 Fork 隔离修复，取消出口保留原清理错误。f56 的指定旧红及清理详情失败继续保留。def36 的真实 SSH、SFTP、OS PTY 在源读和目标写两个方向均通过 unit 和 race 回归，含 Pending、内容 SHA、原连接读写和原 PTY。中转载荷路径为 Source.Open → 256 KiB 缓冲 → Destination.CreateAtomic。

同一进程再次打开此前等待的外盘路径，成功进入子目录，显示两个实际文件，交互 Shell 的 `$PWD` 与文件栏一致。此前目录读取阻塞的根因和旧调用生命周期仍未确定。旧 SSH 会话在传输预检报告 `connection lost` 后已通过现有端点选择恢复。

内存中转的证据范围进一步按现有源码与实际def36工件核对：真实Execute的失败接续/路由局部期限用例通过；RouteFailureRecovery六格实际记录每格16个direct失败后SOCKS恢复；QueuedSFTPTransferCancellation两方向沿真实生产队列，在原子根目录方法不适用后自动进入relay，并完成载荷、取消与Pending内容校验，没有靠跳风险触发这次中转。双SSH中转和双保护队列另有真实内容/移动门禁证据。生产plan固定将ControllerRelay放在最后，池/Hans耗尽返回错误，共用失败分类；取消与不可重试安全原因必须停止，不能强行中转。尚未观察“同一次双SSH任务中所有代理、跳板及两个Hans角色都物理网络失败后中转”这一精确组合，但它不是原需求唯一证法，不据此新增全失败矩阵、测试-only提交或把M重新判为未实现。也不将组合证据写成上述未运行场景已经实测。

其它边界保留：Apple系统Bash3.2原生login/logout等价性未闭合；未知远端退出/partial清理继续报告；其它平台等待用户认可当前Mac后再构建。不把具体未验边界扩大为“任意环境未测所以永不完成”，也不因子链通过自动批准整PR、合并或发布。

### Issue #3 前一候选证据索引

本次核对的源码为 `def36f3c207bb22bb4c631b5d59e53e21d84c6ab`，tree 为 `f1383297585436d7df55026c79a7a503aae51baf`。原生、普通启动、最终解包验收及三组真实 SSH 报告来自 run `47314085736`。重新校验候选分发目录的两项和发布包的五项，全部匹配。以下状态只适用于对应条目和当前交付范围。

| 项 | 当前证据和结论 |
|---|---|
| A 文件浏览 | 当前 Mac 原生报告检查双栏路径局部编辑、mtime 排序、深处滚动、实际元数据、双击与返回。实际 SSH 与 POSIX 回退覆盖隐藏项。此前等待的外盘路径在本机可重新访问，首次卡住的原因仍未知。 |
| B 拖放 | 当前 Mac 原生检查目录和空白投放、无整页文字选中、同名确认、移动验证和目录合并。本机成品又经真实拖放完成 1024 文件合并，并在第二轮见到运行中取消。 |
| C 快捷键与布局 | 当前 Mac 原生检查无选中 Backspace、输入与终端按键、d/h、三主题、最小窗口第三栏及左右终端内容边界。 |
| D 交互 Shell | 当前 Mac 原生执行 zprofile 变量和 zshrc 函数，涵盖双向 cwd、拒绝向编辑中 ZLE 注入以及重新同步。标准 GNU Bash 的六格真实 PTY 回归和实际远端登录对照已通过。Apple `/bin/bash` 仍通过 rcfile 加载 profile，在依赖 `shopt -q login_shell` 的配置里与原生登录有具体差异。 |
| E 任务队列 | 当前 Mac 原生和重启报告覆盖 Running/Pending/History、失败、取消和 Pending 不恢复。真实 SSH 命令取消及流式输出回归通过。本机成品另验证传输中取消、Pending 接续、目标哈希和原 SSH PTY。 |
| F Markdown | 当前 Mac 实际 CodeMirror/RPC 保存、物理行号和遮罩通过。Go 的 Markdown 往返、元数据和路径语法回归覆盖严格格式、逐跳私钥位置及 SOCKS 密码字符。配置交互中有明确标注的 DOM 动作。 |
| G 配置与池管理 | 实际连接面板支持逐条测试、排序、启用和停用、忘记缓存。真实 SSH 选定 SOCKS、禁用及成功后失效重探通过。`TestConfigEditInvalidatesOnlyAffectedSessionAndRelayCache` 与元数据回归验证编辑生效范围。 |
| H 保险库 | 普通无参数 Mac 启动的七项检查覆盖相邻和系统路径、错误密码、手动锁定及重启。`vault.go` 使用 Argon2id 和 XChaCha20-Poly1305。`TestComposedSSHRouteCredentialsBelongToOriginalSession` 通过实际 SSH 验证仅会话、明确保存及失败不持久化。 |
| I 预检与同机 | `TestHostedClonedMachineIDCannotRedirectCopyOrMove`、`TestHostedSameSSHDChrootsCannotRedirectMove`、`TestSameMachineCopyUsesCP`、`TestSameMachineMoveUsesRename`，加上源路径/空间和工具探测回归，覆盖同机判定与保源门禁。 |
| J 直传及认证 | 当前真实矩阵覆盖直接传输方法、方向、权限，另有双端保护、声明的 root 私钥及普通发起端免密。现有 `routeForHostContext` 会用会话缓存密码替换保存密码，FlySSH 每跳只得到一个密码。缓存密码失效后直接进入交互提示或报告失败，缺少保存密码的自动回退。 |
| K 代理与跳板 | 实际发起端的三次探测与中位排序由代码和边界回归覆盖，真实矩阵、故障恢复与缓存失效场景通过。默认只尝试成功会话和记住的路由。 |
| L Hans | 正式 v1.7.0 release 的四架构下载和摘要固定在构建脚本。当前三组 SSH 报告中，Hans 实际 TCP 数据面 2 个角色 × 4 种方法通过。 |
| M 内存中转 | `Source.Open` → 256 KiB 缓冲 → 目标 `CreateAtomic`。双 SSH 双保护队列、实际 Mac 目录合并、取消及目标 SHA 有证据，控制机载荷 I/O 未做全系统追踪。 |
| N 移动与清理 | 当前 Mac 覆盖移动、独立文件校验，真实 SSH 覆盖源别名、身份变化、耐久性失败保源和合法标记回收。本机写端退出未确认时保留临时文件警告。 |
| O 嵌入与复用 | 构建脚本固定四种 Linux agent/Hans，并经加密 stdin 传递任务消息。当前 SSH 报告覆盖 SFTP/POSIX、指纹变化、上传校验与远端资源回收，FlySSH 兼容收据 27 项通过，含无 `-p` 默认目录权限。四种远端 CPU 的实机执行未做穷举。 |
| P macOS arm64 成品 | 候选包含原字节单文件、源码、许可证、SHA256SUMS 和最终解包验收。实际读取最终收据核对源码、tree、run 和 binary 摘要，本机又操作同字节成品。其余平台按用户已指定的顺序交付。 |

该索引对应 def36f3。上方 c2fadc3 最终证据已补齐 J 所列的回退差异。D 和外盘读取继续跟踪。此索引不覆盖 PR 合并、发布或其它平台认可。

## 2026-12-03 31fb技术链闭合与编辑态遮罩收尾

31fb候选`31fb6cc229d60bc1a0fbdca579ad358ad62235a5`的唯一run`47093504311`全部success。已收取实际前端/Go/race/SSH、Mac原生、完整bundle及真正解包收据；7个producer和最终receipt同candidate/tree/event/run/attempt。固定manifest=`d7565f4459618869d45d100648634af46e89cde99f053719a9fb332d7da31898`，实际原字节binary=`2c9738776da6e489569fe7f3cfc33c56ce152dab5da41f5cf50f9e951d07375a`；audit0、前端62、Go unit193/race192根、三SSH37根和SDK27项通过。原生与真正解包的24/4/4/8/7检查集合一致。模块角色直接核对有限工件，解包阶段只上传脱敏收据，不能冒称重新读到未上传的全部原始日志或截图。

外部角色随后补回的密码遮罩P2不在这些已测编辑状态中：合法SSH路由删除地址后缀，或编辑为未闭合引号/转义，可能显露原密码；SOCKS同类不完整尾部和字面URL前缀也需保守处理。ba8dfe4的run47101580529已实际取得20项指定遮罩旧红及17项控制通过，但临时读报告入口因Vitest给组件标题加单引号而失败，正式当前绿和Mac未跑。原false报告保留；修正标题识别不改产品或实际断言，不复跑已成立旧红，下一候选仅继续永久当前绿与原交付链。原角色静态复审7377755437确认源码修正成立，不冒称运行验收。正常无认证SOCKS地址及可见私钥不能因兜底被破坏；按有效语法解释的歧义输入不承诺猜测意图。

终端拒绝cd后的真实恢复证据已成立；现有截图和最终收据仍不足以确认所有滚动历史行都没有显示残留。没有发现新的确定产品阻断，也不把底部完整提示符或workflow绿冒充这项显示完整性已经验收。正常自动cd转录保留；用户实际Shell/跳板环境未验。

## 前序：97bf原生通过及依赖安全收尾

本轮发现并修复的路径不沿用 4242 的 PASS：握手停滞/取消；目录读取失败或乱序连接导致操作端点与画面不符；busy 拒绝及主机切换失败后的 cwd 恢复；含 `@` 的 SSH 密码遮罩；失效确认撤回；无响应远端 PTY 阻塞锁定。候选 `97bf3e360bb499b72b153f890748040f28ebb65f` 的 [run47087115044](https://github.com/lovitus/dragfm-gui/actions/runs/47087115044) 现为completed/failure：完整回归、三SSH和Mac构建/原生通过；package因5个受影响前端依赖被audit=0门禁拒绝，verify-packaged未执行。不能将已通过的技术子链扩大为整批通过。

同事件限定撤回的53项指定行为失败与19项正控制摘要成立，随后正式前端62项通过，Go unit193根/race192根无fail或用例skip，本批36项Go指定失败及4项控制均在当前unit/race逐名pass；sudo3根各重复20次通过。三SSH37根/204含子项通过，与旧候选用例集合一致。事件 `204d6af510bfb0dfa76e86d18ccafee27c785e8f` 的parents=基线+候选、tree一致；test七文件及SSH六文件实际摘要分别经原固定角色独立核对。旧侧保留的是producer检查后的脱敏摘要，不宣称独立重读了未保存的每条原始断言。

上一候选126699b在late-challenge旧红入口失败、未执行当前绿或Mac。首次修正将会漏掉 `String(Error)` 前缀的文本查询改为新提示框完全无alert，保持原行为要求并保存判定前诊断；97bf该侧实际 `exit=1`、唯一指定失败marker成立，当前对应两项测试通过。旧失败证据保留，不倒改为成功。

97bf原生实际24/4/4/8/7项通过；ZLE限定旧侧在拒绝导航、Shell未变、原命令只执行一次及新提示符已产生四前提成立后，仅在指定文件栏恢复阶段超时；当前四前提与browserReconciled全部成立。左右各7次OS滚轮、深处元数据/单选/双击/空白Backspace/cwd和滚动复位成立。原native/product/source三收据同事件，13文件摘要经原terminal角色独立核对；原生与实际Mac二进制SHA一致为 `eb40179fa09214b9531923bc7ff65d0f974c5550bfe697aef2e71ce457571184`。部分配置/恢复动作明确为DOM/RPC，不扩称全OS输入；对照侧只有脱敏收据，不能声称独立重算未交付的控制二进制。

同批安全收尾仅更新受影响构建/测试依赖及必需联动，保持原产品逻辑与所有永久验收。97bf指定旧红和其当前绿已收齐，下一候选不再重复两项一次性调用；新的锁文件、bundler产物、audit=0和真正解包成品仍须新候选hosted证明，不用旧绿色代替。官方依据和精确版本见 `ISSUE3_CANDIDATE.md`。

失败方式清单包括：TOFU 人工等待被网络预算误杀、成功连接计时器或 rekey 错误关闭会话、旧导航覆盖新连接、队列沿可变主机名/目录运行、取消共享 List 杀掉已排队任务、旧 cd 拒绝清除新导航、失败切换丢失旧 Shell cwd、取消提示仍可操作，以及锁定清理卡在兜底之前。

指定旧红用同事件独占 hosted worktree 撤回有限修复，接口兼容与实际 SSH/文件系统/组件对象保留；不同于未修改历史二进制。回归包含真实 TCP banner/KEX、多跳/独立连接、真实 SSH 延迟目录返回、真实本机排队命令，以及真实 Workspace—TerminalPane 乱序交互。原生 ZLE 场景验证编辑中拒绝 cd、原命令只执行一次、下一真实提示符恢复文件栏。编译、前提建立失败或包超时均不是有效红。

所有现有永久正向门禁继续运行，旧 A/O/P 对照不重复。只有当前源码的完整主流程与真正解包的 macOS arm64 成品通过后，才交付新原字节；未验的用户实际环境与延期项仍明确保留。可读自动 cd 转录按既有设计保留，不再作为必须澄清的实施阻塞。

## 验收映射

| 要求 | 当前可执行证据 |
|---|---|
| 实际 Wails/RPC，不允许模拟成功 | `api.test.ts`；`native-smoke.js`；`portable-smoke.js` |
| 双栏、目录/空白拖放、复制/移动/覆盖/合并、无选中 Backspace、d/h | Workspace 组件回归；macOS SSH native suite；六平台 local native suite；独立文件系统 SHA-256 核对 |
| 可见行不能重叠或被遮挡，权限/大小/时间不能丢失，大目录不创建全部 DOM | `FilePaneVirtualization.test.tsx`；native `elementFromPoint` 命中和真实矩形范围检查 |
| 单 worker、Pending/Running、取消、快照修复、History、重启 | `internal/jobs` 并发/race 测试；`TestHostedSSHQueueAndHistory`；native 两次/三次进程启动 |
| 登录 PTY、cwd 双向同步、编辑中不注入 cd、陈旧事件不逆转新导航 | endpoint PTY tests；CWD gate/序号/事件排序组件测试；native xterm paste/Enter、目录往返 |
| 严格 Markdown、物理行号、密码遮罩切换不能清空草稿、vault 私钥 | config/routespec tests；`ConfigEditorComponent.test.tsx`；macOS native 编辑/保存/重连 |
| 真实非 root sudo 和受保护本机下载 | `TestHostedNonRootSudoTransfers`；native protected-local copy / declined-sudo move |
| direct/SOCKS/SSH relay 四方向/权限、四方法 | `TestHostedReviewedTransportMatrix`：3 层 × 2 权限 × 2 方向 × 4 方法 = 48 |
| 官方 Hans、反转角色与每种方法 | `TestHostedReviewedHansRolesAndMethods`：2 角色 × 4 方法 = 8；官方二进制实际 TCP 数据平面 |
| 真实失败回退、缓存不遍历所有主机 | `TestHostedReviewedRouteFailureRecovery`（隔离容器实际 iptables 阻断）；`TestHostedReviewedFailedRelayCacheReprobes`（禁用缓存失效并重新探测可用会话） |
| 源变更不删除、目标原子发布、目录合并、控制机不落盘中转 | transfer manifests/no-replace/source mutation tests；真实方法矩阵文件哈希与元数据核验；有界流实现 |
| 取消必须及时返回而非等待 sleep 自然结束 | `TestHostedSSHCommandCancellationLatency`；local child-process cancellation；native 五秒取消上限 |
| 无响应 SFTP 不阻塞 Lock | `TestStalledSFTPRequestIsCancelled`，实际 SSH 连接经暂停转发器；idle reader cancellation 不关闭无关会话 |
| 归档不能通过符号链接写出暂存目录 | `archive_receive_test.go` 的绝对/相对链接、根链接、重复根、空归档、损坏/截断 gzip、只读目录用例 |
| vault 恶意 KDF 参数、巨型密文、原子写入、脱敏 | `internal/vault` 与 `internal/webgui` 回归；bare master-password 与所有已知配置秘密脱敏 |
| Windows 不能把替换文件当原 inode、PTY 可退出 | `TestWindowsFileIdentitySurvivesRenameAndDetectsReplacement`；原生 ConPTY；quoted PowerShell LiteralPath |
| 六平台不是编译即成功 | 每个 runner 的 GOHOSTOS/GOHOSTARCH 断言、实际 Wails 窗口、文件与 PTY 操作、退出并重启 |
| 发布不是上传即成功 | 源码/二进制/证据 SHA 一致；六平台解压后二次验收；上传后下载所有 assets 并验证校验和；最后才解除 draft |

## 本轮复审修复的关键问题

1. 老的事件管道可阻塞 worker；取消与 Pending/Running 切换存在缝隙。现在原子状态变更、单 dispatcher、可恢复快照与递增 revision 保证 UI 丢事件不破坏队列最终状态。
2. 之前重写 FilePane 后未与 CSS 同步，绝对定位行没有 offset，截图中全部重叠。恢复虚拟列表并加入真实坐标命中检查；不能用合成 click 成功冒充可用布局。
3. 自动 refresh、旧 cwd prompt 和已保存 SSH 标签可能分别撤销新导航、清除新选择或过早启动本地 PTY。以 endpoint-ready、导航 gate、事件序号和保留最新有效 selection 修复。
4. SSH CancelJob 曾只 Close channel 后无界等待，Local.Exec 曾留下持有管道的子进程。现在取消 owned process group/SSH command，有限等待后关闭失效 transport，并实测延迟。
5. SFTP 没有请求取消接口；当前只为进行中的 I/O 注册 transport cancellation，不让空闲已取消 reader 影响其他会话。
6. 词法路径检查挡不住目录别名隐藏的自复制，归档词法检查挡不住先放 symlink 后写文件。加入物理父目录解析和 `os.Root` 限域写入，保留最终 symlink 本身的语义。
7. Windows 本机版本标识、PowerShell 导航和 PTY 等待生命周期需真正平台实现；不以“交叉编译成功”替代运行验证。
8. remote machine-id、能力与文件版本探测有时间/大小上限；缺少 Linux machine-id 时按跨机安全路径处理，不伪造机器身份。
9. 凭据不进入 argv/环境/日志；master password 也纳入已知秘密脱敏。代理 ncat 使用加密载体，不通过把口令塞进 CLI 来勾完成项。
10. 发布包含确切对应源码与许可证，检查发布分支没有前进，杜绝把旧 runner 的成品作为新提交发布。

## 解释证据

Go JSON 中父测试与子测试分别计数，不能把累计 pass 数当独立场景数。任务 wire-byte 活性可能含协议开销，不能除以文件大小伪造进度。原生自动化是实际 desktop webview 加受控输入，不是人工长期试用；签名/公证边界见 `UNFINISHED.md`。

## A/O 契约收口（4242完整Mac通过，角落异常释放未注入）

本批沿既有原生与真实 SSH 入口补证据，不新增产品方向、平台或外部 CLI 框架。没有本地测试、构建或 GUI；以下保留执行设计，真实7ed边界与未验范围见本节末尾，不将设计当PASS。原角色的 [A/O 集中设计复核](https://github.com/lovitus/dragfm-gui/pull/4#issuecomment-5907117332)来自冻结4f与提供的设计；其后7ed实现复审只读新冻结源码，未读本批CI/私有工件，证据层次分开。

A 的真实 fixture 单独放在 `browse-many`：192 项、明确文件大小/模式、准备内容之后才写入唯一 mtime。原 OS 输入器在左右 Local/SSH 栏逐项证明：深处文件与目录最初未渲染 → 滚轮在该栏且可信 → 到达深处 viewport 区域 → 条目真实渲染 → 独立矩形/elementFromPoint 命中 → 元数据正确 → 原生选中文件/双击进入目录 → 空白 Backspace 返回、PTY cwd 同步和滚动复位。没有设置 scrollTop、scrollIntoView 或合成滚动；主机/路径导航仍按既有 DOM 口径，不把它们伪称 OS 输入。最大 24 次滚轮与原主入口期限固定，不能为冲绿追加动作或延长等待。

`file-layout-contrast.py` 在独占同事件 worktree 只撤回已知虚拟行 offset 修复，并使用同一构建和原生入口。只有前述滚动及深处渲染前提成立后，在 `left scrolled deep entries are hit-testable` 指定边界实际失败才算红；其它失败不能算。临时控制构建的真实哈希、补丁哈希和有限行为证据单独记录；不称未修改旧版 4f 有此 bug，也不把 Linux 的输入对照当 Mac GUI 执行。当前成品的原 native 与真正解包 native 都必须通过同一新增动作。

O 的已有真实 nil-prefix 证据是 `TestHostedQueuedSCPPreservesDistinctWhitespaceNames/newline=false`：`runFlySSHSCP` 的公开 RunContext/Run 不设置 RemoteCommandPrefix，实际 OpenSSH 队列必须选择 `direct · target-pull · scp` 并核对名称和内容。GUI 使用 `-p`，因此不能用它证明无 `-p` 新目录权限契约。

`flyssh-compatibility.py` 取得固定上游 f614 的 `spec_test.go`、`scp_integration_test.go` 和 `internal/testkit/netkit.go`，逐个核对原字节 SHA；只补测试支持元数据，不替换当前 vendored SDK 的非测试实现。上游原用例复用其真实 loopback Go SSH 和系统 shell/scp，不说成 OpenSSH sshd 或外部 FlySSH CLI 的全功能运行；既有上游正例不编造旧缺陷红。新增 default-directory driver 通过公开 FromOptions/Run、无 prefix/无 `-p`，核对真实内容、新目录 `0550`、已有目录保持 `0770` 与文件 `0640`；umask `0027` 只在一次子进程设置并恢复，root 不跳过而失败关闭。

无 `-p` 的新增检查通过同一次临时对照只撤回目录临时 owner-write：源实际可读、新目标已建 `0550` 且叶文件不存在、错误确属权限失败，同时已有目录控制仍能传入内容且模式不变，才接受指定红；编译、fixture、认证或其它失败不算。整批走读另发现 receiveFile 无条件 Chmod 会绕过实际文件 umask，不能把正确 `0640` 期望改为 `0644` 冲绿。当前上游 HEAD `9f299339930bbb7589ad0596f699d0d5ba7a5bc9` 的该分支也未修；依据 [OpenSSH 官方 sink](https://github.com/openssh/openssh-portable/blob/master/scp.c)，产品最小修正为只在显式 `-p` 时恢复源模式。第二指定撤回只恢复旧无条件 chmod，实际内容与目录模式均正确后，新/已有目录内的两个新叶文件都被放宽为 `0644` 才算红；其它失败不算。

每次对照结束还原当前 SDK 原字节、校验非测试源码 SHA 未变化，最终运行未改动的上游兼容正例与相同 driver 取得新绿；原 `-p` 用例也必须继续通过。这里是待执行设计，不是红绿已经成立。AgentTimeout 零值默认分支的静态映射不冒称真实 agent 延迟测试；不扩 CPU/平台或无凭据的硬件矩阵。

本批仅在当前完整候选分支挂临时 A/O 对照，成功后下次真实完整冻结撤下，不为撤入口另推微提交。统一主门禁仍要求原 source/test/Mac/SSH 成功及当前分支对照成功；已完成 4f recorder 固定旧侧不重跑，永久拒绝/提取门禁保留。产品只修默认 SCP 的文件 umask，不声称 GUI 外观或终端残留有新变化；D/F4 仍是独立的人类判据。

冻结 7ed 的[集中实施复审](https://github.com/lovitus/dragfm-gui/pull/4#issuecomment-5908173160)限定确认接线与未发现新增P1/P2，不替代运行证据；角色未读本轮CI/私有工件。driver的existing是已有目录内新建叶文件，不写成已经覆盖既有叶文件权限；A显式mtime核对的是深处文件，不外推全部192项。隔离撤回版另行构建，其二进制不进入正式收据/候选bundle；不能宣传整个run绝无第二次构建。当前成品含vendor权限改动，不沿用4f原字节或PASS。

### 历史：7ed 实测边界与原生双击修正

[主run36694314681](https://github.com/lovitus/dragfm-gui/actions/runs/36694314681)实际失败，根已下载核对工件；其GitHub event/parents/tree与7ed绑定。O两项指定撤回已旧红→当前绿，固定上游兼容用例及原`-p`通过。A撤回侧在真实wheel7次/top1880、深处区域与条目已渲染后按指定hit-test失败；当前同一边界与元数据/单选已通过，但随后真实double-click=1只得到普通click，可信dblclick=0并在其原20秒阶段超时。右栏大目录动作、后续传输/恢复与真正解包没有运行，不假称完整A或Mac通过。

原PyAutoGUI0.9.54的Mac发送器将双击发成两次单击，与[上游尚未合并PR949](https://github.com/asweigart/pyautogui/pull/949)及[Apple click-state定义](https://developer.apple.com/documentation/coregraphics/cgeventfield/mouseeventclickstate?language=objc)相符。准备的有限修正只在同一个double-click动作内给原四次物理down/up标记1,1,2,2；原guards/实机目标/失败关闭/owned-button清理保留，临时post包装finally恢复。不改DOM断言、导航/期望、输入次数或期限，不添加新的wrapper测试框架；修正后的同一完整native流程仍待hosted。

一次性A指定旧失败及两项O红绿已经留在7ed不可变记录；下一完整候选撤其临时调用，避免重新计算旧红，永久大目录native动作、上游/current正例与全部主门禁继续执行。A完整当前绿和同事件真正解包Mac必须取得后才谈本批技术收口，不以局部PASS包装主入口。

### 749完整当前绿与最小清理收尾

[749 run36698319439](https://github.com/lovitus/dragfm-gui/actions/runs/36698319439)已成功且实际工件核验完成。左右栏各7次真实wheel/top1880，深处渲染/独立hit-test/文件0640、8KiB、分钟mtime/单选成立；可信dblclick2、原输入动作2、click-state-event8，目录进入/cwd/空白Backspace返回和scroll0均通过。主native和真正解包native均exercise23/restore4/changed-key4/文件系统8/普通无参数库启动7项成功。后者是受绑定脱敏摘要，不假称已读逐栏原始字段；DOM路径动作和单个深处文件mtime范围不扩大。固定f614上游/current默认driver27项pass，三SSH37根pass、Go/race/重复sudo无fail。event=`f669a91c99d4c5ff28870c1f1ffa8304ab88a7fe`与749head/tree及全部producer/最终收据绑定，实际成品/native/收据SHA=`49edec095d04a2529d6bccf763ea7128b8b33a73180aed675683193dedbf86a6`，五项bundle校验OK。

[749集中源码复审](https://github.com/lovitus/dragfm-gui/pull/4#issuecomment-5908769071)接受有限click-state方向，并提出条件性owned-release P2，未运行复现、未独立读本轮CI。设计失败方式：down后fail-safe挡up、公共mouseUp再次被挡；释放自身失败掩盖原动作；phase/final清理抛错阻断原证据。最小修正只在原post恢复后、当前坐标发送一次owned left-up；不关FAILSAFE、移动、重新激活、补down或重打动作，成功post不冒称OS回执。原动作和cleanup错误分开记录，phase保留renderer/input错误，final释放失败必须失败而不是PASS。上游position只读getter不调用fail-safe；新增mock/源码匹配测试不适用，没有添加。修正仍须冻结后完整原生门禁；corner-specific故障注入明确未验，不以普通流程绿色销账该边界。D/F4和重要移动警示保留，A–P不自动勾选。

### 4242收尾后的实际主链

[run36703312685](https://github.com/lovitus/dragfm-gui/actions/runs/36703312685)已成功，全部实际工件已私有下载/核对，event=`c6c6f6e562036314565b48b27361e6dbe74a159a`经GitHub gitcommit核对parents=基线+4242/tree=bef843c4一致。七producer/最终收据同run/attempt/head/event/tree；SDK27项、三SSH37根pass，Go/race/重复sudo无fail，原native/真正解包native23/4/4/8/7项成功，真实可信dblclick2/wheel15及两栏深处完整动作成立。实际成品/native/归档提取/收据SHA仍为上述49ed，复制后的五项bundle校验OK，源码含GPLv3/FlySSH MIT/Hans1.7源码许可，证据ZIP仅VALIDATION.json。原字节交付在dist/candidates/4242e15，没有本地重建、重签名、GUI或覆盖旧保险库；不是用户跳板环境验收。

[4242集中复审5909566997](https://github.com/lovitus/dragfm-gui/pull/4#issuecomment-5909566997)确认具体fail-safe重入P2在实现上修正，限定增量无新增P1/P2；它只读源码，不独立读CI。普通流程没有owned-release-posts，corner-specific行为仍未验；一次是每次close最多一次post，失败保留ownership后既有phase/final可能再清理，不是重放动作。诊断落盘的多重失败P3与既有取证边界统一延期，见postponed-tasks.md，不新增框架/对照/平台或单独提交。技术正常绿与异常边界未验并存，D/F4和人类实际环境确认仍需保留，不自动批准A–P。

## Issue #3 A–P 只读审计快照（2026-09-30，未结案）

需求逐条来自原始沟通与 Issue #3，不重新缩成当前已完成的小范围。本次实际读取了 0d 的 native/普通启动/三组 SSH/Go 工件、真实截图及对应源码，随后也收取核对 4f 同一主 run 的实际工件；4f 的 `cmd/internal/frontend/vendor` 与 0d 无差异，旧证据不冒充新证据。新四格 recorder 对照和真正解包 Mac 主链已有当前事实。当前唯一源码/运行游标仍见 `CURRENT_TASK.md`，本表不是第二个任务游标。

下表是历史证据与当时缺口索引，不是当前待办或第二游标。A/O及后续D/E/C已闭合项以上方当前证据与`CURRENT_TASK.md`为准；保留旧表不表示要重复实施或复跑。不自动修改GitHub复选框，只有完整契约被其对应证据覆盖、交叉复审并核对未验边界后才能结案。

| 项 | 当前可定位的实际证据 | 尚不能据此宣称的范围 |
|---|---|---|
| A 文件浏览 | native 的本机/SSH mtime 排序、真实 OS 路径局部替换/Enter；截图可见权限/大小/时间；`TestLocalListMatchesModificationOrder` 与真实 SFTP/POSIX 回退检查隐藏项；10,000 行虚拟化组件行为 | 仅大目录滚动/深处条目操作仍欠真实 OS 动作；端点隐藏项已具备行为证据，不笼统挂为未验；不扩大到任意文件名/性能矩阵 |
| B 拖放 | native 的 OS 目录拖放、空白受保护目标、覆盖移动与目录合并；拖放时真实 document selection 为空；独立文件系统核对 | native 通过只覆盖所列交互/文件，不外推所有冲突类型或用户私有目录 |
| C 按键/布局 | 无选中 Backspace、输入框/终端 Backspace、h/d、三主题均有 OS 动作；最小窗口三栏控件/History 点击与截图 | 主机选择等 DOM 操作仍明确记 DOM，不冒充 OS；不新增横屏/其它设备矩阵 |
| D PTY/cwd | zprofile 变量和 zshrc 函数经 OS xterm 输入实际执行；20 轮真实 SSH PTY 导航/命令/resize、编辑/运行拒绝；native 双向 cwd | 只验最后一行完整不能证明所有历史随机碎片均无；截图保留正常 cd 转录，呈现选择仍待人类，不清空历史或修改预期结案 |
| E 队列 | native 一笔 Running/一笔 Pending 同时可见、OS 排队取消与运行取消、实际字节/History、重启不恢复 Pending；命令流式与凭据边界回归 | wire 活性与文件字节必须继续区分；不能把方法标签/动画当成传输推进 |
| F Markdown | native CodeMirror 保存/物理行号/遮罩；真实配置解析无空行、多跳与 vault key 位置、SOCKS 字节回归 | DOM 配置动作与真实 RPC 是对应口径，不宣传每个配置控件都经 OS 输入 |
| G 管理/低暴露 | 配置身份/字段删除与缓存失效回归；真实选中 SOCKS 登录/禁用、双端授权/root key；成功跳板缓存复用与失效重探 E2E | 自动候选限定已成功登录会话/已批准缓存，不扫描所有保存主机；每种编辑字段与旧凭据绑定须逐项覆盖，不只看测试总量 |
| H vault | 普通无参数启动 7 项/5 次真实进程，错误密码/手动锁定/重启与程序旁/系统回退优先；真实库头私有访问/正文无明文密码；KDF/迁移回归 | Argon2id/XChaCha20 与显式保存语义仍需源码/具体凭据回归共同证明，不以“看到解锁页”代表全部 H |
| I 预检/同机 | 真实克隆 machine-id 与同 sshd 不同 chroot 保源；预检快照/相对路径/空间能力；实际 cp/mv 行为回归 | 不以 machine-id 单独判同机；不能把不可得的 inode/空间伪造为已知 |
| J 直接/权限 | 48 格真实方法矩阵含 direct；双端受保护队列、普通发起用户免密、root vault key、端口重选与 sudo 拒绝保源 | 48 格本身不是双端同时保护证据；“免密→会话→保存”须按独立凭据用例和实际路由归属核对 |
| K 池/缓存 | 源码从实际两端各三次探测取成功样本中位；真实 SOCKS/SSH 方法矩阵、缓存优先无多余探测、失效重新探测 | median 排序表与实际网络 E2E 范围分开；不把控制机登录 RTT 冒充远端 TCP RTT |
| L Hans | 官方 v1.7.0 实际 TCP 数据平面的 2 角色×4 方法；高权 server/无 TUN client、require-v5、指纹/口令 fd 和范围清理源码 | 资源 SHA 不能单独证明隧道可用；测试角色结果不等于用户已批准所有临时网络影响 |
| M 内存中转 | 双端受保护队列在明确跳过网络风险后实际使用 controller-memory-relay 并核对目标内容/所有权；源码从 Source.Open 经256KiB缓冲直接写 Destination.CreateAtomic，partial在目标端；目录合并/取消回归 | 网络阻断 RouteFailureRecovery 的实际 winner 是SOCKS，不算“全部网络失败→内存”证据；没有控制机全系统I/O追踪，不能冒称做过该观测；目标partial不是中间落盘 |
| N 移动/清理 | native 覆盖移动及独立 SHA；真实同数据别名/身份丢失/耐久同步失败保源；未知退出、合法标记、部分文件/进程清理回归 | 不把复制成功当允许删源；失联不能保证即刻删除所有远端资源，重要移动警示尚未解除 |
| O 嵌入/协议 | 四类 Linux agent/Hans 资源构建与格式/哈希检查；真实 SFTP/POSIX 回退、多跳认证/指纹变化阻断；FlySSH vendored connector/transfer 复用 | 不是四种 CPU 实际远端执行；只欠本地补丁影响的默认公开CLI调用契约证据映射，不认定CLI已坏、不扩为外部CLI全功能认证 |
| P 当前 Mac 交付 | 4f 真正单 Mac 归档/源码/许可/五项完整校验、四格 recorder 旧红新绿与最终固定 manifest；独立解包 Mac 原入口已通过；原角色集中结论限定认可具体P2与当前Mac技术交付链 | 技术P不等于整PR/A–P或人类认可；未发布/合并或新增其它平台构建 |

同一固定角色的[集中结论 `5906481045`](https://github.com/lovitus/dragfm-gui/pull/4#issuecomment-5906481045)已经收取：当前P技术链与限定P2可认可，B/C/E/F/G/H/I/J/K/L/M/N所列原契约证据足够，但不是任意环境认证；剩余具体证据缺口仅A原生大目录动作、O默认CLI契约映射，D/F4是独立人类判据。评审独立走读冻结源码/正式索引，并引用本线程的实际运行事实，没有独立读取CI/私有工件。下一步限定为A/O一个完整收口批次，不逐行建角色/提交，也不自动修改Issue勾选或解除重要移动警示。

审计口径更正：M 的控制机路径证据来自双保护队列与实际流式源码，不来自网络阻断回退用例；后者明确断言 SOCKS 成功。此更正只修本索引的证据归属，不改变产品/测试预期，也不把“风险跳过”冒充“所有方法均实际尝试失败”。
