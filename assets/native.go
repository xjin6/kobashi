package assets

import _ "embed"

//go:embed kobashi-icon.ico
var Icon []byte

//go:embed kobashi-icon.png
var Artwork []byte

//go:embed github.png
var GitHub []byte

//go:embed claude.png
var Claude []byte

//go:embed codex.png
var Codex []byte

//go:embed codex-menu.png
var CodexMenu []byte

//go:embed grok.png
var Grok []byte

//go:embed antigravity.png
var Antigravity []byte

//go:embed workbuddy.png
var WorkBuddy []byte

//go:embed workbuddy-menu.png
var WorkBuddyMenu []byte

//go:embed third-party-notices.txt
var ThirdPartyNotices []byte

//go:embed native-messages.json
var NativeMessages []byte

// White alpha templates rasterized from the established ui.html SVG paths.
// The native renderers apply their own foreground tint without a SVG engine.
//
//go:embed theme-sun.png
var ThemeSun []byte

//go:embed theme-moon.png
var ThemeMoon []byte
