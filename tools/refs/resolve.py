#!/usr/bin/env python3
"""Deterministically resolve candidate reference properties to destination types.

Buckets:
  resolved   - exactly one confident destination type
  ambiguous  - base name matches >1 known type (needs context disambiguation)
  unmatched  - no known type segment matches (external service or alias-needed)
"""
import json, re
from collections import defaultdict, Counter

BASE = "/home/chuck/src/a2s/refs"
with open(f"{BASE}/candidates.json") as f: candidates = json.load(f)
with open(f"{BASE}/seg_index.json") as f: seg_index = json.load(f)
with open(f"{BASE}/relationship_refs.json") as f: rel_refs = json.load(f)

# lowercase segment -> [types]
seg_lc = defaultdict(list)
for seg, types in seg_index.items():
    seg_lc[seg.lower()].extend(types)

SUFFIXES = ["Ids", "Id", "ARNs", "ARN", "Arns", "Arn", "Names", "Name", "Refs", "Ref", "Url", "Uri"]

# High-confidence aliases: normalized-base-or-fullname -> canonical type.
# Keyed by lowercased property base name (after suffix strip) OR full prop name.
ALIAS = {
    "role": "AWS::IAM::Role",
    "executionrole": "AWS::IAM::Role",
    "servicerole": "AWS::IAM::Role",
    "servicelinkedrole": "AWS::IAM::ServiceLinkedRole",
    "kmskey": "AWS::KMS::Key",
    "key": "AWS::KMS::Key",            # heavily KMS in arn/key context; verified later
    "encryptionkey": "AWS::KMS::Key",
    "bucket": "AWS::S3::Bucket",
    "s3bucket": "AWS::S3::Bucket",
    "vpc": "AWS::EC2::VPC",
    "subnet": "AWS::EC2::Subnet",
    "securitygroup": "AWS::EC2::SecurityGroup",
    "topic": "AWS::SNS::Topic",
    "queue": "AWS::SQS::Queue",
    "function": "AWS::Lambda::Function",
    "lambda": "AWS::Lambda::Function",
    "loggroup": "AWS::Logs::LogGroup",
    "certificate": "AWS::CertificateManager::Certificate",
    "instanceprofile": "AWS::IAM::InstanceProfile",
}

def strip_suffix(name):
    for s in SUFFIXES:
        if name.endswith(s) and len(name) > len(s):
            return name[: -len(s)]
    return name

def source_service(tn):
    parts = tn.split("::")
    return parts[1] if len(parts) >= 2 else ""

BARE = {"Arn","ARN","Id","ID","Name","Ref","Uri","Url","URI","URL",""}

def resolve_one(src_type, cand):
    name = cand["name"]
    if name in BARE and cand.get("qualifier"):
        name = cand["qualifier"]   # use parent segment as the reference base
    base = strip_suffix(name)
    blc = base.lower()
    nlc = name.lower()

    # exact segment match (case-insensitive on final type segment)
    matches = seg_lc.get(blc, [])
    matches = sorted(set(matches))

    if len(matches) == 1:
        return matches[0], "segment-unique", 0.9
    if len(matches) > 1:
        # service affinity: prefer same-service target
        svc = source_service(src_type)
        same = [m for m in matches if source_service(m) == svc]
        if len(same) == 1:
            return same[0], "segment-service-affinity", 0.75
        return matches, "ambiguous", 0.0  # list signals ambiguity
    # no segment match -> alias?
    if blc in ALIAS:
        return ALIAS[blc], "alias", 0.7
    if nlc in ALIAS:
        return ALIAS[nlc], "alias", 0.7
    return None, "unmatched", 0.0

# --- secondary suffix matcher: name/qualifier ENDS WITH a known type segment ---
SEGMENTS = sorted({seg for seg in seg_index.keys() if len(seg) >= 4})
SEG_BY_LC = defaultdict(list)
for seg, types in seg_index.items():
    SEG_BY_LC[seg.lower()].append((seg, types))

# tokens that are common AWS reference subjects but may need alias help
ALIAS_SUFFIX = {
    "role": "AWS::IAM::Role", "kmskey": "AWS::KMS::Key", "secret": "AWS::SecretsManager::Secret",
    "topic": "AWS::SNS::Topic", "bucket": "AWS::S3::Bucket",
}

