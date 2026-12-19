//go:build !gpu

package main

import (
	"image"
	"image/color"
	"image/png"
	"os"
	"runtime"
	"sync"
)

// A small OpenGL ES 1 drawn by the processor: enough for flat pictures.

type texture struct {
	w, h int
	pix  []byte // rgba
}
type pointer struct {
	on           bool
	size         int
	kind         uint32
	stride, addr uint32
}
type matrix [16]float32

var (
	screenW, screenH = 720, 1280
	screen           []byte
	textures         = map[uint32]*texture{0: {}}
	bound, lastTex   uint32
	enabled          = map[uint32]bool{}
	clearCol         [4]float32
	colour           = [4]float32{1, 1, 1, 1}
	vertexP, texP    pointer
	colourP          pointer
	stacks           = map[uint32][]matrix{0x1700: {ident}, 0x1701: {ident}, 0x1702: {ident}}
	mode             = uint32(0x1700)
	ident            = matrix{0: 1, 5: 1, 10: 1, 15: 1}
	blendS, blendD   = uint32(1), uint32(0)
	viewport         [4]int32
	scissor          [4]int32
	unpack           = uint32(4)
	modulate         = uint32(0x2100)
	draws, triangles int
	skipDraw         bool   // run the game without painting
	unit, clientUnit uint32 // only the first texture unit is drawn
)

func (m matrix) mul(n matrix) (r matrix) {
	for c := 0; c < 4; c++ {
		for i := 0; i < 4; i++ {
			for k := 0; k < 4; k++ {
				r[c*4+i] += m[k*4+i] * n[c*4+k]
			}
		}
	}
	return
}
func top() *matrix { s := stacks[mode]; return &s[len(s)-1] }

func readPointer(p pointer, i uint32, out *[4]float32) {
	size := map[uint32]uint32{0x1406: 4, 0x140C: 4, 0x1400: 1, 0x1401: 1, 0x1402: 2}[p.kind]
	st := p.stride
	if st == 0 {
		st = size * uint32(p.size)
	}
	a := p.addr + i*st
	for k := 0; k < p.size; k++ {
		switch p.kind {
		case 0x1406:
			out[k] = f32(R32(a))
		case 0x140C:
			out[k] = float32(int32(R32(a))) / 65536
		case 0x1402:
			out[k] = float32(int16(R16(a)))
		case 0x1401:
			out[k] = float32(R8(a)) / 255
		case 0x1400:
			out[k] = float32(int8(R8(a)))
		default:
			panic("gl: vertex type")
		}
		a += size
	}
}

type vert struct{ x, y, u, v, r, g, b, a float32 }

func factor(f uint32, s, d [4]float32, k int) float32 {
	switch f {
	case 0:
		return 0
	case 1:
		return 1
	case 0x300:
		return s[k]
	case 0x301:
		return 1 - s[k]
	case 0x302:
		return s[3]
	case 0x303:
		return 1 - s[3]
	case 0x304:
		return d[3]
	case 0x305:
		return 1 - d[3]
	case 0x306:
		return d[k]
	case 0x307:
		return 1 - d[k]
	}
	panic("gl: blend factor")
}

func clamp(f float32) float32 { return min(max(f, 0), 1) }

