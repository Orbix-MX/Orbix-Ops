package migrations

import "embed"

// FS embeds all SQL migration files into the daemon binary.
//
//go:embed *.sql
var FS embed.FS
