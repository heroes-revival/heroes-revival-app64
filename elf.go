package main

import (
	"bytes"
	"debug/elf"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

type lib struct {
	name       string
	base, size uint32
	exidx, exn uint32
	init       []uint32
	syms       map[string]uint32
}

var libs []*lib
var nextBase = uint32(LibBase)

// loadLibs maps the libraries, unchanged, in an order where each comes after
// the ones it needs, links them and returns their start functions in order.
func loadLibs(dir string, names []string) {
	type reloc struct {
		l    *lib
		f    *elf.File
		data []byte
	}
	var files []reloc
	for _, name := range names {
		data, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			panic(err)
		}
		f, err := elf.NewFile(bytes.NewReader(data))
		if err != nil {
			panic(err)
		}
		l := &lib{name: name, base: nextBase, syms: map[string]uint32{}}
		for _, p := range f.Progs {
			switch p.Type {
			case elf.PT_LOAD:
				copy(Mem[l.base+uint32(p.Vaddr):], data[p.Off:p.Off+p.Filesz])
				l.size = max(l.size, uint32(p.Vaddr+p.Memsz))
			case elf.PT_ARM_EXIDX:
				l.exidx, l.exn = l.base+uint32(p.Vaddr), uint32(p.Memsz/8)
			}
		}
		nextBase += (l.size + 0x1FFFF) &^ 0xFFFF
		syms, _ := f.DynamicSymbols()
		for _, s := range syms {
			if s.Section != elf.SHN_UNDEF && s.Name != "" {
				l.syms[s.Name] = l.base + uint32(s.Value)
			}
		}
		libs = append(libs, l)
		files = append(files, reloc{l, f, data})
	}
	hostsByName := map[string]uint32{}
	hostsByName["_ZN19InterfaceUtilityLib21HasInternetConnectionEv"] = AddHost("HasInternetConnection", func(c *CPU) { c.Ret(1) })
	find := func(self *lib, name string) uint32 {
		if name == "_ZN19InterfaceUtilityLib21HasInternetConnectionEv" {
			return hostsByName[name]
		}
		for _, p := range []string{"_ZN18NwSocialLibWrapper", "_ZN19NwResultsLibWrapper", "_ZN25NwCustomStoriesLibWrapper", "_ZN10NMALibrary1", "_ZN10NMALibrary2"} {
			if strings.HasPrefix(name, p) { // social networks and adverts: nobody is there
				if hostsByName[name] == 0 {
					hostsByName[name] = AddHost(name, func(c *CPU) { c.Ret(0) })
				}
				return hostsByName[name]
			}
		}
		if a := self.syms[name]; a != 0 {
			return a
		}
		for _, l := range libs {
			if a := l.syms[name]; a != 0 {
				if traceCalls != "" && strings.Contains(name, traceCalls) && self.name != l.name {
					return traced(name, a)
				}
				return a
			}
		}
		if a := hostsByName[name]; a != 0 {
			return a
		}
		a := LibcData(name)
		if a == 0 {
			a = AddHost(name, Libc[name])
		}
		hostsByName[name] = a
		return a
	}
	for _, r := range files {
		syms, _ := r.f.DynamicSymbols()
		for _, n := range []string{".rel.dyn", ".rel.plt"} {
			sec := r.f.Section(n)
			if sec == nil {
				continue
			}
			d, _ := sec.Data()
			for ; len(d) >= 8; d = d[8:] {
				at, info := r.l.base+le.Uint32(d), le.Uint32(d[4:])
				var s uint32
				if i := info >> 8; i != 0 {
					s = find(r.l, syms[i-1].Name)
				}
				switch elf.R_ARM(info & 255) {
				case elf.R_ARM_RELATIVE:
					W32(at, R32(at)+r.l.base)
				case elf.R_ARM_ABS32:
					W32(at, R32(at)+s)
				case elf.R_ARM_GLOB_DAT, elf.R_ARM_JUMP_SLOT:
					W32(at, s)
				default:
					panic(fmt.Sprintf("%s: relocation %d", r.l.name, info&255))
				}
			}
		}
		if v, _ := r.f.DynValue(elf.DT_INIT); len(v) == 1 && v[0] != 0 {
			r.l.init = append(r.l.init, r.l.base+uint32(v[0]))
		}
		if sec := r.f.Section(".init_array"); sec != nil {
			for i := uint32(0); i < uint32(sec.Size); i += 4 {
				if a := R32(r.l.base + uint32(sec.Addr) + i); a != 0 && a != 0xFFFFFFFF {
					r.l.init = append(r.l.init, a)
				}
			}
		}
	}
	Libc["__gnu_Unwind_Find_exidx"] = nil
	if a := hostsByName["__gnu_Unwind_Find_exidx"]; a != 0 {
		hosts[(a-HostBase)/4] = func(c *CPU) {
			for _, l := range libs {
				if pc := c.Arg(0); pc >= l.base && pc < l.base+l.size {
					W32(c.Arg(1), l.exn)
					c.Ret(l.exidx)
					return
				}
			}
			W32(c.Arg(1), 0)
			c.Ret(0)
		}
	}
}

// where names a guest address, for messages.
func where(a uint32) string {
	if a >= HostBase {
		if i := int(a-HostBase) / 4; i < len(hostNames) {
			return hostNames[i]
		}
	}
	for _, l := range libs {
		if a < l.base || a >= l.base+l.size {
			continue
		}
		type s struct {
			n string
			a uint32
		}
		var all []s
		for n, x := range l.syms {
			if x&^1 <= a {
				all = append(all, s{n, x &^ 1})
			}
		}
		if len(all) == 0 {
			return fmt.Sprintf("%s+%#x", l.name, a-l.base)
		}
		sort.Slice(all, func(i, j int) bool { return all[i].a > all[j].a })
		return fmt.Sprintf("%s+%#x (%s+%#x)", l.name, a-l.base, all[0].n, a-all[0].a)
	}
	return fmt.Sprintf("%#x", a)
}

// traceCalls, for investigations, prints the calls between libraries whose
// name contains it.
var traceCalls = os.Getenv("TRACECALLS")

func traced(name string, fn uint32) uint32 {
	return AddHost(name, func(c *CPU) {
		args := make([]uint32, 8)
		for i := range args {
			args[i] = c.Arg(i)
		}
		r := c.Call(fn, args...)
		fmt.Printf("%s(%x) = %d from %s\n", name, args[:5], int32(r), where(c.R[14]))
		c.Ret(r)
	})
}
