#!/usr/bin/env python3
"""Extract candidate inter-object references from CloudFormation resource schemas.

Each input file: {"TypeName": "...", "Schema": "<json-encoded schema>"}.
We walk every schema (root properties + definitions, resolving $ref) and emit,
per leaf property, its JSON-pointer path, name, description, type/format, and any
authoritative relationshipRef. Arrays of scalars are recorded as the array
property itself (so SecurityGroupIds etc. are captured). Bare self-identifiers
(root Arn/Id/Name) are separated out.
"""
import json, os, re, sys
from collections import defaultdict, Counter

SCHEMA_DIR = "/home/chuck/src/a2s/cfn_schemas"
BARE_SELF = {"Arn", "ARN", "Id", "ID", "Name", "Ref", "Uri", "Url", "URI", "URL", ""}

def load_all():
    out = {}
    for fn in sorted(os.listdir(SCHEMA_DIR)):
        if not fn.endswith(".json") or fn.startswith("_"):
            continue
        p = os.path.join(SCHEMA_DIR, fn)
        try:
            with open(p) as f:
                outer = json.load(f)
        except Exception as e:
            print(f"OUTER-FAIL {fn}: {e}", file=sys.stderr); continue
        tn = outer.get("TypeName"); sch = outer.get("Schema")
        if not tn or not sch:
            continue
        try:
            schema = json.loads(sch) if isinstance(sch, str) else sch
        except Exception as e:
            print(f"SCHEMA-FAIL {fn}: {e}", file=sys.stderr); continue
        out[tn] = (fn, schema)
    return out

def walk(schema):
    defs = schema.get("definitions", {})
    records = []

    def resolve_ref(ref):
        m = re.match(r"#/definitions/(.+)$", ref)
        if not m:
            return None, None
        parts = m.group(1).split("/")
        try:
            cur = defs[parts[0]]
            for seg in parts[1:]:
                cur = cur[seg]
            return parts[0], cur
        except Exception:
            return None, None

    def emit(node, path, extra_desc=None, extra_rel=None):
        rec = {
            "path": path,
            "name": path.split("/")[-1].replace("*", ""),
            "type": node.get("type"),
            "format": node.get("format"),
            "description": (extra_desc or node.get("description") or "")[:600],
            "relationshipRef": extra_rel or node.get("relationshipRef"),
            "enum": "enum" in node,
            "pattern": node.get("pattern"),
        }
        records.append(rec)

    def descend(node, path, seen_defs, carry_desc=None, carry_rel=None):
        if not isinstance(node, dict):
            return
        desc = carry_desc or node.get("description")
        rel = carry_rel or node.get("relationshipRef")
        if "$ref" in node and isinstance(node["$ref"], str):
            dname, target = resolve_ref(node["$ref"])
            if target is not None:
                if dname in seen_defs:
                    return
                descend(target, path, seen_defs | ({dname} if dname else set()),
                        carry_desc=desc, carry_rel=rel)
                return
        t = node.get("type")
        props = node.get("properties")
        if props and isinstance(props, dict):
            for pname, pnode in props.items():
                descend(pnode, path + "/" + pname, seen_defs)
            return
        if t == "array" or "items" in node:
            items = node.get("items")
            inode = items if isinstance(items, dict) else {}
            # resolve item $ref to inspect structure
            resolved_item = inode
            if "$ref" in inode:
                _, tgt = resolve_ref(inode["$ref"])
                if tgt is not None:
                    resolved_item = tgt
            itype = resolved_item.get("type")
            structured = ("properties" in resolved_item or "items" in resolved_item
                          or itype in ("object", "array"))
            if structured and isinstance(items, dict):
                descend(items, path + "/*", seen_defs, carry_desc=None, carry_rel=None)
            else:
                # array of scalars -> the ARRAY property carries the reference meaning
                merged = dict(node)
                # item-level format/pattern/relationshipRef inform arn detection
                for k in ("format", "pattern", "relationshipRef"):
                    if k not in merged and k in resolved_item:
                        merged[k] = resolved_item[k]
                emit(merged, path, extra_desc=desc, extra_rel=rel)
            return
        for comb in ("oneOf", "anyOf", "allOf"):
            if comb in node and isinstance(node[comb], list):
                for sub in node[comb]:
                    if isinstance(sub, dict) and ("properties" in sub or "$ref" in sub or "items" in sub):
                        descend(sub, path, seen_defs, carry_desc=desc, carry_rel=rel)
                return
        emit(node, path, extra_desc=desc, extra_rel=rel)

    for pname, pnode in schema.get("properties", {}).items():
        descend(pnode, "/properties/" + pname, set())
    return records

