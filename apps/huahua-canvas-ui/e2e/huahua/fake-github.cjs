// HC-14 走查用的假 GitHub：一个 HTTPS 代理（CONNECT），把 api.github.com / raw.githubusercontent.com / codeload.github.com 的请求
// 在本机应答，其他域名一律拒绝。容器没有外网也能走完「从 GitHub 安装 / 同步技能」。
// 1) 先生成证书： node fake-github.cjs certs <目录>
// 2) 起 core-engine 时带上： HTTPS_PROXY=http://127.0.0.1:18798 SSL_CERT_FILE=<目录>/cert.pem （引擎子进程会继承）
// 3) 跑 e2e 时带上 HC14_GITHUB_CERTS=<目录>，脚本会自己起停这个代理。
const { execFileSync } = require("node:child_process");
const fs = require("node:fs");
const http = require("node:http");
const https = require("node:https");
const os = require("node:os");
const path = require("node:path");

const PORT = 18798;

function makeCerts(dir) {
    fs.mkdirSync(dir, { recursive: true });
    execFileSync("openssl", ["req", "-x509", "-newkey", "rsa:2048", "-nodes", "-days", "30", "-subj", "/CN=huahua-e2e-github", "-addext", "subjectAltName=DNS:github.com,DNS:*.github.com,DNS:*.githubusercontent.com", "-keyout", path.join(dir, "key.pem"), "-out", path.join(dir, "cert.pem")], { stdio: "ignore" });
}

/** 仓库 huahua-e2e/skills：两个技能；version 变化代表仓库有了新提交。huahua-e2e/evil 会把请求重定向到本机。 */
function startFakeGitHub(dir) {
    const state = { version: 1, requests: [], evilHits: 0 };
    const sha = () => String(state.version).repeat(40);
    const files = () => ({
        "README.md": "# demo\n",
        "skills/poster/SKILL.md": `---\nname: 海报排版 e2e\ndescription: 走查用的海报排版技能，第 ${state.version} 版。\n---\n\n# 海报排版\n\n第 ${state.version} 版正文。\n`,
        "skills/poster/references/layout.md": "# 版式参考\n\n留白三分之一。\n",
        "skills/story/SKILL.md": "---\nname: 故事梗概 e2e\ndescription: 走查用。\n---\n\n# 故事梗概\n",
    });
    const site = https.createServer({ key: fs.readFileSync(path.join(dir, "key.pem")), cert: fs.readFileSync(path.join(dir, "cert.pem")) }, (req, res) => {
        const host = String(req.headers.host).split(":")[0];
        const url = decodeURIComponent(req.url.split("?")[0]);
        state.requests.push(`${host}${url}`);
        const json = (value, status = 200) => { res.writeHead(status, { "content-type": "application/json" }); res.end(JSON.stringify(value)); };
        if (url.startsWith("/repos/huahua-e2e/evil")) { res.writeHead(302, { location: `http://127.0.0.1:${PORT}/internal-secret` }); return res.end(); }
        const repo = "/repos/huahua-e2e/skills";
        if (host === "api.github.com") {
            if (url === repo) return json({ default_branch: "main" });
            if (url === `${repo}/commits/main`) return json({ sha: sha() });
            if (url.startsWith(`${repo}/git/trees/`)) return json({ truncated: false, tree: Object.entries(files()).map(([p, body]) => ({ path: p, type: "blob", mode: "100644", size: Buffer.byteLength(body) })) });
        }
        if (host === "codeload.github.com" && url.startsWith("/huahua-e2e/skills/zip/")) {
            const root = fs.mkdtempSync(path.join(os.tmpdir(), "hc14-zip-"));
            for (const [name, body] of Object.entries(files())) {
                fs.mkdirSync(path.dirname(path.join(root, "skills-main", name)), { recursive: true });
                fs.writeFileSync(path.join(root, "skills-main", name), body);
            }
            execFileSync("zip", ["-qr", "repo.zip", "skills-main"], { cwd: root });
            const body = fs.readFileSync(path.join(root, "repo.zip"));
            fs.rmSync(root, { recursive: true, force: true });
            res.writeHead(200, { "content-type": "application/zip" });
            return res.end(body);
        }
        if (host === "raw.githubusercontent.com") {
            const body = files()[url.split("/").slice(4).join("/")];
            if (body) { res.writeHead(200, { "content-type": "text/plain" }); return res.end(body); }
        }
        return json({ message: "Not Found" }, 404);
    });
    const proxy = http.createServer((req, res) => {
        if (req.url.includes("internal-secret")) state.evilHits += 1;
        res.writeHead(502);
        res.end();
    });
    proxy.on("connect", (req, socket) => {
        const host = req.url.split(":")[0];
        socket.on("error", () => {});
        if (!/(^|\.)github\.com$|\.githubusercontent\.com$/.test(host)) return void socket.end("HTTP/1.1 403 Forbidden\r\n\r\n");
        socket.write("HTTP/1.1 200 OK\r\n\r\n");
        site.emit("connection", socket);
    });
    proxy.listen(PORT, "127.0.0.1");
    return { state, close: () => { proxy.close(); proxy.closeAllConnections?.(); } };
}

module.exports = { makeCerts, startFakeGitHub };
if (require.main === module && process.argv[2] === "certs") makeCerts(process.argv[3]);
