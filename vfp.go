package main

import (
	"math"
	"math/bits"
)

func f32(v uint32) float32 { return math.Float32frombits(v) }
func u32(v float32) uint32 { return math.Float32bits(v) }

func (c *CPU) d(n uint32) uint64       { return uint64(c.S[2*n]) | uint64(c.S[2*n+1])<<32 }
func (c *CPU) setD(n uint32, v uint64) { c.S[2*n], c.S[2*n+1] = uint32(v), uint32(v>>32) }

func toInt(f float64, signed bool) uint32 {
	switch {
	case f != f:
		return 0
	case signed:
		return uint32(int32(min(max(f, math.MinInt32), math.MaxInt32)))
	}
	return uint32(uint64(min(max(f, 0), math.MaxUint32)))
}

func (c *CPU) round(f float64) float64 {
	switch c.FPSCR >> 22 & 3 {
	case 1:
		return math.Ceil(f)
	case 2:
		return math.Floor(f)
	case 3:
		return math.Trunc(f)
	}
	return math.RoundToEven(f)
}

func (c *CPU) vfp(w uint32) {
	cp := w >> 8 & 15
	if cp != 10 && cp != 11 {
		c.bad(w)
	}
	dbl := cp == 11
	D, N, M := w>>22&1, w>>7&1, w>>5&1
	vd, vn, vm := w>>12&15, w>>16&15, w&15
	if w>>25&7 == 6 {
		if w&0x0FE00000 == 0x0C400000 {
			m := vm<<1 | M
			if dbl {
				m = (M<<4 | vm) * 2
			}
			if w&(1<<20) != 0 {
				c.R[vd], c.R[vn] = c.S[m], c.S[m+1]
			} else {
				c.S[m], c.S[m+1] = c.R[vd], c.R[vn]
			}
			return
		}
		P, U, W, L := w>>24&1, w>>23&1, w>>21&1, w>>20&1
		n := w & 255
		r := vd<<1 | D
		if dbl {
			r = (D<<4 | vd) * 2
		}
		base := c.R[vn]
		if vn == 15 {
			base &^= 3
		}
		a, count := base, n
		if U == 0 {
			a -= n * 4
		} else if P == 1 {
			a += n * 4
		}
		if P == 1 && W == 0 {
			count = 1 + b2u(dbl)
		} else {
			if W == 1 {
				c.R[vn] = base + n*4
				if U == 0 {
					c.R[vn] = base - n*4
				}
			}
			if dbl {
				count &^= 1
			}
		}
		for i := uint32(0); i < count; i++ {
			if L == 1 {
				c.S[r+i] = R32(a + i*4)
			} else {
				W32(a+i*4, c.S[r+i])
			}
		}
		return
	}
	if w&16 != 0 {
		c.vmove(w, dbl, vd, vn, N, D)
		return
	}
	op := w>>21&4 | w>>20&3
	neg := w&0x40 != 0
	if dbl {
		d, n, m := D<<4|vd, N<<4|vn, M<<4|vm
		a, b, x := math.Float64frombits(c.d(n)), math.Float64frombits(c.d(m)), math.Float64frombits(c.d(d))
		if op == 7 {
			c.vext(w, true)
			return
		}
		c.setD(d, math.Float64bits(fop(op, neg, x, a, b, c, w)))
		return
	}
	d, n, m := vd<<1|D, vn<<1|N, vm<<1|M
	if op == 7 {
		c.vext(w, false)
		return
	}
	c.S[d] = u32(fop(op, neg, f32(c.S[d]), f32(c.S[n]), f32(c.S[m]), c, w))
}

func fop[F float32 | float64](op uint32, neg bool, d, a, b F, c *CPU, w uint32) F {
	switch op {
	case 0:
		p := F(a * b)
		if neg {
			return d - p
		}
		return d + p
	case 1:
		p := F(a * b)
		if neg {
			return -d - p
		}
		return -d + p
	case 2:
		p := F(a * b)
		if neg {
			return -p
		}
		return p
	case 3:
		if neg {
			return a - b
		}
		return a + b
	case 4:
		if !neg {
			return a / b
		}
	}
	c.bad(w)
	return 0
}

