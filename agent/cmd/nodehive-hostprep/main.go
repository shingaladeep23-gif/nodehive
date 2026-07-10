// nodehive-hostprep is the consented host auto-provisioner CLI (ceilings-to-yes
// C2/C3/C4/C5/C6): it detects what a machine needs to serve a whole-GPU
// instance and — with the host's explicit permission — performs the setup
// itself (enable Hyper-V, apply the GeForce-DDA unlock, flip IOMMU on OEM
// firmware, configure vfio on Linux) instead of leaving it to the human.
//
// Default run PREVIEWS the plan and changes nothing. `--apply --i-consent`
// performs every automatable action after printing exactly what each changes;
// guided steps (paid OS upgrade, firmware on non-OEM boards) are always shown,
// never performed. `--revert --i-consent` returns the machine to the host.
//
// This is the engine the M4A-4 desktop app embeds behind an "Allow NodeHive to
// prepare this PC" toggle. Exit: ready/all-applied=0, needs-guided-steps=2,
// reject=3, error=1.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"time"

	"nodehive/agent/internal/gpudetect"
	"nodehive/agent/internal/hostprep"
)

func main() {
	apply := flag.Bool("apply", false, "perform the automatable actions (requires --i-consent)")
	revert := flag.Bool("revert", false, "undo NodeHive host changes, returning the GPU to the host (requires --i-consent)")
	consent := flag.Bool("i-consent", false, "explicit host consent to modify this machine")
	flag.Parse()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()

	if *revert {
		if !*consent {
			fmt.Fprintln(os.Stderr, "hostprep: --revert needs --i-consent")
			os.Exit(1)
		}
		if err := revertHost(ctx); err != nil {
			fmt.Fprintln(os.Stderr, "hostprep: revert:", err)
			os.Exit(1)
		}
		fmt.Println("Reverted NodeHive host changes. Reboot to return the GPU to the host.")
		return
	}

	h, err := gpudetect.Collect(ctx)
	if err != nil {
		fmt.Fprintln(os.Stderr, "hostprep: detect failed:", err)
		os.Exit(1)
	}
	r := gpudetect.Evaluate(h)
	plan := buildPlan(r, facts(h))

	fmt.Println("NodeHive host preparation")
	fmt.Println("=========================")
	fmt.Printf("Verdict: %s   (%d of %d steps NodeHive can do for you)\n\n",
		r.Verdict, hostprep.AutomatableCount(plan), len(plan))

	for i, a := range plan {
		tag := "GUIDED (you do this)"
		if a.Automatable {
			tag = "AUTOMATIC (NodeHive does this)"
		}
		fmt.Printf("%d. %s  [%s]\n", i+1, a.Title, tag)
		if a.Preview != "" {
			fmt.Printf("     what changes: %s\n", a.Preview)
		}
		if a.NeedsReboot {
			fmt.Printf("     requires a restart\n")
		}
		for _, s := range a.Manual {
			fmt.Printf("       - %s\n", s)
		}
	}

	if r.Verdict == gpudetect.Reject {
		fmt.Println("\nThis machine cannot host GPU instances (no GPU to dedicate).")
		os.Exit(3)
	}

	if !*apply {
		fmt.Println("\nThis was a preview — nothing was changed.")
		fmt.Println("Run with  --apply --i-consent  to let NodeHive perform the AUTOMATIC steps.")
		exitFor(r.Verdict)
	}
	if !*consent {
		fmt.Fprintln(os.Stderr, "\nhostprep: --apply needs --i-consent (explicit permission to modify this machine)")
		os.Exit(1)
	}

	fmt.Println("\nApplying automatic steps (with your consent)…")
	var guidedLeft, rebootNeeded bool
	for _, a := range plan {
		if !a.Automatable {
			guidedLeft = true
			continue
		}
		fmt.Printf("  → %s … ", a.Title)
		if err := hostprep.Apply(ctx, a); err != nil {
			fmt.Println("FAILED")
			fmt.Fprintf(os.Stderr, "     %v\n", err)
			os.Exit(1)
		}
		fmt.Println("done")
		rebootNeeded = rebootNeeded || a.NeedsReboot
	}
	if rebootNeeded {
		fmt.Println("\nRestart this machine to apply the changes, then run this check again.")
	}
	if guidedLeft {
		fmt.Println("Some steps need you (shown as GUIDED above) — NodeHive can't do those safely.")
		os.Exit(2)
	}
	fmt.Println("All automatic steps applied.")
}

func exitFor(v gpudetect.Verdict) {
	switch v {
	case gpudetect.Ready:
		os.Exit(0)
	case gpudetect.NeedsSetup:
		os.Exit(2)
	default:
		os.Exit(3)
	}
}
