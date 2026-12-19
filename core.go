package main

import (
	"encoding/binary"
	"fmt"
	"math"
	"sync"
)

// Guest memory is one flat block: guest address = index. Page 0 is never mapped.
const (
	MemSize   = 0x40000000 // 1 GB of 32-bit guest space
	LibBase   = 0x01000000
	HeapBase  = 0x10000000
	HeapEnd   = 0x38000000
	StackTop  = 0x3F000000 // thread stacks grow down from here
	StackSize = 0x00100000
	HostBase  = 0xF0000000 // calling HostBase+4*n runs hosts[n]
)

var Mem []byte
var le = binary.LittleEndian

// CPU is one guest thread (ARMv7, soft-float calling convention: floats and
// doubles travel in r0-r3 and on the stack).
type CPU struct {
	R          [16]uint32 // R[15] is only valid while an instruction runs
	PC         uint32
	T          bool // Thumb state
	N, Z, C, V bool
	IT         uint8
	S          [64]uint32 // s0-s31 = S[0:32]; dN = S[2N] low, S[2N+1] high
	FPSCR      uint32
	ID         uint32 // guest thread id
	Steps      uint64
	npc        uint32
	excl       uint32
	exclOn     bool
}

type HostFunc func(c *CPU)

// Guest threads run one at a time. A host function that blocks must give the
// lock up: Big.Unlock(); wait; Big.Lock().
var Big sync.Mutex

func check(a, n uint32) {
	if a < 0x1000 || uint64(a)+uint64(n) > MemSize {
		panic(fmt.Sprintf("bad guest address %#x (%d bytes)", a, n))
	}
}
func R8(a uint32) uint8      { check(a, 1); return Mem[a] }
func R16(a uint32) uint16    { check(a, 2); return le.Uint16(Mem[a:]) }
func R32(a uint32) uint32    { check(a, 4); return le.Uint32(Mem[a:]) }
func R64(a uint32) uint64    { check(a, 8); return le.Uint64(Mem[a:]) }
func W8(a uint32, v uint8)   { check(a, 1); Mem[a] = v }
func W16(a uint32, v uint16) { check(a, 2); le.PutUint16(Mem[a:], v) }
func W32(a uint32, v uint32) { check(a, 4); le.PutUint32(Mem[a:], v) }
func W64(a uint32, v uint64) { check(a, 8); le.PutUint64(Mem[a:], v) }

// Bytes is a live view of guest memory.
func Bytes(a, n uint32) []byte {
	if n == 0 {
		return nil
	}
	check(a, n)
	return Mem[a : a+n : a+n]
}

// Str reads a C string. WStr writes one with its final zero.
func Str(a uint32) string {
	check(a, 1)
	e := a
	for Mem[e] != 0 {
		e++
	}
	return string(Mem[a:e])
}
func WStr(a uint32, s string) { copy(Bytes(a, uint32(len(s)+1)), s+"\x00") }

// Arg is the i-th 32-bit argument word of the running call.
func (c *CPU) Arg(i int) uint32 {
	if i < 4 {
		return c.R[i]
	}
	return R32(c.R[13] + uint32(i-4)*4)
}

// Arg64 reads a 64-bit argument whose first word is word i (the caller gives
// the already aligned, even, index).
func (c *CPU) Arg64(i int) uint64   { return uint64(c.Arg(i)) | uint64(c.Arg(i+1))<<32 }
func (c *CPU) ArgF32(i int) float32 { return math.Float32frombits(c.Arg(i)) }
func (c *CPU) ArgF64(i int) float64 { return math.Float64frombits(c.Arg64(i)) }
func (c *CPU) Ret(v uint32)         { c.R[0] = v }
func (c *CPU) Ret64(v uint64)       { c.R[0], c.R[1] = uint32(v), uint32(v>>32) }
func (c *CPU) RetF32(v float32)     { c.R[0] = math.Float32bits(v) }
func (c *CPU) RetF64(v float64)     { c.Ret64(math.Float64bits(v)) }

// Call runs a guest function to its end on this thread and returns r0.
// Host functions may use it (qsort, pthread_create, atexit).
func (c *CPU) Call(fn uint32, args ...uint32) uint32 { return c.call(fn, args) }

// Libc is filled by libc.go: import name -> function. LibcData returns the
// address of an imported variable, or 0 when it does not know the name.
var Libc = map[string]HostFunc{}
