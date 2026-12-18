// Package migrations, SQL migration dosyalarını binary'ye gömer.
package migrations

import "embed"

//go:embed *.sql
var FS embed.FS
