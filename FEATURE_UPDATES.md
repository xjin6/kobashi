# Kobashi Feature Updates

这份文件是 Kobashi 的能力清单和增量更新记录，供后续维护及 TokenX 对齐使用。
它记录实际行为、实现入口、验证方式和适用范围；TokenX 可以先按稳定的 `KB-*`
编号核对能力，再阅读上次同步日期之后的更新。

基线核对日期：**2026-12-07**。版本字段为正式版 **3.0.0**，原生源码以
已发布 **v2.4.3** 的行为为迁移基准。v3.0.0 构建与发布状态见最新记录。这里的
“源码已具备”不代表所有历史能力都在每个平台重新实测，具体构建与验证状态见最新
更新记录。
本文没有检查 TokenX 当前源码，因此不预设它缺少哪些能力。

## 每次更新的维护规则

每次新增功能、修复用户可见问题、调整兼容性、UI/尺寸/交互或打包与生命周期行为，
都要在同一次改动中维护本文：新增日期记录，并同步修改受影响的基线条目。
保留既有记录及能力编号；删除或替代的行为也要明确注明。

每条更新至少包含：**能力编号、问题/触发条件、更新后的行为、实现入口、实际验证、
限制/生效条件、TokenX 对齐要点**。版本、打包、发布状态分别记录，不把测试文件的
存在写成“本次测试已通过”。纯文档整理可以补充已有条目，无须制造功能更新。
此约定同时写入 [AGENTS.md](AGENTS.md) 和 [CLAUDE.md](CLAUDE.md)。

## 当前能力基线

**原生迁移分支说明（2026-12-06）：** 下列能力已有共享 Go 核心与 Cocoa/Win32
实现。原有 JS 和 Node 测试保留作 v2.4.3 行为对照，不进入原生安装包；条目里的
旧 JS 链接是参考入口，实际原生入口见下表。旧 PR 的功能范围没有被当作当前基线。
Go race/静态检查、300 项 JS 行为对照、隔离真实 Codex 集成和 macOS 原生窗口测试
已通过；Windows 仅完成交叉编译与 PE 检查，本机 GUI/系统集成尚未验收。
迁移设计与验证边界见 [docs/NATIVE_MIGRATION.md](docs/NATIVE_MIGRATION.md)。

| 能力 | 本分支原生实现入口 |
| --- | --- |
| KB-001 | `internal/bridge/app.go`、`network.go`、`usage.go`、`platform_*.go` |
| KB-002、003、011 | `internal/bridge/models.go`、`lifecycle.go`、`proxy.go`、`compat.go`、`sse.go`、`codex_service_tier.go` |
| KB-004 | `internal/bridge/config.go`、`toml.go`；默认保留原生登录，保留显式 legacy preference |
| KB-005、006 | `internal/bridge/claude_{routes,input,output,gateway,desktop,search}.go` |
| KB-007 | `internal/bridge/grok_{gateway,profile,standalone}.go`、`session_context.go` |
| KB-008 | `internal/bridge/desktop_launch.go`、`desktop_launch_scripts.go`、原生 UI 的三个启动动作 |
| KB-009 | `macos/main.swift`、`internal/desktop/windows.go`、`appearance_windows.go`、`assets/native-messages.json` |
| KB-010 | `cmd/build`、`cmd/kobashi`、`macos/tests`、`internal/desktop` |
| KB-012 | `internal/bridge/images.go`、`internal/imagemcp`、`config.go`、`models.go` |

### KB-001 · GitHub 登录、额度与代理连接

- **状态：源码已具备。** 支持 GitHub device flow 和 token 登录，保存连接状态并刷新
  Copilot token；面板显示从服务取得的实际额度信息，而非用本地请求数估算。
- 识别系统 HTTP/HTTPS/SOCKS5 代理；直连失败时可发现常用本地代理端口。代理设置
  作用于 Kobashi 自己的上游请求，不改系统全局配置；本地桥接请求保持直连。
- **实现：** [index.js](index.js) 的登录、`ensureCopilotToken`、`getCopilotUsage`
  及上游连接逻辑；[assets/ui.html](assets/ui.html) 的账户及额度面板。
- **TokenX 对齐：** 核对登录恢复、失效 token 的有限重试、真实额度来源、系统代理和
  loopback 例外；不要复制凭证、账户信息或过时的计费倍率假设。

### KB-002 · Codex 实时模型目录与能力验证

- **状态：源码已具备。** 使用当前 Copilot 账号返回的模型目录，按协议、策略和能力
  筛选；新模型必须完成一次真实的流式工具调用验证，HTTP 200 本身不足以入选。
- 每次 Codex 客户端启动执行一次发现/验证轮次，普通对话和重复读取列表复用快照；
  无定时远端探测循环。能力缓存按账户及能力指纹隔离，瞬时失败保留已验证结果。
- 根据模型实际窗口设置上下文与压缩阈值；支持百万上下文的模型采用安全的 1M 上限。
  Ultra 由原生 Codex 元数据和上游推理力度共同确认，不能仅根据模型名称虚构。
- **生效条件：** Codex 原生 picker 在进程启动时读取目录。后台生成的新目录供下次
  完整启动采用；`/v1/models` 可先反映验证结果。Kobashi 不自动重启客户端。
- **实现：** [lib/codex-model-catalog.js](lib/codex-model-catalog.js)、
  [lib/codex-model-capabilities.js](lib/codex-model-capabilities.js)、
  [lib/codex-model-probe.js](lib/codex-model-probe.js)、
  [lib/codex-client-lifecycle.js](lib/codex-client-lifecycle.js)。
- **验证入口：** `test/codex-model-*.test.js`、`test/codex-catalog-startup.test.js`、
  `test/codex-native-picker.test.js`。TokenX 需同时对齐目录、验证、缓存和刷新时机。

### KB-003 · Codex 协议适配与流式稳定性

- **状态：源码已具备。** 依据明确的上游校验错误协商 reasoning context、effort、
  summary、verbosity；兼容重试与认证重试分别限次。保留用户输入和工具定义。
- 对 Responses SSE 的工具调用标识进行一致性处理；中断的上游流会结束/关闭本地
  连接，避免客户端无限等待。历史 agent 密文解密失败仅触发有明确错误证据的降级，
  本地原始会话不被改写。
- **实现：** [lib/codex-request-compat.js](lib/codex-request-compat.js)、
  [lib/responses-sse-normalizer.js](lib/responses-sse-normalizer.js)、[index.js](index.js)。
- **验证入口：** `test/codex-request-compat.test.js`、`test/codex-proxy.test.js`、
  `test/responses-sse-normalizer.test.js`。TokenX 需核对错误匹配边界及重试次数，
  避免把任意 400 错误都当认证失败重发。

### KB-004 · 原生 ChatGPT 登录与配置恢复

- **状态：源码已具备。** 默认保留原生 ChatGPT 账户/工作区登录，推理通过 Kobashi
  转到 Copilot。自动迁移旧版精确匹配的桥接占位凭证；不覆盖正常原生凭证。
- 配置注入和恢复只管理桥接拥有的字段，保留其他工具、插件及用户运行期间的修改；
  禁用或退出后恢复之前的 provider。GitHub 上游请求不携带客户端的 ChatGPT 凭证。
- **范围：** Remote 仍由官方客户端及其账户权限提供。Kobashi 不授予 Remote 权限，
  不需要旧的独立 shared-daemon/Python adapter。
- **实现：** [lib/codex-config.js](lib/codex-config.js)、
  [lib/codex-native-auth.js](lib/codex-native-auth.js)、[index.js](index.js)。
- **验证入口：** `test/codex-native-auth-migration.test.js`、
  `test/codex-native-config-lifecycle.test.js`、`test/codex-config.test.js`。
  TokenX 需对齐字段所有权及恢复行为，不能只复制启动配置。

### KB-005 · Claude Code / Claude Desktop 桥接与推理力度

- **状态：源码已具备。** 提供 Anthropic 兼容网关，把 Claude Code 和 Claude Desktop
  的请求路由到账号支持的 Copilot 模型，并按实际端点使用 Messages、Responses 或
  Chat Completions；处理流式输出、图片、工具调用和结果转换。
- Claude Desktop 通过独立受管理配置展示动态模型目录；非 Claude 模型使用稳定的
  桥接别名回到准确的 Copilot 模型 ID。推理力度来自上游枚举，并映射到 Desktop
  原生控件，避免旧版本形状的别名把 `xhigh` 静默降成 `high`。
- Claude CLI 设置与 Desktop profile 独立取得所有权。CLI `settings.json` 若持续为
  无效 JSON，保留原始字节并记录诊断，Desktop 仍能登记本地网关并跳过登录页；关闭
  Bridge 时也可恢复 Desktop profile，而不把无效 CLI 文件覆盖或截断。
- 配置恢复保留原有网关、用户选用的其他 profile 和无关字段。
- **原生分支的首次加载：** 启用、恢复会话和通过图标打开已启用的 CCD 时，先准备模型目录，再交给
  客户端。已选的 Kobashi profile 同时提供各模型的 `behavesAs/maxEffort` 和
  `supports1m/prefer1m`。暂时离线可复用同一账号上次取得的菜单；切换账号或上游返回空目录
  时，不继承之前的目录。缓存仅用于菜单，推理仍需经过网关的模型及账号校验。
