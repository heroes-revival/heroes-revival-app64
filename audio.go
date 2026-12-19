//go:build android && cgo && gpu

package main

/*
#include <jni.h>
static void *pcmAddress(JNIEnv *e, jobject b) { return (*e)->GetDirectBufferAddress(e,b); }
static jlong pcmCapacity(JNIEnv *e, jobject b) { return (*e)->GetDirectBufferCapacity(e,b); }
*/
import "C"
import (
	"fmt"
	"os"
	"unsafe"
)

const fmodPrefix = "Java_org_fmod_FMODAudioDevice_fmod"

var sound struct {
	info, process, obj, buffer, data, capacity uint32
	disabled                                   bool
	blocks                                     int
}

// Called only after StartGame has created the guest VM and audioCPU.
func initAudio() {
	Big.Lock()
	defer Big.Unlock()
	for _, l := range libs {
		if f := l.syms[fmodPrefix+"GetInfo"]; f != 0 {
			sound.info = f
		}
		if f := l.syms[fmodPrefix+"Process"]; f != 0 {
			sound.process = f
		}
	}
	if sound.info == 0 || sound.process == 0 {
		fmt.Fprintln(os.Stderr, "FMOD: missing audio exports")
		sound.disabled = true
		return
	}
	sound.obj = newRef(&jobject{"org/fmod/FMODAudioDevice"})
	sound.buffer = newRef(&jobject{"java/nio/DirectByteBuffer"})
}

// The JNI table is built by StartGame, so these come before it.
func init() {
	jniSet(230, func(c *CPU) {
		if c.Arg(1) != sound.buffer {
			c.Ret(0)
			return
		}
		c.Ret(sound.data)
	})
	jniSet(231, func(c *CPU) {
		if c.Arg(1) != sound.buffer {
			c.Ret64(^uint64(0))
			return
		}
		c.Ret64(uint64(sound.capacity))
	})
}
func audioCall(fn, arg uint32) (v uint32, err error) {
	defer stopped(audioCPU, &err)
	v = audioCPU.Call(fn, jniEnv, sound.obj, arg)
	return
}
func audioError(err error) C.jint {
	fmt.Fprintln(os.Stderr, "FMOD:", err)
	sound.disabled = true
	return -1
}

//export Java_heroes_revival_Main_audioInfo
func Java_heroes_revival_Main_audioInfo(e *C.JNIEnv, _ C.jclass, i C.jint) C.jint {
	Big.Lock()
	defer Big.Unlock()
	if sound.disabled || audioCPU == nil {
		return -1
	}
	v, err := audioCall(sound.info, uint32(i))
	if err != nil {
		return audioError(err)
	}
	return C.jint(v)
}

//export Java_heroes_revival_Main_audioBlock
func Java_heroes_revival_Main_audioBlock(e *C.JNIEnv, _ C.jclass, b C.jobject) C.jint {
	p, n := C.pcmAddress(e, b), C.pcmCapacity(e, b)
	if p == nil || n <= 0 || n > 4<<20 {
		return -1
	}
	Big.Lock()
	defer Big.Unlock()
	if sound.disabled || audioCPU == nil {
		return -1
	}
	if uint32(n) != sound.capacity {
		Free(sound.data)
		sound.data = zeroAlloc(uint32(n))
		sound.capacity = uint32(n)
		if sound.data == 0 {
			return audioError(fmt.Errorf("PCM allocation failed"))
		}
	}
	if _, err := audioCall(sound.process, sound.buffer); err != nil {
		return audioError(err)
	}
	copy(unsafe.Slice((*byte)(p), int(n)), Bytes(sound.data, uint32(n)))
	if sound.blocks++; sound.blocks%500 == 0 { // about every 10 seconds
		peak := 0
		for pcm := Bytes(sound.data, uint32(n)); len(pcm) > 1; pcm = pcm[2:] {
			peak = max(peak, int(int16(le.Uint16(pcm))))
		}
		fmt.Println("sound: blocks", sound.blocks, "peak", peak)
	}
	return C.jint(n)
}
