package main

import (
	"fmt"
	"math"
	"os"
	"strings"
	"unicode/utf16"
)

// A stand-in for Java: the game asks for classes and methods by name, and
// javaCall answers. Calls it does not know give 0, null or "" and are listed.

type jclass struct{ name string }
type jmethod struct{ class, name, sig string }
type jobject struct{ class string }

var objs = []any{nil}
var classes = map[string]uint32{}
var jniEnv, jniVM uint32
var javaSeen = map[string]int{}

func newRef(v any) uint32 {
	if v == nil {
		return 0
	}
	objs = append(objs, v)
	return 0x100 + uint32(len(objs)-1)*4
}
func ref(h uint32) any {
	if h == 0 {
		return nil
	}
	i := (h - 0x100) / 4
	if h < 0x100 || int(i) >= len(objs) {
		panic(fmt.Sprintf("bad java reference %#x", h))
	}
	return objs[i]
}
func classRef(n string) uint32 {
	if classes[n] == 0 {
		classes[n] = newRef(&jclass{n})
	}
	return classes[n]
}

func argKinds(sig string) (kinds []byte, ret string) {
	i := 1
	for sig[i] != ')' {
		k := sig[i]
		if k == 'L' {
			i += strings.IndexByte(sig[i:], ';')
		} else if k == '[' {
			for sig[i] == '[' {
				i++
			}
			if sig[i] == 'L' {
				i += strings.IndexByte(sig[i:], ';')
			}
		}
		i++
		kinds = append(kinds, k)
	}
	return kinds, sig[i+1:]
}

func javaArg(k byte, lo, hi uint32, double bool) any {
	switch k {
	case 'L', '[':
		return ref(lo)
	case 'J':
		return int64(uint64(lo) | uint64(hi)<<32)
	case 'D':
		return math.Float64frombits(uint64(lo) | uint64(hi)<<32)
	case 'F':
		if double { // floats in variable arguments travel as doubles
			return float32(math.Float64frombits(uint64(lo) | uint64(hi)<<32))
		}
		return f32(lo)
	case 'Z':
		return lo&255 != 0
	}
	return int32(lo)
}

func (c *CPU) javaCall(m *jmethod, form int) {
	kinds, ret := argKinds(m.sig)
	var args []any
	p := c.Arg(3)
	word := 3
	for _, k := range kinds {
		wide := k == 'J' || k == 'D' || k == 'F'
		switch form {
		case 0:
			if wide && word&1 != 0 {
				word++
			}
			v := [2]uint32{c.Arg(word)}
			word++
			if wide {
				v[1] = c.Arg(word)
				word++
			}
			args = append(args, javaArg(k, v[0], v[1], true))
		case 1:
			if wide {
				p = (p + 7) &^ 7
				args = append(args, javaArg(k, R32(p), R32(p+4), true))
				p += 8
			} else {
				args = append(args, javaArg(k, R32(p), 0, true))
				p += 4
			}
		case 2:
			args = append(args, javaArg(k, R32(p), R32(p+4), false))
			p += 8
		}
	}
	v, known := javaAnswer(m, args)
	key := m.class + "." + m.name + m.sig
	if javaSeen[key]++; javaSeen[key] <= 2 {
		mark := ""
		if !known {
			mark = "  (default answer)"
		}
		fmt.Fprintf(os.Stderr, "java %s %.200s = %.200v%s\n", key, fmt.Sprint(args), v, mark)
	}
	if v == nil && ret == "Ljava/lang/String;" && !known {
		v = ""
	}
	switch x := v.(type) {
	case nil:
		c.Ret64(0)
	case bool:
		c.Ret(b2u(x))
	case int:
		c.Ret64(uint64(int64(x)))
	case float32:
		c.RetF32(x)
	case float64:
		c.RetF64(x)
	default:
		c.Ret(newRef(v))
	}
}

// jniSet adds a function to the JNI table; call it before StartGame.
func jniSet(i int, f HostFunc) { jniExtra[i] = f }

var jniExtra = map[int]HostFunc{}

