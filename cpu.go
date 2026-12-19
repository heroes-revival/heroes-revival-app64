package main

import (
	"fmt"
	"math/bits"
)

const callReturn = HostBase + 0x0F000000 // reaching it ends CPU.call

// hosts are the functions behind HostBase; AddHost returns a guest address.
var hosts []HostFunc
var hostNames []string

func AddHost(name string, f HostFunc) uint32 {
	hosts = append(hosts, f)
	hostNames = append(hostNames, name)
	return HostBase + uint32(len(hosts)-1)*4
}

func (c *CPU) call(fn uint32, args []uint32) uint32 {
	saved := *c
	sp := c.R[13]
	if len(args) > 4 {
		sp -= uint32(len(args)-4) * 4
	}
	sp &^= 7
	c.R[13] = sp
	for i, a := range args {
		if i < 4 {
			c.R[i] = a
		} else {
			W32(sp+uint32(i-4)*4, a)
		}
	}
	c.R[14] = callReturn
	c.IT = 0
	c.T, c.PC = fn&1 != 0, fn&^1
	c.run()
	r0, r1 := c.R[0], c.R[1]
	steps, fp := c.Steps, c.FPSCR
	*c = saved
	c.Steps, c.FPSCR = steps, fp
	c.R[1] = r1
	return r0
}

// host runs the host function the guest jumped to and returns from it.
func (c *CPU) host() {
	n := (c.PC - HostBase) / 4
	if int(n) >= len(hosts) {
		panic(fmt.Sprintf("jump to unknown host address %#x", c.PC))
	}
	if hosts[n] == nil {
		panic("missing system function: " + hostNames[n])
	}
	hosts[n](c)
	c.T, c.PC = c.R[14]&1 != 0, c.R[14]&^1
}

// interpret runs until the running Call ends, one instruction at a time.
func (c *CPU) interpret() {
	for c.PC != callReturn {
		if c.PC >= HostBase {
			c.host()
			continue
		}
		c.Steps++
		if c.Steps&0x3FFF == 0 {
			Big.Unlock()
			Big.Lock()
			c.exclOn = false // another thread may have run
		}
		if c.T {
			h := uint32(R16(c.PC))
			c.R[15] = c.PC + 4
			cond := uint8(14)
			inIT := c.IT != 0
			if inIT {
				cond = c.IT >> 4
				if c.IT&7 == 0 {
					c.IT = 0
				} else {
					c.IT = c.IT&0xE0 | c.IT<<1&0x1F
				}
			}
			if h>>11 >= 0x1D {
				h = h<<16 | uint32(R16(c.PC+2))
				c.npc = c.PC + 4
				if c.cond(cond) {
					c.thumb32(h)
				}
			} else {
				c.npc = c.PC + 2
				if c.cond(cond) {
					c.thumb16(h, inIT)
				}
			}
		} else {
			w := R32(c.PC)
			c.R[15] = c.PC + 8
			c.npc = c.PC + 4
			if w>>28 == 15 {
				c.armUncond(w)
			} else if c.cond(uint8(w >> 28)) {
				c.arm(w)
			}
		}
		c.PC = c.npc
	}
}

func (c *CPU) bad(w uint32) {
	panic(fmt.Sprintf("unknown instruction %#08x (thumb=%v)", w, c.T))
}

func (c *CPU) cond(k uint8) bool {
	var r bool
	switch k >> 1 {
	case 0:
		r = c.Z
	case 1:
		r = c.C
	case 2:
		r = c.N
	case 3:
		r = c.V
	case 4:
		r = c.C && !c.Z
	case 5:
		r = c.N == c.V
	case 6:
		r = !c.Z && c.N == c.V
	default:
		return true
	}
	return r != (k&1 == 1)
}

// bx changes state by bit 0; set writes a register, and a branch when it is the pc.
func (c *CPU) bx(a uint32) { c.T = a&1 != 0; c.npc = a &^ 1 }
func (c *CPU) set(r, v uint32) {
	if r == 15 {
		if c.T {
			c.npc = v &^ 1
		} else {
			c.bx(v)
		}
		return
	}
	c.R[r] = v
}
func (c *CPU) load(r, v uint32) {
	if r == 15 {
		c.bx(v)
	} else {
		c.R[r] = v
	}
}

func (c *CPU) nz(v uint32) { c.N, c.Z = v>>31 != 0, v == 0 }

func b2u(b bool) uint32 {
	if b {
		return 1
	}
	return 0
}

func add(a, b, cin uint32) (r uint32, cf, vf bool) {
	s := uint64(a) + uint64(b) + uint64(cin)
	r = uint32(s)
	return r, s>>32 != 0, (a^r)&(b^r)>>31 != 0
}

