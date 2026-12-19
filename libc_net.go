package main

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"strconv"
	"strings"
	"syscall"
	"time"
)

type cSocket struct {
	conn                              net.Conn
	kind, flags, err                  uint32
	connecting, closed, eof, writeOff bool
	buf                               []byte
	packets                           chan []byte
	stop                              chan struct{}
	timeout                           time.Duration
	local, remote                     string
	opts                              map[[2]uint32][]byte
}

var sockets map[uint32]*cSocket
var netWake chan struct{}
var beC = binary.BigEndian

func wakeNet() { close(netWake); netWake = make(chan struct{}) }
func waitNet(end time.Time) bool {
	ch := netWake
	ok := true
	withoutBig(func() {
		if end.IsZero() {
			<-ch
			return
		}
		timer := time.NewTimer(time.Until(end))
		defer timer.Stop()
		select {
		case <-ch:
		case <-timer.C:
			ok = false
		}
	})
	return ok
}
func makeSock(kind uint32) uint32 {
	fd := newFD()
	sockets[fd] = &cSocket{kind: kind & 15, flags: kind&2048 | 2, stop: make(chan struct{}), opts: map[[2]uint32][]byte{}}
	return fd
}
func (s *cSocket) attach(conn net.Conn) {
	s.conn = conn
	s.local = conn.LocalAddr().String()
	s.remote = conn.RemoteAddr().String()
	ch := make(chan []byte, 8)
	s.packets = ch
	go func() {
		for {
			b := make([]byte, 65536)
			n, err := conn.Read(b)
			if n > 0 {
				select {
				case ch <- b[:n]:
				case <-s.stop:
					return
				}
				Big.Lock()
				wakeNet()
				Big.Unlock()
			}
			if err != nil {
				Big.Lock()
				if !s.closed {
					s.eof = true
					if err != io.EOF {
						s.err = netErr(err)
					}
					wakeNet()
				}
				Big.Unlock()
				return
			}
		}
	}()
}
func netErr(err error) uint32 {
	if errors.Is(err, syscall.ECONNRESET) {
		return 104
	}
	if errors.Is(err, syscall.EPIPE) {
		return 32
	}
	if e, ok := err.(net.Error); ok && e.Timeout() {
		return 110
	}
	return 111
}
func closeSocket(c *CPU, fd uint32) uint32 {
	s := sockets[fd]
	if s == nil {
		return failC(c, 9)
	}
	delete(sockets, fd)
	s.closed = true
	close(s.stop)
	if s.conn != nil {
		s.conn.Close()
	}
	wakeNet()
	return 0
}
func familyC(ip net.IP) uint32 {
	if ip.To4() != nil {
		return 2
	}
	return 10
}
func sockaddrC(p, n uint32) string {
	if p == 0 || n < 8 {
		return ""
	}
	port := beC.Uint16(Bytes(p+2, 2))
	var ip net.IP
	switch R16(p) {
	case 2:
		ip = Bytes(p+4, 4)
	case 10:
		if n < 24 {
			return ""
		}
		ip = Bytes(p+8, 16)
	default:
		return ""
	}
	return net.JoinHostPort(ip.String(), strconv.Itoa(int(port)))
}
func addrBytes(addr string) []byte {
	h, p, _ := net.SplitHostPort(addr)
	port, _ := strconv.Atoi(p)
	ip := net.ParseIP(h)
	if ip == nil {
		ip = net.IPv4zero
	}
	b := make([]byte, 28)
	beC.PutUint16(b[2:], uint16(port))
	if v := ip.To4(); v != nil {
		le.PutUint16(b, 2)
		copy(b[4:], v)
		return b[:16]
	}
	le.PutUint16(b, 10)
	copy(b[8:], ip)
	return b
}
func putAddr(p, n uint32, addr string) {
	if p == 0 || n == 0 {
		return
	}
	b := addrBytes(addr)
	copy(Bytes(p, min(R32(n), uint32(len(b)))), b)
	W32(n, uint32(len(b)))
}
func localIP(h string) net.IP {
	if strings.EqualFold(h, "localhost") {
		return net.IPv4(127, 0, 0, 1)
	}
	if ip := net.ParseIP(h); ip != nil {
		return ip
	}
	return net.IPv4(127, 0, 0, 1) // every name is the local server
}
func allowedC(addr string) bool {
	h, p, err := net.SplitHostPort(NetAddr)
	if err != nil {
		return false
	}
	ip := localIP(h)
	return ip != nil && addr == net.JoinHostPort(ip.String(), p)
}
func connectC(c *CPU, fd uint32, addr string) uint32 {
	if Trace {
		fmt.Fprintf(os.Stderr, "connect fd=%d %q\n", fd, addr)
	}
	s := sockets[fd]
	if s == nil {
		return failC(c, 9)
	}
	if addr == "127.0.0.1:80" && NetAddr != "" {
		addr = NetAddr
	}
	if !allowedC(addr) {
		return failC(c, 111)
	}
	if s.connecting {
		return failC(c, 114)
	}
	if s.conn != nil {
		return failC(c, 106)
	}
	network := "tcp"
	if s.kind == 2 {
		network = "udp"
	}
	s.connecting = true
	dial := func() {
		var conn net.Conn
		var err error
		withoutBig(func() { conn, err = net.DialTimeout(network, addr, 10*time.Second) })
		s.connecting = false
		if s.closed {
			if conn != nil {
				conn.Close()
			}
			return
		}
		if err != nil {
			s.err = netErr(err)
		} else {
			s.err = 0
			s.attach(conn)
		}
		wakeNet()
	}
	if s.flags&2048 != 0 && s.kind == 1 {
		go func() { Big.Lock(); defer Big.Unlock(); dial() }()
		return failC(c, 115)
	}
	dial()
	if s.closed {
		return failC(c, 9)
	}
	if s.err != 0 {
		return failC(c, s.err)
	}
	return 0
}
func socketWrite(c *CPU, fd uint32, b []byte, flags, p uint32) uint32 {
	s := sockets[fd]
	if s == nil {
		return failC(c, 9)
	}
	if p != 0 {
		addr := sockaddrC(p, c.Arg(5))
		if !allowedC(addr) {
			return failC(c, 111)
		}
		if s.conn == nil && s.kind == 2 {
			if r := connectC(c, fd, addr); r != 0 {
				return r
			}
		}
		if s.remote != addr {
			return failC(c, 106)
		}
	}
	if s.conn == nil {
		return failC(c, 107)
	}
	if s.writeOff {
		return failC(c, 32)
	}
	if flags&^uint32(0x4040) != 0 {
		panic(fmt.Sprintf("send: unsupported flags %#x", flags))
	}
	data := append([]byte(nil), b...)
	var n int
	var err error
	conn := s.conn
	withoutBig(func() { n, err = conn.Write(data) })
	if err != nil && n == 0 {
		return failC(c, netErr(err))
	}
	return uint32(n)
}
func (s *cSocket) fill() {
	if len(s.buf) == 0 {
		select {
		case s.buf = <-s.packets:
		default:
		}
	}
}
func socketRead(c *CPU, fd uint32, b []byte, flags, p, n uint32) uint32 {
	s := sockets[fd]
	if s == nil {
		return failC(c, 9)
	}
	if s.conn == nil {
		return failC(c, 107)
	}
	if flags&^uint32(0x142) != 0 {
		panic(fmt.Sprintf("recv: unsupported flags %#x", flags))
	}
	var end time.Time
	if s.timeout > 0 {
		end = time.Now().Add(s.timeout)
	}
	total := 0
	for total < len(b) {
		s.fill()
		if len(s.buf) == 0 {
			if total > 0 && (s.eof || s.closed || s.flags&2048 != 0 || flags&64 != 0) {
				break
			}
			if s.closed {
				return failC(c, 9)
			}
			if s.err != 0 {
				return failC(c, s.err)
			}
			if s.eof {
				break
			}
			if s.flags&2048 != 0 || flags&64 != 0 || !waitNet(end) {
				if total > 0 {
					break
				}
				return failC(c, 11)
			}
			continue
		}
		k := copy(b[total:], s.buf)
		total += k
		if flags&2 != 0 {
			break
		}
		s.buf = s.buf[k:]
		if s.kind == 2 {
			s.buf = nil
			break
		}
		if flags&256 == 0 {
			break
		}
	}
	putAddr(p, n, s.remote)
	return uint32(total)
}
func controlFD(c *CPU, name string, fd, op, arg uint32) uint32 {
	var flags *uint32
	s := sockets[fd]
	if s != nil {
		flags = &s.flags
	} else if f := filesC[fd]; f != nil {
		flags = &f.flags
	} else {
		return failC(c, 9)
	}
	if name == "fcntl" {
		switch op {
		case 1:
			return *flags >> 19 & 1
		case 2:
			*flags = *flags&^0x80000 | (arg&1)<<19
			return 0
		case 3:
			return *flags &^ 0x80000
		case 4:
			*flags = *flags&^2048 | arg&2048
			return 0
		}
	}
	if name == "ioctl" {
		switch op {
		case 0x5421:
			*flags &^= 2048
			if R32(arg) != 0 {
				*flags |= 2048
			}
			return 0
		case 0x541b:
			if s != nil {
				s.fill()
				W32(arg, uint32(len(s.buf)))
				return 0
			}
		}
	}
	panic(fmt.Sprintf("%s: unsupported command %#x", name, op))
}
func readyC(fd uint32) uint16 {
	if filesC[fd] != nil {
		return 5
	}
	s := sockets[fd]
	if s == nil {
		return 32
	}
	s.fill()
	var r uint16
	if s.err != 0 {
		r |= 8
	}
	if s.eof {
		r |= 16
	}
	if len(s.buf) > 0 || s.eof {
		r |= 1
	}
	if s.conn != nil || s.err != 0 {
		r |= 4
	}
	return r
}
func pollC(c *CPU, name string, a, b, d, e uint32) uint32 {
	var end time.Time
	if name == "poll" {
		if int32(d) >= 0 {
			end = time.Now().Add(time.Duration(d) * time.Millisecond)
		}
		if b > 65536 {
			return failC(c, 22)
		}
	} else {
		if a > 1024 {
			return failC(c, 22)
		}
		if p := c.Arg(4); p != 0 {
			end = time.Now().Add(time.Duration(R32(p))*time.Second + time.Duration(R32(p+4))*time.Microsecond)
		}
	}
	for {
		var count uint32
		if name == "poll" {
			for i := uint32(0); i < b; i++ {
				p := a + 8*i
				fd := R32(p)
				var r uint16
				if int32(fd) >= 0 {
					r = readyC(fd) & (R16(p+4) | 56)
				}
				W16(p+6, r)
				if r != 0 {
					count++
				}
			}
		} else {
			var sets [3][128]byte
			ptrs := [3]uint32{b, d, e}
			for i, p := range ptrs {
				if p == 0 {
					continue
				}
				for fd := uint32(0); fd < a; fd++ {
					bit := byte(1 << (fd % 8))
					if R8(p+fd/8)&bit == 0 {
						continue
					}
					r := readyC(fd)
					if r&32 != 0 {
						return failC(c, 9)
					}
					if r&[3]uint16{25, 12, 2}[i] != 0 {
						sets[i][fd/8] |= bit
						count++
					}
				}
			}
			if count > 0 || !end.IsZero() && !time.Now().Before(end) {
				for i, p := range ptrs {
					if p != 0 {
						copy(Bytes(p, (a+7)/8), sets[i][:])
					}
				}
				return count
			}
		}
		if count > 0 || !end.IsZero() && !time.Now().Before(end) {
			if name == "select" && count == 0 {
				continue
			}
			return count
		}
		waitNet(end)
	}
}
func init() {
	libcResets = append(libcResets, func() {
		for fd := range sockets {
			closeSocket(nil, fd)
		}
		sockets = map[uint32]*cSocket{}
		netWake = make(chan struct{})
	})
	for _, name := range strings.Fields("socket socketpair connect send sendto recv recvfrom getsockopt setsockopt getpeername getsockname shutdown bind listen accept select poll inet_addr inet_ntop inet_pton getaddrinfo freeaddrinfo gethostbyname if_nametoindex") {
		bindC(name, func(c *CPU, a, b, d, e uint32) uint32 {
			s := sockets[a]
			switch name {
			case "socket":
				if a != 2 && a != 10 {
					return failC(c, 97)
				}
				if b&15 != 1 && b&15 != 2 {
					return failC(c, 93)
				}
				return makeSock(b)
			case "socketpair":
				if a != 1 || b&15 != 1 {
					return failC(c, 97)
				}
				x, y := net.Pipe()
				f, g := makeSock(b), makeSock(b)
				sockets[f].attach(x)
				sockets[g].attach(y)
				W32(e, f)
				W32(e+4, g)
				return 0
			case "bind", "listen", "accept":
				if s == nil {
					return failC(c, 9)
				}
				fmt.Fprintln(os.Stderr, name, "inbound networking denied")
				return failC(c, 13)
			case "connect":
				return connectC(c, a, sockaddrC(b, d))
			case "send", "sendto":
				p := uint32(0)
				if name == "sendto" {
					p = c.Arg(4)
				}
				return socketWrite(c, a, Bytes(b, d), e, p)
			case "recv", "recvfrom":
				var p, n uint32
				if name == "recvfrom" {
					p, n = c.Arg(4), c.Arg(5)
				}
				return socketRead(c, a, Bytes(b, d), e, p, n)
			case "select", "poll":
				return pollC(c, name, a, b, d, e)
			case "shutdown":
				if s == nil {
					return failC(c, 9)
				}
				if s.conn == nil {
					return failC(c, 107)
				}
				if b > 2 {
					return failC(c, 22)
				}
				if b != 1 {
					s.eof = true
				}
				if b != 0 {
					s.writeOff = true
				}
				if tcp, ok := s.conn.(*net.TCPConn); ok {
					if b != 1 {
						tcp.CloseRead()
					}
					if b != 0 {
						tcp.CloseWrite()
					}
				}
				wakeNet()
				return 0
			case "getpeername", "getsockname":
				if s == nil {
					return failC(c, 9)
				}
				addr := s.local
				if name == "getpeername" {
					if s.conn == nil {
						return failC(c, 107)
					}
					addr = s.remote
				}
				putAddr(b, d, addr)
				return 0
			case "getsockopt", "setsockopt":
				if s == nil {
					return failC(c, 9)
				}
				key := [2]uint32{b, d}
				n := c.Arg(4)
				if name == "setsockopt" {
					if n > 256 {
						return failC(c, 22)
					}
					if b == 1 && d == 20 && n >= 8 {
						s.timeout = time.Duration(R32(e))*time.Second + time.Duration(R32(e+4))*time.Microsecond
					}
					s.opts[key] = append([]byte(nil), Bytes(e, n)...)
					return 0
				}
				val := s.opts[key]
				if b == 1 && (d == 4 || d == 3) {
					val = make([]byte, 4)
					if d == 4 {
						le.PutUint32(val, s.err)
						s.err = 0
					} else {
						le.PutUint32(val, s.kind)
					}
				}
				if val == nil {
					return failC(c, 92)
				}
				k := min(R32(n), uint32(len(val)))
				copy(Bytes(e, k), val)
				W32(n, k)
				return 0
			case "if_nametoindex":
				if Str(a) == "lo" {
					return 1
				}
				failC(c, 19)
				return 0
			case "inet_addr":
				ip := net.ParseIP(Str(a)).To4()
				if ip == nil {
					return ^uint32(0)
				}
				return le.Uint32(ip)
			case "inet_pton", "inet_ntop":
				n := uint32(4)
				if a == 10 {
					n = 16
				} else if a != 2 {
					return failC(c, 97)
				}
				if name == "inet_pton" {
					ip := net.ParseIP(Str(b))
					if ip == nil || familyC(ip) != a {
						return 0
					}
					if a == 2 {
						ip = ip.To4()
					}
					copy(Bytes(d, n), ip)
					return 1
				}
				t := net.IP(Bytes(b, n)).String()
				if len(t) >= int(e) {
					failC(c, 28)
					return 0
				}
				WStr(d, t)
				return d
			case "getaddrinfo", "gethostbyname":
				h := "127.0.0.1"
				if a != 0 {
					h = Str(a)
				}
				ip := localIP(h)
				if name == "gethostbyname" {
					if ip.To4() == nil {
						return 0
					}
					p := zeroAlloc(36)
					W32(p, cstring(h))
					W32(p+4, p+24)
					W32(p+8, 2)
					W32(p+12, 4)
					W32(p+16, p+20)
					W32(p+20, p+28)
					copy(Bytes(p+28, 4), ip.To4())
					return p
				}
				W32(e, 0)
				if ip == nil {
					return 8
				}
				port := 0
				if b != 0 {
					service := Str(b)
					switch service {
					case "http":
						port = 80
					case "https":
						port = 443
					default:
						var err error
						port, err = strconv.Atoi(service)
						if err != nil || port < 0 || port > 65535 {
							return 9
						}
					}
				}
				kind, proto := uint32(1), uint32(6)
				if d != 0 {
					if fam := R32(d + 4); fam != 0 && fam != familyC(ip) {
						return 5
					}
					if R32(d+8) == 2 || R32(d+12) == 17 {
						kind, proto = 2, 17
					}
				}
				buf := addrBytes(net.JoinHostPort(ip.String(), strconv.Itoa(port)))
				p := zeroAlloc(64)
				W32(p+4, familyC(ip))
				W32(p+8, kind)
				W32(p+12, proto)
				W32(p+16, uint32(len(buf)))
				W32(p+24, p+32)
				copy(Bytes(p+32, uint32(len(buf))), buf)
				W32(e, p)
				return 0
			case "freeaddrinfo":
				Free(a)
				return 0
			}
			panic(name + ": unsupported")
		})
	}
}
