# Heroes Revival — 64-bit app

The mobile card game *Heroes* only exists as a 32-bit Android app, and many recent phones run only 64-bit apps. This
project is a 64-bit app that runs the player's **own copy** of the game through a translator, without changing the
game's program.

> **Just want to play?** You do not need this repository. The
> **[patcher](https://github.com/heroes-revival/heroes-revival-patcher#play-without-a-computer)** already comes with the result and puts your game inside.
>
> **Finished, not maintained.** There is no support, and issues and pull requests are closed. You are free to copy
> the project ("fork"), change it and share your version. See [CONTRIBUTING.md](CONTRIBUTING.md).

It contains no part of the game. What it builds is an app without a game in it.

## The projects

| Project | What it is | For whom |
|---|---|---|
| [heroes-revival-patcher](https://github.com/heroes-revival/heroes-revival-patcher) | **Start here to play.** Turns your copy of the game into an app that works again | Players |
| [heroes-revival-server](https://github.com/heroes-revival/heroes-revival-server) | Plays the part of the old servers. Already inside the apps the patcher makes; run it on a computer to change settings, use the trainer or develop | Curious players, developers |
| **heroes-revival-app64** (this one) | The translator that lets the 32-bit game run on 64-bit phones. Already inside the patcher | Developers |
| [Documentation index](https://github.com/heroes-revival/heroes-revival-server/blob/main/docs/README.md) | How the game, its server and their requests work | Curious players, developers |

None of them includes the game or its files.

## What works today

| | |
|---|---|
| ✅ Works | Tried on a POCO X7 Pro: start, login, maps, battles, arena, story scenes, opening video, music and sounds |
| ✅ Works | The server runs inside the app: no computer, no internet |
| 🟡 Not tried | Any other phone, and sessions of several hours |
| ❌ Known problems | Once, while loading, the app closed ("unexpected fault address"); it did not happen again and the cause is not known |
| ❌ Known problems | A black strip under the cards in battle on long screens |
| ❌ Not supported | 32-bit phones (they run the game itself, see the patcher), PC emulators, iPhone |

Measured on that phone: 16.7 ms per picture on average (60 a second), with about one in five above 20 ms.

## How it works

```
  heroes.revival (64-bit app)
  ├─ Java part            screen, touch, video, starts the rest          app/
  ├─ engine (Go)          loads the game's 32-bit libraries and answers  *.go
  │  │                    everything they ask of Android
  │  └─ translator        turns 32-bit ARM code into 64-bit code         jit/ (dynarmic)
  ├─ server               the Heroes Revival server, as a program
  └─ added by the patcher the game, its libraries, the game files
```

The game's libraries expect an Android phone around them: the C library, files, threads, network, OpenGL ES 1,
sound, and the Java side. The engine gives each of them an address that stands for "ask the engine"; when the
game calls one, the engine does the work with the phone's real 64-bit functions and puts the answer where the game
expects it.

| File | What it does |
|---|---|
| `elf.go` | Loads the 32-bit libraries and connects their functions |
| `core.go`, `cpu.go`, `vfp.go` | A plain interpreter of ARM code: slow, but easy to follow and runs on a computer. Used for tests |
| `jit.go`, `jit/` | The fast translator, around [dynarmic](https://github.com/Vita3K/dynarmic) |
| `libc*.go` | The C library: memory, text, files, network, threads |
| `gl.go`, `gl_gpu.go` | OpenGL ES 1 |
| `audio.go`, `jni.go` | Sound (OpenSL ES), and the Java functions the game calls |
| `game.go`, `app_android.go` | Starts the game and passes pictures, touches and events |
| `cputest/` | A small program run both here and on a real processor, to compare the answers |
| `imports.txt` | The names of the Android functions the game's libraries ask for |

Only one of the game's threads runs at a time (the `Big` lock). It made everything simpler and has been fast enough.

## Building it yourself

You need:

- [Go](https://go.dev/dl/) 1.27 or newer, a JDK (11 or newer), CMake and Ninja, and a shell (on Windows, Git Bash);
- the Android SDK with `platforms;android-33`, `build-tools;36.0.0` and `ndk;27.2.12479018`. Set `ANDROID_HOME` to its folder;
- the [server](https://github.com/heroes-revival/heroes-revival-server) and the [patcher](https://github.com/heroes-revival/heroes-revival-patcher) next to this folder, in folders named `server` and `patcher`
  (or set `SERVER` and `PATCHER`).

```
sh get-deps.sh      downloads dynarmic and Boost, in fixed versions
sh jit/build.sh     builds the translator (a few minutes, once)
sh build.sh         writes parts/
```

Copy `parts` next to the `patch` program and run `patch offline heroes-game-files.zip`. The result is
`output/heroes-revival-64bit.apk`.

Without Android, `go test .` checks the C library functions, and `go run . -cputest cputest` compares the
interpreter with the real processor's answers (compile the test programs first with `sh cputest/build.sh`, which needs the NDK).

When something goes wrong on the phone: `DEBUG=true sh build.sh` makes an app that can be inspected, and
`adb logcat` shows what the engine says.

## What to do next

1. Try it on other phones and report the model, the Android version and what happened.
2. Find the rare stop while loading.
3. A faster start (about 7 seconds today).
4. Long sessions: heat, battery and memory were not measured.

## Credits

- [dynarmic](https://github.com/Vita3K/dynarmic), the Vita3K project's version (0BSD license), with the small changes in `jit/dynarmic.patch`.
- [Boost](https://www.boost.org/) (Boost Software License), used by dynarmic.

Both are downloaded when building and are not part of this repository.

## Legal and copyright

- **Unofficial fan project, with no commercial purpose.** It is not affiliated with, authorized, endorsed or sponsored by
  the original game's developers, publisher or rights holders.
- **The game is not here.** This repository has no code, pictures, sounds or data taken from it; the function and package names that appear are only those the game needs to run. Each player supplies their own copy. The game, its characters, names, pictures, music and texts belong to their
  respective owners. All trademarks belong to their owners and, where they appear, only say what the software works with.
- **The license below covers only this project's own code.** It gives no rights over the game. Please do not share the
  game, its files or an app that has the game inside, and follow the laws of your country.
- **No warranty.** The software is provided as it is; you use it at your own risk.

## License

GNU General Public License, version 3 or later (see [LICENSE](LICENSE)).