// shift shifts by n (0 = unchanged); kinds lsl, lsr, asr, ror.
func shift(v, kind, n uint32, cin bool) (uint32, bool) {
	if n == 0 {
		return v, cin
	}
	switch kind {
	case 0:
		if n > 32 {
			return 0, false
		}
		return uint32(uint64(v) << n), v>>(32-n)&1 != 0
	case 1:
		if n > 32 {
			return 0, false
		}
		return uint32(uint64(v) >> n), v>>(n-1)&1 != 0
	case 2:
		if n > 31 {
			return uint32(int32(v) >> 31), v>>31 != 0
		}
		return uint32(int32(v) >> n), v>>(n-1)&1 != 0
	}
	r := bits.RotateLeft32(v, -int(n&31))
	return r, r>>31 != 0
}

// immShift is a shift by a constant: 0 means 32 for lsr/asr and rrx for ror.
func (c *CPU) immShift(v, kind, n uint32) (uint32, bool) {
	if n == 0 {
		switch kind {
		case 1, 2:
			n = 32
		case 3:
			return v>>1 | b2u(c.C)<<31, v&1 != 0
		}
	}
	return shift(v, kind, n, c.C)
}

// dp runs a data operation with the ARM opcode numbers (16 = orn).
func (c *CPU) dp(op, rd, a, b uint32, sc, s bool) {
	var r uint32
	cf, vf := sc, c.V
	write := true
	switch op {
	case 0, 8:
		r = a & b
	case 1, 9:
		r = a ^ b
	case 2, 10:
		r, cf, vf = add(a, ^b, 1)
	case 3:
		r, cf, vf = add(b, ^a, 1)
	case 4, 11:
		r, cf, vf = add(a, b, 0)
	case 5:
		r, cf, vf = add(a, b, b2u(c.C))
	case 6:
		r, cf, vf = add(a, ^b, b2u(c.C))
	case 7:
		r, cf, vf = add(b, ^a, b2u(c.C))
	case 12:
		r = a | b
	case 13:
		r = b
	case 14:
		r = a &^ b
	case 15:
		r = ^b
	case 16:
		r = a | ^b
	}
	if op >= 8 && op <= 11 {
		write, s = false, true
	}
	if s {
		c.nz(r)
		c.C, c.V = cf, vf
	}
	if write {
		c.set(rd, r)
	}
}

func sx(v uint32, n uint) uint32 { return uint32(int32(v<<(32-n)) >> (32 - n)) }

func (c *CPU) ldst(op, rt, a uint32) { // order of the Thumb register forms
	switch op {
	case 0:
		W32(a, c.R[rt])
	case 1:
		W16(a, uint16(c.R[rt]))
	case 2:
		W8(a, uint8(c.R[rt]))
	case 3:
		c.load(rt, uint32(int32(int8(R8(a)))))
	case 4:
		c.load(rt, R32(a))
	case 5:
		c.load(rt, uint32(R16(a)))
	case 6:
		c.load(rt, uint32(R8(a)))
	case 7:
		c.load(rt, uint32(int32(int16(R16(a)))))
	default:
		panic("unknown load or store")
	}
}

func (c *CPU) multi(load bool, rn, list, start uint32, wb bool, end uint32) {
	a := start
	if load {
		if wb {
			c.R[rn] = end
		}
		for r := uint32(0); r < 16; r++ {
			if list>>r&1 != 0 {
				c.load(r, R32(a))
				a += 4
			}
		}
		return
	}
	for r := uint32(0); r < 16; r++ {
		if list>>r&1 != 0 {
			W32(a, c.R[r])
			a += 4
		}
	}
	if wb {
		c.R[rn] = end
	}
}

