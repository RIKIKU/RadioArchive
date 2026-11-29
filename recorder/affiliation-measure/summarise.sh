#!/usr/bin/env bash
# Summarises the affiliation_measure plugin's JSON lines into coverage
# numbers: how often a patched call's speaker had a known affiliation, and to
# what. Counts only; the file holds no unit IDs.
#
#   summarise.sh [affiliation-measure.jsonl] [--hours]
#
# Default file: /opt/scanner/trunk-recorder/affiliation-measure/affiliation-measure.jsonl
# (the recorder's /app/affiliation-measure). --hours adds a row per interval.
# Needs bash and python3 (both on expo and cld01).
set -euo pipefail

file=/opt/scanner/trunk-recorder/affiliation-measure/affiliation-measure.jsonl
hours=0
for a in "$@"; do
  case "$a" in
    --hours) hours=1 ;;
    -h|--help) sed -n '2,10p' "$0"; exit 0 ;;
    *) file=$a ;;
  esac
done
if [ ! -r "$file" ]; then
  echo "can't read $file (try sudo, or pass the path)" >&2
  exit 1
fi

python3 -I - "$file" "$hours" <<'PY'
import json, sys
from collections import defaultdict

path, show_hours = sys.argv[1], sys.argv[2] == "1"
CLS = ["patch_member", "patch_supergroup", "outside_patch", "affiliated_later",
       "registered_only", "unknown", "unit0", "recorded_tg", "other_tg"]

def pct(n, d):
    return f"{100.0 * n / d:5.1f}%" if d else "    -"

def add(dst, src):
    for k, v in (src or {}).items():
        dst[k] = dst.get(k, 0) + v

systems = defaultdict(lambda: {
    "intervals": [], "boots": [], "cur": None, "tot": defaultdict(float),
    "patched": {"tx": {}, "seconds": {}, "known_age": {}, "known_via": {}, "calls": 0},
    "unpatched": {"tx": {}, "seconds": {}, "known_age": {}, "known_via": {}, "calls": 0},
    "by_tg": {}, "first": None, "last": None, "map_with_tg": 0, "map_units": 0,
})
starts = 0
bad = 0
with open(path) as f:
    for line in f:
        line = line.strip()
        if not line:
            continue
        try:
            j = json.loads(line)
        except ValueError:
            bad += 1  # a line cut short by a hard kill
            continue
        if j.get("type") == "start":
            starts += 1
            for s in j.get("systems", []):
                systems[s]["cur"] = None  # a new boot: the next since_start starts again
            continue
        if j.get("type") not in ("interval", "final"):
            continue
        s = systems[j["system"]]
        iv, ss = j["interval"], j["since_start"]
        # since_start restarts with each boot; keep each boot's latest.
        if s["cur"] is None or ss["from"] != s["cur"]["from"]:
            s["boots"].append(ss)
        else:
            s["boots"][-1] = ss
        s["cur"] = ss
        s["intervals"].append(iv)
        s["first"] = s["first"] or iv["from"]
        s["last"] = iv["to"]
        s["map_with_tg"], s["map_units"] = j.get("map_units_with_tg", 0), j.get("map_units", 0)
        for k in ("seconds", "affiliations", "affiliations_changed", "affiliations_same_as_before",
                  "affiliations_tg0", "affiliations_to_patched_tg", "affiliating_units", "locations",
                  "registrations", "deregistrations", "unknown_op28", "unknown_op2a", "patch_adds",
                  "map_full_drops", "trunk_messages", "patched_calls_on_supergroup"):
            s["tot"][k] += iv.get(k, 0)
        for side in ("patched", "unpatched"):
            src, dst = iv.get(side, {}), s[side]
            dst["calls"] += src.get("calls", 0)
            for k in ("tx", "seconds", "known_age", "known_via"):
                add(dst[k], src.get(k))
        for tg, t in iv.get("patched_by_tg", {}).items():
            d = s["by_tg"].setdefault(tg, {"calls": 0, "tx": {}, "patch": t.get("patch"), "sg": t.get("supergroup")})
            d["calls"] += t.get("calls", 0)
            d["patch"] = t.get("patch") or d["patch"]
            d["sg"] = d["sg"] or t.get("supergroup")
            add(d["tx"], t.get("tx"))