- Desktop 发现接口同时返回 `supports_1m` 及已知的真实 `max_input_tokens`。输入预算与
  总上下文分别处理。对恰好 200K 且最高为 Low/Medium/High 的合适模型使用匹配的 200K 模板。
  CCD 的网关 profile 无法表达任意精确总窗口，部分模型的界面数字与实际 Copilot 限额可能不同。
- **实现：** [lib/claude-gateway.js](lib/claude-gateway.js)、
  [lib/claude-routes.js](lib/claude-routes.js)、[lib/claude-input.js](lib/claude-input.js)、
  [lib/claude-output.js](lib/claude-output.js)、[lib/claude-effort.js](lib/claude-effort.js)、
  [lib/claude-desktop-config.js](lib/claude-desktop-config.js)。
- **验证入口：** `test/claude-gateway.test.js`、`test/claude-input.test.js`、
  `test/claude-output.test.js`、`test/claude-effort*.test.js`、
  `test/claude-desktop-config.test.js`。TokenX 应对齐完整交互及恢复流程。

### KB-006 · Claude Code WebSearch

- **状态：源码已具备；v2.3.0 更新包含此能力。** Claude Code 的 WebSearch 使用
  Copilot 托管搜索，并把来源链接转换回原生工具结果。
- 所选模型不能直接完成搜索时，只把搜索问题及约束交给同账号符合要求的 Responses
  模型；主对话继续使用用户所选模型。搜索消耗 Copilot 用量。
- **实现：** [lib/claude-web-search.js](lib/claude-web-search.js)、
  [lib/claude-web-search-result.js](lib/claude-web-search-result.js)。
- **验证入口：** `test/claude-web-search-gateway.test.js`、
  `test/claude-web-search-result.test.js`。TokenX 需对齐引用、搜索限制和主对话路由。

### KB-007 · Grok Bridge 与独立桌面 profile

- **状态：源码已具备；v2.4.0 更新包含此能力。** 主面板新增 Grok Bridge 开关并保存
  状态；网关仅发布当前账号启用且协议兼容的 xAI Grok 模型，校验精确模型及端点。
- macOS 点击 Grok 图标准备并打开独立 desktop/CLI profile，刷新可选模型和推理力度，
  复用已有聊天；已启动且身份可确认的窗口直接前置。profile 不确定时提示正常退出后
  再打开，不强停应用。
- Grok App 使用本地网关密钥，GitHub 凭证保留在 Kobashi。语音、Imagine 等官方服务
  仍使用 Grok 自己的连接。桌面 profile 启动流程目前以 macOS 为已实现平台。
- 原生开发入口提供 `--grok-only` 和 `--grok-prepare`，分别运行独立网关与准备受管
  profile；旧 Node 开发脚本留作参考，旧 `grok:desktop` npm 入口被原生准备命令和
  UI 启动动作替代。独立网关只读取桌面持有的 session/revision，不取得 Codex/Claude
  配置所有权；账号或持久 revision 变化会取消旧请求。
- 原生升级会识别正式 v2.4.3 创建的精确 dashboard 地址
  http://127.0.0.1:18922/grok/v1，并只在完整受管 section 身份同时匹配时迁移到
  原生 18924 网关；模型选择、聊天、settings 和无关 TOML 保持不变。相似的
  localhost 地址不取得配置所有权。
- 网关目录、Grok 选择器中的模型及其 TOML 配置均使用该模型最新公布的有效数值窗口和力度。
  点击已确认归属的 Grok 窗口时也刷新受管模型配置。准备失败会显示目录、配置或身份冲突的
  对应错误；用户在发现期间关闭网关或切换账号，旧目录不能写入。上游流开始时立即发送响应头。
- **原生实现：** internal/bridge/grok_gateway.go、grok_profile.go、
  grok_standalone.go、desktop_launch.go 和 session_context.go；旧 JavaScript
  实现保留为 v2.4.3 迁移对照。
- **验证入口：** internal/bridge/grok_profile_test.go、grok_gateway_test.go、
  desktop_launch_test.go 与 session_context_test.go。TokenX 需同时对齐开关持久化、
  网关鉴权、原生 composer 选项、profile 隔离及窗口复用。

### KB-008 · 三个桌面启动图标

- **状态：源码已具备；v2.4.0 更新包含此能力。** 保持原有 32×32 图标块，点击
  Claude/Codex/Grok 图标打开或前置相应桌面应用；桥接开关与启动动作独立。
- Claude/Codex 桌面启动支持 macOS 和 Windows；Grok 的受管理 profile 启动见 KB-007。
  Codex 的 macOS 启动可为该应用传递当前系统代理环境，Windows 支持 Store 应用身份
  和独立安装。重复点击合并正在进行的启动，不以 CLI 代替 Desktop。
- 启动失败通过图标简短提示展示，不新增配置面板；本地启动 API 限定 loopback、
  同源 POST 和空请求，不接受任意可执行路径或命令。
- **实现：** `lib/*-desktop-launcher.js`、[lib/codex-windows-launcher.js](lib/codex-windows-launcher.js)、
  [lib/desktop-open-handler.js](lib/desktop-open-handler.js)、[assets/ui.html](assets/ui.html)。
- **验证入口：** `test/*-desktop-launcher.test.js`、`test/codex-windows-launcher.test.js`、
  `test/codex-launch-ui.test.js`。TokenX 需核对应用识别、已有窗口和失败提示。

### KB-009 · 面板尺寸、主题与 hover glow

- **状态：原生源码已具备。** 面板目标仍为 **400×576**；macOS 使用 Cocoa 控件，
  Windows 使用 Win32/GDI。**原生包替代原有 WebKit/浏览器界面，不再提供浏览器
  fallback。** Windows 保持正常 DPI 下逻辑尺寸；工作区不足时缩放画布，确保
  控件可访问。两边分别实现相同设计，并在同次 UI 变更中同步维护。
- 登录、已连接视图共享布局；三条 Bridge 卡片、账户额度、主题切换和底部动画共同
  适配该尺寸。支持系统明暗主题跟随及手动切换。
- macOS 使用系统 About panel，但传入完整 Kobashi 语义版本并清空重复的 build 版本行；
  只有运行 core 与 bundle 版本确实不同时，才单列 `Core <version>`。
- **beta.2 校准：** 以原 HTML 的 WebKit DOM/截图为基准，恢复背景合成、93/88
  账户卡、68 点桥接卡、原 SVG 图标、独立控件颜色、额度字重和日期 footer；
  恢复脉冲、hover、开关/页面/按压反馈、错误面板、Copy 两秒反馈及切回系统色后
  继续跟随。开关只接受原 44×24 区域的点击，标签/卡片空白不再触发切换。
  固定状态下已对照 18 组明暗截图；没有声称不同渲染器逐像素完全相同。
- 可点击启动图标在 hover 时使用蓝色柔光 `0 0 20px rgba(88,166,255,.16)`，禁用态
  不触发；原生版本用各自绘图实现相应反馈，字体与系统焦点环可能有平台差异。
  旧 Web UI 的过渡为 0.2 秒。**2026-11-27 的提交明确是对齐 TokenX 的既有光效**，
  不能据此认定 TokenX 还缺少它。
- **实现：** [assets/ui.html](assets/ui.html)、[macos/main.swift](macos/main.swift)、
  [lib/windows-dashboard.js](lib/windows-dashboard.js)。
- **验证入口：** `test/windows-dashboard.test.js`、`test/grok-ui.test.js`；外观仍需在
  明/暗主题、原生窗口及浏览器 fallback 中检查。TokenX 对齐时核对最终尺寸和互动，
  不只比较单个 CSS 值。

### KB-010 · 窗口生命周期与可移植打包

- **状态：源码已具备。** macOS 关闭红色窗口按钮后桥接继续运行，Dock 可恢复同一
  窗口及状态；只有正常 Quit 才结束桥接并执行配置恢复。
- 原生 macOS 的 Swift 父进程通过自己的 stdin pipe 结束 Go 子进程；父进程异常
  退出的 EOF 同样触发清理。Windows 单一 Go/Win32 EXE 支持系统托盘恢复与退出。
  动画在隐藏、最小化、桥接全暂停或减少动画设置下停止。没有默认开启开机启动。
- macOS Apple Silicon/Intel 打包为 ZIP，解压后复验三个可执行文件权限、架构及完整
  bundle 签名；Windows 生成单一 EXE，图标/版本/manifest 资源原生链接。构建入口
  已从 Node/pkg 改为 `cmd/build`，仅携带 Go/Swift 和资源；不包含 Node/V8、HTML UI。
  Windows 本机构建会执行 `--self-test`，跨平台构建只验证 x64 GUI PE、Go 程序身份
  及资源；两者均保存源码快照，源码途中变化则拒绝发布该构建。
- **当前打包选项：** 默认 macOS 构建分别生成 `Kobashi-macOS-arm64.zip` 与
  `Kobashi-macOS-x64.zip`（一个 core、thin launcher），不再生成 Universal 包。
  仅去掉另一 CPU 的机器码，不裁剪功能。每个产物独立记录 architecture、
  下载 bytes、unpackedBytes、buildDate 和逐架构 archSelfTest；非本机架构不冒充已
  执行验证。Dock 图标恢复原纵横比和光学偏移，并显式使用 sRGB。
- **兼容变化：** Go 1.26 工具链的最低 macOS 为 **12.0**，替代旧 Swift wrapper
  10.15（Intel）/11（Apple Silicon）目标；继续提供 Intel/Apple Silicon。Windows
  仍为 10/11 x64。旧 macOS 可继续使用已发布 v2.4.3，不能宣称原生包仍支持旧目标。
