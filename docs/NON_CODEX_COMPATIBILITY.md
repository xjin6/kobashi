# 非 Codex 客户端适配报告

覆盖 Apple Silicon macOS 和 Windows x64。工作约定见 [AGENTS.md](../AGENTS.md)，能力和发布历史见 [FEATURE_UPDATES.md](FEATURE_UPDATES.md)。

## 2026-12-16 · 3.2.5 客户端升级核对

版本号变化和接口变化是两种不同的风险。下表中的“无固定版本”只说明 Kobashi 不按客户端的版本数字拒绝接入。安装身份、配置结构、网关协议、工具定义和账号权限仍须匹配。

| 客户端 | 是否要求精确版本 | 更新后的处理 |
| --- | --- | --- |
| Codex | 否 | 维持 3.1.3 配置注入和恢复。Windows 优先读 Programs 安装的 CLI，缺失或目录不可用时按顺序尝试其他候选。Store 在启动中换路径时复核相同应用 ID。目录更新后须完整重开客户端才能刷新 picker |
| Claude Code、Claude Desktop | 否 | 继续使用 Messages 接口，模型详情只匹配各自可见的模型 ID。合并重复的 `anthropic-beta` 头。托管搜索额外兼容明确使用 `allowed_callers: ["direct"]` 的 `web_search_20260209` 和 `web_search_20260318`。动态过滤、代码执行和未知搜索格式不会强制转换 |
| WorkBuddy、WorkBuddy AI | 否 | 启用、启动恢复和从 Kobashi 打开时重新识别。安装切换中保留旧内容，完成后点重试。升级、降级和两版版本号不同均可接入。显式目录只选一个配置目标，启动仍需核验安装 |
| Antigravity | 否 | 支持 GenAI `v1beta` 与 `v1` 的列表、详情、令牌估算、生成和流式生成。`/v1/models` 使用本地 Bearer 时返回 OpenAI 列表，仅传本地 Google API key 头时返回 GenAI 列表。受管配置变更后按提示手动重开受管窗口 |
| Grok | macOS 原生 Grok.app 和 Windows Grok Build 无固定版本 | 保留应用身份及受管目录核验。Windows 已有受管进程暂时没有窗口时有界等待，不重复打开 |
| macOS Grok Build | 3.33.38 和已审查的 commit | 仍优先使用原生 Grok.app。签名、品牌通过但版本或 commit 未经核验时，启动图标提示版本不支持，网关仍可用。更新中程序文件被替换时本次启动停止，需重新点击核验 |
| 独立 Gemini CLI | 专用搜索限 0.73.0 | 此限制仅用于识别特定的 `google_web_search` 辅助请求，普通 GenAI 对话与读文件不按该版本号拦截 |

**WorkBuddy 更新。** 3.2.5 取消了 3.2.4 只允许 5.12.3 的规则。Windows 依照健康的激活记录定位该产品当前运行文件，macOS 核对应用标识与可执行文件。版本和构建信息用于定位、展示及识别更新过程中的切换。两端均在持锁后复核安装，在启动前再次确认所选目标。客户端已加密密钥或调整 JSON 排版时，若模型内容和可见列表不变，Kobashi 保留文件原样。

**兼容边界。** 可选的应用清单如果明确关闭 `CustomModelsJSON` 或指向其他配置目录，暂停该产品的自动接入。同产品的多个副本共用一个目录，另一产品独立判断。缺少可选清单仍可识别安装。无法识别的 `models.json` 结构会中止整次双目录写入。现有清单没有原生 Responses 协议能力标志，无法预先判断未来的工具、附件或流式响应是否有变化。企业权限仍由客户端决定。

**验证范围。** 3.2.5 在本机只读检查 WorkBuddy AI 5.12.3 应用包，其他版本的切换、混装、回退和异常配置使用隔离样例。3.2.4 在本机用官方 Codex 程序副本检查内置目录、原生登录和模拟推理，用已签名 Grok Build 3.33.38 的解析器离线读取测试配置。没有用个人配置、真实账号或未来客户端实测。下文 2026-12-13 的真实客户端记录保留原有验证范围。

