#!/usr/bin/env python3
"""SessionStart shows the saved orphan queue and last reap, and refreshes status
in the background. Only hw status can claim the daily stamp and launch the
capped reap worker, so a hold covers both sources of automatic cleanup.
"""
import json
import os
import re
import signal
import subprocess
import sys
import tempfile
import time

GUARDS = os.path.dirname(os.path.realpath(__file__))
TREE = os.path.dirname(os.path.dirname(GUARDS))
DEFAULT_TIMEOUT = 600
STATUS_TIMEOUT = 90
ANSI = re.compile(r"\x1b\[[0-9;]*m")


def _hw():
    return os.environ.get("HW_HOUSEKEEPING_HW") or os.path.join(TREE, "bin", "hw")


def _state_dir():
    if os.environ.get("HW_HOUSEKEEPING_STATE"):
        return os.environ["HW_HOUSEKEEPING_STATE"]
    root = os.environ.get("HW_BRAIN_ROOT")
    if not root:
        # The brain's place is guards.json's `brain_root`, as for the roster.
        from specialist_roster import BRAIN_ROOT
        root = os.path.expanduser(BRAIN_ROOT)
    return os.path.join(root, ".hw-housekeeping")


def _is_executor():
    return bool(os.environ.get("HW_TASK") or os.environ.get("HW_RUN"))


def _timeout():
    try:
        return max(1, int(os.environ.get("HW_BG_REAP_TIMEOUT", DEFAULT_TIMEOUT)))
    except ValueError:
        return DEFAULT_TIMEOUT


def refresh_unreported(lane):
    """Worker side: `hw status <lane>`'s orphan queue, saved for the next start.

    In the worker, not the hook: `hw status` measured 8 to 37s on 2026-10-01,
    and the session start must not wait for it."""
    state = _state_dir()
    dest = os.path.join(state, f"unreported-{lane}.json")
    try:
        os.makedirs(state, exist_ok=True)
        with tempfile.TemporaryDirectory(dir=state) as tmp:
            snapshot = os.path.join(tmp, "orphans.json")
            env = dict(os.environ, HW_STATUS_ORPHANS_JSON=snapshot, NO_COLOR="1")
            subprocess.run([_hw(), "status", lane], env=env, stdout=subprocess.DEVNULL,
                           stderr=subprocess.DEVNULL, timeout=STATUS_TIMEOUT, check=False)
            with open(snapshot, encoding="utf-8") as f:
                orphans = json.load(f)
                at = os.fstat(f.fileno()).st_mtime  # the export, not when the whole status finishes
            if not isinstance(orphans, list):
                return
            with open(snapshot, "w", encoding="utf-8") as f:
                json.dump({"at": at, "orphans": orphans}, f)
            os.replace(snapshot, dest)
    except (OSError, ValueError, subprocess.TimeoutExpired):
        pass  # keep the last successful snapshot, with its original timestamp


def unreported_context(lane):
    """The last saved queue, as context lines, or None. Never runs hw."""
    try:
        with open(os.path.join(_state_dir(), f"unreported-{lane}.json"), encoding="utf-8") as f:
            snap = json.load(f)
        orphans, at = snap.get("orphans") or [], snap.get("at")
    except (OSError, ValueError, AttributeError):
        return None
    if not orphans:
        return None
    asof = time.strftime("%d %b %H:%M", time.localtime(at)) if at else "?"
    lines = [f"## Tareas que terminaron y NUNCA reportaron ({lane}): {len(orphans)}", "",
             f"Según `hw status {lane}` a las {asof} (se actualiza en segundo "
             "plano en cada arranque). Nadie fue notificado: recuperá el reporte o cerralas "
             f"con `hw done {lane} <task>`.", ""]
    for o in orphans[:15]:
        when = time.strftime("%d %b %H:%M", time.localtime(o["at"])) if o.get("at") else "?"
        lines.append(f"- `{o.get('key')}` — {when} — {o.get('why', '')}")
    if len(orphans) > 15:
        lines.append(f"- … y {len(orphans) - 15} más")
    return "\n".join(lines)


def summarize(lane, output, rc, timed_out, timeout, log):
    """The one line. Built from reap's own output, never from its intent."""
    text = ANSI.sub("", output)
    removed = re.findall(r"^  ✓ removed (\S+)", text, re.MULTILINE)
    deleted = re.findall(r"deleted (\S+)", text)
    archived = len(re.findall(r"archived .*→", text))
    pruned = len(re.findall(r"^  ✓ pruned archive directory ", text, re.MULTILINE))
    archives = f"pruned {pruned} expired archive folder(s)"
    m = re.search(r"(\d+) removed, (\d+) kept", text)
    kept = m.group(2) if m else "?"
    stamp = time.strftime("%Y-%m-%d %H:%M")
    gone = ", ".join(removed + [d for d in deleted if d not in removed]) or "nothing"
    if timed_out or rc != 0 or not m:
        why = f"timed out after {timeout}s" if timed_out else (
            f"exit {rc}" if rc != 0 else "no summary line")
        return (f"hw reap {lane} --apply (background, {stamp}) FAILED ({why}): it stopped there "
                f"and removed nothing more; before the stop it had removed: {gone}; {archives}. Log: {log}")
    return (f"hw reap {lane} --apply (background, {stamp}): removed {gone}"
            f"{f'; archived {archived} worktree output(s)' if archived else ''}; kept {kept}; {archives}. Log: {log}")