- 所有编译、版本标记、临时 bundle 均在 checkout/OneDrive 以外的临时目录完成。
  成功后才把最终包及校验和写回 `dist`，失败保留旧包；版本取自 `package.json`。
- **实现：** [cmd/build/main.go](cmd/build/main.go)、[cmd/build/verify.go](cmd/build/verify.go)、
  [macos/main.swift](macos/main.swift)、[cmd/kobashi/main.go](cmd/kobashi/main.go)。
  旧 shell 构建命令转调 Go；保留的 Node build helpers 是历史参考，不是当前构建链。
- **验证入口：** `go test -race ./...`、`go run ./cmd/build -test-mac`、`internal/desktop`。
  原生检查使用隔离测试应用；不得终止用户正在使用的 Kobashi 来做验证。

### KB-011 · Codex Fast 服务档适配

- **状态：源码已实现；v2.4.1 首次加入，v2.4.2 收敛 picker 行为。** 当前已确认
  Copilot 的 `gpt-5.6-sol-fast` 可调用。目录允许公开 OpenAI 基础模型的精确 `-fast`
  同系变体参加验证，即使其标签为 `Experimental` / `Internal only`；其他内部或
  实验型号仍遵循现有筛选规则，不因这个例外全部放行。
- 基础模型与 Fast 变体分别通过流式工具调用验证后，且 Fast 保留基础模型的推理
  力度、上下文/输入/输出上限及所需关键能力，才给基础模型发布 Fast 速度档。
  Fast 变体保留在内部验证与请求注册表，但不再发布为独立 picker 或 `/v1/models`
  条目；用户只通过基础模型的闪电/Fast 控件选择它。手动指定精确 Fast ID 的旧请求
  仍按已验证端点处理，以保持兼容。
- 对所有符合条件的 OpenAI 型号采用同一套发现与精确配对规则，没有单型号白名单。
  原生目录的 `additional_speed_tiers: ["fast"]` 闪电能力标记与
  `service_tiers` 中的 Fast 选项同时发布；未验证、无权限、能力较窄或没有同系
  Fast 的基础模型，两者均为空。Fast endpoint 自身始终隐藏，不发布二次 Fast 开关。
  2026-11-28 重新取得的账号目录共 39 条，唯一的 Fast ID 仍为
  `gpt-5.6-sol-fast`；原生 OpenAI 目录给其他型号标注 Fast 不能代表 Copilot 可用。
- Codex 的 `service_tier: "priority"` 或 `"fast"` 映射到准确的同系 Fast ID；
  当前实例为 `gpt-5.6-sol` → `gpt-5.6-sol-fast`。输入、工具及 token 预算保持原值，
  不把 6 Astra 等其他型号改成 5.6 Sol。普通档 `default` / `auto` / `null` 只移除
  这个 Copilot 不接受的字段；没有服务档字段的请求保持正常路由。
- 无已验证同系 Fast 或收到未知速度档时，在本地返回明确的 400 错误，不发送上游
  请求、不静默退回普通速度。兼容规则、重试及权限失效按实际 Fast 目标处理，
  Fast 失效不会连带移除基础模型的普通档。
- 清除从原生 OpenAI 目录继承但 Copilot 未确认的速度档。Fast 验证会覆盖基础模型
  Ultra 对应的底层力度；隐藏的 Fast endpoint 不会因此虚构独立 Ultra picker 模式。
  仅已知的流式响应型号别名在 `OpenAI-Model` 头与 SSE 中还原为用户选择的型号，
  意外的上游型号原样保留，避免掩盖异常路由。
- **生效条件：** 使用包含该实现的新 Kobashi 程序，并按 KB-002 的启动/目录刷新
  流程读取新 picker。Fast 倍率、计费和底层加速机制没有在本次实现中作保证；
  Daybreak Blue 不属于本次范围。
- **实现：** [lib/codex-service-tier.js](lib/codex-service-tier.js)、
  [lib/codex-model-catalog.js](lib/codex-model-catalog.js)、
  [lib/codex-model-capabilities.js](lib/codex-model-capabilities.js)、
  [lib/responses-sse-normalizer.js](lib/responses-sse-normalizer.js)、[index.js](index.js)。
- **TokenX 对齐：** 把账号发现、独立验证、速度档声明、请求映射、响应型号及权限
  失效作为同一组能力实现；Fast endpoint 留在内部 registry、从所有用户模型列表
  隐藏。只显示闪电或删除 `service_tier` 并不等于支持 Fast。

### KB-012 · Codex 图片生成与编辑

- **状态：2.4.2 加入 Images gateway；2.4.3 增加无感本地工具。** 图片能力与聊天模型目录
  分开发现：只接受当前 Copilot 账号返回、policy 可用、`capabilities.type` 为
  `image` 且声明 `/v1/images/generations` 或 `/v1/images/edits` 的 GPT Image 型号。
  `model_picker_enabled: false` 是专用图片 endpoint 的正常状态，不会把它放进 picker。
- Codex 会话继续使用用户选择的推理模型；原生 `image_gen.imagegen` 工具按需调用
  Images API。客户端固定别名 `gpt-image-2` 只在图片路由中解析为账号真实型号，
  当前为 `gpt-image-2.5-flare`；未知型号、能力缺失或多候选不明确时本地拒绝，
  不跨到聊天模型或任意猜测。prompt、quality、size、background、未来字段以及 edit
  的 JSON `images` 引用均保持，仅替换必要的 model ID。
- Codex 客户端会对原生 ChatGPT `PlanType::Free` 隐藏官方 `image_gen`，GitHub Copilot
  订阅不会改变这个客户端 entitlement。2.4.3 因此随 Kobashi 自动注入本地 stdio
  MCP `kobashi_image`：官方工具可用时仍优先，否则模型直接调用
  `mcp__kobashi_image__imagegen`。该工具只请求 loopback Kobashi gateway，不读取或
  要求 `OPENAI_API_KEY`，也不安装/连接 Visual Sandbox 或第三方图片插件。
- 本地 MCP 支持 generation 与最多 5 张 PNG/JPEG/WebP 参考图的 edit；单张参考图
  上限 20 MiB、合计上限 80 MiB、结果上限 32 MiB。原始结果以 0600 保存到
  `~/.kobashi/generated_images`，同时返回 MCP image content、保存路径与结构化元数据。
  参考图只允许来自该受管目录，并用 realpath 阻止 symlink 越界读取；参数、取消或
  上游失败以 `isError` 工具结果返回，不终止 stdio server。取消 turn 或关闭 stdio
  会中止在途 fetch，十分钟上限覆盖完整 response body；无 Content-Length 时也逐块
  执行响应上限，且禁用重定向，避免图片额度或内存继续消耗。
  工作区或其他目录的图片必须先通过 Codex 正常、受权限控制的文件操作复制到该目录。
- 独立图片 gateway 使用 Kobashi Copilot token，不转发客户端 ChatGPT 凭证；401 或
  明确认证型 400 最多重试一次。请求上限 128 MiB、响应上限 64 MiB、默认超时十分钟；
  客户端断开或账号/bridge generation 改变会销毁上下游，旧账号图片字节不会返回。
  图片错误不读写 Codex 聊天 capability registry，也不会移除普通或 Fast 模型。
- 成功响应保留原始 JSON/base64 字节及 `content-type`、`retry-after`、
  `x-codex-imagegen-request-id`。Codex 负责保存及展示；Kobashi 不重新编码图片，避免
  无意移除 C2PA provenance。启动目录刷新只读图片元数据，不自动生图或消耗图片额度。
- **实现：** [lib/codex-image-generation.js](lib/codex-image-generation.js)、
  [lib/codex-image-gateway.js](lib/codex-image-gateway.js)、
  [lib/codex-image-mcp.js](lib/codex-image-mcp.js)、[lib/codex-config.js](lib/codex-config.js)、
  [lib/codex-model-catalog.js](lib/codex-model-catalog.js)、[index.js](index.js)。验证入口为
  `test/codex-image-*.test.js`、`test/codex-native-image-*.test.js`、
  [test/codex-config.test.js](test/codex-config.test.js)、[test/codex-proxy.test.js](test/codex-proxy.test.js)。
- **限制：** 当前以 Codex 原生 JSON generations/edits 为范围，不提供独立图片模型
  picker，也未扩展 Claude/Grok 或通用 multipart Images 客户端。GitHub 图片生成仍是
  preview，受账号计划、组织 policy、安全检查和单独 AI credits 计费影响。实测当前
  Flare quality 接受 `low`、`medium`、`high`、`auto`；不能照搬其他 OpenAI endpoint
  的所有可选值。
- **TokenX 对齐：** 应对齐独立图片目录、严格别名、原生工具路径、凭证隔离、账号
  切换取消、body/response 上限、原始图片字节和 C2PA 保留；若客户端同样按原生
  订阅隐藏工具，还要自动管理本地 MCP 与模型提示，不能要求 API key/第三方插件。
  不要把图片型号伪装成 `/responses` 聊天模型。

### KB-013 · macOS 状态栏品牌与 Bridge 状态菜单

- **状态：已随 v3.0.0 正式发布。** macOS
  状态栏使用可随菜单栏明暗和选中状态自适应的 Kobashi `<` 品牌标记，不再使用字母 `K`。
