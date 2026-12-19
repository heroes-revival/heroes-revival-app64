//go:build !dynarmic

package main

func newMemory() []byte { return make([]byte, MemSize) }

func (c *CPU) run() { c.interpret() }
