package main

import (
	"strings"
	"testing"
	"nodehive/gateway/internal/gwapply"
)

func TestBuildNftBatch(t *testing.T) {
	ruleset := gwapply.NftRuleset("wg0", nil)
	batch := buildNftBatch(ruleset)
	
	expectedAdd := "add table inet " + gwapply.NftTable + "\n"
	expectedFlush := "flush table inet " + gwapply.NftTable + "\n"
	
	if !strings.HasPrefix(batch, expectedAdd+expectedFlush) {
		t.Fatalf("batch does not start with correct add/flush commands for %q, got:\n%s", gwapply.NftTable, batch)
	}
	
	if !strings.Contains(batch, ruleset) {
		t.Fatal("batch does not contain ruleset")
	}
}
