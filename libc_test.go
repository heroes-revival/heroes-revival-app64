package main

import (
	"math"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func testLibcCPU(t *testing.T) *CPU {
	t.Helper()
	oldMem, oldRoot, oldNet := Mem, Root, NetAddr
	if len(Mem) != MemSize {
		Mem = make([]byte, MemSize)
	}
	Root = t.TempDir()
	NetAddr = ""
	LibcInit()
	t.Cleanup(func() {
		Big.Lock()
		defer Big.Unlock()
		for fd := range sockets {
			closeSocket(nil, fd)
		}
		for fd := range filesC {
			if fd > 2 {
				closeC(nil, fd)
			}
		}
		Root, NetAddr, Mem = oldRoot, oldNet, oldMem
	})
	c := &CPU{ID: 1}
	c.R[13] = StackTop - 256
	return c
}
func invokeC(c *CPU, name string, args ...uint32) uint32 {
	for i, x := range args {
		if i < 4 {
			c.R[i] = x
		} else {
			W32(c.R[13]+4*uint32(i-4), x)
		}
	}
	Libc[name](c)
	return c.R[0]
}
func TestLibc(t *testing.T) {
	c := testLibcCPU(t)
	t.Run("imports", func(t *testing.T) {
		data, err := os.ReadFile("imports.txt")
		if err != nil {
			t.Fatal(err)
		}
		for _, line := range strings.Split(string(data), "\n") {
			f := strings.Fields(line)
			if len(f) < 2 || strings.HasPrefix(f[0], "gl") || f[0] == "__gnu_Unwind_Find_exidx" {
				continue
			}
			if f[1] == "OBJECT" {
				if LibcData(f[0]) == 0 {
					t.Error(f[0])
				}
			} else if Libc[f[0]] == nil {
				t.Error(f[0])
			}
		}
	})
	t.Run("heap", func(t *testing.T) {
		p, q := Malloc(9), Malloc(24)
		if p%8 != 0 || q != p+16 || Malloc(^uint32(0)) != 0 {
			t.Fatal(p, q)
		}
		Free(p)
		Free(q)
		if r := Malloc(40); r != p {
			t.Fatal(r)
		}
		W32(p, 123)
		q = invokeC(c, "realloc", p, 64)
		if R32(q) != 123 {
			t.Fatal("realloc")
		}
		Free(q)
		if invokeC(c, "calloc", 1<<31, 2) != 0 || R32(errnoPtr(c)) != 12 {
			t.Fatal("overflow")
		}
	})
	t.Run("ctype", func(t *testing.T) {
		p := R32(LibcData("_ctype_")) + 1
		if R8(p+'A') != 65 || R8(p+'0') != 4 || R8(p+' ') != 136 || R8(p-1) != 0 {
			t.Fatal("classification")
		}
		if R16(R32(LibcData("_tolower_tab_"))+2*('A'+1)) != 'a' || R16(R32(LibcData("_toupper_tab_"))+2*('z'+1)) != 'Z' {
			t.Fatal("case")
		}
	})
	t.Run("printf", func(t *testing.T) {
		p, n := Malloc(128), Malloc(4)
		x := math.Float64bits(3.25)
		r := invokeC(c, "snprintf", p, 128, cstring("%#08x %*.*f %lld %hhd %.3s%n"), 42, 6, 2, uint32(x), uint32(x>>32), 1, 1, 255, cstring("abcd"), n)
		if got := Str(p); got != "0x00002a   3.25 4294967297 -1 abc" || r != uint32(len(got)) || R32(n) != r {
			t.Fatal(got, r, R32(n))
		}
		v := Malloc(32) + 4
		W64(v+4, x)
		W32(v+12, 25)
		if invokeC(c, "vsnprintf", p, 5, cstring("%.2f:%u"), v) != 7 || Str(p) != "3.25" {
			t.Fatal(Str(p))
		}
		if invokeC(c, "snprintf", 0, 0, cstring("%lld"), 0, 123, 0) != 3 {
			t.Fatal("aligned ll")
		}
	})
	t.Run("scanf", func(t *testing.T) {
		p := zeroAlloc(64)
		r := invokeC(c, "sscanf", cstring(" abc:skip:0xff -123 2.5!"), cstring(" %3[a-z]:%*[^:]:%i %lld %lf%n"), p, p+8, p+16, p+24, p+32)
		if r != 4 || Str(p) != "abc" || R32(p+8) != 255 || int64(R64(p+16)) != -123 || math.Float64frombits(R64(p+24)) != 2.5 || R32(p+32) != 23 {
			t.Fatal(r, Str(p), R32(p+32))
		}
	})
	t.Run("strtod", func(t *testing.T) {
		for _, tc := range []struct {
			s string
			f float64
			n uint32
		}{{"  -1.25e+2tail", -125, 10}, {"0x1.8p+2!", 6, 8}, {" +bad", 0, 0}, {"1e-", 1, 1}} {
			p, end := cstring(tc.s), Malloc(4)
			invokeC(c, "strtod", p, end)
			if c.ArgF64(0) != tc.f || R32(end) != p+tc.n {
				t.Error(tc.s, c.ArgF64(0), R32(end)-p)
			}
		}
	})
	t.Run("files", func(t *testing.T) {
		p := cstring("/data.bin")
		f := invokeC(c, "fopen", p, cstring("w+"))
		if f == 0 {
			t.Fatal(R32(errnoPtr(c)))
		}
		buf := Malloc(16)
		if invokeC(c, "fwrite", cstring("hello"), 1, 5, f) != 5 || invokeC(c, "fseek", f, 0, 0) != 0 || invokeC(c, "fread", buf, 1, 5, f) != 5 || string(Bytes(buf, 5)) != "hello" {
			t.Fatal("stdio")
		}
		invokeC(c, "fclose", f)
		st := Malloc(104)
		if invokeC(c, "stat", p, st) != 0 || R64(st+48) != 5 {
			t.Fatal("stat")
		}
		for _, s := range []string{"../escape", "/a/../../escape", "C:/escape", `..\escape`} {
			if invokeC(c, "open", cstring(s), 65) != ^uint32(0) {
				t.Error(s)
			}
		}
		outside := t.TempDir()
		if err := os.Symlink(outside, filepath.Join(Root, "out")); err == nil {
			if invokeC(c, "open", cstring("/out/x"), 65) != ^uint32(0) {
				t.Fatal("symlink escape")
			}
		} else {
			t.Log("symlink unavailable", err)
		}
	})
	t.Run("mutex_cond", func(t *testing.T) {
		m, q, attr := zeroAlloc(4), zeroAlloc(4), zeroAlloc(4)
		other := &CPU{ID: 2}
		done := make(chan uint32, 1)
		Big.Lock()
		invokeC(c, "pthread_mutexattr_settype", attr, 1)
		invokeC(c, "pthread_mutex_init", m, attr)
		invokeC(c, "pthread_mutex_lock", m)
		invokeC(c, "pthread_mutex_lock", m)
		invokeC(c, "pthread_mutex_unlock", m)
		go func() {
			Big.Lock()
			defer Big.Unlock()
			r := invokeC(other, "pthread_mutex_lock", m)
			W32(errnoPtr(other), 99)
			invokeC(other, "pthread_cond_broadcast", q)
			done <- r | invokeC(other, "pthread_mutex_unlock", m)
		}()
		r := invokeC(c, "pthread_cond_wait", q, m)
		r |= invokeC(c, "pthread_mutex_unlock", m)
		Big.Unlock()
		if r != 0 || <-done != 0 || R32(errnoPtr(c)) == 99 {
			t.Fatal("synchronization")
		}
	})
	t.Run("create_join", func(t *testing.T) {
		Big.Lock()
		defer Big.Unlock()
		fn := Malloc(8)
		W32(fn, 0xe2800001)   // add r0, r0, #1
		W32(fn+4, 0xe12fff1e) // bx lr
		id, result := Malloc(4), Malloc(4)
		if r := invokeC(c, "pthread_create", id, 0, fn, 41); r != 0 {
			t.Fatal(r)
		}
		if r := invokeC(c, "pthread_join", R32(id), result); r != 0 || R32(result) != 42 {
			t.Fatal(r, R32(result))
		}
	})
	t.Run("jump", func(t *testing.T) {
		p := Malloc(128)
		c.R[4] = 17
		c.R[14] = 25
		c.S[31] = 33
		invokeC(c, "sigsetjmp", p, 0)
		c.R[4] = 0
		c.R[14] = 0
		c.S[31] = 0
		if invokeC(c, "siglongjmp", p, 0) != 1 || c.R[4] != 17 || c.R[14] != 25 || c.S[31] != 33 {
			t.Fatal("restore")
		}
	})
	t.Run("network", func(t *testing.T) {
		Big.Lock()
		defer Big.Unlock()
		p := zeroAlloc(64)
		copy(Bytes(p, 16), addrBytes("127.0.0.1:1"))
		fd := invokeC(c, "socket", 2, 1, 0)
		if invokeC(c, "connect", fd, p, 16) != ^uint32(0) || R32(errnoPtr(c)) != 111 {
			t.Fatal("destination filter")
		}
		invokeC(c, "close", fd)
		if invokeC(c, "socketpair", 1, 1, 0, p) != 0 {
			t.Fatal("socketpair")
		}
		x, y := R32(p), R32(p+4)
		if invokeC(c, "send", x, cstring("hi"), 2, 0) != 2 {
			t.Fatal("send")
		}
		W32(p, y)
		W16(p+4, 1)
		if invokeC(c, "poll", p, 1, 1000) != 1 || R16(p+6) != 1 {
			t.Fatal("poll")
		}
		if invokeC(c, "recv", y, p+16, 2, 0) != 2 || string(Bytes(p+16, 2)) != "hi" {
			t.Fatal("recv")
		}
		invokeC(c, "close", x)
		invokeC(c, "close", y)
	})
	t.Run("loopback", func(t *testing.T) {
		l, err := net.Listen("tcp4", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		defer l.Close()
		NetAddr = l.Addr().String()
		go func() {
			conn, err := l.Accept()
			if err == nil {
				defer conn.Close()
				conn.SetDeadline(time.Now().Add(time.Second))
				conn.Write([]byte("ok"))
			}
		}()
		Big.Lock()
		defer Big.Unlock()
		p := zeroAlloc(64)
		copy(Bytes(p, 16), addrBytes(NetAddr))
		fd := invokeC(c, "socket", 2, 1, 0)
		if invokeC(c, "connect", fd, p, 16) != 0 {
			t.Fatal("connect")
		}
		W32(p, fd)
		W16(p+4, 1)
		if invokeC(c, "poll", p, 1, 2000) != 1 || invokeC(c, "recv", fd, p+16, 2, 256) != 2 || string(Bytes(p+16, 2)) != "ok" {
			t.Fatal("loopback")
		}
		invokeC(c, "close", fd)
	})
}
