#!/usr/bin/env python3
"""herdr-app.py SRC BRAIN — the Herdr app's three layouts (C, D, G), their themes and foreman's mods, for install.sh.

Does nothing when the app is not installed (no $HERDR_APP_HOME, else no ~/.config/herdr-app). NEVER overwrites a file of yours: one that exists with
other content is kept and named. A file this step wrote and you left alone is refreshed by the next install or upgrade
(recorded by sha256 in <brain>/.herdr-app-installed.json).

A layout's blocks name folders of the machine that wrote it; each is rewritten here, by prop key, to this brain's.
"""
import hashlib
import json
import os
import shutil
import subprocess
import sys

src, brain = sys.argv[1:3]
home = os.path.expanduser("~")
app = os.environ.get("HERDR_APP_HOME") or os.path.join(home, ".config", "herdr-app")
if not os.path.isdir(app):
    sys.exit(0)

try:
    with open(os.path.join(brain, "projects.json")) as f:
        table = json.load(f)
except (OSError, ValueError):
    table = {}


def tree(key, beside):  # install.sh's work_of rule: the table's own, else under `root`, else beside the brain
    v = table.get(key) or (table.get("root") and "%s/%s" % (table["root"], beside))
    return os.path.expanduser(os.path.expandvars(v)) if v else os.path.join(os.path.dirname(brain), beside)


def short(p):
    return "~" + p[len(home):] if p == home or p.startswith(home + os.sep) else p


work = tree("work", "work")
os.makedirs(os.path.join(work, ".cockpit"), exist_ok=True)  # the panel lists it; absent, it says so as an error
PROPS = {
    "dir": short(os.path.join(work, ".cockpit")),
    "verbs": short(os.path.join(brain, "cockpit", "verbs.txt")),
    "projects": short(os.path.join(brain, "projects.json")),
    "config": short(os.path.join(brain, "herdr-app", "issues.json")),
    "brain": short(brain),
    "work": short(work),
    "archive": short(tree("archive", "archive")),
}


def localize(node):
    if isinstance(node, list):
        for child in node:
            localize(child)
    elif isinstance(node, dict):
        props = node.get("props")
        if isinstance(props, dict) and str(node.get("mod", "")).startswith("foreman-"):
            for key in PROPS:
                if isinstance(props.get(key), str):
                    props[key] = PROPS[key]
        for child in node.values():
            localize(child)


def sha(data):
    return hashlib.sha256(data).hexdigest()


def read(path):
    with open(path, "rb") as f:
        return f.read()


record_path = os.path.join(brain, ".herdr-app-installed.json")
try:
    record = json.loads(read(record_path))
except (OSError, ValueError):
    record = {}
before = dict(record)
wrote, kept = [], []


def put(rel, data):
    dst = os.path.join(app, rel)
    if os.path.lexists(dst):
        have = read(dst) if os.path.isfile(dst) else None
        if have == data:
            return
        if os.path.islink(dst) or have is None or record.get(rel) != sha(have):
            kept.append(rel)
            return
    os.makedirs(os.path.dirname(dst), exist_ok=True)
    with open(dst, "wb") as f:
        f.write(data)
    record[rel] = sha(data)
    wrote.append(rel)


layouts = os.path.join(src, "herdr-app", "layouts")
names = sorted(n[:-5] for n in os.listdir(layouts) if n.endswith(".json")) if os.path.isdir(layouts) else []
for name in names:
    layout = json.loads(read(os.path.join(layouts, name + ".json")))
    localize(layout)
    put("layouts/%s.json" % name, (json.dumps(layout, indent=2) + "\n").encode())
    # the Settings preview: the export's own screenshot (docs/), else the one beside the layout
    letter = name.rsplit("-", 1)[1] if "-" in name else "c"
    for png in (os.path.join(src, "docs", "foreman-layout-%s.png" % letter), os.path.join(layouts, name + ".png")):
        if os.path.isfile(png):
            put("layouts/%s.png" % name, read(png))
            break
themes = os.path.join(src, "herdr-app", "themes")
for n in sorted(os.listdir(themes)) if os.path.isdir(themes) else []:
    put("themes/" + n, read(os.path.join(themes, n)))

# The mods are links into the brain, which install.sh refreshes, so an upgrade reaches the app on its own.
mods = os.path.join(brain, "herdr-app", "mods")
for n in sorted(os.listdir(mods)) if names and os.path.isdir(mods) else []:
    dst, target = os.path.join(app, "mods", n), os.path.join(mods, n)
    if os.path.lexists(dst):
        if os.path.realpath(dst) != os.path.realpath(target):
            kept.append("mods/" + n)
        continue
    os.makedirs(os.path.dirname(dst), exist_ok=True)
    os.symlink(target, dst)
    wrote.append("mods/" + n)



# A fresh app opens on C, once: only the install that first writes foreman.json selects it, and only over the app's own
# "main" (which it writes by itself), so a layout you chose is kept. An open window is told (it would overwrite the file); a closed one reads the file when it starts.
def select():
    if "layouts/foreman.json" not in record or "layouts/foreman.json" in before:
        return False
    path = os.path.join(app, "shared.json")
    try:
        state = json.loads(read(path)) if os.path.exists(path) else {}
    except (OSError, ValueError):
        return False
    if not isinstance(state, dict) or state.get("layout", "main") != "main":
        return False
    cli = shutil.which("herdr-app") or os.path.join(home, ".local", "bin", "herdr-app")
    try:
        told = subprocess.run([cli, "do", "layout.switch", "--name", "foreman"], env=dict(os.environ, HERDR_APP_HOME=app),
                              stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL, timeout=10).returncode == 0
    except (OSError, subprocess.TimeoutExpired):
        told = False
    if not told:
        state["layout"] = "foreman"
        try:
            with open(path, "w") as f:
                json.dump(state, f)
        except OSError:
            return False
    return True


if record != before:
    with open(record_path, "w") as f:
        f.write(json.dumps(record, indent=2, sort_keys=True) + "\n")
selected = select()
if wrote:
    print("  +     Herdr app: %d files of the layouts C, D and G, their themes and mods in %s" % (len(wrote), short(app)))
if selected:
    print("  +     Herdr app: now showing foreman's layout C (C D G switches)")
for rel in kept:
    print("  kept  Herdr app: %s is yours and differs; left as it is" % short(os.path.join(app, rel)))