func jniInit() {
	set := map[int]HostFunc{}
	at := func(i int, f HostFunc) { set[i] = f }
	for i, f := range jniExtra {
		set[i] = f
	}
	at(4, func(c *CPU) { c.Ret(0x10006) })
	at(6, func(c *CPU) { c.Ret(classRef(Str(c.Arg(1)))) })
	same := func(c *CPU) { c.Ret(c.Arg(1)) }
	zero := func(c *CPU) { c.Ret(0) }
	for _, i := range []int{13, 15, 16, 17, 19, 22, 23, 26, 215, 216, 217, 218, 227, 228} {
		at(i, zero)
	}
	for _, i := range []int{20, 21, 25, 226} {
		at(i, same)
	}
	at(24, func(c *CPU) { c.Ret(b2u(ref(c.Arg(1)) == ref(c.Arg(2)))) })
	at(31, func(c *CPU) {
		n := "java/lang/Object"
		switch o := ref(c.Arg(1)).(type) {
		case *jobject:
			n = o.class
		case string:
			n = "java/lang/String"
		case *jclass:
			n = "java/lang/Class"
		}
		c.Ret(classRef(n))
	})
	at(32, func(c *CPU) { c.Ret(1) })
	id := func(c *CPU) {
		k, ok := ref(c.Arg(1)).(*jclass)
		if !ok {
			k = &jclass{"?"} // a library whose Java half never started
		}
		c.Ret(newRef(&jmethod{k.name, Str(c.Arg(2)), Str(c.Arg(3))}))
	}
	for _, i := range []int{33, 94, 113, 144} {
		at(i, id)
	}
	for i := 28; i <= 30; i++ {
		at(i, func(c *CPU) { c.Ret(newRef(&jobject{ref(c.Arg(1)).(*jclass).name})) })
	}
	for i := 0; i < 30; i++ {
		form := i % 3
		call := func(c *CPU) {
			m, ok := ref(c.Arg(2)).(*jmethod)
			if !ok { // a library whose Java half never started
				c.Ret64(0)
				return
			}
			c.javaCall(m, form)
		}
		at(34+i, call)
		at(114+i, call)
	}
	for i := 0; i < 9; i++ {
		get := func(c *CPU) {
			f := ref(c.Arg(2)).(*jmethod)
			c.javaCall(&jmethod{f.class, f.name, "()" + f.sig}, 0)
		}
		at(95+i, get)
		at(145+i, get)
		at(104+i, zero)
		at(154+i, zero)
	}
	alloc := func(b []byte, flag uint32) uint32 {
		p := Malloc(uint32(len(b)) + 8)
		copy(Mem[p:], b)
		Mem[p+uint32(len(b))] = 0
		Mem[p+uint32(len(b))+1] = 0
		if flag != 0 {
			W8(flag, 1)
		}
		return p
	}
	str := func(h uint32) string { s, _ := ref(h).(string); return s }
	wide := func(s string) []byte {
		var b []byte
		for _, u := range utf16.Encode([]rune(s)) {
			b = le.AppendUint16(b, u)
		}
		return b
	}
	at(164, func(c *CPU) { c.Ret(uint32(len(wide(str(c.Arg(1)))) / 2)) })
	at(165, func(c *CPU) { c.Ret(alloc(wide(str(c.Arg(1))), c.Arg(2))) })
	at(167, func(c *CPU) {
		if c.Arg(1) == 0 {
			c.Ret(0)
			return
		}
		c.Ret(newRef(Str(c.Arg(1))))
	})
	at(168, func(c *CPU) { c.Ret(uint32(len(str(c.Arg(1))))) })
	at(169, func(c *CPU) {
		if c.Arg(1) == 0 {
			c.Ret(0)
			return
		}
		c.Ret(alloc([]byte(str(c.Arg(1))), c.Arg(2)))
	})
	release := func(c *CPU) {
		if c.Arg(2) != 0 {
			Free(c.Arg(2))
		}
	}
	at(166, release)
	at(170, release)
	at(171, func(c *CPU) {
		switch a := ref(c.Arg(1)).(type) {
		case []byte:
			c.Ret(uint32(len(a)))
		case []uint32:
			c.Ret(uint32(len(a)))
		default:
			c.Ret(0)
		}
	})
	at(172, func(c *CPU) { c.Ret(newRef(make([]uint32, c.Arg(1)))) })
	at(173, func(c *CPU) { c.Ret(ref(c.Arg(1)).([]uint32)[c.Arg(2)]) })
	at(174, func(c *CPU) { ref(c.Arg(1)).([]uint32)[c.Arg(2)] = c.Arg(3) })
	at(176, func(c *CPU) { c.Ret(newRef(make([]byte, c.Arg(1)))) })
	at(179, func(c *CPU) { c.Ret(newRef(make([]uint32, c.Arg(1)))) })
	at(184, func(c *CPU) { c.Ret(alloc(ref(c.Arg(1)).([]byte), c.Arg(2))) })
	at(192, func(c *CPU) {
		if c.Arg(3) != 2 {
			b := ref(c.Arg(1)).([]byte)
			copy(b, Bytes(c.Arg(2), uint32(len(b))))
		}
		if c.Arg(3) != 1 {
			Free(c.Arg(2))
		}
	})
	at(200, func(c *CPU) { copy(Bytes(c.Arg(4), c.Arg(3)), ref(c.Arg(1)).([]byte)[c.Arg(2):]) })
	at(208, func(c *CPU) { copy(ref(c.Arg(1)).([]byte)[c.Arg(2):], Bytes(c.Arg(4), c.Arg(3))) })
	at(219, func(c *CPU) { W32(c.Arg(1), jniVM); c.Ret(0) })

	table := func(n int, name string, get func(int) HostFunc) uint32 {
		t := Malloc(uint32(n * 4))
		for i := 0; i < n; i++ {
			W32(t+uint32(i)*4, AddHost(fmt.Sprintf("%s[%d]", name, i), get(i)))
		}
		p := Malloc(8)
		W32(p, t)
		return p
	}
	jniEnv = table(233, "JNIEnv", func(i int) HostFunc { return set[i] })
	env := func(c *CPU) { W32(c.Arg(1), jniEnv); c.Ret(0) }
	jniVM = table(8, "JavaVM", func(i int) HostFunc {
		return map[int]HostFunc{4: env, 5: zero, 6: env, 7: env}[i]
	})
}
