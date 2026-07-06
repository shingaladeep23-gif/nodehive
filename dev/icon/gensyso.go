//go:build ignore

// gensyso writes a Windows resource object (.syso) embedding an application icon
// (from a .ico) and a VS_VERSIONINFO block, with zero external dependencies —
// pure stdlib COFF/.rsrc encoding. The Go linker picks up *_windows_amd64.syso
// automatically for GOOS=windows GOARCH=amd64 builds (and ignores it elsewhere).
//
// Usage: go run dev/icon/gensyso.go <in.ico> <out.syso>
package main

import (
	"bytes"
	"encoding/binary"
	"os"
	"sort"
)

// ---- Windows resource type IDs ----
const (
	rtIcon      = 3
	rtGroupIcon = 14
	rtVersion   = 16
	rtManifest  = 24
	langEN      = 0x0409
)

// appManifest declares asInvoker (never demand admin / dodge the installer
// heuristic), DPI awareness, long-path support, and the supported-OS GUIDs so
// Windows reports the real version to the app. Read-only diagnostic; no admin.
const appManifest = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<assembly xmlns="urn:schemas-microsoft-com:asm.v1" manifestVersion="1.0">
  <assemblyIdentity type="win32" name="NodeHive.HostCompatibility" version="0.1.0.0" processorArchitecture="amd64"/>
  <trustInfo xmlns="urn:schemas-microsoft-com:asm.v3">
    <security><requestedPrivileges>
      <requestedExecutionLevel level="asInvoker" uiAccess="false"/>
    </requestedPrivileges></security>
  </trustInfo>
  <application xmlns="urn:schemas-microsoft-com:asm.v3">
    <windowsSettings>
      <dpiAware xmlns="http://schemas.microsoft.com/SMI/2005/WindowsSettings">true</dpiAware>
      <dpiAwareness xmlns="http://schemas.microsoft.com/SMI/2016/WindowsSettings">PerMonitorV2, PerMonitor</dpiAwareness>
      <longPathAware xmlns="http://schemas.microsoft.com/SMI/2016/WindowsSettings">true</longPathAware>
    </windowsSettings>
  </application>
  <compatibility xmlns="urn:schemas-microsoft-com:compatibility.v1">
    <application>
      <supportedOS Id="{8e0f7a12-bfb3-4fe8-b9a5-48fd50a15a9a}"/>
      <supportedOS Id="{1f676c76-80e1-4239-95bb-83d0f6d0da78}"/>
      <supportedOS Id="{4a2f28e3-53b9-4441-ba9c-d69d4a4a6e38}"/>
      <supportedOS Id="{35138b9a-5d96-4fbd-8e2d-a2440225f93a}"/>
    </application>
  </compatibility>
