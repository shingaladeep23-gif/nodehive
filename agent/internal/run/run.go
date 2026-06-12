// Package run is the single shell-out seam (D3: the agent shells out to
// virsh/qemu-img/cloud-localds/nft/wg — no libvirt API bindings in V1).
// Tests substitute Fake; production uses Exec.
package run

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"strings"
)

// Runner executes a command, returning trimmed stdout and the stderr tail.
type Runner func(ctx context.Context, name string, args ...string) (stdout, stderr string, err error)

// StdinRunner additionally feeds stdin (atomic `nft -f -` rulesets — R-20
// forbids any on-disk rule file, even transiently).
type StdinRunner func(ctx context.Context, stdin, name string, args ...string) (stdout, stderr string, err error)

const stderrTail = 4 << 10 // 4 KB stderr tail rides error reports (§3.1.4)

// Exec is the production runner.
func Exec(ctx context.Context, name string, args ...string) (string, string, error) {
	return ExecStdin(ctx, "", name, args...)
}

// ExecStdin is the production stdin runner.
func ExecStdin(ctx context.Context, stdin, name string, args ...string) (string, string, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	if stdin != "" {
		cmd.Stdin = strings.NewReader(stdin)
	}
	var out, errb bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errb
	err := cmd.Run()
	se := errb.String()
	if len(se) > stderrTail {
		se = se[len(se)-stderrTail:]
	}
	if err != nil {
		err = fmt.Errorf("%s %s: %w: %s", name, strings.Join(args, " "), err, strings.TrimSpace(se))
	}
	return strings.TrimSpace(out.String()), se, err
}