func (c *CPU) thumb16(h uint32, inIT bool) {
	s := !inIT
	lo := h & 7
	mid := h >> 3 & 7
	switch {
	case h < 0x1800: // shift by constant
		r, cf := c.immShift(c.R[mid], h>>11&3, h>>6&31)
		if h>>6 == 0 {
			r, cf = c.R[mid], c.C
		}
		c.dp(13, lo, 0, r, cf, s)
	case h < 0x2000:
		b := h >> 6 & 7
		if h&0x400 == 0 {
			b = c.R[b]
		}
		c.dp([]uint32{4, 2}[h>>9&1], lo, c.R[mid], b, c.C, s)
	case h < 0x4000:
		rd := h >> 8 & 7
		op := []uint32{13, 10, 4, 2}[h>>11&3]
		c.dp(op, rd, c.R[rd], h&0xFF, c.C, s)
	case h < 0x4400:
		a, b := c.R[lo], c.R[mid]
		switch op := h >> 6 & 15; op {
		case 2, 3, 4, 7:
			k := []uint32{2: 0, 3: 1, 4: 2, 7: 3}[op]
			r, cf := shift(a, k, b&255, c.C)
			c.dp(13, lo, 0, r, cf, s)
		case 9:
			c.dp(3, lo, b, 0, c.C, s)
		case 13:
			c.dp(13, lo, 0, a*b, c.C, s)
		default:
			c.dp([]uint32{0, 1, 0, 0, 0, 5, 6, 0, 8, 0, 10, 11, 12, 0, 14, 15}[op], lo, a, b, c.C, s)
		}
	case h < 0x4800:
		rd := h&7 | h>>4&8
		v := c.R[h>>3&15]
		switch h >> 8 & 3 {
		case 0:
			c.set(rd, c.R[rd]+v)
		case 1:
			c.dp(10, 0, c.R[rd], v, c.C, true)
		case 2:
			c.set(rd, v)
		case 3:
			if h&0x80 != 0 {
				c.R[14] = c.npc | 1
			}
			c.bx(v)
		}
	case h < 0x5000:
		c.R[h>>8&7] = R32(c.R[15]&^3 + h&255*4)
	case h < 0x6000:
		c.ldst(h>>9&7, lo, c.R[mid]+c.R[h>>6&7])
	case h < 0x8000:
		n := h >> 6 & 31
		op := []uint32{0, 4, 2, 6}[h>>11&3]
		if h < 0x7000 {
			n *= 4
		}
		c.ldst(op, lo, c.R[mid]+n)
	case h < 0x9000:
		c.ldst([]uint32{1, 5}[h>>11&1], lo, c.R[mid]+h>>6&31*2)
	case h < 0xA000:
		c.ldst([]uint32{0, 4}[h>>11&1], h>>8&7, c.R[13]+h&255*4)
	case h < 0xA800:
		c.R[h>>8&7] = c.R[15]&^3 + h&255*4
	case h < 0xB000:
		c.R[h>>8&7] = c.R[13] + h&255*4
	case h&0xFF00 == 0xB000:
		if h&0x80 == 0 {
			c.R[13] += h & 127 * 4
		} else {
			c.R[13] -= h & 127 * 4
		}
	case h&0xF500 == 0xB100: // cbz, cbnz
		if c.R[lo] == 0 != (h&0x800 != 0) {
			c.npc = c.R[15] + (h>>3&31|h>>4&32)*2
		}
	case h&0xFF00 == 0xB200:
		v := c.R[mid]
		c.R[lo] = []uint32{sx(v, 16), sx(v, 8), v & 0xFFFF, v & 0xFF}[h>>6&3]
	case h&0xFE00 == 0xB400:
		l := h&255 | h&256<<6
		n := uint32(bits.OnesCount32(l)) * 4
		c.multi(false, 13, l, c.R[13]-n, true, c.R[13]-n)
	case h&0xFE00 == 0xBC00:
		l := h&255 | h&256<<7
		c.multi(true, 13, l, c.R[13], true, c.R[13]+uint32(bits.OnesCount32(l))*4)
	case h&0xFFC0 == 0xBA00:
		c.R[lo] = bits.ReverseBytes32(c.R[mid])
	case h&0xFFC0 == 0xBA40:
		c.R[lo] = bits.RotateLeft32(bits.ReverseBytes32(c.R[mid]), 16)
	case h&0xFFC0 == 0xBAC0:
		c.R[lo] = sx(bits.ReverseBytes32(c.R[mid])>>16, 16)
	case h&0xFF00 == 0xBF00:
		if h&15 != 0 {
			c.IT = uint8(h)
		}
	case h&0xF000 == 0xC000:
		rn := h >> 8 & 7
		l := h & 255
		end := c.R[rn] + uint32(bits.OnesCount32(l))*4
		load := h&0x800 != 0
		c.multi(load, rn, l, c.R[rn], !load || l>>rn&1 == 0, end)
	case h&0xF000 == 0xD000 && h>>8&15 < 14:
		if c.cond(uint8(h >> 8 & 15)) {
			c.npc = c.R[15] + sx(h&255, 8)*2
		}
	case h&0xF800 == 0xE000:
		c.npc = c.R[15] + sx(h&0x7FF, 11)*2
	default:
		c.bad(h)
	}
}

func thumbImm(n uint32, cin bool) (uint32, bool) {
	b := n & 255
	switch n >> 8 {
	case 0:
		return b, cin
	case 1:
		return b | b<<16, cin
	case 2:
		return b<<8 | b<<24, cin
	case 3:
		return b * 0x01010101, cin
	}
	r := bits.RotateLeft32(b|128, -int(n>>7))
	return r, r>>31 != 0
}

// dpT is dp with the Thumb-2 operation numbers.
func (c *CPU) dpT(op, rd, rn, b uint32, sc, s bool, w uint32) {
	a := c.R[rn]
	var k uint32
	switch op {
	case 0:
		k = 0
		if rd == 15 && s {
			k = 8
		}
	case 1:
		k = 14
	case 2:
		k = 12
		if rn == 15 {
			k = 13
		}
	case 3:
		k = 16
		if rn == 15 {
			k = 15
		}
	case 4:
		k = 1
		if rd == 15 && s {
			k = 9
		}
	case 8:
		k = 4
		if rd == 15 && s {
			k = 11
		}
	case 10:
		k = 5
	case 11:
		k = 6
	case 13:
		k = 2
		if rd == 15 && s {
			k = 10
		}
	case 14:
		k = 3
	default:
		c.bad(w)
	}
	c.dp(k, rd, a, b, sc, s)
}

