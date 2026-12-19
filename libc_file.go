package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"strings"
	"syscall"
	"time"
)

type cFile struct {
	file   *os.File
	flags  uint32
	push   []byte
	dirent uint32
}

var filesC map[uint32]*cFile
var streams map[uint32]uint32

func newFD() uint32 {
	for fd := uint32(3); ; fd++ {
		if filesC[fd] == nil && sockets[fd] == nil {
			return fd
		}
	}
}
func fileErr(c *CPU, err error) uint32 {
	e := uint32(5)
	switch {
	case errors.Is(err, os.ErrNotExist):
		e = 2
	case errors.Is(err, os.ErrPermission):
		e = 13
	case errors.Is(err, os.ErrExist):
		e = 17
	case errors.Is(err, os.ErrInvalid):
		e = 22
	case errors.Is(err, syscall.ENOTDIR):
		e = 20
	case errors.Is(err, syscall.EISDIR):
		e = 21
	case errors.Is(err, syscall.ENOTEMPTY):
		e = 39
	case errors.Is(err, os.ErrClosed):
		e = 9
	case strings.Contains(err.Error(), "escapes"):
		e = 13
	}
	return failC(c, e)
}
func guestPath(s string) (string, error) {
	if s == "" {
		return "", os.ErrNotExist
	}
	if strings.ContainsAny(s, "\\:") {
		return "", os.ErrPermission
	}
	s = path.Clean(strings.TrimLeft(s, "/"))
	if s == ".." || strings.HasPrefix(s, "../") {
		return "", os.ErrPermission
	}
	return s, nil
}
func rootC(s string) (*os.Root, string, error) {
	p, err := guestPath(s)
	if err != nil {
		return nil, "", err
	}
	if Root == "" {
		return nil, "", os.ErrPermission
	}
	r, err := os.OpenRoot(Root)
	return r, p, err
}
func openC(c *CPU, s string, flags uint32) uint32 {
	if Trace {
		fmt.Fprintf(os.Stderr, "open %q %#x\n", s, flags)
	}
	r, p, err := rootC(s)
	if err != nil {
		return fileErr(c, err)
	}
	defer r.Close()
	mode := int(flags & 3)
	for k, v := range map[uint32]int{64: os.O_CREATE, 128: os.O_EXCL, 512: os.O_TRUNC, 1024: os.O_APPEND} {
		if flags&k != 0 {
			mode |= v
		}
	}
	f, err := r.OpenFile(p, mode, 0600)
	if err != nil {
		return fileErr(c, err)
	}
	fd := newFD()
	filesC[fd] = &cFile{file: f, flags: flags}
	return fd
}
func streamC(p, fd uint32) uint32 {
	streams[p] = fd
	W16(p+14, uint16(fd))
	flags := uint16(4)
	if f := filesC[fd]; f != nil {
		if f.flags&3 == 1 {
			flags = 8
		} else if f.flags&3 == 2 {
			flags = 16
		}
	}
	W16(p+12, flags)
	return p
}
func streamFD(p uint32) uint32 {
	if fd, ok := streams[p]; ok {
		return fd
	}
	return ^uint32(0)
}
func streamWrite(c *CPU, p uint32, b []byte) uint32 { return writeC(c, streamFD(p), b) }
func writeC(c *CPU, fd uint32, b []byte) uint32 {
	f := filesC[fd]
	if f == nil {
		return socketWrite(c, fd, b, 0, 0)
	}
	n, err := f.file.Write(b)
	if err != nil {
		return fileErr(c, err)
	}
	return uint32(n)
}
func readC(c *CPU, fd uint32, b []byte) uint32 {
	f := filesC[fd]
	if f == nil {
		return socketRead(c, fd, b, 0, 0, 0)
	}
	if fd == 0 {
		return 0
	}
	n := 0
	for len(f.push) > 0 && n < len(b) {
		i := len(f.push) - 1
		b[n] = f.push[i]
		f.push = f.push[:i]
		n++
	}
	if n < len(b) {
		k, err := f.file.Read(b[n:])
		if err != nil && err != io.EOF && n == 0 {
			return fileErr(c, err)
		}
		n += k
	}
	return uint32(n)
}
func closeC(c *CPU, fd uint32) uint32 {
	f := filesC[fd]
	if f == nil {
		return closeSocket(c, fd)
	}
	delete(filesC, fd)
	Free(f.dirent)
	if fd >= 3 {
		if err := f.file.Close(); err != nil {
			return fileErr(c, err)
		}
	}
	return 0
}
func statC(p uint32, st os.FileInfo) {
	clear(Bytes(p, 104))
	mode := uint32(0100000)
	if st.IsDir() {
		mode = 0040000
	}
	W64(p, 1)
	W32(p+12, 1)
	W32(p+16, mode|uint32(st.Mode().Perm()))
	W32(p+20, 1)
	W32(p+24, 10000)
	W32(p+28, 10000)
	W64(p+48, uint64(st.Size()))
	W32(p+56, 4096)
	W64(p+64, uint64((st.Size()+511)/512))
	for i := uint32(72); i < 96; i += 8 {
		W32(p+i, uint32(st.ModTime().Unix()))
		W32(p+i+4, uint32(st.ModTime().Nanosecond()))
	}
	W64(p+96, 1)
}
func init() {
	libcResets = append(libcResets, func() {
		for fd, f := range filesC {
			if fd >= 3 {
				f.file.Close()
			}
		}
		filesC = map[uint32]*cFile{}
		streams = map[uint32]uint32{}

		for i, f := range []*os.File{os.Stdin, os.Stdout, os.Stderr} {
			fd := uint32(i)
			filesC[fd] = &cFile{file: f, flags: min(fd, 1)}
			streamC(LibcData("__sF")+fd*0x54, fd)
		}
	})
	for _, name := range strings.Fields("open fopen fdopen close fclose fflush setvbuf fread fwrite fgetc getc ungetc fgets fputs puts fputc putc read write fgetpos fsetpos fseeko fseek ftell ftello lseek stat fstat access mkdir unlink remove rename utime opendir readdir closedir dirname basename mmap munmap fcntl ioctl") {
		bindC(name, func(c *CPU, a, b, d, e uint32) uint32 {
			switch name {
			case "open":
				return openC(c, Str(a), b)
			case "fopen", "fdopen", "opendir":
				fd := a
				if name != "fdopen" {
					var flags uint32
					if name == "fopen" {
						mode := Str(b)
						if len(mode) == 0 {
							failC(c, 22)
							return 0
						}
						switch mode[0] {
						case 'r':
						case 'w':
							flags = 1 | 64 | 512
						case 'a':
							flags = 1 | 64 | 1024
						default:
							failC(c, 22)
							return 0
						}
						if strings.Contains(mode, "+") {
							flags = flags&^3 | 2
						}
						if strings.Contains(mode, "x") {
							flags |= 128
						}
					}
					fd = openC(c, Str(a), flags)
					if int32(fd) < 0 {
						return 0
					}
					if name == "opendir" {
						st, err := filesC[fd].file.Stat()
						if err != nil || !st.IsDir() {
							closeC(c, fd)
							failC(c, 20)
							return 0
						}
						filesC[fd].dirent = zeroAlloc(280)
					}
				} else if filesC[fd] == nil && sockets[fd] == nil {
					failC(c, 9)
					return 0
				}
				return streamC(zeroAlloc(0x54), fd)
			case "readdir":
				f := filesC[streamFD(a)]
				if f == nil || f.dirent == 0 {
					failC(c, 9)
					return 0
				}
				entries, err := f.file.ReadDir(1)
				if err != nil {
					if err != io.EOF {
						fileErr(c, err)
					}
					return 0
				}
				entry := entries[0]
				p := f.dirent
				W64(p, R64(p)+1)
				W64(p+8, R64(p))
				W16(p+16, 280)
				W8(p+18, 8)
				if entry.IsDir() {
					W8(p+18, 4)
				}
				s := entry.Name()
				WStr(p+19, s[:min(255, len(s))])
				return p
			case "fclose", "closedir":
				fd := streamFD(a)
				delete(streams, a)
				if fd >= 3 && fd != ^uint32(0) {
					Free(a)
				}
				return closeC(c, fd)
			case "close":
				return closeC(c, a)
			case "fflush", "setvbuf":
				if a != 0 && streamFD(a) == ^uint32(0) {
					return failC(c, 9)
				}
				return 0 // unbuffered
			case "read":
				return readC(c, a, Bytes(b, d))
			case "write":
				return writeC(c, a, Bytes(b, d))
			case "fread", "fwrite":
				if b == 0 || d == 0 {
					return 0
				}
				if uint64(b)*uint64(d) > MemSize {
					failC(c, 22)
					return 0
				}
				buf := Bytes(a, b*d)
				var n uint32
				if name == "fread" {
					n = readC(c, streamFD(e), buf)
				} else {
					n = streamWrite(c, e, buf)
				}
				if int32(n) < 0 {
					W16(e+12, R16(e+12)|64)
					return 0
				}
				if n < b*d && name == "fread" {
					W16(e+12, R16(e+12)|32)
				}
				return n / b
			case "getc", "fgetc":
				var ch [1]byte
				if readC(c, streamFD(a), ch[:]) != 1 {
					return ^uint32(0)
				}
				return uint32(ch[0])
			case "ungetc":
				f := filesC[streamFD(b)]
				if f == nil || int32(a) == -1 {
					return ^uint32(0)
				}
				f.push = append(f.push, byte(a))
				W16(b+12, R16(b+12)&^32)
				return a & 255
			case "fgets":
				if int32(b) <= 0 {
					return 0
				}
				i := uint32(0)
				for i < b-1 {
					if readC(c, streamFD(d), Bytes(a+i, 1)) != 1 {
						if i == 0 {
							return 0
						}
						break
					}
					i++
					if R8(a+i-1) == '\n' {
						break
					}
				}
				W8(a+i, 0)
				return a
			case "puts":
				return writeC(c, 1, []byte(Str(a)+"\n"))
			case "fputs":
				return streamWrite(c, b, []byte(Str(a)))
			case "putc", "fputc":
				if streamWrite(c, b, []byte{byte(a)}) != 1 {
					return ^uint32(0)
				}
				return a & 255
			case "fgetpos", "fsetpos", "ftell", "ftello", "fseek", "fseeko", "lseek":
				fd := a
				if name != "lseek" {
					fd = streamFD(a)
				}
				f := filesC[fd]
				if f == nil {
					return failC(c, 9)
				}
				offset := int64(int32(b))
				whence := int(d)
				switch name {
				case "ftell", "ftello", "fgetpos":
					offset = 0
					whence = 1
				case "fsetpos":
					offset = int64(int32(R32(b)))
					whence = 0
				}
				tell := name == "ftell" || name == "ftello" || name == "fgetpos"
				if whence == 1 && !tell {
					offset -= int64(len(f.push))
				}
				pos, err := f.file.Seek(offset, whence)
				if err != nil {
					return fileErr(c, err)
				}
				if tell {
					pos -= int64(len(f.push))
				} else {
					f.push = nil
					if name != "lseek" {
						W16(a+12, R16(a+12)&^32)
					}
				}
				if name == "fgetpos" {
					W32(b, uint32(pos))
					return 0
				}
				if tell || name == "lseek" {
					return uint32(pos)
				}
				return 0
			case "fstat":
				f := filesC[a]
				if f == nil {
					return failC(c, 9)
				}
				st, err := f.file.Stat()
				if err != nil {
					return fileErr(c, err)
				}
				statC(b, st)
				return 0
			case "stat", "access", "mkdir", "unlink", "remove", "rename", "utime":
				r, p, err := rootC(Str(a))
				if err != nil {
					return fileErr(c, err)
				}
				defer r.Close()
				switch name {
				case "stat", "access":
					var st os.FileInfo
					st, err = r.Stat(p)
					if err == nil {
						if name == "stat" {
							statC(b, st)
						} else if b&^7 != 0 {
							return failC(c, 22)
						} else if uint32(st.Mode().Perm()>>6)&b != b {
							return failC(c, 13)
						}
					}
				case "mkdir":
					err = r.Mkdir(p, 0700)
				case "unlink", "remove":
					if name == "unlink" {
						if st, x := r.Lstat(p); x == nil && st.IsDir() {
							return failC(c, 21)
						}
					}
					err = r.Remove(p)
				case "rename":
					var dest string
					dest, err = guestPath(Str(b))
					if err == nil {
						err = r.Rename(p, dest)
					}
				case "utime":
					at, mt := time.Now(), time.Now()
					if b != 0 {
						at = time.Unix(int64(int32(R32(b))), 0)
						mt = time.Unix(int64(int32(R32(b+4))), 0)
					}
					err = r.Chtimes(p, at, mt)
				}
				if err != nil {
					return fileErr(c, err)
				}
				return 0
			case "basename", "dirname":
				s := Str(a)
				if s == "" {
					return cstring(".")
				}
				s = path.Clean(s)
				if name == "basename" {
					s = path.Base(s)
				} else {
					s = path.Dir(s)
				}
				WStr(a, s)
				return a
			case "mmap":
				if b == 0 || b > HeapEnd-HeapBase {
					return failC(c, 22)
				}
				if e&16 != 0 {
					panic("mmap: MAP_FIXED unsupported")
				}
				n := (b + 4095) &^ 4095
				p := allocAligned(n, 4096)
				if p == 0 {
					return failC(c, 12)
				}
				clear(Bytes(p, n))
				if e&32 == 0 {
					f := filesC[c.Arg(4)]
					if f == nil {
						Free(p)
						return failC(c, 9)
					}
					if e&1 != 0 && d&2 != 0 {
						Free(p)
						panic("mmap: writable shared file unsupported")
					}
					_, err := f.file.ReadAt(Bytes(p, b), int64(c.Arg(5)))
					if err != nil && err != io.EOF {
						Free(p)
						return fileErr(c, err)
					}
				}
				return p
			case "munmap":
				if a%4096 != 0 || b == 0 || sizes[a] != (b+4095)&^4095 {
					return failC(c, 22)
				}
				Free(a)
				return 0
			case "fcntl", "ioctl":
				return controlFD(c, name, a, b, d)
			}
			panic(name + ": unsupported")
		})
	}
}
