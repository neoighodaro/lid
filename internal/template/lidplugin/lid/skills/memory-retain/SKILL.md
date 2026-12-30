---
name: memory-retain
description: Use when the user asks to retain, save, keep or back up your memory before the sandbox is rebuilt or replaced, or says "memory-retain"
---

# Retain memory

This sandbox's home does not survive a rebuild, and your memory lives there.
`lid-memory retain` copies it into `.config/lid/memory/` in the project, which
is gitignored and outlives the sandbox. The script does the file work. Your job
is to make sure nothing sensitive goes with it.

Your memory directory is the one your instructions name (the persistent memory
section). Pass it to every command below as `--memory-dir <dir>`, so the script
never has to guess.

1. Run `lid-memory --memory-dir <dir> status`.
2. Read every memory file. Stop and tell the user if any of them holds a
   password, token, key or other credential, personal details about anyone, or
   anything the user called private. Retained memory sits in the project folder
   as plain text. Offer to remove or reword what you found, and change memory
   only with their OK.
3. Run `lid-memory --memory-dir <dir> retain`. If it refuses:
   - **Secrets** (exit 4): it names the file and line. Fix the memory and run it
     again. Never work around the scan.
   - **Never restored** (exit 3): the project already holds retained memory that
     is not in your memory now. Either it was never restored, or the user
     deleted those memories since. Ask the user: restore first with the
     `lid:memory-restore` skill and then retain again, or discard it with
     `retain --replace`.
4. Tell the user how many files were retained and where. The next sandbox asks
   to restore them when it starts. If it does not, they can run
   `/lid:memory-restore`.
5. If the script says this sandbox uses clone mode, pass that on: the retained
   copy is safe once lid has synced the clone, which it does on its own while a
   session is open and when one ends. `lid git sync` on the host does it now.

Retaining copies: your memory stays where it is. Run it again whenever memory
changes before a rebuild.
