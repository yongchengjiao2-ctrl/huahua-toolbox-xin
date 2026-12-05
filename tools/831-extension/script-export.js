(function (scope) {
  "use strict";
  function lines(result, filename) {
    const items = result?.stats?.oversizedUnits || [];
    return [`超过 ${result?.stats?.maximumCount || 1500} 字的小节汇总`, `剧本：${filename || "未命名"}`, `共 ${items.length} 个小节`, "",
      ...items.map(item => `${item.title}：${item.wordCount} 字${result?.stats?.preserveChapters ? "（保留整章，不拆分）" : ` → 拆为 ${item.parts} 章`}`)];
  }
  function filename(name, extension, maximumCount = 1500) {
    return `${String(name || "剧本").replace(/\.[^.]+$/, "").replace(/[<>:"/\\|?*\x00-\x1f]/g, "_").slice(0, 90)}_超过${maximumCount}字小节.${extension}`;
  }
  async function save(blob, name) {
    if (scope.chrome?.webview) {
      const data = await new Promise((resolve, reject) => {
        const reader = new FileReader(); reader.onload = () => resolve(reader.result.split(",")[1]); reader.onerror = () => reject(reader.error); reader.readAsDataURL(blob);
      });
      const id = `${Date.now()}-${Math.random()}`;
      return new Promise((resolve, reject) => {
        const receive = event => {
          const message = event.data;
          if (message?.type !== "HUHUA_SCRIPT_EXPORT_RESULT" || message.id !== id) return;
          scope.chrome.webview.removeEventListener("message", receive);
          if (message.error) reject(new Error(message.error)); else resolve(!message.cancelled);
        };
        scope.chrome.webview.addEventListener("message", receive);
        scope.chrome.webview.postMessage({ type: "HUHUA_SCRIPT_EXPORT", id, name, data });
      });
    }
    if (scope.showSaveFilePicker) {
      try { const handle = await scope.showSaveFilePicker({ suggestedName: name }); const writer = await handle.createWritable(); await writer.write(blob); await writer.close(); return true; }
      catch (error) { if (error.name === "AbortError") return false; throw error; }
    }
    const url = URL.createObjectURL(blob), anchor = document.createElement("a");
    anchor.href = url; anchor.download = name; anchor.click(); setTimeout(() => URL.revokeObjectURL(url), 30000); return true;
  }
  async function exportReport(result, name, kind) {
    const text = lines(result, name);
    if (kind === "txt") return save(new Blob(["\ufeff", text.join("\r\n")], { type: "text/plain;charset=utf-8" }), filename(name, "txt", result?.stats?.maximumCount));
    const canvas = document.createElement("canvas"), ctx = canvas.getContext("2d");
    canvas.width = 1100; ctx.font = "22px 'Microsoft YaHei', sans-serif";
    const wrapped = [];
    for (const line of text) {
      let current = "";
      for (const ch of line) { if (ctx.measureText(current + ch).width > 1000) { wrapped.push(current); current = ""; } current += ch; }
      wrapped.push(current);
    }
    const height = 76 + wrapped.length * 36;
    if (height > 30000) throw new Error("条目过多，长图超出尺寸限制，请使用“导出清单”。");
    canvas.height = height;
    ctx.fillStyle = "#fffaf0"; ctx.fillRect(0, 0, canvas.width, height);
    ctx.fillStyle = "#513900"; ctx.font = "22px 'Microsoft YaHei', sans-serif";
    wrapped.forEach((line, index) => ctx.fillText(line, 40, 48 + index * 36));
    const blob = await new Promise(resolve => canvas.toBlob(resolve, "image/png"));
    if (!blob) throw new Error("图片生成失败，请导出文字清单。");
    return save(blob, filename(name, "png", result?.stats?.maximumCount));
  }
  scope.HuahuaScriptExport = { lines, filename, exportReport };
})(globalThis);
