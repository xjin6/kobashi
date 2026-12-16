# Kobashi Feature Updates

这份文件是 Kobashi 的能力清单和增量更新记录，供后续维护及 TokenX 对齐使用。
它记录实际行为、实现入口、验证方式和适用范围；TokenX 可以先按稳定的 `KB-*`
编号核对能力，再阅读上次同步日期之后的更新。

基线核对日期为 **2026-12-16**。当前源码与最新公开正式版为 **3.2.5**。
原生迁移以已发布 **v2.4.3** 的行为为基准。各构建与发布状态见更新记录。这里的
“源码已具备”不代表所有历史能力都在每个平台重新实测，具体构建与验证状态见最新
更新记录。
本文没有检查 TokenX 当前源码，因此不预设它缺少哪些能力。

## 维护约定入口

项目规则、双目标同步要求及本文的维护要求统一见 [AGENTS.md](../AGENTS.md)。
本文保留能力基线、稳定 KB 编号、验证证据与更新历史，不再独立维护一套工作规则。
仓库只保留 `AGENTS.md` 这一份规则入口。

## 当前能力基线

**原生迁移分支说明（2026-12-06）：** 下列能力已有共享 Go 核心与 Cocoa/Win32
实现。原有 JS 和 Node 测试归档在 `legacy/` 作 v2.4.3 行为对照，不进入原生安装包；条目里的
旧 JS 链接是参考入口，实际原生入口见下表。旧 PR 的功能范围没有被当作当前基线。
Go race/静态检查、300 项 JS 行为对照、隔离真实 Codex 集成和 macOS 原生窗口测试
的历史验证见各条记录。v3.0.0 正式 Windows 包当时仅完成交叉编译与 PE 检查；
2026-12-07 的 Windows 修复补做本机 Go race、隔离原生绘制/窗口/托盘检查及合成
状态交互验证，仍不表示真实账号/客户端全链路已在 Windows 验收。
迁移设计与验证边界见 [docs/NATIVE_MIGRATION.md](NATIVE_MIGRATION.md)。

| 能力 | 本分支原生实现入口 |
| --- | --- |
| KB-001 | `internal/bridge/app.go`、`network.go`、`usage.go`、`platform_*.go` |
| KB-002、003、011 | `internal/bridge/models.go`、`lifecycle.go`、`proxy.go`、`compat.go`、`sse.go`、`codex_service_tier.go`、`codex_images.go` |
| KB-004 | `internal/bridge/config.go`、`toml.go`；默认保留原生登录，保留显式 legacy preference |
| KB-005、006 | `internal/bridge/claude_{routes,input,output,gateway,desktop,search}.go` |
| KB-007 | `internal/bridge/grok_{gateway,profile,standalone,build_profile,build_macos,windows_launch}.go`、`wire_tools.go` |
| KB-008 | `internal/bridge/desktop_launch.go`、`desktop_launch*_scripts.go`、原生 UI 的五个启动动作 |
| KB-009 | `macos/main.swift`、`internal/desktop/windows.go`、`appearance_windows.go`、`assets/native-messages.json` |
| KB-010 | `cmd/build`、`cmd/kobashi`、`macos/tests`、`internal/desktop`、`internal/pdfinput`、`macos/pdf_renderer.swift` |
| KB-012 | `internal/bridge/images.go`、`internal/imagemcp`、`config.go`、`models.go` |
| KB-014 | `internal/bridge/antigravity_{catalog,config,input,openai,output,gateway,launch,search,pdf}.go`、`gemini_cli.go`、两套原生 UI |
| KB-015 | `internal/bridge/workbuddy_{catalog,config,gateway,chat,install_windows,install_other}.go`、`desktop_launch.go`、`desktop_launch_workbuddy_scripts.go`、两套原生 UI |

### KB-001 · GitHub 登录、额度与代理连接

- **3.2.0 源码。** 设备码仅在明确等待授权或要求减速时继续轮询。拒绝、过期、无权限和传输错误结束旧轮次。断开成功后回到原登录方式。Windows 的 PAC 直连或静态代理例外、Mac 的静态例外与未指定代理分开处理。

- **状态：源码已具备。** 支持 GitHub device flow 和 token 登录，保存连接状态并刷新
  Copilot token；面板显示从服务取得的实际额度信息，而非用本地请求数估算。
- 识别系统 HTTP/HTTPS/SOCKS5 代理；直连失败时可发现常用本地代理端口。代理设置
  作用于 Kobashi 自己的上游请求，不改系统全局配置；本地桥接请求保持直连。
- 3.1.3 把无代理直连的 DNS/TCP/TLS 总预算提高到 5 秒。设备码起始请求只在尚未
  收到 HTTP 响应的 EOF、timeout、reset 或 broken pipe 上进行最多三次短退避，OAuth
  轮询和已有 HTTP 响应均不重放。Windows 通过 WinHTTP 按目标地址解析当前用户 PAC/WPAD
  和机器默认代理，并兼容带协议前缀与分协议 `ProxyServer`。失败提示直接给出代理检查和
  token paste 入口。TLS 证书验证保持严格。
- **实现：** [legacy/index.js](../legacy/index.js) 的登录、`ensureCopilotToken`、`getCopilotUsage`
  及上游连接逻辑；[assets/ui.html](../assets/ui.html) 的账户及额度面板。
- **TokenX 对齐：** 核对登录恢复、失效 token 的有限重试、真实额度来源、系统代理和
  loopback 例外；不要复制凭证、账户信息或过时的计费倍率假设。

### KB-002 · Codex 实时模型目录与能力验证

- **3.2.4 客户端更新。** Windows 独立安装的 Programs CLI 优先于旧提取缓存。跳过不可执行或无法产生可用模板的候选。临时缺失单个进程的命令行不会使整个快照失效，带空格路径的后台目录查询不触发新的启动验证。Codex 配置沿用 3.2.3 的回滚路径。

- **3.2.0 源码。** 精确匹配模型标识及原生元数据才能采用行为模板。其他型号使用中性默认指令，明确禁用的视觉与搜索能力优先。目录按账户代次合并刷新，各等待者可取消，失败轮次保留错误并支持恢复。受认证的本地 `/api/model-sources` 只给出来源摘要和 WorkBuddy 档位修复次数。

- **状态：源码已具备。** 使用当前 Copilot 账号返回的模型目录，按协议、策略和能力
  筛选；新模型必须完成一次真实的流式工具调用验证，HTTP 200 本身不足以入选。
- 每次 Codex 客户端启动执行一次发现/验证轮次，普通对话和重复读取列表复用快照；
  无定时远端探测循环。能力缓存按账户及能力指纹隔离，瞬时失败保留已验证结果。
- 根据模型实际窗口设置上下文与压缩阈值；支持百万上下文的模型采用安全的 1M 上限。
  Ultra 由原生 Codex 元数据和上游推理力度共同确认，不能仅根据模型名称虚构。
- **生效条件：** Codex 原生 picker 在进程启动时读取目录。后台生成的新目录供下次
  完整启动采用；`/v1/models` 可先反映验证结果。Kobashi 不自动重启客户端。
- **实现：** [legacy/lib/codex-model-catalog.js](../legacy/lib/codex-model-catalog.js)、
  [legacy/lib/codex-model-capabilities.js](../legacy/lib/codex-model-capabilities.js)、
  [legacy/lib/codex-model-probe.js](../legacy/lib/codex-model-probe.js)、
  [legacy/lib/codex-client-lifecycle.js](../legacy/lib/codex-client-lifecycle.js)。
- **验证入口：** `legacy/test/codex-model-*.test.js`、`legacy/test/codex-catalog-startup.test.js`、
  `legacy/test/codex-native-picker.test.js`。TokenX 需同时对齐目录、验证、缓存和刷新时机。

### KB-003 · Codex 协议适配与流式稳定性

- **3.2.0 源码。** 普通 Responses 在暂停后可收完已有流，但不能再发出新的兼容或认证重试。断开账号取消旧会话。SSE 改写保留高精度数值。可选 `KOBASHI_TIMINGS=1` 在本地按协议和客户端记录分阶段耗时，不记录正文。

- **状态：源码已具备。** 依据明确的上游校验错误协商 reasoning context、effort、
  summary、verbosity；兼容重试与认证重试分别限次。保留用户输入和工具定义。
- 对 Responses SSE 的工具调用标识进行一致性处理；中断的上游流会结束/关闭本地
  连接，避免客户端无限等待。历史 agent 密文解密失败仅触发有明确错误证据的降级，
  本地原始会话不被改写。
- 3.1.1 对长会话的完整 Copilot 出站 Responses JSON 使用 28 MiB 安全预算和最多
  64 个图片槽位；超过任一限制时从最旧图片开始替换为合法文本占位，优先保留最新
  图片。普通 message、function/custom tool output 与 image generation result 均按
  时间顺序处理，文字、工具 ID/结果、reasoning/encrypted content、schema、未知字段
  和精确数字保留。该处理只作用于本次临时出站请求，不改 Codex rollout/session，
  因而继续使用原 chat；图片全部消解仍过大时返回标准 Responses 413。
- **实现：** [legacy/lib/codex-request-compat.js](../legacy/lib/codex-request-compat.js)、
  [legacy/lib/responses-sse-normalizer.js](../legacy/lib/responses-sse-normalizer.js)、[legacy/index.js](../legacy/index.js)。
- **验证入口：** `legacy/test/codex-request-compat.test.js`、`legacy/test/codex-proxy.test.js`、
  `legacy/test/responses-sse-normalizer.test.js`。TokenX 需核对错误匹配边界及重试次数，
  避免把任意 400 错误都当认证失败重发。

### KB-004 · 原生 ChatGPT 登录与配置恢复

- **3.2.3 Codex 配置回滚。** 用户在真实 Windows 配置上连续验证 3.2.0、3.2.1 和 3.2.2 后仍遇到 Codex `Config failed`。按用户决定，Codex 的 `config.toml` 注入、`.bak` 基线、provider 文本替换、环境写入顺序与退出恢复完整恢复到已验证的 3.1.3 路径。3.2.x 的语义 TOML ownership journal、扩展 provider 迁移、模型目录写失败升级和重开状态不再参与 Codex 启停。原生 ChatGPT 账号/profile/Remote 与 Kobashi provider 并存方式恢复为 3.1.3 行为。其他客户端仍使用各自的新 ownership journal。

- **3.2.0 源码。** 按 TOML 语义路径和原文范围修改配置，写前校验，精确识别历史 MCP 文件名。字段及表有独立恢复记录，用户改动冲突时保留并允许重试。新路径不再因本地地址删除其他服务，不创建整份 Codex 配置备份。

- **状态：源码已具备。** 默认保留原生 ChatGPT 账户/工作区登录，推理通过 Kobashi
  转到 Copilot。自动迁移旧版精确匹配的桥接占位凭证；不覆盖正常原生凭证。
- 配置注入和恢复只管理桥接拥有的字段，保留其他工具、插件及用户运行期间的修改；
  禁用或退出后恢复之前的 provider。GitHub 上游请求不携带客户端的 ChatGPT 凭证。
- **范围：** Remote 仍由官方客户端及其账户权限提供。Kobashi 不授予 Remote 权限，
  不需要旧的独立 shared-daemon/Python adapter。
- **实现：** [legacy/lib/codex-config.js](../legacy/lib/codex-config.js)、
  [legacy/lib/codex-native-auth.js](../legacy/lib/codex-native-auth.js)、[legacy/index.js](../legacy/index.js)。
- **验证入口：** `legacy/test/codex-native-auth-migration.test.js`、
  `legacy/test/codex-native-config-lifecycle.test.js`、`legacy/test/codex-config.test.js`。
  TokenX 需对齐字段所有权及恢复行为，不能只复制启动配置。

### KB-005 · Claude Code / Claude Desktop 桥接与推理力度

- **3.2.4。** 两个入口可以按各自菜单的精确 ID 查询模型详情，未知 ID 不做角色别名回退。原生 Messages 合并多行 `anthropic-beta`，托管 WebSearch 新增对 20260209、20260318 明确 direct 调用的转换，保留动态过滤边界。

- **3.2.0 源码。** Claude CLI 仅记录所需的托管字段，旧备份只在确认历史注入时使用。Desktop 菜单随目录变更或启动准备更新，常规消息不再同步发布配置。推理须使用有效目录，旧快照仅作显示。Chat 转换按调用收集工具名和参数，合法终态停止读取。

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
- 3.1.3 的 Claude Code/Desktop 接受消息或 Read 工具返回的内联 PDF。Messages 路由保留
  `document`，Responses 路由传 `input_file`，仅有 Chat 且支持视觉的路由传按顺序渲染的每一页。
  Read 在 `tool_result` 后单独附上文档或图片时仍算工具续轮；并行结果先全部回传，再发送附图。
  本地 `count_tokens` 纳入文档与工具结果，数值为估算。用户改作其他网关的 Desktop profile
  得以保留，旧 Kobashi 本地密钥不会随该 profile 发送给新的网关。
- **实现：** [legacy/lib/claude-gateway.js](../legacy/lib/claude-gateway.js)、
  [legacy/lib/claude-routes.js](../legacy/lib/claude-routes.js)、[legacy/lib/claude-input.js](../legacy/lib/claude-input.js)、
  [legacy/lib/claude-output.js](../legacy/lib/claude-output.js)、[legacy/lib/claude-effort.js](../legacy/lib/claude-effort.js)、
  [legacy/lib/claude-desktop-config.js](../legacy/lib/claude-desktop-config.js)。
- **验证入口：** `legacy/test/claude-gateway.test.js`、`legacy/test/claude-input.test.js`、
  `legacy/test/claude-output.test.js`、`legacy/test/claude-effort*.test.js`、
  `legacy/test/claude-desktop-config.test.js`。TokenX 应对齐完整交互及恢复流程。

### KB-006 · Claude Code WebSearch

- **3.2.0 源码。** 搜索继续使用已验证的工具与模型。Antigravity OpenAI 兼容输出缺少行内引用时，使用经过校验的真实来源列表。

- **状态：源码已具备；v2.3.0 更新包含此能力。** Claude Code 的 WebSearch 使用
  Copilot 托管搜索，并把来源链接转换回原生工具结果。
- 所选模型不能直接完成搜索时，只把搜索问题及约束交给同账号符合要求的 Responses
  模型；主对话继续使用用户所选模型。搜索消耗 Copilot 用量。
- **实现：** [legacy/lib/claude-web-search.js](../legacy/lib/claude-web-search.js)、
  [legacy/lib/claude-web-search-result.js](../legacy/lib/claude-web-search-result.js)。
- **验证入口：** `legacy/test/claude-web-search-gateway.test.js`、
  `legacy/test/claude-web-search-result.test.js`。TokenX 需对齐引用、搜索限制和主对话路由。

### KB-007 · Grok Bridge 与独立桌面 profile

- **3.2.4。** Grok Build 在启动和前置前复核已验证的应用文件是否被替换。Windows 等待已有受管进程创建窗口。Mac 已签名且品牌匹配但版本或 commit 尚未核验时提示版本不支持。Grok.app 优先级、个人资料隔离及 Mac 3.33.38 审查条件保持不变。

- **3.2.0 源码。** Grok 与 Grok Build 共享类型明确的模型清单，分别生成所需格式，移除中间 TOML 解析。应用身份、版本与个人资料隔离要求保持不变。

- **状态：源码已具备；v2.4.0 更新包含此能力。** 主面板新增 Grok Bridge 开关并保存
  状态；网关仅发布当前账号启用且协议兼容的 xAI Grok 模型，校验精确模型及端点。
- macOS 点击 Grok 图标准备并打开独立 desktop/CLI profile，刷新可选模型和推理力度，
  复用已有聊天；已启动且身份可确认的窗口直接前置。Windows 从正式版 3.1.2 起支持
  Grok Build：它是保留 `Cursor.exe` / `Anysphere.Cursor` 身份的 Grok 品牌 Anysphere
  发行变体。只有精确候选路径、ProductName/FileDescription、有效 Anysphere
  Authenticode 签名及 `product.json` 的 Grok branding 全部匹配才取得启动身份；普通
  Cursor 失败关闭。两端 profile 不确定时均报错，不强停应用。
- Grok App 使用本地网关密钥，GitHub 凭证保留在 Kobashi。Windows 为 Grok Build
  生成独立 private-inference TOML，通过 `env_key` 把密钥仅交给受管进程，并使用独立
  HOME/USERPROFILE、`--user-data-dir` 和 extensions dir；个人 Grok Build/Cursor 窗口
  与数据不读取、不前置、不改写。语音、Imagine 等官方服务仍使用 Grok 自己的连接。
- 原生开发入口提供 `--grok-only` 和 `--grok-prepare`，分别运行独立网关与准备受管
  profile；旧 Node 开发脚本留作参考，旧 `grok:desktop` npm 入口被原生准备命令和
  UI 启动动作替代。独立网关只读取桌面持有的 session/revision，不取得 Codex/Claude/Antigravity
  配置所有权；账号或持久 revision 变化会取消旧请求。
- 原生升级会识别正式 v2.4.3 创建的精确 dashboard 地址
  http://127.0.0.1:18922/grok/v1，并只在完整受管 section 身份同时匹配时迁移到
  原生 18924 网关；模型选择、聊天、settings 和无关 TOML 保持不变。相似的
  localhost 地址不取得配置所有权。
- 网关目录、Grok 选择器中的模型及其 TOML 配置均使用该模型最新公布的有效数值窗口和力度。
  点击已确认归属的 Grok 窗口时也刷新受管模型配置。准备失败会显示目录、配置或身份冲突的
  对应错误；用户在发现期间关闭网关或切换账号，旧目录不能写入。上游流开始时立即发送响应头。
- 3.1.3 增加 macOS 已审查的 Anysphere 签名 Grok Build 3.33.38，通过封装身份、
  版本和 `product.json` 中的品牌及 commit 区分同标识的个人 Cursor。使用隔离的
  private-inference 配置、用户数据和扩展目录，密钥仅通过声明的环境变量传递；再次前置窗口时
  校验受管 IPC socket、PID 和可执行文件。旧原生 Grok.app 仍采用既有 profile。
  两端网关均在 Chat 路径转换内联 PDF、在 Responses 路径保留文件，并准确标记工具返回的图片。
  MCP/函数名仅在工具协议字段中往返映射，保留用户数据中的同名字段。
- **原生实现：** internal/bridge/grok_gateway.go、grok_profile.go、
  grok_build_profile.go、grok_windows_launch.go、grok_standalone.go、
  desktop_launch.go 和 session_context.go；旧 JavaScript
  实现保留为 v2.4.3 迁移对照。
- **验证入口：** internal/bridge/grok_profile_test.go、grok_gateway_test.go、
  grok_windows_launch_test.go、desktop_launch_test.go 与 session_context_test.go。TokenX 需同时对齐开关持久化、
  网关鉴权、原生 composer 选项、profile 隔离及窗口复用。

### KB-008 · 五个桌面启动图标

- **3.2.5。** WorkBuddy 两个产品都按当前安装及已提交的配置启动。不同的发行版本可以共存。启动时核对已运行实例和磁盘上的安装，遇到安装切换会提示重试。Grok Build 的核验范围保持不变。

- **3.2.4。** Windows Store 启动 Codex 期间若包路径变化，按同一应用 ID 重新确认新路径。WorkBuddy 及 Grok Build 的未核验版本通过各自行提示及辅助功能说明。

- **3.2.0 源码。** WorkBuddy 启动和配置共用已核验安装信息，只启动已配置且已验证的版本。Antigravity 在桥接开关或启动时改变受管配置后，打开旧窗口能提示手动重开。

- **状态：源码已具备；WorkBuddy 第五项纳入 3.1.1。** 保持原有 32×32 图标块，点击
  Claude/Codex/Grok 图标打开或前置相应桌面应用。3.1.2 起 launcher 只在对应 Bridge
  toggle 开启时可用；Cocoa/Win32 原生 disable 与 control API 的后端 guard 同时覆盖
  Claude、Codex、Grok、Antigravity、WorkBuddy，关闭状态不能通过竞态或直接 POST 绕过。
  3.1.0 新增同规格 Antigravity 图标；3.1.1 新增 WorkBuddy AI 图标与热加载
  自定义模型后的原生窗口前置。
- Claude/Codex/Antigravity/WorkBuddy 桌面启动支持 macOS 和 Windows；Grok 的双端受管理 profile 启动见 KB-007。
  Codex 的 macOS 启动可为该应用传递当前系统代理环境，Windows 支持 Store 应用身份
  和独立安装。重复点击合并正在进行的启动，不以 CLI 代替 Desktop。
- 3.1.2 起把启动中、失败和需重开状态放到对应平台行，launcher 错误边框仍保留，
  不再用 header 提示或新增配置面板；本地启动 API 限定 loopback、
  同源 POST 和空请求，不接受任意可执行路径或命令。
- **实现：** `legacy/lib/*-desktop-launcher.js`、[legacy/lib/codex-windows-launcher.js](../legacy/lib/codex-windows-launcher.js)、
  [legacy/lib/desktop-open-handler.js](../legacy/lib/desktop-open-handler.js)、[assets/ui.html](../assets/ui.html)。
- **验证入口：** `legacy/test/*-desktop-launcher.test.js`、`legacy/test/codex-windows-launcher.test.js`、
  `legacy/test/codex-launch-ui.test.js`。TokenX 需核对应用识别、已有窗口和失败提示。

### KB-009 · 面板尺寸、主题与 hover glow

- **3.2.5。** Cocoa 与 Win32 的 WorkBuddy 行分别提示安装未完成、未安装、自定义模型不可用或模型文件格式异常。悬浮和辅助说明提供细节。仅版本号变化不会显示不支持。

- **3.2.0 源码。** 两端均显示各桥接的准备、可用、暂停、失败、待恢复和需重开状态。可取消准备或单独重试。登录页可恢复冲突项。Win32 启动反馈按行到期，两个界面都提供 WorkBuddy 兼容提示。

- **状态：正式版 3.1.3 的五模块面板为 400×456；v3.1.1 为
  400×736，v3.1.0 为四模块 400×656。** 新布局保留 336×93 账户卡，把五个
  68 点独立卡片替换为一个连续 panel 内的五个 52 点平台行；平台名不再重复 `Bridge`，
  32×32 launcher、44×24 toggle 与 WorkBuddy 30×30 artwork 保持原尺寸，五项固定
  显示且没有滚动条。原主窗副标题和版本/开发者/日期 footer 被移除，元数据归入 About；
  Dither Crossing 与羽化层被完整移除，连续 panel 底部保留 31 点留白。macOS 使用 Cocoa 控件，
  Windows 使用 Win32/GDI。**原生包替代原有 WebKit/浏览器界面，不再提供浏览器
  fallback。** Windows 保持正常 DPI 下逻辑尺寸；工作区不足时缩放画布，确保
  控件可访问。两边分别实现相同设计，并在同次 UI 变更中同步维护。
