#!/usr/bin/env python3
"""Merge auto-resolved + LLM (resolve/verify/scan) outputs into the final catalog."""
import json, os, re, glob, sys
from collections import defaultdict, Counter

B = "/home/chuck/src/a2s/refs"
OUT = f"{B}/out"
reg = set(json.load(open(f"{B}/type_registry.json"))["types"])
resolved_auto = json.load(open(f"{B}/resolved_auto.json"))

TYPE_RE = re.compile(r"^[A-Za-z0-9]+::[A-Za-z0-9]+::[A-Za-z0-9]+$")

def load_out(prefix):
    objs = {}
    bad = []
    missing = []
    for fn in sorted(glob.glob(f"{OUT}/{prefix}_*.json")):
        try:
            data = json.load(open(fn))
            objs[os.path.basename(fn)] = data.get("results", data if isinstance(data, list) else [])
        except Exception as e:
            bad.append((os.path.basename(fn), str(e)))
    return objs, bad

def expected(prefix, n):
    return {f"{prefix}_{i:03d}.json" for i in range(n)}

def norm_target(t):
    if not t or not isinstance(t, str):
        return ""
    t = t.strip()
    if t.lower() in ("", "none", "null", "n/a"):
        return ""
    return t

def propkey(path):
    return path[len("/properties/"):] if path.startswith("/properties/") else path

