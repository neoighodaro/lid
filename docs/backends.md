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

To close it on sbx, set [`clone: true`](configuration.md#clone-cloneenabled) and leave `:rw` off your extra workspaces. The agent then works on its own copy, and its work reaches you only as commits, which bring no hooks or config with them. [`lid git pull`](#bringing-the-agents-work-into-your-branch) moves your branch forward to them once you have looked. nono always works in the project itself, so it has no equivalent.

A clone stops the agent writing to your copy, not reading it. Your repository is still mounted read-only in the sandbox at `/run/sandbox/source`, so files git ignores, such as `.env`, are not in the clone but can be read there. [`clone.include`](configuration.md#cloneinclude) copies the ones the project needs into the clone. Keep secrets the agent shouldn't see out of the project folder.

## Credentials the agent can use

A token for GitHub or GitLab that can write lets the agent push, merge and tag in your name. That holds in a clone too, and it goes around any approval step you have put in front of the agent, such as an MCP server that asks you before it pushes.

`lid start`, `lid resume` and `lid shell` add a warning to the same box when they find one:

- a variable in [`env`](configuration.md#env) or [`env_file`](configuration.md#env_file) whose name looks like a Git host's token, such as `GITLAB_TOKEN`, `GH_TOKEN` or `GITHUB_PAT`
- on sbx, a `github` secret that sbx holds for every sandbox or for this one. The token never enters the sandbox, but sbx signs the agent's requests to GitHub with it, which comes to the same thing

The warning is a hint, not a check. lid sees names, not what a token is allowed to do, so it warns about a read-only token too. It says nothing about a token under a name it doesn't recognise, one a script fetches, or one already inside the sandbox. No warning does not mean the agent has no token.

To be safe, give the sandbox a read-only token, or none, and set a write token only for the moment you need it. `sbx secret rm` removes one sbx holds.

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
- `clone: true` keeps the project on the sandbox's own disk. The agent's commits then come back over the `sandbox-<name>` git remote. lid also copies the work into your repository as it goes. See [Keeping a clone's work safe](#keeping-a-clones-work-safe).
- With [`herdr.panes`](configuration.md#herdrpanes), the sandbox reaches lid's pane listener through `host.docker.internal`, using a network rule lid adds for the session and removes afterwards.

### Who the agent's commits are from

A sandbox doesn't see your git config, so git in it would make up an author such as `agent@<name>.docker.internal`. On every `lid start` and `lid shell`, lid reads the `user.name` and `user.email` git uses for the project on your machine and sets them in the sandbox, with or without `clone`. The agent can therefore read them.

- A name or email already set in the sandbox is kept. To change one later, run `git config --global user.email <email>` in `lid shell`.
- When neither your machine nor the sandbox has them, the Claude agent is told to ask you before its first commit.
- Commits made before the identity was set keep their old author.
- Signing keys are not shared, so the agent's commits are unsigned.

### Cleaning up

Building a sandbox leaves things behind on your machine. `lid prune` removes the ones lid no longer needs, for every project at once. It lists them and asks first.

| | `lid prune` | `lid prune --full` |
|---|---|---|
| Image tarballs in the temp folder | yes | yes |
| Docker's copy of each image lid built, if no container uses it | yes | yes |
| Untagged Docker images with lid's label, if no container uses them | yes | yes |
| sbx's copy of an image, and the [MCP servers](configuration.md#mcp_serversname-mcp_serverscommand-mcp_serversargs) lid registered, when their sandbox is gone | yes | yes |
| Stopped sandboxes lid made, with their images and MCP servers | no | yes |

- Running sandboxes are never removed.
- `--full` destroys what is in the sandboxes it removes: agent sessions, memory that was not retained and clone work that was not synced. Start the sandbox and run `lid git sync` first if you need any of it.
- `--full` leaves a stopped sandbox alone when no image shows that lid made it, as with a custom `template`. It names the sandbox, so you can remove it with `sbx rm`. If Docker or sbx cannot list its images, lid says it could not check instead.
- sbx runs from its own copy of the image, so removing Docker's copy does not affect a sandbox. The next rebuild can be slower.
- lid labels the images it builds. Without a labelled Docker image, it goes by the name `<name>-sandbox` and marks the item `(matched by name)`. This covers images from an older lid, and sandboxes whose Docker copy is already pruned. Check that those are lid's before you say yes.
- An image you build `FROM` a lid image inherits the label, so it counts as lid's once it has no tag.
- A project whose tarball changed in the last hour is skipped, because `lid start` may still be building it.
- `--dry-run` only lists. `--force` does not ask.

### Keeping a clone's work safe

With [`clone: true`](configuration.md#clone-cloneenabled) the project lives in the sandbox, so removing the sandbox removes the work, whether `lid` removes it or `sbx rm` does. To guard against that, lid copies the work into your repository:

- While a session started by `lid start` or `lid resume` runs, lid copies the work out every 30 seconds, and once more when the session ends. [`clone.sync_interval`](configuration.md#clonesync_interval) changes how often, between `10s` and `30m`.
- `lid git sync` does it on demand.
- `lid start --rebuild`, `lid shell --rebuild` and `lid restart` do it before they replace the sandbox. If it fails, `--rebuild` asks before going ahead, and `lid restart` says so before its own question.

`lid start`, `lid resume` and `lid shell` print a boxed warning every time they enter a clone sandbox, saying that the work lives only there and where lid copies it. When a start has more than one warning, such as a clone with a writable extra workspace, they share one box. A copy that fails before a sandbox is replaced gets a boxed warning too. When lid removes a clone sandbox it leaves out sbx's own paragraph about lost commits, because by then lid has copied the work out or told you it could not.

Each copy fetches the sandbox's branches, plus a snapshot of everything the agent has not committed, into refs of lid's own:

```
refs/lid/<name>/<instance>/heads/<branch>   the sandbox's branches
refs/lid/<name>/<instance>/wip              its uncommitted changes, as a commit on top of its HEAD
refs/lid/<name>/<instance>/memory           the memory the agent retained, if any
```

`<instance>` is the time the sandbox was first synced, so a sandbox created later under the same name never overwrites the refs of the one before it. Nothing is checked out and none of your branches move, and a fetch brings no hooks or config with it. To get work back:

```sh
git for-each-ref refs/lid/                                  # what was kept
git log refs/lid/api/20261229-101500/heads/main             # the agent's commits
git switch -c rescued refs/lid/api/20261229-101500/wip      # its last state, uncommitted changes included
```

### Bringing the agent's work into your branch

The copies above are a safety net, and they leave your branches alone. To take the agent's commits, run `lid git pull` on the branch that should receive them, or `lid git pull <branch>` for one you don't have checked out:

- It copies the work out first, then lists the commits your branch does not have.
- It names any changed file your machine runs or obeys without being asked, such as a `Makefile`, `package.json`, `.envrc`, editor and CI configuration, or lid's own config. Read those before running anything.
- It asks, then fast-forwards. It never merges: when your branch has commits of its own, it stops and leaves the merge to you. `--yes` skips the question.
- `--uncommitted` also makes your working tree match what the agent has not committed, as unstaged changes. It refuses when your working tree has changes of its own, or when one of your untracked files would be overwritten.
- When the sandbox is gone, it uses the last copy lid kept.
- Without a branch name, it also lists the agent's other branches that hold commits you don't have, each with the command that brings it over.
- With a branch name, it shows the same review, then fast-forwards that branch, or creates it when you don't have it. Your working tree and the branch you are on stay as they are. A branch checked out in another worktree is refused.

lid never does this on its own. The agent's code reaches your folder only when you bring it, so that you can look first. When a session ends, lid says how many commits and uncommitted files are waiting, and on which other branches.

With the Claude agent, lid also tells the agent that it works in a clone: that you can't see its files, that it should commit and give you the `lid git pull` command for that branch, that it should say when work is still only in the sandbox, that it should check your repository before calling a branch merged, and that your repository is readable at `/run/sandbox/source` for your newer commits and for ignored files such as `.env`.

Your own commits don't reach the clone by themselves either. When the branch you are on has commits the clone's branch of the same name lacks, `lid start`, `lid resume` and `lid shell` say how many. `lid start` and `lid resume` also tell the Claude agent, which is asked to bring that branch up to date before it starts work, and to check with you first when it has uncommitted changes or is on another branch. If both sides have new commits, `lid git pull` refuses until the agent has merged yours, and the agent is told to ask you before it does. From `lid shell`, or with another agent, tell it yourself to update that branch from `/run/sandbox/source`.

What this can't save:

- Work since the last copy, when a sandbox is removed in the middle of a session.
- Files git ignores, such as `.env` and `node_modules`.
- Work in a sandbox nobody ran `lid` against, for example one attached to with `sbx run`. Run `lid git sync` before removing it.
- Worktrees the agent added in the sandbox: their commits are kept, but only the main worktree's uncommitted changes are.

A copy can't hang lid. Each one gives up after two minutes, whether the sandbox stopped answering or the fetch stalled, and lid says so and carries on. The next copy starts from scratch.

Copies don't pile up either:

- Uncommitted work lives in a single `wip` ref that each copy moves. Earlier snapshots become unreachable, and git's own housekeeping collects them, in the sandbox and in your repository.
- Each sandbox gets one set of refs. When a session ends, and on `lid git sync`, lid deletes the refs of earlier sandboxes whose work your own branches already hold. A sandbox's remote-tracking branches don't count, because `sbx rm` deletes them.
- A copy that holds anything your branches don't, such as an unmerged commit or uncommitted changes, stays until you delete it with `git update-ref -d <ref>`.

Git checks every object it fetches from the sandbox, and a copy never brings the sandbox's tags or submodules with it.

`refs/lid/` is for your machine only. An ordinary `git push` leaves it behind, but `git push --mirror` publishes every ref, and that would include the agent's uncommitted work and its retained memory. Delete the copies first, or push the branches you mean to.

### Keeping memory across rebuilds

With the Claude agent, every image lid builds includes a `lid` plugin with two skills and a `lid-memory` helper:

- `/lid:memory-retain` has the agent read its memory and stop if anything looks sensitive. It then copies the memory into `.config/lid/memory/` in the project. The helper refuses anything that looks like a key or token, and adds `.config/lid/memory/` to `.gitignore` when it isn't ignored yet. Retaining copies, so the memory stays in the sandbox too.
- `/lid:memory-restore` moves retained memory back into the new sandbox's memory folder and removes `.config/lid/memory/`. When a file exists in both places with different contents, nothing is moved until the agent has merged them.
- When a session starts and `.config/lid/memory/` holds memory, a hook tells the agent to ask you straight away whether to restore it.
- Before `lid start --rebuild` or `lid shell --rebuild` replaces a sandbox, lid checks for memory that no retained copy matches. If it finds any, lid asks before going ahead. `lid restart` puts the same warning in its own question, and `lid restart --force` prints the warning and then goes ahead.

A sandbox created with `clone: true` keeps the project on its own disk, so `.config/lid/memory/` there would go with the sandbox. lid carries it out instead:

- Retaining works the same way inside the clone. Each time lid [copies the clone's work out](#keeping-a-clones-work-safe), it also copies the retained memory to `refs/lid/<name>/<instance>/memory` in your repository. That is git data, so nothing appears in your working folder.
- When lid creates the next clone sandbox, it puts the newest retained memory into that clone's `.config/lid/memory/`, and the agent asks whether to restore it as usual.
- Once a sandbox has restored its memory, later sandboxes are not offered it again until the agent retains again. lid keeps the memory ref until a later sandbox has taken it over.
- Only retained memory travels. Memory the agent never retained is still lost with the sandbox, and lid still warns before a rebuild.

A clone sandbox built by a lid older than this has a helper that refuses to retain. Before rebuilding it, have the agent copy its memory folder into `.config/lid/memory/` by hand, then run `lid git sync`.

A custom `template` gets neither the plugin nor the helper.

### On Windows

sbx is the only backend on Windows. lid runs from a normal Windows terminal and passes the project to sbx by its Windows path.

- Inside the sandbox the project is at its drive letter followed by the rest of the path, with forward slashes: `C:\Users\you\app` is `/c/Users/you/app`. Shells, `on_start` scripts and `LID_PROJECT_DIR` use that path. Set [`workspace`](configuration.md#workspace) for a shorter one that is the same for everyone on the team.
- The project has to be on a local drive. lid refuses a network path such as `\\server\share\app`.
- The files in the sandbox are the ones in your Windows checkout, so their line endings are whatever git wrote there. If shell scripts fail in the sandbox with `\r` errors, check out the repository with `git config core.autocrlf input` (or `false`).
- If `yarn install` fails in the sandbox with `EPERM` and `symlink`, Windows is refusing the links it creates in `node_modules/.bin`. Turn on Developer Mode in Windows Settings, restart sbx, run `lid start --rebuild`, delete `node_modules` and install again.
- Panes and the `lid handoff` broker are not available. `lid doctor` shows them as "not on Windows".

## nono

Install nono from <https://nono.sh>. nono does not run on Windows, and lid refuses the backend there.

- When a session ends, nono prints what it refused. Add those entries to `paths` or `allow_commands`.
- Scripts run on your host, from the project directory.
- lid merges the `claude.settings` block into `.claude/settings.local.json` only when that file already exists.
- `lid start --print` shows the nono profile lid generates.
- Every profile lid generates denies lid's own cache directory, so the agent can't touch lid's session files.
- With [`herdr.panes`](configuration.md#herdrpanes) on, the agent runs under a private per-session copy of the profile, with `--open-port` for the listener's port only.
- With [`handoff`](configuration.md#handoffenabled) on and the broker on your Mac, the session gets `--open-port` for the broker's port only.

Run `lid doctor` to check that lid, both backends and the current project are ready.
