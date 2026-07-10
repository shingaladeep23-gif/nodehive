package hostprep

// firmwareScript builds the cross-vendor PowerShell that flips one UEFI setting
// (setting = "iommu" | "virtualization") through whichever OEM BIOS-settings
// WMI interface is present. Pure string builder so the exact commands are
// unit-tested; apply_windows.go runs it. Prints NODEHIVE_FW_FAIL on failure so
// the Go caller can distinguish a real failure from benign "not this vendor".
//
// Setting-name matching is fuzzy because names differ per model:
//
//	Dell (root\dcim\sysman): "VtForDirectIo" / "Virtualization"
//	HP (root\HP\InstrumentedBIOS): "Virtualization Technology for Directed I/O (VTd)" / "Virtualization Technology (VTx)"
//	Lenovo (root\wmi): "VTdFeature" / "VirtualizationTechnology", commit via Lenovo_SaveBiosSettings
func firmwareScript(setting string) string {
	var match string
	switch setting {
	case "iommu":
		match = `'(vtd|vt for direct|direct io|iommu|amd-vi)'`
	default: // virtualization
		match = `'(virtualization technology|vt-x|\bsvm\b|virtualization)'`
	}

	return `
$ErrorActionPreference = 'Stop'
$pat = ` + match + `
$done = $false

# --- Lenovo (root\wmi) ---
try {
  $items = Get-CimInstance -Namespace root\wmi -ClassName Lenovo_BiosSetting -ErrorAction Stop
  foreach ($i in $items) {
    $name = ($i.CurrentSetting -split ',')[0]
    if ($name -match $pat) {
      $set = Get-CimInstance -Namespace root\wmi -ClassName Lenovo_SetBiosSetting
      Invoke-CimMethod -InputObject $set -MethodName SetBiosSetting -Arguments @{parameter="$name,Enable"} | Out-Null
      $save = Get-CimInstance -Namespace root\wmi -ClassName Lenovo_SaveBiosSettings
      Invoke-CimMethod -InputObject $save -MethodName SaveBiosSettings -Arguments @{parameter=""} | Out-Null
      Write-Output "NODEHIVE_FW_OK Lenovo $name"; $done = $true; break
    }
  }
} catch {}

# --- HP (root\HP\InstrumentedBIOS) ---
if (-not $done) {
  try {
    $enum = Get-CimInstance -Namespace root\hp\InstrumentedBIOS -ClassName HP_BIOSEnumeration -ErrorAction Stop
    foreach ($e in $enum) {
      if ($e.Name -match $pat) {
        $iface = Get-CimInstance -Namespace root\hp\InstrumentedBIOS -ClassName HP_BIOSSettingInterface
        Invoke-CimMethod -InputObject $iface -MethodName SetBIOSSetting -Arguments @{Name=$e.Name; Value="Enable"} | Out-Null
        Write-Output "NODEHIVE_FW_OK HP $($e.Name)"; $done = $true; break
      }
    }
  } catch {}
}

# --- Dell (DellBIOSProvider module) ---
if (-not $done) {
  try {
    Import-Module DellBIOSProvider -ErrorAction Stop
    $target = if ($pat -match 'vtd|direct') { 'VtForDirectIo' } else { 'Virtualization' }
    Set-Item -Path "DellSmbios:\VirtualizationSupport\$target" -Value Enabled -ErrorAction Stop
    Write-Output "NODEHIVE_FW_OK Dell $target"; $done = $true
  } catch {}
}

if (-not $done) { Write-Output "NODEHIVE_FW_FAIL no OEM BIOS interface matched setting" }
`
}
