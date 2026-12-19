//go:build dynarmic

package main

/*
#cgo CFLAGS: -I${SRCDIR}/jit
#cgo LDFLAGS: -L${SRCDIR}/jit/out -ltranslator -ldynarmic -lmcl -lfmt -lc++_static -lc++abi -llog
#include "jit.h"
*/
import "C"

import (
	"fmt"
	"os"
	"unsafe"
)

// jitOff goes back to the interpreter, to compare the two.
var jitOff = os.Getenv("INTERPRET") != ""

var jitMem unsafe.Pointer
var jitState C.jit_state // only used with Big held, and copied out at once

func newMemory() []byte {
	if jitMem != nil {
		return unsafe.Slice((*byte)(jitMem), MemSize)
	}
	jitMem = C.jit_memory(MemSize)
	if jitMem == nil {
		panic("no room for the 4 GB of addresses")
	}
	C.jit_open(jitMem, HostBase, callReturn)
	fmt.Printf("guest memory at %p, Go heap near %p\n", jitMem, new([64]uint64))
	return unsafe.Slice((*byte)(jitMem), MemSize)
}

// quantum is how many instructions run before other guest threads get a turn.
const quantum = 200000

// run is the fast replacement of interpret. Only one guest thread runs at a
// time, so one translator and one state serve them all.
func (c *CPU) run() {
	if jitOff {
		c.interpret()
		return
	}
	left := int64(quantum)
	for c.PC != callReturn {
		if c.PC >= HostBase {
			c.host()
			continue
		}
		s := &jitState
		*(*[16]uint32)(unsafe.Pointer(&s.r)) = c.R
		*(*[64]uint32)(unsafe.Pointer(&s.s)) = c.S
		s.r[15] = C.uint32_t(c.PC)
		s.cpsr = C.uint32_t(0x10 | b2u(c.N)<<31 | b2u(c.Z)<<30 | b2u(c.C)<<29 | b2u(c.V)<<28 | b2u(c.T)<<5 | uint32(c.IT&3)<<25 | uint32(c.IT>>2)<<10)
		s.fpscr = C.uint32_t(c.FPSCR)
		s.ticks = 0
		C.jit_run(s, C.uint64_t(left))
		c.R = *(*[16]uint32)(unsafe.Pointer(&s.r))
		c.S = *(*[64]uint32)(unsafe.Pointer(&s.s))
		f := uint32(s.cpsr)
		c.N, c.Z, c.C, c.V, c.T = f>>31 != 0, f>>30&1 != 0, f>>29&1 != 0, f>>28&1 != 0, f>>5&1 != 0
		c.IT = uint8(f>>25&3 | f>>10&0x3F<<2)
		c.FPSCR = uint32(s.fpscr)
		c.PC = c.R[15]
		stop, arg, at, ticks := s.stop, uint32(s.arg), uint32(s.pc), uint64(s.ticks)
		c.Steps += ticks
		// Host calls count too: some loops do little else.
		if left -= int64(ticks) + 100; left <= 0 {
			left = quantum
			Big.Unlock()
			Big.Lock()
		}
		switch stop {
		case C.STOP_TIME:
		case C.STOP_HOST:
			if arg == 0xFFFFFF {
				c.PC = callReturn
			} else {
				c.PC = HostBase + arg*4
			}
		case C.STOP_MEMORY:
			panic(fmt.Sprintf("bad guest address %#x", arg))
		default:
			c.PC = at
			panic(fmt.Sprintf("exception %d", arg))
		}
	}
}
