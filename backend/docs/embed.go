package docs

import "embed"

//go:embed openapi.json swagger.html
var Assets embed.FS