</assembly>`

func le(b *bytes.Buffer, v interface{}) { binary.Write(b, binary.LittleEndian, v) }

// ---------- .ico parsing ----------

type iconImage struct {
	width, height byte
	colorCount    byte
	planes, bits  uint16
	data          []byte
	id            uint16 // assigned RT_ICON resource id
}

func parseICO(raw []byte) []iconImage {
	n := int(binary.LittleEndian.Uint16(raw[4:6]))
	var imgs []iconImage
	for i := 0; i < n; i++ {
		e := raw[6+16*i : 6+16*i+16]
		size := binary.LittleEndian.Uint32(e[8:12])
		off := binary.LittleEndian.Uint32(e[12:16])
		imgs = append(imgs, iconImage{
			width:      e[0],
			height:     e[1],
			colorCount: e[2],
			planes:     binary.LittleEndian.Uint16(e[4:6]),
			bits:       binary.LittleEndian.Uint16(e[6:8]),
			data:       raw[off : off+size],
			id:         uint16(i + 1),
		})
	}
	return imgs
}

// GRPICONDIR: the RT_GROUP_ICON payload (14-byte entries ending in resource id).
func groupIconData(imgs []iconImage) []byte {
	var b bytes.Buffer
	le(&b, uint16(0))         // reserved
	le(&b, uint16(1))         // type: icon
	le(&b, uint16(len(imgs))) // count
	for _, im := range imgs {
		b.WriteByte(im.width)
		b.WriteByte(im.height)
		b.WriteByte(im.colorCount)
		b.WriteByte(0) // reserved
		le(&b, im.planes)
		le(&b, im.bits)
		le(&b, uint32(len(im.data)))
		le(&b, im.id)
	}
	return b.Bytes()
}

// ---------- VS_VERSIONINFO ----------

// verBlock builds a length-prefixed version node. wType: 0 binary, 1 text.
func verBlock(key string, wType uint16, value []byte, children []byte) []byte {
	var b bytes.Buffer
	le(&b, uint16(0)) // wLength placeholder
	valLen := uint16(len(value))
	if wType == 1 { // text values are counted in WCHARs
		valLen = uint16(len(value) / 2)
	}
	le(&b, valLen)
	le(&b, wType)
	for _, r := range key {
		le(&b, uint16(r))
	}
	le(&b, uint16(0)) // NUL
	pad4(&b)
	b.Write(value)
	pad4(&b)
	b.Write(children)
	out := b.Bytes()
	binary.LittleEndian.PutUint16(out[0:2], uint16(len(out)))
	return out
}

func pad4(b *bytes.Buffer) {
	for b.Len()%4 != 0 {
		b.WriteByte(0)
	}
}

func wstr(s string) []byte {
	var b bytes.Buffer
	for _, r := range s {
		le(&b, uint16(r))
	}
	le(&b, uint16(0))
	return b.Bytes()
}

func versionData() []byte {
	// VS_FIXEDFILEINFO (0.1.0.0)
	var ffi bytes.Buffer
	le(&ffi, uint32(0xFEEF04BD)) // signature
	le(&ffi, uint32(0x00010000)) // strucVersion
	le(&ffi, uint32(0x00000001)) // fileVersion MS = 0.1
	le(&ffi, uint32(0x00000000)) // fileVersion LS = 0.0
	le(&ffi, uint32(0x00000001)) // productVersion MS
	le(&ffi, uint32(0x00000000)) // productVersion LS
	le(&ffi, uint32(0x3f))       // fileFlagsMask
	le(&ffi, uint32(0))          // fileFlags
	le(&ffi, uint32(0x40004))    // fileOS = VOS_NT_WINDOWS32
	le(&ffi, uint32(1))          // fileType = VFT_APP
	le(&ffi, uint32(0))          // fileSubtype
	le(&ffi, uint32(0))          // fileDateMS
	le(&ffi, uint32(0))          // fileDateLS

	strings := []struct{ k, v string }{
		{"CompanyName", "NodeHive"},
		{"FileDescription", "NodeHive Host Compatibility — checks whether this PC can host GPU instances"},
		{"FileVersion", "0.1.0.0"},
		{"InternalName", "nodehive-hostapp"},
		{"LegalCopyright", "© NodeHive"},
		{"OriginalFilename", "nodehive-hostapp.exe"},
		{"ProductName", "NodeHive Host Compatibility"},
		{"ProductVersion", "0.1.0.0"},
	}
	var st bytes.Buffer
	for _, kv := range strings {
		st.Write(verBlock(kv.k, 1, wstr(kv.v), nil))
		pad4(&st)
	}
	stringTable := verBlock("040904B0", 1, nil, st.Bytes()) // lang 0409, charset 04B0
	stringFileInfo := verBlock("StringFileInfo", 1, nil, stringTable)

	var varv bytes.Buffer
	le(&varv, uint16(langEN))
	le(&varv, uint16(0x04B0))
	varBlock := verBlock("Translation", 0, varv.Bytes(), nil)
	varFileInfo := verBlock("VarFileInfo", 1, nil, varBlock)

	var children bytes.Buffer
	children.Write(stringFileInfo)
	pad4(&children)
	children.Write(varFileInfo)

	return verBlock("VS_VERSION_INFO", 0, ffi.Bytes(), children.Bytes())
}

// ---------- COFF .rsrc assembly ----------

type resLeaf struct {
	typeID uint16
	nameID uint16
	data   []byte
	// filled during layout:
	dataOff  int // section-relative offset of the blob
	entryOff int // section-relative offset of this leaf's IMAGE_RESOURCE_DATA_ENTRY
}

func align(n, a int) int { return (n + a - 1) &^ (a - 1) }

func main() {
	if len(os.Args) < 3 {
		panic("usage: gensyso <in.ico> <out.syso>")
	}
	raw, err := os.ReadFile(os.Args[1])
	if err != nil {
		panic(err)
	}
	imgs := parseICO(raw)

	// Assemble the flat leaf list: one RT_ICON per image, one RT_GROUP_ICON, one RT_VERSION.
	var leaves []*resLeaf
	for _, im := range imgs {
		leaves = append(leaves, &resLeaf{rtIcon, im.id, im.data, 0, 0})
	}
	leaves = append(leaves, &resLeaf{rtGroupIcon, 1, groupIconData(imgs), 0, 0})
	leaves = append(leaves, &resLeaf{rtVersion, 1, versionData(), 0, 0})
	leaves = append(leaves, &resLeaf{rtManifest, 1, []byte(appManifest), 0, 0})

	// Group by type (types must be ID-sorted in the level-1 directory).
	typeIDs := []uint16{}
	byType := map[uint16][]*resLeaf{}
	for _, l := range leaves {
		if _, ok := byType[l.typeID]; !ok {
			typeIDs = append(typeIDs, l.typeID)
		}
		byType[l.typeID] = append(byType[l.typeID], l)
	}
	sort.Slice(typeIDs, func(i, j int) bool { return typeIDs[i] < typeIDs[j] })

	const dirHdr = 16
	const dirEnt = 8
	const dataEnt = 16

	// ---- Layout pass: compute section-relative offsets ----
	// 1) directories: L1, then per type an L2, then per leaf an L3.
	off := 0
	l1Off := off
	off += dirHdr + len(typeIDs)*dirEnt
	l2Off := map[uint16]int{}
	l3Off := map[*resLeaf]int{}
	for _, t := range typeIDs {
		l2Off[t] = off
		off += dirHdr + len(byType[t])*dirEnt
	}
	for _, t := range typeIDs {
		for _, l := range byType[t] {
			l3Off[l] = off
			off += dirHdr + 1*dirEnt // single language entry
		}
	}
	// 2) data entries
	for _, t := range typeIDs {
		for _, l := range byType[t] {
			l.entryOff = off
			off += dataEnt
		}
	}
	// 3) blobs (4-byte aligned)
	for _, t := range typeIDs {
		for _, l := range byType[t] {
			off = align(off, 4)
			l.dataOff = off
			off += len(l.data)
		}
	}
	sectionSize := off

	// ---- Emit .rsrc bytes ----
	rsrc := make([]byte, sectionSize)
	putDirHdr := func(at, nEntries int) {
		// characteristics(4)=0, timestamp(4)=0, ver(4)=0, named=0, id=nEntries
		binary.LittleEndian.PutUint16(rsrc[at+12:], 0)
		binary.LittleEndian.PutUint16(rsrc[at+14:], uint16(nEntries))
	}
	putIDEntry := func(at int, id uint16, childOff int, isDir bool) {
		binary.LittleEndian.PutUint32(rsrc[at:], uint32(id))
		v := uint32(childOff)
		if isDir {
			v |= 0x80000000
		}
		binary.LittleEndian.PutUint32(rsrc[at+4:], v)
	}

	// L1
	putDirHdr(l1Off, len(typeIDs))
	p := l1Off + dirHdr
	for _, t := range typeIDs {
		putIDEntry(p, t, l2Off[t], true)
		p += dirEnt
	}
	// L2 per type
	for _, t := range typeIDs {
		putDirHdr(l2Off[t], len(byType[t]))
		p := l2Off[t] + dirHdr
		for _, l := range byType[t] {
			putIDEntry(p, l.nameID, l3Off[l], true)
			p += dirEnt
		}
	}
	// L3 per leaf (one language entry → points at the data entry, leaf not dir)
	for _, t := range typeIDs {
		for _, l := range byType[t] {
			putDirHdr(l3Off[l], 1)
			putIDEntry(l3Off[l]+dirHdr, langEN, l.entryOff, false)
		}
	}
	// Data entries: OffsetToData(4, needs reloc), Size(4), CodePage(4)=0, Reserved(4)=0
	var relocFields []int // section-relative offsets of OffsetToData fields
	for _, t := range typeIDs {
		for _, l := range byType[t] {
			binary.LittleEndian.PutUint32(rsrc[l.entryOff:], uint32(l.dataOff)) // addend; reloc adds section RVA
			binary.LittleEndian.PutUint32(rsrc[l.entryOff+4:], uint32(len(l.data)))
			relocFields = append(relocFields, l.entryOff)
		}
	}
	// Blobs
	for _, t := range typeIDs {
		for _, l := range byType[t] {
			copy(rsrc[l.dataOff:], l.data)
		}
	}

	// ---- COFF object wrapper ----
	const (
		machineAMD64 = 0x8664
		scnData      = 0x00000040 // CNT_INITIALIZED_DATA
		scnRead      = 0x40000000 // MEM_READ
		relAddr32NB  = 0x0003     // IMAGE_REL_AMD64_ADDR32NB
		symStatic    = 3
	)
	numReloc := len(relocFields)
	headerSize := 20 + 40
	ptrRaw := headerSize
	ptrReloc := ptrRaw + len(rsrc)
	ptrSym := ptrReloc + numReloc*10

	var out bytes.Buffer
	// File header
	le(&out, uint16(machineAMD64))
	le(&out, uint16(1))      // NumberOfSections
	le(&out, uint32(0))      // TimeDateStamp
	le(&out, uint32(ptrSym)) // PointerToSymbolTable
	le(&out, uint32(2))      // NumberOfSymbols (section symbol + aux)
	le(&out, uint16(0))      // SizeOfOptionalHeader
	le(&out, uint16(0))      // Characteristics
	// Section header ".rsrc"
	out.Write([]byte{'.', 'r', 's', 'r', 'c', 0, 0, 0})
	le(&out, uint32(0))         // VirtualSize
	le(&out, uint32(0))         // VirtualAddress
	le(&out, uint32(len(rsrc))) // SizeOfRawData
	le(&out, uint32(ptrRaw))    // PointerToRawData
	le(&out, uint32(ptrReloc))  // PointerToRelocations
	le(&out, uint32(0))         // PointerToLinenumbers
	le(&out, uint16(numReloc))  // NumberOfRelocations
	le(&out, uint16(0))         // NumberOfLinenumbers
	le(&out, uint32(scnData|scnRead))
	// Raw data
	out.Write(rsrc)
	// Relocations (10 bytes each): VirtualAddress, SymbolTableIndex(=0 section sym), Type
	for _, fo := range relocFields {
		le(&out, uint32(fo))
		le(&out, uint32(0))
		le(&out, uint16(relAddr32NB))
	}
	// Symbol table: section symbol + its aux record
	out.Write([]byte{'.', 'r', 's', 'r', 'c', 0, 0, 0}) // name
	le(&out, uint32(0))                                 // Value
	le(&out, uint16(1))                                 // SectionNumber (1-based)
	le(&out, uint16(0))                                 // Type
	out.WriteByte(symStatic)                            // StorageClass = STATIC
	out.WriteByte(1)                                    // NumberOfAuxSymbols
	// Aux section symbol (18 bytes)
	le(&out, uint32(len(rsrc))) // Length
	le(&out, uint16(numReloc))  // NumberOfRelocations
	le(&out, uint16(0))         // NumberOfLinenumbers
	le(&out, uint32(0))         // CheckSum
	le(&out, uint16(0))         // Number (section)
	out.WriteByte(0)            // Selection
	out.Write([]byte{0, 0, 0})  // unused
	// String table: size field only (4 = empty)
	le(&out, uint32(4))

	if err := os.WriteFile(os.Args[2], out.Bytes(), 0o644); err != nil {
		panic(err)
	}
	println("wrote", os.Args[2], out.Len(), "bytes;", numReloc, "resources")
}