func vfpImm64(b uint32) uint64 {
	e := uint64(0x3FC)
	if b&64 == 0 {
		e = 0x400
	}
	return uint64(b>>7)<<63 | (e|uint64(b>>4&3))<<52 | uint64(b&15)<<48
}

func (c *CPU) vext(w uint32, dbl bool) {
	D, M := w>>22&1, w>>5&1
	vd, vm := w>>12&15, w&15
	sd, sm, dd, dm := vd<<1|D, vm<<1|M, D<<4|vd, M<<4|vm
	get := func() float64 {
		if dbl {
			return math.Float64frombits(c.d(dm))
		}
		return float64(f32(c.S[sm]))
	}
	put := func(v uint64) {
		if dbl {
			c.setD(dd, v)
		} else {
			c.S[sd] = uint32(v)
		}
	}
	raw, top := uint64(c.S[sm]), uint64(1)<<31
	if dbl {
		raw, top = c.d(dm), 1<<63
	}
	o2, t := w>>16&15, w>>7&1
	if w&0x40 == 0 {
		v := vfpImm64(w>>12&0xF0 | w&15)
		if !dbl {
			v = uint64(u32(float32(math.Float64frombits(v))))
		}
		put(v)
		return
	}
	switch o2 {
	case 0:
		if t == 1 {
			raw &^= top
		}
		put(raw)
	case 1:
		if t == 0 {
			put(raw ^ top)
		} else if dbl {
			put(math.Float64bits(math.Sqrt(get())))
		} else {
			put(uint64(u32(float32(math.Sqrt(get())))))
		}
	case 4, 5:
		b := 0.0
		if o2 == 4 {
			b = get()
		}
		a := float64(f32(c.S[sd]))
		if dbl {
			a = math.Float64frombits(c.d(dd))
		}
		f := uint32(3)
		if a == b {
			f = 6
		} else if a < b {
			f = 8
		} else if a > b {
			f = 2
		}
		c.FPSCR = c.FPSCR&0x0FFFFFFF | f<<28
	case 7:
		if t == 0 {
			c.bad(w)
		}
		if dbl {
			c.S[sd] = u32(float32(get()))
		} else {
			c.setD(dd, math.Float64bits(get()))
		}
	case 8:
		v := float64(c.S[sm])
		if t == 1 {
			v = float64(int32(c.S[sm]))
		}
		if dbl {
			c.setD(dd, math.Float64bits(v))
		} else if t == 1 {
			c.S[sd] = u32(float32(int32(c.S[sm])))
		} else {
			c.S[sd] = u32(float32(c.S[sm]))
		}
	case 12, 13:
		v := get()
		if t == 0 {
			v = c.round(v)
		}
		c.S[sd] = toInt(v, o2 == 13)
	case 10, 11, 14, 15: // fixed point
		size := uint(16)
		if t == 1 {
			size = 32
		}
		frac := int(size) - int(vm<<1|M)
		cur := uint32(0)
		var val float64
		if dbl {
			val = math.Float64frombits(c.d(dd))
			cur = c.S[2*dd]
		} else {
			val = float64(f32(c.S[sd]))
			cur = c.S[sd]
		}
		var r float64
		if o2 < 14 {
			if o2 == 10 {
				r = float64(int32(sx(cur, size)))
			} else {
				r = float64(uint32(uint64(cur) & (1<<size - 1)))
			}
			r = math.Ldexp(r, -frac)
			if dbl {
				put(math.Float64bits(r))
			} else {
				put(uint64(u32(float32(r))))
			}
			return
		}
		r = math.Trunc(math.Ldexp(val, frac))
		var i uint32
		if size == 32 {
			i = toInt(r, o2 == 14)
		} else if o2 == 14 {
			i = uint32(int32(min(max(r, -32768), 32767)))
		} else {
			i = uint32(min(max(r, 0), 65535))
		}
		if dbl {
			v := uint64(i)
			if o2 == 14 {
				v = uint64(int64(int32(i)))
			}
			put(v)
		} else {
			put(uint64(i))
		}
	default:
		c.bad(w)
	}
}

