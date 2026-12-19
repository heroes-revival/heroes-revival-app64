package main

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"unicode/utf16"
)

// Junctions exercise os.Root's reparse-point handling even without SeCreateSymbolicLinkPrivilege.
func TestLibcJunction(t *testing.T) {
	c := testLibcCPU(t)
	outside := t.TempDir()
	link := filepath.Join(Root, "junction")
	if err := os.Mkdir(link, 0700); err != nil {
		t.Fatal(err)
	}
	p, err := syscall.UTF16PtrFromString(link)
	if err != nil {
		t.Fatal(err)
	}
	h, err := syscall.CreateFile(p, syscall.GENERIC_WRITE, 0, nil, syscall.OPEN_EXISTING, syscall.FILE_FLAG_OPEN_REPARSE_POINT|syscall.FILE_FLAG_BACKUP_SEMANTICS, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if h != syscall.InvalidHandle {
			syscall.CloseHandle(h)
		}
	}()
	target := utf16.Encode([]rune("\\" + "??\\" + outside))
	buf := make([]byte, 20+2*len(target))
	le.PutUint32(buf, 0xa0000003) // IO_REPARSE_TAG_MOUNT_POINT
	le.PutUint16(buf[4:], uint16(len(buf)-8))
	le.PutUint16(buf[10:], uint16(2*len(target)))
	le.PutUint16(buf[12:], uint16(2*len(target)+2))
	for i, v := range target {
		le.PutUint16(buf[16+2*i:], v)
	}
	var n uint32
	if err = syscall.DeviceIoControl(h, 0x900a4, &buf[0], uint32(len(buf)), nil, 0, &n, nil); err != nil {
		t.Skipf("junction unsupported: %v", err)
	}
	if err = syscall.CloseHandle(h); err != nil {
		t.Fatal(err)
	}
	h = syscall.InvalidHandle
	if !sameDirC(t, link, outside) {
		t.Fatal("junction did not resolve")
	}
	if invokeC(c, "open", cstring("/junction/escape"), 65) != ^uint32(0) {
		t.Fatal("junction escape")
	}
	if _, err = os.Stat(filepath.Join(outside, "escape")); !os.IsNotExist(err) {
		t.Fatal("outside file was touched", err)
	}
}
func sameDirC(t *testing.T, a, b string) bool {
	t.Helper()
	x, err := os.Stat(a)
	if err != nil {
		t.Fatal(err)
	}
	y, err := os.Stat(b)
	if err != nil {
		t.Fatal(err)
	}
	return os.SameFile(x, y)
}