- 下拉菜单固定显示 Claude、Codex、Grok 三项，去掉 `Bridge` 后缀。启用项使用正常菜单色，
  暂停项保持可点击并以灰色显示；点击复用现有 toggle API，状态来自既有刷新与开关响应。
  三枚图标先按 alpha 轮廓裁掉素材内边距，再统一缩放到同一视觉边界；启用时使用纯色
  template logo 随浅/深菜单显示黑/白，暂停时使用语义灰色。全部暂停、
  未连接和启动检查分别显示明确占位，同时保留 Show Kobashi 与 Quit Kobashi。
- **实现与验证入口：** `macos/main.swift`、`macos/tests/lifecycle.swift`。本能力按
  用户提供的 macOS 菜单栏界面实现；Windows 托盘原本已使用 Kobashi 图标，本条未改
  其右键菜单。
- **TokenX 对齐：** 若 TokenX 提供状态栏入口，核对品牌 template image、active-only
  状态行、Bridge logo、无活动项占位和 Show/Quit 生命周期，不能只替换静态字母。

## 更新记录

### 2026-12-07 · v3.0.0 原生正式版

- **涉及 KB-001～KB-013。** 3.0.0 将运行核心迁移到 Go，macOS 使用 Cocoa，Windows
  使用 Win32；保留 v2.4.3 的 GitHub/Copilot、Codex、Claude、Grok、配置恢复、搜索、
  图片、Fast 和窗口生命周期能力，并纳入本轮模型目录、上下文、effort、菜单与打包修复。
- 正式发布只提供 Apple Silicon、Intel 和 Windows x64 三个安装文件。源码验证包括
  完整 Go race、Go vet、Windows 目标 vet、旧版行为对照与隔离 Cocoa 生命周期测试。
- **构建/发布状态：** 正式源码提交为 `500c27e`，带注释标签 `v3.0.0` 指向该提交，
  GitHub Release 已正式发布且仅包含三个安装文件：`Kobashi-macOS-arm64.zip`
  3,549,363 bytes，SHA-256 `6cdc7ef5ddae9a3843415dac7a0977eddff832ca9c9a0908039db6436e52acea`；
  `Kobashi-macOS-x64.zip` 3,919,453 bytes，SHA-256
  `4106bc4fd566c017ed9e384ade9d34ce595ae903c2b003e976e978631b2074c1`；
  `Kobashi.exe` 8,838,144 bytes，SHA-256
  `71cdcf2d36290bc24f9ccb49b9c9da3bd30798f6f7dccbdf41b4ae82ebde5d31`。
  三个 Release 资产回下载后与本地产物及 GitHub 记录的 digest 逐字节一致。两个 Mac
  包均确认 wrapper/core 为对应单一架构、执行位为 0755，且完整 bundle 通过 deep strict
  ad-hoc 签名验证；Apple Silicon runtime self-test 通过，Intel 包仅做静态验证。
  Windows 包完成 PE32+ GUI AMD64、图标组、版本资源、manifest 与 Go 元数据静态验证，
  未在 Windows 目标机实际运行。
- **TokenX 对齐：** 以 3.0.0 正式提交为同步点，按 KB 编号核对，不把 beta 构建或历史
  Universal 包当作当前发布接口。

### 2026-12-07 · macOS 发布拆分为 Apple Silicon 与 Intel

- **涉及 KB-010。** 用户要求后续只提供 Apple Silicon、Intel 和 Windows 三个安装文件。
  默认 Darwin 构建现在从同一源码快照分别生成 `Kobashi-macOS-arm64.zip` 和
  `Kobashi-macOS-x64.zip`；显式 `-arch` 仍只构建对应架构，Universal 目标被拒绝。
- 发布白名单和 `SHA256SUMS.txt` 只包含两个 Mac ZIP 与 `Kobashi.exe`。两个 Mac
  产物全部验证后才批量替换旧文件；中途失败保留已有包，成功后安全移除旧的常规文件
  `Kobashi.zip`。CI 上传使用三个精确文件名，不使用 `dist/*`。
- **实现与验证入口。** `cmd/build/{main,architecture,publish}.go`、对应 Go 测试、
  `.github/workflows/native.yml`、README/CLAUDE/迁移文档。构建器竞态测试、Go vet、
  双 Mac 包批量发布/回滚和三项校验和断言均通过。三包曾按同一源码快照完成重建，
  详细大小、SHA-256、逐架构 self-test 与来源摘要记录在 `dist/SHA256SUMS.txt` 和
  `output/last-native-*-build.json`。菜单最终交互已纳入本轮三架构重建，产物来源摘要
  与正式源码提交一致，并已作为 v3.0.0 的三项 Release 资产公开发布。本条不改历史发布记录。
- **TokenX 对齐。** 下载页和自动发布清单按 CPU 架构给出明确文件，避免 Universal 与
  thin 包并存造成选错；保留跨架构“静态验证”和“本机执行”的区别。

### 2026-12-07 · 原生 macOS 菜单图标与 About 版本整理

- **涉及 KB-009、KB-013。** 状态栏菜单的 Claude、Codex、Grok 图标此前混用了品牌原色和
  template 图，深浅菜单不一致。三个 row 现在统一使用资源原有 alpha 蒙版，由 AppKit
  自动渲染为浅色菜单纯黑、深色菜单纯白，主窗口、Dock 和状态栏 Kobashi 标记不受影响。
- AppKit 默认把 `CFBundleShortVersionString` 与 `CFBundleVersion` 拼为
  `Version 3.0.0 (3.0.0)`；About 现在显示完整 `KobashiVersion` 一次。若 core 版本真正
  不同，独立显示 `Core <version>` 以保留诊断信息。
- **实现与验证。** `macos/main.swift`、`macos/tests/lifecycle.swift`。隔离 AppKit
  About fixture 验证重复版本消失；Aqua/Dark Aqua 对三个 template glyph 的像素检查分别
  只有中性黑/白并保留透明区域。后续菜单交互修复还验证三个图标的可见 alpha 边界同尺寸、
  三项固定显示、暂停项语义灰色且保持 enabled，并会触发对应一次 toggle。生命周期断言
  覆盖菜单 target/action、重复与不匹配版本。
  Windows 托盘菜单只有 Show/Quit 文字项，没有对应 Bridge row 图标。About 和第一版纯色
  template 图及最终的尺寸统一、固定三项和可点击灰色状态均已随 v3.0.0 发布。
  发布过程没有替换或重启正在运行的应用。
- **TokenX 对齐。** 若其 macOS 菜单包含 Bridge 图标，统一 template 语义；About 应区分
  marketing/build/core 的含义，避免相同版本重复展示。

### 2026-12-07 · 原生 Claude、Grok 模型能力与启动流程排查

- **涉及 KB-005、KB-006、KB-007、KB-008。** Claude 启动日志在不同次启动中分别记录了
  `discovery` 和 `inferenceModels`。旧 Go 启用流程直接读取进程内目录，冷启动可能先发布一个
  没有模型条目的 profile，直到 CCD 发起第一个请求才补写。Node v2.4.3 在启用时等待目录。
  同一批 16 个模型在安装版 CCD 选择器中分别得到 0 个力度菜单和 16 个力度菜单，复现了间歇性差异。
- **修复。** 原生启动、启用和打开 CCD 的流程现在先准备完整 profile；保留同账号上次成功的
  菜单用于暂时离线，成功的空目录覆盖旧快照。每个模型沿用原 ID，力度读取兼容两处目录字段，
  启动与登录时各 Bridge 能独立准备。Claude 的 Chat/Responses 恢复系统段落和事件识别语义，
  原生 Messages JSON 回包保留工具参数中的长整数。Grok 刷新父/子模型的窗口及力度并核验
  会话有效性，既有窗口需先确认归属，修复流式响应头被首个输出延迟的问题。
- **源码和回归入口。** `internal/bridge/{claude_routes,claude_desktop,claude_gateway,claude_input,claude_output}.go`、
  `grok_gateway.go`、`desktop_launch.go` 和 `app.go`；对应 `claude_catalog_test.go`、
  `claude_wire_test.go`、`grok_gateway_test.go`、`desktop_launch_test.go`。
- **实际验证。** 全量 `go test -race ./... -count=1`、Go vet 和 Windows amd64 目标 vet 通过。
  保留的 99 项 Claude/Grok JS 测试及 88 项跨实现样例通过；Desktop HTTP 新增字段有独立断言。
  在 CCD 18.35363.2 上运行其原生选择器逻辑，16 个真实菜单条目共 1 个三档、4 个四档、
  11 个五档，12 个默认 1M。内置 CLI 2.1.335 在隔离网关上发送 high、xhigh、max 以及
  原生长上下文标头。Grok 的隔离测试覆盖不同父/子模型窗口、缺失预算、旧 profile 迁移、
  取消、复用和 SSE 首包；Grok 0.2.51 的界面热加载未做实机操作。
- **限制与交付。** CCD 仍在进程启动时读取 profile；已启动的窗口可能需要完全退出并重开。
  例如 400K 且支持 xhigh 的模型，原生 CLI 使用可保留 xhigh 的模板时会显示 1M，实际由 Copilot
  执行其较小的输入限制。独立 Grok App 可读取每模型的整数窗口，既有 profile 可能保存历史值，
  应以刷新后当前账号目录为依据。没有进行超长推理、Windows 图形界面验收或应用重启。
  本条已纳入 v3.0.0 三架构正式包。
- **TokenX 对齐。** 比较真实启动顺序、账号隔离、profile 与在线发现的各自字段、Grok 稳定
  子模型及刷新所有权；分别验证菜单显示、客户端实际发出的请求及上游限制。

### 2026-12-07 · beta.3：修复 v2.4.3 Grok profile 升级冲突