- 登录、设备码、Token、设置、错误和已连接视图均重新收进 456 点高度。平台启动的
  `Opening…`、`Open failed`、`Restart required` 只替换对应行原来的 Active/Paused，
  不再占用 header；Cocoa 的 switch/launcher accessibility value 与 VoiceOver announcement、
  Win32 原生 checkbox accessible name/value change 事件同步相同状态。支持系统明暗主题
  跟随及手动切换。
- **平台材质。** 3.1.3 的 Cocoa 与 Win32 主窗均使用完全不透明背景和实色
  shell、panel、button、code 与 tile。macOS 不再创建 `NSVisualEffectView`，窗口始终
  `isOpaque`。Windows 原本已经将半透明设计 token 预合成为 alpha 255 的最终像素，本轮
  保留该实色 renderer 并把它纳入双端不透明回归。系统明暗主题、High Contrast、正常
  抗锯齿、语义边框、badge、hover 和状态 shadow 保持可用。
- 任意 Bridge toggle 失败会在对应 provider 行显示短错误状态，并同步 VoiceOver 或 Win32
  accessible value。重新尝试该 toggle 时先清除旧错误，成功后恢复 Active/Paused。设备码
  网络失败仍在登录页展示完整的可操作说明，不占用 connected 页 header。
- **Windows 3.1.0 修复：** 空反馈控件不再覆盖两行路由说明；说明与登录
  提示高度按实际 Segoe UI/DPI 测量。保留原生按钮与 checkbox 语义，将其状态消息的
  同步默认绘制延迟到统一的自绘路径，避免主题切换时泄露按钮内部文字。两套背景与
  实际 DPI 尺寸的图标缓存复用；主题立即显示并异步保存，失败回滚，不再显示 Working
  或禁用其他控件。无变化状态轮询不重画整窗。
- macOS 使用系统 About panel，但传入完整 Kobashi 语义版本并清空重复的 build 版本行；
  只有运行 core 与 bundle 版本确实不同时，才单列 `Core <version>`。3.1.3 对齐
  Windows About 的产品说明、`Developer: xjin6`、Released 日期和项目地址，仓库 HTTPS URL
  使用标准 attributed link，可在系统 About 面板中点击打开。
- **macOS v3.1.0 Release 资源修复：** Antigravity 的独立启动按钮与其他 provider
  一样从 `assets/antigravity.png` 绘制；不再因 Cocoa launcher 分支遗漏而落入普通
  按钮文字绘制。Windows 3.1.0 的 `idOpenAntigravity` 原本已走 `p.artwork`，本次经
  源码与回归检查确认无需修改 Windows renderer。
- **beta.2 校准：** 以原 HTML 的 WebKit DOM/截图为基准，恢复背景合成、93/88
  账户卡、68 点桥接卡、原 SVG 图标、独立控件颜色、额度字重和日期 footer；
  恢复脉冲、hover、开关/页面/按压反馈、错误面板、Copy 两秒反馈及切回系统色后
  继续跟随。开关只接受原 44×24 区域的点击，标签/卡片空白不再触发切换。
  固定状态下已对照 18 组明暗截图；没有声称不同渲染器逐像素完全相同。
- 可点击启动图标在 hover 时使用蓝色柔光 `0 0 20px rgba(88,166,255,.16)`，禁用态
  不触发；原生版本用各自绘图实现相应反馈，字体与系统焦点环可能有平台差异。
  旧 Web UI 的过渡为 0.2 秒。**2026-11-27 的提交明确是对齐 TokenX 的既有光效**，
  不能据此认定 TokenX 还缺少它。
- **实现：** [assets/ui.html](../assets/ui.html)、[macos/main.swift](../macos/main.swift)、
  [legacy/lib/windows-dashboard.js](../legacy/lib/windows-dashboard.js)。
- **验证入口：** 原生 `internal/desktop/*_windows_test.go`、`macos/tests/visual-check.cjs`；
  `legacy/test/windows-dashboard.test.js`、`legacy/test/grok-ui.test.js` 为历史对照，不再验收浏览器 fallback。
  外观需在明/暗主题、实际 DPI 与原生窗口中检查。TokenX 对齐时核对最终尺寸和互动，
  不只比较单个 CSS 值。

### KB-010 · 窗口生命周期与可移植打包

- **3.2.1 当前发布资产约定。** 两端公开安装包统一为 `Kobashi_Mac.zip` 与
  `Kobashi_Windows.zip`。Windows ZIP 顶层只包含 `Kobashi.exe`，压缩前继续校验
  x64 GUI PE、版本和资源，Windows 主机继续执行成品 EXE 自检。`dist` 与 Release
  不再保存或上传 `SHA256SUMS.txt`，公开下载摘要使用 GitHub 对每个资产显示的
  SHA-256。标签 Release 固有的 `Source code (zip)` 和 `Source code (tar.gz)` 由
  GitHub 自动生成，无法删除或改名，也不计入 Kobashi 的两个安装资产。

- **3.2.0 源码。** `go run ./cmd/build -target all` 在 Mac 上用同一暂存快照生成两端成品。单端构建保留另一端并标记未配对。发布工作流在组装前核对两个主机的来源清单、提交、架构、自检及产物摘要。

- **状态：源码已具备。** macOS 关闭红色窗口按钮后桥接继续运行，Dock 可恢复同一
  窗口及状态；只有正常 Quit 才结束桥接并执行配置恢复。
- 原生 macOS 的 Swift 父进程通过自己的 stdin pipe 结束 Go 子进程；父进程异常
  退出的 EOF 同样触发清理。Windows 单一 Go/Win32 EXE 支持系统托盘恢复与退出。
  动画在隐藏、最小化、桥接全暂停或减少动画设置下停止。没有默认开启开机启动。
- **3.1 beta.3 修复：** Codex 启动的 `--image-mcp` 辅助进程现在携带所属 Kobashi
  bridge PID，并在 owner 退出后取消在途请求、从阻塞 stdin 读取中返回并自行结束。
  MCP 配置增加不会被 TOML 格式化丢弃的语义 ownership 字段；精确识别并升级
  v2.4.3 的 markerless command/args/timeout 形状，相似用户表仍保留。历史已运行的
  无 owner 参数 helper 需要完整重开 Codex 一次才能换成新生命周期。
- **Windows 3.1.0 图标修复：** 任务栏、标题栏和托盘按实际系统 DPI 分别
  取得原生图标，替代统一放大/缩小同一张 32px 图。Windows 的圆角白底图标使用完整
  系统图标槽位、原品牌 SVG 比例和抗锯齿边缘；EXE 内嵌 16～256px 共 11 档资源，
  与运行时使用同一生成器。macOS Dock 素材和构图不变。
- macOS Apple Silicon 打包为 ZIP。3.1.3 解压后复验 launcher、Go core 和
  `Contents/Helpers/kobashi-pdf` 的权限、架构及完整 bundle 签名，在 Mac 主机上用成品 helper
  渲染双页夹具。Windows 仍生成单一 EXE，内嵌脚本经系统 Windows PowerShell 5.1 调用
  Windows.Data.Pdf；图标/版本/manifest 资源原生链接。构建入口
  已从 Node/pkg 改为 `cmd/build`，仅携带 Go/Swift 和资源；不包含 Node/V8、HTML UI。
  3.1.3 抑制 Windows PowerShell 首次模块加载的 progress CLIXML，并把 Windows 单文档
  WinRT 初始化上限设为 60 秒。共享 bridge 测试使用确定性内存页图，真实 Windows 解码、
  页序、颜色、PNG/JPEG 和超限拒绝由 `internal/pdfinput` 的 Windows 专项测试与打包自测负责。
  Windows 本机构建会执行 `--self-test`，跨平台构建只验证 x64 GUI PE、Go 程序身份
  及资源；两者均保存源码快照，源码途中变化则拒绝发布该构建。
- **当前打包选项：** macOS 构建只生成 Apple Silicon 的 `Kobashi_Mac.zip`；
  Windows 先验证原生 EXE，再生成顶层仅含 `Kobashi.exe` 的
  `Kobashi_Windows.zip`。3.0.0 是最后一个 Intel-compatible release。
  每个产物独立记录 architecture、下载 bytes、unpackedBytes、buildDate 和
  archSelfTest。Dock 图标恢复原纵横比和光学偏移，并显式使用 sRGB。
- **兼容变化：** Go 1.26 工具链的最低 macOS 为 **12.0**，仅支持 Apple Silicon。
  Windows 仍为 10/11 x64。Intel Mac 可继续使用 3.0.0；旧 macOS 可使用已发布
  v2.4.3，不能宣称 3.1.0 原生包仍支持旧目标。
- 所有编译、版本标记、临时 bundle 均在 checkout/OneDrive 以外的临时目录完成。
  成功后才把最终包及校验和写回 `dist`，失败保留旧包；版本取自 `package.json`。
- **实现：** [cmd/build/main.go](../cmd/build/main.go)、[cmd/build/verify.go](../cmd/build/verify.go)、
  [macos/main.swift](../macos/main.swift)、[cmd/kobashi/main.go](../cmd/kobashi/main.go)。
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
- **实现：** [legacy/lib/codex-service-tier.js](../legacy/lib/codex-service-tier.js)、
  [legacy/lib/codex-model-catalog.js](../legacy/lib/codex-model-catalog.js)、
  [legacy/lib/codex-model-capabilities.js](../legacy/lib/codex-model-capabilities.js)、
  [legacy/lib/responses-sse-normalizer.js](../legacy/lib/responses-sse-normalizer.js)、[legacy/index.js](../legacy/index.js)。
- **TokenX 对齐：** 把账号发现、独立验证、速度档声明、请求映射、响应型号及权限
  失效作为同一组能力实现；Fast endpoint 留在内部 registry、从所有用户模型列表
  隐藏。只显示闪电或删除 `service_tier` 并不等于支持 Fast。

### KB-012 · Codex 图片生成与编辑

- **3.2.0 源码。** 图片 MCP 优先报告上游返回的型号，其次是网关实际解析的目标，无法确认时报告未知。图片响应字节保持原样。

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
- 图片 MCP 的进程身份仍是同一个 Kobashi 可执行文件，但属于 Codex stdio 工具，不是
  托盘主实例；3.1 beta.3 将其生命周期绑定到注入它的 bridge，避免主窗口 Quit 后在
  Task Manager 中长期保留。手工运行且没有 `--bridge-pid` 的开发模式继续由 stdin EOF
  管理，不影响独立协议调试。
- 独立图片 gateway 使用 Kobashi Copilot token，不转发客户端 ChatGPT 凭证；401 或
  明确认证型 400 最多重试一次。请求上限 128 MiB、响应上限 64 MiB、默认超时十分钟；
  客户端断开或账号/bridge generation 改变会销毁上下游，旧账号图片字节不会返回。
  图片错误不读写 Codex 聊天 capability registry，也不会移除普通或 Fast 模型。
- 成功响应保留原始 JSON/base64 字节及 `content-type`、`retry-after`、
  `x-codex-imagegen-request-id`。Codex 负责保存及展示；Kobashi 不重新编码图片，避免
  无意移除 C2PA provenance。启动目录刷新只读图片元数据，不自动生图或消耗图片额度。
- **实现：** [legacy/lib/codex-image-generation.js](../legacy/lib/codex-image-generation.js)、
  [legacy/lib/codex-image-gateway.js](../legacy/lib/codex-image-gateway.js)、
  [legacy/lib/codex-image-mcp.js](../legacy/lib/codex-image-mcp.js)、[legacy/lib/codex-config.js](../legacy/lib/codex-config.js)、
  [legacy/lib/codex-model-catalog.js](../legacy/lib/codex-model-catalog.js)、[legacy/index.js](../legacy/index.js)。验证入口为
  `legacy/test/codex-image-*.test.js`、`legacy/test/codex-native-image-*.test.js`、
  [test/codex-config.test.js](../legacy/test/codex-config.test.js)、[test/codex-proxy.test.js](../legacy/test/codex-proxy.test.js)。
- **限制：** 当前以 Codex 原生 JSON generations/edits 为范围，不提供独立图片模型
  picker，也未扩展 Claude/Grok 或通用 multipart Images 客户端。GitHub 图片生成仍是
  preview，受账号计划、组织 policy、安全检查和单独 AI credits 计费影响。实测当前
  Flare quality 接受 `low`、`medium`、`high`、`auto`；不能照搬其他 OpenAI endpoint
  的所有可选值。
- **TokenX 对齐：** 应对齐独立图片目录、严格别名、原生工具路径、凭证隔离、账号
  切换取消、body/response 上限、原始图片字节和 C2PA 保留；若客户端同样按原生
  订阅隐藏工具，还要自动管理本地 MCP 与模型提示，不能要求 API key/第三方插件。
  不要把图片型号伪装成 `/responses` 聊天模型。

### KB-013 · 状态栏 / 托盘品牌与 Bridge 状态菜单

- **3.2.0 源码。** 开关和托盘状态按实际可用性显示。准备或恢复中的行不再由持久开关单独决定。

- **状态：已随 v3.0.0 正式发布。** macOS
  状态栏使用可随菜单栏明暗和选中状态自适应的 Kobashi `<` 品牌标记，不再使用字母 `K`。
- 下拉菜单固定显示 Claude、Codex、Grok；3.1.0 在 macOS/Windows 同步新增 Antigravity
  第四项，3.1.1 增加 WorkBuddy 第五项，均去掉 `Bridge` 后缀。启用项使用正常菜单色，
  暂停项保持可点击并以灰色显示；点击复用现有 toggle API，状态来自既有刷新与开关响应。
  图标先按 alpha 轮廓裁掉素材内边距；Codex 使用空心轮廓与内部终端符号的菜单专用
  template，Grok 采用略大的光学尺寸。启用时使用纯色 template logo 随浅/深菜单
  显示黑/白，暂停时使用语义灰色。全部暂停、
  未连接和启动检查分别显示明确占位，同时保留 Show Kobashi 与 Quit Kobashi。
- **Windows 3.1.0 补齐：** 托盘左键或右键打开菜单，双击恢复主窗口。
  Claude、Codex、Grok、Antigravity、WorkBuddy 在 main 固定五项带等尺寸单色图标；启用项正常文字并勾选，暂停项
  灰色但仍可点击。菜单复用现有 toggle API，确认后与主窗口同步；未连接、启动及
  停止期间有占位提示，忙碌时不重复操作。保留 Show Kobashi / Quit Kobashi。
  这替代 Windows 原来的仅 Show/Quit 菜单；macOS 保持相同的开关交互并同步第四项。
- **实现与验证入口：** `macos/main.swift`、`macos/tests/lifecycle.swift`，
  `internal/desktop/{menu,icon}_windows.go`、`repaint_windows_test.go`、`icon_windows_test.go`。
- **TokenX 对齐：** 若 TokenX 提供状态栏入口，核对品牌 template image、当前五项
  状态行、暂停项可点击、Bridge logo、未连接占位和 Show/Quit 生命周期，不能只替换静态字母。

### KB-014 · Antigravity 原生登录保留与 Copilot Gemini 网关

- **3.2.4。** GenAI 列表、详情、令牌估算、生成、流式生成兼容 `v1` 和 `v1beta`。共享的 `/v1/models` 在本地 Bearer 下保持 OpenAI 输出，仅提供本地 Google key 头时使用 GenAI。独立 Gemini CLI 特殊搜索继续要求已验证版本和原有请求形态。

- **3.2.0 源码。** GenAI 转换识别错误事件和终止标记。Chat PDF 在同一请求内复用相同字节及渲染参数的页面，每次出现仍计入总预算。Gemini CLI 搜索形态继续仅接受核验过的 0.73.0。

- **状态：已随 v3.1.0 正式发布。** 独立的 loopback
  `18925` 支持原生 Chat Completions 和 GenAI 网关，升级旧 session 或首次 GitHub 登录时默认关闭。
  Antigravity 本身把个人 Google 认证与 Enterprise Gateway 设为互斥模式，同一窗口
  无法做到 Codex 式共存。3.1 beta.2 因此不再改用户默认 profile：Kobashi 在
  `~/.kobashi/antigravity-profile` 创建独立 HOME、`.gemini` 与 Electron user-data，
  只在那里写 `gateway`、`models` 并启动第二个 Desktop 实例；正常个人窗口、Google
  keychain、聊天、MCP/plugins 和其他设置保持原样，可与托管窗口同时运行。
  beta.1 的全局字段 ownership journal 会先外科恢复；字段外部修改时保留恢复证据并
  明确报冲突，不覆盖或丢弃。持续损坏 JSON 不修补或截断。
- 参考 CC Switch 官方项目的 Enterprise Gateway、模型元数据和 `@effort` 约定，
  新旧托管 profile 默认使用 Antigravity 原生 `genai` contract；显式 preference
  可选择 `openai` 兼容模式。两者只在需要时处理模型档位、不合法的工具名和缺少
  `properties` 的对象型工具根参数。模型来自当前
  Copilot 账号内兼容的 Google Gemini 目录，不把其他模型伪装成 Neon。总上下文、
  输入预算、输出上限分开处理；推理档位使用实际上游枚举，显示名尾部 Low/Medium/
  High/XHigh/Max 沿用原生选择器约定。未知型号和不支持的档位本地拒绝。
- 支持流式文本、客户端函数调用和结果；Chat 保留原生消息、调用 ID、数字精度与上游
  流事件。GenAI 默认路径保留工具图片、thought signature 和结果链接。Chat 兼容模式
  因 Antigravity 客户端自身省略部分工具结果图片而不宣告 `supportsImages`。
  客户端 `search_web` 的独立 `googleSearch` utility 请求使用账号可用的 Copilot
  Responses hosted Web Search；Kobashi 验证来源 URL 后把摘要/结果交回所选 Neon 主轮，
  不改变主模型、不伪造来源。当前支持的二进制输入为内联图片和内联 PDF。其他 hosted GenAI
  工具、受保护的 Google file/cache 引用及其余二进制类型会返回错误；`countTokens` 为本地估算。
- Desktop/MCP 工具名若不符合 Copilot Chat 的 `^[A-Za-z0-9_-]{1,64}$`，以稳定安全别名
  发送，并在历史调用、forced choice、流式/非流式结果中还原 Antigravity 原名；有效名
  不变。GenAI 转换时去掉 `$schema`/`$id`/`$anchor`/`$comment` 等方言元数据，同时保留
  `properties` 中恰好同名的真实参数。真实 Copilot 已验证原先 400 的 Chrome DevTools
  MCP 名称经映射后可调用并正确还原。
- Antigravity Desktop 2.38 空工作区实际声明 18 个内置客户端工具：工作区/执行 6 个、
  代理编排 6 个、交互状态 3 个、搜索与集成 3 个；桥接完整保留。工具能否执行仍受
  工作区、权限、后台任务和代理状态约束。MCP 工具动态追加、没有固定上限。个人
  Google 登录拥有的 Voice、插件账号和 Marketplace entitlement 不由 Copilot 模型注入。
- 网关使用单独的本地随机密钥，GitHub/Copilot 凭据留在 Kobashi；客户端的 Google
  认证头/cookie 不转发上游。账号变化、开关 off/on、客户端断开和退出取消旧请求，
  认证最多重试一次，权限目录刷新失败不授权旧缓存，流中断不伪造成功结束。
- Windows 与 Apple Silicon Mac 共享 Go 核心；Cocoa/Win32 同步提供第四张
  卡片、独立桌面启动图标与状态栏/托盘开关。为保留原 68 点卡片和间距，面板扩为
  400×656；登录/设备码居中和 footer 同步适配。启动器按 profile 身份复用/前置托管
  实例，不会误前置个人窗口，也不强停任何实例。冷启动后用同 user-data 再启动一次，
  走 Electron `second-instance` 显示窗口。**生效条件：** 托管客户端在启动时读取网关/
  模型配置；模型变更需用户完整退出并重开托管窗口。升级 beta.1 后，个人窗口需正常
  退出重开一次才会读取已恢复的默认配置。两个窗口并存不表示两种认证在同窗合并。
- **实现与验证入口：** `internal/bridge/antigravity_*.go`、`app.go`、`session_context.go`、
  `desktop_launch.go`、`macos/main.swift`、`internal/desktop`、对应 Go/Swift 测试；
  `THIRD_PARTY_NOTICES.md` 与内嵌 `--licenses` 包含来源、MIT 许可和图标署名。
- **TokenX 对齐：** 同时比较客户端 gateway 协议、模型输入/输出预算、推理档位别名、
  函数调用与签名/图片往返、登录边界、配置恢复和双目标 UI。CC Switch 的透传适配器
  本身不证明 GenAI→Copilot 转换已经验证；不能只复制配置键或新增一个开关。

- 3.1.3 在 GenAI 接受普通消息、`functionResponse.parts` 或紧随工具结果的内联 PDF，
  为 Chat-only Gemini 渲染有序页图，和普通图片合并检查模型限制。显式 OpenAI 模式可以处理
  已提供字节的 PDF；agy 1.5.30 的 `read_file` 若仅给出二进制类型提示，网关会明确提示改用
  受管 GenAI 模式。受保护的 Google 文件引用需要客户端提供文件字节。
- 独立 Google Gemini CLI 0.73.0 可显式使用同一 18925 网关与本地 key，并在自己的隔离目录
  选择 `gemini-api-key`。支持 `read_file` 的同级媒体结果、并行调用和 `countTokens`。
  其 `google_web_search` 会另发固定型号名的纯搜索请求；网关验证选定 Gemini 和可用搜索模型，
  只交给搜索上游单条查询，并将来源送回原会话。启动方法、验收环境和 Google 账号服务边界见
  [非 Codex 客户端适配报告](NON_CODEX_COMPATIBILITY.md)。

### KB-015 · WorkBuddy 原生 Responses 网关与个人账号 / Remote 共存

- **3.2.5。** 取消 3.2.4 的 5.12.3 限制及遇到其他版本时撤回模型的行为。安装、配置和启动均不要求特定发行号或版本区间。保留持锁后复核、更新未完成时保留条目和摘要、暂存记录不授权启动、外部编辑冲突保护。配置内容未变时保留客户端已经加密、排序或重新排版的文件原字节。

- **3.2.0 源码。** 双版本写入前增加仅含受管内容摘要的中断记录，支持再次启动时恢复。相同内容不再替换模型文件。流式工具保留调用身份，长推理文本改为增量缓冲。`none` 到最低支持档位的兼容作用于符合条件的请求，不依赖标题提示词。

- **状态：已纳入 3.1.1；正式构建与发布证据见本日 3.1.1 更新记录。** 新增独立 loopback `18926`、
  默认关闭的 WorkBuddy Bridge、随机本地 gateway key、独立请求 epoch，以及 Cocoa/Win32
  第五张卡片、launcher 和状态栏/托盘开关。账号切换、off/on、客户端断开和 Kobashi
  退出只取消 WorkBuddy 自身请求，不借用 Claude/Codex/Antigravity 的 enable 或会话状态。
