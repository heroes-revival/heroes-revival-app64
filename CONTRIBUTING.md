# Contributing

- **No game content, ever.** No part of the game in the repository, in tests or in issues. Tests use
  invented data. The only game-related things allowed are the names needed for the game to run.
- **Never share an app with the game inside.**
- Before a pull request: `gofmt -l .` prints nothing, `go vet .` and `go test .` pass. After a change in `cpu.go`, `vfp.go` or `jit/`,
  run the processor test too (see the README).
- Keep each pull request about one thing and explain how you checked it.

## Who looks after this project

The person who started it is not continuing, so nobody may be there to review a pull request. That should
not stop you:

- **Fork it.** The license lets you copy the project, change it and share your version, as long as your
  version stays under the same license with its source code. You do not need permission.
- **Want to take care of it?** Open an issue titled "Maintainer" saying what you would like to do. If
  nobody answers, start from your own fork and say so there, so others can find it.
- **Looking for an active version?** Check the list of forks and the open issues.