- **涉及：** KB-007。用户从 v2.4.3 升级到 3.0.0-beta.3 原生候选后，点击 Grok
  图标收到 profile_conflict，原生 profile 未能启动。
- **根因与更新后：** v2.4.3 正式版把受管 Grok profile 指向 dashboard 内嵌地址
  http://127.0.0.1:18922/grok/v1，原生刷新器只识别 18924 和当前调用地址，
  因而没有把旧 parent section 判为 Kobashi 所有。现在只新增该精确历史地址；
  parent/child ID、generic mode、backend、Grok model 与 app_models 的既有所有权
  校验仍必须全部通过，迁移后统一写入原生 18924。任意其他 localhost、端口、
  路径或 HTTPS 变体继续返回冲突且不改文件。
- **实现与实际验证：** internal/bridge/grok_profile.go 与
  internal/bridge/grok_profile_test.go。回归覆盖旧 dashboard 地址迁移、保留
  grok-4.7 选择、settings、私有 journal、child ID 和无关 TOML、重复运行幂等，
  以及四类相似地址拒绝。定向 bridge 测试、go test -race ./... -count=1、
  go vet ./... 和完整隔离 Cocoa checks 均通过。
- **构建/发布状态：** 已从同一源码快照生成 Apple Silicon 候选
  dist/Kobashi-macOS-arm64.zip，3,537,493 bytes，SHA-256
  47059fe721d0e24272f7d9dc6ae907aaa03fbd8e32dcff7608a9e4fefe1a3e31。
  解压后的 wrapper/runtime 均为 arm64 与 755，完整 bundle 严格签名通过，runtime
  self-test 返回 3.0.0-beta.3/native/Go。未构建本次 Windows 或 Universal 包，
  未公开发布，也未替换、重启运行中的 Kobashi 或改写用户实际 Grok profile。
- **TokenX 对齐：** 如果 TokenX 接受 Kobashi 旧 profile，必须按受管身份和精确历史
  地址迁移；不能把任意 loopback relay 当作自身配置覆盖。

### 2026-12-07 · beta.3 补充：状态栏展示 Kobashi 品牌与 Active Bridges

- **涉及：** KB-009、KB-010、KB-013。用户在 macOS 原生候选中看到状态栏仍显示
  字母 `K`，且菜单只有 Show/Quit，无法直接确认哪些 Bridge 正在运行。
- **更新后：** 状态栏改为代码绘制的 Kobashi template mark；下拉菜单根据
  `connected` 与三个 `*Enabled` 字段显示 active Bridge 名称和 logo。状态更新和
  开关确认均通过现有 `render()` 同步菜单，打开菜单时再以当前内存状态校准一次。
- **实现：** `macos/main.swift` 及隔离 Cocoa lifecycle 断言。未新增后台请求或
  打包资源，未修改、停止或重启用户正在运行的 Kobashi。
- **验证/构建状态：** `go test -race ./...`、`go vet ./...` 和全部隔离 Cocoa
  checks 通过；lifecycle 实测断言覆盖 template 品牌标记、active-only 行、三项 logo、
  paused/启动/停止占位和 Show/Quit，意外停止不会保留旧 active 行。最终同运行时源码已
  生成 Universal、Apple Silicon 与 Intel 候选包，构建数据合并记录在下方 beta.3 主条目。
  未替换或重启当前应用，尚未在真实菜单栏人工查看，也未发布新版本。
- **TokenX 对齐：** 本条是用户明确指出的 macOS 状态栏表面；Windows 托盘已有
  Kobashi 应用图标，其菜单状态行未纳入本次范围。

### 2026-12-07 · beta.3：修复文字重影、正常退出弹框与启动状态闪烁

- **涉及：** KB-001、KB-009、KB-010。用户在 Apple Silicon 候选包实测发现：
  路由说明可能出现叠字；正常 Quit 会因子进程状态 1 弹出模态框；窗口启动时先显示
  未登录和红色 “Could not connect to the server”，约一秒后才恢复已保存账号。
- **根因与行为：** Cocoa 静态文本同时使用自绘和可选择 `NSTextField` field editor，
  形成两个绘制路径；改为单一 `NSView` 静态文本与 `staticText` 可访问语义。正常
  Quit 期间子进程退出只完成应用终止并记录状态，不再弹框；运行中意外停止仍在窗口
  内提示。退出状态 1 的本机日志表明 Claude `settings.json` 在外部程序非原子写入时
  被短暂读成不完整 JSON，因此只对语法不完整做 20/50/100/200 ms 有界重读，持续
  损坏、I/O 错误和错误结构仍原样报错，且绝不覆盖 live/backup。另一个本机实例的
  CLI 文件包含两个连续 JSON 对象，持续解析失败使旧启动顺序跳过 Desktop profile，
  CCD 因而回到 Sign In；现在 CLI 与 Desktop 独立注入，持续无效的 CLI 文件保持原样，
  但 Desktop profile 仍可提交和恢复。其他 CLI I/O/结构错误仍阻止启用并保持原语义。
- **启动合同：** Go listener 建立后到本地 session 读取完成前明确返回 `ready:false` /
  `initializing:true`，不伪造 `connected:false`；账号状态确定后立即 `ready:true`，不等
  远端额度、模型探测或配置注入。状态接口只返回缓存额度并以后台 singleflight 更新，
  不再让首屏等待远端请求。Cocoa/Win32 初始均使用中性 Starting 状态，瞬时本地连接
  失败只重试；就绪后直接进入已连接或登录页。
- **实现：** `macos/main.swift`、`internal/bridge/app.go`、`config.go`、
  `claude_desktop.go`、`config_read_test.go`、
  `internal/desktop/{windows,appearance_windows,feedback}.go` 及相应隔离测试。
- **实际验证：** 使用生产 `NativeLabel` 激活真实 AppKit field editor 并连续 render，
  修复前 subtitle 区域出现与用户截图相同的双层偏移，像素 MAE 为 14.419；改为
  单一静态视图后 field editor 不再产生，操作前后截图 SHA-256 完全相同。Cocoa
  startup harness 覆盖首次 connection refused 静默、`ready:false`、保存账号直接
  进入 connected、settings 独立失败、请求退出时 status 1 无模态框及意外退出内嵌
  错误；完整 toggles/state/startup/lifecycle harness exit 0。
- `go test -race ./... -count=1`、`go vet ./...`、Windows 全项目交叉编译和 Windows
  desktop vet 通过。启动并发测试覆盖慢 OS 注册、慢模型准备、缺失/损坏 session、
  20 个并发 status 的额度 singleflight，以及 30 个 status 与 Stop 并发取消。配置
  读取测试覆盖部分写入恢复、370 ms 上限、I/O/shape 原语义与持续损坏不改 live/backup。
  重新生成的 18 组视觉对照保持 beta.2 指标，说明静态文本修复没有改变既有布局。
- **构建状态：** 已从提交 `3b6065b` 的运行时源码生成 beta.3 验证候选包；四份
  provenance 的 117 项运行时 source map 完全一致并逐项匹配当前源码。
  `dist/Kobashi.zip` 为 Universal macOS 包，7,255,237 bytes，SHA-256
  `0d40eeeabcd82e53caa88b2f611f7461fd10179019e99dc635ba8c8ec3e5bc94`；解压后
  wrapper 与 arm64/x86_64 core 均为 755，完整 bundle 签名及 arm64 runtime
  self-test 通过。`dist/Kobashi-macOS-arm64.zip` 为 3,537,379 bytes，SHA-256
  `a6a1d2a54f9c24ed7964711432819e32f90541bbd2ec6e7d05c6552df10fd298`。
  `dist/Kobashi-macOS-x64.zip` 为 3,904,238 bytes，SHA-256
  `dbd727f312ddffd0683a268af84d05d028430560f1b5ca4389418567b267e7da`；Intel 仅做
  架构、权限与签名静态验证，未在 Intel 目标机执行。
  `dist/Kobashi.exe` 为 8,819,712 bytes，SHA-256
  `4bf55466ccf90ff3c0673637c932d478eed918ca92543bdd9462b2c4c3543c75`；本轮在
  macOS 交叉构建并完成 x64 GUI PE/资源静态检查，未执行 Windows 目标机 self-test。
  `dist/SHA256SUMS.txt` 四项全部复验通过。运行时代码与 provenance 一致；本条在构建
  后只修正了 ledger 中的最终校验和，因此文档摘要不同。应用户后续指示已完成候选
  打包；没有停止、替换或重启正在运行的 Kobashi，也未公开发布新版本。
- **TokenX 对齐：** 检查自绘文本是否仍可进入系统 field editor、listener-ready 与
  session-ready 是否混淆、状态接口是否被远端额度阻塞，以及正常退出错误是否产生
  模态 UI；同时确认 CLI 配置损坏不会阻断独立 Desktop profile，且不自动修复或丢弃
  用户文件的尾部内容。这里只记录 Kobashi 已确认问题，不假定 TokenX 当前实现。

### 2026-12-06 · beta.2：逐项校准原生视觉与 Dock 图标，增加 Mac 单架构包

- **涉及：** KB-009、KB-010。用户反馈 beta.1 界面效果、Dock 图标和原版不一致，
  同时询问解压后约 17 MB 的 Mac App 为什么大于 Windows 单一 EXE。
