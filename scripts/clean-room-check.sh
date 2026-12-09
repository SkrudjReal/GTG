#!/bin/sh
# Local-only clean-room sanity check. NOT for CI. NOT to be run in networked CI.
# Compares identifiers and string literals found in a local GoyGram checkout
# against the GTG tree. The allowlist holds facts about Telegram (schema TL
# names, Bot API spec keys) and the Go language. Anything else that collides
# is printed and fails the check.
#
# Usage: GOYGRAM_PATH=/path/to/goygram-checkout sh scripts/clean-room-check.sh
set -eu
GY=${GOYGRAM_PATH:-/home/user/private/goygram-src}
ROOT=$(git rev-parse --show-toplevel)
[ -d "$GY" ] || { echo "clean-room-check: set GOYGRAM_PATH to a GoyGram source checkout" >&2; exit 2; }
TMP=$(mktemp -d); trap 'rm -rf "$TMP"' EXIT

python3 - "$GY" "$ROOT" "$TMP" <<'PY'
import os, re, sys, json, subprocess
gy_root, root, tmp = sys.argv[1:4]

ident = re.compile(r'\b[A-Za-z_][A-Za-z0-9_]{4,}\b')
strlit = re.compile(r'"(?:[^"\\\n]|\\.){6,160}"')

gg_ids, gg_strs = set(), set()
files_read = 0
for base, dirs, files in os.walk(gy_root):
    dirs[:] = [d for d in dirs if d not in ('.git', 'venv', 'node_modules', 'target')]
    for f in files:
        if f.endswith(('.py', '.pyi', '.rs')):
            files_read += 1
            p = os.path.join(base, f)
            try:
                text = open(p, encoding='utf-8', errors='ignore').read()
            except OSError:
                continue
            gg_ids.update(m.group(0).lower() for m in ident.finditer(text))
            gg_strs.update(m.group(0)[1:-1].lower() for m in strlit.finditer(text))

allow = set()
tl_dirs = [os.path.join(root, 'schema', 'testdata'), os.path.join(root, 'tl'), os.path.join(root, 'schema')]
tl_tokens = re.compile(r'[A-Za-z][A-Za-z0-9_]{2,}')
for d in tl_dirs:
    for base, dirs, files in os.walk(d):
        for f in files:
            if f.endswith(('.tl', '.lock.json')):
                try:
                    text = open(os.path.join(base, f), encoding='utf-8', errors='ignore').read()
                except OSError:
                    continue
                allow.update(t.lower() for t in tl_tokens.findall(text))
spec = os.path.join(root, 'botapi', 'spec.json')
if os.path.exists(spec):
    try:
        data = json.load(open(spec, encoding='utf-8'))
        def walk(o, depth=0):
            if depth > 12: return
            if isinstance(o, dict):
                for k, v in o.items():
                    allow.update(t.lower() for t in tl_tokens.findall(k))
                    walk(v, depth + 1)
            elif isinstance(o, list):
                for v in o[:2000]:
                    walk(v, depth + 1)
        walk(data)
    except Exception:
        pass

GO_KEYWORDS = set('''break case chan const continue default defer else fallthrough for func go goto if import
interface map package range return select struct switch type var true false nil iota'''.split())
GO_BUILTINS = set('''append cap clear close complex copy delete imag len make max min new panic print println
real recover bool byte rune int int8 int16 int32 int64 uint uint8 uint16 uint32 uint64 float32 float64 string error any comparable
python3 python'''.split())
allow |= GO_KEYWORDS | GO_BUILTINS

ours = subprocess.check_output(['git', 'ls-files'], cwd=root).decode().splitlines()
ours_text = []
for f in ours:
    if f.endswith(('.go', '.md', '.sh', '.yml', '.txt', '.json', '.csv')):
        try:
            ours_text.append(open(os.path.join(root, f), encoding='utf-8', errors='ignore').read())
        except OSError:
            pass
ours_blob = '\n'.join(ours_text).lower()
our_ids = set(m.group(0) for m in ident.finditer(ours_blob))

hit_ids = sorted(i for i in ours_blob and our_ids if (i in gg_ids and i not in allow))
hit_ids = sorted(i for i in gg_ids if i not in allow and re.search(r'\b' + re.escape(i) + r'\b', ours_blob))

def strings_of_ours(blob):
    return set(re.findall(r'"(?:[^"\\\n]|\\.){6,160}"', blob))
our_strs = set(s.lower() for s in strings_of_ours(ours_blob))
hit_strs = sorted(s for s in gg_strs if s not in allow and s in our_strs)

print(f"goygram sources read (from {gy_root}): {files_read} files")
print(f"goygram identifiers: {len(gg_ids)}, string literals: {len(gg_strs)}")
print(f"allowlist (facts/schema/go): {len(allow)}")
print(f"non-allowlisted identifier collisions: {len(hit_ids)}")
for h in hit_ids[:120]:
    print("  id:", h)
print(f"non-allowlisted string-literal collisions: {len(hit_strs)}")
for h in hit_strs[:120]:
    print("  str:", h)
with open(os.path.join(tmp, 'report'), 'w') as fh:
    fh.write(f"files={files_read} ids={len(gg_ids)} strs={len(gg_strs)} allow={len(allow)} id_hits={len(hit_ids)} str_hits={len(hit_strs)}\n")
sys.exit(1 if (hit_ids or hit_strs) else 0)
PY
