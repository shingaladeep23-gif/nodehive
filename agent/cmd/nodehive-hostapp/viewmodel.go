package main

import (
	"context"

	"nodehive/agent/internal/hostreport"
)

// view / runCheck are kept as local aliases over the shared hostreport package
// so the rest of this command (and the embedded UI) is untouched, while the JSON
// shape now has exactly one definition — shared with `nodehive-hostcheck --json`
// and the Electron desktop app.
type view = hostreport.View

func runCheck(ctx context.Context) view { return hostreport.Run(ctx) }
