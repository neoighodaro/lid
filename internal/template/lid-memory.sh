#!/usr/bin/env bash
set -euo pipefail

saved_rel=".config/lid/memory"
stamp_name=".lid-retained"

usage() {
  cat <<'EOF'
usage: lid-memory [--memory-dir DIR] <command>

  status    say where memory lives, where it is retained, and what differs
  retain    copy memory into .config/lid/memory/ in the project (gitignored)
            --replace  overwrite a retained copy that was never restored
  restore   move retained memory back into the memory directory
  hook      SessionStart hook: tell the agent when retained memory is waiting
EOF
}

slug() { printf '%s' "$1" | sed 's/[^A-Za-z0-9]/-/g'; }

project_dir() {
  if [ -n "${LID_PROJECT_DIR:-}" ]; then
    printf '%s\n' "$LID_PROJECT_DIR"
  elif [ -n "${CLAUDE_PROJECT_DIR:-}" ]; then
    printf '%s\n' "$CLAUDE_PROJECT_DIR"
  else
    git rev-parse --show-toplevel 2>/dev/null || pwd
  fi
}

memory_dir() {
  if [ -n "$memory_override" ]; then
    printf '%s\n' "${memory_override%/}"
    return
  fi
  local candidates=() c
  [ -n "${CLAUDE_PROJECT_DIR:-}" ] && candidates+=("$CLAUDE_PROJECT_DIR")
  c=$(git rev-parse --show-toplevel 2>/dev/null || true)
  [ -n "$c" ] && candidates+=("$c")
  [ -n "${LID_PROJECT_DIR:-}" ] && candidates+=("$LID_PROJECT_DIR")
  candidates+=("$PWD")
  for c in "${candidates[@]}"; do
    if [ -d "$HOME/.claude/projects/$(slug "$c")/memory" ]; then
      printf '%s\n' "$HOME/.claude/projects/$(slug "$c")/memory"
      return
    fi
  done
  printf '%s\n' "$HOME/.claude/projects/$(slug "${candidates[0]}")/memory"
}

files_in() {
  [ -d "$1" ] || return 0
  (cd "$1" && find . -type f ! -name "$stamp_name" | sed 's|^\./||' | LC_ALL=C sort)
}

count_in() { files_in "$1" | grep -c . || true; }

clone_mode() { [ -d /run/sandbox/source ]; }

