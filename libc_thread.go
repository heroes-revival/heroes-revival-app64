package main

import (
	"fmt"
	"os"
	"strings"
	"time"
)

func withoutBig(f func()) { Big.Unlock(); defer Big.Lock(); f() }

// All bookkeeping is protected by Big. Wakeups close a channel under Big.
type waitQueue []chan struct{}

func (q *waitQueue) wait() {
	ch := make(chan struct{})
	*q = append(*q, ch)
	withoutBig(func() { <-ch })
}
func (q *waitQueue) wake() {
	if len(*q) > 0 {
		close((*q)[0])
		*q = (*q)[1:]
	}
}

type guestLock struct {
	owner, depth, kind uint32
	q                  waitQueue
}

func (m *guestLock) lock(id uint32) uint32 {
	for m.depth > 0 {
		if m.owner == id {
			if m.kind == 1 {
				break
			}
			if m.kind == 2 {
				return 35
			}
		}
		m.q.wait()
	}
	m.owner = id
	m.depth++
	return 0
}
func (m *guestLock) unlock(id uint32) uint32 {
	if m.depth == 0 || m.owner != id {
		return 1
	}
	m.depth--
	if m.depth == 0 {
		m.q.wake()
	}
	return 0
}

type guestThread struct {
	done              chan struct{}
	result            uint32
	detached, joining bool
}
type threadExit uint32

var locks map[uint32]*guestLock
var conds map[uint32]*waitQueue
var threads map[uint32]*guestThread
var destructors map[uint32]uint32
var tls map[[2]uint32]uint32
var nextThread, nextKey uint32
var stackSlots []uint32

