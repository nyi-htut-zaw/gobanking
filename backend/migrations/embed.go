package migrations

import "embed"

// FS embeds all SQL migration files so binaries and test suites can execute migrations
// deterministically regardless of working directory.
//
//go:embed *.sql
var FS embed.FS
