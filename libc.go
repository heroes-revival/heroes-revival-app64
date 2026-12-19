package main

import (
	"bytes"
	"fmt"
	"math"
	"os"
	"strings"
)

var Root, NetAddr string
var Trace bool
var libcVars map[string]uint32

func LibcData(name string) uint32 { return libcVars[name] }

type extent struct{ p, n uint32 }

var holes []extent
var sizes map[uint32]uint32

func Malloc(n uint32) uint32 { return allocAligned(n, 8) }
func allocAligned(n, align uint32) uint32 {
	if n > HeapEnd-HeapBase {
		return 0
	}
	n = (max(n, 1) + 7) &^ 7
	for i, h := range holes {
		p := (h.p + align - 1) &^ (align - 1)
		if p+n > h.p+h.n {
			continue
		}
		sizes[p] = n
		holes[i] = extent{p + n, h.p + h.n - p - n}
		if holes[i].n == 0 {
			holes = append(holes[:i], holes[i+1:]...)
		}
		if p > h.p {
			releaseSpan(h.p, p-h.p)
		}
		return p
	}
	return 0
}
func releaseSpan(p, n uint32) {
	i := 0
	for i < len(holes) && holes[i].p < p {
		i++
	}
	if i < len(holes) && p+n == holes[i].p {
		n += holes[i].n
		holes = append(holes[:i], holes[i+1:]...)
	}
	if i > 0 && holes[i-1].p+holes[i-1].n == p {
		holes[i-1].n += n
		return
	}
	holes = append(holes, extent{})
	copy(holes[i+1:], holes[i:])
	holes[i] = extent{p, n}
}
func Free(p uint32) {
	if p == 0 {
		return
	}
	n := sizes[p]
	if n == 0 {
		panic(fmt.Sprintf("free: invalid pointer %#x", p))
	}
	delete(sizes, p)
	releaseSpan(p, n)
}
func zeroAlloc(n uint32) uint32 {
	p := Malloc(n)
	if p != 0 {
		clear(Bytes(p, n))
	}
	return p
}
func cstring(s string) uint32 {
	p := Malloc(uint32(len(s) + 1))
	if p != 0 {
		WStr(p, s)
	}
	return p
}

var libcResets []func()
var errPtrs map[uint32]uint32

func errnoPtr(c *CPU) uint32 {
	if errPtrs[c.ID] == 0 {
		errPtrs[c.ID] = zeroAlloc(4)
	}
	return errPtrs[c.ID]
}
func failC(c *CPU, e uint32) uint32 { W32(errnoPtr(c), e); return ^uint32(0) }
func LibcInit() {
	holes = []extent{{HeapBase, HeapEnd - HeapBase}}
	sizes = map[uint32]uint32{}
	errPtrs = map[uint32]uint32{}
	libcVars = map[string]uint32{"__sF": zeroAlloc(3 * 0x54), "__stack_chk_guard": Malloc(4)}
	W32(LibcData("__stack_chk_guard"), 0x83a76b00)
	for j, name := range []string{"_ctype_", "_tolower_tab_", "_toupper_tab_"} {
		p := zeroAlloc(514)
		libcVars[name] = Malloc(4)
		W32(libcVars[name], p)
		if j != 0 {
			W16(p, 65535)
		}
		for i := uint32(0); i < 256; i++ {
			switch j {
			case 0:
				W8(p+i+1, ctypeBits(i))
			case 1:
				W16(p+2*i+2, uint16(lowerC(i)))
			case 2:
				W16(p+2*i+2, uint16(upperC(i)))
			}
		}
	}
	for _, f := range libcResets {
		f()
	}
}
func lowerC(i uint32) uint32 {
	if i >= 'A' && i <= 'Z' {
		return i + 32
	}
	return i
}
func upperC(i uint32) uint32 {
	if i >= 'a' && i <= 'z' {
		return i - 32
	}
	return i
}
func ctypeBits(i uint32) byte {
	var b byte
	switch {
	case i < 32 || i == 127:
		b = 32
	case i == 32:
		b = 128
	case lowerC(i) != i:
		b = 1
	case upperC(i) != i:
		b = 2
	case i >= '0' && i <= '9':
		b = 4
	case i < 127:
		b = 16
	}
	if i == 32 || i >= 9 && i <= 13 {
		b |= 8
	}
	if lowerC(i) >= 'a' && lowerC(i) <= 'f' {
		b |= 64
	}
	return b
}
func bindC(names string, f func(*CPU, uint32, uint32, uint32, uint32) uint32) {
	for _, name := range strings.Fields(names) {
		Libc[name] = func(c *CPU) { c.Ret(f(c, c.R[0], c.R[1], c.R[2], c.R[3])) }
	}
}
func init() {
	for _, name := range strings.Fields("malloc free calloc realloc __errno memcpy memmove memset memcmp strlen __cxa_atexit __aeabi_atexit abort exit __stack_chk_fail __assert2") {
		bindC(name, func(c *CPU, a, b, d, e uint32) uint32 {
			switch name {
			case "__errno":
				return errnoPtr(c)
			case "malloc", "calloc", "realloc":
				n := a
				if name == "calloc" {
					if uint64(a)*uint64(b) > math.MaxUint32 {
						failC(c, 12)
						return 0
					}
					n = a * b
				}
				if name == "realloc" {
					n = b
					if n == 0 {
						Free(a)
						return 0
					}
					if a != 0 && sizes[a] >= n {
						return a
					}
				}
				p := Malloc(n)
				if p == 0 {
					failC(c, 12)
					return 0
				}
				if name == "calloc" {
					clear(Bytes(p, n))
				}
				if name == "realloc" && a != 0 {
					copy(Bytes(p, n), Bytes(a, sizes[a]))
					Free(a)
				}
				return p
			case "free":
				Free(a)
				return 0
			case "memcpy", "memmove":
				copy(Bytes(a, d), Bytes(b, d))
				return a
			case "memset":
				s := Bytes(a, d)
				for i := range s {
					s[i] = byte(b)
				}
				return a
			case "memcmp":
				return uint32(bytes.Compare(Bytes(a, d), Bytes(b, d)))
			case "strlen":
				return uint32(len(Str(a)))
			case "__cxa_atexit", "__aeabi_atexit":
				if name == "__aeabi_atexit" {
					a, b = b, a
				}
				exitFns = append(exitFns, [3]uint32{a, b, d})
				return 0
			case "__assert2":
				panic(fmt.Sprintf("%s %s:%d %s: %s", name, Str(a), b, Str(d), Str(e)))
			default:
				panic(fmt.Sprintf("%s(%#x) lr=%#x", name, a, c.R[14]))
			}
		})
	}
	for _, name := range strings.Fields("fork execl kill raise waitpid dup2 chmod chown dlopen dlsym dlclose pthread_kill") {
		bindC(name, func(c *CPU, a, b, d, e uint32) uint32 {
			fmt.Fprintln(os.Stderr, name, "denied")
			failC(c, 1)
			if name == "dlopen" || name == "dlsym" {
				return 0
			}
			if name == "pthread_kill" {
				return 1
			}
			return ^uint32(0)
		})
	}
}

var exitFns [][3]uint32
