//go:build gpu

package main

/*
#cgo LDFLAGS: -lGLESv1_CM
#include <GLES/gl.h>
*/
import "C"
import (
	"runtime"
	"unsafe"
)

// GL retains client array addresses between calls. Pin the backing array
// for the guest lifetime (Pin is a no-op for mmap-backed memory).
var glPin runtime.Pinner
var glPinned bool

func glPtr(a uint32) unsafe.Pointer {
	if a == 0 {
		return nil
	}
	check(a, 1)
	if !glPinned {
		glPin.Pin(&Mem[0])
		glPinned = true
	}
	return unsafe.Pointer(&Mem[a])
}

// Only cache independent state. Texture binding and client state depend on
// the current unit and must be forwarded for each unit.
var gpuState struct{ active, client, mode uint32 }

func glStart() { gpuState = struct{ active, client, mode uint32 }{} }
func init() {
	Libc["glActiveTexture"] = func(c *CPU) {
		if c.Arg(0) != 0 && gpuState.active == c.Arg(0) {
			return
		}
		gpuState.active = c.Arg(0)
		C.glActiveTexture(C.GLenum(c.Arg(0)))
	}
	Libc["glClientActiveTexture"] = func(c *CPU) {
		if c.Arg(0) != 0 && gpuState.client == c.Arg(0) {
			return
		}
		gpuState.client = c.Arg(0)
		C.glClientActiveTexture(C.GLenum(c.Arg(0)))
	}
	Libc["glBindTexture"] = func(c *CPU) { C.glBindTexture(C.GLenum(c.Arg(0)), C.GLuint(c.Arg(1))) }
	Libc["glBlendFunc"] = func(c *CPU) { C.glBlendFunc(C.GLenum(c.Arg(0)), C.GLenum(c.Arg(1))) }
	Libc["glClear"] = func(c *CPU) { C.glClear(C.GLbitfield(c.Arg(0))) }
	Libc["glClearColor"] = func(c *CPU) {
		C.glClearColor(C.GLfloat(c.ArgF32(0)), C.GLfloat(c.ArgF32(1)), C.GLfloat(c.ArgF32(2)), C.GLfloat(c.ArgF32(3)))
	}
	Libc["glColor4f"] = func(c *CPU) {
		C.glColor4f(C.GLfloat(c.ArgF32(0)), C.GLfloat(c.ArgF32(1)), C.GLfloat(c.ArgF32(2)), C.GLfloat(c.ArgF32(3)))
	}
	Libc["glColorPointer"] = func(c *CPU) {
		C.glColorPointer(C.GLint(c.Arg(0)), C.GLenum(c.Arg(1)), C.GLsizei(c.Arg(2)), glPtr(c.Arg(3)))
	}
	Libc["glDeleteBuffers"] = func(c *CPU) { C.glDeleteBuffers(C.GLsizei(c.Arg(0)), (*C.GLuint)(glPtr(c.Arg(1)))) }
	Libc["glDeleteTextures"] = func(c *CPU) { C.glDeleteTextures(C.GLsizei(c.Arg(0)), (*C.GLuint)(glPtr(c.Arg(1)))) }
	Libc["glDepthMask"] = func(c *CPU) { C.glDepthMask(C.GLboolean(c.Arg(0))) }
	Libc["glDisable"] = func(c *CPU) { C.glDisable(C.GLenum(c.Arg(0))) }
	Libc["glDisableClientState"] = func(c *CPU) { C.glDisableClientState(C.GLenum(c.Arg(0))) }
	Libc["glDrawArrays"] = func(c *CPU) { C.glDrawArrays(C.GLenum(c.Arg(0)), C.GLint(c.Arg(1)), C.GLsizei(c.Arg(2))) }
	Libc["glEnable"] = func(c *CPU) { C.glEnable(C.GLenum(c.Arg(0))) }
	Libc["glEnableClientState"] = func(c *CPU) { C.glEnableClientState(C.GLenum(c.Arg(0))) }
	Libc["glGenBuffers"] = func(c *CPU) { C.glGenBuffers(C.GLsizei(c.Arg(0)), (*C.GLuint)(glPtr(c.Arg(1)))) }
	Libc["glGenTextures"] = func(c *CPU) { C.glGenTextures(C.GLsizei(c.Arg(0)), (*C.GLuint)(glPtr(c.Arg(1)))) }
	Libc["glGetIntegerv"] = func(c *CPU) { C.glGetIntegerv(C.GLenum(c.Arg(0)), (*C.GLint)(glPtr(c.Arg(1)))) }
	Libc["glIsEnabled"] = func(c *CPU) { c.Ret(uint32(C.glIsEnabled(C.GLenum(c.Arg(0))))) }
	Libc["glLoadIdentity"] = func(c *CPU) { C.glLoadIdentity() }
	Libc["glMatrixMode"] = func(c *CPU) {
		if c.Arg(0) != 0 && gpuState.mode == c.Arg(0) {
			return
		}
		gpuState.mode = c.Arg(0)
		C.glMatrixMode(C.GLenum(c.Arg(0)))
	}
	Libc["glOrthof"] = func(c *CPU) {
		C.glOrthof(C.GLfloat(c.ArgF32(0)), C.GLfloat(c.ArgF32(1)), C.GLfloat(c.ArgF32(2)), C.GLfloat(c.ArgF32(3)), C.GLfloat(c.ArgF32(4)), C.GLfloat(c.ArgF32(5)))
	}
	Libc["glPixelStorei"] = func(c *CPU) { C.glPixelStorei(C.GLenum(c.Arg(0)), C.GLint(c.Arg(1))) }
	Libc["glPopMatrix"] = func(c *CPU) { C.glPopMatrix() }
	Libc["glPushMatrix"] = func(c *CPU) { C.glPushMatrix() }
	Libc["glReadPixels"] = func(c *CPU) {
		C.glReadPixels(C.GLint(c.Arg(0)), C.GLint(c.Arg(1)), C.GLsizei(c.Arg(2)), C.GLsizei(c.Arg(3)), C.GLenum(c.Arg(4)), C.GLenum(c.Arg(5)), glPtr(c.Arg(6)))
	}
	Libc["glScalef"] = func(c *CPU) { C.glScalef(C.GLfloat(c.ArgF32(0)), C.GLfloat(c.ArgF32(1)), C.GLfloat(c.ArgF32(2))) }
	Libc["glScissor"] = func(c *CPU) {
		C.glScissor(C.GLint(c.Arg(0)), C.GLint(c.Arg(1)), C.GLsizei(c.Arg(2)), C.GLsizei(c.Arg(3)))
	}
	Libc["glTexCoordPointer"] = func(c *CPU) {
		C.glTexCoordPointer(C.GLint(c.Arg(0)), C.GLenum(c.Arg(1)), C.GLsizei(c.Arg(2)), glPtr(c.Arg(3)))
	}
	Libc["glTexEnvf"] = func(c *CPU) { C.glTexEnvf(C.GLenum(c.Arg(0)), C.GLenum(c.Arg(1)), C.GLfloat(c.ArgF32(2))) }
	Libc["glTexEnvi"] = func(c *CPU) { C.glTexEnvi(C.GLenum(c.Arg(0)), C.GLenum(c.Arg(1)), C.GLint(c.Arg(2))) }
	Libc["glTexImage2D"] = func(c *CPU) {
		C.glTexImage2D(C.GLenum(c.Arg(0)), C.GLint(c.Arg(1)), C.GLint(c.Arg(2)), C.GLsizei(c.Arg(3)), C.GLsizei(c.Arg(4)), C.GLint(c.Arg(5)), C.GLenum(c.Arg(6)), C.GLenum(c.Arg(7)), glPtr(c.Arg(8)))
	}
	Libc["glTexParameteri"] = func(c *CPU) { C.glTexParameteri(C.GLenum(c.Arg(0)), C.GLenum(c.Arg(1)), C.GLint(c.Arg(2))) }
	Libc["glTexSubImage2D"] = func(c *CPU) {
		C.glTexSubImage2D(C.GLenum(c.Arg(0)), C.GLint(c.Arg(1)), C.GLint(c.Arg(2)), C.GLint(c.Arg(3)), C.GLsizei(c.Arg(4)), C.GLsizei(c.Arg(5)), C.GLenum(c.Arg(6)), C.GLenum(c.Arg(7)), glPtr(c.Arg(8)))
	}
	Libc["glTranslatef"] = func(c *CPU) { C.glTranslatef(C.GLfloat(c.ArgF32(0)), C.GLfloat(c.ArgF32(1)), C.GLfloat(c.ArgF32(2))) }
	Libc["glVertexPointer"] = func(c *CPU) {
		C.glVertexPointer(C.GLint(c.Arg(0)), C.GLenum(c.Arg(1)), C.GLsizei(c.Arg(2)), glPtr(c.Arg(3)))
	}
	Libc["glViewport"] = func(c *CPU) {
		C.glViewport(C.GLint(c.Arg(0)), C.GLint(c.Arg(1)), C.GLsizei(c.Arg(2)), C.GLsizei(c.Arg(3)))
	}
}

// The command-line main is linked but never called in a c-shared build.
var screenW, screenH = 720, 1280
var skipDraw bool
var textures map[uint32]struct{}

func savePNG(_ string) { panic("savePNG: CPU renderer only") }
