# Third-party notices

## CC Switch

Kobashi's Antigravity Enterprise Gateway configuration/model metadata and
`@effort` / display-name conventions are adapted from the MIT-licensed CC Switch
project, particularly `src-tauri/src/live/project/agy.rs` and
`src-tauri/src/proxy/providers/agy.rs` at commit
`6e02dfff0a4772196b0be39364c48967f9dd7cdc`. WorkBuddy's additive
`models.json` ownership, conflict and allow-list update algorithm is adapted
from `src-tauri/src/workbuddy_config.rs`; the WorkBuddy Responses façade for
Chat-only Neon models is adapted from `transform_codex_chat.rs`,
`streaming_codex_chat.rs` and `codex_chat_history.rs`, all at commit
`4dc4bdc636a186b5ff8287674cea2f28a78162ae`:

https://github.com/farion1231/cc-switch

The native Chat route follows CC Switch's same-protocol forwarding and effort
selection. Copilot model discovery, gateway authentication, tool-name
compatibility, optional Go GenAI translation, profile ownership and native UI
integration are implemented for Kobashi. CC Switch does not supply or verify
Kobashi's complete client integration, account-scoped Copilot catalog,
WorkBuddy AI 5.12.3 configuration lifecycle, or real-account acceptance.

## Codex menu icon

`assets/codex-menu.png` is the Codex mark supplied for the native status menus,
downloaded from:

https://logo-teka.com/wp-content/uploads/2026/10/codex-logo-300x300.png

OpenAI, Codex and their marks are the property of OpenAI. This provenance notice
does not imply endorsement or transfer any trademark rights.

## WorkBuddy and Microsoft icons

The following fixed assets come from the MIT-licensed LobeHub
`@lobehub/icons-static-png` package version 2.13.0:

- `assets/workbuddy.png` from `dark/workbuddy-color.png`, SHA-256
  `457e38549501909975f71430cfba26953e3eed1b4a0e8e44075b6262ccb61ce8`
- `assets/workbuddy-menu.png` from `dark/workbuddy.png`, SHA-256
  `f13dba04a7e75d4a891787f510ea562db030727c39bcdd6d1d2c035e6626b3e0`
- MAI model metadata references the fixed `dark/microsoft-color.png` URL from
  version 2.13.0, whose SHA-256 is
  `24e4d6941f867805df0c756d2aac13ac43b4a338bb234a30eeba607c70a52b8a`

https://www.jsdelivr.com/package/npm/@lobehub/icons-static-png

WorkBuddy, Tencent, Microsoft and their marks and artwork remain the property of
their respective owners. These assets identify supported clients/models; this
provenance notice does not imply endorsement or transfer any trademark rights.

## Antigravity icon

`assets/antigravity.svg` is the LobeHub Antigravity icon distributed in CC Switch's
`src/icons/extracted/antigravity.svg`; `assets/antigravity.png` is a rasterization
for the native renderers. Lobe Icons is MIT licensed:

https://github.com/lobehub/lobe-icons

Copyright (c) 2023 LobeHub

The following MIT terms apply to CC Switch and LobeHub code/assets only. They do
not license the Codex, WorkBuddy, Tencent or Microsoft marks. Product names and
marks remain the property of their respective owners.

MIT License

Copyright (c) 2025 Jason Young
Copyright (c) 2023 LobeHub

Permission is hereby granted, free of charge, to any person obtaining a copy
of this software and associated documentation files (the "Software"), to deal
in the Software without restriction, including without limitation the rights
to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
copies of the Software, and to permit persons to whom the Software is
furnished to do so, subject to the following conditions:

The above copyright notice and this permission notice shall be included in all
copies or substantial portions of the Software.

THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN THE
SOFTWARE.

## go-toml v2.4.3

https://github.com/pelletier/go-toml/tree/v2.4.3

The MIT License (MIT)

go-toml v2
Copyright (c) 2021 - 2023 Thomas Pelletier

Permission is hereby granted, free of charge, to any person obtaining a copy
of this software and associated documentation files (the "Software"), to deal
in the Software without restriction, including without limitation the rights
to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
copies of the Software, and to permit persons to whom the Software is
furnished to do so, subject to the following conditions:

The above copyright notice and this permission notice shall be included in all
copies or substantial portions of the Software.

THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN THE
SOFTWARE.
