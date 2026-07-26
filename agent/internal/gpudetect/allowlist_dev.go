//go:build dev_allowlist

package gpudetect

import "strings"

// devAllowedGeForceHosts is a TESTING-ONLY allowlist of specific physical machines
// (keyed by SMBIOS system UUID, upper-cased) whose consumer GeForce is treated as
// serve-ready even though the model is not in general support. This is NOT product
// policy (that is GeForceDDASupported, which stays false) — it is a single-machine
// exception so the founder can exercise the full flow on one known dev laptop. Each
// entry is one physical board; adding a model here would NOT widen it to other units.
// Do not add production hosts. Remove entries when the dev machine is retired.
//
// This file (and therefore the whole allowlist) is compiled ONLY under the
// `dev_allowlist` build tag. The default production build links the inert stub in
// allowlist_prod.go instead, so this backdoor is physically absent from release
// binaries — build with `go build -tags dev_allowlist ./...` to include it.
var devAllowedGeForceHosts = map[string]bool{
	// ASUS TUF FX705DD — founder dev laptop (GTX 1050). Testing only.
	"A3D46F46-2414-574A-B24C-A676790F0DFA": true,
}

// devHostAllowsGeForce reports whether this exact machine is on the testing
// allowlist. Match is case/space-insensitive on the SMBIOS UUID.
func devHostAllowsGeForce(machineID string) bool {
	id := strings.ToUpper(strings.TrimSpace(machineID))
	return id != "" && devAllowedGeForceHosts[id]
}