scan_secrets() {
  local dir=$1 hits=0 f
  local patterns=(
    'private key|-----BEGIN [A-Z ]*PRIVATE KEY-----'
    'AWS access key|AKIA[0-9A-Z]{16}'
    'GitHub token|gh[pousr]_[A-Za-z0-9]{30,}'
    'GitHub token|github_pat_[A-Za-z0-9_]{20,}'
    'API key|sk-[A-Za-z0-9_-]{20,}'
    'Slack token|xox[abprs]-[A-Za-z0-9-]{10,}'
    'Google API key|AIza[0-9A-Za-z_-]{35}'
    'JWT|eyJ[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,}'
    'credential assignment|(password|passwd|secret|token|api[_-]?key)["'"'"']?[[:space:]]*[:=][[:space:]]*["'"'"']?[A-Za-z0-9_+/=-]{16,}'
  )
  while IFS= read -r f; do
    local entry kind pattern lines line
    for entry in "${patterns[@]}"; do
      kind=${entry%%|*}
      pattern=${entry#*|}
      lines=$(grep -inE -e "$pattern" "$dir/$f" 2>/dev/null | cut -d: -f1 || true)
      for line in $lines; do
        printf '  %s:%s: looks like a %s\n' "$f" "$line" "$kind" >&2
        hits=1
      done
    done
  done < <(files_in "$dir")
  return $hits
}

ensure_ignored() {
  local project=$1 top
  top=$(git -C "$project" rev-parse --show-toplevel 2>/dev/null) || return 0
  if git -C "$project" check-ignore -q "$project/$saved_rel/MEMORY.md"; then
    return 0
  fi
  local ignore="$project/.gitignore"
  if [ -s "$ignore" ]; then
    [ "$(tail -c1 "$ignore")" = "" ] || printf '\n' >> "$ignore"
    printf '\n' >> "$ignore"
  fi
  printf '# lid\n%s/\n' "$saved_rel" >> "$ignore"
  echo "added $saved_rel/ to $ignore"
  if ! git -C "$project" check-ignore -q "$project/$saved_rel/MEMORY.md"; then
    echo "lid-memory: $saved_rel/ is still not ignored by git, even after adding it to $ignore; a rule after it must be undoing it" >&2
    echo "  fix the .gitignore so $saved_rel/ is ignored, then run this again" >&2
    exit 1
  fi
}

cmd_status() {
  local project live saved
  project=$(project_dir)
  live=$(memory_dir)
  saved="$project/$saved_rel"
  echo "memory:   $live ($(count_in "$live") files)"
  echo "retained: $saved ($(count_in "$saved") files)"
  if [ -f "$saved/$stamp_name" ]; then
    sed 's/^/          /' "$saved/$stamp_name"
  fi
  if clone_mode; then
    echo "this sandbox uses clone mode: the project is its own copy, so retained memory would not outlive it"
  fi
  local f unretained=() unrestored=()
  while IFS= read -r f; do
    cmp -s "$live/$f" "$saved/$f" 2>/dev/null || unretained+=("$f")
  done < <(files_in "$live")
  while IFS= read -r f; do
    [ -e "$live/$f" ] || unrestored+=("$f")
  done < <(files_in "$saved")
  if [ ${#unretained[@]} -gt 0 ]; then
    echo "not retained yet:"
    printf '  %s\n' "${unretained[@]}"
  fi
  if [ ${#unrestored[@]} -gt 0 ]; then
    echo "retained but not in memory:"
    printf '  %s\n' "${unrestored[@]}"
  fi
}

cmd_retain() {
  local replace=0
  while [ $# -gt 0 ]; do
    case $1 in
      --replace) replace=1 ;;
      *) echo "lid-memory retain: unknown option $1" >&2; exit 2 ;;
    esac
    shift
  done

  if clone_mode; then
    echo "lid-memory: this sandbox uses clone mode, so the project is its own copy and goes with the sandbox: nothing retained here would survive a rebuild" >&2
    exit 1
  fi

  local project live saved
  project=$(project_dir)
  live=$(memory_dir)
  saved="$project/$saved_rel"

  if [ "$(count_in "$live")" -eq 0 ]; then
    echo "nothing to retain: $live holds no memory"
    return 0
  fi

  if [ $replace -eq 0 ]; then
    local f missing=()
    while IFS= read -r f; do
      [ -e "$live/$f" ] || missing+=("$f")
    done < <(files_in "$saved")
    if [ ${#missing[@]} -gt 0 ]; then
      echo "lid-memory: $saved holds memory that was never restored, and retaining now would overwrite it:" >&2
      printf '  %s\n' "${missing[@]}" >&2
      echo "  run 'lid-memory restore' first, or 'lid-memory retain --replace' to discard it" >&2
      exit 3
    fi
  fi

  if ! scan_secrets "$live"; then
    echo "lid-memory: the memory above looks like it holds secrets, so nothing was retained" >&2
    echo "  remove or reword those lines, then run this again" >&2
    exit 4
  fi

  ensure_ignored "$project"

  mkdir -p "$(dirname "$saved")"
  local tmp="$saved.tmp.$$"
  rm -rf "$tmp"
  mkdir -p "$tmp"
  cp -R "$live/." "$tmp/"
  {
    echo "retained=$(date -u +%Y-%m-%dT%H:%M:%SZ)"
    echo "sandbox=${LID_SANDBOX:-${SANDBOX_NAME:-unknown}}"
    echo "from=$live"
  } > "$tmp/$stamp_name"
  rm -rf "$saved"
  mv "$tmp" "$saved"
  echo "retained $(count_in "$saved") files in $saved"
}

cmd_restore() {
  local project live saved
  project=$(project_dir)
  live=$(memory_dir)
  saved="$project/$saved_rel"

  if [ "$(count_in "$saved")" -eq 0 ]; then
    echo "nothing to restore: $saved holds no memory"
    return 0
  fi

  local f conflicts=()
  while IFS= read -r f; do
    if [ -e "$live/$f" ] && ! cmp -s "$live/$f" "$saved/$f"; then
      conflicts+=("$f")
    fi
  done < <(files_in "$saved")
  if [ ${#conflicts[@]} -gt 0 ]; then
    echo "lid-memory: these files are in both places and differ, so nothing was moved:" >&2
    for f in "${conflicts[@]}"; do
      printf '  memory:   %s\n  retained: %s\n' "$live/$f" "$saved/$f" >&2
    done
    echo "  merge each retained file into the memory one, delete the retained copy, then run this again" >&2
    exit 3
  fi

  local moved=0
  while IFS= read -r f; do
    if [ -e "$live/$f" ]; then
      rm -f "$saved/$f"
    else
      mkdir -p "$(dirname "$live/$f")"
      mv "$saved/$f" "$live/$f"
      moved=$((moved + 1))
    fi
  done < <(files_in "$saved")
  rm -rf "$saved"
  echo "restored $moved files into $live and removed $saved"
}

json_escape() { printf '%s' "$1" | sed 's/\\/\\\\/g; s/"/\\"/g'; }

cmd_hook() {
  local project saved n when=""
  project=$(project_dir)
  saved="$project/$saved_rel"
  n=$(count_in "$saved")
  [ "$n" -gt 0 ] || return 0
  if [ -f "$saved/$stamp_name" ]; then
    when=$(sed -n 's/^retained=//p' "$saved/$stamp_name")
    [ -n "$when" ] && when=", retained $when"
  fi
  local message="Agent memory retained from an earlier sandbox is waiting in $saved ($n files$when). Before starting on anything else, ask the user whether to restore it. If they say yes, use the lid:memory-restore skill. If they say no, carry on and do not ask again this session."
  printf '{"hookSpecificOutput":{"hookEventName":"SessionStart","additionalContext":"%s"}}\n' "$(json_escape "$message")"
}

memory_override=""
while [ $# -gt 0 ]; do
  case $1 in
    --memory-dir) memory_override=${2:?--memory-dir needs a directory}; shift 2 ;;
    --memory-dir=*) memory_override=${1#*=}; shift ;;
    -h|--help) usage; exit 0 ;;
    *) break ;;
  esac
done

command=${1:-}
[ $# -gt 0 ] && shift
case $command in
  status) cmd_status "$@" ;;
  retain) cmd_retain "$@" ;;
  restore) cmd_restore "$@" ;;
  hook) cmd_hook "$@" 2>/dev/null || true ;;
  *) usage >&2; exit 2 ;;
esac