- 以本机国内 WorkBuddy 5.12.3、国际 WorkBuddy AI 5.12.3 及其 embedded CLI 2.181.0
  的实际 custom-model contract 为准；两套官方客户端虽然安装身份和 HOME 分离，但当前
  Responses engine / custom-model contract 一致。Kobashi
  为当前 Copilot 账号中支持 streaming/tool calls、policy 启用且 token limits 完整的模型
  生成 `api: "openai-responses"` 条目。原生 `/responses` 优先；已验证的 Google
  `gemini-*` Chat-only 型号（当前为 Gemini 4 Neon）通过 Kobashi 内部 Responses↔Chat
  façade 发布，其他未验证 Chat-only vendor 仍拒绝。模型 ID、真实 vendor、输入/输出预算、
  vision 和 reasoning effort 均来自实时目录；Fast/internal/权限关闭或能力不完整型号不发布。
  `relatedModels.lite/reasoning` 指回同一受管型号，避免辅助任务静默掉回官方推理。
- WorkBuddy 继续生成并消费原生 Responses：Kobashi 保留 `instructions`、`input`、
  `tools`、`tool_choice`、函数调用/结果 ID、用户及工具图片、`reasoning.encrypted_content`、
  commentary/final phase、usage、未知扩展和 SSE 事件。只对 Copilot 明确约束做窄兼容：
  非法/超长函数名使用稳定 alias 并双向还原，根 object schema 缺 `properties` 时补空对象，
  以及依据结构化上游错误有界协商 reasoning 字段。Neon façade 保留 reasoning opaque、
  tool-result 图片与 `extra_content.google.thought_signature`，并用账号 generation/bridge epoch
  隔离的 512-call、16 MiB bounded history 恢复客户端不能回放的签名；call ID 歧义失败关闭。
  Chat 流缺 finish/[DONE] 时不合成成功完成事件。真实 WorkBuddy 5.12.3 还会在正文已显示后
  因 Copilot object 型 `cache_write_tokens_details` 拒绝 final usage；出口只删除这个非数字
  扩展、保留标准 totals/cache reads，并补缺失的 `output_text.annotations: []`。
- 3.1.3 在两种 5.12.3 客户端继续使用原生 Responses。其 `input_file` 走原生
  Responses 时保留原始文件；走 Gemini/Neon Chat 时，用户和工具提供的 PDF 均转为页图，
  UTF-8 文本文件还原为文字，外部 file ID/URL 会给出错误。并行工具的结果和图片按调用 ID
  关联。签名回放按实际模型再分隔，支持结构化输出、拒绝及失败事件；上游中断或回放上下文
  不完整时显式报错。已有非空且无法回收的客户端文件锁在取消或超时后结束等待。
- 3.1.3 兼容 WorkBuddy 5.12.3 `SessionTitleService` 继承当前 only-reasoning 模型
  却显式请求 `reasoning.effort=none` 的合同。仅这个不可能满足的值会映射到模型实际公布的
  最低档，其他未知或不受支持的 effort 仍返回 400。严格模型目录继续拒绝 stale 权限，
  仅对 408、5xx 与读取中断执行最多三次、总退避 600 毫秒的刷新，403 不重试，最终 503
  明确记录尝试次数。
- **同 profile 共存。** 一个 WorkBuddy toggle 同时向符合安装与配置条件的国内 `~/.workbuddy/models.json` 与国际
  `~/.workbuddy-ai/models.json` 累加相同的
  `KOBASHI_WORKBUDDY_OWNER: "v1"` 原生 Responses 条目；显式
  `WORKBUDDY_CONFIG_DIR` / `CODEBUDDY_CONFIG_DIR` 仍是单目标 override。不改
  authentication、官方 endpoint、cookies、keyblob、`settings.json`、数据库、会话、
  workspace、plugin/MCP、skills 或 Remote Host 状态。WorkBuddy 的 SmartMerge 让个人
  官方模型与 Kobashi 模型同窗共存，不需要 Antigravity 式第二 profile，并约一秒热加载。
- 配置更新兼容每个 WorkBuddy profile 的 `.models.json.workbuddy.lock`（10 秒 stale、
  2 秒有界等待），多个 target 按规范化路径固定顺序持锁，
  保留顶层 array/object 形状、用户模型顺序和未知字段；缺失/空 `availableModels` 不创建，
  既有非空白名单只增删准确受管 ID。私有 ownership journal 对除 `apiKey` 外的 applied
  shape 取指纹：v3 journal 为国内/国际 target 分别保存 path、key hash 和 entry digest，
  共享一个稳定 client→upstream route map；WorkBuddy 将 key 改为 `$wbEncrypted`
  envelope 属正常转换，其他字段或
  条目被外部编辑/删除则保留文件和 journal 并报冲突。损坏 JSON 原字节不动，文件原子
  0600 写入；第二个 profile 或 journal 发布失败会在仍持锁时精确回滚本轮先前 target
  的原字节。GitHub/Copilot token 从不进入 WorkBuddy。
- WorkBuddy 5.12.3 对 custom model 固定显示 `name:id`，没有受支持的 hide/displayName 字段。
  Kobashi 因此让 owned entry 的 client `id` 与 `name` 同为稳定友好别名（例如
  `GPT-5.6 Sol · Kobashi`），并在 ownership journal 维护 `clientID → upstreamID`；
  18926 发上游前才换回真实 ID，JSON/SSE response.model 再恢复本次请求 client ID。
  `relatedModels` 和非空 allow-list 使用 client ID；重名/用户占用用 upstream hash 稳定消歧。
  v1/v2 raw-ID 行原子迁移到 v3 并分别继承两个 profile 的 WorkBuddy 加密 key，旧 raw ID/`custom-local:raw` 继续可路由，
  reasoning envelope 与签名 history 始终绑定真实上游 ID。WorkBuddy 5.12.3 在客户端侧
  会先按当前 catalog 查旧会话的 model；raw 行移除后，已打开的旧任务需重新选择 friendly
  model 或新建任务，`aliases` 不能绕过。网关 raw-ID fallback 只保护确实到达 18926 的旧请求。
- WorkBuddy 5.12.3 产品层声明 68 个工具、主 CLI agent 使用其中 60 个，涵盖 Agent/Task/
  Skill、文件/终端、MCP、Web、ComputerUse、媒体、Workflow/Monitor/REPL、automation 和
  Remote Host；这些能力属于 WorkBuddy harness，不由 Kobashi 复刻或授权。隔离官方
  embedded harness 已用临时 HOME、synthetic key 和本地 mock 验证 Responses 请求包含
  encrypted reasoning 并完成原生工具循环；尚未把用户真实 Desktop 改成 Kobashi 模型，
  用户随后安装候选并确认同 profile 正常连续对话；首次真实回复暴露的 final usage 10000
  已定位并修复。个人 Remote、dynamic MCP、Neon 工具签名和图片的最终实机回归仍需新版候选。
- **实现与验证入口：** `internal/bridge/workbuddy_{catalog,config,gateway,chat}.go`、
  `desktop_launch.go`、`session_context.go`、`app.go`、`macos/main.swift`、`internal/desktop`、
  对应 Go/Swift 测试。配置算法参考 CC Switch MIT `workbuddy_config.rs` 当前 main；
  CC Switch 覆盖腾讯版 `~/.workbuddy` 的外科配置写入，其 MIT Responses↔Chat/signature
  算法可作为 Neon façade 参考；Kobashi 另行实现双 profile 原生 Responses、国际版
  `.workbuddy-ai`、Copilot 目录、gateway
  鉴权、usage 边界与双目标 UI。模型 entry 保留真实 vendor；MAI 显式使用固定 2.13.0
  LobeHub Microsoft icon URL。主面板在原 32×32 tile 的一像素边框内使用 30×30 绿色
  WorkBuddy 图并保留共享 hover/glow，菜单用独立白色 template。
- **单行双版本 launcher。** Windows 只接受 `WorkBuddyAI.exe`/`WorkBuddyAI-app.exe` 与
  `WorkBuddy.exe`/`WorkBuddy-app.exe` 的已知安装层级和精确运行路径；两版都有窗口时按
  Win32 z-order 前置最近使用者，均未运行时保持国际版优先。macOS 分别校验
  `/Applications/WorkBuddy AI.app` / `com.workbuddy.workbuddy-ai` 和
  `/Applications/WorkBuddy.app` / `com.tencent.workbuddy.mac`。启动脚本不枚举模糊名字、
  不停止进程；只有一个 WorkBuddy 图标和 toggle。
- Windows 3.1.3 还能从当前用户与机器的卸载注册表读取精确 `WorkBuddy` /
  `WorkBuddy AI` `InstallLocation`，支持安装在其他本地盘符。注册表候选仍须满足
  `WB-ACTIVATION-1`、`healthy`、当前激活目录和对应产品运行文件名，并逐级拒绝
  root、`versions`、版本目录、launcher 或 runtime 的 reparse point。固定路径优先，
  自定义候选稳定排序。UNC、设备路径、相对路径和相似产品名不会取得启动或配置资格。
- **生效与限制。** WorkBuddy 企业策略可以隐藏或拒绝本地模型。Kobashi 遵守该策略。
  5.12.3 是已有的协议验证样本。保留原生 Responses，不自动降级到 Chat。
  Windows 根据 `activation.record` 定位当前运行文件，macOS 核对应用标识与可执行文件。
  可选清单明确关闭自定义模型或指向不同配置目录时，同一产品的副本暂停自动接入。
  仅缺少可选清单仍可识别。只剩旧 runtime/profile 目录不会
  新取得写入资格。default/override profile parent 与 `models.json` 均拒绝 symlink、junction
  或 resolved-path 重定向，并在持锁前后复核。WorkBuddy 正在打开不妨碍热更新，Kobashi 不会
  自动停止或重启它。
- **TokenX 对齐：** 比较 additive model overlay、Responses 原生 reasoning/tool/image
  往返、本地 key、文件锁、加密 key 例外、外部编辑冲突、个人 Remote 同 profile 边界及
  双目标第五模块；不能把 CC Switch 的配置写入等同于 Copilot 协议桥已经实现。

## 更新记录

### 2026-12-16 · 3.2.5 WorkBuddy 独立升级