func fill(p, q, s vert) {
	triangles++
	area := (q.x-p.x)*(s.y-p.y) - (q.y-p.y)*(s.x-p.x)
	if area == 0 || area != area {
		return
	}
	x0, x1 := max(int(min(p.x, q.x, s.x)), 0), min(int(max(p.x, q.x, s.x))+1, screenW)
	y0, y1 := max(int(min(p.y, q.y, s.y)), 0), min(int(max(p.y, q.y, s.y))+1, screenH)
	if enabled[0xC11] {
		x0, x1 = max(x0, int(scissor[0])), min(x1, int(scissor[0]+scissor[2]))
		y0, y1 = max(y0, screenH-int(scissor[1]+scissor[3])), min(y1, screenH-int(scissor[1]))
	}
	t := textures[bound]
	textured := enabled[0xDE1] && t != nil && t.w > 0
	blend := enabled[0xBE2]
	topLeft := func(ax, ay, bx, by float32) bool { return ay == by && bx > ax || by < ay }
	if area < 0 {
		q, s, area = s, q, -area
	}
	in := func(e float32, tl bool) bool { return e > 0 || e == 0 && tl }
	t0, t1, t2 := topLeft(q.x, q.y, s.x, s.y), topLeft(s.x, s.y, p.x, p.y), topLeft(p.x, p.y, q.x, q.y)
	rows(y0, y1, (x1-x0)*(y1-y0) > 20000, func(y int) {
		fy := float32(y) + .5
		for x := x0; x < x1; x++ {
			fx := float32(x) + .5
			a := (s.x-q.x)*(fy-q.y) - (s.y-q.y)*(fx-q.x)
			b := (p.x-s.x)*(fy-s.y) - (p.y-s.y)*(fx-s.x)
			c := (q.x-p.x)*(fy-p.y) - (q.y-p.y)*(fx-p.x)
			if !in(a, t0) || !in(b, t1) || !in(c, t2) {
				continue
			}
			a, b, c = a/area, b/area, c/area
			src := [4]float32{clamp(p.r*a + q.r*b + s.r*c), clamp(p.g*a + q.g*b + s.g*c), clamp(p.b*a + q.b*b + s.b*c), clamp(p.a*a + q.a*b + s.a*c)}
			if textured {
				u, v := p.u*a+q.u*b+s.u*c, p.v*a+q.v*b+s.v*c
				i, j := int(u*float32(t.w)), int(v*float32(t.h))
				i, j = min(max(i, 0), t.w-1), min(max(j, 0), t.h-1)
				o := (j*t.w + i) * 4
				for k := range src {
					if modulate == 0x1E01 {
						src[k] = 1
					}
					src[k] *= float32(t.pix[o+k]) / 255
				}
			}
			o := (y*screenW + x) * 4
			if blend {
				var dst [4]float32
				for k := range dst {
					dst[k] = float32(screen[o+k]) / 255
				}
				var out [4]float32
				for k := range out {
					out[k] = clamp(src[k]*factor(blendS, src, dst, k) + dst[k]*factor(blendD, src, dst, k))
				}
				src = out
			}
			for k := range src {
				screen[o+k] = uint8(src[k]*255 + .5)
			}
		}
	})
}

// rows paints lines, shared among processors when there is much to do.
func rows(y0, y1 int, many bool, line func(int)) {
	if !many {
		for y := y0; y < y1; y++ {
			line(y)
		}
		return
	}
	var wg sync.WaitGroup
	n := runtime.NumCPU()
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for y := y0 + i; y < y1; y += n {
				line(y)
			}
		}()
	}
	wg.Wait()
}

func rgba(format, kind uint32, w, h int, p uint32) []byte {
	out := make([]byte, w*h*4)
	if p == 0 {
		return out
	}
	size := uint32(2)
	if kind == 0x1401 {
		size = map[uint32]uint32{0x1906: 1, 0x1907: 3, 0x1908: 4, 0x1909: 1, 0x190A: 2}[format]
	}
	row := (uint32(w)*size + unpack - 1) / unpack * unpack
	for y := 0; y < h; y++ {
		src := Bytes(p+uint32(y)*row, uint32(w)*size)
		for x := 0; x < w; x++ {
			o := out[(y*w+x)*4:]
			s := src[uint32(x)*size:]
			switch {
			case kind == 0x8033:
				v := le.Uint16(s)
				o[0], o[1], o[2], o[3] = uint8(v>>12*17), uint8(v>>8&15*17), uint8(v>>4&15*17), uint8(v&15*17)
			case kind == 0x8034:
				v := le.Uint16(s)
				o[0], o[1], o[2], o[3] = uint8(v>>11<<3), uint8(v>>6&31<<3), uint8(v>>1&31<<3), uint8(v&1*255)
			case kind == 0x8363:
				v := le.Uint16(s)
				o[0], o[1], o[2], o[3] = uint8(v>>11<<3), uint8(v>>5&63<<2), uint8(v&31<<3), 255
			case kind != 0x1401:
				panic("gl: pixel type")
			case format == 0x1908:
				copy(o[:4], s)
			case format == 0x1907:
				o[0], o[1], o[2], o[3] = s[0], s[1], s[2], 255
			case format == 0x1906:
				o[0], o[1], o[2], o[3] = 255, 255, 255, s[0]
			case format == 0x1909:
				o[0], o[1], o[2], o[3] = s[0], s[0], s[0], 255
			case format == 0x190A:
				o[0], o[1], o[2], o[3] = s[0], s[0], s[0], s[1]
			default:
				panic("gl: pixel format")
			}
		}
	}
	return out
}

