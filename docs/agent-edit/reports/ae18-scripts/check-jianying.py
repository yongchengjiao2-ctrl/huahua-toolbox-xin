# 用公开的 pyJianYingDraft 读回草稿，核对特效轨、滤镜轨和它自己生成的结构逐字段相同。用法 PYTHONPATH=<pyJianYingDraft> python3 check-jianying.py <输出目录>
import json, sys
import pyJianYingDraft as d
from pyJianYingDraft import EffectSegment, FilterSegment, FilterType, VideoSceneEffectType, Timerange
O, N = sys.argv[1], "特效草稿"
d.DraftFolder(O).load_template(N)
j = json.load(open(f"{O}/{N}/draft_content.json")); M = j["materials"]
def same(a, b, at, skip=()):
    assert a.keys() == b.keys(), f"{at} 字段不同：{a.keys() ^ b.keys()}"
    for k in a:
        if k in skip: continue
        assert a[k] == b[k], f"{at}.{k}：{a[k]} ≠ {b[k]}"
T = {t["type"]: [] for t in j["tracks"]}
for t in j["tracks"]: T[t["type"]].append(t)
want = {("effect", "马赛克"): (0, 0.7), ("filter", "默片"): (1000000, 0.6), ("effect", "噪点"): (4000000, None)}
got = {}
for kind, pool in (("effect", "video_effects"), ("filter", "effects")):
    for t in T.get(kind, []):
        for s in t["segments"]:
            m = next(x for x in M[pool] if x["id"] == s["material_id"]); got[(kind, m["name"])] = s["target_timerange"]["start"]
            tr = Timerange(s["target_timerange"]["start"], s["target_timerange"]["duration"])
            if kind == "effect":
                e = EffectSegment(next(x for x in VideoSceneEffectType if x.value.name == m["name"]), tr); ref = e.effect_inst.export_json()
                same(m, ref, "特效素材", ("id", "adjust_params")); assert [p["name"] for p in m["adjust_params"]] == [p["name"] for p in ref["adjust_params"]]
            else:
                e = FilterSegment(next(x for x in FilterType if x.value.name == m["name"]), tr, m["value"]); same(m, e.material.export_json(), "滤镜素材", ("id",))
            seg = dict(s); seg.pop("render_index"); same(seg, e.export_json(), "片段", ("id", "material_id"))
assert {k: v[0] for k, v in want.items()} == got, got
refs = [r for s in T["video"][0]["segments"] for r in s["extra_material_refs"]]
names = {m["name"] for k in ("video_effects", "effects") for m in M[k] if m["id"] in refs}
assert names == {"暗角", "暖食"}, names
print("✓ 特效轨、滤镜轨能读回，结构相同；片段特效：", "、".join(sorted(names)))
