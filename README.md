# lid

Let your agents run wild without running wild.

lid runs a coding agent, such as Claude Code, in a sandbox set up for your project. One `lid.yaml` describes the tools, network access and host directories the agent gets, and `lid start` does the rest.

There are two backends:

- **sbx** (the default) runs the agent in a [Docker Sandboxes](https://docs.docker.com/ai/sandboxes/) microVM, built from an image lid generates.
- **nono** runs the agent as a host process caged by [nono](https://nono.sh).

## Install

```sh
curl -fsSL https://raw.githubusercontent.com/neoighodaro/lid/main/install.sh | sh
```

Or with [Homebrew](https://brew.sh), which also handles upgrades (`brew upgrade lid`):

```sh
brew install neoighodaro/lid/lid
```

The script puts the latest release for your Mac or Linux machine in `~/.local/bin` (set `LID_INSTALL_DIR` to choose another directory) and checks it against the release's checksums. After that, `lid update` keeps it current. You can also download the archive for your platform from the [releases](https://github.com/neoighodaro/lid/releases) and put `lid` on your `PATH` yourself.

If you downloaded the tarball in a browser on a Mac, macOS quarantines it and refuses to open `lid` because it cannot verify the developer. Clear the flag once:

```sh
xattr -d com.apple.quarantine ./lid
```

The install script, Homebrew and `lid update` never set the flag, so they need no such step.

lid drives a backend, which you install once:

- **sbx**: install [Docker Sandboxes](https://docs.docker.com/ai/sandboxes/) (`brew install docker/tap/sbx` on a Mac), then run `sbx login`. If it never asked you for a network policy, run `sbx policy init balanced`: sbx creates no sandbox until one is chosen.
- **nono**: install [nono](https://nono.sh).

`lid doctor` tells you what is still missing.

### Windows

In PowerShell:

```powershell
irm https://raw.githubusercontent.com/neoighodaro/lid/main/install.ps1 | iex
```

The script puts `lid.exe` in `%LOCALAPPDATA%\Programs\lid` (set `LID_INSTALL_DIR` to choose another directory), checks it against the release's checksums and adds that directory to your user `Path`. Open a new terminal afterwards. `lid update` keeps it current.

lid on Windows runs the sbx backend from a normal Windows terminal, with no WSL needed. It needs:

- Windows 11 on an Intel or AMD PC. Docker Sandboxes cannot start a sandbox on Windows on ARM.
- [Docker Sandboxes](https://docs.docker.com/ai/sandboxes/): `winget install -h Docker.sbx`, open a new terminal, then `sbx login` and `sbx policy init balanced`.
- [Docker Desktop](https://docs.docker.com/desktop/), which builds the sandbox image. `lid doctor` says so when it is missing.
- Developer Mode, for projects that install packages with yarn or npm: turn it on in Windows Settings, under developer settings, then restart sbx. See [On Windows](docs/backends.md#on-windows).

Not available on Windows: the nono backend, panes (`herdr.panes` and the zellij integration) and the `lid handoff` broker. A project with `handoff.enabled: true` still starts, and its agent can reach a broker running on another machine through `handoff.url`.

To build from source with Go:

```sh
make install   # builds ./lid and installs it to ~/Developer/bin
```

## Quickstart

```sh
cd my-project
lid init          # writes lid.yaml for sbx; 'lid init nono' for nono
lid doctor        # checks lid, the backends and this project
lid start         # builds the sandbox and starts the agent
```

`lid init` recommends turning on [`clone: true`](docs/configuration.md#clone-cloneenabled) for sbx, which keeps the agent from writing to your copy of the project. Its work then comes back as commits rather than live edits in your editor.

Later:

```sh
lid resume        # pick up the agent's last session
lid shell         # open a shell in the sandbox
lid stop          # stop it, keeping it to start again
lid prune         # remove what old sandboxes and builds left behind
```

A minimal sbx config:

```yaml
name: my-project
runtimes:
  node: "24"
network:
  - "*.npmjs.org"
scripts:
  on_create:
    - npm install
```

## Docs

- [Configuration](docs/configuration.md): every key in `lid.yaml`
- [Backends](docs/backends.md): sbx vs nono, and when to use which
- [Commands](docs/commands.md): every command and flag
