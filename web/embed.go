// Package web embeds the built points dashboard (dist/, made by `bun run build`) into cmd/dashboard.
// dist/.gitkeep keeps the folder in git so the embed compiles before the first build; the image
// builds the app first (Dockerfile stage web).
package web

import "embed"

//go:embed all:dist
var Dist embed.FS