func (c *CPU) thumb32(w uint32) {
	h1, h2 := w>>16, w&0xFFFF
	rn, rt, rd, rm := h1&15, h2>>12, h2>>8&15, h2&15
	switch {
	case h1&0xEC00 == 0xEC00: // coprocessor and SIMD, as their ARM twins
		if h1&0xEF00 == 0xEF00 {
			c.neon(0xF2000000 | w>>28&1<<24 | w&0xFFFFFF)
		} else if h1>>8 == 0xEE || h1&0xFE00 == 0xEC00 {
			c.vfp(w)
		} else {
			c.bad(w)
		}
	case h1&0xFE40 == 0xE800: // ldm, stm
		n := uint32(bits.OnesCount32(h2)) * 4
		start, end := c.R[rn], c.R[rn]+n
		if h1&0x100 != 0 {
			start, end = start-n, c.R[rn]-n
		}
		c.multi(h1&0x10 != 0, rn, h2, start, h1&0x20 != 0, end)
	case h1&0xFFF0 == 0xE840:
		c.strex(rd, c.R[rn]+h2&255*4, func(a uint32) { W32(a, c.R[rt]) })
	case h1&0xFFF0 == 0xE850:
		c.R[rt] = R32(c.ldrex(c.R[rn] + h2&255*4))
	case h1&0xFFF0 == 0xE8C0:
		switch h2 >> 4 & 15 {
		case 4:
			c.strex(rm, c.R[rn], func(a uint32) { W8(a, uint8(c.R[rt])) })
		case 5:
			c.strex(rm, c.R[rn], func(a uint32) { W16(a, uint16(c.R[rt])) })
		case 7:
			c.strex(rm, c.R[rn], func(a uint32) { W32(a, c.R[rt]); W32(a+4, c.R[rd]) })
		default:
			c.bad(w)
		}
	case h1&0xFFF0 == 0xE8D0:
		a := c.R[rn]
		switch h2 >> 4 & 15 {
		case 0:
			c.npc = c.R[15] + uint32(R8(a+c.R[rm]))*2
		case 1:
			c.npc = c.R[15] + uint32(R16(a+c.R[rm]*2))*2
		case 4:
			c.R[rt] = uint32(R8(c.ldrex(a)))
		case 5:
			c.R[rt] = uint32(R16(c.ldrex(a)))
		case 7:
			c.ldrex(a)
			c.R[rt], c.R[rd] = R32(a), R32(a+4)
		default:
			c.bad(w)
		}
	case h1&0xFE40 == 0xE840:
		a := c.index(rn, h2&255*4, h1&0x100 != 0, h1&0x80 != 0, h1&0x20 != 0)
		if h1&0x10 != 0 {
			v1, v2 := R32(a), R32(a+4)
			c.R[rt], c.R[rd] = v1, v2
		} else {
			W32(a, c.R[rt])
			W32(a+4, c.R[rd])
		}
	case h1&0xFE00 == 0xEA00:
		op := h1 >> 5 & 15
		n := h2>>10&28 | h2>>6&3
		kind := h2 >> 4 & 3
		if op == 6 { // pkh
			v, _ := c.immShift(c.R[rm], kind, n)
			if kind == 2 {
				c.R[rd] = c.R[rn]&0xFFFF0000 | v&0xFFFF
			} else {
				c.R[rd] = v&0xFFFF0000 | c.R[rn]&0xFFFF
			}
			return
		}
		v, cf := c.immShift(c.R[rm], kind, n)
		c.dpT(op, rd, rn, v, cf, h1&16 != 0, w)
	case h1>>11 == 0x1E && h2&0x8000 == 0:
		imm := h1&0x400<<1 | h2>>4&0x700 | h2&255
		if h1&0x200 == 0 {
			v, cf := thumbImm(imm, c.C)
			c.dpT(h1>>5&15, rd, rn, v, cf, h1&16 != 0, w)
			return
		}
		base := c.R[rn]
		if rn == 15 {
			base &^= 3
		}
		lsb, wd := h2>>10&28|h2>>6&3, h2&31
		switch h1 >> 4 & 31 {
		case 0:
			c.R[rd] = base + imm
		case 10:
			c.R[rd] = base - imm
		case 4:
			c.R[rd] = rn<<12 | imm
		case 12:
			c.R[rd] = c.R[rd]&0xFFFF | (rn<<12|imm)<<16
		case 16, 18, 24, 26:
			v, _ := shift(c.R[rn], h1>>4&2, lsb, false)
			if h1&0x20 != 0 && lsb == 0 {
				c.bad(w)
			}
			c.R[rd] = sat(int64(int32(v)), wd+b2u(h1&0x80 == 0), h1&0x80 != 0)
		case 20:
			c.R[rd] = sx(c.R[rn]>>lsb, uint(wd+1))
		case 28:
			c.R[rd] = uint32(uint64(c.R[rn]>>lsb) & (1<<(wd+1) - 1))
		case 22:
			c.R[rd] = bfi(c.R[rd], c.reg0(rn), lsb, wd)
		default:
			c.bad(w)
		}
	case h1>>11 == 0x1E: // branches and misc
		s := h1 >> 10 & 1
		j1, j2 := h2>>13&1, h2>>11&1
		i1, i2 := 1^j1^s, 1^j2^s
		far := sx(s<<24|i1<<23|i2<<22|h1&0x3FF<<12|h2&0x7FF<<1, 25)
		switch h2 >> 12 & 5 {
		case 5:
			c.R[14] = c.npc | 1
			c.npc = c.R[15] + far
		case 4:
			c.R[14] = c.npc | 1
			c.T = false
			c.npc = c.R[15]&^3 + far&^3
		case 1:
			c.npc = c.R[15] + far
		case 0:
			if k := h1 >> 6 & 15; k < 14 {
				if c.cond(uint8(k)) {
					c.npc = c.R[15] + sx(s<<20|j2<<19|j1<<18|h1&63<<12|h2&0x7FF<<1, 21)
				}
				return
			}
			switch {
			case h1 == 0xF3BF: // barriers
				if h2&0xF0 == 0x20 {
					c.exclOn = false
				}
			case h1 == 0xF3AF: // nop
			default:
				c.bad(w)
			}
		}
	case h1&0xFE00 == 0xF800:
		if h1&0x110 == 0x100 {
			c.neonMem(0xF4000000 | w&0xFFFFFF)
			return
		}
		var a uint32
		switch {
		case rn == 15:
			a = c.R[15]&^3 - h2&0xFFF
			if h1&0x80 != 0 {
				a = c.R[15]&^3 + h2&0xFFF
			}
		case h1&0x80 != 0:
			a = c.R[rn] + h2&0xFFF
		case h2&0x800 != 0:
			a = c.index(rn, h2&255, h2&0x400 != 0, h2&0x200 != 0, h2&0x100 != 0)
		case h2&0xFC0 == 0:
			a = c.R[rn] + c.R[rm]<<(h2>>4&3)
		default:
			c.bad(w)
		}
		size := h1 >> 5 & 3
		if h1&0x10 == 0 {
			c.ldst([]uint32{2, 1, 0, 8}[size], rt, a)
		} else if rt == 15 && size != 2 { // pld
		} else if h1&0x100 != 0 {
			c.ldst([]uint32{3, 7, 8, 8}[size], rt, a)
		} else {
			c.ldst([]uint32{6, 5, 4, 8}[size], rt, a)
		}
	case h1&0xFF80 == 0xFA00 && h2&0xF0F0 == 0xF000:
		r, cf := shift(c.R[rn], h1>>5&3, c.R[rm]&255, c.C)
		c.dp(13, rd, 0, r, cf, h1&16 != 0)
	case h1&0xFF80 == 0xFA00 && h2&0xF080 == 0xF080:
		c.extend(h1>>4&7, rd, rn, bits.RotateLeft32(c.R[rm], -int(h2>>4&3*8)), w)
	case h1&0xFFF0 == 0xFAB0 && h2&0xF0F0 == 0xF080:
		c.R[rd] = uint32(bits.LeadingZeros32(c.R[rm]))
	case h1&0xFFF0 == 0xFA90 && h2&0xF0C0 == 0xF080:
		v := c.R[rm]
		r := bits.ReverseBytes32(v)
		c.R[rd] = []uint32{r, bits.RotateLeft32(r, 16), bits.Reverse32(v), sx(r>>16, 16)}[h2>>4&3]
	case h1&0xFF80 == 0xFB00:
		a, b := c.R[rn], c.R[rm]
		acc := uint32(0)
		if rt != 15 {
			acc = c.R[rt]
		}
		half := func(v, top uint32) int64 { return int64(int16(v >> (16 * top))) }
		op2 := h2 >> 4 & 15
		switch h1 >> 4 & 7 {
		case 0:
			if op2 == 1 {
				c.R[rd] = c.R[rt] - a*b
			} else {
				c.R[rd] = a*b + acc
			}
		case 1:
			c.R[rd] = uint32(half(a, op2>>1&1)*half(b, op2&1)) + acc
		case 2:
			c.R[rd] = uint32(half(a, 0)*half(b, op2&1)+half(a, 1)*half(b, 1-op2&1)) + acc
		case 3:
			c.R[rd] = uint32(int64(int32(a))*half(b, op2&1)>>16) + acc
		case 4:
			c.R[rd] = uint32(half(a, 0)*half(b, op2&1)-half(a, 1)*half(b, 1-op2&1)) + acc
		case 5:
			c.R[rd] = uint32((int64(acc)<<32 + int64(int32(a))*int64(int32(b)) + int64(op2&1)<<31) >> 32)
		case 7:
			for i := 0; i < 32; i += 8 {
				d := int32(a>>i&255) - int32(b>>i&255)
				acc += uint32(max(d, -d))
			}
			c.R[rd] = acc
		default:
			c.bad(w)
		}
	case h1&0xFF80 == 0xFB80:
		c.long([]uint32{2, 9, 0, 9, 3, 9, 1, 9}[h1>>4&7], rt, rd, rn, rm, h2, w)
	default:
		c.bad(w)
	}
}

