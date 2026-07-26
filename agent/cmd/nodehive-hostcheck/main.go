// nodehive-hostcheck is the M4A compatibility check: it runs the gpudetect
// collector + readiness evaluation on the current Windows host and reports
// whether it can serve the NodeHive product (a whole, dedicated GPU via Hyper-V
// DDA), with the exact blockers and how each is fixed.
//
// Two output modes over the SAME verdict:
//   - default: human-readable text (for a host reading it in a console).
//   - --json:  the shared hostreport.View, which the Electron desktop app embeds
//     as its "Run compatibility check" engine.
//
// Exit: READY=0, NEEDS_SETUP=2, REJECT=3, error=1.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"time"

	"nodehive/agent/internal/gpudetect"
	"nodehive/agent/internal/hostreport"
)

// version is stamped at build time: -ldflags "-X main.version=$(git describe)".
var version = "dev"

func main() {
	jsonOut := flag.Bool("json", false, "print the machine-readable hostreport.View and exit")
	showVersion := flag.Bool("version", false, "print version and exit")
	flag.Parse()

	if *showVersion {
		fmt.Println(version)
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	if *jsonOut {
		v := hostreport.Run(ctx)
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(v)
		os.Exit(hostreport.ExitCode(v.Verdict))
	}

	h, err := gpudetect.Collect(ctx)
	if err != nil {
		fmt.Fprintln(os.Stderr, "hostcheck: collect failed:", err)
		os.Exit(1)
	}
	r := gpudetect.Evaluate(h)

	fmt.Println("NodeHive Host Compatibility Check")
	fmt.Println("=================================")
	fmt.Printf("Edition          : %s\n", h.Edition)
	fmt.Printf("Hyper-V capable  : %v\n", h.HyperVCapable)
	fmt.Printf("Hyper-V enabled  : %v\n", h.HyperVEnabled)
	fmt.Printf("Virtualization   : %v\n", h.VirtFirmwareEnabled)
	if h.IOMMUKnown {
		fmt.Printf("IOMMU active     : %v\n", h.IOMMUActive)
	} else {
		fmt.Printf("IOMMU active     : unknown (enable Hyper-V to verify)\n")
	}
	fmt.Println("\nGPUs:")
	if len(h.Adapters) == 0 {
		fmt.Println("  (none detected)")
	}
	for _, a := range h.Adapters {
		kind := "discrete"
		if a.Integrated {
			kind = "integrated"
		}
		fmt.Printf("  - %s [%s] %s  vram=%dMB driver=%s cuda=%s dda_assignable=%v (%s)\n",
			a.Model, a.Vendor, a.Brand, a.DedicatedVRAMMB, a.DriverVersion, a.CUDAVersion, a.DDAAssignable, kind)
	}

	fmt.Printf("\nVERDICT: %s\n", r.Verdict)
	if len(r.Blockers) > 0 {
		fmt.Println("\nHow to get this machine ready:")
		for i, b := range r.Blockers {
			fmt.Printf("  %d. [%s] (%s) %s\n", i+1, b.Code, b.Fix, b.Detail)
			for _, s := range b.Steps {
				fmt.Printf("       - %s\n", s)
			}
		}
	}
	if len(r.Notes) > 0 {
		fmt.Println("Notes:")
		for _, n := range r.Notes {
			fmt.Printf("  - %s\n", n)
		}
	}

	os.Exit(hostreport.ExitCode(r.Verdict))
}
