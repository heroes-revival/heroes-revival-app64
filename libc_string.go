package main

import (
	"bytes"
	"fmt"
	"math"
	"sort"
	"strings"
)

func limitedC(p, n uint32) string {
	var i uint32
	for i < n && R8(p+i) != 0 {
		i++
	}
	return string(Bytes(p, i))
}
func findC(p uint32, i int) uint32 {
	if i < 0 {
		return 0
	}
	return p + uint32(i)
}

var tokenPos uint32
var rand48 uint64

func init() {
	libcResets = append(libcResets, func() { tokenPos = zeroAlloc(4); rand48 = 0x1234abcd330e; exitFns = nil })
	for _, name := range strings.Fields("memchr memrchr memmem strcpy strncpy strcat strdup strcmp strncmp strcasecmp strncasecmp strchr strrchr strstr strpbrk strtok strtok_r wcslen wcscmp wcsncpy wmemcpy wmemmove wmemset tolower towlower towupper qsort srand48 lrand48 __cxa_finalize setjmp sigsetjmp longjmp siglongjmp") {
		bindC(name, func(c *CPU, a, b, d, e uint32) uint32 {
			switch name {
			case "memchr":
				return findC(a, bytes.IndexByte(Bytes(a, d), byte(b)))
			case "memrchr":
				return findC(a, bytes.LastIndexByte(Bytes(a, d), byte(b)))
			case "memmem":
				return findC(a, bytes.Index(Bytes(a, b), Bytes(d, e)))
			case "strcpy":
				WStr(a, Str(b))
			case "strncpy":
				s := limitedC(b, d)
				clear(Bytes(a, d))
				copy(Bytes(a, d), s)
			case "strcat":
				WStr(a+uint32(len(Str(a))), Str(b))
			case "strdup":
				return cstring(Str(a))
			case "strcmp", "strncmp", "strcasecmp", "strncasecmp":
				if !strings.HasPrefix(name, "strn") {
					d = math.MaxUint32
				}
				for i := uint32(0); i < d; i++ {
					x, y := uint32(R8(a+i)), uint32(R8(b+i))
					if strings.Contains(name, "case") {
						x, y = lowerC(x), lowerC(y)
					}
					if x != y || x == 0 {
						return x - y
					}
				}
				return 0
			case "strchr", "strrchr":
				s := Str(a)
				if byte(b) == 0 {
					return a + uint32(len(s))
				}
				if name == "strchr" {
					return findC(a, strings.IndexByte(s, byte(b)))
				}
				return findC(a, strings.LastIndexByte(s, byte(b)))
			case "strstr":
				return findC(a, strings.Index(Str(a), Str(b)))
			case "strpbrk":
				s, t := Str(a), Str(b)
				for i := 0; i < len(s); i++ {
					if strings.IndexByte(t, s[i]) >= 0 {
						return a + uint32(i)
					}
				}
				return 0
			case "strtok", "strtok_r":
				if name == "strtok" {
					d = tokenPos
				}
				if a == 0 {
					a = R32(d)
				}
				if a == 0 {
					return 0
				}
				delim := Str(b)
				for R8(a) != 0 && strings.IndexByte(delim, R8(a)) >= 0 {
					a++
				}
				if R8(a) == 0 {
					W32(d, 0)
					return 0
				}
				p := a
				for R8(p) != 0 && strings.IndexByte(delim, R8(p)) < 0 {
					p++
				}
				if R8(p) != 0 {
					W8(p, 0)
					p++
				}
				W32(d, p)
			case "wcslen":
				var n uint32
				for R32(a+4*n) != 0 {
					n++
				}
				return n
			case "wcscmp":
				for {
					x, y := R32(a), R32(b)
					if x != y || x == 0 {
						return x - y
					}
					a += 4
					b += 4
				}
			case "wcsncpy":
				for i := uint32(0); i < d; i++ {
					x := R32(b)
					W32(a+4*i, x)
					if x != 0 {
						b += 4
					}
				}
			case "wmemcpy", "wmemmove":
				copy(Bytes(a, d*4), Bytes(b, d*4))
			case "wmemset":
				for i := uint32(0); i < d; i++ {
					W32(a+i*4, b)
				}
			case "tolower", "towlower":
				return lowerC(a)
			case "towupper":
				return upperC(a)
			case "srand48":
				rand48 = uint64(a)<<16 | 0x330e
				return 0
			case "lrand48":
				rand48 = (rand48*0x5deece66d + 11) & ((1 << 48) - 1)
				return uint32(rand48 >> 17)
			case "__cxa_finalize":
				for i := len(exitFns) - 1; i >= 0; i-- {
					f := exitFns[i]
					if f[0] != 0 && (a == 0 || a == f[2]) {
						exitFns[i][0] = 0
						c.Call(f[0], f[1])
					}
				}
				return 0
			case "qsort":
				if uint64(b)*uint64(d) > MemSize {
					panic("qsort: invalid size")
				}
				sort.Sort(guestSort{c, a, b, d, e, make([]byte, d)})
				return 0
			case "setjmp", "sigsetjmp", "longjmp", "siglongjmp":
				save := strings.Contains(name, "set")
				for _, regs := range [][]uint32{c.R[4:12], c.R[13:15], c.S[16:32]} {
					for i := range regs {
						if save {
							W32(a, regs[i])
						} else {
							regs[i] = R32(a)
						}
						a += 4
					}
				}
				if save {
					return 0
				}
				return max(b, 1)
			default:
				panic(fmt.Sprintf("%s: unsupported", name))
			}
			return a
		})
	}
	for suffix, mask := range map[string]byte{"alpha": 3, "cntrl": 32, "lower": 2, "print": 151, "punct": 16, "space": 8, "upper": 1, "xdigit": 68, "digit": 4} {
		bindC("is"+suffix+" isw"+suffix, func(c *CPU, a, b, d, e uint32) uint32 { return uint32(ctypeBits(a) & mask) })
	}
	for name, f := range map[string]func(float64) float64{"acos": math.Acos, "ceil": math.Ceil, "cos": math.Cos, "cosh": math.Cosh, "exp": math.Exp, "floor": math.Floor, "log": math.Log, "log10": math.Log10, "rint": math.RoundToEven, "sin": math.Sin, "sinh": math.Sinh, "sqrt": math.Sqrt, "tan": math.Tan} {
		Libc[name] = func(c *CPU) { c.RetF64(f(c.ArgF64(0))) }
		Libc[name+"f"] = func(c *CPU) { c.RetF32(float32(f(float64(c.ArgF32(0))))) }
	}
	for name, f := range map[string]func(float64, float64) float64{"atan2": math.Atan2, "pow": math.Pow, "hypot": math.Hypot, "fmod": math.Mod} {
		Libc[name] = func(c *CPU) { c.RetF64(f(c.ArgF64(0), c.ArgF64(2))) }
		Libc[name+"f"] = func(c *CPU) { c.RetF32(float32(f(float64(c.ArgF32(0)), float64(c.ArgF32(1))))) }
	}
	Libc["frexp"] = func(c *CPU) { f, i := math.Frexp(c.ArgF64(0)); W32(c.Arg(2), uint32(i)); c.RetF64(f) }
	Libc["modf"] = func(c *CPU) { i, f := math.Modf(c.ArgF64(0)); W64(c.Arg(2), math.Float64bits(i)); c.RetF64(f) }
	Libc["ldexp"] = func(c *CPU) { c.RetF64(math.Ldexp(c.ArgF64(0), int(int32(c.Arg(2))))) }
	Libc["lrintf"] = func(c *CPU) { c.Ret(uint32(int32(math.RoundToEven(float64(c.ArgF32(0)))))) }
}

type guestSort struct {
	c                  *CPU
	base, n, size, cmp uint32
	tmp                []byte
}

func (s guestSort) Len() int           { return int(s.n) }
func (s guestSort) ptr(i int) uint32   { return s.base + uint32(i)*s.size }
func (s guestSort) Less(i, j int) bool { return int32(s.c.Call(s.cmp, s.ptr(i), s.ptr(j))) < 0 }
func (s guestSort) Swap(i, j int) {
	a, b := Bytes(s.ptr(i), s.size), Bytes(s.ptr(j), s.size)
	copy(s.tmp, a)
	copy(a, b)
	copy(b, s.tmp)
}
