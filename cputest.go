package main

import (
	"fmt"
	"os"
	"strings"
	"time"
)

// cpuTest runs cputest/t.c, compiled for 32-bit ARM in several ways, and
// compares with what a real processor answered (want.txt).
func cpuTest(dir string) {
	want, _ := os.ReadFile(dir + "/want.txt")
	for _, name := range []string{"thumb.so", "arm.so", "thumbO0.so", "neon.so", "neonarm.so"} {
		func() {
			defer func() {
				if e := recover(); e != nil {
					fmt.Println(name, "STOP", e)
				}
			}()
			Big.Lock()
			defer Big.Unlock()
			Mem = newMemory()
			libs = nil
			loadLibs(dir, []string{name})
			c := &CPU{ID: 1}
			c.R[13] = StackTop - 64
			start, out, s := time.Now(), "", libs[0].syms
			for i, k := range []uint32{1, 77, 12345, 0xdeadbeef} {
				out += fmt.Sprintf("%x %x %x %x %x\n", c.Call(s["ints"], k), c.Call(s["longs"], k), c.Call(s["floats"], k), c.Call(s["mems"], k), c.Call(s["calls"], uint32(10+i)))
			}
			fmt.Println(name, "same as the real processor:", out == strings.ReplaceAll(string(want), "\r", ""), c.Steps, time.Since(start))
		}()
	}
}