func mutexC(p uint32) *guestLock {
	if locks[p] == nil {
		locks[p] = &guestLock{kind: R32(p) >> 14 & 3}
	}
	return locks[p]
}
func condC(p uint32) *waitQueue {
	if conds[p] == nil {
		conds[p] = new(waitQueue)
	}
	return conds[p]
}
func runThread(id, sp, fn, arg uint32, t *guestThread) {
	Big.Lock()
	defer Big.Unlock()
	c := &CPU{ID: id}
	c.R[13] = sp
	func() {
		defer func() {
			if r := recover(); r != nil {
				if v, ok := r.(threadExit); ok {
					t.result = uint32(v)
				} else {
					panic(r)
				}
			}
		}()
		t.result = c.Call(fn, arg)
	}()
	for pass := 0; pass < 4; pass++ {
		called := false
		for k, v := range tls {
			if k[0] == id {
				delete(tls, k)
				if f := destructors[k[1]]; f != 0 && v != 0 {
					c.Call(f, v)
					called = true
				}
			}
		}
		if !called {
			break
		}
	}
	Free(errPtrs[id])
	delete(errPtrs, id)
	stackSlots = append(stackSlots, sp)
	close(t.done)
	if t.detached {
		delete(threads, id)
	}
}
func init() {
	libcResets = append(libcResets, func() {
		locks = map[uint32]*guestLock{}
		conds = map[uint32]*waitQueue{}
		threads = map[uint32]*guestThread{}
		tls = map[[2]uint32]uint32{}
		destructors = map[uint32]uint32{}
		nextThread = 2 // CPU IDs 1 and 2 belong to the renderer and FMOD.
		nextKey = 0
		stackSlots = nil
		for sp := uint32(HeapEnd + StackSize); sp < StackTop; sp += StackSize {
			stackSlots = append(stackSlots, sp)
		}
	})
	for _, name := range strings.Fields("pthread_attr_destroy pthread_attr_init pthread_attr_setdetachstate pthread_attr_setstacksize pthread_cond_broadcast pthread_cond_wait pthread_create pthread_exit pthread_getspecific pthread_join pthread_key_create pthread_key_delete pthread_mutex_destroy pthread_mutex_init pthread_mutex_lock pthread_mutex_unlock pthread_mutexattr_destroy pthread_mutexattr_init pthread_mutexattr_settype pthread_once pthread_self pthread_setschedparam pthread_setspecific sem_destroy sem_init sem_post sem_wait usleep") {
		bindC(name, func(c *CPU, a, b, d, e uint32) uint32 {
			switch name {
			case "pthread_self":
				return c.ID
			case "pthread_attr_init", "pthread_mutexattr_init":
				W32(a, 0)
			case "pthread_attr_destroy", "pthread_mutexattr_destroy":
				W32(a, 0)
			case "pthread_attr_setdetachstate":
				if b > 1 {
					return 22
				}
				W32(a, b)
			case "pthread_attr_setstacksize":
				if b < 16384 || b > StackSize {
					return 22
				}
				W32(a+8, b)
			case "pthread_setschedparam":
				return 1
			case "pthread_create":
				if len(stackSlots) == 0 {
					return 11
				}
				i := len(stackSlots) - 1
				sp := stackSlots[i]
				stackSlots = stackSlots[:i]
				nextThread++
				id := nextThread
				t := &guestThread{done: make(chan struct{}), detached: b != 0 && R32(b)&1 != 0}
				threads[id] = t
				W32(a, id)
				if Trace {
					fmt.Fprintf(os.Stderr, "pthread_create id=%d sp=%#x fn=%#x\n", id, sp, d)
				}
				go runThread(id, sp, d, e, t)
			case "pthread_exit":
				panic(threadExit(a))
			case "pthread_join":
				if a == c.ID {
					return 35
				}
				t := threads[a]
				if t == nil {
					return 3
				}
				if t.detached || t.joining {
					return 22
				}
				t.joining = true
				withoutBig(func() { <-t.done })
				if b != 0 {
					W32(b, t.result)
				}
				delete(threads, a)
			case "pthread_key_create":
				nextKey++
				destructors[nextKey] = b
				W32(a, nextKey)
			case "pthread_key_delete":
				if _, ok := destructors[a]; !ok {
					return 22
				}
				delete(destructors, a)
				for k := range tls {
					if k[1] == a {
						delete(tls, k)
					}
				}
			case "pthread_setspecific":
				if _, ok := destructors[a]; !ok {
					return 22
				}
				tls[[2]uint32{c.ID, a}] = b
			case "pthread_getspecific":
				return tls[[2]uint32{c.ID, a}]
			case "pthread_mutexattr_settype":
				if b > 2 {
					return 22
				}
				W32(a, b)
			case "pthread_mutex_init":
				kind := uint32(0)
				if b != 0 {
					kind = R32(b) & 3
				}
				W32(a, kind<<14)
				locks[a] = &guestLock{kind: kind}
			case "pthread_mutex_destroy":
				if m := locks[a]; m != nil && (m.depth != 0 || len(m.q) > 0) {
					return 16
				}
				delete(locks, a)
			case "pthread_mutex_lock":
				return mutexC(a).lock(c.ID)
			case "pthread_mutex_unlock":
				return mutexC(a).unlock(c.ID)
			case "pthread_cond_wait":
				m := mutexC(b)
				if m.depth != 1 || m.unlock(c.ID) != 0 {
					return 1
				}
				condC(a).wait()
				return m.lock(c.ID)
			case "pthread_cond_broadcast":
				q := condC(a)
				for len(*q) > 0 {
					q.wake()
				}
			case "pthread_once":
				q := condC(a)
				for R32(a) == 1 {
					q.wait()
				}
				if R32(a) == 0 {
					W32(a, 1)
					defer func() {
						if R32(a) == 1 {
							W32(a, 0)
						}
						for len(*q) > 0 {
							q.wake()
						}
					}()
					c.Call(b)
					W32(a, 2)
				}
			case "sem_init":
				if b != 0 {
					return failC(c, 38)
				}
				W32(a, d)
			case "sem_destroy":
				if len(*condC(a)) > 0 {
					return failC(c, 16)
				}
				delete(conds, a)
			case "sem_post":
				if R32(a) >= 0x7fffffff {
					return failC(c, 75)
				}
				W32(a, R32(a)+1)
				condC(a).wake()
			case "sem_wait":
				for R32(a) == 0 {
					condC(a).wait()
				}
				W32(a, R32(a)-1)
			case "usleep":
				withoutBig(func() { time.Sleep(time.Duration(a) * time.Microsecond) })
			default:
				panic(name + ": unsupported")
			}
			return 0
		})
	}
}
