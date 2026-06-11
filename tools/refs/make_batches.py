#!/usr/bin/env python3
"""Pack uncertain/auto/unmatched candidates into compact batch files for LLM agents."""
import json, os
B = "/home/chuck/src/a2s/refs"
OUT = f"{B}/batches"
os.makedirs(OUT, exist_ok=True)

res = json.load(open(f"{B}/resolved_auto.json"))
amb = json.load(open(f"{B}/ambiguous.json"))
suf = json.load(open(f"{B}/suffix_cands.json"))
un  = json.load(open(f"{B}/unmatched.json"))

def pack(items, batch_size, prefix):
    """items: list of (src, entry-dict). Group by src; never start a new type mid-row
    unless the type itself exceeds batch_size. Returns list of batch filenames."""
    from collections import defaultdict, OrderedDict
    bytype = OrderedDict()
    for src, e in items:
        bytype.setdefault(src, []).append(e)
    batches = []
    cur = []
    cur_n = 0
    def flush():
        nonlocal cur, cur_n
        if cur:
            batches.append(cur); cur = []; cur_n = 0
    for src, entries in bytype.items():
        i = 0
        while i < len(entries):
            room = batch_size - cur_n
            if room <= 0:
                flush(); room = batch_size
            take = entries[i:i+room]
            cur.append({"source_type": src, "entries": take})
            cur_n += len(take)
            i += len(take)
            if cur_n >= batch_size:
                flush()
    flush()
    names = []
    for idx, b in enumerate(batches):
        fn = f"{prefix}_{idx:03d}.json"
        with open(f"{OUT}/{fn}", "w") as f:
            json.dump(b, f, indent=0)
        names.append(fn)
    return names

# ---- RESOLVE set: ambiguous + suffix ----
resolve_items = []
for src, d in sorted(amb.items()):
    for path, info in d.items():
        resolve_items.append((src, {"path": path, "name": info["name"],
                                    "desc": info.get("desc", ""),
                                    "options": info.get("options", []),
                                    "bucket": "ambiguous"}))
for src, d in sorted(suf.items()):
    for path, info in d.items():
        resolve_items.append((src, {"path": path, "name": info["name"],
                                    "desc": info.get("desc", ""),
                                    "options": info.get("options", []),
                                    "bucket": "suffix"}))
resolve_batches = pack(resolve_items, 45, "resolve")

# ---- VERIFY set: risky auto (service-affinity + alias) + sampled segment-unique ----
risky = []
unique = []
for src, d in sorted(res.items()):
    for path, info in d.items():
        rec = (src, {"path": path, "proposed_target": info["target"], "why": info["why"]})
        if info["why"] in ("segment-service-affinity", "alias"):
            risky.append(rec)
        elif info["why"] == "segment-unique":
            unique.append(rec)
# deterministic sample of segment-unique (~400)
step = max(1, len(unique) // 400)
sampled = unique[::step]
verify_items = risky + sampled
verify_batches = pack(verify_items, 60, "verify")

# ---- SCAN set: unmatched (likely external/intra-doc) ----
scan_items = []
for src, d in sorted(un.items()):
    for path, info in d.items():
        scan_items.append((src, {"path": path, "name": info["name"],
                                 "desc": info.get("desc", ""),
                                 "qualifier": info.get("qualifier")}))
scan_batches = pack(scan_items, 110, "scan")

index = {
    "resolve": resolve_batches, "verify": verify_batches, "scan": scan_batches,
    "counts": {"resolve_entries": len(resolve_items), "verify_entries": len(verify_items),
               "verify_risky": len(risky), "verify_sampled_unique": len(sampled),
               "scan_entries": len(scan_items),
               "resolve_batches": len(resolve_batches), "verify_batches": len(verify_batches),
               "scan_batches": len(scan_batches)},
}
with open(f"{OUT}/index.json", "w") as f:
    json.dump(index, f, indent=2)
print(json.dumps(index["counts"], indent=2))
