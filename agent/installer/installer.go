// Package installer holds the host-installer artifacts. base.nft is embedded so
// its security invariants can be unit-tested (basenft_test.go) and so a single
// source of truth backs both the on-disk file and any future tooling.
package installer

import _ "embed"

// BaseNFT is the verbatim inet nodehive_base ruleset (UNIFIED_DESIGN §5.5),
// installer-written to /etc/nodehive/base.nft and agent-audited (F-HA-2).
//
//go:embed base.nft
var BaseNFT string
