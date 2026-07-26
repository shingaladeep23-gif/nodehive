// Package wincmd is the pure, OS-agnostic rendering seam for the Windows host
// backends (hvshim + winnet, M4A-2). It turns a structured command — a
// PowerShell cmdlet or a native tool like netsh — into the exact argv handed to
// run.Runner, and owns the one-and-only copy of the Windows/PowerShell quoting
// rules.
//
// It carries no //go:build tag on purpose: the command *content* (the part most
// likely to be wrong and most painful to debug on a headless LocalSystem
// service) is unit-tested on any OS, exactly like the Linux nft and virsh
// builders are. The thin //go:build windows exec layer that ships later only has
// to feed Argv() to powershell.exe / the tool — it adds no new string logic.
package wincmd

import "strings"

// Cmd is one command in a backend's lifecycle sequence: a PowerShell cmdlet
// (the default), a native executable (Native), or a verbatim statement (Raw).
type Cmd struct {
	// Tool is a PowerShell cmdlet ("New-VM") or, when Native, an executable
	// ("netsh"). Empty for a Raw statement.
	Tool string
	Args []string
	// Native marks a non-PowerShell executable the exec layer runs directly: its
	// args become process argv (quoted by the OS), never a PowerShell -Command.
	Native bool
	// raw is a verbatim PowerShell statement for the few pipelines / $-expressions
	// that don't fit Tool+Args (e.g. (Get-VM …).State). Rendered as written — the
	// builder owns its quoting, so Quote() is exported for that use.
	raw string
}

// PS builds a PowerShell cmdlet invocation.
func PS(cmdlet string, args ...string) Cmd { return Cmd{Tool: cmdlet, Args: args} }

// Exe builds a direct-exec native command (netsh, wireguard.exe, …).
func Exe(tool string, args ...string) Cmd { return Cmd{Tool: tool, Args: args, Native: true} }

// Raw builds a verbatim PowerShell statement. Use sparingly — only where a
// pipeline or variable can't be expressed as a cmdlet + args (those lose the
// tested quoting below). Interpolate untrusted values with Quote().
func Raw(statement string) Cmd { return Cmd{raw: statement} }

// Statement renders the single-line invocation as it appears inside
// `powershell -Command` (for a Native tool, a faithful human-readable form).
// This is the golden-testable surface.
func (c Cmd) Statement() string {
	if c.raw != "" {
		return c.raw
	}
	parts := make([]string, 0, len(c.Args)+1)
	parts = append(parts, c.Tool)
	for _, a := range c.Args {
		if needsQuote(a) {
			a = Quote(a)
		}
		parts = append(parts, a)
	}
	return strings.Join(parts, " ")
}

// Argv is what the //go:build windows exec layer hands run.Runner: native tools
// run directly (the OS quotes their argv); cmdlets and Raw statements run inside
// one `powershell -Command`, where the Statement()-level quoting applies.
func (c Cmd) Argv() (name string, args []string) {
	if c.Native {
		return c.Tool, c.Args
	}
	return "powershell", []string{"-NoProfile", "-NonInteractive", "-Command", c.Statement()}
}

// Statements renders a whole sequence (for logging + golden tests).
func Statements(cmds []Cmd) []string {
	out := make([]string, len(cmds))
	for i, c := range cmds {
		out[i] = c.Statement()
	}
	return out
}

// Quote wraps s in a PowerShell single-quoted literal (fully literal; the only
// escape is a doubled single quote). Exported so Raw builders can interpolate
// safely.
func Quote(s string) string { return "'" + strings.ReplaceAll(s, "'", "''") + "'" }

// needsQuote reports whether a PowerShell token must be single-quoted.
// Parameter names/switches (leading '-') and $-expressions ($true/$false) pass
// through untouched; anything with whitespace or a PowerShell metacharacter —
// spaces in a path, the '(' ')' '#' of a DDA LocationPath — gets quoted.
func needsQuote(s string) bool {
	if s == "" {
		return true
	}
	if strings.HasPrefix(s, "-") || strings.HasPrefix(s, "$") {
		return false
	}
	return strings.ContainsAny(s, " \t\r\n()[]{}#;,'\"`$&|<>@")
}
