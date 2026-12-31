"""Per class, which fields its instances set (from tools/classdump output) and whether the given server Go names them.

usage: python tools/classdump_fields.py DUMP.txt SERVER_GO_FILE[,FILE..] [--sync]

  DUMP.txt  the output of: CLASSDUMP_FULL=1 python tools/go.py run ./tools/classdump CLASS 100000 > DUMP.txt
            (without CLASSDUMP_FULL the JSON is cut at 900 characters and such lines are skipped)
  SERVER_GO_FILE  the Go files of the class's server implementation (comma separated); a field counts as read when its
            name is a quoted literal there
Prints the instance count, then per field: instances where set (non-null, not a zero constant config var), read by the
server (yes/NO), a sample value. The base fields every node carries (plugs, flags, sync lists) are left out.
--sync: also the remote sync var ids (m_remoteSyncVars_Dynamic / m_remoteSyncVars_Prereqs lists of STUStatescriptRemoteSyncVar m_decl) with counts.
Needs: nothing but the two inputs.
"""
import json, re, sys, collections

BASE = {"m_isState", "m_remoteSyncVars_Dynamic", "m_assertIf", "m_isAction", "m_clientScope", "m_remoteSyncVars_Prereqs", "m_parentSubgraph", "m_exclusiveStateIndices",
        "m_abortPlug", "m_beginPlug", "m_onBeginPlug", "m_onEndPlug", "m_stateGroup", "m_subgraphPlug", "m_transitionPlug",
        "m_inPlug", "m_outPlug", "m_onAbortPlug", "m_onFinishedPlug"}


def is_set(v):
    if v is None or v == [] or v == {}:
        return False
    if isinstance(v, dict) and v.get("$") in ("STUConfigVarBool", "STUConfigVarInt", "STUConfigVarFloat") and not v.get("m_value"):
        return False
    return True


def main():
    if len(sys.argv) < 3 or sys.argv[1] in ("-h", "--help"):
        print(__doc__)
        sys.exit(2)
    dump, srcs = sys.argv[1], sys.argv[2].split(",")
    src = "".join(open(f, encoding="utf-8").read() for f in srcs)
    named = set(re.findall(r'"(m_[0-9A-Za-z_]+)"', src))
    cnt, sample, sync, n = collections.Counter(), {}, collections.Counter(), 0
    for line in open(dump, encoding="utf-8", errors="replace"):
        i = line.find("{")
        if i < 0:
            continue
        try:
            obj = json.JSONDecoder().raw_decode(line[i:])[0]
        except ValueError:
            continue
        n += 1
        for k, v in obj.items():
            if k in ("m_remoteSyncVars_Dynamic", "m_remoteSyncVars_Prereqs") and v:
                for s in v:
                    sync[(k, int(s.get("m_decl", "0x0"), 16) & 0xFFFFFFFF, s.get("m_bagType"))] += 1
            if k in BASE or not is_set(v):
                continue
            cnt[k] += 1
            sample.setdefault(k, json.dumps(v)[:110])
    print(f"{n} instances")
    keys = sorted(set(cnt) | (named - BASE & set(cnt)))
    for k in keys:
        print(f"{k:14} set {cnt[k]:4}  server {'yes' if k in named else 'NO '}  {sample.get(k, '')}")
    if "--sync" in sys.argv:
        for (k, var, mode), c in sorted(sync.items(), key=lambda x: -x[1])[:25]:
            print(f"sync {k} var {var} mode {mode}: {c}")


main()
