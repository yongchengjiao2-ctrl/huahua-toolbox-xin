(() => {
  const $=id=>document.getElementById(id), core=globalThis.HuahuaAnalysis;
  let scan=null,busy=false,stop=false,tabId=null;
  const status=text=>$('analysisStatus').textContent=text;
  function controls(){ $('scanAnalysis').disabled=busy;for(const id of ['startNextFiveAnalysis','startAnalysis'])$(id).disabled=busy||!scan?.promptReady; $('cancelAnalysis').hidden=!busy; }
  function render(value){
    if(value.url)scan=value;else if(scan)scan={...scan,chapters:value.chapters};
    $('analysisPage').textContent=scan?.url||'';
    const rows=value.chapters||[];$('analysisSummary').textContent=`共${rows.length}章；成功${rows.filter(c=>c.state==='success').length}，排队/分析中${rows.filter(c=>['running','queued'].includes(c.state)).length}，失败${rows.filter(c=>c.state==='failed').length}。每批最多5章。`;
    $('analysisList').replaceChildren();$('analysisList').hidden=!rows.length;
    for(const c of rows){const row=document.createElement('div');row.className='analysis-row';row.textContent=c.title+' · '+c.status;$('analysisList').appendChild(row);}controls();
  }
  async function call(operation,payload={}) {const results=await chrome.scripting.executeScript({target:{tabId},world:'MAIN',func:core.pageAction,args:[{operation,payload}]});if(!results?.[0]?.result)throw new Error('无法读取当前剧本页');return results[0].result;}
  async function connect(){
    const source=Number(new URLSearchParams(location.search).get('sourceTab'));
    let tab;if(source)tab=await chrome.tabs.get(source);else {const tabs=await chrome.tabs.query({url:['https://*.831xz.com/*','https://831xz.com/*']});tab=tabs.find(t=>t.active);if(!tab&&tabs.length===1)tab=tabs[0];}
    if(!tab||!/^https:\/\/(?:[\w-]+\.)?831xz\.com\/video-generation\/\d+\/script-info\/?(?:[?#].*)?$/.test(tab.url))throw new Error('请在当前831页面打开需要处理的剧本信息页。');tabId=tab.id;
    render(await call('scan'));if(!scan.promptReady)status('请在网页选择剧本分析提示词、文本模型和供应商，再扫描。');else status('已就绪：'+scan.promptTitle+' / '+scan.modelTitle+' / '+scan.supplierTitle);
  }
  $('tabAnalysis').addEventListener('click',async()=>{if(busy)return;for(const id of ['sectionEpisode','sectionScript','sectionAssetUpload'])$(id).style.display='none';$('sectionAnalysis').style.display='block';document.querySelector('.path-card').style.display='none';try{await connect();}catch(e){scan=null;status(e.message);controls();}});
  $('scanAnalysis').addEventListener('click',async()=>{if(busy)return;busy=true;controls();try{await connect();}catch(e){scan=null;status(e.message);}finally{busy=false;controls();}});
  for(const [id,mode] of [['startNextFiveAnalysis','next-five'],['startAnalysis','all']])$(id).addEventListener('click',async()=>{
    if(busy||document.querySelector('#cancelScriptUpload')?.hidden===false)return;
    busy=true;stop=false;controls();
    try{await connect();if(!scan.promptReady)throw new Error('请先完成网页上的提示词、模型和供应商选择。');const session={...scan};status('按每批5章分析，已完成的章节会跳过。');
      const result=await core.runBatches({scan:session,call,mode,cancelled:()=>stop,onUpdate:render});
      render(await call('status',session));status(`${result.cancelled?'已停止':'本次完成'}：提交${result.submitted}章，失败${result.failures.length}章${result.failures.length?'（'+result.failures.join('、')+'）':''}。${mode==='next-five'?'可继续点击分析接下来5章。':''}`);
    }catch(e){status('已停止：'+e.message);}finally{busy=false;controls();}
  });
  $('cancelAnalysis').addEventListener('click',()=>{stop=true;status('当前批完成后停止，不再提交下一批。');});controls();
})();

(function () {
  "use strict";

  const card = document.querySelector("#characterReviewCard");
  if (!card) return;

  const summaryEl = document.querySelector("#characterReviewSummary");
  const listEl = document.querySelector("#characterReviewList");
  const statusEl = document.querySelector("#characterReviewStatus");
  const scanBtn = document.querySelector("#scanCharacterReview");
  const startBtn = document.querySelector("#startCharacterReview");

  let lastCharacters = [];
  let characterTabId = null;
  let running = false;

  const sleep = (ms) => new Promise((resolve) => setTimeout(resolve, ms));

  function setReviewStatus(text, kind = "") {
    statusEl.textContent = text;
    statusEl.className = `segment-status ${kind}`.trim();
  }

  function setReviewBusy(busy) {
    running = busy;
    scanBtn.disabled = busy;
    startBtn.disabled = busy || !lastCharacters.length;
  }

  async function findCharacterManageTab() {
    const sourceTabId = Number(new URLSearchParams(location.search).get("sourceTab")) || 0;
    if (sourceTabId) {
      try {
        const source = await chrome.tabs.get(sourceTabId);
        if (/831xz\.com\/video-generation\/\d+\/character-manage/.test(source.url || "")) return source;
      } catch (_) {}
    }
    const tabs = await chrome.tabs.query({
      url: ["*://*.831xz.com/video-generation/*/character-manage*", "*://831xz.com/video-generation/*/character-manage*"]
    });
    if (!tabs.length) throw new Error("没有找到角色管理页面，请先打开 831 的角色管理页面。");
    return tabs[0];
  }

  async function runCharacterAction(tabId, operation, payload = {}) {
    const results = await chrome.scripting.executeScript({
      target: { tabId },
      func: async ({ operation, payload }) => {
        const sleep = (ms) => new Promise((resolve) => setTimeout(resolve, ms));
        const text = (el) => String(el?.innerText || el?.textContent || el?.value || "").replace(/\s+/g, " ").trim();
        const visible = (el) => {
          if (!el || el.hidden || el.closest("[hidden]")) return false;
          const style = getComputedStyle(el);
          const rect = el.getBoundingClientRect();
          return style.display !== "none" && style.visibility !== "hidden" && style.opacity !== "0" && rect.width > 2 && rect.height > 2;
        };
        const click = (el) => {
          const rect = el.getBoundingClientRect();
          el.dispatchEvent(new MouseEvent("mousedown", { bubbles: true, clientX: rect.left + rect.width / 2, clientY: rect.top + rect.height / 2 }));
          el.dispatchEvent(new MouseEvent("mouseup", { bubbles: true, clientX: rect.left + rect.width / 2, clientY: rect.top + rect.height / 2 }));
          el.click();
        };
        const cleanName = (value) => {
          const ignored = /上传|改图|已审核|提交审核|创建新造型|新增角色|一键生成|搜索|输入角色名称回车|角色管理|保存文件夹|请选择|充值|剩余金额|历史记录|教程|版权登记|价格说明/;
          const hashLike = /^[a-f0-9]{10,}$/i;
          const lines = String(value || "")
            .split(/\r?\n/)
            .map((line) => line.replace(/\s+/g, " ").trim())
            .filter(Boolean)
            .filter((line) => !ignored.test(line))
            .filter((line) => !hashLike.test(line.replace(/\.\.\.$/, "")));
          const first = lines.find((line) => line.length <= 30 && !/[：:]/.test(line));
          return (first || "")
            .replace(/上传|改图|已审核|提交审核/g, " ")
            .replace(/\s+/g, " ")
            .trim();
        };

        function rightAreaItems() {
          const minLeft = window.innerWidth * 0.72;
          const items = Array.from(document.querySelectorAll("li, div"))
            .filter(visible)
            .map((el) => {
              const rect = el.getBoundingClientRect();
              const imgCount = el.querySelectorAll("img").length;
              const raw = el.innerText || el.textContent || "";
              return { el, rect, imgCount, name: cleanName(raw) };
            })
            .filter((item) => item.rect.left >= minLeft && item.rect.width >= 70 && item.rect.width <= 360 && item.rect.height >= 26 && item.rect.height <= 120)
            // 人物列表项一定带人物缩略图。只含文字的顶部按钮（例如“充值”）不能进入审核队列。
            .filter((item) => item.imgCount > 0)
            .filter((item) => item.name && item.name.length <= 30 && !/[：:]/.test(item.name) && !/角色管理|保存文件夹|请选择|搜索/.test(item.name));
          const seen = new Set();
          return items.filter((item) => {
            const key = item.name;
            if (seen.has(key)) return false;
            seen.add(key);
            return true;
          });
        }

        function snapshot() {
          const characters = rightAreaItems().map((item, index) => ({
            index,
            name: item.name,
            top: Math.round(item.rect.top)
          }));
          return { url: location.href, characters };
        }

        function scrollRightList() {
          const minLeft = window.innerWidth * 0.82;
          const scrollers = Array.from(document.querySelectorAll("div, aside, section"))
            .filter(visible)
            .map((el) => ({ el, rect: el.getBoundingClientRect() }))
            .filter((item) => item.rect.left >= minLeft && item.rect.height > 220 && item.el.scrollHeight > item.el.clientHeight + 20)
            .sort((a, b) => (b.el.scrollHeight - b.el.clientHeight) - (a.el.scrollHeight - a.el.clientHeight));
          const target = scrollers[0]?.el || document.scrollingElement;
          if (!target) return false;
          const before = target.scrollTop;
          target.scrollTop = before + Math.max(180, Math.floor(target.clientHeight * 0.72));
          return target.scrollTop > before;
        }

        function findCharacterItem(name, index) {
          const items = rightAreaItems();
          if (name) {
            const exact = items.find((item) => item.name === name);
            if (exact) return exact.el;
          }
          return items[index]?.el || null;
        }

        async function clickConfirmIfAny() {
          for (let i = 0; i < 40; i += 1) {
            await sleep(120);
            const confirm = Array.from(document.querySelectorAll("button, a, [role=button]"))
              .find((btn) => visible(btn) && /^(确定|确认|提交|知道了)$/.test(text(btn)));
            if (confirm) {
              click(confirm);
              await sleep(400);
              return true;
            }
          }
          return false;
        }

        function cardForButton(button) {
          const rightLimit = window.innerWidth * 0.82;
          let node = button.parentElement;
          while (node && node !== document.body) {
            const rect = node.getBoundingClientRect();
            if (rect.left > 180 && rect.left < rightLimit && rect.width >= 180 && rect.width <= 520 && rect.height >= 160 && rect.height <= 520) {
              const controls = Array.from(node.querySelectorAll("button, a, [role=button]")).filter(visible);
              if (controls.includes(button) && controls.some((el) => /上传|改图|已审核|提交审核/.test(text(el)))) return node;
            }
            node = node.parentElement;
          }
          return null;
        }

        function hasUsableImage(card) {
          if (!card) return false;
          return Array.from(card.querySelectorAll("img")).some((img) => {
            if (!visible(img)) return false;
            const rect = img.getBoundingClientRect();
            const width = img.naturalWidth || rect.width;
            const height = img.naturalHeight || rect.height;
            return img.complete && width >= 80 && height >= 80 && rect.width >= 80 && rect.height >= 80;
          });
        }

        function centerSubmitButtons() {
          const rightLimit = window.innerWidth * 0.82;
          return Array.from(document.querySelectorAll("button, a, [role=button]"))
            .filter(visible)
            .filter((el) => !el.disabled && el.getAttribute("aria-disabled") !== "true")
            .map((el) => ({ el, card: cardForButton(el), rect: el.getBoundingClientRect(), label: text(el) }))
            .filter((item) => item.rect.left > 180 && item.rect.left < rightLimit && /提交审核/.test(item.label))
            .sort((a, b) => (a.rect.top - b.rect.top) || (a.rect.left - b.rect.left));
        }

        async function reviewCurrentCenter() {
          let submitted = 0;
          let skippedNoImage = 0;
          const buttons = centerSubmitButtons();
          for (const item of buttons) {
            // 空白占位卡没有有效图片：直接跳过，不点击、不等待弹窗，也不算失败。
            if (!hasUsableImage(item.card)) {
              skippedNoImage += 1;
              continue;
            }
            item.el.scrollIntoView({ block: "center", inline: "center" });
            await sleep(180);
            click(item.el);
            submitted += 1;
            await clickConfirmIfAny();
            await sleep(700);
          }
          return { submitted, skippedNoImage };
        }

        if (!/\/video-generation\/\d+\/character-manage/.test(location.pathname)) {
          throw new Error("当前不是角色管理页面。");
        }
        if (operation === "scan") return snapshot();
        if (operation === "scroll") {
          const moved = scrollRightList();
          await sleep(600);
          return { ...snapshot(), moved };
        }
        if (operation !== "review") throw new Error("未知操作。");

        const item = findCharacterItem(payload.name, payload.index);
        if (!item) throw new Error("找不到人物：" + (payload.name || payload.index));
        item.scrollIntoView({ block: "center" });
        await sleep(250);
        click(item);
        await sleep(900);
        const result = await reviewCurrentCenter();
        return { ...snapshot(), result };
      },
      args: [{ operation, payload }]
    });
    const first = results?.[0];
    if (!first) throw new Error("无法连接角色管理页面。");
    return first.result;
  }

  function renderCharacters(scan) {
    lastCharacters = scan.characters || [];
    summaryEl.textContent = `已识别 ${lastCharacters.length} 个人物。`;
    listEl.hidden = !lastCharacters.length;
    listEl.innerHTML = "";
    lastCharacters.forEach((item) => {
      const row = document.createElement("div");
      row.className = "segment-row";
      row.dataset.name = item.name;
      const name = document.createElement("span");
      name.textContent = item.name;
      const state = document.createElement("span");
      state.className = "segment-state";
      state.textContent = "待审核";
      row.append(name, state);
      listEl.appendChild(row);
    });
    startBtn.disabled = running || !lastCharacters.length;
  }

  function markCharacter(name, state, stateText) {
    const row = Array.from(listEl.querySelectorAll(".segment-row")).find((el) => el.dataset.name === name);
    if (!row) return;
    row.className = `segment-row ${state}`.trim();
    const status = row.querySelector(".segment-state");
    if (status) status.textContent = stateText;
    row.scrollIntoView({ block: "nearest" });
  }

  scanBtn.addEventListener("click", async () => {
    if (running) return;
    scanBtn.disabled = true;
    setReviewStatus("正在识别右侧人物列表…");
    try {
      const tab = await findCharacterManageTab();
      characterTabId = tab.id;
      const scan = await runCharacterAction(characterTabId, "scan");
      renderCharacters(scan);
      setReviewStatus(lastCharacters.length ? "识别完成，可以开始一键审核人物。" : "未识别到人物，请确认右侧人物列表已展开。", lastCharacters.length ? "success" : "error");
    } catch (error) {
      lastCharacters = [];
      startBtn.disabled = true;
      setReviewStatus(error?.message || String(error), "error");
    } finally {
      scanBtn.disabled = false;
    }
  });

  startBtn.addEventListener("click", async () => {
    if (running) return;
    setReviewBusy(true);
    try {
      const tab = await findCharacterManageTab();
      characterTabId = tab.id;
      let scan = await runCharacterAction(characterTabId, "scan");
      renderCharacters(scan);
      if (!lastCharacters.length) throw new Error("未识别到人物，请先进入角色管理页面。");
      let submittedTotal = 0;
      const processed = new Set();
      let noNewRounds = 0;
      while (noNewRounds < 3) {
        scan = await runCharacterAction(characterTabId, "scan");
        const visibleItems = scan.characters || [];
        for (const item of visibleItems) {
          if (!listEl.querySelector(`[data-name="${CSS.escape(item.name)}"]`)) {
            lastCharacters.push(item);
            const row = document.createElement("div");
            row.className = "segment-row";
            row.dataset.name = item.name;
            const name = document.createElement("span");
            name.textContent = item.name;
            const state = document.createElement("span");
            state.className = "segment-state";
            state.textContent = "待审核";
            row.append(name, state);
            listEl.appendChild(row);
          }
        }
        const todo = visibleItems.filter((item) => !processed.has(item.name));
        if (!todo.length) {
          const moved = await runCharacterAction(characterTabId, "scroll");
          noNewRounds += moved?.moved ? 1 : 3;
          continue;
        }
        noNewRounds = 0;
        for (const item of todo) {
          processed.add(item.name);
          markCharacter(item.name, "running", "审核中");
          setReviewStatus(`正在审核 ${item.name}（已处理 ${processed.size} 个）…`);
          try {
            const result = await runCharacterAction(characterTabId, "review", { name: item.name, index: item.index });
            const submitted = Number(result?.result?.submitted || 0);
            const skippedNoImage = Number(result?.result?.skippedNoImage || 0);
            submittedTotal += submitted;
            markCharacter(item.name, "success", skippedNoImage
              ? `完成：提交 ${submitted}，无图跳过 ${skippedNoImage}`
              : `完成：提交 ${submitted}`);
          } catch (error) {
            markCharacter(item.name, "failed", "失败");
            setReviewStatus(`${item.name} 失败：${error?.message || String(error)}`, "error");
            await sleep(900);
          }
        }
        await runCharacterAction(characterTabId, "scroll");
      }
      scan = await runCharacterAction(characterTabId, "scan");
      summaryEl.textContent = `本次处理 ${processed.size} 个人物，共点击提交审核 ${submittedTotal} 次。`;
      setReviewStatus(`一键审核人物完成，共处理 ${processed.size} 个人物，点击提交审核 ${submittedTotal} 次。`, "success");
    } catch (error) {
      setReviewStatus(error?.message || String(error), "error");
    } finally {
      setReviewBusy(false);
    }
  });
})();

(function () {
  "use strict";

  const card = document.querySelector("#segmentOneClickCard");
  if (!card) return;

  const body = document.querySelector("#segmentOneClickBody");
  const summaryEl = document.querySelector("#segmentSummary");
  const listEl = document.querySelector("#segmentList");
  const statusEl = document.querySelector("#segmentStatus");
  const scanBtn = document.querySelector("#scanSegments");
  const startBtn = document.querySelector("#startSegments");
  const restartAllBtn = document.querySelector("#restartAllSegments");

  let lastSegments = [];
  let segmentTabId = null;
  let running = false;

  const sleep = (ms) => new Promise((resolve) => setTimeout(resolve, ms));

  function setSegmentStatus(text, kind = "") {
    statusEl.textContent = text;
    statusEl.className = `segment-status ${kind}`.trim();
  }

  function setSegmentBusy(busy) {
    running = busy;
    scanBtn.disabled = busy;
    startBtn.disabled = busy || !lastSegments.length;
    restartAllBtn.disabled = busy || !lastSegments.length;
  }

  body.style.display = "block";

  async function findClipManageTab() {
    const sourceTabId = Number(new URLSearchParams(location.search).get("sourceTab")) || 0;
    if (sourceTabId) {
      try {
        const source = await chrome.tabs.get(sourceTabId);
        if (/831xz\.com\/video-generation\/\d+\/clip-manage/.test(source.url || "")) return source;
      } catch (_) {}
    }
    const tabs = await chrome.tabs.query({ url: ["*://*.831xz.com/video-generation/*/clip-manage*", "*://831xz.com/video-generation/*/clip-manage*"] });
    if (!tabs.length) throw new Error("没有找到已打开的片段管理页面，请先打开 831 的 clip-manage 页面。");
    return tabs[0];
  }

  async function confirmRestartAll(tabId) {
    const results = await chrome.scripting.executeScript({
      target: { tabId },
      func: () => new Promise((resolve) => {
        document.querySelector("#huahua-restart-confirm")?.remove();
        const overlay = document.createElement("div");
        overlay.id = "huahua-restart-confirm";
        Object.assign(overlay.style, {
          position: "fixed", inset: "0", zIndex: "2147483647", display: "flex",
          alignItems: "center", justifyContent: "center", background: "rgba(20, 28, 24, .46)"
        });
        const dialog = document.createElement("div");
        Object.assign(dialog.style, {
          width: "min(440px, calc(100vw - 48px))", padding: "24px", borderRadius: "14px",
          background: "#fff", boxShadow: "0 18px 60px rgba(0,0,0,.28)", color: "#202820",
          fontFamily: "Microsoft YaHei UI, Microsoft YaHei, sans-serif"
        });
        dialog.innerHTML = `<div style="font-size:18px;font-weight:700;margin-bottom:12px">是否全部重新分析？</div>
          <div style="font-size:14px;line-height:1.75;color:#526057">分析过的与未分析过的章节都会重新分析一次，可能重新产生耗时和费用。只有确认后才会继续操作。</div>`;
        const actions = document.createElement("div");
        Object.assign(actions.style, { display: "flex", justifyContent: "flex-end", gap: "12px", marginTop: "22px" });
        const cancel = document.createElement("button");
        cancel.textContent = "取消";
        const confirm = document.createElement("button");
        confirm.textContent = "确认重新分析";
        for (const button of [cancel, confirm]) Object.assign(button.style, {
          minWidth: "108px", height: "38px", padding: "0 18px", borderRadius: "8px",
          border: "1px solid #d8dfda", cursor: "pointer", fontSize: "14px", fontWeight: "600"
        });
        Object.assign(cancel.style, { background: "#fff", color: "#4f5c54" });
        Object.assign(confirm.style, { background: "#12a66a", borderColor: "#12a66a", color: "#fff" });
        actions.append(cancel, confirm);
        dialog.append(actions);
        overlay.append(dialog);
        document.body.append(overlay);
        const finish = (answer) => {
          document.removeEventListener("keydown", onKey);
          overlay.remove();
          resolve(answer);
        };
        const onKey = (event) => { if (event.key === "Escape") finish(false); };
        cancel.addEventListener("click", () => finish(false), { once: true });
        confirm.addEventListener("click", () => finish(true), { once: true });
        overlay.addEventListener("click", (event) => { if (event.target === overlay) finish(false); });
        document.addEventListener("keydown", onKey);
        cancel.focus();
      })
    });
    return results?.[0]?.result === true;
  }

  async function runSegmentAction(tabId, operation, payload = {}) {
    const results = await chrome.scripting.executeScript({
      target: { tabId },
      func: async ({ operation, payload }) => {
        const sleep = (ms) => new Promise((resolve) => setTimeout(resolve, ms));
        const text = (el) => String(el?.innerText || el?.textContent || el?.value || "").replace(/\s+/g, " ").trim();
        const visible = (el) => {
          if (!el || el.hidden || el.closest("[hidden]")) return false;
          const style = getComputedStyle(el);
          return style.display !== "none" && style.visibility !== "hidden" && style.opacity !== "0";
        };
        const normalize = (value) => String(value || "").replace(/\s+/g, "").replace(/[－—–]/g, "-");
        // 兼容“第十七章-3”“第十七章-3-1”和“1-1 / 5-2-1”。边界限制用于排除日期。
        const titleRx = /第\s*[\d一二三四五六七八九十百千万]+\s*章(?:\s*[-－—–]\s*\d+)+|(?<![\d-])\d{1,3}(?:\s*[-－—–]\s*\d{1,3})+(?![\d:-])/g;

        function promptReady() {
          const candidates = Array.from(document.querySelectorAll("button, [role=button], .n-button, .n-base-selection-label, .n-base-selection-input, input, textarea, div, span"))
            .filter(visible)
            .map(text)
            .filter(Boolean);
          const hasPromptValue = candidates.some((t) => /分镜/.test(t) && /提示词/.test(t) && !/请选择|选择分镜|分镜分析提示词/.test(t) && t.length < 100)
            || candidates.some((t) => !/请选择/.test(t) && /通用|镜头|分镜|3D|提示/.test(t) && t.length < 80);
          const explicitMissing = candidates.some((t) => /请选择分镜分析提示词|请选择.*分镜/.test(t));
          return hasPromptValue && !explicitMissing;
        }

        function classifySegmentText(t) {
          const hasDoneStoryboard = /完成分镜/.test(t);
          const hasRunningStoryboard = /正在分镜/.test(t);
          const hasNoStoryboard = /未分镜/.test(t);
          const hasDone = /分析完成|分析成功/.test(t);
          const hasWaiting = /待分析/.test(t);
          if ((hasDoneStoryboard || hasRunningStoryboard) && hasDone) {
            return { state: "success", stateText: (hasDoneStoryboard ? "完成分镜" : "正在分镜") + " · 分析完成" };
          }
          if (hasNoStoryboard && hasDone) return { state: "waiting", stateText: "未分镜 · 分析完成" };
          if (hasNoStoryboard && hasWaiting) return { state: "blocked", stateText: "未分镜 · 待分析" };
          if (hasDone) return { state: "success", stateText: "分析完成" };
          if (/分析中|正在分镜/.test(t)) return { state: "running", stateText: "分析中" };
          if (hasWaiting) return { state: "blocked", stateText: "待分析" };
          if (hasNoStoryboard) return { state: "blocked", stateText: "未分镜" };
          return { state: "blocked", stateText: "未识别状态" };
        }

        function hasSegmentStatus(t) {
          return /完成分镜|正在分镜|未分镜|分析完成|分析成功|待分析|分析中/.test(t);
        }

        function readSegments() {
          const bestByTitle = new Map();
          const elements = Array.from(document.querySelectorAll("div, li, section, article"));
          for (const el of elements) {
            if (!visible(el)) continue;
            const t = text(el);
            if (!t || t.length > 900 || !hasSegmentStatus(t)) continue;
            const matches = cardTitles(el);
            if (!matches) continue;
            for (const raw of matches) {
              const title = normalize(raw);
              const current = bestByTitle.get(title);
              if (!current || t.length < current.text.length) {
                bestByTitle.set(title, { title, text: t });
              }
            }
          }
          return Array.from(bestByTitle.values()).map((item) => {
            const classified = classifySegmentText(item.text);
            return { title: item.title, state: classified.state, stateText: classified.stateText };
          });
        }

        function cardTitles(el) {
          // A title must occupy its own leaf, not a substring in instructions,
          // timestamps, fees or the selected chapter's synopsis.
          if (el.querySelector('input, textarea')) return [];
          return Array.from(el.querySelectorAll('*')).filter(node => !node.children.length)
            .map(node => text(node).trim()).filter(value => {
              const matches = value.match(titleRx) || [];
              return matches.length === 1 && normalize(matches[0]) === normalize(value);
            });
        }

        function segmentScrollContainer() {
          const candidates = Array.from(document.querySelectorAll("*"))
            .filter((el) => visible(el) && el.scrollHeight > el.clientHeight + 80 && el.clientHeight > 120)
            .map((el) => {
              const style = getComputedStyle(el);
              const statusCount = Array.from(el.querySelectorAll("div, li, section, article"))
                .filter((child) => hasSegmentStatus(text(child)) && (text(child).match(titleRx) || []).length)
                .length;
              const overflow = /auto|scroll/.test(style.overflowY) ? 1 : 0;
              return { el, score: statusCount * 100000 + overflow * 10000 + Math.min(el.scrollHeight - el.clientHeight, 9999) };
            })
            .filter((item) => item.score >= 100000)
            .sort((a, b) => b.score - a.score);
          return candidates[0]?.el || document.scrollingElement;
        }

        async function readAllSegments() {
          const merged = new Map();
          const mergeVisible = () => {
            for (const item of readSegments()) merged.set(item.title, item);
          };
          const scroller = segmentScrollContainer();
          const originalTop = scroller?.scrollTop || 0;
          if (!scroller) return readSegments();

          scroller.scrollTop = 0;
          await sleep(80);
          let previousTop = -1;
          for (let pass = 0; pass < 1000; pass += 1) {
            mergeVisible();
            const maxTop = Math.max(0, scroller.scrollHeight - scroller.clientHeight);
            if (scroller.scrollTop >= maxTop - 2 || scroller.scrollTop === previousTop) break;
            previousTop = scroller.scrollTop;
            scroller.scrollTop = Math.min(maxTop, scroller.scrollTop + Math.max(80, Math.floor(scroller.clientHeight * 0.75)));
            await sleep(24);
          }
          mergeVisible();
          scroller.scrollTop = originalTop;
          return Array.from(merged.values());
        }

        function findSegmentElement(title) {
          const key = normalize(title);
          return Array.from(document.querySelectorAll("div, li, section, article"))
            .filter(visible)
            .map((el) => ({ el, original: text(el), normalized: normalize(text(el)) }))
            .filter((item) => item.normalized.length < 900 && hasSegmentStatus(item.original) && cardTitles(item.el).some(value => normalize(value) === key))
            .sort((a, b) => a.original.length - b.original.length)[0]?.el || null;
        }

        async function seekSegmentElement(title, hintIndex = -1, hintTotal = 0) {
          let found = findSegmentElement(title);
          if (found) return found;
          const scroller = segmentScrollContainer();
          if (!scroller) return null;

          const originalTop = scroller.scrollTop;
          const maxTop = () => Math.max(0, scroller.scrollHeight - scroller.clientHeight);
          const step = () => Math.max(160, Math.floor(scroller.clientHeight * 0.9));
          const limit = maxTop();

          // The initial scan already knows the chapter order. Jump directly to
          // the estimated virtual-list position instead of crawling down again
          // from the top after every analysis click.
          if (hintIndex >= 0 && hintTotal > 1 && limit > 0) {
            const center = Math.max(0, Math.min(limit, limit * hintIndex / (hintTotal - 1)));
            const offsets = [0, -1, 1, -2, 2, -3, 3];
            for (const offset of offsets) {
              scroller.scrollTop = Math.max(0, Math.min(limit, center + offset * step()));
              await sleep(24);
              found = findSegmentElement(title);
              if (found) return found;
            }
          }

          // Safe fallback for irregular virtual lists: fast page jumps with a
          // single short render wait. This is bounded and never performs the old
          // slow down-then-up animation.
          for (let top = 0; top <= limit + 2; top += step()) {
            scroller.scrollTop = Math.min(limit, top);
            await sleep(24);
            found = findSegmentElement(title);
            if (found) return found;
            if (scroller.scrollTop >= limit - 2) break;
          }
          scroller.scrollTop = originalTop;
          return findSegmentElement(title);
        }

        function fullyVisibleInScroller(el) {
          const scroller = segmentScrollContainer();
          if (!scroller) return true;
          const rect = el.getBoundingClientRect();
          const box = scroller.getBoundingClientRect();
          return rect.top >= box.top && rect.bottom <= box.bottom;
        }

        function findAnalyzeButton() {
          return Array.from(document.querySelectorAll("button, a, [role=button]")).find((btn) => visible(btn) && /分析分镜/.test(text(btn)));
        }

        async function snapshot() {
          const totalText = Array.from(document.querySelectorAll("div, span"))
            .map(text)
            .find((value) => /^共\s*\d+\s*章$/.test(value));
          const expectedTotal = Number(totalText?.match(/\d+/)?.[0] || 0);
          return { promptReady: promptReady(), segments: await readAllSegments(), expectedTotal, url: location.href };
        }

        if (!/\/video-generation\/\d+\/clip-manage/.test(location.pathname)) throw new Error("当前不是片段管理页面。");
        if (operation === "scan") return await snapshot();
        if (operation === "status") {
          const statusTarget = await seekSegmentElement(payload.title, payload.hintIndex, payload.hintTotal);
          if (!statusTarget) return null;
          const classified = classifySegmentText(text(statusTarget));
          return { title: payload.title, state: classified.state, stateText: classified.stateText };
        }
        if (operation !== "start") throw new Error("未知操作。");
        if (!promptReady()) throw new Error("请先在页面左侧选择分镜分析提示词。选好后再点击一键分析。");

        const target = await seekSegmentElement(payload.title, payload.hintIndex, payload.hintTotal);
        if (!target) throw new Error("找不到片段：" + payload.title);
        const targetText = text(target);
        if (!payload.force && /(完成分镜|正在分镜)/.test(targetText) && /分析完成|分析成功/.test(targetText)) {
          throw new Error(payload.title + " 是“完成分镜 · 分析完成”，无需再分析。");
        }
        if (/未分镜/.test(targetText) && /待分析/.test(targetText)) {
          throw new Error(payload.title + " 是“未分镜 · 待分析”，该状态不可分析，已跳过。");
        }
        if (payload.force && !/分析完成|分析成功/.test(targetText)) {
          throw new Error(payload.title + " 尚未分析完成，不能执行重新分析。");
        }
        if (!payload.force && !(/未分镜/.test(targetText) && /分析完成|分析成功/.test(targetText))) {
          throw new Error(payload.title + " 不是“未分镜 · 分析完成”，已跳过，不会点击分析。");
        }
        if (!fullyVisibleInScroller(target)) {
          target.scrollIntoView({ block: "nearest" });
          await sleep(80);
        }
        target.click();
        let button = null;
        for (let attempt = 0; attempt < 16 && !button; attempt += 1) {
          await sleep(30);
          button = findAnalyzeButton();
        }
        if (!button) throw new Error("没有找到“分析分镜”按钮，请确认已选中片段且已选择提示词。");
        button.click();
        for (let i = 0; i < 60; i += 1) {
          await sleep(100);
          const confirm = Array.from(document.querySelectorAll("button, a, [role=button]"))
            .find((btn) => visible(btn) && text(btn) === "确定");
          if (confirm) {
            confirm.click();
            break;
          }
        }
        return { started: true, title: payload.title };
      },
      args: [{ operation, payload }]
    });
    const first = results?.[0];
    if (!first) throw new Error("无法连接片段管理页面。");
    return first.result;
  }

  function renderSegments(scan) {
    lastSegments = scan.segments || [];
    const successCount = lastSegments.filter((x) => x.state === "success").length;
    const blockedCount = lastSegments.filter((x) => x.state === "blocked").length;
    const waitingCount = lastSegments.length - successCount - blockedCount;
    const countMatched = !scan.expectedTotal || scan.expectedTotal === lastSegments.length;
    summaryEl.textContent = `页面共 ${scan.expectedTotal || "?"} 章，已识别 ${lastSegments.length} 章，已完成 ${successCount} 章，待处理 ${waitingCount} 章，不可分析 ${blockedCount} 章。数量：${countMatched ? "已核对" : "不一致"}；提示词：${scan.promptReady ? "已选择" : "未选择"}`;
    listEl.hidden = !lastSegments.length;
    listEl.innerHTML = "";
    lastSegments.forEach((item) => {
      const row = document.createElement("div");
      row.className = `segment-row ${item.state}`.trim();
      row.dataset.title = item.title;
      const name = document.createElement("span");
      name.textContent = item.title;
      const state = document.createElement("span");
      state.className = "segment-state";
      state.textContent = item.stateText || item.state;
      row.append(name, state);
      listEl.appendChild(row);
    });
    startBtn.disabled = running || !lastSegments.length || !scan.promptReady || !countMatched || lastSegments.every((x) => x.state === "success" || x.state === "blocked");
    restartAllBtn.disabled = running || !lastSegments.length || !scan.promptReady || !countMatched || !lastSegments.some((x) => x.state === "success" || x.state === "waiting");
  }

  function markSegment(title, state, stateText) {
    const row = Array.from(listEl.querySelectorAll(".segment-row")).find((el) => el.dataset.title === title);
    if (!row) return;
    row.className = `segment-row ${state}`.trim();
    const status = row.querySelector(".segment-state");
    if (status) status.textContent = stateText;
    row.scrollIntoView({ block: "nearest" });
  }

  async function scanSegments() {
    if (running) return;
    scanBtn.disabled = true;
    setSegmentStatus("正在识别片段管理页面…");
    try {
      const tab = await findClipManageTab();
      segmentTabId = tab.id;
      const scan = await runSegmentAction(segmentTabId, "scan");
      renderSegments(scan);
      const countMatched = !scan.expectedTotal || scan.expectedTotal === (scan.segments || []).length;
      setSegmentStatus(!countMatched
        ? `数量核对失败：页面共 ${scan.expectedTotal} 章，只识别到 ${(scan.segments || []).length} 章。已禁止分析，请重新识别。`
        : (scan.promptReady ? "数量核对一致，可以一键分析。" : "请先在左侧 831 页面选择分镜分析提示词。"),
      countMatched && scan.promptReady ? "success" : "error");
    } catch (error) {
      lastSegments = [];
      startBtn.disabled = true;
      restartAllBtn.disabled = true;
      setSegmentStatus(error?.message || String(error), "error");
    } finally {
      scanBtn.disabled = false;
    }
  }

  async function waitSegmentDone(title, position, total, forceAll = false, startedAt = 0, hintIndex = -1, hintTotal = 0) {
    const deadline = Date.now() + 30 * 60 * 1000;
    while (Date.now() < deadline) {
      const current = await runSegmentAction(segmentTabId, "status", { title, hintIndex, hintTotal });
      if (current) {
        markSegment(title, current.state, current.stateText);
        if (current.state === "success" && (!forceAll || Date.now() - startedAt >= 2000)) return current;
        setSegmentStatus(`正在等待 ${title} 分析完成（${position}/${total}）：${current.stateText}`);
      }
      await sleep(700);
    }
    throw new Error(`${title} 等待超过 30 分钟仍未完成。`);
  }

  scanBtn.addEventListener("click", scanSegments);

  async function runSegmentBatch(forceAll) {
    if (running) return;
    setSegmentBusy(true);
    try {
      const tab = await findClipManageTab();
      segmentTabId = tab.id;
      let scan = await runSegmentAction(segmentTabId, "scan");
      renderSegments(scan);
      if (scan.expectedTotal && scan.expectedTotal !== (scan.segments || []).length) throw new Error(`数量核对失败：页面共 ${scan.expectedTotal} 章，只识别到 ${(scan.segments || []).length} 章，已停止。`);
      if (!scan.promptReady) throw new Error("请先在左侧 831 页面选择分镜分析提示词。选好后再点一键分析。");
      const todo = (scan.segments || []).filter((x) => forceAll
        ? (x.state === "success" || x.state === "waiting")
        : (x.state !== "success" && x.state !== "blocked"));
      if (!todo.length) throw new Error("没有需要分析的章节。");
	  const allOrder = new Map((scan.segments || []).map((item, index) => [item.title, index]));
	  const allTotal = (scan.segments || []).length;
      for (let i = 0; i < todo.length; i += 1) {
        const item = todo[i];
		const hintIndex = allOrder.get(item.title) ?? -1;
        markSegment(item.title, "running", "准备分析");
        setSegmentStatus(`正在点击 ${item.title} 的“分析分镜”（${i + 1}/${todo.length}）…`);
        const startedAt = Date.now();
        await runSegmentAction(segmentTabId, "start", { title: item.title, force: forceAll, hintIndex, hintTotal: allTotal });
        await waitSegmentDone(item.title, i + 1, todo.length, forceAll, startedAt, hintIndex, allTotal);
      }
      scan = await runSegmentAction(segmentTabId, "scan");
      renderSegments(scan);
      setSegmentStatus(forceAll ? "全部章节重新分析完成。" : "片段管理一键分析完成。", "success");
    } catch (error) {
      setSegmentStatus(error?.message || String(error), "error");
    } finally {
      setSegmentBusy(false);
    }
  }

  startBtn.addEventListener("click", () => runSegmentBatch(false));

  restartAllBtn.addEventListener("click", async () => {
    if (running) return;
    try {
      const tab = await findClipManageTab();
      const confirmed = await confirmRestartAll(tab.id);
      if (!confirmed) {
        setSegmentStatus("已取消全部重新分析，未执行任何操作。");
        return;
      }
      await runSegmentBatch(true);
    } catch (error) {
      setSegmentStatus(error?.message || String(error), "error");
    }
  });
})();
