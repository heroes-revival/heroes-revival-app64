//go:build android && cgo && gpu

package main

/*
#include <jni.h>
#include <stdlib.h>
#include <unistd.h>
#include <fcntl.h>
static const char* chars(JNIEnv* e, jstring s) { return (*e)->GetStringUTFChars(e,s,NULL); }
static void releaseChars(JNIEnv* e, jstring s, const char* p) { (*e)->ReleaseStringUTFChars(e,s,p); }
static jstring string16(JNIEnv* e, jchar* p, int n) { return (*e)->NewString(e,p,n); }
static int redirectLog(const char* path) {
 int fd=open(path,O_WRONLY|O_CREAT|O_TRUNC|O_APPEND|O_CLOEXEC,0600);
 if(fd<0) return -1;
 int ok=dup2(fd,1)>=0 && dup2(fd,2)>=0;
 if(fd>2) close(fd);
 return ok?0:-1;
}
*/
import "C"
import (
	"fmt"
	"os"
	"sync"
	"unicode/utf16"
	"unsafe"
)

func fromJava(e *C.JNIEnv, s C.jstring) string {
	p := C.chars(e, s)
	if p == nil {
		return ""
	}
	defer C.releaseChars(e, s, p)
	return C.GoString(p)
}
func toJava(e *C.JNIEnv, s string) C.jstring {
	if s == "" {
		return 0
	}
	u := utf16.Encode([]rune(s))
	return C.string16(e, (*C.jchar)(unsafe.Pointer(&u[0])), C.int(len(u)))
}
func report(e *C.JNIEnv, err error) C.jstring {
	if err == nil {
		return 0
	}
	fmt.Fprintln(os.Stderr, err)
	return toJava(e, err.Error())
}

var videoMu sync.Mutex
var pendingVideo string

func appHook(class, name, sig string, args []any) (any, bool) {
	if name != "LaunchVideo" {
		return nil, false
	}
	var file string
	if len(args) > 0 {
		file, _ = args[0].(string)
	}
	if file == "" {
		fmt.Fprintln(os.Stderr, "LaunchVideo: missing filename", sig)
		videoEnds = true
	} else {
		videoStarts = true
		videoMu.Lock()
		pendingVideo = file
		videoMu.Unlock()
	}
	return nil, true
}

//export Java_heroes_revival_Main_start
func Java_heroes_revival_Main_start(e *C.JNIEnv, _ C.jclass, root, libs, net, log C.jstring, w, h C.jint) C.jstring {
	p := C.CString(fromJava(e, log))
	defer C.free(unsafe.Pointer(p))
	if C.redirectLog(p) != 0 {
		return report(e, fmt.Errorf("cannot open log.txt"))
	}
	Root = fromJava(e, root)
	NetAddr = fromJava(e, net)
	JavaHook = appHook
	screenW, screenH = int(w), int(h)
	glStart()
	fmt.Println("GPU surface", w, h)
	err := StartGame(Options{Libs: fromJava(e, libs), W: int(w), H: int(h)})
	if err == nil {
		initAudio()
	}
	return report(e, err)
}

//export Java_heroes_revival_Main_frame
func Java_heroes_revival_Main_frame(e *C.JNIEnv, _ C.jclass) C.jstring { return report(e, Frame()) }

//export Java_heroes_revival_Main_touch
func Java_heroes_revival_Main_touch(e *C.JNIEnv, _ C.jclass, id, action, x, y C.jint) {
	Touch(int(id), int(action), int(x), int(y))
}

//export Java_heroes_revival_Main_lifecycle
func Java_heroes_revival_Main_lifecycle(e *C.JNIEnv, _ C.jclass, op, w, h C.jint) C.jstring {
	switch op {
	case 0:
		return report(e, renderCall("nativePause"))
	case 1:
		return report(e, renderCall("nativeResume"))
	case 2:
		glStart()
		screenW, screenH = int(w), int(h)
		if err := renderCall("nativeInitRenderer", uint32(w), uint32(h)); err != nil {
			return report(e, err)
		}
		return report(e, renderCall("nativeRefreshRenderer"))
	}
	return report(e, fmt.Errorf("bad lifecycle event %d", op))
}

//export Java_heroes_revival_Main_video
func Java_heroes_revival_Main_video(e *C.JNIEnv, _ C.jclass) C.jstring {
	videoMu.Lock()
	s := pendingVideo
	pendingVideo = ""
	videoMu.Unlock()
	return toJava(e, s)
}

//export Java_heroes_revival_Main_videoDone
func Java_heroes_revival_Main_videoDone(e *C.JNIEnv, _ C.jclass) {
	Big.Lock()
	videoEnds = true
	Big.Unlock()
}
