// 几段一起拖的落点：界面算的和引擎做的要一样。node apps/huahua-cut-ui/scripts/group-move.test.mjs
// 用例和 Go 的 TestGroupLanesMatchUI 共用 group_lanes.json。规则改了用 --write 重新生成（--write <文件> <几个> 可以另存一大批）
import assert from "node:assert/strict";
import { readFileSync, writeFileSync } from "node:fs";
import { groupMove, slotFor, targetAt } from "../src/editor/groupMove.ts";
const FILE = new URL("../../../services/core-engine/internal/cut/testdata/group_lanes.json", import.meta.url);

/** 松手后每条轨道上有哪些片段、起点多少；新轨道写成 new */
function land(c) {
  const g = groupMove(c.project, new Set(c.ids), c.anchor), plan = g.plan(c.delta, c.to);
  if (plan.why) return { why: true };
  if (!plan.put.size) return plan.deltaUs ? { tracks: c.project.tracks.map((t) => [t.id, t.clips.map((x) => [x.id, x.startUs + (plan.offsets.get(x.id) || 0)])]) } : { why: true };
  const rows = c.project.tracks.map((t) => {
    const clips = t.clips.filter((x) => !plan.put.has(x.id)).map((x) => [x.id, x.startUs + (plan.offsets.get(x.id) || 0)]);
    if (t.main && !t.free && t.clips.some((x) => plan.put.get(x.id) && plan.put.get(x.id).trackId !== t.id)) { let at = 0; for (const x of clips) { x[1] = at; at += t.clips.find((o) => o.id === x[0]).durationUs; } } // 主轨补位
    return [t.id, clips, t.main || !t.clips.some((x) => c.ids.includes(x.id))];
  });
  const all = c.project.tracks.flatMap((t) => t.clips), fresh = plan.fresh.map(() => ["new", [], true]);
  for (const x of all) { const to = plan.put.get(x.id); if (to) (to.trackId ? rows.find((r) => r[0] === to.trackId) : fresh[to.fresh])[1].push([x.id, to.startUs]); }
  // 整条拖走的，搬的是原来那条轨道
  plan.fresh.forEach((f, i) => { const r = rows.find((r) => r[0] === f.from); if (!r[1].length && !r[2]) fresh[i][0] = f.from; });
  plan.fresh.map((f, i) => [f.at, fresh[i]]).reverse().forEach(([at, r]) => rows.splice(at, 0, r));
  for (const r of rows) r[1].sort((a, b) => a[1] - b[1]);
  return { tracks: rows.filter((r) => r[1].length || r[2]).map((r) => r.slice(0, 2)) }; // 空了的原轨删掉
}

if (process.argv[2] === "--write") {
  let seed = 7;
  const rnd = (n) => ((seed = (seed * 1103515245 + 12345) & 0x7fffffff) >> 8) % n, pick = (l) => l[rnd(l.length)];
  const cases = [];
  while (cases.length < +(process.argv[4] || 120)) {
    let n = 0;
    const track = (kind, more = {}) => {
      const clips = []; let at = 0;
      for (let i = rnd(5) + (more.main ? 1 : 0); i > 0; i--) { if (!more.main || more.free) at += rnd(3) * 700_000; const durationUs = 300_001 + rnd(8) * 250_000; clips.push({ id: `c${n++}`, kind: kind === "audio" ? "audio" : "solid", startUs: at, durationUs }); at += durationUs; }
      return { id: `t${kind[0]}${n}_${rnd(1e6)}`, kind, name: "", clips, ...(rnd(12) ? {} : { locked: true }), ...more };
    };
    const tracks = [...Array(rnd(5))].map(() => track(pick(["video", "video", "text", "text", "sticker", "effect"])));
    tracks.push(track("video", { main: true, ...(rnd(2) ? { free: true } : {}) }), ...[...Array(rnd(6))].map(() => track("audio", rnd(2) ? pick([{ audioRole: "music" }, { audioRole: "sfx" }, { audioRole: "sfx", soundKind: "foley" }, { audioRole: "sfx", soundKind: "foley", muted: true }]) : {})));
    const clips = tracks.flatMap((t) => t.clips), kind = pick(tracks).kind;
    const ids = clips.filter(() => !rnd(3)).map((c) => c.id), near = tracks.filter((t) => t.kind === kind).flatMap((t) => t.clips).map((c) => c.id).filter((i) => ids.includes(i));
    if (ids.length < 2 || !near.length) continue;
    const t = pick(tracks.filter((t) => rnd(5) ? t.kind === kind : true)), how = rnd(4);
    cases.push({ project: { tracks }, ids, anchor: pick(near), delta: rnd(3) ? (rnd(60) - 30) * 100_000 : 0, to: how < 2 ? { trackId: t.id } : how === 2 ? { above: t.id } : { below: t.id } });
  }
  for (const c of cases) c.want = land(c);
  writeFileSync(process.argv[3] || FILE, "[\n" + cases.map((c) => JSON.stringify(c)).join(",\n") + "\n]\n");
}

const cases = JSON.parse(readFileSync(FILE, "utf8"));
for (const [i, c] of cases.entries()) {
  assert.deepEqual(land(c), c.want, `第 ${i} 个`);
  if (c.want.why) continue;
  for (const [id, clips] of c.want.tracks) for (let k = 1; k < clips.length; k++) { // 谁也不盖住谁
    const len = c.project.tracks.flatMap((t) => t.clips).find((x) => x.id === clips[k - 1][0]).durationUs;
    assert(clips[k - 1][1] + len <= clips[k][1], `第 ${i} 个 ${id} 重叠`);
  }
  assert.equal(c.want.tracks.flatMap((t) => t[1]).length, c.project.tracks.flatMap((t) => t.clips).length, `第 ${i} 个少了片段`);
}
// 鼠标指着哪里
const T = (id, kind, more) => ({ id, kind, name: "", clips: [], ...more }), tracks = [T("字", "text"), T("v2", "video"), T("v1", "video", { main: true }), T("a1", "audio"), T("a2", "audio")];
const rows = [[tracks[0], 27, 46], [tracks[1], 73, 56], [T("转", "transition"), 129, 26], [tracks[2], 155, 56], [tracks[3], 211, 46], [tracks[4], 257, 46]].map(([track, y, h]) => ({ track, y, h }));
const at = (home, y) => targetAt(rows, () => tracks[2], tracks.find((t) => t.id === home), y);
assert.deepEqual([at("v1", 180), at("v1", 153), at("v1", 140), at("v1", 125), at("v1", 100), at("v1", 75), at("v1", 40), at("v1", 10), at("v1", 240)], [{ trackId: "v1" }, { trackId: "v1" }, { above: "v1" }, { below: "v2" }, { trackId: "v2" }, { above: "v2" }, { above: "字" }, { above: "字" }, undefined]);
assert.deepEqual([at("v2", 205), at("a1", 280), at("a1", 320), at("a1", 100), at("a2", 215), at("字", 100)], [{ trackId: "v1" }, { trackId: "a2" }, { below: "a2" }, undefined, { above: "a1" }, { above: "v2" }]);
assert.deepEqual([slotFor(tracks, "video", 0), slotFor(tracks, "text", 2), slotFor(tracks, "audio", 0), slotFor(tracks, "effect", 5)], [1, 1, 3, 2]);
console.log(`落点 ${cases.length} 个用例一致`);
