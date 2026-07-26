; NodeHive Host — NSIS installer customizations (auto-included by electron-builder).
;
; The per-machine install runs elevated, so here — once — we create the shared
; state directory the agent service (LocalSystem) and the app (asInvoker user)
; both use, and grant the local Users group Modify on it. That lets enrollment
; write %ProgramData%\NodeHive\agent.yaml WITHOUT its own UAC prompt, while the
; LocalSystem service can always read it. The sensitive agent token stored there
; is DPAPI machine-scoped regardless (see winstore.go), so this ACL is safe.

!macro customInstall
  ExpandEnvStrings $0 "%ProgramData%"
  CreateDirectory "$0\NodeHive"
  ; *S-1-5-32-545 = the well-known BUILTIN\Users group (locale-independent).
  ; (OI)(CI) => inherited by files + subdirs; M => Modify; /T => apply to existing.
  nsExec::ExecToLog 'icacls "$0\NodeHive" /grant "*S-1-5-32-545:(OI)(CI)M" /T'
!macroend

!macro customUnInstall
  ; Intentionally leave %ProgramData%\NodeHive in place so a reinstall keeps the
  ; host identity + settings (parallels deleteAppDataOnUninstall: false). The
  ; agent service is removed by the app's uninstall action separately.
!macroend
