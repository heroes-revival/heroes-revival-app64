package main

import (
	"fmt"
	"math"
	"os"
	"regexp"
	"strconv"
	"strings"
)

type cArgs struct {
	c *CPU
	i int
	p uint32
}

func (v *cArgs) word() uint32 {
	if v.p != 0 {
		x := R32(v.p)
		v.p += 4
		return x
	}
	v.i++
	return v.c.Arg(v.i - 1)
}
func (v *cArgs) wide() uint64 {
	if v.p != 0 {
		v.p = (v.p + 7) &^ 7
	} else {
		v.i = (v.i + 1) &^ 1
	}
	lo := v.word()
	return uint64(lo) | uint64(v.word())<<32
}
func digitsC(s string, i *int) int {
	n := 0
	for *i < len(s) && s[*i] >= '0' && s[*i] <= '9' {
		n = n*10 + int(s[*i]-'0')
		if n > MemSize {
			panic("printf/scanf: excessive width")
		}
		*i++
	}
	return n
}
func lengthC(s string, i *int) string {
	start := *i
	if *i < len(s) && strings.IndexByte("hljztLq", s[*i]) >= 0 {
		*i++
		if *i < len(s) && (s[start] == 'h' || s[start] == 'l') && s[*i] == s[start] {
			*i++
		}
	}
	return s[start:*i]
}
func bitsC(l string) int {
	switch l {
	case "hh":
		return 8
	case "h":
		return 16
	case "ll", "j", "q":
		return 64
	}
	return 32
}
func storeC(p uint32, l string, x uint64) {
	switch bitsC(l) {
	case 8:
		W8(p, byte(x))
	case 16:
		W16(p, uint16(x))
	case 64:
		W64(p, x)
	default:
		W32(p, uint32(x))
	}
}
func formatC(s string, v cArgs) string {
	var out strings.Builder
	for i := 0; i < len(s); {
		if s[i] != '%' {
			out.WriteByte(s[i])
			i++
			continue
		}
		i++
		flags := ""
		for i < len(s) && strings.IndexByte("-+ 0#'", s[i]) >= 0 {
			flags += s[i : i+1]
			i++
		}
		width, prec := 0, -1
		if i < len(s) && s[i] == '*' {
			width = int(int32(v.word()))
			i++
			if width < 0 {
				width = -width
				flags += "-"
			}
		} else {
			width = digitsC(s, &i)
		}
		if i < len(s) && s[i] == '.' {
			i++
			if i < len(s) && s[i] == '*' {
				prec = int(int32(v.word()))
				i++
			} else {
				prec = digitsC(s, &i)
			}
		}
		if width > MemSize || prec > MemSize {
			panic("printf: excessive size")
		}
		l := lengthC(s, &i)
		if i == len(s) {
			panic("printf: incomplete conversion")
		}
		op := s[i]
		i++
		has := func(ch byte) bool { return strings.IndexByte(flags, ch) >= 0 }
		prefix, t := "", ""
		zero := has('0') && !has('-')
		sign := func(negative bool) {
			if negative {
				prefix = "-"
			} else if has('+') {
				prefix = "+"
			} else if has(' ') {
				prefix = " "
			}
		}
		switch op {
		case '%':
			t = "%"
		case 'n':
			storeC(v.word(), l, uint64(out.Len()))
			continue
		case 's':
			zero = false
			p := v.word()
			if p == 0 {
				t = "(null)"
			} else if l == "l" {
				var w strings.Builder
				for R32(p) != 0 && (prec < 0 || w.Len() < prec) {
					w.WriteRune(rune(R32(p)))
					p += 4
				}
				t = w.String()
			} else if prec >= 0 {
				t = limitedC(p, uint32(prec))
			} else {
				t = Str(p)
			}
			if prec >= 0 && prec < len(t) {
				t = t[:prec]
			}
		case 'c':
			zero = false
			x := v.word()
			if l == "l" {
				t = string(rune(x))
			} else {
				t = string([]byte{byte(x)})
			}
		case 'd', 'i', 'u', 'o', 'x', 'X', 'p':
			bits := bitsC(l)
			var x uint64
			if bits == 64 {
				x = v.wide()
			} else {
				x = uint64(v.word()) & ((1 << bits) - 1)
			}
			if op == 'd' || op == 'i' {
				y := int64(x<<(64-bits)) >> (64 - bits)
				sign(y < 0)
				if y < 0 {
					x = uint64(-y)
				}
			}
			base := 10
			if op == 'o' {
				base = 8
			} else if op == 'x' || op == 'X' || op == 'p' {
				base = 16
				if op == 'p' || (has('#') && x != 0) {
					prefix = "0x"
				}
			}
			t = strconv.FormatUint(x, base)
			if prec >= 0 {
				zero = false
				if prec == 0 && x == 0 {
					t = ""
				}
				t = strings.Repeat("0", max(0, prec-len(t))) + t
			}
			if op == 'o' && has('#') && !strings.HasPrefix(t, "0") {
				prefix = "0"
			}
			if op == 'X' {
				prefix = strings.ToUpper(prefix)
				t = strings.ToUpper(t)
			}
		case 'f', 'F', 'e', 'E', 'g', 'G', 'a', 'A':
			x := math.Float64frombits(v.wide())
			sign(math.Signbit(x))
			x = math.Abs(x)
			if math.IsInf(x, 0) || math.IsNaN(x) {
				zero = false
				t = "inf"
				if math.IsNaN(x) {
					t = "nan"
				}
			} else {
				verb := op | 32
				if verb == 'a' {
					verb = 'x'
				} else if prec < 0 {
					prec = 6
				}
				if verb == 'g' && prec == 0 {
					prec = 1
				}
				t = strconv.FormatFloat(x, verb, prec, 64)
				if has('#') {
					j := strings.IndexAny(t, "ep")
					if j < 0 {
						j = len(t)
					}
					m := t[:j]
					if !strings.Contains(m, ".") {
						m += "."
					}
					if verb == 'g' {
						sig := strings.TrimLeft(strings.ReplaceAll(m, ".", ""), "0")
						m += strings.Repeat("0", max(0, prec-max(1, len(sig))))
					}
					t = m + t[j:]
				}
			}
			if op < 'a' {
				t = strings.ToUpper(t)
			}
		default:
			panic(fmt.Sprintf("printf: unsupported %%%c", op))
		}
		pad := max(0, width-len(prefix)-len(t))
		if !has('-') && !zero {
			out.WriteString(strings.Repeat(" ", pad))
		}
		out.WriteString(prefix)
		if zero {
			out.WriteString(strings.Repeat("0", pad))
		}
		out.WriteString(t)
		if has('-') {
			out.WriteString(strings.Repeat(" ", pad))
		}
	}
	return out.String()
}