- **已确认根因：** beta.1 使用了近似的布局/调色和动画实现，缺少原 Web UI 的背景
  叠加、独立控件颜色与光效，账户卡有额度时的真实高度也没有完整对齐。Dock 图标
  源素材为 804×1024，旧流程等比缩为 518×660；beta.1 的 Swift 工具拉伸成
  660×660，导致图案横向变宽。此前“保留设计”的描述只证明功能/布局意图，不能
  当作已达到视觉一致；本条明确修正这一验证缺口。
- **核对方法：** 用保留的 `assets/ui.html` 在独立 WKWebView 测试窗口中渲染，固定
  viewport、合成状态、主题和动画时间，记录 DOM 几何、计算样式与截图，再校准
  Cocoa 与 Win32 实现；参考渲染器只用于开发验证，不进入原生产品。
- **体积解释：** beta.1 通用 App 的两个 Go core 分别为 7,753,968 / 8,431,472
  bytes，另有 universal Swift launcher 及资源，合计 17,098,263 bytes。Windows
  只包含一套 x64 程序。PR #5 的源码同样构建 arm64/amd64 两套核心，未找到它的
  已构建 Mac 产物，不能证实“David 的 App 小于 10 MB”或假定它是单架构。
- **源码结果：** 保留 Universal 默认选项，增加明确标记 CPU 架构的 Mac 包；
  单架构包仅省去另一套机器码，保留同一份业务功能。恢复原图标比例/位置，并让
  Cocoa 与真实 Win32 WM_PAINT 路径按原 CSS/动画规格对齐。共享原太阳/月亮 SVG
  生成的 alpha 图标；macOS 设备码以实际 glyph mask 选定 Menlo-Bold 32，撤销
  仅凭 Canvas 字宽推断 Courier 的中间判断。主屏之外还补齐 token 错误面板、启动
  错误替换描述、全部暂停、Copy 两秒反馈、主题恢复系统跟随与正确点击范围。
- **实际验证：** `go test -race ./... -count=1`、`go vet ./...`、Windows 全项目
  交叉编译与 desktop vet 通过；Go 绘图与原 JS canvas 的 12 个确定性样本逐点
  一致，WebKit 背景采样每通道差≤2。Cocoa 完整 toggles/state/lifecycle harness
  exit 0，覆盖正向开关/负向标签点击、独立 launcher、状态竞争、过渡/暂停、Copy
  和系统主题恢复；测试不读凭据、不操作真实剪贴板、不重启运行实例。
- 在 sRGB 统一色彩空间、相同 400×576 viewport / 800×1152 raster、合成状态和
  动画 phase 下，已审查 18 组 reference/native 截图。连接页平均 RGB 通道绝对误差
  （0～255）从 beta.1 的 dark **15.544** / light **16.030** 降到 **0.517 / 0.656**。
  这些数字只描述截图差异，不代表功能正确率。Quartz/WebKit 边缘光栅和模糊仍有
  少量差异；Windows 字体、真实 DPI 与焦点等仍未在 Windows 真机视觉验收。
- Dock 图标完成实际 ICNS 打包/解包后对照，核对全部 10 个 representation 的几何与像素；
  PNG 块均显式 sRGB。64px 归一色彩后的平均误差从 **3.627/255** 降到
  **0.02718/255**，16px ICNS 对照为 **0.01042/255**。新增构建时图标比例/颜色
  检查，防止重复发生拉伸；原型 PR 没有作为 UI 规格使用。
- **入口：** `macos/main.swift`、`macos/icon.swift`、`macos/tests/visual-*`、
  `internal/desktop/{dashboard_visual,surface_windows,appearance_windows,windows}.go`、
  `cmd/build/{architecture,icon,main,verify}.go`、`assets/theme-*`，对照方法见
  [docs/NATIVE_VISUAL_PARITY.md](docs/NATIVE_VISUAL_PARITY.md)。
- **构建状态：** 四个 **3.0.0-beta.2** 产物已按顺序构建，115 项完整 source map
  完全一致并匹配当前源码。Apple Silicon ZIP 为 **3,523,390 bytes**，解压 App
  **8,394,825 bytes**；Intel ZIP **3,890,098 bytes**，解压 App **9,066,293 bytes**；
  Universal ZIP **7,227,498 bytes**，解压 App **17,268,923 bytes**；Windows EXE
  **8,815,104 bytes**。两个单架构 Mac App 均实测低于十进制 10 MB，没有裁剪功能。
- **产物摘要：** `Kobashi-macOS-arm64.zip` SHA-256
  `a367073ca6d9257726c83511e43d8d42a2504391550f120ed3bd09fe63c9085d`；
  `Kobashi-macOS-x64.zip`
  `c91562bd314273640f094eaf2af4f591080049dd46612d7fc38fff209cc0227c`；
  `Kobashi.zip`
  `eda8dbdca1638cc955125a3e933d84d894cfbbf22410caf4872e2ff07da421ce`；
  `Kobashi.exe`
  `14f23b31d28417f892d883f02e0a1e79670691ba51035fb9da0e7dcdee2b87c3`。
  `dist/SHA256SUMS.txt` 四项均复核通过。
- 三个 Mac ZIP 均再次独立解压，核对选中架构、所有入口 755、完整 ad-hoc 签名、
  plist 版本/日期/架构、资源摘要和 ICNS sRGB。ARM 单架构和 Universal ARM core
  实际执行 `--self-test` 及隔离 MCP initialize/tools/list（正确 imagegen，stderr 空）。
  Intel 与 Windows 未在目标环境执行；Windows 仅复核 x64 GUI PE、Go 身份、图标/
  版本/manifest。逐架构 `archSelfTest` 如实记录，完整证据在
  `output/native-beta2-package-validation.json`。没有安装、重启或公开发布新候选。
- **TokenX 对齐：** 核对半透明叠加、动态账户卡高度、控件独立颜色/阴影/动画、
  图标纵横比，以及 Universal/单架构产物的区分；不能用“原生”解释本可修复的
  视觉偏差，也不能把压缩 ZIP 与解压 App 大小混为同一指标。

### 2026-12-06 · Go 共享核心与双平台纯原生候选 3.0.0-beta.1

- **涉及：** KB-001～KB-012；用户要求纯原生 macOS/Windows，同时保留当前版本全部
  能力。当前实现工作在独立开发分支进行，已安装程序不被替换或重启。
- **实现方向：** Go 共享协议、登录、配置和模型核心；Swift/Cocoa 与 Go/Win32
  分别提供原生 UI，普通 UI 需求在同次改动同步两个平台。原生构建不携带
  Node/V8、HTML UI 或浏览器引擎。PR #5 只提供部分代码参考，行为以 v2.4.3
  源码和本台账为准；原型中的默认开机启动、旧账户恢复、双卡片界面等不直接沿用。
- **入口：** `cmd/kobashi`、`internal/bridge`、`internal/imagemcp`、
  `internal/desktop`、`macos`、`cmd/build`；保留 JS 仅用于开发回归对照。
- **本轮已验证：** `go test -race ./... -count=1` 和 `go vet ./...` 通过；127 项既有
  行为、85 项 Codex/Fast/指令、88 项 Claude/Grok/WebSearch oracle 共 **300 项**
  直接使用当前 JS 生成 expected 并与 Go 比较。另有 mock HTTP、临时配置/文件、
  流式断开与取消、账号/桥接世代、严格目录刷新、鉴权一次重试、图片大小/路径/
  symlink/超时、原始字节保存、profile/journal 恢复等回归。
- 隔离复制并签名本机 Codex executable，以合成账号、测试 CA 和 loopback 上游验证
  原生账号和无账号状态、插件使用原生账号鉴权、推理走受管理 provider，以及新编译
  Go `--image-mcp` 被真实 app-server 自动启动并报告 ready。没有调用真实账号推理。
- macOS 的隔离 Cocoa harness 通过真实鼠标事件、三卡开关与独立 launcher、状态
  响应竞争、窗口/Dock/EOF 生命周期、密码输入与动画停止检查；已检查明暗主题下
  登录/Token/设备码/已连接共八张合成状态快照。Windows desktop/bridge 测试代码
  已交叉编译，但未在 Windows 执行 GUI、托盘、真实 DPI 或桌面启动器验收。
- **独立审查修复：** 去除旧 PR 多轮付费 agent replay probe、旧 Ultra gating 与错误
  帧合并；补齐严格图片目录、账号切换后请求保护、原生 auth preference、MCP 配置
  所有权、离线启动恢复、禁止自动 HTTP 重定向、Windows AppData/helper 窗口、Grok
  foreign provider 拒绝以及 WebSearch dot-segment 路径过滤。保留旧能力边界，不把
  旧原型的可编译状态当作当前功能完整。
- **构建/发布状态：** 已顺序生成同源码快照的 **3.0.0-beta.1** 原生候选包，两个
  provenance 的 96 项源码摘要完全一致且匹配当前源码。`dist/Kobashi.zip` 为
  **7,181,375 bytes**，SHA-256
  `94f2ba792a3a2ee2a0c82086d9c081e078b576f0af9dd8206275064eb5426ad1`；
  `dist/Kobashi.exe` 为 **8,713,216 bytes**，SHA-256
  `f6a7c0539aea8548e40c86c93ebe696015d13eb19dd9dd8fd36118579af8c3fc`。
  相对 v2.4.3 台账发布包分别缩小约 **80.85% / 85.08%**，`SHA256SUMS.txt` 校验
  两项均为 OK；此比较只涉及包体积，没有据此声称内存/推理速度提升。