func (c *CPU) reg0(r uint32) uint32 {
	if r == 15 {
		return 0
	}
	return c.R[r]
}

func bfi(d, n, lsb, msb uint32) uint32 {
	m := uint32(uint64(1)<<(msb+1) - 1<<lsb)
	return d&^m | n<<lsb&m
}

func sat(v int64, n uint32, unsigned bool) uint32 {
	lo, hi := -(int64(1) << (n - 1)), int64(1)<<(n-1)-1
	if unsigned {
		lo, hi = 0, int64(1)<<n-1
	}
	return uint32(min(max(v, lo), hi))
}

// long: 0 umull, 1 umlal, 2 smull, 3 smlal.
func (c *CPU) long(op, lo, hi, rn, rm, h2, w uint32) {
	var r uint64
	switch op {
	case 0, 1:
		if op == 1 && h2&0xF0 == 0x60 { // umaal
			r = uint64(c.R[rn])*uint64(c.R[rm]) + uint64(c.R[lo]) + uint64(c.R[hi])
			c.R[lo], c.R[hi] = uint32(r), uint32(r>>32)
			return
		}
		r = uint64(c.R[rn]) * uint64(c.R[rm])
	case 2, 3:
		r = uint64(int64(int32(c.R[rn])) * int64(int32(c.R[rm])))
	default:
		c.bad(w)
	}
	if h2&0xF0 != 0 && c.T {
		c.bad(w)
	}
	if op&1 != 0 {
		r += uint64(c.R[lo]) | uint64(c.R[hi])<<32
	}
	c.R[lo], c.R[hi] = uint32(r), uint32(r>>32)
}

