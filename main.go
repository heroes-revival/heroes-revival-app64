// Runs the game's own 32-bit ARM libraries, unchanged, inside a 64-bit
// program. See README.md for a map of the files.
package main

import (
	"flag"
	"fmt"
	"os"
	"time"
)

// main is the version without an app: for tests on a computer or a shell.
func main() {
	dir := flag.String("libs", "libs", "folder of the libraries")
	flag.StringVar(&Root, "root", "root", "folder that plays the part of /")
	flag.StringVar(&NetAddr, "net", "", "only address the game may talk to")
	flag.BoolVar(&Trace, "trace", false, "list files, connections and threads")
	frames := flag.Int("frames", 0, "frames to draw")
	shot := flag.String("shot", "shot.png", "picture of the last frame")
	every := flag.Int("every", 0, "also save a picture every n frames")
	pause := flag.Duration("pause", 0, "wait between frames")
	var taps [][3]int
	flag.Func("tap", "frame,x,y (may repeat)", func(s string) error {
		var t [3]int
		_, err := fmt.Sscanf(s, "%d,%d,%d", &t[0], &t[1], &t[2])
		taps = append(taps, t)
		return err
	})
	flag.IntVar(&screenW, "w", screenW, "width")
	flag.IntVar(&screenH, "h", screenH, "height")
	cpus := flag.String("cputest", "", "only run the processor tests of this folder")
	flag.Parse()
	if *cpus != "" {
		cpuTest(*cpus)
		return
	}
	glStart()
	must := func(err error) {
		if err != nil {
			fmt.Print(err)
			savePNG(*shot)
			os.Exit(1)
		}
	}
	must(StartGame(Options{*dir, screenW, screenH}))
	var busy time.Duration
	last := mainCPU.Steps
	start := time.Now()
	for i := 0; i < *frames; i++ {
		skipDraw = *every > 0 && i%*every != *every-1
		for _, t := range taps {
			if t[0] == i || t[0]+3 == i {
				Touch(0, int(b2u(t[0] != i)), t[1], t[2])
			}
		}
		began := time.Now()
		must(Frame())
		if skipDraw {
			busy += time.Since(began)
		}
		if !skipDraw && *every > 0 {
			savePNG(fmt.Sprintf("%s-%05d.png", *shot, i+1))
		}
		time.Sleep(*pause)
		if i%200 == 199 {
			fmt.Printf("frame %d: %v each, %d instructions, %d pictures, %v\n", i+1, busy/200, (mainCPU.Steps-last)/200, len(textures), time.Since(start).Round(time.Millisecond))
			busy, last = 0, mainCPU.Steps
		}
	}
	savePNG(*shot)
}