- macOS ZIP 独立解压后 11 个文件合计 **17,098,263 bytes**；Swift launcher 为
  universal arm64/x86_64，两个 Go core 分别为 arm64/x86_64，三个入口均 755，
  完整 bundle ad-hoc 签名有效（不是 Developer ID/notarization）。包内 arm64
  `--self-test` 返回 Go/native/正确版本；`--image-mcp` 在隔离 home 下初始化并列出
  imagegen，stderr 为空。Intel core 仅做架构/签名静态验证，未在 Intel 真机运行。
- Windows EXE 已读回 x64 GUI PE（Subsystem 2）、Go 程序身份、7 个图标、图标组、
  版本资源和 manifest；显示版本为 beta，manifest 使用数字 `3.0.0.0`。本轮在
  macOS 交叉构建，未执行 Windows 成品，provenance 的 `runtimeSelfTest=false`。
  构建来源记录在 `output/last-native-darwin-build.json` 与
  `output/last-native-windows-build.json`。没有发布远端新版本，也没有安装、替换或
  重启当前应用。真实上游全链路与 Windows 本机验收仍需后续使用验证，不能以
  mock/交叉编译替代；现阶段保持候选版本状态。
- **TokenX 对齐：** 以稳定 KB 编号检查行为与平台覆盖；如采用原生架构，分别对照
  共享核心与平台 UI，保持配置所有权、登录、流式取消、Fast 和图片 MCP 的边界。
  本次没有检查 TokenX 源码，不预设其实现情况。

### 2026-11-28 · README 精简与 macOS 安装说明维护

- **涉及：** KB-010；仅文档维护，不改变运行时能力。
- **触发与结果：** README 的历史兼容性、协议、缓存和生命周期细节已经由本能力
  台账覆盖，因此首页压缩为下载、安装、快速使用、能力摘要和构建入口；保留明暗主题
  截图。删除旧 RAR 解压及 “cannot open” 故障段，macOS 首次打开改为对可信 GitHub
  下载执行一次 `sudo xattr -dr com.apple.quarantine /Applications/Kobashi.app`，并明确
  该命令只移除此 App 的 quarantine，不全局关闭 Gatekeeper。README 不再展示
  TokenX 文案或内部能力台账链接；`FEATURE_UPDATES.md` 文件及其历史完整保留。
- **验证与发布状态：** 核对 README 中下载链接、截图路径、命令及当前 v2.4.3 能力
  摘要；同时移除 GitHub v2.4.0 Release 正文中会触发账号提及的 `@demo`，截图文件
  保持不变。未修改程序源码、未重新构建安装包、未产生新版本发布。
- **TokenX 对齐：** 首页可采用相同的信息分层，详细实现和验证历史继续放在各自能力
  台账；不要复制已删除的 RAR 历史故障说明。

### 2026-11-28 · v2.4.3：Free entitlement 下自动提供 Kobashi 图片工具

- **涉及：** KB-004、KB-010、KB-012。
- **触发与根因：** 用户安装 2.4.2 后，imagegen skill 能读取但当前 turn 没有官方
  `image_gen.imagegen`，因而建议 `OPENAI_API_KEY` CLI；随后插件搜索又把第三方
  Visual Sandbox 中同名 `image/gpt-image-2.5-flare` 误认成 Kobashi 入口。只读核对
  当前工具快照、keyring 及 OpenAI Codex 源码后确认，运行账户被客户端识别为
  `PlanType::Free`，`image_generation_available()` 会在请求到达 Kobashi 前过滤工具。
  Visual Sandbox 只是未安装、需另行认证的远程第三方插件，与 GitHub Flare 无关。
- **更新后：** Kobashi 在受管理 Codex 配置中自动注册 `[mcp_servers.kobashi_image]`，
  以当前 Kobashi 可执行文件的 `--image-mcp` stdio 模式启动。模型目录明确把它视为
  Kobashi 内置图片路径：官方工具存在时优先，否则直接用 MCP；禁止索要 API key
  或搜索/安装 Visual Sandbox。用户无需为每个会话安装或连接任何内容。
- **配置所有权：** 注入使用精确管理标记；重复启动幂等，退出/禁用只移除 Kobashi
  自己的 MCP，保留其他 MCP 和运行期间修改。若用户已经拥有同名 section，完整保留
  并跳过注入。源码运行使用 Node + `index.js --image-mcp`，打包后重入当前平台的
  Kobashi 可执行文件；stdout 只输出 JSON-RPC，诊断写 stderr。
- **源码验证（构建前）：** 设置本机原生 Codex 入口执行完整 `npm test`：322 项，
  320 通过、2 项 Windows 原生检查按平台跳过、0 失败；macOS WebKit 布局与生命周期
  12 项全部通过。覆盖 MCP 协议、generation/edit、文件/结果上限、错误恢复、source
  entrypoint、配置注入/恢复和两种模型 instruction shape。隔离启动本机原生
  app-server 后，`kobashi_image` 从 `starting` 进入 `ready`，新线程工具快照包含
  Kobashi 图片入口。本条不伪造/修改 ChatGPT plan claim。
- **用户验收：** 安装 2.4.3 并完整重开应用、新建 chat 后，用户实测图片生成效果
  正常；无需配置 `OPENAI_API_KEY`，也未安装或连接 Visual Sandbox。
- **构建与发布：** 已用同一源码快照生成本地 macOS/Windows 2.4.3 包。
  `dist/Kobashi.zip` 为 37,494,415 bytes，SHA-256
  `daf24683a9476f2e403847eaba42ecb7f6233626a682bb847d434cd59237a301`；解压后
  三个入口均为 755，包含 arm64/x86_64，完整 bundle 的 ad-hoc 签名有效。直接运行
  包内 arm64 runtime 的 `--image-mcp`，初始化返回 2.4.3、列出 `imagegen` 且 stderr
  为空。`dist/Kobashi.exe` 为 58,399,048 bytes，SHA-256
  `0bca0d0cdc9c2fd866ca771d578d216649d9caccaee0d54fa25e74595ead97f2`；
  已读回 x64 GUI PE、7 个图标资源及 2.4.3.0 文件/产品版本。本轮在 macOS
  交叉构建，未执行 Windows 本机 self-test。`dist/SHA256SUMS.txt` 与两项产物一致，
  构建来源分别记录在 `output/last-mac-build.json`、`output/last-windows-build.json`。
  GitHub Release `v2.4.3` 已发布，标签指向源码提交 `a8798b9`；远端
  `Kobashi.zip`、`Kobashi.exe`、`SHA256SUMS.txt` 和 `BUILDINFO.json` 的大小及
  SHA-256 均与本地产物一致。运行中的应用未被自动替换或重启。
- **生效条件：** 安装新包后完整退出并重开 ChatGPT/Codex，再创建新 chat；旧 thread
  的工具快照不会自动获得新 MCP。Kobashi Codex Bridge 必须保持启用。
- **TokenX 对齐：** 核对客户端 entitlement gate；不能把 capability RPC 为 true
  误当成工具已挂载。若使用相同客户端，需同步本地 MCP、外科式配置生命周期与
  “禁止 API key/第三方插件回退”的模型指令。

### 2026-11-28 · v2.4.2：原生生图路由与隐藏 Fast endpoint

- **涉及：** KB-002、KB-003、KB-010、KB-011、KB-012。
- **触发与行为：** 用户要求普通聊天模型在需要时调用账号图片模型，同时让所有
  `-fast` sibling 只作为基础模型的速度后端。图片模型不进入 picker；Codex 原生
  `image_gen` 调用由独立 gateway 把 `gpt-image-2` 精确映射到已发现的 Flare。
  Fast sibling 继续独立验证及承接请求，但从原生 picker 和 `/v1/models` 隐藏；
  基础模型只有验证兼容时显示闪电。
- **实现入口：** [lib/codex-image-generation.js](lib/codex-image-generation.js)、
  [lib/codex-image-gateway.js](lib/codex-image-gateway.js)、
  [lib/codex-model-catalog.js](lib/codex-model-catalog.js)、[index.js](index.js) 及对应测试。
- **实际验证：** 设置本机原生 Codex 测试入口执行完整 `npm test`：306 项，304 通过、
  2 项 Windows 原生检查按平台跳过、0 失败；macOS WebKit 布局与生命周期 12 项
  全部通过。图片 resolver/gateway、入口分流、Fast 目录及原生 provider capability
  均纳入回归。真实账号以 Codex 原生别名完成一次
  `low`、1024×1024 generation 和一次同规格 edit，均映射到
  `gpt-image-2.5-flare` 并返回 HTTP 200、有效 PNG。generation 使用 30 个文本输入
  token / 196 个图片输出 token；edit 使用 42 个文本与 1024 个图片输入 token /
  196 个图片输出 token。两张原始文件均含 `caBX` provenance 容器，未重新编码，
  摘要及探针文件保存在忽略提交的 `output/image-generation-probe/`。
- **构建与发布：** 已用同一源码快照生成本地 macOS/Windows 2.4.2 包。
  `dist/Kobashi.zip` 为 37,458,781 bytes，SHA-256
  `44fe052f92576c8730cf3c516f18a4f1ae1b574494fbbf196f34e972e54ae169`；解压后
  三个入口均为 755，包含 arm64/x86_64，完整 bundle 的 ad-hoc 签名有效。
  `dist/Kobashi.exe` 为 58,376,409 bytes，SHA-256
  `2933e4ef5c18ef5468d1fbb5460f473e52f5e49c21b62ff3b9e4d80bf6d0c69c`；
  已读回 x64 GUI PE、7 个图标资源及 2.4.2.0 文件/产品版本。本轮在 macOS
  交叉构建，未执行 Windows 本机 self-test。`dist/SHA256SUMS.txt` 与两项产物一致，
  构建来源分别记录在 `output/last-mac-build.json`、`output/last-windows-build.json`。
  尚未发布远端 release，运行中的应用未被替换或重启。
