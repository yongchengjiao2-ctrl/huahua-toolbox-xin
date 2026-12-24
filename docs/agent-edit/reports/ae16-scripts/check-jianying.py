# 用公开的 pyJianYingDraft 读回剪映草稿，核对蒙版条目和它自己生成的结构逐字段相同。用法 PYTHONPATH=<pyJianYingDraft> python3 check-jianying.py <草稿根目录> <草稿名>…
import json, sys
import pyJianYingDraft as d
from pyJianYingDraft.video_segment import Mask
T = {m.value.name: m.value for m in d.MaskType}
def same(a, b, at=""):
    assert a.keys() == b.keys(), f"{at} 字段不同：{a.keys() ^ b.keys()}"
    for k in a:
        if isinstance(a[k], dict): same(a[k], b[k], at + k + ".")
        else: assert a[k] == b[k] and isinstance(a[k], bool) == isinstance(b[k], bool), f"{at}{k}：{a[k]} ≠ {b[k]}"
for n in sys.argv[2:]:
    d.DraftFolder(sys.argv[1]).load_template(n)
    j = json.load(open(f"{sys.argv[1]}/{n}/draft_content.json")); ms, cs = j["materials"]["masks"], j["materials"]["common_mask"]
    refs = [r for t in j["tracks"] for s in t["segments"] for r in s["extra_material_refs"]]
    assert ms and len(ms) == len(cs)
    for a, c in zip(ms, cs):
        g = a["config"]; m = Mask(T[a["name"]], g["centerX"], g["centerY"], g["width"], g["height"], T[a["name"]].default_aspect_ratio, g["rotation"], g["invert"], g["feather"], g["roundCorner"]); m.global_id = a["id"]
        same(a, m.export_json()); same(c, m.export_common_json()); assert refs.count(a["id"]) == 1
    print("✓", n, "读取成功，蒙版", "、".join(x["name"] for x in ms))