var floatRE = regexp.MustCompile(`(?i)^[+-]?(?:inf(?:inity)?|nan(?:\([a-z0-9_]*\))?|0x(?:[a-f0-9]+\.?[a-f0-9]*|\.[a-f0-9]+)(?:p[+-]?[0-9]+)?|(?:[0-9]+\.?[0-9]*|\.[0-9]+)(?:e[+-]?[0-9]+)?)`)

func floatC(s string) (float64, int, bool) {
	t := floatRE.FindString(s)
	n := len(t)
	if n == 0 {
		return 0, 0, false
	}
	low := strings.ToLower(t)
	if strings.Contains(low, "nan") {
		return math.NaN(), n, false
	}
	if strings.Contains(low, "0x") && !strings.Contains(low, "p") {
		t += "p0"
	}
	x, err := strconv.ParseFloat(t, 64)
	return x, n, err != nil
}
func intC(s string, base, bits int, signed bool) (uint64, int, bool) {
	i := 0
	neg := strings.HasPrefix(s, "-")
	if neg || strings.HasPrefix(s, "+") {
		i++
	}
	if base < 0 || base == 1 || base > 36 {
		return 0, 0, false
	}
	if (base == 0 || base == 16) && len(s) > i+2 && s[i] == '0' && s[i+1]|32 == 'x' && ctypeBits(uint32(s[i+2]))&68 != 0 {
		base = 16
		i += 2
	}
	if base == 0 {
		base = 10
		if i < len(s) && s[i] == '0' {
			base = 8
		}
	}
	start := i
	for i < len(s) {
		k := strings.IndexByte("0123456789abcdefghijklmnopqrstuvwxyz", byte(lowerC(uint32(s[i]))))
		if k < 0 || k >= base {
			break
		}
		i++
	}
	if start == i {
		return 0, 0, false
	}
	t := s[start:i]
	if signed {
		if neg {
			t = "-" + t
		}
		x, err := strconv.ParseInt(t, base, bits)
		return uint64(x), i, err != nil
	}
	x, err := strconv.ParseUint(t, base, bits)
	if neg && err == nil {
		x = -x
	}
	return x, i, err != nil
}
func skipC(s string) int {
	i := 0
	for i < len(s) && ctypeBits(uint32(s[i]))&8 != 0 {
		i++
	}
	return i
}
func scanC(s, f string, v cArgs) uint32 {
	pos, n := 0, uint32(0)
	for i := 0; i < len(f); {
		if skipC(f[i:i+1]) != 0 {
			pos += skipC(s[pos:])
			i++
			continue
		}
		if f[i] != '%' || strings.HasPrefix(f[i:], "%%") {
			if f[i] == '%' {
				i++
			}
			if pos == len(s) && n == 0 {
				return ^uint32(0)
			}
			if pos == len(s) || s[pos] != f[i] {
				break
			}
			pos++
			i++
			continue
		}
		i++
		suppress := i < len(f) && f[i] == '*'
		if suppress {
			i++
		}
		w := digitsC(f, &i)
		l := lengthC(f, &i)
		if i == len(f) {
			panic("sscanf: incomplete conversion")
		}
		op := f[i]
		i++
		var p uint32
		if !suppress {
			p = v.word()
		}
		if op == 'n' {
			if !suppress {
				storeC(p, l, uint64(pos))
			}
			continue
		}
		if op != 'c' && op != '[' {
			pos += skipC(s[pos:])
		}
		if pos == len(s) {
			if n == 0 {
				return ^uint32(0)
			}
			break
		}
		t := s[pos:]
		if w > 0 && w < len(t) {
			t = t[:w]
		}
		used := 0
		switch op {
		case 's', 'c', '[':
			var set [256]bool
			inverse := false
			if op == '[' {
				if i < len(f) && f[i] == '^' {
					inverse = true
					i++
				}
				start := i
				for i < len(f) && (i == start || f[i] != ']') {
					if i+2 < len(f) && f[i+1] == '-' && f[i+2] != ']' && f[i] <= f[i+2] {
						for j := int(f[i]); j <= int(f[i+2]); j++ {
							set[j] = true
						}
						i += 3
					} else {
						set[f[i]] = true
						i++
					}
				}
				if i == len(f) {
					panic("sscanf: unclosed scanset")
				}
				i++
			}
			if op == 'c' {
				used = len(t)
				if w == 0 {
					used = 1
				}
			} else {
				for used < len(t) {
					ch := t[used]
					if op == 's' && ctypeBits(uint32(ch))&8 != 0 || op == '[' && set[ch] == inverse {
						break
					}
					used++
				}
			}
			if used > 0 && !suppress {
				if l == "l" {
					for _, r := range t[:used] {
						W32(p, uint32(r))
						p += 4
					}
					if op != 'c' {
						W32(p, 0)
					}
				} else {
					copy(Bytes(p, uint32(used)), t[:used])
					if op != 'c' {
						W8(p+uint32(used), 0)
					}
				}
			}
		case 'd', 'i', 'u', 'o', 'x', 'X', 'p':
			base := map[byte]int{'d': 10, 'u': 10, 'o': 8, 'x': 16, 'X': 16, 'p': 16}[op]
			x, k, _ := intC(t, base, 64, op == 'd' || op == 'i')
			used = k
			if k > 0 && !suppress {
				storeC(p, l, x)
			}
		case 'f', 'F', 'e', 'E', 'g', 'G', 'a', 'A':
			x, k, _ := floatC(t)
			used = k
			if k > 0 && !suppress {
				if l == "l" || l == "L" {
					W64(p, math.Float64bits(x))
				} else {
					W32(p, math.Float32bits(float32(x)))
				}
			}
		default:
			panic(fmt.Sprintf("sscanf: unsupported %%%c", op))
		}
		if used == 0 {
			break
		}
		pos += used
		if !suppress {
			n++
		}
	}
	return n
}
func init() {
	for _, name := range strings.Fields("atoi atol strtod strtol strtoll strtoul strtoull") {
		Libc[name] = func(c *CPU) {
			a, end, base := c.Arg(0), c.Arg(1), int(c.Arg(2))
			s := Str(a)
			off := skipC(s)
			s = s[off:]
			if name[0] == 'a' {
				end = 0
				base = 10
			}
			var n int
			var overflow bool
			if name == "strtod" {
				var x float64
				x, n, overflow = floatC(s)
				c.RetF64(x)
			} else {
				bits := 32
				if strings.HasSuffix(name, "ll") {
					bits = 64
				}
				var x uint64
				x, n, overflow = intC(s, base, bits, !strings.Contains(name, "u"))
				if bits == 64 {
					c.Ret64(x)
				} else {
					c.Ret(uint32(x))
				}
				if base == 1 || base > 36 {
					failC(c, 22)
				}
			}
			if overflow {
				failC(c, 34)
			}
			if end != 0 {
				if n > 0 {
					a += uint32(off + n)
				}
				W32(end, a)
			}
		}
	}
	bindC("sscanf", func(c *CPU, a, b, d, e uint32) uint32 { return scanC(Str(a), Str(b), cArgs{c: c, i: 2}) })
	for _, name := range strings.Fields("printf vprintf fprintf vfprintf sprintf vsprintf snprintf vsnprintf vasprintf __android_log_print __android_log_write") {
		bindC(name, func(c *CPU, a, b, d, e uint32) uint32 {
			kind := strings.TrimPrefix(name, "v")
			idx := 0
			switch kind {
			case "fprintf", "sprintf", "asprintf":
				idx = 1
			case "snprintf", "__android_log_print", "__android_log_write":
				idx = 2
			}
			v := cArgs{c: c, i: idx + 1}
			if name[0] == 'v' {
				v.p = c.Arg(idx + 1)
			}
			s := Str(c.Arg(idx))
			if kind != "__android_log_write" {
				s = formatC(s, v)
			}
			switch kind {
			case "printf":
				fmt.Fprint(os.Stdout, s)
			case "fprintf":
				return streamWrite(c, a, []byte(s))
			case "sprintf":
				WStr(a, s)
			case "snprintf":
				if b > 0 {
					WStr(a, s[:min(len(s), int(b-1))])
				}
			case "asprintf":
				p := cstring(s)
				W32(a, p)
				if p == 0 {
					return failC(c, 12)
				}
			default:
				fmt.Fprintf(os.Stderr, "[%s] %s\n", Str(b), s)
			}
			return uint32(len(s))
		})
	}
}
