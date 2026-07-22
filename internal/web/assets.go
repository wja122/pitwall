package web

import "embed"

// Embedded so the deployed binary is fully self-contained — no separate
// `web/` directory has to be copied alongside it on the Pi. This is a
// Go-specific copy of templates/static (see internal/web/templates,
// internal/web/static); the originals at the repo root keep serving the
// still-running Python app until GO_PORT.md's Step 15 cutover.
//
//go:embed templates/*.html
var templatesFS embed.FS

//go:embed static
var staticFS embed.FS