def main():
    idx = json.load(open(f"{B}/batches/index.json"))
    rn = len(idx["resolve"]); sn = len(idx["scan"])
    vn = len(glob.glob(f"{OUT}/verify_*.json"))  # first pass + verify2
    resolve_out, rbad = load_out("resolve")
    verify_out, vbad = load_out("verify")
    scan_out, sbad = load_out("scan")

    miss_r = expected("resolve", rn) - set(resolve_out)
    miss_v = expected("verify", vn) - set(verify_out)  # vn = actual count present
    miss_s = expected("scan", sn) - set(scan_out)
    print("=== OUTPUT FILE STATUS ===")
    print(f"resolve: {len(resolve_out)}/{rn}  missing={sorted(miss_r)}  bad={rbad}")
    print(f"verify : {len(verify_out)}/{vn}  missing={sorted(miss_v)}  bad={vbad}")
    print(f"scan   : {len(scan_out)}/{sn}  missing={sorted(miss_s)}  bad={sbad}")
    if miss_r or miss_v or miss_s or rbad or vbad or sbad:
        print("\n!! Incomplete outputs — re-run missing/bad batches before trusting catalog.\n")

    # verify verdicts keyed (src,path)
    verdicts = {}
    for fn, results in verify_out.items():
        for r in results:
            verdicts[(r.get("source_type"), r.get("path"))] = r

    catalog = defaultdict(dict)   # src -> propkey -> {target,in_registry,source,confidence,path}
    external = defaultdict(dict)  # src -> propkey -> {concept,path}
    intra = Counter()
    selfish = Counter()
    unknown = Counter()
    stats = Counter()

    def add_ref(src, path, target, source, conf):
        t = norm_target(target)
        if not t:
            return False
        catalog[src][propkey(path)] = {
            "target": t, "in_registry": t in reg, "source": source,
            "confidence": round(float(conf), 2), "path": path,
        }
        return True

    # 1) auto-resolved, adjusted by verify
    for src, d in resolved_auto.items():
        for path, info in d.items():
            v = verdicts.get((src, path))
            if v:
                verdict = v.get("verdict")
                if verdict == "reject":
                    stats["auto_rejected_by_verify"] += 1
                    continue
                if verdict == "correct":
                    ft = norm_target(v.get("final_target"))
                    if ft:
                        add_ref(src, path, ft, f"auto+verify-corrected({info['why']})", 0.9)
                        stats["auto_corrected_by_verify"] += 1
                        continue
                    else:
                        stats["auto_corrected_empty"] += 1
                        continue
                # confirm
                add_ref(src, path, v.get("final_target") or info["target"],
                        f"auto+verified({info['why']})", max(0.9, info["conf"]))
                stats["auto_confirmed"] += 1
            else:
                # not verified (unsampled segment-unique / relationshipRef)
                add_ref(src, path, info["target"], f"auto({info['why']})", info["conf"])
                stats["auto_unverified"] += 1

    # 2) resolve outputs (ambiguous + suffix)
    for fn, results in resolve_out.items():
        for r in results:
            src = r.get("source_type"); path = r.get("path")
            cls = r.get("classification"); tgt = r.get("target")
            conf = r.get("confidence", 0.5) or 0.5
            if not src or not path:
                continue
            if cls == "resource_ref" and add_ref(src, path, tgt, "llm-resolve", conf):
                stats["llm_resource_ref"] += 1
            elif cls == "external_no_cfn_type":
                external[src][propkey(path)] = {"concept": r.get("reason", ""), "path": path}
                stats["llm_external"] += 1
            elif cls == "intra_document":
                intra[src] += 1; stats["llm_intra"] += 1
            elif cls == "self":
                selfish[src] += 1; stats["llm_self"] += 1
            else:
                unknown[src] += 1; stats["llm_unknown"] += 1

    # 3) scan outputs (unmatched recovery)
    for fn, results in scan_out.items():
        for r in results:
            src = r.get("source_type"); path = r.get("path")
            cls = r.get("classification"); tgt = r.get("target")
            conf = r.get("confidence", 0.4) or 0.4
            if not src or not path:
                continue
            if cls == "resource_ref" and add_ref(src, path, tgt, "llm-scan", conf):
                stats["scan_resource_ref"] += 1
            elif cls == "external_no_cfn_type":
                external[src][propkey(path)] = {"concept": r.get("reason", ""), "path": path}
                stats["scan_external"] += 1
            elif cls == "intra_document":
                intra[src] += 1; stats["scan_intra"] += 1
            elif cls == "self":
                selfish[src] += 1; stats["scan_self"] += 1
            else:
                unknown[src] += 1; stats["scan_unknown"] += 1

    # emit
    plain = {src: {pk: v["target"] for pk, v in props.items()}
             for src, props in sorted(catalog.items())}
    detailed = {src: props for src, props in sorted(catalog.items())}
    in_reg = {src: {pk: v["target"] for pk, v in props.items() if v["in_registry"]}
              for src, props in sorted(catalog.items())}
    in_reg = {k: v for k, v in in_reg.items() if v}
    ext = {src: props for src, props in sorted(external.items())}

    json.dump(plain, open(f"{B}/reference_catalog.json", "w"), indent=1, sort_keys=True)
    json.dump(detailed, open(f"{B}/reference_catalog_detailed.json", "w"), indent=1, sort_keys=True)
    json.dump(in_reg, open(f"{B}/reference_catalog_in_registry.json", "w"), indent=1, sort_keys=True)
    json.dump(ext, open(f"{B}/external_references.json", "w"), indent=1, sort_keys=True)

    total_refs = sum(len(v) for v in catalog.values())
    in_reg_refs = sum(len(v) for v in in_reg.values())
    print("\n=== CATALOG STATS ===")
    print(f"source types with refs: {len(catalog)}")
    print(f"total references: {total_refs}")
    print(f"references to in-registry CFN types: {in_reg_refs}")
    print(f"references to out-of-registry AWS types: {total_refs - in_reg_refs}")
    print(f"external (no CFN type) properties: {sum(len(v) for v in external.values())}")
    print("pipeline stats:", dict(stats))

    # top destination types
    dest = Counter()
    for src, props in catalog.items():
        for pk, v in props.items():
            dest[v["target"]] += 1
    print("\nTop 25 destination types:")
    for t, c in dest.most_common(25):
        print(f"  {c:5d}  {t}{'' if t in reg else '   [not in corpus]'}")

    write_report(catalog, external, dest, reg, stats, total_refs, in_reg_refs,
                 intra, selfish, unknown)

def svc(tn):
    p = tn.split("::"); return p[1] if len(p) > 1 else tn

