//go:build !dev_allowlist

package gpudetect

// Production build: there is NO dev testing allowlist compiled in. This inert stub
// is the default; the single-machine GeForce exception lives only in allowlist_dev.go
// (built under `-tags dev_allowlist`), so a testing backdoor can never ship in a
// release binary. Consumer-GeForce serve-readiness in production is governed solely
// by GeForceDDASupported plus real DDA-assignability — never a machine allowlist.
func devHostAllowsGeForce(string) bool { return false }
