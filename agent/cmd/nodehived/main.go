// nodehived — the NodeHive host agent (§2.3). One Go binary, outbound-only
// HTTPS long-poll; hosts accept NO inbound, ever. Runs as root under systemd
// on Linux and as a LocalSystem Windows Service since M4A-1; the OS entries
// live in agent_linux.go / agent_windows.go behind build tags.
package main

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"log"
	"os"
)

var agentVersion = "dev" // -ldflags "-X main.agentVersion=$(git describe)"

func main() {
	// `--version` is answered before any platform/service dispatch so the desktop
	// app (and scripts) can read the engine version without side effects.
	if len(os.Args) == 2 && (os.Args[1] == "--version" || os.Args[1] == "-version" || os.Args[1] == "version") {
		fmt.Println(agentVersion)
		return
	}
	platformMain()
}

// selfSHA256 hashes the agent's own binary (attestation input). Empty string on
// error: the report then honestly carries no hash rather than a fake one.
func selfSHA256() string {
	exe, err := os.Executable()
	if err != nil {
		log.Printf("nodehived: self-hash: %v", err)
		return ""
	}
	f, err := os.Open(exe)
	if err != nil {
		log.Printf("nodehived: self-hash: %v", err)
		return ""
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		log.Printf("nodehived: self-hash: %v", err)
		return ""
	}
	return hex.EncodeToString(h.Sum(nil))
}
