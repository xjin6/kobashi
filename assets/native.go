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

//go:embed grok.png
var Grok []byte

//go:embed native-messages.json
var NativeMessages []byte