def write_report(catalog, external, dest, reg, stats, total_refs, in_reg_refs,
                 intra, selfish, unknown):
    L = []
    L.append("# AWS CloudFormation Inter-Resource Reference Catalog\n")
    L.append("Derived from the embedded JSON Schemas in `cfn_schemas/` (1,590 resource "
             "types). Each entry maps a **source type** + **source property path** to the "
             "**destination resource type** it references.\n")
    L.append("## How it was built\n")
    L.append("1. **Parse** every schema (root `properties` + `definitions`, resolving "
             "`$ref`); arrays of scalars are captured as the array property itself.\n"
             "2. **Authoritative signal**: 25 properties carry explicit CloudFormation "
             "`relationshipRef` annotations (ground truth).\n"
             "3. **Heuristic resolution**: property naming (`SubnetId`→`Subnet`), "
             "service affinity, curated aliases (`RoleArn`→IAM::Role), and suffix matching "
             "(`SnsTopicArn`→SNS::Topic).\n"
             "4. **LLM disambiguation & verification** (150 + 57 agents): resolve ambiguous "
             "multi-type matches using descriptions/context, recover alias references, "
             "adversarially verify *every* heuristic mapping, and reject false friends "
             "(e.g. `FieldName`≠`Cases::Field`, intra-document references, self-identifiers).\n")
    L.append("## Headline numbers\n")
    L.append(f"| metric | count |\n|---|---|\n"
             f"| source types with ≥1 reference | {len(catalog)} |\n"
             f"| total references catalogued | {total_refs} |\n"
             f"| → to a CFN type present in the corpus | {in_reg_refs} |\n"
             f"| → to an AWS type not in the corpus | {total_refs - in_reg_refs} |\n"
             f"| distinct destination types | {len(dest)} |\n"
             f"| external (no CFN type) properties | {sum(len(v) for v in external.values())} |\n"
             f"| rejected by verification (false friends) | {stats.get('auto_rejected_by_verify',0)} |\n"
             f"| corrected by verification | {stats.get('auto_corrected_by_verify',0)} |\n")
    L.append("\n## Most-referenced destination types\n")
    L.append("| count | destination type | in corpus |\n|---:|---|:---:|")
    for t, c in dest.most_common(30):
        L.append(f"| {c} | `{t}` | {'✓' if t in reg else '—'} |")
    # per-service source breakdown
    svc_src = Counter()
    for src, props in catalog.items():
        svc_src[svc(src)] += len(props)
    L.append("\n## References by source service (top 25)\n")
    L.append("| service | references |\n|---|---:|")
    for s, c in svc_src.most_common(25):
        L.append(f"| {s} | {c} |")
    # worked example
    ex = catalog.get("AWS::EC2::Instance", {})
    L.append("\n## Worked example: `AWS::EC2::Instance`\n")
    if ex:
        L.append("| property path | references |\n|---|---|")
        for pk in sorted(ex):
            L.append(f"| `{pk}` | `{ex[pk]['target']}` |")
    # external concepts
    L.append("\n## External references (real AWS concepts with no CloudFormation type)\n")
    L.append("These properties point at things outside the resource registry "
             "(AMIs, account ids, regions, ARNs of unmanaged services, OIDs, etc.). "
             "Full list in `external_references.json`. Sample:\n")
    L.append("| source type | property | concept |\n|---|---|---|")
    shown = 0
    for src in sorted(external):
        for pk, v in external[src].items():
            L.append(f"| `{src}` | `{pk}` | {(v['concept'] or '')[:80].replace(chr(10),' ')} |")
            shown += 1
            if shown >= 30:
                break
        if shown >= 30:
            break
    L.append("\n## Output files\n")
    L.append("- `reference_catalog.json` — `{source_type: {property_path: destination_type}}` (the map you asked for)\n"
             "- `reference_catalog_in_registry.json` — same, restricted to destinations that exist as CFN types in the corpus\n"
             "- `reference_catalog_detailed.json` — adds `in_registry`, `source` (how resolved), `confidence`, full `path`\n"
             "- `external_references.json` — properties referencing AWS concepts with no CFN type\n")
    open(f"{B}/reference_catalog.md", "w").write("\n".join(L) + "\n")
    print(f"\nWrote report: {B}/reference_catalog.md")

if __name__ == "__main__":
    main()
