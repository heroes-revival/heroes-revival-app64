# Contributing

## Changing the project

The person who started it is not continuing it, so issues and pull requests are closed and there is no support.
That should not stop you:

- **Fork it.** The license lets you copy the project, change it and share your version, as long as your
  version stays under the same license with its source code. You do not need permission.
- **Looking for an active version?** Check the list of forks.

## If you continue it

- **No game content, ever.** No part of the game in the repository or in tests. Tests use
  invented data. The only game-related things allowed are the names needed for the game to run.
- **Never share an app with the game inside.**
- Before sharing a change: `gofmt -l .` prints nothing, `go vet .` and `go test .` pass. After a change in `cpu.go`, `vfp.go` or `jit/`,
  run the processor test too (see the README).