协议参考包括 [Anthropic Models](https://platform.claude.com/docs/en/api/models/retrieve)、[Web search](https://platform.claude.com/docs/en/agents-and-tools/tool-use/web-search-tool)、Google GenAI [v1](https://generativelanguage.googleapis.com/$discovery/rest?version=v1) 和 [v1beta](https://generativelanguage.googleapis.com/$discovery/rest?version=v1beta)。版本和能力对照见[客户端清单](../internal/bridge/client_compatibility.go)。

## 2026-12-15 源码核对（历史记录，WorkBuddy 版本限制已由 3.2.5 取消）

[客户端兼容清单](../internal/bridge/client_compatibility.go)列出客户端、平台、适用版本、检测依据、配置和启动权限、工具与搜索路径，以及上次真实客户端验收的范围。[兼容检查](../internal/bridge/client_compatibility_test.go)另行对照两个 Grok 配置和各客户端入口。下方 3.1.3 的实测记录保留原日期。本次使用隔离回归样例，未重新验证真实账号或桌面会话。

- **WorkBuddy 与 WorkBuddy AI。** 配置与启动共用[安装识别](../internal/bridge/workbuddy_discovery.go)。两端自动接入仍限 5.12.3。启动前复核当前版本、安装身份和该版配置是否已提交，优先复用其中已运行的窗口。Windows 可用经过核验的其他本地盘安装目录。Mac 还会核对已运行实例的实际应用路径。升级残留的托管配置可按原所有权恢复，不能据此启动未经核验的版本。显式目录只授权向该目录配置，无法对应到已核验客户端的自定义目录不会触发自动启动。
- **中断恢复。** 两版工作区更新期间，[待恢复记录](../internal/bridge/workbuddy_pending.go)只保存目标位置、网关地址、托管条目及事务前后的摘要。意外中断后重新取得两版文件锁，核对各版受管内容并撤回可确认的写入。用户编辑有冲突时保留证据，后续可重试。客户端原地加密密钥仍可识别。
- **Grok 与 Grok Build。** 两套原生配置从同一份有类型的模型清单独立生成。Grok Build 仅使用环境变量名，不向配置写入明文密钥。Mac 保留原生 Grok.app 优先级及 Grok Build 3.33.38 的签名和版本约束，Windows 继续独立核验发行方与产品身份。
- **独立 Gemini CLI。** [分版本协议样例](../internal/bridge/gemini_cli_test.go)对照普通对话、并行调用、工具后续图片和 PDF。只为 0.73.0 的既定专用请求启用托管搜索。相邻版本号只用于边界测试，未扩大受支持版本范围。

## Antigravity 为什么读不到 PDF

Antigravity 的输入框已经把 PDF 作为 `application/pdf` 发给了 Kobashi。旧网关把所有二进制附件送进只处理图片的函数，在模型收到请求前就拒绝了 PDF。通过 `read_file` 读取时，文件可能出现在工具结果内部，或者紧跟在结果后面。旧适配器也没有完整处理这两种形状。

默认的 GenAI 网关现在会取出客户端实际发来的 PDF 字节。如果选中的 Copilot 模型通过视觉 Chat 接口提供服务，Kobashi 在本机逐页渲染，然后按原顺序发给模型。扫描页和图表也在页面里。macOS 使用 Core Graphics，Windows 使用系统的 Windows.Data.Pdf。Claude、WorkBuddy 和 Grok 走能接收文档的 Messages 或 Responses 接口时，会保留文件本身。

**在自己的 Mac 上验证时**，请手动安装候选包，打开 Kobashi，启用 Antigravity，从 Kobashi 图标进入托管窗口，选择支持视觉的 Gemini 模型，在输入框直接添加 PDF 即可。未设过协议的用户默认就是 GenAI。如果以前主动选过 OpenAI 兼容模式，将 `~/.kobashi/antigravity-wire.json` 设为 `{"wireProtocol":"genai"}`，自行退出托管的 Antigravity 窗口，再从 Kobashi 图标打开。实测 `agy 1.5.30` 的 OpenAI 模式有时只会传回“正在显示 PDF”的文字。缺失的文件字节只在客户端手里。

## 客户端、修复和实际验证

下表中的交互均使用隔离目录。模型或搜索回复来自本机模拟上游，凭据为测试专用。PDF 验收区分了客户端真正发送的内容，以及用户最终能看到的回复。

| 客户端 | 修正或核查的行为 | 本轮直接观察到的结果 |
| --- | --- | --- |
| Antigravity Desktop 2.40.0、agy 1.5.30 | 处理输入框和工具返回的 PDF，保护并行调用 ID、图像顺序、推理签名和工具参数里的字面值。协议无法表达的响应模态和自定义安全设置返回具体错误。 | Mac 桌面输入框上传双页 PDF，模拟上游对收到的两张图做离线 OCR 和颜色检查。主对话显示第一页 `ORCHID 724`（红图）、第二页 `JADE 381`（绿色扫描图）。另一次对话显示原生搜索步骤，最终回答含可点击的 Go Downloads 链接。agy CLI 检查了 GenAI 和 OpenAI 两种协议。 |
| Claude Code 2.1.72、Claude Desktop | 修复 Chat 路径把 PDF 替换成占位文本、Read 续轮误认成用户消息，以及并行读取多个 PDF 时的文件归属。保留工具定义、大整数参数和用户修改过的 Desktop 网关配置。 | 官方 CLI 在 Messages、Responses、Chat 三条路线上各完成单读与并行双读，合计六次。并行时，一份 PDF 有两页，另一份只有一页扫描图。Messages 保留原始文件与返回顺序，Responses 两份文件各归对应调用 ID，Chat 按两个 ID 分组提供两页和一页。六次 CLI 主回复都给出正确标记。Desktop 配置写入、刷新和恢复经过隔离测试。 |
| 国内 WorkBuddy、国际 WorkBuddy AI 5.12.3 | 两版共用原生 Responses 协议。Chat-only Gemini 转换路径可处理 PDF、UTF-8 文本和并行工具结果，保留签名与结构化输出，正确传播拒绝、错误和流中断。标题服务请求 `none` 但所选模型只能推理时，使用该模型最低可用档。瞬态目录刷新失败有短重试，权限拒绝和过期目录继续 fail-closed。 | 国际版内置 CLI 2.181.0 向 3.1.3 网关发送了与原件字节一致的 PDF。网关转入 Gemini Chat 后，模拟上游解码并核对红、绿两页和视觉请求头，CLI 收到成功回答。两版配置的增量写入和恢复、原生 Responses 透传均有回归。 |
| 独立 Google Gemini CLI 0.73.0 | 将紧跟工具结果的文件归入对应调用。识别该版 `google_web_search` 的专用请求。只有查询词进入账号可用的搜索模型，来源随后交回原来的 Gemini 会话。 | 官方 CLI 实际执行本地 `read_file`、`countTokens` 和 `google_web_search`。网关收到两页图片以及原来的工具签名，CLI 收到带来源链接的答案。 |
| Grok、Grok Build | Chat 和 Responses 保留工具名称、参数与返回图片，Chat 可读内联 PDF。macOS 启动器识别经过签名和版本核实的 Grok Build 3.33.38，保留原生 Grok.app 的优先级。两个平台都隔离个人 Cursor/Grok 配置。 | 用签名应用自带的解析器读取托管配置，在 Mac 隔离启动并再次打开时复用同一托管进程。网关测试覆盖 Responses 原 PDF 透传、Chat 页面、工具图片与流式工具名。Grok 编辑器内的最终模型回复尚未实测。 |

独立 Gemini CLI 通过 Kobashi 的 Antigravity 开关接入。专用的 `GEMINI_CLI_HOME` 下，`.gemini/settings.json` 选择 `{"security":{"auth":{"selectedType":"gemini-api-key"}}}`。在 CLI 进程中设置 `GOOGLE_GEMINI_BASE_URL=http://127.0.0.1:18925` 和 `GEMINI_API_KEY`，后者使用本机 `~/.kobashi/antigravity-gateway.key` 中的值。选择当前账号目录里的 Gemini 模型。仅配置 URL 和密钥时，0.73.0 可能在请求到达网关前就因尚未选择认证方式而退出。Gemini 消费者网页版 `gemini.google.com` 没有 Kobashi 接入口。

## 实际使用边界

- **视觉 Chat 的页数和大小。** 单份 PDF 最多 16 MiB，一次请求中 PDF 原文件合计最多 24 MiB、最多 12 页。渲染图长边 1600 像素，单页最多 4 MiB，所有 PDF 渲染图合计最多 16 MiB。模型声明的更低上限优先，普通图片也占用模型的图片名额。预算适用于完整请求，包括客户端重发的历史附件。超限会明确报错，长文档可拆出目标页，或在客户端选择能直接接收 PDF 的 Messages/Responses 模型。
- **文件来源。** 附件转换需要客户端送来可解码的文件字节。受保护的 Google Files 引用、客户端私有文件 ID、加密或损坏的 PDF 无法在视觉 Chat 路径上打开。这个转换保留页面外观。表单字段、内嵌附件、精确文字坐标及 Anthropic 文档原生引用依赖相应的原文档接口。音频、视频以及 Google 私有缓存也有各自的服务要求。
- **工具和账号。** 客户端本机工具仍由客户端执行。只有适配了对应接口且账号有权限时，托管搜索才可用。`countTokens` 为本地估算。Google 登录关联的 Voice、插件和 Marketplace、Grok Voice/Imagine、WorkBuddy 企业自定义模型策略，以及 Grok Build 的 private-inference 权限，均由原服务控制。WorkBuddy 的 Chat-only 模型需要客户端重放会话内容，无法仅凭其他服务的 `previous_response_id` 取回旧会话。
- **Windows 真机。** 本轮在 Apple Silicon 执行了共享核心竞态测试、Cocoa 隔离检查、系统 PDF 解码和表中的客户端验证。Windows 端完成共享源码与 Win32/WinRT 适配检查、x64 交叉编译和静态检查。实际 Windows 桌面及 WinRT PDF 的运行结果仍待 Windows 主机复核。
- **其他桌面验收。** 已装的 Claude Desktop 18.35363.2 即使使用临时用户目录，其凭据后端仍会访问当前用户的 macOS 钥匙串，主输入框的隔离验收需要单独的测试登录用户。本机安装的是国际版 WorkBuddy AI，国内 5.12.3 只有配置和协议测试覆盖。Grok Build 的桌面验证止于托管实例的启动与复用。商业上游的推理表现和账号权益未在这轮测试中测量。
- **WorkBuddy 实测范围。** 早期 Windows 国内版 5.13.1 的反馈覆盖显式目录、模型热加载和普通对话，尚未完整实测工具、图片、PDF、加密推理、并行调用、SSE 中断、密钥加密、锁和恢复。自 3.2.5 起该版也可自动发现，无需为版本号指定目录。其他本地盘的注册表候选与默认安装目录采用相同的激活记录、运行文件和路径核验。

接口实现与可复核的回归样本见 [网关源码与测试](../internal/bridge)、[系统 PDF 解码器](../internal/pdfinput)、[双页 PDF 样本](../internal/bridge/testdata/document-two-pages.pdf) 和 [打包验证](../cmd/build/verify.go)。
