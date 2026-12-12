const form = document.querySelector("form");
const input = document.querySelector("#code");
const status = document.querySelector("#status");
const button = document.querySelector("button");

form.addEventListener("submit", async (event) => {
  event.preventDefault();
  const match = /^(\d{1,5})-([A-Za-z0-9_-]{32})$/.exec(input.value.trim());
  if (!match || Number(match[1]) < 1 || Number(match[1]) > 65535) {
    status.textContent = "请粘贴 AsrTools 当前显示的连接码。";
    return;
  }
  button.disabled = true;
  status.textContent = "正在连接本机 AsrTools…";
  try {
    const cookies = await chrome.cookies.getAll({ url: "https://www.tiktok.com/" });
    if (!cookies.some(({ name, value }) => ["sessionid", "sessionid_ss"].includes(name) && value)) {
      status.textContent = "这个 Chrome 窗口尚未登录 TikTok。请登录后重试。";
      return;
    }
    const response = await fetch("http://127.0.0.1:" + match[1] + "/pair/" + match[2], {
      method: "POST",
      headers: { "Content-Type": "text/plain;charset=UTF-8" },
      body: JSON.stringify(cookies),
      cache: "no-store",
      redirect: "error",
      credentials: "omit",
      targetAddressSpace: "loopback",
      signal: AbortSignal.timeout(30000)
    });
    status.textContent = await response.text();
    if (response.ok) input.value = "";
  } catch {
    status.textContent = "未连上 AsrTools。请重新开始任务并复制新的连接码。";
  } finally {
    button.disabled = false;
  }
});