func draw(c *CPU) {
	draws++
	if !vertexP.on || skipDraw {
		return
	}
	m := stacks[0x1701][len(stacks[0x1701])-1].mul(stacks[0x1700][len(stacks[0x1700])-1])
	tm := stacks[0x1702][len(stacks[0x1702])-1]
	first, n := c.Arg(1), c.Arg(2)
	vs := make([]vert, n)
	for i := range vs {
		pos, uv, col := [4]float32{3: 1}, [4]float32{3: 1}, colour
		readPointer(vertexP, first+uint32(i), &pos)
		if texP.on {
			readPointer(texP, first+uint32(i), &uv)
		}
		if colourP.on {
			readPointer(colourP, first+uint32(i), &col)
		}
		var p [4]float32
		for k := range p {
			p[k] = m[k]*pos[0] + m[4+k]*pos[1] + m[8+k]*pos[2] + m[12+k]*pos[3]
		}
		vs[i] = vert{
			float32(viewport[0]) + (p[0]/p[3]+1)/2*float32(viewport[2]),
			float32(screenH) - float32(viewport[1]) - (p[1]/p[3]+1)/2*float32(viewport[3]),
			tm[0]*uv[0] + tm[4]*uv[1] + tm[12], tm[1]*uv[0] + tm[5]*uv[1] + tm[13],
			col[0], col[1], col[2], col[3]}
	}
	switch c.Arg(0) {
	case 4:
		for i := 0; i+2 < len(vs); i += 3 {
			fill(vs[i], vs[i+1], vs[i+2])
		}
	case 5:
		for i := 0; i+2 < len(vs); i++ {
			fill(vs[i], vs[i+1], vs[i+2])
		}
	case 6:
		for i := 1; i+1 < len(vs); i++ {
			fill(vs[0], vs[i], vs[i+1])
		}
	}
}

func setEnabled(what uint32, on bool) {
	if what != 0xDE1 || unit == 0 {
		enabled[what] = on
	}
}

func savePNG(name string) {
	im := image.NewNRGBA(image.Rect(0, 0, screenW, screenH))
	for i := 0; i < screenW*screenH; i++ {
		im.SetNRGBA(i%screenW, i/screenW, color.NRGBA{screen[i*4], screen[i*4+1], screen[i*4+2], 255})
	}
	f, err := os.Create(name)
	if err != nil {
		panic(err)
	}
	png.Encode(f, im)
	f.Close()
}

// glStart makes the picture, once its size is known.
func glStart() {
	screen = make([]byte, screenW*screenH*4)
	viewport = [4]int32{0, 0, int32(screenW), int32(screenH)}
	scissor = viewport
}

