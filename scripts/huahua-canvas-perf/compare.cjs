// HC-25 批量对比：两边交替测量（同一时刻只测一边），每项取中位数，输出 JSON 和 Markdown 表格。
// 用法：node compare.cjs run  <输出目录> [规模=轮数,...]   默认 100=3,500=5,1000=3；已有结果的轮次自动跳过，可断点续跑
//       node compare.cjs table <输出目录>
const { execFileSync } = require("node:child_process");
const fs = require("node:fs");
const path = require("node:path");
const { median } = require("./lib.cjs");

const [command, dir, plan = "100=3,500=5,1000=3"] = process.argv.slice(2);
if (!["run", "table"].includes(command) || !dir) {
    console.error("用法：node compare.cjs run|table <输出目录> [规模=轮数,...]");
    process.exit(2);
}
const runs = path.join(dir, "runs");
fs.mkdirSync(runs, { recursive: true });

if (command === "run") {
    const items = plan.split(",").map((part) => part.split("=").map(Number));
    const most = Math.max(...items.map(([, rounds]) => rounds));
    for (let round = 1; round <= most; round++) {
        for (const [size, rounds] of items) {
            if (round > rounds) continue;
            // 每轮交换先后顺序，抵消机器状态随时间的漂移
            const order = round % 2 ? ["huahua", "upstream"] : ["upstream", "huahua"];
            for (const side of order) {
                const file = path.join(runs, `${size}-${side}-${round}.json`);
                if (fs.existsSync(file)) continue;
                for (let attempt = 1; ; attempt++) {
                    try {
                        execFileSync(process.execPath, [path.join(__dirname, "bench.cjs"), side, String(size), file], { stdio: ["ignore", "ignore", "pipe"], timeout: 180_000 });
                        break;
                    } catch (error) {
                        // 失败原样记下来，不能悄悄丢掉
                        fs.appendFileSync(path.join(dir, "failures.log"), `${new Date().toISOString()} ${size} ${side} 第${round}轮 第${attempt}次：${String(error.stderr || error.message).slice(0, 600)}\n`);
                        if (attempt === 2) break;
                    }
                }
                console.log(new Date().toISOString().slice(11, 19), size, side, round, fs.existsSync(file) ? "完成" : "失败");
            }
        }
    }
}

const ROWS = [
    ["首次打开：节点出现（ms）", (r) => r.openCold],
    ["首次打开：主线程阻塞（ms）", (r) => r.openColdBlocked],
    ["画布数据请求（ms）", (r) => r.docLoadMs],
    ["刷新打开：节点出现（ms）", (r) => r.openWarm],
    ["刷新打开：节点全部挂载（ms）", (r) => r.openWarmSettled],
    ...[["panOverview", "平移（全图）"], ["zoomOverview", "缩放（全图）"], ["panWork", "平移（25%）"], ["zoomWork", "缩放（25%）"], ["dragNode", "拖动一个节点"], ["boxSelect", "框选"], ["dragAll", "全选后拖动"]].flatMap(([key, label]) => [
        [`${label}：帧率`, (r) => r[key]?.fps, "higher"],
        [`${label}：主线程占用（ms）`, (r) => r[key]?.cpuMs],
        [`${label}：最长一帧（ms）`, (r) => r[key]?.max],
    ]),
    ["全选响应（ms）", (r) => r.selectAllMs],
    ["撤销响应（ms）", (r) => r.undoMs],
    ["移动 1 个节点：自动保存请求（ms）", (r) => r.save?.requestMs],
    ["移动 1 个节点：请求体积（字节）", (r) => r.save?.bytes],
    ["移动全部节点：自动保存请求（ms）", (r) => r.saveAll?.requestMs],
    ["移动全部节点：请求体积（字节）", (r) => r.saveAll?.bytes],
    ["页面内存（MB，回收后）", (r) => r.heapMB],
    ["DOM 节点数", (r) => r.domNodes],
];
const all = fs.readdirSync(runs).filter((f) => f.endsWith(".json")).map((f) => JSON.parse(fs.readFileSync(path.join(runs, f), "utf8")));
const sizes = [...new Set(all.map((r) => r.size))].sort((a, b) => a - b);
let md = "";
for (const size of sizes) {
    const pick = (side) => all.filter((r) => r.size === size && r.side === side);
    const [hh, up] = [pick("huahua"), pick("upstream")];
    md += `\n### ${size} 节点（花花 ${hh.length} 轮，上游 ${up.length} 轮，取中位数）\n\n| 项目 | 花花（最小～最大） | 上游（最小～最大） | 花花相对上游 |\n| --- | --- | --- | --- |\n`;
    for (const [label, get, better] of ROWS) {
        const cell = (list) => {
            const values = list.map(get).filter((v) => typeof v === "number");
            return [median(values), values.length ? `${median(values)}（${Math.min(...values)}～${Math.max(...values)}）` : "-"];
        };
        const [a, at] = cell(hh);
        const [b, bt] = cell(up);
        const diff = a == null || !b ? "-" : `${a >= b ? "+" : ""}${(((a - b) / b) * 100).toFixed(1)}%${better ? "（越高越好）" : ""}`;
        md += `| ${label} | ${at} | ${bt} | ${diff} |\n`;
    }
    const starts = [...new Set([...hh, ...up].map((r) => `${r.workStart}（挂载 ${r.mountedWork}）`))];
    md += `\n25% 视角起点：${starts.join("；")}${starts.length === 1 ? "，两边每轮一致" : "，**不一致**"}\n`;
    const errors = [...hh, ...up].flatMap((r) => r.errors.map((e) => `${r.side}：${e}`));
    md += `\n页面脚本错误：${errors.length ? errors.join("；") : "无"}\n`;
}
fs.writeFileSync(path.join(dir, "table.md"), md.trimStart());
console.log(`已写入 ${path.join(dir, "table.md")}（${all.length} 次测量）`);