def suffix_match(name, qualifier):
    """Return list of (segment, [types]) where name or qualifier ends with segment."""
    cands = {}
    for src in (name, qualifier):
        if not src:
            continue
        s = src.lower()
        for seg in SEGMENTS:
            sl = seg.lower()
            if s.endswith(sl) and (len(s) == len(sl) or not s[-len(sl)-1].isalpha() or s[-len(sl)-1:-len(sl)].isupper() or True):
                # endswith on lowercased; prefer longer segments
                cands.setdefault(seg, seg_index[seg])
    # keep only the longest few matches to cut noise
    if not cands:
        return []
    longest = max(len(s) for s in cands)
    return [(s, t) for s, t in cands.items() if len(s) >= max(4, longest - 3)]

def main():
    resolved = defaultdict(dict)     # src -> {path: {target, why, conf}}
    ambiguous = defaultdict(dict)    # src -> {path: {options, name, desc}}
    suffix_cands = defaultdict(dict) # src -> {path: {options, name, desc}}  (from unmatched, via suffix)
    unmatched = defaultdict(dict)    # src -> {path: {name, desc}} (likely external/intra-doc)

    # seed authoritative relationshipRefs first
    rel_used = 0
    for src, refs in rel_refs.items():
        for r in refs:
            tgt = r.get("target")
            if tgt:
                resolved[src][r["path"]] = {"target": tgt, "why": "relationshipRef", "conf": 1.0}
                rel_used += 1

    for src, clist in candidates.items():
        for c in clist:
            path = c["path"]
            if path in resolved.get(src, {}):
                continue  # already authoritative
            tgt, why, conf = resolve_one(src, c)
            if why == "ambiguous":
                ambiguous[src][path] = {"options": tgt, "name": c["name"],
                                        "desc": c["description"][:200], "type": c["type"],
                                        "qualifier": c.get("qualifier")}
            elif why == "unmatched":
                eff = c["name"]
                if eff in BARE and c.get("qualifier"):
                    eff = c["qualifier"]
                sm = suffix_match(strip_suffix(eff), strip_suffix(c.get("qualifier") or ""))
                opts = sorted({t for _, types in sm for t in types})
                if opts:
                    suffix_cands[src][path] = {"options": opts, "name": c["name"],
                                               "desc": c["description"][:200], "type": c["type"],
                                               "qualifier": c.get("qualifier")}
                else:
                    unmatched[src][path] = {"name": c["name"], "desc": c["description"][:200],
                                            "type": c["type"], "why_cand": c["why"],
                                            "qualifier": c.get("qualifier")}
            else:
                resolved[src][path] = {"target": tgt, "why": why, "conf": conf}

    with open(f"{BASE}/resolved_auto.json", "w") as f:
        json.dump(resolved, f, indent=0)
    with open(f"{BASE}/ambiguous.json", "w") as f:
        json.dump(ambiguous, f, indent=0)
    with open(f"{BASE}/suffix_cands.json", "w") as f:
        json.dump(suffix_cands, f, indent=0)
    with open(f"{BASE}/unmatched.json", "w") as f:
        json.dump(unmatched, f, indent=0)

    nres = sum(len(v) for v in resolved.values())
    namb = sum(len(v) for v in ambiguous.values())
    nsuf = sum(len(v) for v in suffix_cands.values())
    nun = sum(len(v) for v in unmatched.values())
    print(f"authoritative relationshipRefs used: {rel_used}")
    print(f"RESOLVED (auto): {nres} across {len(resolved)} types")
    print(f"AMBIGUOUS (exact, multi-type): {namb} across {len(ambiguous)} types")
    print(f"SUFFIX-CANDS (unmatched w/ plausible type): {nsuf} across {len(suffix_cands)} types")
    print(f"UNMATCHED (likely external/intra-doc): {nun} across {len(unmatched)} types")
    # whats most common unmatched base name
    unc = Counter()
    for src, d in unmatched.items():
        for path, info in d.items():
            unc[strip_suffix(info["name"])] += 1
    print("\nTop 40 unmatched base names:")
    for nm, ct in unc.most_common(40):
        print(f"  {ct:4d}  {nm}")
    ambc = Counter()
    for src, d in ambiguous.items():
        for path, info in d.items():
            ambc[info["name"]] += 1
    print("\nTop 25 ambiguous prop names:")
    for nm, ct in ambc.most_common(25):
        print(f"  {ct:4d}  {nm}")

if __name__ == "__main__":
    main()
