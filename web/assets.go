// Package assets embeds the same templates and static files used by Flask.
package assets

import "embed"

//go:embed templates/*.html static/*
var Files embed.FS
