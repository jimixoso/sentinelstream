package scorer

import _ "embed"

// SchemaSQL is applied idempotently by cmd/scorer/main.go on startup - see
// schema.sql's header comment for why there's no separate migration tool
// in the hackathon cut.
//
//go:embed schema.sql
var SchemaSQL string
