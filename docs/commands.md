# Commands

<!-- Generated from the command tree by 'make docs'. Do not edit by hand. -->

Every command reads `lid.yaml` from the current directory, or `.config/lid/lid.yaml` when there is none.

## Global flags

```
  -b, --backend string   backend to run this project on (nono or sbx)
  -C, --config string    path to config file (overrides discovery)
```

## lid build

Build the sandbox image for this project.

```
lid build [flags]
```

```
      --print   print the generated Dockerfile instead of building it
```

## lid config

Show the resolved configuration.

```
lid config
```

## lid doctor

Check that lid, its backends and this project are ready to run.

```
lid doctor
```

## lid git

Move work between a clone sandbox and this repository.

With 'clone: true' the agent works on its own git clone inside the sandbox, so
its work reaches this repository only when it is brought over. 'sync' keeps a
safety copy of everything, and 'pull' moves your branch forward to the agent's
commits once you have looked at them.

```
lid git
```

## lid git pull

Bring the commits the agent made in a clone sandbox into your branch.

This copies the sandbox's work out first, as 'lid git sync' does, then lists the
commits the branch you are on does not have, names any changed file that runs
on its own or configures a tool, and asks before fast-forwarding. It never
merges: a branch with commits of its own is left for you.

Without a branch it works on the one you are on, and lists the agent's other
branches that hold commits you do not have. Name one to bring it over: it is
created here if you do not have it, and your working tree stays as it is.

--uncommitted also brings what the agent has not committed, as unstaged
changes. When the sandbox is gone, the last copy lid kept is used.

```
lid git pull [branch] [flags]
```

```
      --uncommitted   also bring what the agent has not committed, as unstaged changes
  -y, --yes           do not ask before moving the branch
```

## lid git sync

Copy the work in a clone sandbox into this repository.

With 'clone: true' the project lives in the sandbox, and removing the sandbox
removes the work. This fetches the sandbox's branches, and a snapshot of what
the agent has not committed, into refs under refs/lid/ in this repository.
Nothing is checked out and none of your branches move.

'lid start' does the same in the background while a session runs.

```
lid git sync
```

## lid handoff

Run the broker that lets agents in different sandboxes ask each other questions.

```
lid handoff [flags]
```

```
  -D, --detach          run the broker in the background
      --force           with --install-skill, replace a handoff skill lid did not write
      --install-skill   teach this project's agent to use handoff
  -K, --kill            stop a broker running in the background
  -P, --port int        port to listen on (default from handoff.url, else 8787)
```

## lid init

Create a starter lid config for a backend, defaulting to sbx.

```
lid init [backend] [flags]
```

```
      --name string        sandbox name (defaults to the directory name)
      --runtimes strings   runtimes to pin, like node@24,go@1.27 (sbx only)
```

## lid network

Change what this project's sandbox can reach on the network.

These rules apply to the sandbox that is already up, so a blocked request can be
unblocked without restarting the agent. They last only as long as the sandbox
unless --persist writes them back to the config.

```
lid network
```

## lid network allow

Let the sandbox reach one or more hosts.

```
lid network allow <host>... [flags]
```

```
      --mins int   take the rule away again after N minutes (1-30); waits here showing a countdown, and cannot be combined with --persist
      --persist    also add the hosts to 'network:' in the config, so later sandboxes get them too
```

## lid network deny

Stop the sandbox reaching one or more hosts.

A deny lasts as long as the sandbox does. The config lists what is allowed and has
nowhere to record a denial, so there is no --persist here.

```
lid network deny <host>...
```

## lid network remove

Take back rules already made for one or more hosts.

```
lid network remove <host>... [flags]
```

```
      --persist   also drop the hosts from 'network:' in the config
```

## lid prune

Remove what sbx sandboxes left behind on this machine, for every project.

This takes image tarballs, Docker's copies of the images lid built, and the
sbx images and MCP servers of sandboxes that are gone. It lists them and asks
first.

--full also removes the stopped sandboxes lid made. Their agent sessions,
unretained memory and unsynced clone work go with them.

```
lid prune [flags]
```

```
      --dry-run   list what would be removed, and remove nothing
  -f, --force     remove without asking first
      --full      also remove the stopped sandboxes lid made, and what is in them
```

## lid restart

Replace this project's sandbox, then start the agent in the new one.

The old sandbox is destroyed, so whatever is in it that is not part of your
project goes with it. This asks first unless --force says not to.

'lid restart <backend>' switches: it stops the session on the other backend
first, then starts on this one and remembers it until 'lid stop'.

```
lid restart [backend] [flags]
```

```
  -f, --force   replace the sandbox without asking first
```

## lid resume

Start the sandboxed agent, resuming its last session in this project.

The same as 'lid start --resume'. --pick lets you choose which session.
On sbx the sessions live in the sandbox, so none survive 'lid restart'.

```
lid resume [backend] [flags]
```

```
      --pick   choose an earlier session to resume
```

## lid shell

Open a shell in this project's sandbox, or run one command in it.

The sandbox is created first if it is not there yet, exactly as 'lid start' would.
An interactive shell picks up the aliases and directory from the shell: block;
a one-off command gets the directory, but bash expands no aliases for it.

```
lid shell [-- command ...] [flags]
```

Aliases: `ssh`

```
      --rebuild   replace the sandbox before opening the shell, ending any sessions running in it
```

## lid start

Start the sandboxed agent for this project.

Name a backend, as in 'lid start nono', to run on it instead of the one in the
config; lid remembers it for this project until 'lid stop'.

--resume picks up the agent's last session in this project, and --pick lets
you choose which one. 'lid resume' is the same as 'lid start --resume'.

```
lid start [backend] [flags]
```

```
      --pick      choose an earlier session to resume
      --print     print the generated sandbox profile instead of starting the agent
      --rebuild   replace the sandbox before starting, ending any sessions running in it
      --resume    resume the agent's last session in this project
```

## lid status

Show whether this project's sandbox exists and is running.

```
lid status
```

## lid stop

Stop this project's sandbox, leaving it there to start again.

```
lid stop
```

## lid update

Replace this lid binary with the latest release.

```
lid update
```

## lid version

Print the version number.

```
lid version
```