def _start_reap(cmd, lf, env):
    """Start the reap in its own session, so the cap can stop ALL of it.

    `start_new_session` puts the reap in a new process group, and that group —
    everything it spawns included — is what `_stop_reap` kills. A platform with
    no `os.killpg` cannot be stopped that way: macOS and Linux are the supported
    platforms, and nothing here was measured against another one.
    """
    return subprocess.Popen(cmd, stdout=lf, stderr=subprocess.STDOUT,
                            start_new_session=True, env=env)


def _stop_reap(p):
    """The cap: stop the reap and everything it started, never raise."""
    try:
        os.killpg(p.pid, signal.SIGTERM)
        p.wait(timeout=10)
    except (OSError, subprocess.TimeoutExpired):
        try:
            os.killpg(p.pid, signal.SIGKILL)
        except OSError:
            pass


def run_reap(lane):
    """The detached worker: run reap under the cap and write the line."""
    state = _state_dir()
    os.makedirs(state, exist_ok=True)
    log = os.path.join(state, f"reap-{lane}.log")
    last = os.path.join(state, f"reap-{lane}.last")
    lock = os.path.join(state, f"reap-{lane}.lock")
    timeout = _timeout()
    try:
        os.mkdir(lock)
    except FileExistsError:
        try:
            if time.time() - os.path.getmtime(lock) < 2 * timeout:
                return 0
            os.rmdir(lock)
            os.mkdir(lock)
        except OSError:
            return 0
    try:
        timed_out = False
        with open(log, "w", encoding="utf-8") as lf:
            try:
                p = _start_reap([_hw(), "reap", lane, "--apply"], lf,
                                dict(os.environ, NO_COLOR="1", HW_REAP_REPORT_ARCHIVE_DIRS="1"))
            except OSError as e:
                lf.write(f"could not start: {e}\n")
                rc = 127
            else:
                try:
                    rc = p.wait(timeout=timeout)
                except subprocess.TimeoutExpired:
                    timed_out = True
                    _stop_reap(p)
                    rc = -1
        with open(log, encoding="utf-8", errors="replace") as lf:
            out = lf.read()
        line = summarize(lane, out, rc, timed_out, timeout, log)
        with open(last + ".tmp", "w", encoding="utf-8") as f:
            f.write(line + "\n")
        os.replace(last + ".tmp", last)
        print(line)
        return 0
    finally:
        try:
            os.rmdir(lock)
        except OSError:
            pass


def start_status_refresh(lane):
    try:
        subprocess.Popen([sys.executable, os.path.realpath(__file__), lane],
                         stdin=subprocess.DEVNULL, stdout=subprocess.DEVNULL,
                         stderr=subprocess.DEVNULL, start_new_session=True,
                         env=dict(os.environ, HW_STATUS_AUTO_REAP="1"))
    except OSError:
        pass


def last_reap_line(lane):
    try:
        with open(os.path.join(_state_dir(), f"reap-{lane}.last"), encoding="utf-8") as f:
            return f.read().strip() or None
    except OSError:
        return None


def context(lane, source):
    """The housekeeping half of SessionStart's additionalContext, or None."""
    if lane in ("", "brain") or _is_executor() or os.environ.get("HW_HOUSEKEEPING") == "0":
        return None
    # The payload is read only now, past the gates above: a caller that is not a
    # Claude Code hook may hold stdin open, and reading it would hang.
    if callable(source):
        source = source()
    if source not in ("startup", "resume", ""):
        return None
    parts = []
    u = unreported_context(lane)
    if u:
        parts.append(u)
    prev = last_reap_line(lane)
    if prev:
        parts.append(f"## Limpieza de la lane ({lane})\n\nÚltimo reap en segundo plano: {prev}")
    start_status_refresh(lane)
    return "\n\n".join(parts) or None


if __name__ == "__main__":
    if len(sys.argv) == 3 and sys.argv[1] == "--reap":
        sys.exit(run_reap(sys.argv[2]))
    if len(sys.argv) == 2:
        refresh_unreported(sys.argv[1])
        sys.exit(0)
    print("usage: lane_housekeeping.py [--reap] <lane>", file=sys.stderr)
    sys.exit(2)
