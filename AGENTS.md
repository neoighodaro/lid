# Planning & Specs
- NEVER commit plans or specs to the repository
- NEVER commit while implementing plans in the superpowers skill or any other skill
- Don't litter code with comments
- Plans, SDD, Specs must only exist inside `.claude/docs` not `.superpowers`, `docs`, `plans`, etc. and not committed

# Documentation
- `README.md` and `docs/` are user-facing documentation and ARE committed. They are not plans or specs
- Every change that affects users updates the docs for the areas it touches, in the same change:
  - A new or changed config key: `docs/configuration.md` (what it does, which backends support it, an example), and the starter YAMLs in `internal/config/`
  - A new or changed command or flag: run `make docs` to regenerate `docs/commands.md`. Never edit that file by hand
  - A change to what a backend can do: `docs/backends.md`
  - A change to install or first-run steps: `README.md`
- `go test ./...` fails when a config key is missing from `docs/configuration.md` or `docs/commands.md` is out of date, but it can't tell whether the prose is still accurate. Reread the sections you touched

# Sandbox
- You might be running inside a sandbox where some commands (e.g. `zellij`, host-only tools) are unavailable or behave differently
- Check with the `IS_SANDBOX` env var: if `IS_SANDBOX=1` you are sandboxed
- `LID_BACKEND` says which sandbox: `sbx` is a Linux microVM, `nono` runs on the user's Mac with the host's own toolchain
- When a command fails because you are sandboxed, ask the user to run it on their host and paste the output back — do not assume the command is broken

# Releasing
- Pushing a `v*` tag runs `.github/workflows/release.yml`: tests, `make assets`, then a GitHub release with the tarballs, the Windows zip and `checksums.txt` that `lid update` downloads
- Only tag when the user asks

# Building
- ALWAYS build and install after making code changes
- On the host, run `make install` — it builds `./lid` stamped with version/commit/date and installs it to `~/Developer/bin/lid`, the lid on the user's PATH
- `~/Developer/bin/lid` is a real file, not a symlink: `lid update` replaces whichever file is running. Never turn it back into a symlink into this repo, or updates would overwrite the repo's build output
- A source build reports a `git describe` version (e.g. `v0.0.1-3-gabc1234-dirty`), so `lid update` asks before replacing it with a release; that is expected
- Do NOT rely on `go build ./...` to test changes — it only compile-checks and discards the binary, so the installed binary stays stale
- NEVER run `make build` or `make install` inside an sbx sandbox (`LID_BACKEND=sbx`): it is Linux, so the binary cannot run on the user's Mac. Both refuse there.
- Under nono (`LID_BACKEND=nono`) you are on the Mac, so `make build` works and writes a usable `./lid`. `make install` still fails there: `~/Developer/bin` is on the host PATH, so nono must never be granted write on it. Ask the user to run `make install` on the host
- `make windows` cross-compiles `dist/lid-windows-amd64.exe` for testing on a Windows PC; it is safe inside the sandbox too
- To build inside an sbx sandbox, run `make mac-arm64` — it cross-compiles to `dist/lid-darwin-arm64`, stamps version/commit/date via ldflags, and is safe from inside the sandbox because it never touches `./lid`. `make mac` builds arm64 and amd64 together.
- Go's internal linker emits an ad-hoc code signature for darwin/arm64 even when cross-compiling from Linux, so `dist/lid-darwin-arm64` executes on Apple Silicon as-is. Leave it in `dist/` and tell the user to run `make install` on the host — the sbx prohibition above still stands.
- Keep the dependency tree cgo-free: a cgo dependency breaks `make mac-arm64` from the sandbox, since there is no macOS toolchain here.