ID_SUFFIXES = ("Ids", "Id", "ARNs", "ARN", "Arns", "Arn", "Names", "Name", "Refs", "Ref")
ARN_DESC = re.compile(r"\b(amazon resource name|\(arn\)|arn of|arns of)\b", re.I)
IDDESC = re.compile(r"\b(the (id|identifier|arn|name) of the|reference to|id of an?|arn of an?|that (is|are) associated)\b", re.I)

def nearest_qualifier(path):
    """Nearest non-* ancestor segment (excludes 'properties' and the leaf)."""
    segs = [s for s in path.split("/") if s and s != "properties"]
    parents = [s for s in segs[:-1] if s != "*"]
    return parents[-1] if parents else None

def is_candidate(rec):
    n = rec["name"]
    if rec["relationshipRef"]:
        return True, "relationshipRef"
    if rec["enum"]:
        return False, None
    fmt = (rec["format"] or ""); pat = (rec["pattern"] or ""); desc = rec["description"] or ""
    if n in BARE_SELF:
        # only a reference if it has a qualifying parent (e.g. Destination/Arn)
        if nearest_qualifier(rec["path"]):
            return True, "parent-qualified"
        return False, None  # root self-identifier
    if any(n.endswith(s) for s in ID_SUFFIXES) and len(n) > 2:
        return True, "name-suffix"
    if "arn" in fmt.lower():
        return True, "arn-format"
    if "arn:" in pat.lower():
        return True, "arn-pattern"
    if ARN_DESC.search(desc) or IDDESC.search(desc):
        return True, "desc"
    return False, None

def main():
    data = load_all()
    type_names = sorted(data.keys())
    seg_clean = defaultdict(list)
    for tn in type_names:
        seg_clean[tn.split("::")[-1]].append(tn)

    candidates = {}; rel_refs = {}; self_ids = {}
    cand_count = rel_count = self_count = 0
    for tn, (fn, schema) in data.items():
        recs = walk(schema)
        clist = []; rlist = []; slist = []
        for r in recs:
            if r["relationshipRef"]:
                rr = r["relationshipRef"]
                rlist.append({"path": r["path"], "target": rr.get("typeName"),
                              "targetPath": rr.get("propertyPath")})
            ok, why = is_candidate(r)
            if ok:
                clist.append({"path": r["path"], "name": r["name"], "type": r["type"],
                              "format": r["format"], "description": r["description"],
                              "why": why, "qualifier": nearest_qualifier(r["path"])})
            elif r["name"] in BARE_SELF and not nearest_qualifier(r["path"]):
                slist.append(r["path"]); self_count += 1
        if clist: candidates[tn] = clist; cand_count += len(clist)
        if rlist: rel_refs[tn] = rlist; rel_count += len(rlist)
        if slist: self_ids[tn] = slist

    os.makedirs("/home/chuck/src/a2s/refs", exist_ok=True)
    with open("/home/chuck/src/a2s/refs/seg_index.json", "w") as f:
        json.dump(seg_clean, f, indent=0)
    with open("/home/chuck/src/a2s/refs/type_registry.json", "w") as f:
        json.dump({"types": type_names}, f, indent=0)
    with open("/home/chuck/src/a2s/refs/candidates.json", "w") as f:
        json.dump(candidates, f, indent=0)
    with open("/home/chuck/src/a2s/refs/relationship_refs.json", "w") as f:
        json.dump(rel_refs, f, indent=0)
    with open("/home/chuck/src/a2s/refs/self_ids.json", "w") as f:
        json.dump(self_ids, f, indent=0)

    print(f"types loaded: {len(type_names)}")
    print(f"types with candidates: {len(candidates)}")
    print(f"total candidate properties: {cand_count}")
    print(f"self-identifier props excluded: {self_count}")
    print(f"authoritative relationshipRef entries: {rel_count} (types: {len(rel_refs)})")
    print(f"final-segments shared by >1 type: {len({k:v for k,v in seg_clean.items() if len(v)>1})}")
    wc = Counter()
    for tn, cl in candidates.items():
        for c in cl: wc[c["why"]] += 1
    print("candidate reasons:", dict(wc))

if __name__ == "__main__":
    main()