- **触发与范围。** 用户希望 WorkBuddy 升级时无需同步升级 Kobashi。涉及 KB-008、KB-009、KB-010、KB-015。Apple Silicon 与 Windows x64 的国内版和国际版同时取消版本白名单。Codex 配置、Grok Build 和独立 Gemini CLI 的条件保留原样。
- **实现。** `internal/bridge/client_compatibility.go`、`workbuddy_discovery.go`、`workbuddy_product.go`、`workbuddy_install_*.go`、`desktop_launch*.go` 根据产品、当前安装、可选公开清单和已提交的目标判断可用性。版本信息用于定位、展示及发现安装切换。`workbuddy_config.go`、`workbuddy_schema.go` 识别数组与对象结构，保护个人模型、已有可见列表和密钥加密格式。遇到重复字段、未知容器或无法安全更新的受管条目时停止写入。`providers.go`、`assets/native-messages.json`、`macos/main.swift` 和 `internal/desktop` 统一状态、提示与辅助说明。`.github/workflows/native.yml` 将升级和配置结构回归纳入双端检查。
- **生效与边界。** 手动换用新版后，按已启用状态启动、重试或从 Kobashi 打开 WorkBuddy 时复核安装。若更新仍在替换文件，等完成后再重试。新安装布局、配置结构或原生 Responses 协议变化仍可能需要适配，未改动企业权限。见[兼容性记录](NON_CODEX_COMPATIBILITY.md)。
- **验证。** 本机只读核对 WorkBuddy AI 5.12.3 应用包，模拟国内和国际版的升级、混装、回退、中断、密钥加密及文件保护。完成 28 组 Cocoa 与 WebKit 参考对照，检查深浅主题的安装及配置错误提示。未使用个人登录或用户会话，未实测未来发行版。
- **本地构建与检查。** Apple Silicon 通过全仓 Go 竞态测试和静态检查、278 项 Cocoa 检查、88 项服务对照及两项配对检查。Windows x64 通过静态检查及交叉编译。`-target all` 从同一份暂存源码生成两个 ZIP，222 项输入的来源摘要为 `47d125ce82f2bf4b173cde1559371b33810a7fb8efa9cc2f3871fc88117432da`，配对及 ZIP 校验通过。Mac 包验证解压后的架构、可执行权限、签名、运行自检及 PDF。Windows 本地验证 PE、资源、ZIP 单成员及 EXE 字节一致性。
- **双端原生验证。** [主分支工作流 49799127766](https://github.com/xjin6/kobashi/actions/runs/49799127766) 在 macOS arm64 和 Windows x64 对同一提交 `280e85b` 完成全仓竞态、静态检查及原生打包自检。Mac 通过 Cocoa、WebKit 对照和包签名检查。Windows 通过实际 PowerShell 启动条件检查、Win32 测试、WinRT PDF 和 EXE 自检，另核对深浅主题的 144 DPI 连接页截图。启动条件测试使用模拟安装，未启动用户的 WorkBuddy。
- **发布。** [v3.2.5](https://github.com/xjin6/kobashi/releases/tag/v3.2.5) 指向 `280e85b`，已公开为 Latest。[标签工作流 49800283443](https://github.com/xjin6/kobashi/actions/runs/49800283443) 的 Windows 构建通过，Mac 一直未分配运行器，取消排队后手动发布了上述同一次主分支工作流产生的两个原生 ZIP。用 `check-native-pair.cjs` 按原生主机、工作流、提交、全部来源和摘要复验。重新下载后逐字节核对、ZIP 完整性和 GitHub SHA-256 全部一致。Mac 包摘要为 `61c35ba9f1a24b63d72b19b407035cf2b9f2988db9de813b35a78b04553e700c`，Windows 包摘要为 `9edac798bf99390b8597d6743f99aa7a8943d03d059f8ad560227435db8a64c8`。保留 3.2.4 供回退。
- **TokenX 对照。** 核对安装发现、能力声明与双目标启动条件，模拟同一产品多副本、锁内切换、不同版本共存及升级不改写文件。未检查 TokenX 当前源码。

### 2026-12-16 · 3.2.4 客户端更新与协议兼容

- **触发及范围。** 用户询问客户端更新后的接入稳定性。涉及 KB-002、004、005、006、007、008、009、010、014、015。核对范围见[兼容性记录](NON_CODEX_COMPATIBILITY.md)和 `internal/bridge/client_compatibility.go`。Codex、Claude Code、Claude Desktop、Antigravity、Mac 原生 Grok.app、Windows Grok Build 不按客户端版本数字拒绝接入。WorkBuddy 双版本和 Mac Grok Build 继续按上方核验范围识别，Gemini CLI 限制只适用于专用搜索。
- **变更。** `models.go`、`lifecycle.go`、`platform_windows.go`、`desktop_launch.go` 修复 CLI 优先级、短命进程和 Store 激活时路径切换。保留 Codex 原生账号与 3.1.3 的 TOML 及备份逻辑。`claude_gateway.go`、`claude_search.go`、`antigravity_gateway.go` 增加前述接口形态。`grok_build_*.go`、`grok_windows_launch.go` 复核安装文件和受管窗口。`workbuddy_{config,discovery}.go`、`desktop_launch_workbuddy_scripts.go`、`providers.go` 区分更新中、已核验、未支持和未安装。`macos/main.swift`、`internal/desktop` 和 `assets/native-messages.json` 统一行内提示及辅助说明。
- **生效及限制。** 用户手动换用新版本后，在启动恢复、开关操作或打开受管客户端时重新核对。更新进行中等安装完成后重试。不会自动重启用户程序或扫描个人会话，未验证的新版本不自动扩展授权。没有验证用户实际 Windows 安装、真实 Remote、商业上游或所有未来发行版。
- **本地验证。** Apple Silicon 完成全仓 Go 竞态测试、静态检查、88 项服务对照、275 条 Cocoa 检查和 28 组 WebKit 对照。隔离使用本机 Codex 副本验证内置模型目录、模拟登录和推理，使用已签名 Grok Build 3.33.38 离线验证配置解析。Windows x64 完成交叉编译及静态检查。双目标通过 `-target all` 暂存打包与配对校验，本地来源摘要为 `2f7fe62be0f1c05157b018211b6122982d04226d1879c68b5cde4f3f9661f1ce`。Mac 包通过解压、签名、架构、PDF 和运行自检。Windows 包通过 PE、资源和解压后 EXE 一致性验证，本地未执行 Windows 程序。
- **正式验证与发布。** [主分支验证](https://github.com/xjin6/kobashi/actions/runs/49764505672)及[标签工作流](https://github.com/xjin6/kobashi/actions/runs/49765338724)均通过，含双端新增客户端升级回归、全仓竞态及静态检查。macOS arm64 完成 Cocoa、WebKit 参考对照、签名和运行自检。Windows amd64 完成 Win32 测试、WinRT PDF、原生 EXE 自检和压缩前后字节比对。两端来源记录及 217 项输入均对应提交 `9aefa63`。[v3.2.4](https://github.com/xjin6/kobashi/releases/tag/v3.2.4) 已公开为 Latest，下载复核 ZIP 完整性、文件名和 GitHub 及构建记录摘要一致。Mac ZIP SHA-256 为 `3ce103529ef37e574b929cc0ae860972a5c3305ee1fcb0bbac9bb50357310e4f`，Windows ZIP SHA-256 为 `01616a0397ef0d03e1da29ab1256d9afc08733d08a9b4ca43bf68762c7a8779d`。保留 3.2.3 供回退。
- **TokenX 对照。** 核对发现、配置和启动对同一版本的判定是否一致，覆盖升级中断、同产品混装、旧版残留、降级重试、工具版本与协议分流。未检查 TokenX 当前源码。

### 2026-12-16 · 3.2.3 Codex 配置路径回滚到 3.1.3

- **决定。** 真实 Windows 机器在 3.2.2 仍显示 Codex `Config failed`。虽然日志对应的扩展 provider 和 Windows 文件锁回归都能在 CI 复现并通过，实际机器仍不满足 3.2.x 的新配置所有权假设。用户明确要求 Codex 部分回滚到 3.1.3，同时保留其他提升。
- **源码范围。** `internal/bridge/config.go` 的 Codex 注入和恢复恢复 3.1.3 顺序与 `.bak` 语义；`internal/bridge/toml.go` 恢复 3.1.3 文本扫描、provider 替换和恢复实现；移除 3.2.x 专用 `codex_config.go`、语义 ownership journal、扩展 provider 和目录延后逻辑。Codex 模型筛选、协议约束、流式输出、图片历史预算、原生 profile/Remote 分离及共享网络仍保留当前实现。
- **保留提升。** Claude、Grok、Antigravity、Gemini CLI、WorkBuddy、PDF、工具身份、流终态、长回答内存优化、双端行状态、登录体验和恢复机制保持 3.2.x。Release 继续使用 `Kobashi_Mac.zip` 与 `Kobashi_Windows.zip` 两项安装资产。
- **验证要求。** Apple Silicon 运行全仓 race、静态检查、Cocoa 与打包验证；Windows 运行全仓 race、静态检查、原生 PDF、打包 EXE 自检和当前 Codex 3.1.3 行为夹具。标签工作流必须从同一提交生成两个 ZIP。最终仍需用户真实 Windows 配置验收，不能以合成测试代替。
- **构建与发布。** 本地 `-target all` 从同一暂存快照生成两个 3.2.3 ZIP，来源摘要为 `7e0dc5ea35f8df1b19ccaef48baf3efffbca147c222a43fd0757764d6c4ebb70`。Mac ZIP 完成 arm64、签名、运行自检与原生 PDF 检查；Windows ZIP 顶层只含已通过 x64 GUI PE、版本和资源复验的 `Kobashi.exe`，本地为交叉构建。`dist` 仅保留两个 ZIP。标签工作流 [49722345599](https://github.com/xjin6/kobashi/actions/runs/49722345599) 在 Mac 和 Windows 主机从同一提交重新构建并发布。公开 `Kobashi_Mac.zip` 和 `Kobashi_Windows.zip` 的 SHA-256 分别为 `fa612700232bfdd02c1968f06fec3e3b49996cfe2fc38095585d869b03aa60c9` 和 `b6b40f787b24b557f2ffe6c1184754d00ef5bf43dd72165c8d95760f0ce54b78`，Windows ZIP 内部 EXE 为 `a90a73d3fed7af2dae2bfacb80deac59d2eb375d86bf470b80faded2f8a3cf60`。公开下载后复验两文件白名单、ZIP 成员和压缩完整性通过。3.1.3 在用户确认前继续保留为回退版本；3.2.0～3.2.2 保留撤回说明且不作为 Latest，安装资产已经删除。
- **涉及：** KB-002、KB-003、KB-004、KB-009、KB-010。TokenX 不应复制已撤回的 3.2.x Codex 配置 ownership 设计；其他共享协议改进继续对齐。

### 2026-12-15 · 3.2.2 Codex 扩展 provider 迁移与双 ZIP 正式版

- **真实触发。** 用户在 Windows 升级 3.2.0 和 3.2.1 后均看到 `Config failed · Retry`。私有日志给出精确错误 `Codex provider kobashi already belongs to another configuration`。旧 provider 的四个路由核心字段仍精确指向 Kobashi，但 Codex 或其他配置工具增加了附加字段。3.2.x 初版只把“恰好四字段”认作旧 Kobashi 表，因而把自己的扩展旧表误判成外部冲突。此前修复的 Windows 文件共享问题真实存在，但不是该机器这次失败的最终原因。
- **所有权修复。** `internal/bridge/toml.go` 继续用严格四字段规则判定可删除 provider，同时新增只复用、永不删除的兼容扩展规则。只有根 selection 为 `kobashi`，且 name、loopback URL、Responses wire 与互斥认证模式全部精确匹配时才复用扩展表。附加字段不写入 journal，也不会在恢复时删除。可信 3.1.3 `.bak` 可恢复原 selection；无可信 backup 时保留升级前 selection，避免猜测用户意图。
- **回归覆盖。** 新测试覆盖 Windows CRLF、反斜杠与带空格路径、3.1.3 config 与 `.bak`、无 backup、连续两轮启停、native/legacy auth、附加字段保留及 inactive、错误 name、错误 URL、错误 wire、双 auth 等拒绝样例。Windows 文件锁回归和缺失/损坏目录的严格失败继续保留。
- **资产契约。** 本版把新双 ZIP 规则纳入正式源码和标签工作流。公开安装资产仅为 `Kobashi_Mac.zip` 与顶层只含 `Kobashi.exe` 的 `Kobashi_Windows.zip`。GitHub 自动显示的两个 Source code 项无法删除或改名，不属于安装资产。
- **构建与发布。** 本地 `-target all` 从同一暂存快照生成两个 3.2.2 ZIP，来源摘要为 `d591e5bc39fcb981d2a8f93f306ecd4e85bf802d27f1cb6bee515d13bcf3cecb`。Mac ZIP 完成 arm64、签名、运行自检与原生 PDF 检查；Windows ZIP 顶层只含已通过 x64 GUI PE、版本和资源复验的 `Kobashi.exe`，本地为交叉构建。`dist` 已只保留两个 ZIP。标签工作流 [49490483876](https://github.com/xjin6/kobashi/actions/runs/49490483876) 在 Mac 和 Windows 主机重新构建并发布，Windows 原生通过文件锁与日志对应的 3.1.3 扩展 provider 两项独立门禁。公开 `Kobashi_Mac.zip` 和 `Kobashi_Windows.zip` 的 SHA-256 分别为 `a34ee39208ce3b9af9bb2f8d1ae53c67a4770c3699752df953ba868973b0b71a` 和 `b58f05da573272f298a409a2fc7edfe6b598d32022a582814b8898d2e8a7ccfe`，Windows ZIP 内部 EXE 为 `0af54cc6f8c5df47243512a7e2ffa2c16b5846b07e4f808f0d2b16924cd3939f`。公开下载后复验成员和压缩完整性通过。3.2.0 与 3.2.1 保留撤回说明但不保留安装资产。真实账号的 Codex profile、workspace、插件与 Remote 继续由官方客户端管理，推理仍通过 Kobashi provider。
- **涉及：** KB-002、KB-004、KB-009、KB-010。TokenX 需同时保留“可删除所有权”和“只复用兼容表”的区别，不能仅放宽旧 owner 判断。

### 2026-12-15 · 3.2.1 双 ZIP Release 资产

- **触发与行为。** 用户要求 Release 只维护 Mac 和 Windows 两个安装资产，并统一采用可辨认的平台名与 ZIP 格式。`cmd/build`、配对来源检查、GitHub workflow、README 和发布说明统一改用 `Kobashi_Mac.zip` 与 `Kobashi_Windows.zip`。Windows ZIP 顶层只允许一个 `Kobashi.exe`，不改变程序内部文件名和 Win32 启动方式。
- **校验与摘要。** Windows 在压缩前继续执行 PE、版本、资源与主机匹配的 `--self-test`，压缩后复验成员名、数量及提取字节。Mac 继续执行解压、arm64、0755、完整签名、PDF 与运行自检。双端 provenance、提交、来源清单与 ZIP 摘要仍在发布任务内部配对；不再把 `SHA256SUMS.txt` 作为第三项公开资产。
- **GitHub 边界。** Release uploader 的白名单严格为两个 ZIP。GitHub 自动追加的两项 Source code 下载无法移除或改名，不属于安装资产。当前 3.2.1 Release 原地替换资产，不创建新版本号；标签和源码提交不因文件名调整而移动。
- **双目标与 TokenX。** Apple Silicon 和 Windows 的源码、构建器、测试、安装说明及 Release 契约在同一变更中更新。TokenX 对齐时应核对外层资产名、Windows ZIP 单成员、内部 EXE 验证和 GitHub 自动源码项边界，不能只把 EXE 改扩展名。
- **状态。** 3.2.1 Release 曾原地替换为两个公开安装 ZIP，并在删除旧资产前重新下载复核。用户日志随后确认另一项 Windows Codex 迁移回退，因此该版本保持撤回状态，两个安装 ZIP 已在 3.2.2 通过真实 Windows 迁移门禁并发布后删除。双 ZIP 契约从 3.2.2 起由源码构建器和标签工作流直接生成。页面另外两项 Source code 仍为 GitHub 自动项。
- **涉及：** KB-010。

### 2026-12-15 · 3.2.1 Windows Codex 目录占用兼容

- **触发与影响。** 3.2.0 把 Codex 模型目录的原子替换失败升级成整个 Bridge 配置失败。在 Windows 上，正在运行的 Codex、同步程序或安全软件若打开旧目录时没有共享删除权限，`MoveFileExW(REPLACE_EXISTING)` 会失败，界面显示 `Config failed · Retry`。3.1.3 只记录该刷新失败，因此没有阻止 Bridge。3.2.0 已撤为预发布，3.1.3 在修复发布前恢复为 Latest。
- **修复。** `internal/bridge/models.go` 仅在磁盘上已有完整、结构有效且模型标识不重复的 Kobashi 目录时延后替换，继续启用 Codex 并标记 `needs_restart`。缺失、过大、损坏或不完整的旧目录仍令配置失败。`desktop_launch.go` 打开 Codex 前重试发布；新进程读取成功目录后回到 Active，仍在运行的旧进程继续显示重开提示。
- **诊断。** 控制状态只返回固定的安全 detail 代码。Cocoa 与 Win32 的 tooltip 和辅助功能可区分目录写入、文件访问、无效配置、外部修改和状态保存，原始路径及系统错误仅保留在本地日志。
- **双端覆盖。** 共享逻辑同时用于 Apple Silicon 和 Windows。新增跨平台延后/严格失败测试、Codex 启用阶段测试，以及 Windows `CreateFileW` 不含 `FILE_SHARE_DELETE` 的真实文件占用回归。发布工作流单独执行该 Windows 用例。Apple Silicon 不受该文件共享限制，界面 detail 合约保持一致。
- **构建与发布。** 本地 `-target all` 从同一暂存快照生成 3.2.1 双端成品，来源摘要为 `f34f4dbb462a2a1821dd00d763ecec38bdf5162338799cab0e22ba325be7330c`。Mac 包完成模式、架构、签名、运行自检和原生 PDF 检查；Windows 包完成 x64 GUI PE 和资源检查，本地为交叉构建。标签工作流 [49480323443](https://github.com/xjin6/kobashi/actions/runs/49480323443) 在 Mac 和 Windows 主机重新构建并发布，其中 Windows 单独通过无 `FILE_SHARE_DELETE` 的真锁回归。公开 Mac ZIP 和 Windows EXE 的 SHA-256 分别为 `2e3e67a1096b494a265fe7b73b21db9e79932ea347eca37fc3242d7e21eab000` 和 `36f20820ab25c9ec986e71ce27a251cdf9456e2e1017cb3a937eede1d60cf078`。下载后按公开清单复验均通过。3.1.3 继续保留为已知可用回退，3.2.0 保留撤回记录。真实第三方账号和 Remote 仍由官方客户端及其权限决定。
- **历史资产清理。** 保留 3.2.3 当前版、3.1.3 回退版、3.0.0 最后 Intel Mac 版和 2.4.3 原生迁移基线的资产。其余 66 个历史二进制、校验和及构建附件共约 1.82 GB 已从 GitHub Release 删除，标签与发布说明继续保留。3.2.0～3.2.2 的撤回说明保留，安装资产已经删除。
- **涉及：** KB-002、KB-004、KB-009、KB-010。TokenX 需区分可安全复用的有效旧目录与首次发布失败，不能重新把任意写错误静默忽略。

### 2026-12-15 · 3.2.0 配置恢复、模型目录、协议与双端生命周期

- **触发及范围。** 对照[独立审查](KOBASHI_REVIEW_2026-12-15.md) R1–R10 的反例，修复启停遗留、模型行为跨版本继承、准备期间跨客户端阻塞、流终态及工具身份错误。覆盖 KB-001～010、012～015，保留 KB-011 Fast 和精确 Ultra 能力检查。旧版历史样例保留，3 个曾要求跨型号模板或无证据视觉能力的原生目录期望独立记录。
- **状态与恢复。** `internal/bridge/{app,providers,config,codex_config,toml,workbuddy_pending}.go` 记录用户意图、实际阶段及恢复责任。写入失败撤销本轮仍可证明归属的项，用户改动保留，主动断开先终止账户再逐项恢复。新一轮不会接收旧回调。`macos/main.swift`、`internal/desktop`、`assets/native-messages.json` 共同实现取消、重试、恢复、设备码退出和版本提示。
- **目录与适配。** `models.go`、`proxy.go`、`claude_{desktop,gateway,output}.go`、`sse.go`、`chat_stream_tools.go`、`workbuddy_chat.go`、`antigravity_{config,output,search}.go`、`chat_pdf.go`、`internal/imagemcp` 处理前述变更。删除未注册的旧 Claude 网关及其转换器，测试改走注册入口，统一额度刷新。`client_compatibility.go` 和 `workbuddy_discovery.go` 的版本范围见[兼容报告](NON_CODEX_COMPATIBILITY.md)。
- **性能和诊断。** `diagnostics.go` 按分组统计最近 64 条记录的 p50/p95，默认关闭。首个可见事件以网关写出为准。超大事件跳过内容分析。M1 Pro 单处理器、8,192 个 16 字节合成分片，Claude 正文和 WorkBuddy 推理每流累计堆分配分别约从 593.74、587.32 MB 降至 23.21、23.93 MB。结果只适用于合成转换，不代表常驻内存、模型质量或真实网络延迟。
- **生效。** 手动换用新安装包后生效。Codex 需完整启动才加载新 picker，已运行的 Antigravity 受管窗口按提示手动重开。WorkBuddy 模型热加载。历史版本已经丢失且没有可靠记录的值无法凭空恢复。
- **Apple Silicon 验证。** 已运行 `go test -race -count=1 ./...`、`go vet ./...`、88 项历史服务样例、真实 Core Graphics 双页 PDF 通过模拟网关、四套隔离 Cocoa 测试以及 26 组明暗主题 WebKit 参考对比。新增状态与恢复页人工检查，保留原生登录按钮、设备卡与历史参考约 40、20 点的纵向差异。没有执行真实账户推理或第三方桌面交互验收。
- **Windows x64 验证。** 已交叉编译测试及带 `kobashi_native_pdf` 标签的完整网关用例，运行目标 `go vet`。未在 Windows 主机执行程序、WinRT、PAC、托盘或 UI 辅助功能检查。`.github/workflows/native.yml` 增加独立串行原生 PDF 验证、界面截图和双包来源校验，本地未触发远端工作流。
- **构建与发布。** `v3.2.0` 曾使用标签工作流在 macOS 与 Windows 主机从同一提交重建，并在发布前核对来源清单、提交、主机自检、架构和安装包摘要。用户实测发现本条记录所述的 Windows Codex 目录占用回退后，该版本已撤为预发布，并在 3.2.1 通过真实 Windows 文件锁回归后删除安装资产。标签、发布说明和源码保留为历史记录。
- **TokenX 对照。** 逐项对比恢复日志与外部编辑冲突、账户代次和独立取消、精确模型模板、流式终态及工具分片、同请求附件预算、两端状态和同源构建检查。未核对 TokenX 代码。

### 2026-12-13 · v3.1.3：非 Codex 文档、WorkBuddy 可靠性、设备码网络与原生 UI 正式版

- **涉及 KB-001、KB-005、KB-006、KB-007、KB-008、KB-009、KB-010、KB-014、KB-015。**
  3.1.3 汇总本日三个候选阶段中已经完成的真实客户端和本地隔离验收。Claude、Antigravity、
  WorkBuddy、Gemini CLI 与 Grok 的 PDF、工具结果、签名、搜索和流式兼容进入正式版本。
  WorkBuddy 标题 effort、严格目录短重试与失败冷却、Windows 受信自定义盘符、GitHub 设备码
  PAC/WPAD/代理容错、双端行内 toggle 错误、全不透明 UI 和 macOS About 项目链接一并纳入。
- **正式版本约束。** `package.json` 使用稳定 `3.1.3`。`cmd/build` 和 tag release workflow
  同时拒绝 alpha、beta、rc、build suffix 或缺少三段的版本。今后构建和发布只使用
  `MAJOR.MINOR.PATCH`，历史候选记录作为验证历史保留。
- **双目标源码与验证。** 共享 Go 核心覆盖两个目标。Cocoa 实现不透明窗口、行内错误、
  About link 与 Mac Grok Build。Win32 保持实色 renderer、对应行内状态、WinHTTP 与注册表
  安装发现。正式源码的全量 race/vet、88 项 oracle、Cocoa lifecycle/visual 和 Windows x64
  交叉编译/vet 已通过。Apple Silicon 与 Windows 本地正式包、tag workflow 和线上资产仍按
  发布流程重新生成。Windows PAC、注册表发现和 Win32 交互的本机验收边界继续单列，
  不以交叉编译代替。
- **Windows 原生发布校正。** 首次 main workflow 暴露 Windows PowerShell progress 污染
  stdout、30 秒 WinRT 首次加载不足，以及安装路径测试对合法 runner 临时路径过严。
  3.1.3 源码现已按上述平台合同校正。共享 bridge 不再与 `pdfinput` 专项测试并发启动多个
  首次 PowerShell host，安装链仍逐项拒绝 root、record、versions、version、launcher 和
  runtime 自身的 reparse point。
- **Windows runner 复核。** 第二次 main workflow 进一步确认 bridge 的内存页图替身必须
  保留 `%PDF` 基础校验，PowerShell 页数读取需忽略可能残留的 CLIXML progress envelope，
  Windows 普通路径也不能用 `EvalSymlinks` 后的字符串拼写做相等判断。上述路径已分别补上
  生产同形校验、独立整数页数解析和 `Lstat` reparse 语义。最终本地双包、tag run 与线上
  三资产在本次修正后重新生成并补记。
- **最终本地正式成品。** 两份构建清单的 193 个输入文件与提交 `5c13354` 一致。
  Apple Silicon `Kobashi-macOS.zip` 为 **4,058,355 bytes**，展开 app 为
  **9,606,714 bytes**，SHA-256
  `e5c4c1b72728d4b93592dc749319b31717d42c586abe129a2fc4a5711b777a34`。Windows x64
  `Kobashi.exe` 为 **9,947,136 bytes**，SHA-256
  `7ea193ede7f898b4408658a13b3ed22e4db47d590fffbd35d069b62a4bcc9b22`。两项 provenance
  为 `released=false`，等待修正后的 main/tag workflow 验证并发布线上资产。
- **正式发布。** `v3.1.3` tag 指向发布源提交 `152aa6c`。GitHub Actions
  [run 49116251160](https://github.com/xjin6/kobashi/actions/runs/49116251160) 在真实 Windows 与
  Apple Silicon runner 完成全量 race/vet、Windows WinRT PDF、Cocoa visual/lifecycle、
  双端自测和原生打包，随后发布 non-draft、non-prerelease、Latest 的
  [Kobashi 3.1.3](https://github.com/xjin6/kobashi/releases/tag/v3.1.3)。线上资产严格为三项。
  `Kobashi-macOS.zip` 为 **4,025,472 bytes**，SHA-256
  `f9d792d4a7f193b206ba14f881a39b0800480627993b93fc715c5ff56b1cb90c`。
  `Kobashi.exe` 为 **9,965,056 bytes**，SHA-256
  `5982eac9846c8e26dc836d7581d2f4b2f1dce7979c36aa5430f3690462552f8b`。
  `SHA256SUMS.txt` 为 **162 bytes**，资产 SHA-256
  `7cfc07b08a9ab50bea49971fef074d932853117a6ab32af7550deddbb4ec95ab`。
  线上资产已下载覆盖本地 `dist`，校验和、Mac 完整签名、arm64/0755、core 自测与 About
  字符串均重新读回通过。
- **TokenX 对齐。** 以 3.1.3 当前能力基线和下列 beta 历史中的触发证据为准。版本自动化
  也应拒绝 prerelease suffix，不能继续从候选号生成安装包或 tag。

### 2026-12-13 · 3.1.3-beta.3 本地候选：macOS About 对齐开发者与项目地址

- **涉及 KB-009、KB-010。** 用户发现 Windows 托盘 About 已显示产品说明、开发者
  `xjin6` 和仓库地址，而 macOS 系统 About 只有简写的开发者与日期。Cocoa credits 现在
  使用多行 `NSMutableAttributedString`，显示 `Native local AI bridge`、
  `Developer: xjin6`、`Project: https://github.com/xjin6/kobashi`、Released 日期和可选的
  `Core <version>`。仓库 URL 带标准 HTTPS link attribute，可从系统 About 面板点击。
- **双目标覆盖。** Windows `aboutText` 已具备同一组信息，本轮源码检查确认后无需修改。
  macOS 保留完整 prerelease `applicationVersion`，并继续把数字 bundle version 留空，避免
  AppKit 重复显示版本。Cocoa 生命周期测试新增完整文本、URL link 和 Core 去重断言。
- **验证、成品与发布状态。** 最终 `go test -race -count=1 ./...`、`go vet ./...`、88 项
  行为 oracle、Windows x64 交叉编译/vet 和完整 `go run ./cmd/build -test-mac` 通过。
  Cocoa 生命周期实际核对完整 credits 文本、精确 URL link、版本去重和条件式 Core。
  两份构建清单的 193 个输入文件与提交 `e89ae47` 一致。Apple Silicon
  `Kobashi-macOS.zip` 为 **4,058,238 bytes**，展开 app 为 **9,606,721 bytes**，SHA-256
  `1e29362bf0c089c71e680a9d695bc88ba092aa20aefe0566b16602544f99acf4`。解包后通过 arm64、
  0755、完整签名、core 自测、About 字符串和 PDF helper 双格式渲染复核。Windows x64
  `Kobashi.exe` 为 **9,947,136 bytes**，SHA-256
  `04b1754e22c9a1fa79bd48cf40d17391b8e2adb9bc51807a0f3e95f6560a599e`，通过 GUI PE、版本、
  manifest 和资源验证。Windows About 源码无需修改，真实 Win32 交互沿用 beta.2 待验范围。
  两个包为本地候选，当前没有发布新的 GitHub Release。
- **TokenX 对齐。** 原生 About 应同时保留完整版本、产品说明、明确开发者、可访问项目地址、
  Released 日期与条件式 Core 差异。仓库地址需要真实可点击链接，不只是不可操作文本。

### 2026-12-13 · 3.1.3-beta.2 本地候选：WorkBuddy 标题与目录可靠性、设备码容错及全不透明 UI

- **涉及 KB-001、KB-008、KB-009、KB-010、KB-015。** 同事在 Windows WorkBuddy
  5.13.1 上报告自动标题 400、旧会话变慢、开关失败无提示、设备码偶发 EOF 和自定义盘符
  无法发现。只读复核还确认正式 WorkBuddy AI 5.12.3 的标题服务会继承当前模型并请求
  `reasoning.effort=none`。本条按已证实的协议和源码边界实施修复。
- **WorkBuddy。** only-reasoning 标题请求映射到最低可用 effort。严格目录刷新对瞬态错误
  短重试且继续 fail-closed，用短暂失败冷却合并同一故障，并在持续失败时返回带尝试次数的
  诊断。Windows 支持经过完整身份、
  版本和 reparse 校验的卸载注册表安装路径。5.13.1 自动发现仍保持关闭，因为现有证据只
  覆盖显式 override 后的热加载和普通对话，尚未完成工具、图片、reasoning、SSE、加密 key、
  锁与恢复合同验收。该版本可继续使用显式单目标 override。
- **登录与 UI。** 设备码直连预算、瞬态重试、Windows PAC/WPAD/WinHTTP 与代理地址解析已
  收敛，错误提示给出 token paste 入口。Cocoa 移除 behind-window material，双端统一为
  不透明背景。所有 provider toggle 失败都停留在对应行，不再成为 connected 页隐藏 notice。
- **源码覆盖。** 共享 Go 网关和配置覆盖 Apple Silicon 与 Windows。Cocoa 和 Win32 分别
  实现相同的不透明窗口及行内失败交互。Windows PAC、注册表自定义安装发现和真实 5.13.1
  客户端合同仍属于 Windows 主机待验项。
- **验证与成品状态。** 最终源码的 `go test -race -count=1 ./...`、`go vet ./...`、88 项保留
  行为 oracle 及完整 `go run ./cmd/build -test-mac` 通过。Cocoa 检查覆盖始终不透明窗口、
  toggle 行内失败、VoiceOver、设备码文案和既有生命周期。Windows x64 完成全包交叉编译
  与 `go vet`。PAC/WPAD、注册表自定义安装、PowerShell launcher、Win32 绘制与无障碍仍待
  Windows 真机运行。两份构建清单的 193 个输入文件哈希一致，并与提交 `20d05d4` 逐项匹配。
  Apple Silicon `Kobashi-macOS.zip` 为 **4,057,754 bytes**，展开 app 为 **9,606,561 bytes**，
  SHA-256 `a5c4fb2cd48db1a99d86b1491027ddc85c9336ed61315b947ec5a648adfa74b0`。
  解包后复核 arm64、0755、完整签名、core 自测、无 `NSVisualEffectView` 链接及 JPEG/PNG
  双页 PDF 渲染。Windows `Kobashi.exe` 为 **9,947,136 bytes**，SHA-256
  `7231c51dfc5de0b42f11a2b9b5eaa28b7b196e05f04b80aaf690047cf45c2b7d`，已验证 x64 GUI PE、
  版本、manifest、资源和新合同标记。两个包仅为本地候选，当前没有发布新的 GitHub Release。
- **TokenX 对齐。** 对照 title auxiliary request、慢轮后的目录刷新、toggle rollback、
  设备码瞬态错误和 PAC、自定义盘符的受信安装链以及双端实色窗口。保留未知 WorkBuddy
  版本 fail-closed，不能用大版本范围替代客户端合同验收。

### 2026-12-13 · 3.1.3-beta.1 本地候选：非 Codex 客户端的 PDF、工具回合与隔离配置

- **涉及 KB-005、KB-006、KB-007、KB-008、KB-010、KB-014、KB-015。** 用户在
  Antigravity 窗口添加 PDF 后得不到文件内容。检查发现，默认 GenAI 已收到文件字节，但
  旧转换器只接受图片 MIME；agy 1.5.30 的显式 OpenAI 模式还可能在客户端一侧丢掉工具
  返回的文件字节。Claude 和 WorkBuddy 向 Chat-only 模型转发时也有附件遗漏。各路径的
  数据形状、失败位置和生效条件见[非 Codex 客户端适配报告](NON_CODEX_COMPATIBILITY.md)。
- **附件处理。** 能传原文档的 Messages/Responses 路径保留其原生文件表示。视觉 Chat
  路径使用 `internal/bridge/chat_pdf.go` 和 `internal/pdfinput` 逐页生成 JPEG/PNG，
  同时保留扫描件和图表。单文件最多 16 MiB，单请求 PDF 原始数据最多 24 MiB、合计
  12 页；渲染后单页最多 4 MiB、合计 16 MiB、长边 1600 像素。模型目录的图片类型、
  数量和大小若更严格，以模型限制为准。遇加密、损坏、超限或只有外部引用的文件会返回错误。
- **工具与会话。** Claude Code 的 Read、独立 Gemini CLI 与 agy 的文件工具使用不同的
  消息结构。桥接保留调用 ID、签名、并行结果顺序和工具续轮身份。Grok/WorkBuddy 的
  Responses 路径将工具返回图片计入视觉请求，函数名映射限于声明、选择和调用。WorkBuddy
  两版继续共享一行开关与原生 Responses，Chat-only Neon 另修附件、签名缓存、流式参数以及
  未完成、拒绝、失败事件。Claude Desktop 保留用户已另作他用的网关 profile。
- **Apple Silicon 实际检查。** `go test -race -count=1 ./...` 与隔离 Cocoa 检查通过。
  官方 Claude Code 2.1.72 在 Messages、Responses、Chat 三路分别执行单读和并行双读。
  真实客户端会先集中返回两个工具结果，再按完成顺序附上原件；逐份核对文档或页图归属，
  六次均在终端拿到正确的页面标记。官方 agy CLI 1.5.30 校验两种协议；Antigravity Desktop 2.40.0 的
  主输入框 PDF 得到助手回复，模拟上游用离线 OCR 与像素识别核对两个页面。独立搜索另见
  窗口中的 `Searched go.dev` 以及最终可点击的来源。独立 Gemini CLI 0.73.0 完成一次
  PDF Read 与带来源的搜索；WorkBuddy AI 5.12.3 内置 CLI 2.181.0 发出字节一致的 PDF，
  候选网关向 Gemini Chat 发出顺序正确的红绿两页，CLI 收到成功回复。
  Grok Build 3.33.38 的真实 private-inference 解析器接受合成配置，第二次打开复用同一托管进程。
  这些客户端检查使用临时目录、模拟上游或本地模型响应，不消耗真实账号推理额度。
- **Windows x64 源码与待验项。** 两端共用上述网关转换与配置逻辑；Windows 使用
  `Windows.Data.Pdf`，macOS 使用 Core Graphics，原生界面沿用既有控件。Windows 原生
  JPEG/PNG、中文路径、页序、颜色及超限拒绝测试已加入，并已在 Mac 上交叉编译为 x64 PE。
  本轮 Windows 实机渲染和各 GUI composer、Claude Desktop 真实输入框、国内 WorkBuddy
  真实桌面及 Grok Build 编辑器对话仍待验收。
- **版本与生效。** 本地候选使用 `package.json` 的 3.1.3-beta.1，公开正式版仍为 3.1.2。
  需用户自行安装候选并重新打开 Kobashi；受管 Antigravity 窗口在启动时读取 wire 配置。
  独立 Gemini CLI 为显式选用同一网关的客户端，面板维持五行。
- **本地成品。** 两份构建清单的 191 个输入文件与检出的源码逐项核对一致。Apple Silicon
  `Kobashi-macOS.zip` 为 4,053,168 字节（展开的 .app 为 9,606,833 字节），SHA-256
  `be6a050cb570aeb6b3d1c2f83674b366d952b5e3a81e82f4ba112d55c814c1eb`。
  解包后复核 arm64、0755 权限、完整包签名及 Go 自测，随包 helper 分别渲染 JPEG 和 PNG，
  两种格式的两页颜色及顺序均正确。Windows x64 `Kobashi.exe` 为 9,904,128 字节，SHA-256
  `4743dc54b961a78829c0d0a0a086eb73dff36eb55333b32cebcc42f7578f905f`，
  已校验 GUI PE、图标、版本资源和 manifest。Mac 和 Windows 目标的 `go vet` 通过，
  88 个历史服务行为样本与保留的 oracle 一致。此次交付为本地包，未发布 GitHub Release。
- **TokenX 对齐。** 对照用户上传、工具回传、并行调用、只有引用或占位信息四种输入，
  用带文字/颜色的页面和纯扫描页检查模型实际获得的内容，并验证引用可回到主会话。
  同时核对各协议的失败状态、搜索权限、Windows 系统解码器、Grok Build 身份和配置所有权。
  TokenX 当前源码未在本轮核查。

### 2026-12-09 · v3.1.2：紧凑五平台 UI、双 WorkBuddy 与 Windows Grok Build 正式发布

- **涉及 KB-007、KB-008、KB-009、KB-010、KB-015。** `v3.1.2` tag 指向
  `e4d1296`；正式 GitHub Actions run
  [48272467646](https://github.com/xjin6/kobashi/actions/runs/48272467646) 在 tag 上完成
  Windows/macOS 双目标 `go test -race ./...`、`go vet ./...`，Windows v2.4.3 oracle 与
  native package/self-test，以及 macOS 完整 Cocoa lifecycle/400×456 reference-native
  视觉检查、Apple Silicon package/signature/self-test。release job 校验 tag/version/release
  notes、三资产白名单和双包 checksum 后发布非 draft、非 prerelease 的
  [Kobashi 3.1.2](https://github.com/xjin6/kobashi/releases/tag/v3.1.2)。
- **正式资产。** `Kobashi-macOS.zip` 为 **3,889,853 bytes**，SHA-256
  `44774ba6795e640b294fbc10fcc6e9ed5da181f62c2f50211123f5a4f553c7fd`；
  `Kobashi.exe` 为 **9,701,888 bytes**，SHA-256
  `4b2a8ccdb2cecd52cb3c3862a63907faafe271f6c4911e555ff4d9c3e5eca803`；
  `SHA256SUMS.txt` 为 **162 bytes**，SHA-256
  `a5f7f16049898d1cb20262d55ed041c3ef787eaf80541f7487e356fb238bc381`。
  Release 下载文件与 manifest 逐项读回一致，本地 `dist` 已用线上三资产直接覆盖且没有
  旧包/`.old` 备份。macOS 仅 Apple Silicon；3.0.0 仍是最后的 Intel 版本。
- **发布能力。** 正式包包含 400×456 紧凑五行面板、31 点底部留白、Windows 3.1.1
  光学色复原与全实色 renderer、macOS restrained material、五家 launcher toggle gate、
  行内启动状态、双 profile WorkBuddy v3 事务，以及当前 Windows Anysphere/Cursor-shell
  Grok Build 的 isolated private-inference adapter。
- **明确边界。** macOS 3.1.2 继续支持原生 `Grok.app`（`com.grokapp.desktop`）的
  `GROK_APP_HOME/GROK_HOME` 合同。2026-12-09 官网当前 `Grok Build.app` 是另一套
  Anysphere/Cursor shell（`com.todesktop.230313mzl4w4u92`、
  `CURSOR_PRIVATE_INFERENCE_CONFIG`）；其 macOS adapter 不在 3.1.2，不能把 Windows
  支持描述为该桌面产品已双端完成。后续兼容应保留原生 `Grok.app` fallback，并新增
  精确签名/bundle/product identity、isolated Electron profile 和 private-inference 启动。
- **TokenX 对齐。** 以正式 tag source map 和上述平台边界为准；不要复制旧 438 高度、
  raw opaque palette、单 WorkBuddy profile，或把 xAI Grok CLI、原生 `Grok.app` 与
  Cursor-shell `Grok Build.app` 当成同一配置合同。

### 2026-12-09 · 3.1.2 候选视觉复原：v3.1.1 光学色与 31 点底部留白

- **涉及 KB-009、KB-010；真实触发。** 用户对比 3.1.1 与新 Windows 候选后发现：
  去除透明效果时把原始半透明 palette 直接强制为 alpha 255，导致主体 shell 过黑、
  platform panel 与 launcher tile/图标遮罩过灰，三层不再像 3.1.1 那样连续；同时
  platform panel 在 y=425 结束、400×438 画布只剩 13 点底边，视觉重量偏下。
- **颜色复原。** Windows 继续保持全实色、无 Mica/AlphaBlend/模拟 blur，但先按 3.1.1
  原叠层完成光学合成再输出不透明像素。深色固定为 shell `#14191f`、panel `#1f242b`、
  launcher tile `#2f343d`、button `#1e232a`、hover `#2a3037`、code `#0e1319`；浅色为
  shell `#fefefe`、panel `#f5fdf7`、tile `#fefffe`、button `#ffffff`、hover `#f1fdf5`、
  code `#f3fdf6`。边框、badge 与 shadow 保留语义 alpha，浅色 danger 继续使用满足
  对比度的 `#b91c1c`。macOS 的 `NativeBackground`、`panelFill`、`tileFill` 源码检查及
  现有截图已与 3.1.1 对齐，因此不做空改色；其 material 行为继续保留。
- **底部平衡。** 两端固定画布同步改为 **400×456**，账户卡、五个 52 点平台行、
  launcher/toggle 与 panel 的 `(32,165,336,260)` 坐标不动；panel 仍结束在 y=425，
  底部 shell 从 13 点增至 **31 点**，与左右 32 点 inset 光学平衡。Cocoa window/root/
  background/decoration、Win32 dashboardHeight/DPI、小屏缩放、WebKit reference/native
  snapshot 与生命周期断言同步使用 456；2× 截图基准改为 800×912。
- **验证与打包状态。** Windows 定向 desktop tests/vet 与 diff check 已通过，包含深浅
  两套 exact RGB/alpha=1 回归和 456 高度/DPI 边界。最终全量 race/vet、Mac Cocoa/视觉
  harness、同源码双端包、`dist` 覆盖结果及摘要在本条后续补记；当前不构成 Release。
- **同源码双端验收与最终候选包。** 候选 runtime commit `d58b15b` 的 GitHub Actions
  workflow_dispatch run [48263666760](https://github.com/xjin6/kobashi/actions/runs/48263666760)
  在 Windows 与 macOS 26 runner 上均通过：两端 `go test -race ./...`、`go vet ./...`，
  Windows v2.4.3 oracle/native package/self-test，以及 macOS 完整 Cocoa lifecycle、400×456
  reference/native 视觉检查、Apple Silicon package/signature/self-test；tag-only Release job
  明确 skipped。两份 provenance 含 **171** 个 source entry，逐项零差异，排序 source map
  SHA-256 为 `2f3533eba463a63190d09ebb9662d476edc70664475ab27dc66bde876cfc2c34`，
  且均为 `sourceUnchangedDuringBuild=true`、对应 `runtimeSelfTest=true`、arch self-test=true。
  最终 `dist/Kobashi-macOS.zip` 为 **3,889,853 bytes**，SHA-256
  `ebd40bfed029ca01165386ceef54d8e6dc9e509e8380df8971e0c604746c0296`，解压 App 为
  **9,187,051 bytes**、darwin/arm64；`dist/Kobashi.exe` 由同 source map 在 Windows
  staged builder 生成，为 **9,669,120 bytes**，SHA-256
  `cdaa7f1de8deb4daaf45a706a3d1db6a971baf0ba337ae7c6330127ff46d2328`；
  `dist/SHA256SUMS.txt` 为 **162 bytes**，SHA-256
  `18a05fe0e98dc3d958383059f70f841fdb5b7f12a27d70db99abc842de7f9420`，两项读回均匹配。
  `dist` 已直接覆盖旧候选且仍严格只有这三个文件，无版本化或 `.old` 备份。该候选没有
  tag、GitHub Release 或安装动作，`released=false`；本条结果记录是 docs-only，不改变
  provenance 覆盖的 runtime source snapshot。
- **TokenX 对齐。** 比较最终合成色而不是把半透明原始 token 直接设为 opaque；紧凑
  五行 panel 的底边应保留约一个 side inset，不恢复 Dither/footer，也不移动行内控件。

### 2026-12-09 · 3.1.2 候选跟进：Windows 实色、统一 launcher gate、双 WorkBuddy 与 Windows Grok Build

- **涉及 KB-007、KB-008、KB-009、KB-010、KB-015；真实触发。** 用户在 Windows
  紧凑候选上明确不要透明/材质效果，发现 Claude toggle 关闭后 launcher 仍能点击；同时
  要求支持国内 WorkBuddy 且不新增第六行/第二图标，并报告 Windows Grok Build 图标像
  Cursor、Kobashi 无法唤起。排查和实现没有停止、重启或替换正在运行的 Kobashi、
  WorkBuddy、WorkBuddy AI、Grok Build 或 Cursor，也没有读写它们的真实账号/会话数据。
- **Windows 全实色替换材质。** 删除未发布候选中的 Mica、DWM system backdrop、
  `DwmExtendFrameIntoClientArea`、AlphaBlend、透明度注册表检测，以及固定径向 backdrop/
  预计算 blur。Windows canvas 与 account/platform panel、button、code、tile 主填充均为
  alpha 255；只保留抗锯齿、语义边框、badge、hover 与状态 shadow。macOS 继续使用
  `NSVisualEffectView` 及 Reduce Transparency/Increase Contrast 实色 fallback，这是用户
  指定的平台表现差异。顺带修复 compact device spinner 已移到 y=362、角度仍围绕旧
  y=472 计算的问题，并为实色 light danger 文本恢复至少 4.5:1 对比。
- **五家 launcher 统一受 toggle 管理。** Cocoa 与 Win32 均要求 GitHub 已连接、该桌面
  launcher 受支持且对应 `*Enabled` 为 true；Claude/Codex 不再是例外。Win32 command
  dispatch 与共享 `/api/*/open` 后端各有 guard，避免 disabled 控件的竞态/直接 POST
  绕过。launcher 关闭后清 hover/failure 状态，键盘与 accessibility 语义保持原生。
- **国内/国际 WorkBuddy 共用一行。** 本机只读确认国内 `WorkBuddy.exe` /
  `WorkBuddy-app.exe` 使用 `~/.workbuddy`，国际 `WorkBuddyAI.exe` /
  `WorkBuddyAI-app.exe` 使用 `~/.workbuddy-ai`；两套 5.12.3 客户端代码均具有相同
  `openai-responses` custom-model contract。一个 toggle 向精确识别为 5.12.3 或已有
  ownership journal 的两个
  `models.json` 写入相同 friendly aliases/native Responses entries，登录、聊天、插件、
  MCP、Remote 与 Electron 数据继续分离。ownership journal 升 v3：全局 route map 加
  per-target path/key/digest，各 target 固定顺序持自己的 proper-lockfile-compatible lock；
  任一后续写入失败精确回滚本轮先写字节，外部编辑逐 target fail closed。单 launcher
  使用国内/国际精确 executable/bundle identity；Windows 两窗都运行时按顶层窗口 z-order
  前置最近窗口，均未运行时保持 WorkBuddy AI 优先，不新增 UI icon。
- **Windows Grok Build 不是下载错包。** 本机安装是 Grok branding 的 Anysphere/Cursor
  SKU：快捷方式指向 `Cursor.exe`，Windows AppUserModel/嵌入图标仍是 Cursor，而签名、
  ProductName 与 `product.json` 明确为 Grok Build。Kobashi 现仅在候选路径、Grok
  VersionInfo、有效 Anysphere Authenticode 组织字段及四个品牌字段全部匹配时启用；普通
  Cursor 失败关闭。Windows 使用独立 HOME/USERPROFILE、user-data/extensions dir 和
  `CURSOR_PRIVATE_INFERENCE_CONFIG`，从当前 catalog 在内存生成 actual-model-only TOML，
  不先落旧式 `config.toml`；gateway key 只通过 `env_key=KOBASHI_GROK_API_KEY` 进入受管
  进程，启动环境也不暴露 `GROK_HOME`。前置必须匹配精确 exe 与 Kobashi
  `--user-data-dir`，并确认 `GetForegroundWindow` 已切到目标；Windows foreground lock
  拒绝时返回失败且不重复启动 managed instance，不会误用个人 Cursor/Grok Build。
- **当前验证。** Windows 原生 desktop tests 与 vet 已通过，覆盖五家 launcher
  enable/command、全画布实色 alpha、High Contrast、spinner、DPI/布局/About；共享 bridge
  tests 与 vet 已通过，覆盖 Grok Build identity/profile/secret 隔离和 WorkBuddy 双目标
  migration、锁、alias、rollback、restore；最终审查再覆盖无 legacy key TOML、前台窗口
  确认/失败不重启、WorkBuddy 精确 5.12.3 gate 与 Windows junction 重定向拒绝。
  Go 1.26.0 + 临时便携 GCC 16.2.0 在 Windows
  实际完成 `go test -race ./... -count=1`，全部七个 package 通过；`go test ./... -count=1`、
  `go vet ./...` 与 `git diff --check` 同样通过。darwin/arm64 的七个 Go test binary 均完成
  compile-only；Windows 主机不能运行 Swift/Cocoa，因此 Mac Cocoa harness、material、
  双 bundle launcher 和成品包仍待 Mac 主机复验。Windows Grok/两套 WorkBuddy 尚未由
  本轮源码启动做真实可见对话验收。
- **本轮 Windows staged 构建。** 构建器在 OneDrive 外 staging，确认
  `sourceUnchangedDuringBuild=true`，生成的 3.1.2 Windows x64 GUI EXE 为 **9,668,608
  bytes**，SHA-256 `2dd3281add49f10a03d627eb4ed81518f134633be15d1d0363f3efe9d2b9db13`；
  Windows/amd64 `runtimeSelfTest=true`、`archSelfTest.amd64=true`。该包构建到临时验证目录，
  没有写入 `dist`、安装或发布，验证后可清理；没有同源码 Mac 包，因此不构成协调发布候选。
- **构建/发布状态。** 本条改变了初版候选构建之后的运行时代码，因此下方初版列出的
  macOS ZIP、Windows EXE、source map 和摘要不代表当前源码，均不得作为同步 3.1.2
  发布。当前 `released=false`，未 tag、未 push Release、未安装。TokenX 对齐时应比较
  平台材质分歧、五家 launcher gate、WorkBuddy v3 多 profile 事务及 Windows Grok Build
  identity/private-inference 隔离，不能复制旧 Mica/AlphaBlend 或把普通 Cursor 当 Grok。

### 2026-12-09 · 3.1.2 本地候选初版：五平台紧凑面板、行内启动状态与克制材质

- **涉及 KB-008、KB-009、KB-010；真实触发。** 用户确认当前五个平台正好适合常驻
  主窗口，但继续沿用每个平台 68 点卡片会使 400×736 面板过长；先在独立桌面 HTML
  沙盒中比较紧凑列表、矩阵、Dock 与摘要方案，明确淘汰矩阵并选择单一紧凑列表。
  正式源码没有引入 HTML/browser runtime；沙盒只用于确认账户卡、明暗主题、流苏和
  行内状态，最终实现仍为 Cocoa 与 Win32/GDI。
- **布局与交互。** 两端逻辑画布统一为 **400×438**。账户卡保持 `(32,60,336,93)`；
  五个平台进入 `(32,165,336,260)` 连续 panel，每行 52 点、弱 divider，无滚动条；
  launcher 为 32×32、toggle 为 44×24 且只有 toggle 区域切换 Bridge，平台名称只显示
  Claude/Codex/Grok/Antigravity/WorkBuddy。平台 panel 在 y=425 结束，底部保留 13 点
  实色/材质 shell；Dither、羽化和其底横线全部删除。主窗删除副标题和版本/开发者/日期 footer；macOS 系统 About 保留
  语义版本并显示 xjin6、构建日期和可选 Core 差异，Windows 托盘新增 About Kobashi
  对话框承接相同元数据。
- **状态归属。** 桌面启动的 `Opening…`、`Open failed`、Antigravity
  `Restart required` 在对应平台行原 Active/Paused 位置显示；失败 launcher 边框同步标红，
  到期后恢复。对应 switch 与 launcher 同步 accessibility value/help；macOS 发布高优先级
  VoiceOver announcement，Windows 发布 name/value change 事件。Connected header 不再显示
  平台启动 notice。普通登录、Token、device、设置和 bridge 启动错误仍使用自己的就地反馈，
  七类页面在 Cocoa/Win32 均使用同一 438 点纵向结构，不绘制任何底部流苏或羽化。
- **材质与限制。** macOS 在内容下方加入公开的 `NSVisualEffectView`，并仅降低 shell/
  panel/tile tint，不降低文字和控件；Reduce Transparency / Increase Contrast 自动实色。
  Windows 11 22H2+ 请求官方 `DWMSBT_MAINWINDOW` Mica、把 DWM frame 延伸到 client，
  并用文档化 `msimg32.AlphaBlend` 只混合背景 surface；parent 文字与 child control crop
  继续完全不透明。Windows 10 和所有不满足条件的系统请求 `DWMSBT_NONE` 并实色回退。
  没有使用有兼容风险的未文档 Acrylic、layered whole-window alpha 或降低前景透明度；
  Windows AlphaBlend/Mica/child HWND 实际融合仍需目标机验收。
- **实机截图跟进。** 用户在 Windows 候选上发现鼠标点击 launcher/toggle 后留下粗蓝
  双焦点环、Disconnect hover 红边过强、Dither 底部残留横线且 client 看不到透明度。
  两端因此彻底移除 Dither 并收至 438；鼠标输入清空 keyboard-focus modality，只有
  Tab/方向键/Space/Enter 显示焦点环；Disconnect 默认/hover danger border 降为约
  20%/55%（High Contrast 保持完整语义边）。Windows 背景改走真实 Mica+AlphaBlend
  live-paint，WM_PRINT 与失败路径仍使用确定性实色。
- **源码覆盖。** Cocoa 位于 `macos/main.swift`；Win32 位于
  `internal/desktop/{windows,appearance_windows,surface_windows,dashboard_visual,layout,
  menu_windows,material_windows,about_windows}.go`；对应 Swift/Go 测试与
  `macos/tests/visual-reference.swift` 同步更新。`package.json` 设为未发布 **3.1.2**，
  公开 v3.1.1 tag/Release 和已安装实例均未修改。
- **已完成验证。** macOS 最终源码通过 Swift typecheck、两轮完整隔离
  `go run ./cmd/build -test-mac`（仅既有 AppKit deprecation warning），覆盖 toggle
  鼠标命中、行内 launcher 状态、七视图边界、材质/无障碍 fallback、About、WorkBuddy
  artwork 与生命周期；20 组 Light/Dark reference 和 20 组 native fixture 均生成通过，
  最终无 Dither 的 connected dark/light MAE 为 3.108/3.944（0～255），8 级内像素为
  95.89%/94.74%；
  两套截图都强制使用确定性实色 accessibility fallback，真实 Cocoa material 与回退由
  lifecycle harness 另验；剩余差异来自原生字体/控件/背景合成，几何与状态经人工复核。
  Windows 定向 race、共享 `go test ./...`、全部 Go 包 Windows amd64 compile-only、
  Windows target vet 与 diff check 已通过；集成后的最终源码另通过
  `go test -race ./... -count=1`、`go vet ./...`、Windows target 全包 vet、Windows
  desktop test binary compile-only、主题资源检查与 Dock 图标 parity。Windows 合成回归
  还断言 starting/idle/token/device/bridge-error/settings 的 Cocoa 对齐坐标、无 Dither、
  行内可访问名称/事件和 ready 前 About 元数据 fallback。没有 Windows
  主机，因此 Win32 UI、Mica/AlphaBlend、child HWND 融合、托盘 About、真实 DPI 与成品
  self-test 尚未实机运行。
  最终 staged 双目标构建和产物摘要见本条后续记录。
- **最终无 Dither 本地候选包。** staged 构建器从相同 **168** 项 source map 顺序生成
  两目标；两份 map 逐项一致，排序 JSON 的 SHA-256 均为
  `ab7c5964926821458b3595b560c625c831716bca608baa6e29f03a990f5e15c9`，且
  `sourceUnchangedDuringBuild=true`。`dist/Kobashi-macOS.zip` 为 **3,885,472 bytes**，
  SHA-256 `0cf9419a377e2cad735587b9ef8b064531ab50e6e4a002df2947823671324c71`；
  外部独立解压的 App 为 **9,126,619 bytes**，Cocoa launcher/core 均为 arm64、0755，
  完整 bundle deep strict 签名与包内 3.1.2 `--self-test` 通过。`dist/Kobashi.exe`
  为 **9,592,320 bytes**，SHA-256
  `7194aff87f3f044b5fec0f18b858796126005c4f6633b601f62740d3bb7a3ca4`；静态确认为
  PE32+ GUI x86-64、Go 1.26.5/amd64，因在 macOS 交叉构建，provenance 如实保留
  `runtimeSelfTest=false` / `archSelfTest.amd64=false`。`dist/SHA256SUMS.txt` 为
  **162 bytes**，SHA-256 `d51e3f941f890b838c83de8840bfc1ed4d1569eb03385bb686d99ada9eed2da5`，
  两项读回均为 OK。本段是在双包完成后追加的构建证据；运行时、资源、构建器和测试
  源码未再改变，只有本 ledger 增加本段。
- **发布状态与 TokenX。** 当前仅为源码/本地候选，`released=false`；没有 tag、Release、
  安装、停止或重启。TokenX 对齐时应比较紧凑几何、launcher/toggle 分离、行内启动状态、
  footer→About 迁移、鼠标/键盘焦点 modality、无障碍实色回退和 Windows client
  AlphaBlend 边界，不能把整窗 alpha 或未执行的目标机 Mica 当作已验收。

### 2026-12-09 · v3.1.1：Codex 长图片会话自动消解与 WorkBuddy 正式整合

- **涉及 KB-003、KB-008、KB-009、KB-010、KB-013、KB-015；真实触发。** 用户在同一
  Codex chat 累积约 50 张以上图片后偶发收到 `413 Payload Too Large`，希望不新建 chat
  也能继续。历史请求的安全元数据表明：累计 62 张、约 30,261,715 bytes 与 66 张、约
  32,536,877 bytes 仍成功，70 张、约 34,745,016 bytes 才由 Copilot 上游返回 413；本地
  ingress 上限本来是 256 MiB。因此问题是完整出站 JSON 跨过上游约 32 MiB 边界，不是
  Kobashi 本地固定“50 张”限制；本地 256 MiB 上限保持不变。
- **临时出站消解。** `/v1/responses` 在发往 Copilot 前以完整 JSON **28 MiB** 和最多
  **64 个图片槽位**作为双重安全界限。扫描范围严格限定为 Responses `input` 内按时间顺序
  出现的 message/EasyInputMessage `content[].input_image`、function/custom tool output
  `output[].input_image` 及非空 image-generation result；从最旧图片开始消解，普通图片
  原位换成合法 `input_text` 说明，生成图片 result 清空，最新图片优先保留。不会递归扫描
  tools、JSON Schema、arguments、reasoning 或未知对象，避免把声明中的同名字符串误当图片。
- **连续性与保真。** 消解只修改当前一次内存中的 Copilot 请求，不写回 Codex rollout、
  session 或聊天历史，所以后续 turn 仍属于原 chat。文字、instructions、工具定义及 call/result
  ID、reasoning/encrypted content、未知扩展和 `json.Number` 精度保留；无需消解时继续使用
  原始请求 bytes。兼容重试复用已经消解的 body，不会恢复旧图片。若全部可消解图片处理后
  仍超过 28 MiB，则本地返回 HTTP 413 与标准 Responses `request_too_large` 对象。日志只含
  before/after 图片数与字节数，不记录 prompt、图片 URL/base64、工具输出、密文或凭据。
- **实现与已完成验证。** 入口为 `internal/bridge/codex_images.go`、`proxy.go` 与
  `codex_images_test.go`。合成回归覆盖普通消息、function/custom tool output、生成图片、
  64 张数量保险、约 35 MiB/70 图实证形状、最新图片保留、schema/arguments 不误删、精确
  数字与 reasoning 保真、无变化逐字节透传、不可压缩标准 413、隐私日志，以及 65→66 图
  两个连续 SSE turn 仍完成。已实际通过 Codex 图片定向普通/race、全部 Codex 定向 race、
  `internal/bridge` 全包测试、该包 vet 与 diff check。
- **双目标、构建与发布边界。** 修复位于 macOS Apple Silicon 与 Windows x64 共用 Go
  proxy，无平台 UI 或配置分支；两目标源码行为一致。3.1.1 同时把此前本日 KB-015 记录的
  WorkBuddy additive Responses bridge、Neon façade、严格 usage 修复、友好 picker alias、
  MAI identity 及第五模块 UI 纳入正式版本范围。最终候选源码实际通过
  `go test -race ./... -count=1`、`go vet ./...`、完整隔离 `go run ./cmd/build -test-mac`
  （仅既有 AppKit deprecation warning），以及 Windows amd64 全包 compile-only 与 target
  vet；Windows 检查为 macOS 主机交叉验证，不是 Windows 原生 UI/运行实测。
- **同快照本地 3.1.1 候选。** staged 构建器从相同 **165** 项 source map 生成两目标，
  规范 source-map 摘要均为
  `9a06fc59d01f130d586bc6872b8ac5c03ea8acfb63bf1efc96b8175d6a5174a8`，且两份 provenance
  均为 `sourceUnchangedDuringBuild=true`、`released=false`。Apple Silicon ZIP 为
  **3,878,101 bytes**，SHA-256
  `1dc56e3b54c0911d262ade1879aa607aa798772d94671d5ef6452ef43c2f83f6`；解包 app
  **9,092,667 bytes**，包内 arm64 runtime self-test 已执行。Windows x64 EXE 为
  **9,598,464 bytes**，SHA-256
  `c797c9ef0ab13821ec8aba2af67f10c924454d4b941e41e22aff13770b2a69d1`；因在 darwin/arm64
  交叉构建，provenance 如实为 `runtimeSelfTest=false`。这些是本地候选，不冒充 CI 正式
  发布资产；先前 3.1.0 候选已作废，正式 CI 与发布结果见下文。
- **首轮 main CI 反馈。** GitHub Actions run `48131017824` 的 macOS 26 完整 race/vet、
  Cocoa 与打包全部通过；Windows runner 首轮在共享 race 阶段暴露
  `TestWorkBuddyMacLauncherUsesVerifiedInternationalBundleIdentity` 使用宿主 `filepath`
  分隔符构造合成 Darwin 路径，因而把 `/Applications/...` 变成 Windows 路径并误报
  `desktop_not_found`。生产 macOS 行为未失败，但该跨宿主测试差距已修为显式 POSIX
  `path` 拼接；WorkBuddy launcher 定向 race、Windows amd64 compile/vet 与全量
  race/vet 随后均重新通过，并据此重建上述同快照候选。最终 main/tag CI 状态见发布结果。
- **正式发布。** 修复提交 `f4e328f97ccd45316ea706271cbc39b2d2cffef6` 的 main workflow
  `48132411556` 在 Windows 与 macOS runner 全部通过；annotated `v3.1.1` 精确 peel 到该
  提交，tag workflow `48133350009` 再次独立完成两目标 race/vet、Cocoa、原生打包和三资产
  白名单后，于 **2026-12-09** 发布为 non-draft、non-prerelease、latest Release。公开
  `Kobashi-macOS.zip` 为 **3,846,930 bytes**，SHA-256
  `743888e047d056bb6ab665a93be2db15faddbb58eb184094fe0a92015dd2bd98`；公开
  `Kobashi.exe` 为 **9,615,872 bytes**，SHA-256
  `257713bc22b2b25b584e719ae1f52610eb745c0d6f5e21437510e2ca9ae0da93`。第三项资产仅为
  `SHA256SUMS.txt`；三项以外无发布附件。重新下载的两份公开安装包均通过该公开 manifest，
  README 两个平台链接均返回 HTTP 200。CI 构建摘要与本地候选不同是独立 runner 构建的
  正常结果；正式发布摘要以上述公开资产为准。整个流程没有停止、重启或替换用户正在运行
  的 Kobashi、Codex 或 WorkBuddy。
- **TokenX 对齐。** 应以完整出站 JSON 字节而非图片张数猜测上游边界，按最旧优先只消解
  当前临时请求，并验证工具结果图片、reasoning 与同一 chat 的下一轮；同时对照 KB-015 的
  WorkBuddy 同 profile 所有权、Responses 保真与双目标 UI，不能只提高本地读取上限。

### 2026-12-09 · WorkBuddy picker 清洁标签与 route journal v2

- **涉及 KB-015；真实触发。** 用户确认所有 Kobashi custom model 在 WorkBuddy picker
  显示成 `GPT-5.6 Sol · Kobashi:gpt-5.6-sol`，希望移除冒号后的 raw ID。只读核对
  WorkBuddy AI 5.12.3 renderer 的 `getModelDisplayName` 后确认：`· Kobashi` 是 Kobashi
  写入的 name 后缀；冒号和 raw ID 是客户端对 custom model 强制使用的 `name:id` 格式。
  当 name 为空或与去掉 `custom-local:` 后的 id 完全相同，才只显示一次 id。当前正式
  schema/官方文档均无 `displayName`、`hideModelId`、label override 或独立 upstream-model
  字段；只删除 Kobashi 后缀仍会得到 `GPT-5.6 Sol:gpt-5.6-sol`，不能解决问题。
- **client/upstream ID 分层。** owned entry 现以稳定友好字符串同时作为 client `id` 和
  `name`，例如 `GPT-5.6 Sol · Kobashi`；`relatedModels` 同样指 client ID。真实 Copilot
  ID 保存在 `KOBASHI_WORKBUDDY_MODEL` 和 private ownership journal v2 的
  `routes:{clientID:upstreamID}`。18926 只在发上游前换回 raw ID；原生 Responses 与 Neon
  Chat façade 的 JSON/SSE `response.model` 都恢复为本次请求 client ID。reasoning envelope、
  thought-signature history、vendor/effort/limits/icon 与日志路由仍绑定 upstream ID。
- **稳定性、迁移与冲突。** 首次 alias 来自清理控制符/冒号并截断后的友好模型名；重名用
  upstream SHA-256 短摘要确定性消歧，用户已占用同名 ID 时也不覆盖。journal v2 在 Copilot
  将来只改显示名时继续复用原 alias。v1 raw-ID 行在同一个 `.models.json.workbuddy.lock`
  临界区内迁移，继承 `$wbEncrypted` key，非空 allow-list 精确移除旧 managed ID并追加 alias，
  缺失/空 allow-list、用户模型、顺序、未知字段和外部编辑冲突语义保持不变；models/journal
  继续作为一个逻辑事务回滚。resolver 同时接受 friendly、`custom-local:friendly`、旧 raw 与
  `custom-local:raw`，未知值在 inference 前拒绝。
- **官方客户端隔离验收。** WorkBuddy AI 5.12.3 / embedded CLI 2.181.0 在临时 HOME/config、
  synthetic key 与本地 mock 下实际接受带空格/Unicode 中点的
  `custom-local:GPT-5.6 Sol · Kobashi`；formatter 结果 colonCount=0。请求发出的 model 是
  friendly alias，mock 映射为 `gpt-5.6-sol`，response.model 恢复 friendly；官方 harness
  最终 `PICKER_ALIAS_OK`、`subtype:success`、`is_error:false`。测试未访问真实账号或配置。
- **旧会话限制（实测）。** 同一官方 `stream-json` CLI 进程先用旧 raw ID 成功一轮，再热改
  catalog 为 friendly alias；旧会话第二轮在客户端侧直接报 4100
  `Custom model custom-local:gpt-5.6-sol has no endpoint url configured`，请求未到 18926。
  给新 entry 增加 raw/custom-local aliases 也无效。因此升级后已打开的旧 WorkBuddy 任务
  必须重新选择新的 friendly model 或新建任务；gateway raw fallback 只保护确实到达网关的
  遗留请求。保留可隐藏的 legacy row 在 5.12.3 没有正式契约，而保留可见 raw row 又会重新
  污染 picker，本次明确选择干净 picker + 一次重新选择。
- **源码/平台与验证。** 改动位于共享 Go catalog/config/gateway/chat，无 Cocoa/Win32 控件
  差异；Apple Silicon 与 Windows 使用同一 alias 路由。回归覆盖 id==name、relatedModels、
  重名/用户冲突、v1→v2 加密 key/allow-list 原子迁移、显示名变化、restore、legacy raw、
  `/v1/models`、native Responses JSON/SSE、Neon JSON/SSE 及 response.model 双向映射。
  WorkBuddy 定向 race、全量 race/vet、Windows compile-only/vet 与最终包状态见本条后续记录。
- **最终替换候选包。** staged 构建器以同一份 **163** 项 source map 顺序重建两目标；两份
  规范 source 摘要均为
  `a514ca0790cdd0b0a33192f25637ab94bf143cfc33c14584714b86d236461b1a`，且
  `sourceUnchangedDuringBuild=true`。`dist/Kobashi-macOS.zip` 为 **3,871,845 bytes**，
  SHA-256 `85b5a4498979643718d686186ef3e88c37c4a18cf44caf873cc2f0194246753a`；解压 App
  **9,092,571 bytes**，arm64/0755、完整 bundle strict 签名与包内 3.1.0 `--self-test`
  均通过。`dist/Kobashi.exe` 为 **9,584,640 bytes**，SHA-256
  `30365d753d0c0092a81e2c16cff11fa11284c9d0546bbe9bff9f9d3117c11445`；已静态确认
  PE32+ GUI x86-64/Go 1.26.5，因 macOS 交叉构建未执行 Windows 成品，provenance 仍为
  `runtimeSelfTest=false` / `archSelfTest.amd64=false`。`dist/SHA256SUMS.txt` 为
  **162 bytes**，SHA-256 `34f5196f22b8ee90dfcabae0a9c1989c53435eb074a5a979deb49fdc0bf4b4ec`，
  两项读回均为 OK。本包替换本条之前的本地候选；`released=false`，未创建 tag/Release、
  未自动安装或重启。构建后只追加本段 ledger 摘要，runtime/assets/build/test 源码未变化。
- **TokenX 对齐。** 先确认目标客户端是否也强制 `name:id`；若无正式 display override，必须
  把 client alias 与 upstream ID 分层，并同步配置所有权、allow-list、response.model 与旧会话
  迁移边界，不能只在 UI 字符串上截掉冒号后缀。

### 2026-12-09 · WorkBuddy 真实验收修复：final usage、Neon、MAI 与双图标

- **涉及 KB-008、KB-009、KB-010、KB-013、KB-015；真实触发。** 用户安装首个本地
  WorkBuddy 候选后确认同 profile 能正常选择 Kobashi 模型、取得回答并继续多轮，但每轮
  正文显示完成后又出现 `Service error` / `10000`；picker 中 MAI 使用 generic cube，账号
  已有的 Gemini 4 Neon 没有出现；同时要求主面板绿色 WorkBuddy 图标近乎铺满，并以
  LobeHub 白色 silhouette 作为菜单图。后续实测又暴露 Neon 对合法 EasyInputMessage
  简写返回 400，以及满铺图覆盖细边框的问题。各项分别按真实日志、客户端 adapter、模型目录
  与资源 dispatch 修复，没有停止/重启用户正在使用的 Kobashi/WorkBuddy。
- **10000 根因与修复。** 只读解析真实 WorkBuddy 持久化事件，连续三轮都先收到并渲染
  `agent_message_chunk`，约 0.2～0.5 秒后才转 `_codebuddy.ai/error`；Zod 诊断精确指向
  `response.usage.inputTokensDetails.cache_write_tokens_details` 及
  `requestUsageEntries[0]...cache_write_tokens_details`：客户端期望 number，Copilot 返回 object。
  因此文本/历史仍在、下一轮可继续，并非网络或推理失败。WorkBuddy 出口现递归删除**仅非数字**
  的这个非标准扩展，保留 input/output/total/cached token；数字形态原样保留。同时为缺失的
  `output_text.annotations` 补 `[]`，避免严格 completion snapshot 在正文后失败。流式和非流式
  共用同一规范化，正文、reasoning、工具、图片与标准 usage 不改。
- **Neon Responses façade。** 当前账号真实目录确认 `gemini-4-neon` 仍可用，输入 983,040、
  输出 65,536、vision/tool/streaming 支持且有 low/medium/high/xhigh，但只声明
  `/chat/completions`，所以首版 Responses-only filter 有意将它排除。更新后 WorkBuddy entry
  仍声明 `api:"openai-responses"`；Kobashi 内部才把 Responses 转 Copilot Chat，再把 Chat
  流/非流结果还原为完整 Responses 生命周期。转换保留 instructions、文本/用户图片、工具结果
  图片顺序、function call/output、tool choice、effort、reasoning text/opaque、usage 和
  `extra_content.google.thought_signature`。签名同时放进 WorkBuddy 会回放的
  `reasoning.encrypted_content` envelope，并有账号 generation/bridge epoch 隔离、512-call/
  16 MiB 上限的内存 history fallback；call ID 冲突失败关闭，截断流不伪造 completed。
  仅已验证的 Google `gemini-*` 可走此 façade；同型号若已有 Responses 仍优先原生路径。
- **Neon EasyInputMessage 简写。** 新候选真实 Desktop 立即返回
  `400 Unsupported WorkBuddy Responses input type ""`。WorkBuddy 5.12.3 自带
  Responses adapter 与 openai-node 定义均证明 system/developer/user/assistant message
  可以省略顶层 `type`，但 `content` 必填；原生 Responses upstream 直接接受，首版 Chat
  façade 却错误拒绝。现在只在 role 属于四个合法值、content 存在且为 string/array 时将
  无 type item 规范为 message，developer 映射 system；缺 content/role、未知 role、无 type
  的 function/output/reasoning 仍 fail-closed。真实失败形状、四角色与负向合成用例及完整
  `/chat/completions`→Responses 网关集成均纳入回归。
- **模型身份与资源。** entry 不再统一写 `vendor:"Kobashi"`，而保留/规范化为 OpenAI、xAI、
  Google、Microsoft；Kobashi 身份仍由显示名后缀和 semantic owner 表达。`mai-*` 另写固定
  `@lobehub/icons-static-png@2.13.0/dark/microsoft-color.png` URL，避免当前 WorkBuddy 5.12.3
  不能仅按 MAI ID 识别厂商。用户给的 `dark/workbuddy.png` 固定到同一版本作为独立菜单
  template（SHA-256 `f13dba04a7e75d4a891787f510ea562db030727c39bcdd6d1d2c035e6626b3e0`）；
  主面板改用同包满画布的 `workbuddy-color.png`（SHA-256
  `457e38549501909975f71430cfba26953e3eed1b4a0e8e44075b6262ccb61ce8`）并在 32×32 tile
  的一像素细边框内绘制 `(1,1,30,30)`，不再用带 padding 的 ICNS 转换图叠加 20×20 缩放，
  也不会覆盖 border。WorkBuddy 继续与其他 launcher 共用 0.2 秒 hover、边框插值和
  `#58a6ff` / 0.16 蓝色 glow。Microsoft 固定图摘要为
  `24e4d6941f867805df0c756d2aac13ac43b4a338bb234a30eeba607c70a52b8a`；LobeHub MIT
  与商标边界同步写入源码/内嵌 notices。
- **隔离官方客户端验收。** 使用 WorkBuddy AI 5.12.3 / embedded CLI 2.181.0、临时 HOME/
  config/workspace、synthetic key 和随机 loopback mock：严格 Responses terminal 得到
  `RESPONSES_ACCEPTANCE_OK`、`subtype:success`、`is_error:false`，有标准 usage 且无 10000；
  Neon façade mock 让官方 harness 实际调用一次内置 `Read` 读取临时 fixture，第二轮明确
  回传 reasoning carrier、encrypted reasoning、function call/output，最终
  `NEON_ACCEPTANCE_OK`、工具结果非错误。隔离目录同时实际列出 Responses、Neon、MAI 三个
  custom model；headless 不渲染 icon，MAI 图标仍需新 Desktop 包截图验收。测试没有调用
  真实模型/额度或改真实配置；准备阶段一次漏设临时 HOME 的 `--help` 只读列出现有模型后
  退出，真实 `models.json` 的 mtime/SHA 均未变化。
- **源码验证。** 新增回归覆盖真实 usage shape、数字例外、annotations、Neon catalog/
  Responses 优先、request/response 转换、工具/图片、Gemini schema、完整 SSE、reasoning/
  signature envelope、history 容量/歧义/epoch 与截断；WorkBuddy 定向 race 通过。最终
  Cocoa toggle/state/startup/lifecycle 全部通过，明确断言 `(1,1,30,30)`、hover 像素变化、
  shadow opacity ≥0.15；新增 WorkBuddy 专项 hover 后共 **20** 组 reference/native 明暗图
  成功，connected dark/light MAE 为 0.519/0.676，WorkBuddy-hover 为 0.516/0.679（0～255）。
  Windows 同步使用边框内近满铺彩色 launcher、共享 hover/glow 与独立 menu mask；目标机
  运行边界仍以本条后续构建记录为准。
- **替换本地候选包。** staged 构建器以同一份 **163** 项 source map 顺序重建两目标，
  两份规范 source 摘要均为
  `3118fa6cbcf198f0e5e5e6f3f76289f0830f14ef4b4f99b866193b802bfa35d8`，且
  `sourceUnchangedDuringBuild=true`。新 `dist/Kobashi-macOS.zip` 为 **3,866,137 bytes**，
  SHA-256 `8aa795914dabd1aae228d55ed7a03efac44c7b70c78cf4ca96b21924bd997e29`；外部解压
  App 为 **9,076,027 bytes**，launcher/core 均 arm64、0755，完整 bundle strict 签名有效，
  包内 3.1.0 core `--self-test` 通过并同时报告 WorkBuddy color/menu assets。两张随包 PNG
  与固定 LobeHub 摘要逐字节一致。新 `dist/Kobashi.exe` 为 **9,570,816 bytes**，SHA-256
  `995ba2d9d2fcc0627fb4a733d603ff419499de13668d93fedbb1b65f393e2cfc`，已静态确认
  PE32+ GUI x86-64、Go 1.26.5/amd64 和构建器资源；在 macOS 交叉构建，未执行 Windows
  成品，provenance 的 `runtimeSelfTest=false` / `archSelfTest.amd64=false` 保持如实。
  `dist/SHA256SUMS.txt` 为 **162 bytes**，SHA-256
  `ac8bd21ea54d5049a8a4c6cad86f2280d362a7d70b1831ab7b2269283a979d54`，两项读回均为 OK。
  两份记录均 `released=false`；没有 tag/Release、自动安装或进程重启。构建后只追加本段
  ledger 摘要，runtime/assets/build/test 源码未变化；公开发布仍需最终提交/tag 对齐。
- **TokenX 对齐。** 不要把“正文已经显示”当 terminal 成功；同时验证 completion usage。
  对 Chat-only Gemini 应保持客户端 Responses 并恢复 opaque/signature，不能直接暴露会丢签名
  的 Chat custom model。模型品牌字段、picker icon、launcher color art 与 menu template
  应分别处理，且 CDN 资源必须固定版本/摘要，不能用 `@latest`。

### 2026-12-09 · WorkBuddy AI 原生 Responses 模块与同 profile Remote 共存

- **涉及 KB-008、KB-009、KB-010、KB-013、KB-015；触发与结论。** 用户要求参考
  CC Switch，把 GitHub Copilot 接到日常使用的 WorkBuddy，同时完整保留 WorkBuddy
  harness/tool use，并让 gateway 模型与个人账号 Remote 共存。只读核对 CC Switch
  `4dc4bdc636a186b5ff8287674cea2f28a78162ae` 后确认，其成熟部分是腾讯 WorkBuddy
  `models.json` 的 additive ownership，并不提供 Copilot gateway，也明确不支持本机
  `com.workbuddy.workbuddy-ai` / `~/.workbuddy-ai` 国际版。Kobashi 移植 MIT 的外科配置
  算法，另行实现 WorkBuddy AI Responses、鉴权、生命周期、国际版 launcher 与双目标 UI；
  来源和 WorkBuddy 官方图标 provenance 已加入源码及内嵌许可证。
- **协议与 harness 保真。** 对本机 WorkBuddy AI 5.12.3、embedded CLI 2.181.0 做隔离
  HOME/配置、synthetic key、本地 mock 验证：`api: "openai-responses"` 会请求完整
  `/v1/responses`，原生携带 `instructions`、input、tools、tool choice、图片、函数 ID/
  结果、`include:["reasoning.encrypted_content"]`、effort/summary 和 stream。官方 harness
  完成了一次 mock tool-call/result/final 循环；Chat 路径虽然也能执行工具，但实测会丢
  部分 reasoning/signature metadata，因此当前只发布 Responses-compatible 型号，不以
  Chat fallback 冒充百分百保真。网关 raw pass-through 之外只有工具名安全 alias、根
  schema 和结构化兼容错误触发的窄修复；认证最多刷新一次，权限目录刷新失败不使用旧目录。
- **同 profile 共存与所有权。** `models.json` 只增加带语义 owner 的本地 gateway 模型，
  自指 `relatedModels` 保证辅助 agent 也留在同一 Copilot endpoint；缺失/空 allow-list
  不创建，已有非空 allow-list 只增删受管 ID。实现兼容 WorkBuddy proper-lockfile 参数与
  array/object 两种顶层形状，保留用户模型、顺序、未知字段和大整数。WorkBuddy 将 apiKey
  改成 `$wbEncrypted` envelope 时继续承认所有权；私有 journal 对其余 applied shape
  取指纹，外部改名、能力编辑、URL 变化或条目删除都失败关闭并保留原文件/证据。注入和
  journal 作为一个逻辑提交回滚。没有读取或改写 auth、keyblob、settings、数据库、会话、
  workspace、MCP/plugins、skills 或 Remote 状态；真实 GitHub token 也不写给客户端。
- **Apple Silicon 源码与实际检查。** Cocoa/Go 同步增加 WorkBuddy 第五卡、官方 launcher
  artwork、状态菜单项和 400×736 布局；macOS 国际版用精确 bundle
  `com.workbuddy.workbuddy-ai` 打开/前置，不停止实例。官方 5.12.3 ICNS（SHA-256
  `222fd607a9dadd54252724c44123acca508a5da9d419b7d6cc19dc539c0fe134`）机械转换为
  1024×1024 透明 PNG（`1ed2dbd10b96120191a8a18b4be0e44b518eef398940cec0e7fe8ad56844c06a`），
  未重绘品牌图。UI 集成期间连续两轮、配置硬化后的
  最终源码快照再一轮完整 `go run ./cmd/build -test-mac` 均通过，覆盖 toggle/state/startup/lifecycle、Bridge 关闭
  launcher 禁用、usage 布局和 WorkBuddy artwork；仅有既有 AppKit deprecation warning。
  18 组 fixed-state reference/native 明暗视觉均成功生成并人工对照，未宣称跨渲染器逐像素相同。
- **Windows x64 源码与检查边界。** Win32 同步增加第五卡、launcher artwork、托盘第五项、
  400×736 小屏缩放与 `WorkBuddyAI.exe` 精确候选；脚本只前置窗口或启动，不包含
  `Stop-Process`/`taskkill`。Windows 全包测试二进制完成 amd64 compile-only，Windows
  target vet 通过；本轮没有 Windows 主机，未执行原生窗口/托盘、真实 WorkBuddy、Remote、
  DPI 或成品 self-test，不能将交叉编译称为 Windows 实测。
- **共享自动化。** `go test -race ./... -count=1`、`go vet ./...` 与 WorkBuddy 定向 race
  通过。新增回归覆盖目录筛选/limits/effort、配置锁/0600/加密 key/冲突、toggle rollback、
  本地 key 与 GitHub token 边界、Responses 原字节、图片/encrypted reasoning、工具名与
  SSE ID、auth retry、strict permission refresh、epoch cancellation 及 macOS/Windows
  launcher 身份。所有自动化使用临时 home、随机端口、假账号和 mock upstream。
- **本地候选构建。** 应用户后续要求，保持 `package.json` **3.1.0**，用 staged 构建器
  顺序生成 Apple Silicon `dist/Kobashi-macOS.zip` 与 Windows x64 `dist/Kobashi.exe`。
  两份 provenance 的 **160** 项 source map 完全一致，规范摘要均为
  `0aa8a4fab39465537bdcc701e206643431abdaaf1bff93702b9f8b507acc9ee2`，且各自
  `sourceUnchangedDuringBuild=true`。Mac ZIP 为 **4,704,252 bytes**，SHA-256
  `d0ce4eb65aefaca45c9d3f38bdd44d72a825393467cdf0c4226f78e48930896e`；独立解压后的
  App 为 **9,853,623 bytes**，launcher/core 均为 arm64、0755，完整 bundle strict
  签名有效，包内 core `--self-test` 返回 3.1.0/native/arm64 且 WorkBuddy asset=true，
  随包 `workbuddy.png` 与源码摘要一致。Windows EXE 为 **9,886,720 bytes**，SHA-256
  `a6f88076975cbe2e08527093b8816ea2a1dcc013cf8c157f41641a78b45b8bd2`，已静态确认
  PE32+ GUI x86-64、Go 1.26.5/amd64 及构建器资源检查；本轮在 macOS 交叉构建，
  `runtimeSelfTest=false`、`archSelfTest.amd64=false`，未在 Windows 执行成品。
  `dist/SHA256SUMS.txt` 为 **162 bytes**，SHA-256
  `70aa185fca0dd91a575f2d082a8d2e075bdf55fc3f8f8940351760983cf1d305`，两项读回均为 OK。
  构建后只追加本段 ledger 产物记录；runtime、assets、build 与测试源码未变化。若以后
  发布，仍需按最终记录提交/tag 做 source-alignment，不能把本地同版本候选冒充公开 v3.1.0。
- **发布与真实账号状态。** 两项 provenance 均为 `released=false`；没有创建 tag/Release，
  也没有安装、停止、重启或替换用户正在运行的 Kobashi/WorkBuddy。用户真实 WorkBuddy
  当前停在登录过程；本轮没有把其
  `~/.workbuddy-ai/models.json` 改成 gateway，也未发送真实 Copilot 回合。因此真实模型
  picker 热加载、个人 Remote、dynamic MCP、图片和 composer 助手正文仍是候选安装后的
  明确验收项；企业 policy 隐藏 custom model 时也必须由 WorkBuddy 管理员放行，Kobashi
  不绕过。
- **TokenX 对齐。** 比较 Responses 原生 contract、harness 与 inference 的职责分离、
  additive same-profile 模型、local key、锁/journal/encrypted-key 例外、外部编辑冲突、
  Remote 账号边界、第五模块双目标 UI 和目标机验收；不要只复制 CC Switch 的模型文件写入。

### 2026-12-08 · v3.1.0 macOS 安装包资源替换：修复 Antigravity 启动图标

- **涉及 KB-009、KB-010、KB-014；触发。** 用户在已安装的 v3.1.0 macOS 原生面板
  发现 Antigravity 的 32×32 启动格显示了截断字符，而非随包提供的彩色 logo。
- **根因与更新后行为。** Cocoa `NativeButton.draw` 的 launcher artwork 分支只列出
  Claude、Codex、Grok，遗漏 `antigravityLaunch`；该按钮因此落入通用文字按钮分支，
  把 “Open Antigravity” 挤入图标格。修复后统一按 launcher key 解析 provider artwork，
  Antigravity 使用现有 `assets/antigravity.png`，hover、失败边框、独立启动动作和开关
  语义不变。Windows 已有明确 `idOpenAntigravity` artwork 分支，属于平台特有缺陷，
  经检查不需要空改。
- **实现与验证：** 修复提交 `9e32af8` 修改 `macos/main.swift`，并以 Cocoa 离屏绘制
  回归确认 `antigravityLaunch` 调用 bundled artwork，清空按钮 title 前后 PNG 字节
  完全一致，证明通用文字路径没有参与。`go run ./cmd/build -test-mac`、
  `go test -race ./... -count=1`、`go vet ./...`、Windows 全项目交叉编译及 Windows
  desktop vet 通过；18 组隔离视觉对照生成/比较成功，连接页 light/dark MAE 分别为
  0.663/0.514（0～255）。Windows 源码检查确认其既有 `idOpenAntigravity` 明确调用
  `p.artwork("antigravity", ...)`，因此无需形式性改动，也未重建 Windows 包。
- **版本与发布约束：** 应用户要求保持版本号和 Release tag 为 `v3.1.0`，只替换
  `Kobashi-macOS.zip`，并同步替换包含新 Mac 摘要及原 Windows 摘要的
  `SHA256SUMS.txt`；`Kobashi.exe` 未替换。新 Mac 包从 post-tag 修复提交 `9e32af8`
  staged 构建，重新解压后复验 arm64 launcher/core、mode 755、完整 bundle 签名、
  `--self-test`、版本/构建日及随包 Antigravity PNG 摘要。新包为 3,695,573 bytes，
  SHA-256 `25e9f6372d0ea32af86d15f38213650f91ffdda76513525f2213749faef7a531`；
  GitHub asset ID 为 `846502760`。新 `SHA256SUMS.txt` 为 162 bytes，SHA-256
  `26132489db89c3c7bf8f439e70cde6f683b139978a03e98013dbc398d8cdede7`，asset ID
  `846502765`；远端重新下载后两项逐字节匹配并通过校验。
- **未变范围与发布状态：** Windows asset ID `845370510`、大小 9,318,912 bytes、
  SHA-256 `0594643ba8626f262e4cc5320f4c49e08ad20be6952ba701a7f86541679e7e61`
  均保持不变。Release ID `472238423`、正式/latest 状态、标题和发布时间不变，
  安装包在 source-alignment 步骤中不再重建。用户随后要求消除 tag 与刷新后 Mac 包
  的源码差异，因此 annotated tag `v3.1.0` 从原 tag object `43f7a8c`（peel 到
  `308bba1`）重新标注并强制更新到本条最终 release-record commit；该 commit 与构建
  Mac 包的 `9e32af8` 之间只有本 ledger 和发布说明，`cmd/internal/macos/assets/package`
  运行时 source snapshot 完全相同。Release 正文同步加入 macOS asset refresh 说明，
  未创建新版本。用户正在运行的 Kobashi 未被停止、重启或替换；安装新包仍由用户
  手动 Quit、替换和重开。
- **TokenX 对齐：** 检查新增 provider 时所有平台的 launcher artwork dispatch 是否
  由同一 provider 列表覆盖；不能只创建资源或按钮而遗漏 renderer 的具体分支。

### 2026-12-07 · v3.1.0：Antigravity 正式版与双目标发布

- **涉及 KB-009、KB-010、KB-013、KB-014。** 3.1 系列结束 beta 命名并正式定为
  3.1.0，核心新增能力是 Antigravity / Gemini 4 Neon 原生桥接、独立托管 profile、
  完整 18-tool contract、GenAI 默认协议及带来源的 Web Search。历史 beta.1～beta.5
  记录保留为问题定位和验证过程，不再作为可下载产品名称。
- **支持目标调整。** 正式支持目标从 Apple Silicon、Intel、Windows 三个收口为
  Apple Silicon macOS 与 Windows x64 两个。2021 年以后发布的新 Mac 均为 Apple
  Silicon；3.0.0 保留为最后一个 Intel-compatible release。当前构建器拒绝
  `darwin/amd64`，macOS 只生成 `Kobashi-macOS.zip`，Windows 生成
  `Kobashi.exe`。
- **菜单图标。** Windows 托盘与 macOS 状态菜单的 Codex 行改用来源已记录的菜单专用
  alpha 模板：云形只保留空心轮廓，内部 `>` 与 `_` 单独保留。主面板彩色 Codex
  图不变。Grok 菜单图按 18pt 光学尺寸绘制，其他 provider 维持 16pt，使细线 logo
  的视觉重量接近而不改变菜单行高或标题对齐。
- **仓库布局。** v2.4.3 的 `legacy/index.js`、`legacy/lib/`、`legacy/test/` 统一归档至
  `legacy/`，并增加说明文件；它们继续作为原生迁移 oracle，但不进入安装包。
  能力 ledger 移至 `docs/FEATURE_UPDATES.md`，所有脚本、fixture provenance 和文档
  链接同步更新。根目录只保留规则、README、法律声明、版本源和标准 Go/平台目录。
- **构建与发布。** GitHub Actions 从同一 tag revision 在 Windows runner 与
  Apple Silicon `macos-26` runner 执行 race、vet、Cocoa 生命周期/视觉检查和 staged
  原生构建；最终 release job 重新生成同时覆盖两个安装包的 `SHA256SUMS.txt`。
  正式 Release 仅包含 `Kobashi-macOS.zip`、`Kobashi.exe` 和校验清单。
  main 与 tag CI 的两端 race/vet、Cocoa 生命周期/视觉检查、Windows 原生 UI 检查、
  staged 构建和成品 self-test 全部通过；tag commit 为 `308bba1`。
  `Kobashi-macOS.zip` 为 3,667,997 bytes，SHA-256
  `f3f46fa3539caf8860accf6c716cf660bb655036b640ffa475f8dbc3c8f4283a`；
  `Kobashi.exe` 为 9,318,912 bytes，SHA-256
  `0594643ba8626f262e4cc5320f4c49e08ad20be6952ba701a7f86541679e7e61`。
  Mac ZIP 内 Cocoa launcher 与 Go core 均为 arm64 Mach-O、mode 755。统一
  `SHA256SUMS.txt` 读回复核；GitHub Release
  [v3.1.0](https://github.com/xjin6/kobashi/releases/tag/v3.1.0) 已正式发布。
- **TokenX 对齐。** 以 3.1.0 的 Antigravity 搜索/工具 contract、双目标发布边界、
  菜单光学图标和 legacy 归档布局为准；历史 Intel 产物不是后续功能同步目标。

### 2026-12-07 · 3.1.0-beta.5：Antigravity 原生 Web Search、GenAI 默认与工具能力盘点

- **KB-006、KB-014；触发。** 用户在 beta.4 的真实 Desktop 中确认基础对话可用，但
  `search_web` 连续返回 `no summary returned from GenerateContent`，并要求核清
  Neon 能使用的工具与思考能力。现场日志证明 Neon 已正确选择 `search_web`；失败发生在
  工具的第二次模型调用。OpenAI wire 的非流请求得到 HTTP 200、一个 candidate，
  但正文为空且 `finish_reason=error`；GenAI wire 则发出原生 `googleSearch`
  hosted tool，旧桥接明确拒绝它。两者都不是主模型不会用工具或普通网络/登录失败。
- **搜索实现。** 仅识别 Antigravity 2.38 的严格 search utility contract：固定系统指令、
  单个文本 query，以及 Chat utility 或 GenAI `googleSearch` 请求。桥接复用 KB-006
  的 Copilot Responses `web_search`、安全 URL 归一化、来源证据和 fallback route；
  有自然摘要时保留摘要与引用，只有结构化结果时生成标题/摘要片段/已验证 URL 列表，
  再分别合成 Chat 或 Gemini candidate。普通非流对话和其他 hosted tools 不会误路由。
  Neon 仍负责主轮、思考、工具选择和最终回答；Responses helper 只承担 Antigravity
  本来就独立发起的搜索 utility，不把其他模型伪装成 Neon。
- **原生协议与思考。** 托管 profile 默认迁回 CC Switch 同样的 `genai` contract，
  因此工具结果图片、reasoning part、opaque/thought signature 和搜索 grounding 能往返；
  `{"wireProtocol":"openai"}` 保留为显式兼容选项，也支持同一搜索 adapter。当前账号
  实际发布 Low、Medium、High、XHigh 四档并默认 Medium；每档映射到 Copilot 目录公布的
  `reasoning_effort`，不删除工具、不静默降档。只有目录将来公布 Max 时才会增加 Max。
- **工具盘点。** Antigravity Desktop 2.38 在空 profile 中向 Neon 声明 18 个不同且
  合法的内置工具：工作区/执行 6 个、代理编排 6 个、交互状态 3 个、搜索与集成 3 个。
  Kobashi 全部转发；权限、工作区、后台任务和代理状态决定单次能否执行。当前隔离 profile
  没有 MCP；自定义 MCP 会动态追加函数，没有固定上限。浏览器工具未出现在这 18 个中。
  Voice、插件账号与 Marketplace 属于 Antigravity 自身 Google 登录 entitlement，独立
  Enterprise Gateway profile 不冒充已拥有这些能力。
- **真实 Windows Desktop 验收。** 在独立空 profile、默认权限、Gemini 4 Neon Medium
  的真实输入框中要求只调用一次 `search_web` 查询当前 Go 正式版且不得依赖旧知识。
  主请求仍含完整 18 工具；search utility 经 Copilot hosted search 返回后，UI 显示
  `Worked for`、`Explored` 和 `Searched go.dev...`，并显示可点击的
  `pkg.go.dev` 来源。该次搜索只返回稀疏结果，Neon 明确说明无法据此确认更新的 patch，
  没有把不充分证据编造成结论；另一个隔离公开查询取得 `https://go.dev/dl/` 与自然摘要。
  记录中同时有 Neon thinking 内容。没有访问用户项目、个人 Google profile 或私有网页，
  没有重启正在运行的 Kobashi；所有临时 Desktop 实例均通过正常 Quit 退出。
- **实现与自动化。** 共享源码为
  `internal/bridge/antigravity_{search,gateway,config,input,output}.go`，并复用
  `claude_search.go` 的证据验证；新增 Chat/GenAI 搜索识别、Responses 路由、自然摘要、
  result-only fallback、恶意标题/URL、窄匹配、认证刷新与默认 profile 迁移回归。Windows
  最终源码通过 `go test -race ./... -count=1` 与 `go vet ./...`。官方 agy CLI 1.5.25
  在隔离假上游中验证 OpenAI/GenAI 两种协议、Low/Medium/High/XHigh、文本工具回传；
  GenAI 另验证图片工具与 thought signature。
- **三目标、构建与发布。** Windows x64 staged 构建核对 148 项源码摘要不变，原生 PE、
  资源、amd64 与成品 `--self-test` 通过。`dist/3.1.0-beta.5/Kobashi.exe` 为
  9,306,112 bytes，SHA-256
  `e86314f6b12882a364a41da4cadace94115517dd90fd4120ff45ec6699c75638`，
  同目录 `SHA256SUMS.txt` 已复核。Darwin arm64/amd64 分别编译六个 Go 测试二进制
  并核对 Mach-O CPU；共享 Go 源码覆盖搜索修复。Mac Cocoa 实机搜索/思考与两份 Mac ZIP
  仍需 Mac 主机。本 Windows 文件是本地候选；Apple Silicon、Intel、Windows 均未发布新版。
- **TokenX 对齐。** 比较 18-tool 原始声明、GenAI 默认、搜索 helper 与主 Neon 的职责
  分离、证据 URL 约束、结果-only fallback、四档 effort 和 Google 登录能力边界。未检查
  TokenX 源码，不预设其缺口。

### 2026-12-07 · 3.1.0-beta.4：Antigravity Desktop 无参数工具触发的 Copilot 400

- **KB-014；修正 beta.3 记录中的归因。** 已运行的 beta.3 在真实输入框的主请求
  仍然失败；这轮实际声明的 18 个工具名称全部合法。之前的非法名修复有效，但不能据此
  判定桌面主对话已修复。无工具的标题请求可以同时成功。Copilot 对主请求只返回纯文本
  `Bad Request`，没有指出字段。CLI、会话标题和本地 mock 分别验证其他环节。
- **同账户 Neon Medium 的对照。** 使用独立空桌面采集的内置工具声明和合成问候：
  18 个工具返回 400；只带 `list_plugin_accounts` 和 `run_workflow` 也为 400；
  其余 16 个为 200。前者单独 400，后者单独 200。在完整的 18 个声明中只给
  `list_plugin_accounts` 的根 `{"type":"object"}` 补上 `"properties":{}`，
  同一模型、档位、预算、工具集和消息得到 200 和流式助手正文。无需截短说明、
  删除工具或改变用户权限。相同形状的嵌套自由对象不修改。
- **实现。** 参考 [CC Switch 官方适配器](https://github.com/farion1231/cc-switch/blob/6e02dfff0a4772196b0be39364c48967f9dd7cdc/src-tauri/src/proxy/providers/agy.rs)
  在托管 profile 选择 Chat 协议。客户端访问本地 `/v1/chat/completions`，Kobashi
  使用当前 Copilot 目录公布的端点。两种协议共用对象根 schema 修复；文本、历史、
  模型、工具选择及账户边界保留。纯文本、Google 数组或 SSE 错误可以向客户端显示，
  日志只记状态、字节数、类型及不含提示词的结构。个人 Google profile 不迁移。
  托管窗口需完整退出并由 Kobashi 重新打开以读取新配置。
- **验证入口。** `internal/bridge/antigravity_{input,openai,gateway,config,catalog}.go`、
  `antigravity_openai_test.go`、`antigravity_native_test.go`。自动化使用临时 home、
  假账户和假上游；已移除使用真实账号文件、仅查找输出文字的旧测试。真实桌面验收与
  自动化区分记录。Cocoa 与 Win32 读取同一托管网关，本次不涉及控件或架构专用逻辑。
- **Windows 真实桌面主对话。** Antigravity Desktop 2.38.0，独立空 profile、默认权限、
  Gemini 4 Neon Medium。对照前真实输入框主请求为 400；修正后经同一候选 Go 网关与实际
  Copilot 账号，主请求带 18 个工具、两条消息、流式 HTTP 200。在输入框问十七加六，
  主对话的「Agent said」显示 `23`，回答没有出现在问题里。单独的标题请求不计为验收。
  此轮没有让真实模型执行搜索、文件或图片工具。临时实例已正常退出，未重启已有 Kobashi。
- **Windows 自动化。** 最终源码通过 `go test -race ./... -count=1`、`go vet ./...`。
  测试启用官方 agy CLI 1.5.25 与隔离假上游：Chat 和 GenAI 的 low/medium/high/xhigh、
  文本工具调用及返回均通过；GenAI 另验证工具图片和签名。根 schema 修复在两种协议
  下分别有完整 18-tool 回归。另覆盖原始 SSE、跨块工具名、断开、鉴权与托管 profile 迁移。
- **三目标与产物。** Windows x64 staged 构建校验 146 项源码摘要、原生 PE 与成品
  `--self-test`，产物 `dist/3.1.0-beta.4/Kobashi.exe` 为 9,272,832 bytes，
  SHA-256 `cd3adec9a5bea7154b4cb21b8cc39f721120575d5c021f4dd34a197d15f4030b`。
  Darwin arm64 与 Darwin amd64 分别编译了六个 Go 测试二进制并核对 Mach-O 架构；
  两者均未运行 Cocoa、未实机验收、未构建新 Mac ZIP。Windows 为本地候选，三端均未发布新版。
- **TokenX 对齐。** 比较根对象缺字段和嵌套自由对象、完整工具集、图片模式，以及独立
  个人登录窗口。验收以主输入框中的助手正文为准。未检查 TokenX 源码。

### 2026-12-07 · 3.1.0-beta.3：修复 Desktop 工具 400 与 Windows Quit 后图片 helper 残留

- **涉及 KB-003、KB-004、KB-009、KB-010、KB-012、KB-014。** 用户在 beta.2 的
  Antigravity trajectory `c949d216-14a7-42d9-bfea-d554cbb26c37` 再次收到 HTTP 400，
  并发现 Windows 托盘 Quit 后 Task Manager 仍显示 Kobashi。只读取证确认这两项是
  独立问题，不停止、替换或杀死用户现有进程。
- **当时复现的独立 400（不等于已证明是主请求根因，见 beta.4 更正）。** 同一轮两个 `gemini-4-neon@medium` 请求中，轻量请求成功取得 Response
  ID，携带 18 个 Desktop 工具的主 agent 请求 400。会话元数据包含函数名
  `$mcp(chrome_devtools/evaluate_script)`；对真实 Copilot 发送该名精确复现
  `400 invalid_request_body`，而相同 schema 换成合法名返回 200。实现现为所有非法/超长
  名称生成最多 64 字符的确定性 SHA-256 别名，预留已有合法名避免碰撞，tool declaration、
  历史调用、allowedFunctionNames、单工具 ANY choice、流与非流输出共用映射并还原原名。
  17 个根 schema 的 `$schema` 等纯方言元数据同步剥离；真实属性名不被误删。
- **真实协议验证。** 使用当前账号的极小请求确认 medium/xhigh、json_object/json_schema
  均可用；官方 agy 全内置工具 xhigh 通过。新增显式真实请求把上述 Chrome DevTools MCP
  原名经新别名送往 Copilot，HTTP 200 返回 function call 后恢复为 Antigravity 原名。
  这次验证产生少量 Copilot 用量，不调用工具业务或 Google Search。模型/力度不会静默
  降级。默认回归继续使用 mock、临时 home 和假 key。
- **退出残留根因。** 现场 PID 11240 是唯一托盘主进程并监听 18921～18925；PID 37348
  是 Codex app-server 启动的 `Kobashi.exe --image-mcp`，无窗口、无五端口，stdin 由
  Codex 持有。主程序 Quit 正常后旧 helper 因只等待 EOF 留在 Task Manager。新注入参数
  带 `--bridge-pid`，helper 同时监听 owner 生命周期；`imagemcp.Run` 改为可由 context
  打断 scanner，并取消在途图片调用。没有枚举/终止任意用户进程。
- **配置兼容。** 当前机器的 `[mcp_servers.kobashi_image]` 是 v2.4.3 精确旧形状，注释
  已被客户端格式化丢失。新配置写入 `KOBASHI_IMAGE_OWNER="v1"` 语义字段；迁移只接受
  Kobashi executable、单一 `--image-mcp` 参数和 15/660 标准 timeout 全部匹配，随后
  补 owner/PID。改过 command/args/timeout 的同名表按用户配置保留。已由 Codex 启动的
  旧 helper 没有 PID 参数，需用户方便时完整退出并重开 Codex 一次；以后随 bridge 自退。
- **诊断修复。** Windows GUI EXE 无有效 stderr 时，旧 `io.MultiWriter(os.Stderr,
  logFile)` 在第一 writer 失败后跳过文件，解释了 beta.2 的空日志。现在私有日志文件是
  必达 primary、stderr 仅 best effort；上游错误记录 code/param/request ID 和不含内容的
  shape summary。Stop 另记录 cancel、action、listener、worker、restore、complete 阶段与耗时，
  以后可区分真正 shutdown 卡点。
- **验证/平台状态。** 新增 18-tool Desktop 特征、非法名碰撞/往返、schema 元数据与同名
  属性、legacy MCP 迁移/近似用户表、GUI stderr 失败、bridge owner 取消及阻塞 stdin
  context 退出回归。Windows x64 本机完整 `go test -race ./... -count=1` 与 `go vet ./...`
  通过；成品进程级测试保持 helper stdin 打开，确认 owner 活着时 helper 继续运行，owner
  自然结束后 5 秒内 helper 以 exit 0 自行结束且 stderr 为空。Darwin arm64/amd64 的
  共享 Go 包均完成 compile-only 检查；Cocoa/Mac 打包仍需 macOS 主机，不能把 Windows
  执行当 Mac 实测。
- **构建/发布状态。** staged Windows 构建的 144 项源码摘要逐项一致，
  `sourceUnchangedDuringBuild=true`、`runtimeSelfTest=true`、
  `archSelfTest.amd64=true`。`dist/3.1.0-beta.3/Kobashi.exe` 为 9,224,192 bytes，
  SHA-256 `4931d55da197196dac6b3cd263df595a5803bfd10e14f913a5bf296d98ca73fe`，
  同目录 `SHA256SUMS.txt` 已复核；当前为本地候选，未公开发布，Mac 3.1 包未构建。
- **TokenX 对齐。** 比较真实工具名约束、双向 alias、schema 方言清理、stdio helper owner
  生命周期与不依赖注释的配置 ownership。不要把 Codex 持有的 MCP helper 误判为托盘
  主进程，也不要以进程名批量终止。未检查 TokenX 源码，不预设其缺口。

### 2026-12-07 · 3.1.0-beta.2：修复 Antigravity 真实 400 并分离个人与 Kobashi profile

- **涉及 KB-007、KB-008、KB-010、KB-014。** 用户实测 beta.1 的 trajectory
  `62197c97-54da-4ca5-8ad6-716d107169d2` 返回泛化 HTTP 400，且全局 gateway 让个人
  账号入口消失。日志确认同轮 `gemini-4-neon@medium` 获得 Response ID，完整 agent 的
  `@xhigh` 请求被拒；旧网关仅读 `error.message`，已无法从历史日志恢复具体 param。
- **协议诊断与结果。** 使用当前账号的极小请求分别验证 medium、xhigh、`json_object`
  和 `json_schema` 均为 HTTP 200；官方 agy 1.5.25 携全部内置工具 schema 的 xhigh
  真实 Copilot 请求也通过。因此不隐藏 xhigh、不静默降级。beta.2 完整保留上游
  `error.message`、顶层 message、字符串 error、code/param，并记录不含内容的请求形状
  （model/effort、消息/工具数量、可选字段、schema 关键字、字节数和 request ID）；
  不记录 prompt、工具名/description、schema property、Authorization 或密钥。
- **真正的行为修复。** beta.1 把网关写进个人 `~/.gemini`，同时带入该 profile 的
  插件/工具集合；Antigravity 的认证设计也会隐藏个人账号。beta.2 改成独立托管
  Desktop profile，个人配置原字节不动；旧注入可恢复，冲突字段保留 journal。Windows
  真机同时运行个人窗口和托管窗口，两个进程使用不同 user-data、HOME、`.gemini`、
  language-server 端口及会话库；托管模型选择器显示 Neon，个人会话仍在原窗口。
- **真实 Desktop 验证。** 在临时托管 profile 中通过 Antigravity 自带 Conversations API
  创建短消息，完整 Desktop agent 经当前 Go 网关和真实 Copilot 返回
  `KOBASHI_DESKTOP_OK`；随后从确认框正常 Quit，个人实例继续运行。第一次冷启动需要
  等 language server 初始化后以同 profile 二次启动，才能可靠显示窗口，启动器已据此
  修正。测试未读取/写入 Google keychain，也未改个人配置和会话。真实请求消耗少量
  Copilot 用量；没有调用 Google Search 或付费 Google 推理。
- **平台覆盖与限制。** Windows 双实例、窗口显示、正常退出和真实生成已执行。macOS
  共用启动器源码改为直接启动 bundle executable、独立 HOME/user-data，并有 Windows/
  Darwin 合成启动测试；Apple Silicon/Intel 的 Go 编译及 Cocoa 实机双实例/Dock 行为
  待 Mac 主机验证。两个 profile 仍由 Antigravity 自身共享系统 keychain，Kobashi
  从不读写它；用户不应在托管窗口执行 logout。托管 profile 当前不自动复制个人
  自定义 plugins/MCP，避免重新带入未验证 schema；内置 search_web/read_file 等工具可用。
- **构建/发布状态。** 源码版本为 3.1.0-beta.2，Windows x64 本机完整
  `go test -race ./... -count=1`、`go vet ./...` 与 staged package self-test 通过；
  `dist/3.1.0-beta.2/Kobashi.exe` 为 9,200,128 bytes，SHA-256
  `95b204acfa8c3e9a28dad9c86a6df23589df6491ac837e65790e235dbb8e6ae5`，
  同目录 `SHA256SUMS.txt` 已复核。141 项构建源码摘要逐项一致，
  `sourceUnchangedDuringBuild=true`、`runtimeSelfTest=true`、
  `archSelfTest.amd64=true`，成品许可证输出包含 CC Switch/LobeHub 署名。
  Darwin arm64/amd64 的共享 Go 包均完成 compile-only 检查；未公开发布，Mac 3.1
  安装包和 Cocoa/WebKit 原生检查仍待 macOS 主机。beta.1 产物保留为历史候选。
- **TokenX 对齐。** 不要把“凭据文件未删除”当同窗口共存；核对客户端认证模式、独立
  Electron/profile 身份、旧注入迁移、详细错误保真与真实 Desktop 工具集合。未检查
  TokenX 源码，不预设其缺口。

### 2026-12-07 · 3.1.0-beta.1：Antigravity / Gemini 4 Neon 原生模块

- **涉及 KB-007、KB-008、KB-009、KB-010、KB-013、KB-014。** 用户要求参考 CC Switch 官方
  项目，把 Copilot 新开放的 Neon 接入 Antigravity，并保留已登录的桌面账号。核对
  官方源码提交 `6e02dfff0a4772196b0be39364c48967f9dd7cdc`，采用其 Enterprise Gateway
  配置/模型档位约定；原适配器只透传 GenAI/OpenAI Chat，Kobashi 新增所需的 Go
  GenAI↔Copilot Chat 转换。代码/图标署名与 MIT 条款随源码和二进制保留。
- **目录证据。** 只读取得的 Copilot 元数据包含 `gemini-4-neon`，端点为
  `/chat/completions`，总窗口 1,048,576、输入 983,040、输出 65,536，支持工具、图片、
  streaming 和 low/medium/high/xhigh。当前实现不硬编码这些数字为通用模型能力，
  也没有为刷新目录发起付费推理。
- **源码/配置结果。** 五个本地端口独立服务；Antigravity 默认 opt-in，使用专用
  gateway key 和字段所有权 journal，保存失败回滚；损坏 JSON、外部字段编辑、
  model/effort 不匹配及旧账号请求均有明确处理。只读元数据核对没有写入已安装
  Antigravity 的配置、登录、keychain 或会话，也没有重启其进程。
  共享生命周期同步隔离 Grok-only 的被动 session：它不能恢复桌面进程拥有的
  Antigravity 配置，也不能因自己的认证失败删除桌面 session；新增回归覆盖此边界。
- **实际验证。** Windows 本机 Go 全量测试、race 与 vet 已通过；新增测试覆盖模型
  筛选/预算/力度、原字节恢复与运行中编辑、失败回滚、账号 epoch、认证有限重试、
  函数调用 ID、图片、搜索链接、精确整数、思考签名和流中断。官方 agy CLI 1.5.25
  在临时 home/workspace、假凭据、本地网关与 mock Copilot 上游下完成模型列表、
  low/medium/high/xhigh 四档别名、流式回复、真实 `read_file` 文本及 PNG 图片两轮调用；图片和 thought signature
  回到上游的内容均有断言。只允许读取两份临时 fixture，未授予全局工具自动许可。
  其真实请求包含 `search_web` 声明；声明与结果/引用转换已覆盖，未调用真实 Google
  搜索服务或真实 Copilot 推理。
- **平台覆盖。** Windows 四卡明暗窗口、新开关、完整提示与四项托盘菜单已在隔离
  原生窗口实际点测。macOS 共用的 Cocoa 代码、资源打包、开关/生命周期 harness 和
  HTML 参考合成器同步更新；Darwin arm64、amd64 的 Go 核心/测试包均完成交叉编译，
  不等于 Mac 运行验证。Cocoa/WebKit 视觉、Mac 原生交互及两个 Mac 安装包需在
  macOS/Xcode 环境完成。既有 Grok Desktop 的 macOS-only 范围仍如 KB-007 所述。
- **构建/发布状态。** 当前为本地 beta 候选，未公开发布。使用 staged 构建器完成
  Windows amd64 GUI EXE、PE/图标/版本/manifest 检查和本机成品 self-test；141 项
  源码摘要逐项匹配，`runtimeSelfTest=true`。原 `dist/Kobashi.exe` 正被运行实例占用，
  默认目标发布失败时旧包/校验和保持不变；随后通过构建器的 `-output` 参数输出到
  独立版本目录，未停止或替换运行实例。新包为 `dist/3.1.0-beta.1/Kobashi.exe`，
  9,178,112 bytes，SHA-256
  `78df476d270aab029832feac284bbc5ca504260c548fd05cd8ec6c526ab78d92`，
  同目录 `SHA256SUMS.txt` 已复核；成品 `--licenses` 确认包含 CC Switch/LobeHub 署名。
  两个 Mac ZIP 摘要与原 3.0.0 正式产物一致，未重建，不将其描述为 3.1 同步发布。
- **TokenX 对齐。** 按 KB-014 比较实际协议与配置生命周期，记录三目标源码、静态
  检查、运行验证和构建产物各自状态；本次未检查 TokenX 源码。

### 2026-12-07 · Windows 原生文字、主题切换、任务栏图标与托盘控制修复

- **涉及 KB-009、KB-010、KB-013。** 用户实机截图显示两行说明被截断且闪烁，切换
  主题时出现按钮内部文字和明显卡顿，任务栏图标偏小且锯齿明显，托盘缺少 macOS
  已有的三个 Bridge 开关。本次明确限定 Windows。
- **根因与行为。** 空 STATIC 提示控件与说明区域重叠；Win32 BUTTON/STATIC 在
  enable、focus、text、check 和 theme 消息中会直接取 DC 绘制，绕过 WM_PAINT。
  现在空提示隐藏，字体高度实测布局，默认同步绘制受控延迟，保留原生输入、键盘、
  checkbox 和可访问语义。去掉重复 Show/Enable/Move/Check 操作；静态文字不产生
  hover 动画。主题背景双缓存与按 DPI 缩放的图标缓存避免每帧转换整张大图；主题
  在持久化前立即显示，失败恢复，并拒绝旧状态响应回滚新主题。
- **图标与菜单。** Windows 图标从原 SVG 几何直接抗锯齿生成，白色圆角背景填满
  系统槽位，不再使用过小的旧 ICO 外形或固定 32px HICON。PE 与运行时共享同一
  Windows 图标生成器，标题栏/托盘和任务栏分别按系统指标选择尺寸，DPI 变化更新。
  托盘菜单补齐三项 Bridge，暂停为灰色可点击，启用为正常色并勾选，与主窗口共享
  现有 API 和已确认状态；关闭主窗口后仍可使用，Show/Quit 保留。
- **源码入口。** `internal/desktop/{windows,appearance_windows,surface_windows,
  artwork_windows,icon_windows,menu_windows}.go`，`internal/winicon`，
  `cmd/build/main.go` 的 Windows 资源分支。未修改共享登录、配置所有权、模型发现、
  协议/推理路由或 Cocoa 运行代码。测试中的 Windows 权限断言改为正确区分 Unix
  mode 与 Windows ACL；原生颜色检查不再把透明渐变背景当纯色或混用按钮 hover 色。
- **实际验证。** Windows x64 本机完整 `go test -race ./... -count=1` 与 `go vet ./...`
  已通过，包含
  临时 home、随机端口下的窗口、托盘及关闭恢复；新增真实 DC 像素回归验证默认
  状态绘制不会泄露文字、空提示不遮挡说明、主题快速显示及保存失败回滚。原有
  明暗主题、多个页面和 96～384 DPI 布局检查通过；菜单状态、灰色项可点击、
  三个 toggle API 与隐藏窗口行为有隔离测试。用 Computer Use 操作合成账号原生
  窗口，验证明暗切换、实际弹出菜单、灰色 Grok 启用后的主窗口/菜单同步及 Quit。
  图标验证覆盖 11 档 PNG/ICO 尺寸、透明抗锯齿边缘、槽位占比及 Windows HICON。
  单个 Codex 图标基准从约 20.21 ms / 409,617 allocs 降为约 0.064 ms / 294 allocs
  （含首次缓存摊销）；150% DPI、固定合成状态下整窗主题切换基准约 79 ms。原生
  回归通过激活与正式包相同的 Common Controls v6 补验，避免仅测试经典控件。
  这些是本机绘制基准，不是整应用或推理速度指标。
- **构建状态与限制。** 本条为本地 Windows 修复候选，沿用 `package.json` 的 3.0.0
  版本，尚未公开发布。通过 `go run ./cmd/build -target windows` 在 checkout/OneDrive
  外 staged 构建，源码前后摘要一致；`dist/Kobashi.exe` 为 9,015,808 bytes，SHA-256
  `e75774a27b01542a8e0ac1212acc1b36f0930047837b280704fcb3cf77de2d3b`。
  x64 GUI PE、图标/版本/manifest 资源检查及 Windows 本机成品 `--self-test` 通过，
  provenance 的 `runtimeSelfTest=true`、`archSelfTest.amd64=true`；SHA256SUMS 读回复核。
  两个 macOS ZIP 摘要与 v3.0.0 正式包一致，未重建。原 WebKit/Cocoa 视觉对照需要
  macOS/Xcode，本机未重跑；本次对照保留 HTML 的几何规格与 Windows 原生截图。
  Windows 合成状态验证不代表真实账号或
  Claude/Codex/Grok 全链路验收。未操作、替换或重启用户正在使用的 Kobashi。
- **TokenX 对齐。** 比较真实 Windows 状态消息而非仅 WM_PRINT 截图；检查空反馈
  遮挡、字体/DPI 高度、主题缓存、不同 shell 图标尺寸，以及灰色菜单项的可点击
  状态和关闭窗口后的控制。本次未检查 TokenX 源码，不预设其缺口。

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
  [docs/NATIVE_VISUAL_PARITY.md](NATIVE_VISUAL_PARITY.md)。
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
  并跳过注入。源码运行使用 Node + `legacy/index.js --image-mcp`，打包后重入当前平台的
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
- **实现入口：** [legacy/lib/codex-image-generation.js](../legacy/lib/codex-image-generation.js)、
  [legacy/lib/codex-image-gateway.js](../legacy/lib/codex-image-gateway.js)、
  [legacy/lib/codex-model-catalog.js](../legacy/lib/codex-model-catalog.js)、[legacy/index.js](../legacy/index.js) 及对应测试。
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
- **实现入口：** [legacy/lib/codex-model-catalog.js](../legacy/lib/codex-model-catalog.js)、
  [legacy/lib/codex-service-tier.js](../legacy/lib/codex-service-tier.js)；新增跨型号与权限/验证状态
  覆盖见 [test/codex-model-catalog.test.js](../legacy/test/codex-model-catalog.test.js)、
  [test/codex-proxy.test.js](../legacy/test/codex-proxy.test.js)、
  [test/codex-native-picker.test.js](../legacy/test/codex-native-picker.test.js)。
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
- **2026-12-07 文档维护补充（适用全部 KB 编号）：** 原 `AGENTS.md` 与 `CLAUDE.md`
  互相引用且分散保存规则，现合并为 `AGENTS.md` 唯一规则源，并按用户后续要求
  删除 `CLAUDE.md`，不再保留兼容入口；防误停 hook 的提示及迁移文档也改为引用
  统一规则。未来 UI、核心功能、
  集成、兼容、配置、生命周期与打包行为的变更均须在同一次源码改动中保持 Apple
  Silicon、Intel Mac、Windows 三目标一致。分主机构建可以后续完成，不能以本机
  无法打包为由省略另一端实现；本已正确的目标不要求形式性改动，但须说明核对依据。
  源码覆盖、实际执行、产物构建和发布状态逐目标记录，既有平台缺口仍如实保留。
  本次仅整理规则、文档和 hook 提示文字；检查了引用、规则迁移完整性及差异格式，
  不改变程序功能、已有 Windows 修复包或发布状态，也未重跑运行测试或重新打包。
  TokenX 可采用相同的单一规则入口和三目标核对方式，不据此假定其已达到功能一致。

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