func (c *CPU) vmove(w uint32, dbl bool, rt, vn, N, D uint32) {
	load := w&(1<<20) != 0
	op := w >> 21 & 7
	if !dbl {
		switch {
		case op == 0:
			if load {
				c.R[rt] = c.S[vn<<1|N]
			} else {
				c.S[vn<<1|N] = c.R[rt]
			}
		case op == 7 && vn == 1:
			if !load {
				c.FPSCR = c.R[rt]
			} else if rt == 15 {
				f := c.FPSCR
				c.N, c.Z, c.C, c.V = f>>31 != 0, f>>30&1 != 0, f>>29&1 != 0, f>>28&1 != 0
			} else {
				c.R[rt] = c.FPSCR
			}
		case op == 7 && load && vn == 0:
			c.R[rt] = 0x410330A0
		default:
			c.bad(w)
		}
		return
	}
	d := N<<4 | vn
	if !load && op >= 4 { // vdup
		v := c.R[rt]
		if w&(1<<22) != 0 {
			v = v & 255 * 0x01010101
		} else if w&32 != 0 {
			v = v & 0xFFFF * 0x10001
		}
		for i := uint32(0); i < 2+w>>21&1*2; i++ {
			c.S[2*d+i] = v
		}
		return
	}
	o1, o2 := w>>21&3, w>>5&3
	word := 2*d + o1&1
	var sh, size uint32
	switch {
	case o1&2 != 0:
		sh, size = o2*8, 8
	case o2&1 != 0:
		sh, size = o2>>1*16, 16
	case o2 == 0:
		size = 32
	default:
		c.bad(w)
	}
	m := uint32(uint64(1)<<size - 1)
	if !load {
		c.S[word] = c.S[word]&^(m<<sh) | c.R[rt]&m<<sh
		return
	}
	v := c.S[word] >> sh & m
	if w&(1<<23) == 0 {
		v = sx(v, uint(size))
	}
	c.R[rt] = v
}

// neonMem: vld1..vst4, multiple structures, one lane, or one to all lanes.
func (c *CPU) neonMem(w uint32) {
	d := w>>18&16 | w>>12&15
	rn, rm := w>>16&15, w&15
	load := w&(1<<21) != 0
	a := c.R[rn]
	var total uint32
	b := func(reg, i, n uint32, addr uint32) { // n bytes of reg at byte i
		for k := uint32(0); k < n; k++ {
			s, sh := &c.S[2*reg+(i+k)/4], (i+k)%4*8
			if load {
				*s = *s&^(255<<sh) | uint32(R8(addr+k))<<sh
			} else {
				W8(addr+k, uint8(*s>>sh))
			}
		}
	}
	if w&(1<<23) == 0 {
		type form struct{ regs, elems, step uint32 }
		f, ok := map[uint32]form{7: {1, 1, 1}, 10: {2, 1, 1}, 6: {3, 1, 1}, 2: {4, 1, 1}, 8: {1, 2, 1}, 9: {1, 2, 2}, 3: {2, 2, 2}, 4: {1, 3, 1}, 5: {1, 3, 2}, 0: {1, 4, 1}, 1: {1, 4, 2}}[w>>8&15]
		if !ok {
			c.bad(w)
		}
		n := uint32(1) << (w >> 6 & 3)
		for r := uint32(0); r < f.regs; r++ {
			for i := uint32(0); i < 8; i += n {
				for e := uint32(0); e < f.elems; e++ {
					b(d+r+e*f.step, i, n, a+total)
					total += n
				}
			}
		}
	} else {
		size, elems := w>>10&3, w>>8&3+1
		if size == 3 {
			n, step := uint32(1)<<(w>>6&3), w>>5&1+1
			if n > 4 || !load {
				c.bad(w)
			}
			regs := uint32(1)
			if elems == 1 {
				regs, step = step, 1
			}
			for e := uint32(0); e < elems; e++ {
				for r := uint32(0); r < regs; r++ {
					for i := uint32(0); i < 8; i += n {
						b(d+e*step+r, i, n, a+total)
					}
				}
				total += n
			}
		} else {
			n := uint32(1) << size
			idx, step := w>>5&7>>size, uint32(1)
			if size == 1 && w&32 != 0 || size == 2 && w&64 != 0 {
				step = 2
			}
			for e := uint32(0); e < elems; e++ {
				b(d+e*step, idx*n, n, a+total)
				total += n
			}
		}
	}
	if rm == 13 {
		c.R[rn] = a + total
	} else if rm != 15 {
		c.R[rn] = a + c.R[rm]
	}
}