func init() {
	nop := func(c *CPU) {}
	ptr := func(p *pointer) HostFunc {
		return func(c *CPU) {
			if p == &texP && clientUnit != 0 {
				return
			}
			p.size, p.kind, p.stride, p.addr = int(c.Arg(0)), c.Arg(1), c.Arg(2), c.Arg(3)
		}
	}
	client := func(on bool) HostFunc {
		return func(c *CPU) {
			switch c.Arg(0) {
			case 0x8074:
				vertexP.on = on
			case 0x8076:
				colourP.on = on
			case 0x8078:
				if clientUnit == 0 {
					texP.on = on
				}
			}
		}
	}
	gen := func(c *CPU) {
		for i := uint32(0); i < c.Arg(0); i++ {
			lastTex++
			W32(c.Arg(1)+i*4, lastTex)
		}
	}
	box := func(b *[4]int32) HostFunc {
		return func(c *CPU) {
			for i := range b {
				b[i] = int32(c.Arg(i))
			}
		}
	}
	for n, f := range map[string]HostFunc{
		"glActiveTexture": func(c *CPU) { unit = c.Arg(0) - 0x84C0 }, "glClientActiveTexture": func(c *CPU) { clientUnit = c.Arg(0) - 0x84C0 },
		"glDeleteBuffers": nop, "glDepthMask": nop, "glTexParameteri": nop,
		"glGenBuffers":  gen,
		"glGenTextures": gen,
		"glBindTexture": func(c *CPU) {
			if unit == 0 {
				bound = c.Arg(1)
			}
		},
		"glBlendFunc":  func(c *CPU) { blendS, blendD = c.Arg(0), c.Arg(1) },
		"glClearColor": func(c *CPU) { clearCol = [4]float32{c.ArgF32(0), c.ArgF32(1), c.ArgF32(2), c.ArgF32(3)} },
		"glColor4f":    func(c *CPU) { colour = [4]float32{c.ArgF32(0), c.ArgF32(1), c.ArgF32(2), c.ArgF32(3)} },
		"glClear": func(c *CPU) {
			if c.Arg(0)&0x4000 != 0 && !skipDraw {
				for i := range screen {
					screen[i] = uint8(clamp(clearCol[i&3]) * 255)
				}
			}
		},
		"glVertexPointer": ptr(&vertexP), "glTexCoordPointer": ptr(&texP), "glColorPointer": ptr(&colourP),
		"glEnableClientState": client(true), "glDisableClientState": client(false),
		"glEnable":    func(c *CPU) { setEnabled(c.Arg(0), true) },
		"glDisable":   func(c *CPU) { setEnabled(c.Arg(0), false) },
		"glIsEnabled": func(c *CPU) { c.Ret(b2u(enabled[c.Arg(0)])) },
		"glDeleteTextures": func(c *CPU) {
			for i := uint32(0); i < c.Arg(0); i++ {
				delete(textures, R32(c.Arg(1)+i*4))
			}
		},
		"glMatrixMode":   func(c *CPU) { mode = c.Arg(0) },
		"glLoadIdentity": func(c *CPU) { *top() = ident },
		"glPushMatrix":   func(c *CPU) { stacks[mode] = append(stacks[mode], *top()) },
		"glPopMatrix": func(c *CPU) {
			if s := stacks[mode]; len(s) > 1 {
				stacks[mode] = s[:len(s)-1]
			}
		},
		"glTranslatef": func(c *CPU) {
			*top() = top().mul(matrix{0: 1, 5: 1, 10: 1, 15: 1, 12: c.ArgF32(0), 13: c.ArgF32(1), 14: c.ArgF32(2)})
		},
		"glScalef": func(c *CPU) { *top() = top().mul(matrix{0: c.ArgF32(0), 5: c.ArgF32(1), 10: c.ArgF32(2), 15: 1}) },
		"glOrthof": func(c *CPU) {
			l, r, b, t, n, f := c.ArgF32(0), c.ArgF32(1), c.ArgF32(2), c.ArgF32(3), c.ArgF32(4), c.ArgF32(5)
			*top() = top().mul(matrix{0: 2 / (r - l), 5: 2 / (t - b), 10: -2 / (f - n), 12: -(r + l) / (r - l), 13: -(t + b) / (t - b), 14: -(f + n) / (f - n), 15: 1})
		},
		"glViewport": box(&viewport), "glScissor": box(&scissor),
		"glTexEnvf": func(c *CPU) {
			if c.Arg(1) == 0x2200 && unit == 0 {
				modulate = uint32(c.ArgF32(2))
			}
		},
		"glTexEnvi": func(c *CPU) {
			if c.Arg(1) == 0x2200 && unit == 0 {
				modulate = c.Arg(2)
			}
		},
		"glPixelStorei": func(c *CPU) {
			if c.Arg(0) == 0xCF5 {
				unpack = c.Arg(1)
			}
		},
		"glGetIntegerv": func(c *CPU) {
			switch c.Arg(0) {
			case 0xD33:
				W32(c.Arg(1), 4096)
			case 0x8069:
				W32(c.Arg(1), bound)
			case 0xBA2:
				for i, v := range viewport {
					W32(c.Arg(1)+uint32(i)*4, uint32(v))
				}
			default:
				W32(c.Arg(1), 0)
			}
		},
		"glTexImage2D": func(c *CPU) {
			w, h := int(c.Arg(3)), int(c.Arg(4))
			if c.Arg(1) == 0 {
				textures[bound] = &texture{w, h, rgba(c.Arg(6), c.Arg(7), w, h, c.Arg(8))}
			}
		},
		"glTexSubImage2D": func(c *CPU) {
			t := textures[bound]
			x, y, w, h := int(c.Arg(2)), int(c.Arg(3)), int(c.Arg(4)), int(c.Arg(5))
			if t == nil || c.Arg(1) != 0 || x+w > t.w || y+h > t.h {
				return
			}
			p := rgba(c.Arg(6), c.Arg(7), w, h, c.Arg(8))
			for j := 0; j < h; j++ {
				copy(t.pix[((y+j)*t.w+x)*4:], p[j*w*4:(j+1)*w*4])
			}
		},
		"glReadPixels": nop,
		"glDrawArrays": draw,
	} {
		Libc[n] = f
	}
}
