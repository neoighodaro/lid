---
name: memory-restore
description: Use when retained memory from an earlier sandbox is waiting in .config/lid/memory/ and the user wants it back, or says "memory-restore"
---

# Restore memory

`lid-memory restore` moves memory retained by an earlier sandbox from
`.config/lid/memory/` in the project back into your memory directory, then
removes the retained copy.

Your memory directory is the one your instructions name (the persistent memory
section). Pass it to every command below as `--memory-dir <dir>`, so the script
never has to guess.

1. Run `lid-memory --memory-dir <dir> status`.
2. Run `lid-memory --memory-dir <dir> restore`.
3. If it refuses because a file is in both places and differs, nothing has been
   moved. For each file it lists, merge the retained version into the memory
   one: keep every fact from both, and keep one line per memory in `MEMORY.md`
   with no duplicates. Then delete that retained file and run `restore` again.
4. Read `MEMORY.md` and tell the user in a sentence or two what came back.
