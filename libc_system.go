package main

import (
	"fmt"
	"math"
	"os"
	"strings"
	"time"
)

var libcStart time.Time
var tmBuf, tzBuf, localeBuf, passwdBuf uint32
var errorsC, signalsC map[uint32]uint32

func writeTM(p uint32, t time.Time) uint32 {
	zone, offset := t.Zone()
	if len(zone) > 31 {
		zone = zone[:31]
	}
	WStr(tzBuf, zone)
	dst := 0
	if t.IsDST() {
		dst = 1
	}
	for i, v := range []int{t.Second(), t.Minute(), t.Hour(), t.Day(), int(t.Month()) - 1, t.Year() - 1900, int(t.Weekday()), t.YearDay() - 1, dst, offset, int(tzBuf)} {
		W32(p+4*uint32(i), uint32(v))
	}
	return p
}
func init() {
	libcResets = append(libcResets, func() {
		libcStart = time.Now()
		tmBuf = zeroAlloc(44)
		tzBuf = zeroAlloc(32)
		localeBuf = cstring("C")
		errorsC = map[uint32]uint32{}
		signalsC = map[uint32]uint32{}
		passwdBuf = zeroAlloc(28)
		W32(passwdBuf, cstring("app"))
		W32(passwdBuf+4, cstring("x"))
		W32(passwdBuf+8, 10000)
		W32(passwdBuf+12, 10000)
		W32(passwdBuf+16, cstring("/"))
		W32(passwdBuf+20, cstring("/system/bin/sh"))
	})
	for _, name := range strings.Fields("alarm bsd_signal clock_gettime ftime getegid getenv geteuid getgid gethostname getpid getpwuid gettimeofday getuid gmtime gmtime_r localtime mktime setlocale sigaction strerror strerror_r sysconf time") {
		bindC(name, func(c *CPU, a, b, d, e uint32) uint32 {
			now := time.Now()
			switch name {
			case "time":
				v := uint32(now.Unix())
				if a != 0 {
					W32(a, v)
				}
				return v
			case "gettimeofday":
				if a != 0 {
					W32(a, uint32(now.Unix()))
					W32(a+4, uint32(now.Nanosecond()/1000))
				}
				if b != 0 {
					W64(b, 0)
				}
			case "ftime":
				_, off := now.Zone()
				W32(a, uint32(now.Unix()))
				W16(a+4, uint16(now.Nanosecond()/1e6))
				W16(a+6, uint16(-off/60))
				W16(a+8, 0)
				if now.IsDST() {
					W16(a+8, 1)
				}
			case "clock_gettime":
				switch a {
				case 0, 5:
					W32(b, uint32(now.Unix()))
					W32(b+4, uint32(now.Nanosecond()))
				case 1, 4, 6, 7:
					elapsed := now.Sub(libcStart)
					W32(b, uint32(elapsed/time.Second))
					W32(b+4, uint32(elapsed%time.Second))
				default:
					return failC(c, 22)
				}
			case "gmtime", "gmtime_r", "localtime":
				t := time.Unix(int64(int32(R32(a))), 0)
				if name != "localtime" {
					t = t.UTC()
				}
				if name != "gmtime_r" {
					b = tmBuf
				}
				return writeTM(b, t)
			case "mktime":
				field := func(i uint32) int { return int(int32(R32(a + 4*i))) }
				t := time.Date(field(5)+1900, time.Month(field(4)+1), field(3), field(2), field(1), field(0), 0, time.Local)
				if t.Unix() < math.MinInt32 || t.Unix() > math.MaxInt32 {
					return failC(c, 75)
				}
				writeTM(a, t)
				return uint32(t.Unix())
			case "getuid", "getgid", "geteuid", "getegid":
				return 10000
			case "getpid":
				return 1
			case "getpwuid":
				if a == 10000 {
					return passwdBuf
				}
				return 0
			case "gethostname":
				if b < 10 {
					return failC(c, 36)
				}
				WStr(a, "localhost")
			case "getenv":
				return 0 // isolated guest environment is empty
			case "setlocale":
				if b != 0 {
					switch Str(b) {
					case "", "C", "POSIX", "C.UTF-8":
					default:
						return 0
					}
				}
				return localeBuf
			case "sysconf":
				switch a {
				case 0x27, 0x28:
					return 4096
				case 0x60, 0x61:
					return 1
				case 0x62, 0x63:
					return MemSize / 4096
				case 6:
					return 100
				case 5:
					return 1024
				default:
					panic(fmt.Sprintf("sysconf: unsupported key %#x", a))
				}
			case "strerror", "strerror_r":
				s := map[uint32]string{0: "Success", 1: "Operation not permitted", 2: "No such file or directory", 3: "No such process", 4: "Interrupted system call", 5: "Input/output error", 9: "Bad file descriptor", 11: "Resource temporarily unavailable", 12: "Out of memory", 13: "Permission denied", 16: "Device or resource busy", 17: "File exists", 20: "Not a directory", 21: "Is a directory", 22: "Invalid argument", 28: "No space left on device", 32: "Broken pipe", 34: "Numerical result out of range", 38: "Function not implemented", 104: "Connection reset by peer", 107: "Transport endpoint is not connected", 110: "Connection timed out", 111: "Connection refused", 115: "Operation now in progress"}[a]
				if s == "" {
					s = fmt.Sprintf("Unknown error %d", int32(a))
				}
				if name == "strerror" {
					if errorsC[a] == 0 {
						errorsC[a] = cstring(s)
					}
					return errorsC[a]
				}
				if d > 0 {
					WStr(b, s[:min(len(s), int(d-1))])
				}
				if int(d) <= len(s) {
					return 34
				}
			case "alarm":
				if a != 0 {
					panic("alarm: asynchronous signal delivery unsupported")
				}
				return 0
			case "bsd_signal", "sigaction":
				if a == 0 || a > 64 || a == 9 || a == 19 {
					return failC(c, 22)
				}
				old := signalsC[a]
				if name == "bsd_signal" {
					signalsC[a] = b
					return old
				}
				if d != 0 {
					clear(Bytes(d, 16))
					W32(d, old)
				}
				if b != 0 {
					signalsC[a] = R32(b)
					if Trace {
						fmt.Fprintln(os.Stderr, "sigaction: guest handler recorded only", a)
					}
				}
			default:
				panic(name + ": unsupported")
			}
			return 0
		})
	}
}