print(f"{path}: {starts} start(s){f', {bad} unreadable line(s)' if bad else ''}")
for name, s in systems.items():
    T = s["tot"]
    h = T["seconds"] / 3600.0
    print(f"\n=== {name}: {h:.1f} h measured, {s['first']} to {s['last']}, {len(s['boots'])} boot(s) ===")
    if not h:
        continue
    print("\nControl channel")
    print(f"  affiliations           {T['affiliations']/h:8.1f}/h  ({int(T['affiliations'])} total;"
          f" {pct(T['affiliations_changed'], T['affiliations'])} changed talkgroup,"
          f" {pct(T['affiliations_same_as_before'], T['affiliations'])} repeated the known one)")
    full = [i for i in s["intervals"] if i["seconds"] >= 3000]
    if full:
        rates = sorted(i["affiliations"] * 3600.0 / i["seconds"] for i in full)
        print(f"    per full hour        min {rates[0]:.0f}, median {rates[len(rates)//2]:.0f}, max {rates[-1]:.0f}")
        au = sum(i.get("affiliating_units", 0) for i in full) / len(full)
        print(f"    distinct units/hour  {au:.1f}")
    print(f"  to a patched talkgroup {pct(T['affiliations_to_patched_tg'], T['affiliations'])} of affiliations")
    print(f"  location registrations {T['locations']/h:8.1f}/h")
    print(f"  registrations          {T['registrations']/h:8.1f}/h, deregistrations {T['deregistrations']/h:.1f}/h")
    print(f"  MBT affiliation responses trunk-recorder drops (op 0x28 unknown): {int(T['unknown_op28'])}")
    print(f"  group affiliation queries (op 0x2a): {int(T['unknown_op2a'])}")
    print(f"  units with a talkgroup in the map now: {s['map_with_tg']} (of {s['map_units']} known);"
          f" map-full drops {int(T['map_full_drops'])}")

    def block(title, side, classes):
        d = s[side]
        tx, secs = d["tx"], d["seconds"]
        ntx, nsec = sum(tx.values()), sum(secs.values())
        print(f"\n{title}: {d['calls']} calls, {ntx} transmissions, {nsec/3600:.1f} h of speech")
        print(f"  {'':22s} {'by tx':>7s} {'by time':>8s}")
        for c in classes:
            print(f"  {c:22s} {pct(tx.get(c, 0), ntx):>7s} {pct(secs.get(c, 0), nsec):>8s}")
        known = sum(tx.get(c, 0) for c in ("patch_member", "patch_supergroup", "outside_patch", "recorded_tg", "other_tg"))
        print(f"  {'any talkgroup known':22s} {pct(known, ntx):>7s}")
        a = d["known_age"]
        n = sum(a.values())
        print(f"  age of what was known: <1h {pct(a.get('lt1h',0), n)}, <24h {pct(a.get('lt24h',0), n)}, older {pct(a.get('older',0), n)}")
        v = d["known_via"]
        n = sum(v.values())
        print(f"  learnt from: affiliation {pct(v.get('affiliation',0), n)}, location registration {pct(v.get('location',0), n)}")
        return ntx

    ptx = block("Patched calls", "patched",
                ["patch_member", "patch_supergroup", "outside_patch", "affiliated_later", "registered_only", "unknown", "unit0"])
    print(f"  calls recorded under a supergroup: {pct(T['patched_calls_on_supergroup'], s['patched']['calls'])}")

    # Speakers: within each boot's since_start; summed over boots.
    top5, rest = {}, {}
    distinct = with_member = tx = top5_tx = top10_tx = 0
    for b in s["boots"]:
        sp = b.get("patched_speakers", {})
        add(top5, sp.get("top5"))
        add(rest, sp.get("rest"))
        distinct += sp.get("distinct", 0)
        with_member += sp.get("distinct_with_patch_member", 0)
        tx += sp.get("tx", 0)
        top5_tx += sp.get("top5_tx", 0)
        top10_tx += sp.get("top10_tx", 0)
    n5, nr = sum(top5.values()), sum(rest.values())
    print(f"\nPatched speakers ({'per boot, summed' if len(s['boots']) > 1 else 'since start'}):"
          f" {distinct} distinct; top 5 make {pct(top5_tx, tx).strip()} of transmissions, top 10 {pct(top10_tx, tx).strip()}")
    print(f"  {'':22s} {'top 5':>7s} {'others':>8s}")
    for c in ["patch_member", "patch_supergroup", "outside_patch", "affiliated_later", "registered_only", "unknown", "unit0"]:
        print(f"  {c:22s} {pct(top5.get(c, 0), n5):>7s} {pct(rest.get(c, 0), nr):>8s}")
    print(f"  speakers with a side known at least once: {with_member} of {distinct} ({pct(with_member, distinct).strip()})")

    block("Unpatched calls (sanity check: known speakers should mostly be on recorded_tg)", "unpatched",
          ["recorded_tg", "other_tg", "affiliated_later", "registered_only", "unknown", "unit0"])

    if s["by_tg"]:
        print("\nPatched calls by recorded talkgroup (most transmissions first)")
        print(f"  {'tg':>7s} {'sg':>3s} {'calls':>6s} {'tx':>6s} {'side':>7s} {'sg':>7s} {'outside':>7s} {'unknown':>7s}  patch")
        rows = sorted(s["by_tg"].items(), key=lambda kv: -sum(kv[1]["tx"].values()))
        for tg, d in rows[:25]:
            t = d["tx"]
            n = sum(t.values())
            unk = sum(t.get(c, 0) for c in ("affiliated_later", "registered_only", "unknown", "unit0"))
            print(f"  {tg:>7s} {'yes' if d['sg'] else '':>3s} {d['calls']:>6d} {n:>6d} {pct(t.get('patch_member',0), n):>7s}"
                  f" {pct(t.get('patch_supergroup',0), n):>7s} {pct(t.get('outside_patch',0), n):>7s} {pct(unk, n):>7s}  {d['patch']}")

    if show_hours:
        print("\nBy interval")
        print(f"  {'from (UTC)':20s} {'aff':>5s} {'ptx':>5s} {'side':>7s} {'any':>7s}")
        for i in s["intervals"]:
            t = i.get("patched", {}).get("tx", {})
            n = sum(t.values())
            anyk = sum(t.get(c, 0) for c in ("patch_member", "patch_supergroup", "outside_patch"))
            print(f"  {i['from']:20s} {i['affiliations']:>5d} {n:>5d} {pct(t.get('patch_member',0), n):>7s} {pct(anyk, n):>7s}")

    print("\nHeadline")
    print(f"  patched transmissions whose speaker's side was known: {pct(s['patched']['tx'].get('patch_member', 0), ptx).strip()}")
    print(f"  the same, leaving out the top 5 speakers (likely dispatch): {pct(rest.get('patch_member', 0), nr).strip()}"
          f"  (the research's go-ahead bar: over 50%)")
PY