- **TokenX 对齐：** 先核对是否已有原生 image tool/Images API；若有，复用同一
  gateway 语义。Fast 必须是内部 endpoint 加基础型号速度控件，不能形成重复模型行。

### 2026-11-28 · v2.4.1 补充：全模型 Fast 配对与条件闪电标记

- **涉及：** KB-002、KB-011。
- **触发与行为：** 用户要求核对其他 OpenAI Fast 并只给支持切换的型号显示闪电。
  重新读取账号目录后确认 39 条中只有 Sol 5.6 Fast；现有通用路由保留，补齐受
  同一验证条件控制的原生闪电能力标记。后续任一 OpenAI 同系 Fast 开放后，按
  正常启动发现/验证流程入选，不需要逐个添加型号。此前对所有型号都清空
  `additional_speed_tiers` 的实现被本条的条件发布替代；无支持时仍清空继承字段。
- **实现入口：** [lib/codex-model-catalog.js](lib/codex-model-catalog.js)、
  [lib/codex-service-tier.js](lib/codex-service-tier.js)；新增跨型号与权限/验证状态
  覆盖见 [test/codex-model-catalog.test.js](test/codex-model-catalog.test.js)、
  [test/codex-proxy.test.js](test/codex-proxy.test.js)、
  [test/codex-native-picker.test.js](test/codex-native-picker.test.js)。
- **实际验证：** 设置本机原生 Codex 测试入口执行完整 `npm test`：290 项，
  288 通过、2 项 Windows 原生检查按平台跳过、0 失败。合成目录验证多个 OpenAI
  系列与 `o3` 的精确 Fast 路由、未验证/禁用/较窄变体不发布标记、变体移除后
  同时移除速度档与闪电能力。隔离原生 app-server 验证其 `model/list` 读到一致
  的速度信息，并在下次启动读取移除结果。
- 真实账号的 Sol 与 Sol Fast 分别以 `max` 完成流式工具调用；用两项新验证结果
  和同账号其他型号既有验证快照生成临时目录，隔离原生 `model/list` 共 11 个
  条目，只有 `gpt-5.6-sol` 具有 `fast` / `priority` 标记，其他条目均为空。
  其他型号本次未重复发起真实推理，合成 Fast 变体测试不表示账号已开放这些型号。
  本次摘要保存在 `output/fast-support/verification.json`，不包含账号或凭证。
- **构建与发布：** 已生成包含本条改动的本地 macOS 与 Windows 2.4.1 安装包。
  `dist/Kobashi.zip`（约 37 MB）解压后的三个入口均为 755，包含 arm64/x86_64，
  完整 bundle 的 ad-hoc 签名复验通过。`dist/Kobashi.exe`（约 56 MB）为 Windows
  x64 GUI PE，图标及 2.4.1 版本资源已写入；本次在 macOS 交叉构建并完成静态 PE
  校验，未在 Windows 本机启动成品。两个构建使用完全相同的源码快照，校验和及
  来源分别在 `dist/SHA256SUMS.txt`、`output/last-mac-build.json` 和
  `output/last-windows-build.json`。GitHub Release `v2.4.1` 已发布，标签指向源码
  提交 `eca84a8`；远端 `Kobashi.zip`、`Kobashi.exe`、`SHA256SUMS.txt` 和
  `BUILDINFO.json` 的大小及 SHA-256 均与本地产物一致。运行中的应用仍由用户自行
  安装更新。
- **限制与生效：** 验证范围是目录/原生协议和请求路由，未在用户运行中的界面
  重启或截图检查。客户端仍按启动快照显示，需用户在方便时安装新包并完整启动
  Codex。型号可用性依账号变化，Kobashi 不自动替换应用或重启进程。
- **TokenX 对齐：** 将闪电图标、Fast 选项与实际路由共用同一支持条件；分别核对
  多型号配对、无支持时隐藏、直接 Fast 无二次开关，以及移除权限后的目录更新。

### 2026-11-28 · v2.4.1：把 Codex Fast 连接到 Copilot 同系变体

- **涉及：** KB-002、KB-003、KB-011。
- **原问题：** Codex 闪电发送 `service_tier` 后收到不支持参数的错误，而实际可用的
  Sol Fast 又因内部/实验标签被 Kobashi 隐藏；原生目录的速度档与转发接口不一致。
- **更新后：** 以账号内已验证的同系 Fast 为依据发布速度档，将显式 Fast 选择转成
  对应模型 ID；普通请求移除无效档位字段，不可用/未知档位明确报错。见 KB-011。
- **实际验证：** 完整 `npm test` 共 287 项，281 通过、6 项按平台/显式开关跳过、
  0 失败。隔离验证分别以 `max` 力度完成 Sol 和 Sol Fast 的真实流式工具调用；
  新 HTTP handler 将 Sol + `priority` 转为 Sol Fast，未转发 `service_tier`，
  保留 `max` 力度，HTTP 200 且工具调用完成。另以临时 Codex home 启动本机原生
  app-server，确认 Sol 同时提供 Ultra 与 Fast，独立 Sol Fast 条目可见。
- **构建与发布：** 后续同日补充记录已覆盖最终双平台构建状态；此段保留首次
  macOS 构建的历史。远端发布状态以最新记录为准，运行中的应用未被自动替换。
- **TokenX 对齐：** 特别核对普通档不误发服务参数、Fast 不跨型号替换、目录未验证
  不入选、直接选 Fast 的响应身份，以及 Fast 失效后基础模型仍能使用。

### 2026-11-28 · 建立能力清单与持续维护约定

- **涉及：** KB-001～KB-010；新增本文及根目录代理约定。
- **行为：** 用稳定能力编号给 TokenX 提供现状和增量入口；以后每次功能、行为、UI
  或兼容性更新都在同次改动更新本文。
- **验证：** 核对现有源码、对应测试入口和 Git 历史。本段是文档核对，不代表重新
  执行了所有历史功能测试，也不改变发布版本。
- **TokenX 对齐：** 逐项与其当前实现比较，标记已具备/需补齐/不适用；不能把这份
  Kobashi 清单直接等同于 TokenX 的缺陷列表。

### 已有更新索引（根据 Git 历史补录）

| 日期 | 提交/版本 | 能力及实际变化 | TokenX 对齐重点 |
| --- | --- | --- | --- |
| 2026-11-28 | `a8798b9` / v2.4.3 | KB-004、012：Free entitlement 下自动注册 Kobashi 图片 MCP，禁止 API key/Visual Sandbox 回退 | MCP 生命周期、取消/路径/内存边界、模型工具指令 |
| 2026-11-28 | v2.4.2（本地构建，未发布） | KB-011、012：Codex 原生生图/编辑；Fast endpoint 从用户模型列表隐藏 | 图片工具路由、原始字节与账号隔离；基础模型闪电、内部 Fast registry |
| 2026-11-28 | `eca84a8` / v2.4.1 | KB-002、003、011：Copilot Fast 精确路由、条件闪电标记及双平台发布 | 全型号动态配对、无支持时隐藏、Standard/Fast 失效隔离 |
| 2026-11-27 | `591e59c` | KB-009：启动图标 hover glow 对齐 TokenX | 双方既有视觉保持一致，不重复移植 |
| 2026-11-26 | `2756fce` / v2.4.0 | KB-007、008、009：Grok Bridge、桌面启动图标、面板尺寸和截图 | Grok 全流程、图标交互、400×576 内容区 |
| 2026-11-26 | `c93b5fa` / v2.3.0 | KB-006：Claude Code 的 Copilot WebSearch | 原生工具结果、引用及搜索代理 |
| 2026-11-26 | `4dbf580` | KB-005：Claude Bridge 动态 Copilot 路由与原生 effort 控件 | 模型别名与真实端点、力度不静默降级 |
| 2026-11-25 | `a60907b`、`8213d9e` / v2.2.3～2.2.4 | KB-004、010：原生账户兼容及跨平台打包/启动保障 | 登录保留、配置恢复、Windows 打包验证 |
| 2026-10-01 | `3ad56d9` / v2.1.6 | KB-002：Codex 能力验证和启动目录保留 | 实测入选、缓存及刷新时机 |
| 2026-09-15 | `ae66a97` | KB-010：macOS 关窗口保留桥接运行 | Dock 恢复与 Quit 清理分开 |
| 2026-08-30 | `f541ff6` / v2.1.2 | KB-001、009：真实额度、更窄窗口、动态页脚 | 额度来源与紧凑布局；尺寸以当前基线为准 |
| 2026-04-22 | `a6aa8b4` / v1.5.0 | KB-005：更名 Kobashi，并加入 Claude Bridge | 初始 Claude 能力已由后续路由实现扩展 |

## 给 TokenX 的对齐方式

1. 先按 KB 编号检查现有 TokenX 实现，记录适用平台及缺口；已有能力不重复实现。
2. 从最新更新记录向前读到上次同步点，结合当前基线判断哪些旧方案已被替代。
3. 移植时一并检查配置恢复、鉴权、流式失败、窗口复用及平台差异，不能只复制界面。
4. 完成后在 TokenX 自己的更新记录注明已对齐的 KB 编号、Kobashi 日期/提交和验证结果。
