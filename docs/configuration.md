# Configuration

lid reads `lid.yaml` from the project directory, or `.config/lid/lid.yaml` when there is no `lid.yaml`. `--config` points it at another file. `lid init` writes a commented starter for either backend, with the keys both backends share at the top and a [`backends`](#backends) section for each backend, listing the one you chose first. `lid init <backend>` in a project that already has a config for another backend fails instead of overwriting it. `lid config` prints the config as lid resolved it.

Unknown keys are errors, so a typo fails loudly instead of being ignored.

Each key below says which backend it applies to. Setting a key on a backend that cannot use it is an error, unless the entry says the key is ignored there.

## On Windows

The same `lid.yaml` works on Windows, macOS and Linux, so a team can share one file. On Windows only the sbx backend runs: the `backends.nono` section is still checked for mistakes but never used.

Paths inside the sandbox, such as [`workspace`](#workspace) and the sandbox side of [`extra_workspaces`](#extra_workspaces), are Linux paths that start with `/` on every host. Host paths take the Windows form. A config or `.env` file saved with Windows line endings loads the same as one without.

[`herdr.panes`](#herdrpanes) is ignored with a note, and [`handoff`](#handoffenabled) keeps its sandbox side while the `lid handoff` broker itself does not run on Windows. `clone`, `mcp` and plugin marketplaces given as local directories have not been tested on Windows yet.

## Changing the config of a running sandbox

On sbx, lid records a fingerprint of the config inside the sandbox. When the file changes, `lid start` reports the sandbox as stale, and `lid start --rebuild` replaces it. These keys are applied on every start and never make the sandbox stale: `memory`, `zellij.display_name`, `herdr.display_name`, `shell`, `claude.settings` and `claude.theme`.

nono builds nothing ahead of time, so every change applies on the next `lid start`.

## Project

### `name`

**Required.** The sandbox name: lowercase letters, digits and dashes, starting and ending with a letter or digit, at most 63 characters. `lid init` uses the directory name.

```yaml
name: my-project
```

### `agent`

The coding agent to run. Defaults to `claude-code`, the one lid is tested with. Also accepted: `codex`, `copilot`, `cursor`, `docker-agent`, `droid`, `gemini`, `kiro`, `opencode`, `shell`.

### `backend`

`sbx` (the default) or `nono`. See [backends](backends.md). `lid start <backend>` or `--backend` overrides it for one project until `lid stop`.

### `zellij.display_name`, `herdr.display_name`

The name lid gives the terminal tab it starts in, set for each terminal separately. A terminal with no `display_name` keeps its tab name.

```yaml
zellij:
  display_name: my-project
herdr:
  display_name: my-project
```

### `display_name`

Deprecated. Use `zellij.display_name` and `herdr.display_name`. It still names the tab in any terminal that has no `display_name` of its own.

## Image (sbx only)

### `base_image`

The image the generated Dockerfile builds on. Defaults to `sbx/claude:latest`, the Debian image (Docker Hardened Images) that `sbx run claude` uses. It ships `sbx-claude-hook`, which the hooks sbx writes into Claude's settings call. The older Ubuntu `docker/sandbox-templates:claude-code-minimal` doesn't have it, so with that image every prompt reports a failed hook.

A project without `base_image` moves from that Ubuntu image to the Debian one on its next build. To stay on Ubuntu, for example because `packages` lists Ubuntu-only names, pin it:

```yaml
base_image: docker/sandbox-templates:claude-code-minimal
```

A Debian base needs `curl` for the `php` runtime; lid installs it there if it's missing.

### `template`

A ready-made template image. lid skips Dockerfile generation, so `base_image`, `packages`, `runtimes`, `bridges` and `scripts.on_start` cannot be set with it. Install those in your own Dockerfile instead.

```yaml
template: docker.io/my-org/custom-template:v1
```

### `packages`

Debian packages installed with `apt-get`. On the default base image these are Debian trixie package names, so a name that only exists on Ubuntu fails the build.

```yaml
packages:
  - ripgrep
  - jq
```

### `php.extensions`

PHP extensions installed on top of `php-cli`. Needs the `php` runtime. Ignored on nono. On a Debian base image, the default, lid installs PHP from [packages.sury.org](https://packages.sury.org/php/), so each extension is the `php8.5-<name>` package listed there.

```yaml
php:
  extensions:
    - sqlite3
```

## Runtimes

### `runtimes`

Both backends. A map of runtime to version. On sbx, lid installs that version in the image. On nono, lid installs nothing: declaring a runtime grants the host's toolchain and lets its package manager write to its cache. For `go` that is both the module cache and the build cache.

Known runtimes: `bun`, `go`, `node`, `php`, `pnpm`, `python`, `rust`. `pnpm` needs `node`. `lid init` declares `node` and `python`, unless `lid init sbx --runtimes` pins others. A major version alone, like `node: "24"` or `python: "3"`, installs the newest release of it when the image is built.

```yaml
runtimes:
  node: "24"
  pnpm: "11"
  go: "1.27"
```

Quote versions. An unquoted `3.10` is kept as written, but quotes make the intent clear.

## Workspace

### `workspace`

sbx only, and ignored on nono. A second path for the project inside the sandbox, which must be absolute. It's a symlink to the mirrored host path, where shells and `on_start` scripts begin.

```yaml
workspace: /workspace
```

### `clone`, `clone.enabled`

sbx only, off by default, and the recommended setup: `lid init` suggests it every time it writes a config. Work on a git clone on the sandbox's own disk instead of the host's shared copy.

What it buys: the agent cannot write to your copy of the project, so nothing it leaves behind runs on your machine, and `lid start` stops warning that [the project folder is shared](backends.md#the-project-folder-is-shared). It also helps when a dev server churns files, because the shared mount can go stale under load.

What it costs: the agent's edits don't appear live in your editor. Its work comes back as commits, and `lid git pull` moves your branch forward to them once you have looked. Files git ignores, like `.env`, are not in the clone unless [`clone.include`](#cloneinclude) lists them. The clone goes with the sandbox, so [retained memory](backends.md#keeping-memory-across-rebuilds) leaves through lid's refs and is handed to the next clone, never through your folder.

Removing the sandbox removes a clone, so lid copies its work into refs in your repository while a session runs. See [keeping a clone's work safe](backends.md#keeping-a-clones-work-safe).

A clone keeps the agent from writing to your copy, not from reading it: your repository stays readable in the sandbox at `/run/sandbox/source`, ignored files such as `.env` included.

Write it as `clone: true`, or as a block when there is more to say:

```yaml
clone:
  enabled: true
  sync_interval: 2m
  include:
    - .env
```

### `clone.sync_interval`

sbx only, with [`clone`](#clone-cloneenabled). How often lid copies the clone's work into your repository while a session runs. It defaults to `30s`, and takes any length of time from `10s` to `30m`. A shorter interval loses less when a sandbox is removed mid-session, and a longer one snapshots a large project less often. See [keeping a clone's work safe](backends.md#keeping-a-clones-work-safe).

```yaml
clone:
  enabled: true
  sync_interval: 2m
```

### `clone.include`

sbx only, with [`clone`](#clone-cloneenabled). Files and folders to copy into the clone when the sandbox is created, for what git ignores and the project still needs, such as `.env`. Write each one relative to the project. Nothing outside the project or inside `.git` is accepted, and the copy is made inside the sandbox from its read-only view of your repository, so it cannot reach anything else on your machine.

They are copied once, before [`scripts.on_create`](#scriptson_create) runs, so an install step can read them. A file that isn't in the project is skipped with a note. Later changes on your machine reach the sandbox only on `lid start --rebuild`, and the agent's changes to its copies stay in the sandbox: `lid git pull` brings back commits and tracked files, not ignored ones.

The agent could already read these files at `/run/sandbox/source`, so listing one here gives it nothing new. It only puts the file where the project's tools look for it.

```yaml
clone:
  enabled: true
  include:
    - .env
    - storage/oauth-private.key
```

### `extra_workspaces`

sbx only. Host directories mounted beside the project. Write each one as `HOST` or `HOST:SANDBOX_PATH`. Mounts are read-only; add `:rw` to the end of an entry to let the sandbox write to it. A trailing `:ro` is also accepted. Host paths start with `/` or `~`, and sandbox paths are absolute. Without a `SANDBOX_PATH`, the directory keeps its host path inside the sandbox. On nono, grant host directories with `paths` instead.

On Windows a host path starts with a drive letter or `~`, such as `C:\data`, `C:/data:/mnt/data:rw` or `~\notes`. The sandbox path is still a Linux path that starts with `/`. Extra workspaces have not been tested on Windows yet, so give each one a `SANDBOX_PATH` rather than relying on where sbx puts it.

An entry written for another system, such as `/opt/shared` read on Windows or `C:\data` read on a Mac, is skipped with the same warning as a directory that does not exist.

```yaml
extra_workspaces:
  - ~/Developer/shared-lib
  - ~/datasets:/workspace/data:rw
```

A directory that does not exist on this machine is skipped with a warning rather than failing the start, so a shared `lid.yaml` can name a directory only some people have.

A `:rw` mount lets the agent leave files your machine may later run, so lid warns about each one when it starts. See [the project folder is shared](backends.md#the-project-folder-is-shared).

To use your own mounts without changing the shared file, set `extra_workspaces` in [`lid.local.yaml`](#lidlocalyaml). Its list is used in place of this one.

### `resources.cpus`

sbx only. CPUs for the sandbox. Without it, sbx gives the sandbox every host CPU.

### `resources.memory`

sbx only. Memory for the sandbox in binary units, such as `512m` or `8g`, with a minimum of `512m`. Without it, sbx gives the sandbox half the host's memory.

```yaml
resources:
  cpus: 4
  memory: 8g
```

## Host access (nono only)

A nono session is caged around the project directory. Anything outside it has to be granted here. When a session ends, nono prints what it refused, and that output is usually where these entries come from. Paths start with `/` or `~`.

### `paths.read`

Directories the agent may read.

### `paths.read_file`

Single files the agent may read.

### `paths.allow`

Directories the agent may also write to. lid lists them in the [shared folder warning](backends.md#the-project-folder-is-shared) when it starts.

### `paths.deny`

Directories to refuse even when a grant above would include them.

```yaml
paths:
  read:
    - ~/Developer/dotfiles/configs/claude
  read_file:
    - ~/Developer/dotfiles/configs/claude/CLAUDE.md
  allow:
    - ~/.cache/my-tool
  deny:
    - ~/.ssh
```

### `allow_commands`

Commands nono denies by default that this project needs. nono lifts them a group at a time, so allowing one command unblocks the rest of its group. `lid start` prints what each entry widens.

```yaml
allow_commands:
  - npm
```

## Network

### `network`

Both backends. Hosts the sandbox may reach. Wildcards such as `*.npmjs.org` are allowed.

On sbx, this list is the whole allowlist, plus the agent's own API and anything `handoff` and `bridges` need. On nono, it adds to `network_profile`.

`lid network allow` changes a running sandbox without restarting it, and `--persist` writes the host back here.

```yaml
network:
  - "*.npmjs.org"
  - api.github.com
```

### `network_profile`

nono only. The base network policy: `minimal` (LLM endpoints only), `developer` (adds package registries, GitHub, GitLab, sigstore and documentation), `enterprise` (adds cloud provider APIs), or an agent's own profile (`claude-code`, `codex`, `opencode`). Without it, nono uses the profile for the configured agent.

### `audit`

nono only. Keep nono's audit trail. lid turns it off by default because its network log holds 4,096 requests, and once a long session fills it, nono warns on every request after that.

### `ports`

Both backends. Ports published from the sandbox: `PORT`, `HOST:PORT`, or either form followed by `/PROTOCOL` (`tcp`, `tcp4`, `tcp6`, `udp`, `udp4`, `udp6`). nono cannot remap ports, so a `HOST:PORT` entry listens on `PORT`.

```yaml
ports:
  - 3000
  - "8080:80"
  - "5432:5432/tcp"
```

### `bridges.name`, `bridges.port`, `bridges.host_port`, `bridges.env`

sbx only, and ignored on nono. A bridge makes a service on your host reachable inside the sandbox as `name:port`, so the project's `.env` needs no sandbox-specific edits. lid opens `host_port` in the network policy and installs `socat`. `env` names a variable to point at the bridge for runtimes that mount `/etc/hosts` read-only.

```yaml
bridges:
  - name: postgres
    port: 5432
    host_port: 5432
    env: DB_HOST
```

## Environment

### `env`

Both backends. Inline environment variables. These override `env_file`. lid also sets a few variables of its own, such as `IS_SANDBOX`, which override both: see [Inside the sandbox](backends.md#inside-the-sandbox).

```yaml
env:
  NODE_ENV: development
```

### `env_file`

Both backends. Environment files loaded in order, with later files winning.

```yaml
env_file:
  - .env
  - .env.sandbox
```

## Lifecycle

### `scripts.on_create`

Commands run once after the sandbox is created. On nono, they run on your host from the project directory the first time lid starts the project.

### `scripts.on_start`

Commands run on every start, including a resume after a stop. They must be idempotent. On sbx, they can't be combined with `template`.

```yaml
scripts:
  on_create:
    - pnpm install
  on_start:
    - ./scripts/warm-cache.sh
```

## Shell

### `shell.directory`

The working directory for `lid shell`.

### `shell.aliases`

Aliases for the interactive `lid shell`, added alongside the ones already defined. A one-off `lid shell -- <command>` gets the directory but not the aliases. On nono, setting either key switches the shell to bash so lid can hand it an init file.

```yaml
shell:
  directory: /home/agent/project
  aliases:
    g: git
```

## Agent

### `memory`

sbx only, and ignored on nono. Instructions injected into the agent's memory file.

```yaml
memory: |
  Run the tests with 'make test'.
```

### `claude.theme`

One of Claude Code's themes (`dark`, `light`, `dark-ansi`, `light-ansi`, `dark-daltonized`, `light-daltonized`), or a path to a theme file to install. On nono, a theme name is applied the same way as `claude.settings`, but a theme file is ignored because the session reads themes from your own `~/.claude`.

### `claude.settings`

Merged into Claude Code's `settings.json` on sbx. On nono, lid merges them into the project's `.claude/settings.local.json` when that file exists, and its values win. lid never creates that file and never touches the settings in your home.

```yaml
claude:
  settings:
    model: opus
    effortLevel: medium
    alwaysThinkingEnabled: true
    permissions:
      deny:
        - "Read(//**/.env)"
        - "Read(//**/.env.[a-df-z]*)"
```

On sbx, `lid init` turns two settings on, under `backends.sbx`. Delete either to get Claude Code's own behaviour back:

- `disableClaudeAiConnectors: true` keeps the connectors on your claude.ai account, such as mail and chat, out of the sandbox. They work through Anthropic's servers, so `network` doesn't limit them.
- `permissions.deny` holds `Read(//**/.env)` and `Read(//**/.env.[a-df-z]*)`, which keep Claude from opening a `.env`, `.env.local` or `.env.production` in any folder and putting your keys in its context. That includes your own copy, which a clone can read at `/run/sandbox/source`.

Write a permission rule's path without quotes of its own: `Read(".env")` matches nothing, so the file stays readable. `Read(./.env)` covers only the folder Claude was started in and the ones below it, while a leading `//` starts at the root of the disk. The `[a-df-z]` skips names starting with `e`, so `.env.example` stays readable: an `allow` rule can't make an exception to a deny rule, and Claude Code doesn't read `[!e]` or `[^e]` as "not e". Other templates, such as `.env.dist` or `.env.sample`, are blocked. A deny rule stops Claude's own Read tool, not a shell command that reads the file.

### `claude.plugins.marketplaces`

sbx only. Plugin marketplaces to add.

### `claude.plugins.install`

sbx only. Plugins to install.

### `claude.plugins.install_optional`

sbx only. Plugins installed when their marketplace is available and skipped otherwise. Use this for plugins from a local marketplace folder that not everyone has.

```yaml
claude:
  plugins:
    marketplaces:
      - anthropics/claude-plugins-official
    install:
      - superpowers@claude-plugins-official
```

### `mcp`

sbx only, and ignored on nono. Host MCP servers the agent may use, named as they were registered with `sbx mcp add`. The list is fixed when the sandbox is created. An empty list gives the agent none.

```yaml
mcp:
  - my-server
```

### `mcp_servers.name`, `mcp_servers.command`, `mcp_servers.args`

sbx only, and ignored on nono. MCP servers lid registers with sbx for this sandbox alone, so you don't have to run `sbx mcp add` yourself, and so a server can be told which sandbox is calling it. Each entry has a `name`, the `command` to run and its `args`. `{sandbox}` in an argument becomes the sandbox's name, `{project}` the project's path, and `{mode}` either `clone` or `shared`, for whether the sandbox works on its own clone or shares your copy of the project. That name comes from lid on your machine, not from the agent, so the server can trust it.

```yaml
mcp_servers:
  - name: gaia
    command: gaia
    args: [mcp, --confirm-on-host, --project-dir, "{project}", --sandbox, "{sandbox}"]
```

When the sandbox is created, lid registers each server as `lid-<sandbox>-<name>` and gives it to the agent beside the servers in [`mcp`](#mcp). A rebuild registers it again, so an edited command takes effect then. Two sandboxes get two registrations, even with the same config. Removing a sandbox leaves its registration behind; remove it with `sbx mcp rm lid-<sandbox>-<name>`.

The command runs on your machine, outside the sandbox, with everything you can reach. The config that names it lives in the project, where an agent sharing the folder could edit it. So lid shows you the commands and asks before it registers them, and asks again whenever they change. The answer is kept in lid's cache directory, where the agent can't write it. Without a terminal, lid refuses commands nobody has approved.

The approval covers the command line, not the files behind it, so lid keeps those files out of the agent's reach:

- The `command` must be on your `PATH` or a full path. lid registers the full path it finds, and refuses one inside the project or any other folder the agent can write to, including a link there that points elsewhere.
- An argument can't name a file in a folder the agent can write to, bare or as `--flag=value`. In a clone the project is not such a folder.
- In a clone the server starts in the project folder. When the project is shared, it starts in a folder of lid's own, so a program that loads modules or config from where it starts can't pick up what the agent left. `{project}` in an argument becomes the project's path, for a server that needs to know it.

A `name` is lowercase letters and digits. A name starting with `lid-` can't be listed under [`mcp`](#mcp), so one sandbox can't borrow the server registered for another.

sbx takes the arguments as a comma-separated list, so an argument can't be empty or contain a comma.

### `supports_remote_control`

sbx only, and ignored on nono. Says the project uses Claude Code's `/remote-control`. On every `lid start`, lid runs `sbx settings get claude.remoteControl` and warns when it is off. sbx supplies Remote Control credentials to sandboxes only while that setting is on, and without them `/remote-control` fails with `Remote Control server rejected the request (HTTP 403)`. The setting covers every sandbox on your host, so lid reports it and leaves turning it on to you:

```bash
sbx settings set claude.remoteControl true
```

On nono, the agent runs as your own Claude Code, so Remote Control needs no setup.

```yaml
supports_remote_control: true
```

## Herdr panes

### `herdr.panes`

Both backends. Off by default. Lets the agent open a new Herdr pane beside it that runs a command inside the same sandbox, in the project directory. Ask it to "run the dev server in another pane" and the pane appears. You can type into it, stop it with Ctrl-C and rerun the command. When the command exits, the pane stays open as a sandbox shell.

```yaml
herdr:
  panes: true
```

It only takes effect when lid runs inside Herdr and the agent is `claude-code`. Outside Herdr, lid starts the agent as usual and says nothing about panes. With another agent, it says that only `claude-code` can open them. `lid doctor` shows whether it is on and whether lid is in Herdr.

How it works: for each session, `lid start` listens on a random localhost port behind a random token and tells the agent the address through its system prompt. The agent can only ask for a pane running a command. It can't read the pane's output, type into it or close it. To see the output, the agent writes it to a file with `tee`. lid builds the pane from the config it loaded at start, so editing `lid.yaml` mid-session doesn't change what a pane runs.

- On sbx, lid adds a `localhost:<port>` network rule for the sandbox while the session runs and removes it when the session ends. If lid is killed, the next `lid start` or `lid stop` removes the leftover rule.
- On nono, lid runs the agent and each pane with `--open-port <port>`, which lets them reach the listener's port and no other localhost port. The session uses a private copy of the nono profile that the agent can't edit. lid also refuses to open panes when `sbx`, `nono`, `herdr-app` or `lid` itself lives inside the project. Don't give the agent write access through `paths.allow` to a directory that holds one of them, such as `~/.local/bin`. It could replace the program, and lid would then run that program on your host.
- Panes start with Herdr's environment, not the one `lid start` ran with.
- The token is passed on the agent's command line. On a Mac shared with other users, they can read it with `ps`.

## Handoff

### `handoff.enabled`

Both backends. Lets the agent ask agents in other sandboxes questions and answer theirs. Run the broker on your host with `lid handoff -D`. On sbx, lid writes the skill that teaches the agent how to use it into the sandbox on every start. When sbx shares your host's `~/.claude/skills` with the sandbox read-only, lid writes it to `~/.claude/skills/handoff` on your host instead. On nono, run `lid handoff --install-skill` once. On nono, when the broker is on your Mac, lid runs the session with `--open-port` for the broker's port, which lets the agent reach that port and no other localhost port.

### `handoff.url`

Where the broker listens. Defaults to `http://host.docker.internal:8787` on sbx and `http://localhost:8787` on nono.

```yaml
handoff:
  enabled: true
```

## Per-backend sections

### `backends`

Keys that apply to one backend only, under `backends.sbx` or `backends.nono`. When that backend is active, its section merges onto the shared config: lists add to the shared lists, maps merge, and single values replace. lid validates every section, so a mistake in one shows up before you switch to that backend. `lid init` writes both sections, so switching with `lid start <backend>` works without editing the file.

```yaml
network:
  - api.github.com
backends:
  nono:
    paths:
      read:
        - ~/Developer/shared-lib
  sbx:
    resources:
      memory: 8g
```

When a section sets `template`, keep `runtimes` and `scripts.on_start` out of the shared config.

## Local overrides

### `lid.local.yaml`

A `lid.local.yaml` beside `lid.yaml` holds one person's overrides: your own directories, your own tools, the settings you don't want to impose on the team. `lid init` gitignores it at the project root and in `.config/lid/`.

It takes the same keys as `lid.yaml`, apart from `name`. The name is the sandbox's, and the work lid saves from it is filed under it, so it is set in one place.

- A list or a single value in the local file takes the place of the shared one. That lets you drop an entry as well as add one.
- A map, such as `env` or `clone`, is merged key by key, with your values winning.
- A key you leave out keeps the shared value.
- Keys for one backend go under `backends:` here too. A top-level `clone` in the local file fails the same way it would in `lid.yaml` when the project also has a nono section.
- `backend` picks your default backend. A backend named on the command line still wins.

```yaml
# lid.local.yaml
backends:
  sbx:
    clone:
      enabled: true
      sync_interval: 10s
      include:
        - .env
    extra_workspaces:
      - ~/Developer/shared-lib
```

Changing it takes `lid start --rebuild` whenever the same change in `lid.yaml` would. `lid config` shows the merged result and names the keys the local file set.

The file sits in the project, so an agent that shares the folder can write to it as it can to `lid.yaml`. It gets no extra trust: the questions lid asks before sharing folders or registering [`mcp_servers`](#mcp_serversname-mcp_serverscommand-mcp_serversargs) look at the merged config.