// neon does the few SIMD operations these libraries use; the rest stops.
func (c *CPU) neon(w uint32) {
	d, n, m := w>>18&16|w>>12&15, w>>3&16|w>>16&15, w>>1&16|w&15
	u, q, size := w>>24&1, w>>6&1, w>>20&3
	if w&(1<<23) == 0 { // three registers of one size
		words := 2 + 2*q
		op := w>>7&30 | w>>4&1
		each := func(f func(x, y, z uint32) uint32) {
			var r [4]uint32
			for i := uint32(0); i < words; i++ {
				r[i] = f(c.S[2*d+i], c.S[2*n+i], c.S[2*m+i])
			}
			copy(c.S[2*d:2*d+words], r[:words])
		}
		lanes := func(f func(x, y, z uint32, bits uint) uint32) {
			if size == 3 {
				c.bad(w)
			}
			b := uint(8) << size
			each(func(x, y, z uint32) uint32 {
				var r uint32
				k := uint32(uint64(1)<<b - 1)
				for s := uint(0); s < 32; s += b {
					r |= f(x>>s&k, y>>s&k, z>>s&k, b) & k << s
				}
				return r
			})
		}
		fl := func(f func(x, y, z float32) float32) {
			each(func(x, y, z uint32) uint32 { return u32(f(f32(x), f32(y), f32(z))) })
		}
		mask := func(b bool) uint32 { return -b2u(b) }
		switch {
		case op == 3:
			each(func(x, y, z uint32) uint32 {
				switch u<<2 | size {
				case 0:
					return y & z
				case 1:
					return y &^ z
				case 2:
					return y | z
				case 3:
					return y | ^z
				case 4:
					return y ^ z
				case 5:
					return y&x | z&^x
				case 6:
					return y&z | x&^z
				}
				return x&z | y&^z
			})
		case op == 16 && size < 3:
			lanes(func(x, y, z uint32, b uint) uint32 { return y + z - 2*u*z })
		case op == 16:
			r := [2]uint64{}
			for i := uint32(0); i <= q; i++ {
				z := c.d(m + i)
				if u == 1 {
					z = -z
				}
				r[i] = c.d(n+i) + z
			}
			for i := uint32(0); i <= q; i++ {
				c.setD(d+i, r[i])
			}
		case op == 18:
			lanes(func(x, y, z uint32, b uint) uint32 {
				if u == 1 {
					return x - y*z
				}
				return x + y*z
			})
		case op == 19 && u == 0:
			lanes(func(x, y, z uint32, b uint) uint32 { return y * z })
		case op == 17 && u == 1:
			lanes(func(x, y, z uint32, b uint) uint32 { return mask(y == z) })
		case op == 17:
			lanes(func(x, y, z uint32, b uint) uint32 { return mask(y&z != 0) })
		case op == 6 || op == 7 || op == 12 || op == 13:
			lanes(func(x, y, z uint32, b uint) uint32 {
				less := int32(sx(y, b)) < int32(sx(z, b))
				if u == 1 {
					less = y < z
				}
				switch {
				case op == 6:
					return mask(!less && y != z)
				case op == 7:
					return mask(!less)
				case less == (op == 12):
					return z
				}
				return y
			})
		case op == 26 && u == 0:
			fl(func(x, y, z float32) float32 {
				if size >= 2 {
					return y - z
				}
				return y + z
			})
		case op == 27 && u == 0:
			fl(func(x, y, z float32) float32 {
				if size >= 2 {
					return x - float32(y*z)
				}
				return x + float32(y*z)
			})
		case op == 27 && size == 0:
			fl(func(x, y, z float32) float32 { return y * z })
		case op == 30 && u == 0:
			fl(func(x, y, z float32) float32 {
				if size >= 2 {
					return min(y, z)
				}
				return max(y, z)
			})
		default:
			c.bad(w)
		}
		return
	}
	if w&0x380090 == 0x10 { // constant
		v := uint64(u<<7 | w>>12&0x70 | w&15)
		cm, op := w>>8&15, w>>5&1
		var r uint64
		rep := func(x, b uint64) uint64 {
			for ; b < 64; b *= 2 {
				x |= x << b
			}
			return x
		}
		switch {
		case cm < 8:
			r = rep(v<<(cm>>1*8), 32)
		case cm < 12:
			r = rep(v<<(cm>>1&1*8), 16)
		case cm == 12:
			r = rep(v<<8|0xFF, 32)
		case cm == 13:
			r = rep(v<<16|0xFFFF, 32)
		case cm == 14 && op == 0:
			r = rep(v, 8)
		case cm == 14:
			for i := 0; i < 8; i++ {
				if v>>i&1 != 0 {
					r |= 255 << (8 * i)
				}
			}
		case op == 0:
			r = rep(uint64(u32(float32(math.Float64frombits(vfpImm64(uint32(v)))))), 32)
		default:
			c.bad(w)
		}
		for i := uint32(0); i <= q; i++ {
			x := c.d(d + i)
			switch {
			case cm < 12 && cm&1 == 1 && op == 0:
				x |= r
			case cm < 12 && cm&1 == 1:
				x &^= r
			case op == 1 && cm != 14:
				x = ^r
			default:
				x = r
			}
			c.setD(d+i, x)
		}
		return
	}
	if w&0x90 == 0x10 || w&0x90 == 0x90 { // shifts by a constant
		op := w >> 8 & 15
		l := w>>1&64 | w>>16&63
		size := uint32(31 - bits.LeadingZeros32(l>>3))
		esz := uint32(8) << size
		if op > 5 || op > 1 && op < 5 {
			c.bad(w)
		}
		for i := uint32(0); i <= q; i++ {
			x, old := c.d(m+i), c.d(d+i)
			var r uint64
			k := uint64(1)<<esz - 1
			for s := uint32(0); s < 64; s += esz {
				e, o := x>>s&k, old>>s&k
				var v uint64
				if op == 5 {
					n := l - esz
					v = e << n
					if u == 1 {
						v |= o & (1<<n - 1)
					}
				} else {
					n := 2*esz - l
					if u == 1 {
						v = e >> n
					} else {
						sg := int64(e<<(64-esz)) >> (64 - esz)
						v = uint64(sg >> min(n, 63))
					}
					if op == 1 {
						v += o
					}
				}
				r |= v & k << s
			}
			c.setD(d+i, r)
		}
		return
	}
	if w&0xB00000 == 0xB00000 && u == 0 { // vext
		var x [32]uint8
		for i := uint32(0); i <= q; i++ {
			le.PutUint64(x[8*i:], c.d(n+i))
			le.PutUint64(x[8*(q+1+i):], c.d(m+i))
		}
		for i := uint32(0); i <= q; i++ {
			c.setD(d+i, le.Uint64(x[w>>8&15+8*i:]))
		}
		return
	}
	if w&0xB00F80 == 0xB00C00 && u == 1 { // vdup lane
		i := w >> 16 & 15
		v := c.d(m)
		switch {
		case i&1 != 0:
			v = v >> (i >> 1 * 8) & 255 * 0x0101010101010101
		case i&2 != 0:
			v = v >> (i >> 2 * 16) & 0xFFFF * 0x0001000100010001
		case i&4 != 0:
			v = v >> (i >> 3 * 32) & 0xFFFFFFFF * 0x0000000100000001
		default:
			c.bad(w)
		}
		for i := uint32(0); i <= q; i++ {
			c.setD(d+i, v)
		}
		return
	}
	c.bad(w)
}