// extend: 0 sxth, 1 uxth, 2 sxtb16, 3 uxtb16, 4 sxtb, 5 uxtb; with rn it adds.
func (c *CPU) extend(op, rd, rn, v, w uint32) {
	switch op {
	case 0:
		v = sx(v, 16)
	case 1:
		v &= 0xFFFF
	case 3:
		v &= 0xFF00FF
		if rn != 15 {
			c.bad(w)
		}
	case 4:
		v = sx(v, 8)
	case 5:
		v &= 0xFF
	default:
		c.bad(w)
	}
	c.R[rd] = c.reg0(rn) + v
}

func (c *CPU) index(rn, n uint32, pre, up, wb bool) uint32 {
	b := c.R[rn]
	if rn == 15 {
		b &^= 3
	}
	o := b - n
	if up {
		o = b + n
	}
	if wb || !pre {
		c.R[rn] = o
	}
	if pre {
		return o
	}
	return b
}

func (c *CPU) ldrex(a uint32) uint32 { c.excl, c.exclOn = a, true; return a }

// strex: threads only change places between instructions, so the reservation
// is dropped whenever another thread gets its turn.
func (c *CPU) strex(rd, a uint32, store func(uint32)) {
	if !c.exclOn || c.excl != a {
		c.R[rd] = 1
		return
	}
	store(a)
	c.exclOn = false
	c.R[rd] = 0
}

func (c *CPU) armUncond(w uint32) {
	switch {
	case w>>25 == 0x79:
		c.neon(w)
	case w>>24 == 0xF4 && w&0x100000 == 0:
		c.neonMem(w)
	case w>>25 == 0x7D: // blx
		c.R[14] = c.npc
		c.T = true
		c.npc = c.R[15] + sx(w&0xFFFFFF, 24)*4 + w>>23&2
	case w&0xFD70F000 == 0xF550F000: // pld
	case w&0xFFFFFF00 == 0xF57FF000: // barriers, clrex
	default:
		c.bad(w)
	}
}

