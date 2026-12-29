# Backends

lid runs the agent on one of two backends. Both keep it away from what it shouldn't touch, but they do it differently.

| | sbx | nono |
|---|---|---|
| What it is | A [Docker Sandboxes](https://docs.docker.com/ai/sandboxes/) microVM, built from an image lid generates | A host process caged by [nono](https://nono.sh) |
| Filesystem | The project, plus any `extra_workspaces` | The project, plus whatever `paths` grants |
| Tools | Installed in the image from `packages` and `runtimes` | Your host's own toolchain |
| Network | Allowlist: `network`, plus the agent's API | `network_profile`, plus `network` |
| CPUs and memory | `resources`, or sbx's defaults | The host's |
| Agent sessions | Live in the sandbox, so they are lost on `lid restart` | Live in your home |
| Config changes | Make the sandbox stale until `lid start --rebuild` | Apply on the next start |

## Choosing a backend

Use **sbx**, the default, when you want the agent fully isolated. It gets its own machine, its own installed tools and nothing from your home that you didn't put there. It costs an image build and some disk.

Use **nono** when you want the agent to use the tools already on your machine with no image to build, and you're fine with it running as you within the limits you set.

`lid init nono` writes a nono starter config. Every starter has a `backends:` section for both backends, so to try a project on the other backend without editing the config, run `lid start nono` or `lid start sbx`. lid remembers that choice for the project until `lid stop`. Keys that only one backend uses go under [`backends:`](configuration.md#backends).

## The project folder is shared

Unless you set it up otherwise, the agent can write to the project folder on your machine, and that includes `.git/`. Anything it leaves there runs as you, outside the sandbox, the next time you use Git in the folder, open it in an editor or run its scripts. A `.git/config` entry or a hook is enough, and a shell prompt that shows the branch runs Git for you. The sandbox itself is not broken by this, but your machine ends up running what the agent wrote.

The same goes for every other host folder the agent can write to: an [`extra_workspaces`](configuration.md#extra_workspaces) entry ending in `:rw` on sbx, and each [`paths.allow`](configuration.md#pathsallow) grant on nono.

`lid start`, `lid resume` and `lid shell` print a boxed warning that lists those folders, every time there are any. The first time, in a terminal, lid also asks whether to continue. It remembers a yes for that project and that list of folders, so it asks again only when the list changes. The answer is kept in lid's cache directory on your machine, where the agent can't write it. Without a terminal, lid warns and carries on.

To close it on sbx, set [`clone: true`](configuration.md#clone) and leave `:rw` off your extra workspaces. The agent then works on its own copy, and its work reaches you only as commits you fetch, which bring no hooks or config with them. nono always works in the project itself, so it has no equivalent.

## Inside the sandbox

Both backends set these variables for the agent, so scripts and tools can tell they are sandboxed:

| Variable | Value |
|---|---|
| `IS_SANDBOX` | `1` |
| `LID_BACKEND` | `sbx` or `nono` |

With [`handoff`](configuration.md#handoffenabled) on, the agent also gets `LID_SANDBOX` and `LID_HANDOFF_URL`. On sbx it also gets `LID_PROJECT_DIR`, the project's path, which `lid-memory` uses to find `.config/lid/memory/`. These win over the same names in `env` or `env_file`.

## sbx

Install Docker Sandboxes from <https://docs.docker.com/ai/sandboxes/>.

- `lid build` builds the image, and `lid start` builds it too when needed.
- The image builds on [`base_image`](configuration.md#base_image), `sbx/claude:latest` by default, and pulls the newest base on every build. A sandbox keeps the base it was built with until `lid start --rebuild`.
- `lid start --rebuild` replaces the sandbox. `lid restart` does the same after asking first. Both destroy anything in the sandbox that isn't part of your project.
- The agent's memory lives in the sandbox, so a rebuild loses it unless it is retained. See [Keeping memory across rebuilds](#keeping-memory-across-rebuilds).
- `lid network allow <host>` opens a host on the running sandbox, and `--persist` saves it to the config.
- After your Mac wakes, sbx can deny every mount with `mount policy denied` until it refreshes its policy. When lid sees this on an existing sandbox, it runs `sbx policy refresh` and tries once more. If the mounts are still denied, check `sbx login`.
- `clone: true` keeps the project on the sandbox's own disk. The agent's commits then come back over the `sandbox-<name>` git remote.
- With [`herdr.panes`](configuration.md#herdrpanes), the sandbox reaches lid's pane listener through `host.docker.internal`, using a network rule lid adds for the session and removes afterwards.

### Keeping memory across rebuilds

With the Claude agent, every image lid builds includes a `lid` plugin with two skills and a `lid-memory` helper:

- `/lid:memory-retain` has the agent read its memory and stop if anything looks sensitive. It then copies the memory into `.config/lid/memory/` in the project. The helper refuses anything that looks like a key or token, and adds `.config/lid/memory/` to `.gitignore` when it isn't ignored yet. Retaining copies, so the memory stays in the sandbox too.
- `/lid:memory-restore` moves retained memory back into the new sandbox's memory folder and removes `.config/lid/memory/`. When a file exists in both places with different contents, nothing is moved until the agent has merged them.
- When a session starts and `.config/lid/memory/` holds memory, a hook tells the agent to ask you straight away whether to restore it.
- Before `lid start --rebuild` or `lid shell --rebuild` replaces a sandbox, lid checks for memory that no retained copy matches. If it finds any, lid asks before going ahead. `lid restart` puts the same warning in its own question, and `lid restart --force` prints the warning and then goes ahead.

With `clone: true` the project lives in the sandbox too, so memory cannot be retained there. A custom `template` gets neither the plugin nor the helper.

## nono

Install nono from <https://nono.sh>.

- When a session ends, nono prints what it refused. Add those entries to `paths` or `allow_commands`.
- Scripts run on your host, from the project directory.
- lid merges the `claude.settings` block into `.claude/settings.local.json` only when that file already exists.
- `lid start --print` shows the nono profile lid generates.
- Every profile lid generates denies lid's own cache directory, so the agent can't touch lid's session files.
- With [`herdr.panes`](configuration.md#herdrpanes) on, the agent runs under a private per-session copy of the profile, with `--open-port` for the listener's port only.
- With [`handoff`](configuration.md#handoffenabled) on and the broker on your Mac, the session gets `--open-port` for the broker's port only.

Run `lid doctor` to check that lid, both backends and the current project are ready.
