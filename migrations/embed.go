package migrations

import "embed"

// FS embeds versioned SQL migration files so the API binary can run
// idempotent schema migrations without external CLI dependencies.
//
//go:embed *.up.sql
var FS embed.FS
