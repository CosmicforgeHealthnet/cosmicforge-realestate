// Package migrations embeds the canonical database migration chain.
package migrations

import "embed"

// FS contains the canonical migrations. Origin histories are separate.
//
//go:embed *.sql
var FS embed.FS
