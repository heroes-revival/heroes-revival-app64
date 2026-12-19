package main

import (
	"bytes"
	"fmt"
	"os"
	"time"
)

// The game as the rest of the program sees it. Every function here takes
// Big itself; call Frame, Resize and Touch from the drawing thread only.

type Options struct {
	Libs string // folder of the original libraries
	W, H int
}

const renderer = "Java_com_namco_namcoworks_mainRenderer_"

var (
	mainCPU, audioCPU *CPU
	gameSyms          map[string]uint32
	rendererObj       uint32
	videoStarts       bool // the opening video is on the screen
	videoEnds         bool // the opening video is over, or cannot be shown
	gameTouches       = make(chan [4]int, 256)
	apkPath           = "/data/app/game.apk"

	// JavaHook, when set, answers calls the game makes to Java before the
	// defaults below. It runs with Big held: it must not block.
	JavaHook func(class, name, sig string, args []any) (v any, known bool)
)

var loadOrder = []string{"libstlport_shared.so", "libfmodex.so", "libNwUtilityLib.so", "libNwCGSLib.so", "libNwSocialLib.so",
	"libNwResultsLib.so", "libNwCustomStoriesLib.so", "libNwIAP.so", "libNMALib.so", "libNwLegal.so", "libDigimonJNI.so"}

func javaAnswer(m *jmethod, args []any) (v any, known bool) {
	if JavaHook != nil {
		if v, known = JavaHook(m.class, m.name, m.sig, args); known {
			return
		}
	}
	switch m.name {
	case "sApkFilePath", "JGetApkPath":
		return apkPath, true
	case "JGetInternalPath":
		return "/data/files", true
	case "JGetInternalLibPath":
		return "/data/lib", true
	case "LaunchVideo":
		videoEnds = true
		return nil, true
	case "getNetworkCurrentStatus", "hasInternetConnection", "HasInternetConnection":
		return true, true
	case "convertCStringToJniSafeString":
		b := args[0].([]byte)
		if i := bytes.IndexByte(b, 0); i >= 0 {
			b = b[:i]
		}
		return string(b), true
	case "JGetFreeSpaceMB":
		return 4096, true
	case "GetAppPackageName":
		return "com.bandainamcogames.google.digimonheroes", true
	case "GetBuildVersion":
		return "1.0.52", true
	case "GetBuildVersionCode":
		return 11368, true
	case "JGetDeviceAndroidOSName":
		return "Android 11;sdk=30", true
	case "JGetDeviceAndroidModel", "JGetDeviceAndroidModelManufacturer":
		return "Test/Interpreter", true
	case "JGetDeviceMACAddr":
		return "00:00:00:00:00:00", true
	case "JGetDeviceAndroidID":
		return "0123456789abcdef", true
	}
	return nil, false
}

// StartGame loads the libraries and runs the game's start up, which takes
// some seconds. Root, NetAddr and Trace are set before it.
func StartGame(o Options) (err error) {
	Big.Lock()
	defer Big.Unlock()
	c := &CPU{ID: 1}
	c.R[13] = StackTop - 64
	mainCPU = c
	defer stopped(c, &err)
	Mem = newMemory()
	LibcInit()
	// FMOD makes no sound on a processor without NEON, and asks this file.
	os.MkdirAll(Root+"/proc", 0o700)
	os.WriteFile(Root+"/proc/cpuinfo", []byte("Processor\t: ARMv7 Processor rev 0 (v7l)\nprocessor\t: 0\n\nFeatures\t: swp half thumb fastmult vfp edsp neon vfpv3 tls\nCPU architecture: 7\n\nHardware\t: Trial\n"), 0o600)
	start := time.Now()
	step := func(what string) {
		fmt.Printf("%-28s ok  %10d instructions  %v\n", what, c.Steps, time.Since(start).Round(time.Millisecond))
	}
	loadLibs(o.Libs, loadOrder)
	step("load and link")
	for _, l := range libs {
		for _, f := range l.init {
			c.Call(f)
		}
	}
	jniInit()
	for _, l := range libs {
		if f := l.syms["JNI_OnLoad"]; f != 0 {
			c.Call(f, jniVM, 0)
		}
	}
	step("libraries started")
	gameSyms = libs[len(libs)-1].syms
	rendererObj = newRef(&jobject{"com/namco/namcoworks/mainRenderer"})
	c.Call(gameSyms[renderer+"nativeInit"], jniEnv, rendererObj, uint32(o.W), uint32(o.H))
	c.Call(gameSyms["Java_com_namco_network_NetworkObserver_nativeNetworkStatusChanged"], jniEnv, rendererObj, 1)
	step("nativeInit")
	audioCPU = &CPU{ID: 2}
	audioCPU.R[13] = Malloc(StackSize) + StackSize - 64
	return nil
}

// Frame runs the touches waiting and draws one frame.
func Frame() (err error) {
	Big.Lock()
	defer Big.Unlock()
	c := mainCPU
	defer stopped(c, &err)
	if videoStarts {
		videoStarts = false
		c.Call(gameSyms["Java_com_namco_namcoworks_NativeVideoView_PostVideoStateChanged"], jniEnv, rendererObj, 0, 0)
	}
	if videoEnds {
		videoEnds = false
		c.Call(gameSyms["Java_com_namco_namcoworks_NativeVideoView_PostVideoStateChanged"], jniEnv, rendererObj, 0, 4)
	}
	for len(gameTouches) > 0 {
		t := <-gameTouches
		c.Call(gameSyms[renderer+"nativeTouchEvent"], jniEnv, rendererObj, uint32(t[0]), uint32(t[1]), u32(float32(t[2])), u32(float32(t[3])))
	}
	c.Call(gameSyms[renderer+"nativeRender"], jniEnv, rendererObj)
	return nil
}

// Touch: action 0 down, 1 up, 2 move. Any thread may call it.
func Touch(pointer, action, x, y int) {
	select {
	case gameTouches <- [4]int{pointer, action, x, y}:
	default:
	}
}

// renderCall runs a nativeXxx of the renderer that takes no arguments:
// nativePause, nativeResume, nativeRefreshRenderer, nativeDestroy...
func renderCall(name string, args ...uint32) (err error) {
	Big.Lock()
	defer Big.Unlock()
	defer stopped(mainCPU, &err)
	mainCPU.Call(gameSyms[renderer+name], append([]uint32{jniEnv, rendererObj}, args...)...)
	return nil
}

// stopped turns a stop of the guest into an error that says where it was.
func stopped(c *CPU, err *error) {
	e := recover()
	if e == nil {
		return
	}
	if os.Getenv("GOSTACK") != "" {
		panic(e)
	}
	s := fmt.Sprintf("STOPPED at %s\n  called from %s\n  %v\n  r0-r15 %x\n", where(c.PC), where(c.R[14]), e, c.R)
	for a, n := c.R[13], 0; a < c.R[13]+2000 && a+4 < MemSize && n < 14; a += 4 {
		if v := R32(a); v > LibBase && v < nextBase {
			s += "   stack: " + where(v) + "\n"
			n++
		}
	}
	*err = fmt.Errorf("%s", s)
}