func (c *CPU) arm(w uint32) {
	rn, rd, rs, rm := w>>16&15, w>>12&15, w>>8&15, w&15
	s := w&(1<<20) != 0
	switch w >> 25 & 7 {
	case 0:
		if w&0x90 == 0x90 {
			c.armExtra(w)
			return
		}
		if w&0x01900000 == 0x01000000 {
			switch {
			case w&0x0FFFFFD0 == 0x012FFF10:
				v := c.R[rm]
				if w&0x20 != 0 {
					c.R[14] = c.npc
				}
				c.bx(v)
			case w&0x0FFF0FF0 == 0x016F0F10:
				c.R[rd] = uint32(bits.LeadingZeros32(c.R[rm]))
			case w&0x0F900090 == 0x01000080: // half multiplies
				half := func(v, top uint32) int64 { return int64(int16(v >> (16 * top))) }
				a, b := c.R[rm], c.R[rs]
				x, y := w>>5&1, w>>6&1
				switch w >> 21 & 3 {
				case 0:
					c.R[rn] = uint32(half(a, x)*half(b, y)) + c.R[rd]
				case 1:
					c.R[rn] = uint32(int64(int32(a)) * half(b, y) >> 16)
					if x == 0 {
						c.R[rn] += c.R[rd]
					}
				case 3:
					c.R[rn] = uint32(half(a, x) * half(b, y))
				default:
					c.bad(w)
				}
			default:
				c.bad(w)
			}
			return
		}
		v := c.R[rm]
		var cf bool
		a := c.R[rn]
		if w&0x10 != 0 {
			v, cf = shift(v, w>>5&3, c.R[rs]&255, c.C)
			if rn == 15 || rm == 15 {
				c.bad(w)
			}
		} else {
			v, cf = c.immShift(v, w>>5&3, w>>7&31)
			if w&0xFE0 == 0 {
				v, cf = c.R[rm], c.C
			}
		}
		c.dp(w>>21&15, rd, a, v, cf, s)
	case 1:
		imm := w>>4&0xF000 | w&0xFFF
		switch w >> 20 & 31 {
		case 16:
			c.R[rd] = imm
			return
		case 20:
			c.R[rd] = c.R[rd]&0xFFFF | imm<<16
			return
		case 18:
			if w&0xFFFFF != 0xF000 {
				c.bad(w)
			}
			return
		case 22:
			c.bad(w)
		}
		v, cf := shift(w&255, 3, w>>7&30, c.C)
		c.dp(w>>21&15, rd, c.R[rn], v, cf, s)
	case 2, 3:
		n := w & 0xFFF
		if w&(1<<25) != 0 {
			if w&16 != 0 {
				c.armMedia(w)
				return
			}
			n, _ = c.immShift(c.R[rm], w>>5&3, w>>7&31)
			if w&0xFE0 == 0 {
				n = c.R[rm]
			}
		}
		v := c.R[rd]
		a := c.index(rn, n, w&(1<<24) != 0, w&(1<<23) != 0, w&(1<<21) != 0)
		switch {
		case s && w&(1<<22) != 0:
			c.load(rd, uint32(R8(a)))
		case s:
			c.load(rd, R32(a))
		case w&(1<<22) != 0:
			W8(a, uint8(v))
		default:
			W32(a, v)
		}
	case 4:
		l := w & 0xFFFF
		n := uint32(bits.OnesCount32(l)) * 4
		b := c.R[rn]
		start, end := b, b+n
		if w&(1<<23) == 0 {
			start, end = b-n, b-n
			if w&(1<<24) == 0 {
				start += 4
			}
		} else if w&(1<<24) != 0 {
			start += 4
		}
		c.multi(s, rn, l, start, w&(1<<21) != 0, end)
	case 5:
		if w&(1<<24) != 0 {
			c.R[14] = c.npc
		}
		c.npc = c.R[15] + sx(w&0xFFFFFF, 24)*4
	case 6, 7:
		if w>>24&15 == 15 {
			c.bad(w)
		}
		c.vfp(w)
	}
}

func (c *CPU) armExtra(w uint32) {
	rn, rd, rs, rm := w>>16&15, w>>12&15, w>>8&15, w&15
	s := w&(1<<20) != 0
	if w&0x60 == 0 {
		switch op := w >> 20 & 31; op {
		case 0, 1:
			c.R[rn] = c.R[rm] * c.R[rs]
		case 2, 3:
			c.R[rn] = c.R[rm]*c.R[rs] + c.R[rd]
		case 6:
			c.R[rn] = c.R[rd] - c.R[rm]*c.R[rs]
		case 4:
			c.long(1, rd, rn, rm, rs, 0x60, w)
		case 8, 9, 10, 11, 12, 13, 14, 15:
			c.long(op>>1&3, rd, rn, rm, rs, 0, w)
			if s {
				c.N, c.Z = c.R[rn]>>31 != 0, c.R[rn]|c.R[rd] == 0
			}
			return
		case 24:
			c.strex(rd, c.R[rn], func(a uint32) { W32(a, c.R[rm]) })
		case 25:
			c.R[rd] = R32(c.ldrex(c.R[rn]))
		case 26:
			c.strex(rd, c.R[rn], func(a uint32) { W32(a, c.R[rm]); W32(a+4, c.R[rm+1]) })
		case 27:
			a := c.ldrex(c.R[rn])
			c.R[rd], c.R[rd+1] = R32(a), R32(a+4)
		case 28:
			c.strex(rd, c.R[rn], func(a uint32) { W8(a, uint8(c.R[rm])) })
		case 29:
			c.R[rd] = uint32(R8(c.ldrex(c.R[rn])))
		case 30:
			c.strex(rd, c.R[rn], func(a uint32) { W16(a, uint16(c.R[rm])) })
		case 31:
			c.R[rd] = uint32(R16(c.ldrex(c.R[rn])))
		case 16, 20:
			a, v := c.R[rn], c.R[rm]
			if op == 16 {
				o := R32(a)
				W32(a, v)
				c.R[rd] = o
			} else {
				o := R8(a)
				W8(a, uint8(v))
				c.R[rd] = uint32(o)
			}
		default:
			c.bad(w)
		}
		if s && w>>20&31 < 4 {
			c.nz(c.R[rn])
		}
		return
	}
	n := rs<<4 | rm
	if w&(1<<22) == 0 {
		n = c.R[rm]
	}
	v, v2 := c.R[rd], c.R[(rd+1)&15]
	a := c.index(rn, n, w&(1<<24) != 0, w&(1<<23) != 0, w&(1<<21) != 0)
	switch w >> 5 & 3 {
	case 1:
		if s {
			c.load(rd, uint32(R16(a)))
		} else {
			W16(a, uint16(v))
		}
	case 2:
		if s {
			c.load(rd, uint32(int32(int8(R8(a)))))
		} else {
			x, y := R32(a), R32(a+4)
			c.R[rd], c.R[rd+1] = x, y
		}
	case 3:
		if s {
			c.load(rd, uint32(int32(int16(R16(a)))))
		} else {
			W32(a, v)
			W32(a+4, v2)
		}
	}
}

func (c *CPU) armMedia(w uint32) {
	rn, rd, rm := w>>16&15, w>>12&15, w&15
	op := w >> 20 & 31
	switch {
	case op >= 8 && op < 16 && w&0xF0 == 0x70:
		k := []uint32{2, 9, 4, 0, 3, 9, 5, 1}[op-8]
		c.extend(k, rd, rn, bits.RotateLeft32(c.R[rm], -int(w>>10&3*8)), w)
	case op == 8 && w&0x30 == 0x10:
		v, _ := c.immShift(c.R[rm], w>>5&2, w>>7&31)
		if w&0xFC0 == 0 {
			v = c.R[rm]
		}
		if w&0x40 != 0 {
			c.R[rd] = c.R[rn]&0xFFFF0000 | v&0xFFFF
		} else {
			c.R[rd] = v&0xFFFF0000 | c.R[rn]&0xFFFF
		}
	case (op&0x1E == 10 || op&0x1E == 14) && w&0x30 == 0x10:
		v, _ := shift(c.R[rm], w>>5&2, w>>7&31, false)
		if w&0x40 != 0 && w>>7&31 == 0 {
			c.bad(w)
		}
		u := op&4 != 0
		c.R[rd] = sat(int64(int32(v)), w>>16&31+b2u(!u), u)
	case op == 11 && w&0xF0 == 0x30:
		c.R[rd] = bits.ReverseBytes32(c.R[rm])
	case op == 11 && w&0xF0 == 0xB0:
		c.R[rd] = bits.RotateLeft32(bits.ReverseBytes32(c.R[rm]), 16)
	case op == 15 && w&0xF0 == 0x30:
		c.R[rd] = bits.Reverse32(c.R[rm])
	case op == 15 && w&0xF0 == 0xB0:
		c.R[rd] = sx(bits.ReverseBytes32(c.R[rm])>>16, 16)
	case op&0x1E == 26 && w&0x70 == 0x50:
		c.R[rd] = sx(c.R[rm]>>(w>>7&31), uint(w>>16&31+1))
	case op&0x1E == 30 && w&0x70 == 0x50:
		c.R[rd] = uint32(uint64(c.R[rm]>>(w>>7&31)) & (1<<(w>>16&31+1) - 1))
	case op&0x1E == 28 && w&0x70 == 0x10:
		lsb := w >> 7 & 31
		c.R[rd] = bfi(c.R[rd], c.reg0(rm), lsb, w>>16&31)
	case op == 21 && w&0xD0 == 0x10:
		acc := int64(0)
		if rd != 15 {
			acc = int64(int32(c.R[rd]))
		}
		c.R[rn] = uint32((acc<<32 + int64(int32(c.R[rm]))*int64(int32(c.R[w>>8&15])) + int64(w>>5&1)<<31) >> 32)
	default:
		c.bad(w)
	}
}
