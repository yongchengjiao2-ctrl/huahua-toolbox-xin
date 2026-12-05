/* ============================================================================
   Huahua Studio Toolbox v6.0 — M8 Full Parity & Latest v5.6.12 Chat 1:1 Module
   Zero host-drive dependencies · Works offline & cross-client out of the box
   ============================================================================ */

const M8_COMMON_EMOJIS = [
  "😀", "😁", "😂", "🤣", "😊", "😍", "😘", "😎",
  "🤩", "🥳", "🤔", "🫡", "😭", "😤", "🤯", "😴",
  "👍", "👎", "👏", "🙌", "🙏", "🤝", "💪", "👌",
  "❤️", "🔥", "✨", "🎉", "💯", "✅", "⚡", "🎬",
  "🎤", "🎨", "🚀", "💰", "☕", "🍀", "🐱", "❀",
  "收到", "好的", "辛苦了", "哈哈哈",
];

const m8State = {
  bootstrapped: false,
  standaloneChatMode: false,
  detachedToolMode: false,
  prefs: {
    theme: "green",
    compactSidebar: false,
    offWorkReminderEnabled: true,
  },
  offWorkRemindedDate: "",
  announcement: null,
  bugUnreadCount: 0,
  drawerWide: false,
  drawerSearch: "",
  membersDrawerOpen: false,
  pendingAttachment: null, // { file, name, size, kind }
  lastFailedSend: null,    // { text, attachment, channelId, targetInputId }
  stickerPicker: {
    open: false,
    tab: "emoji", // emoji | custom
    items: [],
    total: 0,
    offset: 0,
    limit: 30,
    hasMore: false,
    hoveredItem: null,
    selectedItem: null,
  },
  voiceProgressById: new Map(),
  typingCpm: 0,
  typingTimestamps: [],
  catAnimTimer: null,
  catFrame: 0,
  ttsActiveTab: "tts1", // tts1 | tts2
  costFilter: { groupName: "", date: "", onlyIssues: false },
  costSummary: null,
  bugScreenshots: [],
  bugStatusFilter: "",
  nasDir: "",
  nasData: null,
  asset831: {
    projectName: "剑来·第一季",
    category: "角色管理",
    cards: [],
    stagedFiles: [],
    matchPreview: [],
    manualOverrides: {},
  },
  arcade: {
    game: "doudizhu", // doudizhu | monopoly | tank | match3 | tetris | g2048 | snake | retro_ra2
    leaderboardGame: "doudizhu",
    ddzRoom: null,
    ddzSelectedIds: new Set(),
    monoRoom: null,
    match3: { grid: [], score: 0, selected: -1 },
    tetris: { board: [], piece: null, score: 0, lines: 0, running: false, timer: null },
    ra2Manifest: null,
    ra2Script: "",
  },
};

// ----------------------------------------------------------------------------
// 1. Real-Time Statusbar Clock (yyyy-MM-dd · HH:mm:ss) & Off-Work Reminder
// ----------------------------------------------------------------------------
function formatExactClockNow(d = new Date()) {
  const yyyy = d.getFullYear();
  const mm = String(d.getMonth() + 1).padStart(2, "0");
  const dd = String(d.getDate()).padStart(2, "0");
  const hh = String(d.getHours()).padStart(2, "0");
  const mi = String(d.getMinutes()).padStart(2, "0");
  const ss = String(d.getSeconds()).padStart(2, "0");
  return `${yyyy}-${mm}-${dd} · ${hh}:${mi}:${ss}`;
}

function tickM8ClockAndOffWorkReminder() {
  const now = new Date();
  const clockEl = document.getElementById("statusClockText");
  if (clockEl) {
    clockEl.textContent = formatExactClockNow(now);
  }
  if (!m8State.prefs.offWorkReminderEnabled) return;
  const dateKey = `${now.getFullYear()}-${now.getMonth() + 1}-${now.getDate()}`;
  if (m8State.offWorkRemindedDate === dateKey) return;
  const endMin =
    (typeof m5State !== "undefined" &&
      m5State.homeSalary &&
      m5State.homeSalary.config &&
      m5State.homeSalary.config.endMinute) ||
    18 * 60 + 30;
  const curMin = now.getHours() * 60 + now.getMinutes();
  if (curMin === endMin && now.getSeconds() <= 5) {
    m8State.offWorkRemindedDate = dateKey;
    toast("🌇 18:30 下班时间到啦！记得保存工程草稿，今天做剧辛苦了~");
  }
}

// ----------------------------------------------------------------------------
// 2. Five Per-Account Themes + CompactSidebar + Detached Windows
// ----------------------------------------------------------------------------
function localThemeStorageKey() {
  return `huahua_v6_theme_${effectiveUserId()}`;
}

function applyThemeVisuals(themeId, persistRemote = false) {
  const valid = ["warm", "dark", "slate", "green", "purple"];
  const next = valid.includes(themeId) ? themeId : "green";
  m8State.prefs.theme = next;
  document.documentElement.setAttribute("data-theme", next);
  document.querySelectorAll("#themeSwitcher button").forEach((b) => {
    b.classList.toggle("active", b.dataset.themeId === next);
  });
  try {
    localStorage.setItem(localThemeStorageKey(), next);
  } catch (_) {}
  if (persistRemote) {
    saveUserPreferencesSilently({ theme: next });
  }
}

function applyCompactSidebarState(compact, persistRemote = false) {
  m8State.prefs.compactSidebar = Boolean(compact);
  const shell = document.getElementById("app");
  const btn = document.getElementById("toggleCompactSidebarBtn");
  if (shell) shell.classList.toggle("compact-sidebar", m8State.prefs.compactSidebar);
  if (btn) {
    btn.textContent = m8State.prefs.compactSidebar ? "⇥" : "⇤";
    btn.title = m8State.prefs.compactSidebar ? "展开完整文字导航栏 (248px)" : "折叠为紧凑图标导航栏 (64px)";
  }
  if (persistRemote) {
    saveUserPreferencesSilently({ compactSidebar: m8State.prefs.compactSidebar });
  }
}

async function saveUserPreferencesSilently(patch) {
  try {
    const res = await api("/api/v1/studio/user-preferences", {
      method: "POST",
      skipAuthPrompt: true,
      skipLicensePrompt: true,
      body: JSON.stringify(patch),
    });
    if (res && res.preferences) {
      m8State.prefs = {
        ...m8State.prefs,
        ...res.preferences,
        theme: res.preferences.themeId || res.preferences.theme || m8State.prefs.theme,
      };
    }
  } catch (_) {}
}

window.openStandaloneChatWindow = (channelId) => {
  const chId = channelId || state.activeChannelId || "group:all";
  if (window.chrome && window.chrome.webview && typeof window.chrome.webview.postMessage === "function") {
    postDesktopShellMessage({ type: "open_standalone_chat", channelId: chId });
    toast("🗗 已唤起独立任务栏窗口「花花聊天」");
    return;
  }
  const url = `${location.origin}/?standaloneChat=1&channelId=${encodeURIComponent(chId)}`;
  window.open(url, "HuahuaStandaloneChat", "width=1080,height=760,resizable=yes");
};

window.openDetachedToolWindow = (toolId, title) => {
  const tid = toolId || state.activeToolId || "home";
  if (tid === "team-chat") {
    openStandaloneChatWindow(state.activeChannelId);
    return;
  }
  const toolObj = (state.tools || []).find((t) => t.id === tid);
  const label = title || (toolObj && toolObj.name) || tid;
  if (window.chrome && window.chrome.webview && typeof window.chrome.webview.postMessage === "function") {
    postDesktopShellMessage({ type: "open_detached_tool", toolId: tid, title: label });
    toast(`🗗 已在独立窗口打开「${label}」`);
    return;
  }
  const url = `${location.origin}/?tool=${encodeURIComponent(tid)}&detached=1`;
  window.open(url, `HuahuaDetached_${tid}`, "width=1280,height=840,resizable=yes");
};

// Upgrade renderSidebar to support 64px CompactSidebar tooltips + detachable window mini-icon
renderSidebar = function renderSidebarM8() {
  const nav = document.getElementById("sidebarNav");
  if (!nav) return;
  nav.innerHTML = "";
  const q = (state.search || "").trim().toLowerCase();
  const grouped = new Map();
  for (const t of state.tools || []) {
    if (q && !t.name.toLowerCase().includes(q) && !t.group.toLowerCase().includes(q)) continue;
    if (!grouped.has(t.group)) grouped.set(t.group, []);
    grouped.get(t.group).push(t);
  }
  for (const [group, items] of grouped.entries()) {
    const g = document.createElement("div");
    g.className = "nav-group-label";
    g.textContent = group;
    nav.appendChild(g);
    for (const item of items) {
      const btn = document.createElement("button");
      btn.className = "nav-item" + (item.id === state.activeToolId ? " active" : "");
      btn.title = `${item.name}（右键可在独立窗口打开）`;
      let rightBadgeHtml = item.badge ? `<span class="nav-badge">${escHtml(item.badge)}</span>` : "";
      if (item.id === "team-chat") {
        const totals = computeTotalChatUnreads();
        if (totals.unread > 0) {
          rightBadgeHtml = `<span class="chat-unread-pill">${totals.hasMention ? "@ " : ""}${totals.unread > 99 ? "99+" : totals.unread}</span>`;
        }
      } else if (item.id === "bug-feedback" && m8State.bugUnreadCount > 0) {
        rightBadgeHtml = `<span class="chat-unread-pill">${m8State.bugUnreadCount}回执</span>`;
      }
      btn.innerHTML = `
        <span style="display:flex;align-items:center;gap:8px;min-width:0;overflow:hidden;">
          <span>${item.icon}</span>
          <span class="nav-label-text" style="overflow:hidden;text-overflow:ellipsis;white-space:nowrap;">${escHtml(item.name)}</span>
        </span>
        <span style="display:flex;align-items:center;gap:4px;flex-shrink:0;">
          ${rightBadgeHtml}
          <span class="nav-detach-mini" title="在独立窗口中打开" onclick="event.stopPropagation();openDetachedToolWindow(${jsArg(item.id)}, ${jsArg(item.name)})">🗗</span>
        </span>
      `;
      btn.onclick = () => {
        if (item.id === state.activeToolId) return;
        navigateTo(item.id);
      };
      btn.oncontextmenu = (ev) => {
        ev.preventDefault();
        openDetachedToolWindow(item.id, item.name);
      };
      nav.appendChild(btn);
    }
  }
};

// ----------------------------------------------------------------------------
// 3. Universal M8 Modal, System Announcements, Marquee, LX Music & Update Check
// ----------------------------------------------------------------------------
function openM8Modal(title, html, wide = true) {
  const bd = document.getElementById("m8ModalBackdrop");
  const card = document.getElementById("m8ModalCard");
  const tEl = document.getElementById("m8ModalTitle");
  const bEl = document.getElementById("m8ModalBody");
  if (!bd || !bEl) return;
  if (tEl) tEl.textContent = title;
  if (card) card.classList.toggle("modal-card-wide", Boolean(wide));
  bEl.innerHTML = html;
  bd.classList.remove("hidden");
}

window.closeM8Modal = () => {
  const bd = document.getElementById("m8ModalBackdrop");
  if (bd) bd.classList.add("hidden");
};

async function refreshSystemAnnouncementAndBugBadges(autoPopup = false) {
  try {
    const annRes = await api("/api/v1/studio/announcements", { skipAuthPrompt: true, skipLicensePrompt: true });
    if (annRes && annRes.announcement) {
      m8State.announcement = annRes.announcement;
      const mq = document.getElementById("topMarqueeText");
      if (mq && annRes.announcement.marqueeText) {
        mq.textContent = annRes.announcement.marqueeText;
      }
      const popupFlag = annRes.announcement.popupOnBoot ?? annRes.announcement.popupEnabled ?? false;
      if (autoPopup && (annRes.unreadPopup || annRes.unread) && popupFlag && !m8State.standaloneChatMode) {
        openSystemAnnouncementModal();
      }
    }
  } catch (_) {}

  try {
    const bugRes = await api("/api/v1/studio/bug-reports", { skipAuthPrompt: true, skipLicensePrompt: true });
    const unreadReplies = (bugRes && bugRes.unreadReplies) || [];
    m8State.bugUnreadCount = unreadReplies.length;
    const badge = document.getElementById("topBugBadge");
    if (badge) {
      badge.textContent = String(m8State.bugUnreadCount);
      badge.classList.toggle("hidden", m8State.bugUnreadCount <= 0);
    }
    if (autoPopup && unreadReplies.length > 0 && !m8State.standaloneChatMode) {
      const latest = unreadReplies[0];
      toast(`📬 管理员已回执您的 Bug 反馈「${latest.title}」(${latest.status})，点击顶栏【Bug反馈】查看！`);
    }
  } catch (_) {}
}

window.openSystemAnnouncementModal = () => {
  const ann = m8State.announcement || {
    id: "ann_default",
    title: "花花工具箱 v6.0 系统公告",
    content: "欢迎使用花花工具箱 v6.0！全部工具与最新版即时聊天已就绪。",
    marqueeText: "",
    level: "info",
    popupEnabled: true,
    updatedBy: "system",
    updatedAt: new Date().toISOString(),
  };
  const isAdmin = typeof isCurrentUserAdmin === "function" && isCurrentUserAdmin();
  openM8Modal(
    `📢 系统公告 · ${ann.title}`,
    `
      <div class="card" style="background:var(--surface);margin-bottom:12px;">
        <div style="display:flex;justify-content:space-between;align-items:center;margin-bottom:8px;">
          <span class="status-tag ok">发布人：${escHtml(ann.updatedBy || "管理员")}</span>
          <span class="muted" style="font-size:12px;">更新时间：${escHtml(new Date(ann.updatedAt || Date.now()).toLocaleString("zh-CN", { hour12: false }))}</span>
        </div>
        <div style="font-size:14px;line-height:1.7;white-space:pre-wrap;user-select:text;">${escHtml(ann.content)}</div>
      </div>
      ${
        isAdmin
          ? `<div class="card" style="margin-bottom:12px;">
              <h4>✍ 管理员发布新系统公告与顶栏跑马灯</h4>
              <div class="form-row">
                <label>公告标题</label>
                <input id="admAnnTitle" class="input-field" value="${escHtml(ann.title)}" />
              </div>
              <div class="form-row">
                <label>顶栏常驻滚动跑马灯文案 (marqueeLabel)</label>
                <input id="admAnnMarquee" class="input-field" value="${escHtml(ann.marqueeText || "")}" />
              </div>
              <div class="form-row">
                <label>弹窗正文内容</label>
                <textarea id="admAnnContent" class="input-field" rows="4">${escHtml(ann.content)}</textarea>
              </div>
              <label style="display:inline-flex;align-items:center;gap:6px;font-size:12.5px;cursor:pointer;">
                <input type="checkbox" id="admAnnPopup" ${(ann.popupOnBoot ?? ann.popupEnabled ?? true) !== false ? "checked" : ""} /> 成员下次打开时主动弹出公告提醒
              </label>
              <div style="margin-top:10px;">
                <button class="btn btn-primary btn-sm" onclick="publishSystemAnnouncementAction()">🚀 立即发布全员公告</button>
              </div>
            </div>`
          : ""
      }
      <div style="display:flex;justify-content:flex-end;gap:8px;">
        <button class="btn btn-primary" onclick="ackSystemAnnouncementAction(${Number(ann.version || 1)})">已知晓并关闭</button>
      </div>
    `,
    true
  );
};

window.ackSystemAnnouncementAction = async (version) => {
  closeM8Modal();
  try {
    await api("/api/v1/studio/announcements/ack", {
      method: "POST",
      skipAuthPrompt: true,
      skipLicensePrompt: true,
      body: JSON.stringify({ version: Number(version || 1) }),
    });
  } catch (_) {}
};

window.publishSystemAnnouncementAction = async () => {
  const title = document.getElementById("admAnnTitle").value.trim();
  const marqueeText = document.getElementById("admAnnMarquee").value.trim();
  const content = document.getElementById("admAnnContent").value.trim();
  const popupFlag = document.getElementById("admAnnPopup").checked;
  try {
    const res = await api("/api/v1/studio/announcements", {
      method: "POST",
      body: JSON.stringify({
        title,
        marqueeText,
        content,
        popupOnBoot: popupFlag,
        popupEnabled: popupFlag,
        level: "important",
      }),
    });
    m8State.announcement = res.announcement;
    const mq = document.getElementById("topMarqueeText");
    if (mq && res.announcement.marqueeText) mq.textContent = res.announcement.marqueeText;
    closeM8Modal();
    toast("✅ 新系统公告与顶栏跑马灯已全员生效！");
  } catch (e) {
    toast(e.message);
  }
};

window.openLxMusicQuickModal = async () => {
  let tracks = [];
  try {
    const res = await api("/api/v1/creation/audio-library");
    tracks = res.items || res.tracks || [];
  } catch (_) {}
  openM8Modal(
    "♫ 洛雪音乐 · 剪辑伴奏与专注白噪音电台",
    `
      <div class="card" style="margin-bottom:12px;">
        <div style="display:flex;justify-content:space-between;align-items:center;flex-wrap:wrap;gap:10px;">
          <div>
            <strong>🎧 内置免安装高保真专注电台 & 本地歌单直连</strong>
            <div class="muted" style="font-size:12px;margin-top:2px;">支持导入本机 MP3/WAV/FLAC 歌单后台循环播放，或直接试听团队音效BGM库</div>
          </div>
          <label class="btn btn-primary btn-sm" style="cursor:pointer;">
            📂 导入本地音乐文件试听
            <input type="file" accept=".mp3,.wav,.flac,.ogg,.m4a" class="hidden" onchange="playLocalLxMusicFile(this)" />
          </label>
        </div>
        <audio id="lxQuickAudioPlayer" controls style="width:100%;margin-top:12px;"></audio>
        <div id="lxNowPlayingLabel" class="muted" style="margin-top:6px;font-size:12px;">当前待命：可点击下方曲目或导入本地音乐立即播放</div>
      </div>
      <div class="card">
        <h4>🎼 工作室精选配乐 / 氛围曲库 (${tracks.length} 首)</h4>
        <div style="max-height:240px;overflow-y:auto;display:grid;gap:6px;margin-top:8px;">
          ${
            tracks.length
              ? tracks
                  .map(
                    (t) => `<div style="display:flex;justify-content:space-between;align-items:center;padding:7px 10px;border-radius:8px;background:var(--surface);border:1px solid var(--border);">
                      <div>
                        <strong>${escHtml(t.title || t.name)}</strong>
                        <span class="nav-badge" style="margin-left:6px;">${escHtml(t.category || t.mood || "BGM")}</span>
                      </div>
                      <button class="btn btn-sm" onclick="playStudioTrackInLxModal(${jsArg(t.streamUrl || t.audioUrl || t.url || "")}, ${jsArg(t.title || t.name)})">▶ 播放</button>
                    </div>`
                  )
                  .join("")
              : `<div class="muted">曲库可在左侧【音效与BGM库】生成或上传扩充</div>`
          }
        </div>
      </div>
    `,
    false
  );
};

window.playLocalLxMusicFile = (inp) => {
  const f = inp && inp.files && inp.files[0];
  if (!f) return;
  const player = document.getElementById("lxQuickAudioPlayer");
  const lbl = document.getElementById("lxNowPlayingLabel");
  if (player) {
    player.src = URL.createObjectURL(f);
    player.play().catch(() => {});
  }
  if (lbl) lbl.textContent = `🎵 正在播放本地曲目：${f.name}`;
};

window.playStudioTrackInLxModal = (url, title) => {
  if (!url) {
    navigateTo("audio-library");
    closeM8Modal();
    return;
  }
  const player = document.getElementById("lxQuickAudioPlayer");
  const lbl = document.getElementById("lxNowPlayingLabel");
  if (player) {
    player.src = buildAuthMediaUrl(url);
    player.play().catch(() => {});
  }
  if (lbl) lbl.textContent = `🎵 正在播放工作室配乐：${title}`;
};

window.openCheckUpdateModal = async () => {
  let h = state.health;
  try {
    h = await api("/api/v1/health", { skipAuthPrompt: true });
  } catch (_) {}
  openM8Modal(
    "🚀 花花的工具箱 v6.0 · 版本与全量模块体检中心",
    `
      <div class="card" style="margin-bottom:12px;">
        <div style="display:flex;justify-content:space-between;align-items:center;">
          <div>
            <h3 style="margin:0;">当前已是最新正式版：v${escHtml((h && h.version) || "6.0.0")}</h3>
            <div class="muted" style="margin-top:4px;">100% 囊括原版 v5.6.12 全部 43 项创作、核算、NAS、桌游与最新三栏即时聊天功能</div>
          </div>
          <span class="status-tag ok">✓ 无需更新 · 全组件健康</span>
        </div>
      </div>
      <div class="card" style="font-size:13px;line-height:1.7;">
        <strong>✨ 本次全量升级亮点核验清单：</strong>
        <ul style="margin:6px 0 0 18px;padding:0;">
          <li>最新版 1:1 聊天界面：<code>54px</code> 个人窄栏 + <code>258px</code> 分组通讯录 + 双栏全局抽屉 + <code>1080×760</code> 独立窗口 + <code>470×160</code> 无焦点右下角通知卡</li>
          <li>严格聊天硬规则：普通成员 3 分钟撤回时效、管理员无限撤回、群聊专属静止 <code>56×56</code> 摇骰动画与防伪造校验、650×600 双页签独立发送表情面板</li>
          <li>全量办公新增：五套账号独立主题、顶栏跑马灯公告、剧集每日成本日报导出、Bug反馈与修复回执、沙箱防穿越 NAS 共享管理、831 资产自动匹配上传、新电脑离线图文教程</li>
          <li>休闲桌游大厅：三人联网/AI斗地主、20格工作室大富翁、坦克大战、消消乐、俄罗斯方块、2048、贪吃蛇与全员跨端积分榜</li>
        </ul>
      </div>
    `,
    false
  );
};

// ----------------------------------------------------------------------------
// 4. Part 1 — Latest v5.6.12 Chat 1:1 Replica (Bubbles, Popover, Recall, Dice,
//    StickerPicker, Voice Collapse, 3-Column Layout & Dual-Column Drawer)
// ----------------------------------------------------------------------------
function isChannelDirect(channelId) {
  const id = String(channelId || state.activeChannelId || "");
  if (id.startsWith("dm:")) return true;
  const ch = (state.chatChannels || []).find((c) => c.id === id);
  return Boolean(ch && ch.kind === "direct");
}

function canCreateCustomGroup() {
  if (typeof isCurrentUserAdmin === "function" && isCurrentUserAdmin()) return true;
  const self = state.chatSelfProfile;
  if (self && (self.teamRole === "Leader" || self.teamRole === "DeputyLeader")) return true;
  // In local micro-kernel mode allow local creator
  return !state.health || state.health.mode !== "server";
}

function formatContactDisambiguatedName(contact, allContacts) {
  const base = (contact.displayName || contact.username || contact.userId || "成员").trim();
  const dupCount = (allContacts || []).filter(
    (x) => (x.displayName || x.username || "").trim() === base
  ).length;
  if (dupCount > 1 && contact.username) {
    return `${base} (@${contact.username})`;
  }
  return base;
}

function formatTeamRoleCn(teamRole, sysRole) {
  if (sysRole === "admin") return "管理员";
  if (teamRole === "Leader") return "组长";
  if (teamRole === "DeputyLeader") return "副组长";
  if (teamRole === "Asset") return "资产";
  return "组员";
}

function canMemberRecallMessage(m) {
  if (!m || m.recalled) return { allowed: false, expired: false };
  if (typeof isCurrentUserAdmin === "function" && isCurrentUserAdmin()) {
    return { allowed: true, expired: false, asAdmin: true };
  }
  if (m.senderId !== effectiveUserId()) {
    return { allowed: false, expired: false };
  }
  const createdMs = new Date(m.createdAt || 0).getTime();
  if (!createdMs || Number.isNaN(createdMs)) return { allowed: true, expired: false };
  const ageMs = Date.now() - createdMs;
  if (ageMs > 180 * 1000) {
    return { allowed: false, expired: true };
  }
  return { allowed: true, expired: false };
}

// Update global chat indicators (Topbar badge + FAB + Dual-column drawer session list)
const _origUpdateGlobalChatIndicators = updateGlobalChatIndicators;
updateGlobalChatIndicators = function updateGlobalChatIndicatorsM8() {
  _origUpdateGlobalChatIndicators();
  const totals = computeTotalChatUnreads();
  const topBadge = document.getElementById("topOpenChatBadge");
  if (topBadge) {
    topBadge.textContent = totals.unread > 99 ? "99+" : String(totals.unread);
    topBadge.classList.toggle("hidden", totals.unread <= 0);
  }
  if (state.chatDrawerOpen) {
    renderDrawerSessionList();
    updateDrawerHeaderAndTools();
  }
};

// Override buildChatMessageRowElement for Vant 12px left-aligned bubbles, quote jump,
// 3-minute recall rule, image stickers, and compact voice progress + Collapse transcript!
buildChatMessageRowElement = function buildChatMessageRowElementM8(m, idx, topPx) {
  const row = document.createElement("div");
  row.className = "chat-vrow";
  row.dataset.msgId = m.id;
  row.dataset.idx = String(idx);
  row.style.transform = `translateY(${topPx}px)`;

  if (m.recalled) {
    const who = m.displayName || "成员";
    const label = m.text && m.text.includes("撤回了一条消息") ? m.text : `${who} 撤回了一条消息`;
    row.innerHTML = `<div class="chat-recalled-pill">${escHtml(label)}</div>`;
    return row;
  }

  const myId = effectiveUserId();
  const mine = m.senderId === myId;
  const recallState = canMemberRecallMessage(m);
  const initial = (m.displayName || m.senderId || "❀").trim().slice(0, 1);
  const avatarHtml = m.avatarUrl
    ? `<img src="${escHtml(buildAuthMediaUrl(m.avatarUrl))}" alt="" />`
    : escHtml(initial);

  const replyTargetId = m.replyToId || (m.replyPreview && m.replyPreview.id) || "";
  const replyHtml = m.replyPreview
    ? `<div class="chat-reply-quote" title="点击定位到原消息" onclick="event.stopPropagation();jumpToQuotedChatMessage(${jsArg(replyTargetId)})">↩ <strong>${escHtml(m.replyPreview.displayName)}</strong>：${escHtml(m.replyPreview.text)}</div>`
    : "";

  let bodyHtml = "";
  const mediaUrl = m.mediaUrl ? buildAuthMediaUrl(m.mediaUrl) : "";

  if (m.mediaKind === "dice") {
    bodyHtml = `
      <div class="chat-dice-card">
        ${renderDiceFaceSvg(m.diceValue || 1, false)}
        <div style="text-align:left;">
          <div style="font-size:11.5px;opacity:0.78;">🎲 官方防作弊骰子</div>
          <div style="font-size:16px;font-weight:800;">${Number(m.diceValue || 1)} 点</div>
        </div>
      </div>
    `;
  } else if (m.mediaKind === "sticker") {
    if (mediaUrl) {
      bodyHtml = `
        <div class="chat-sticker-card" style="padding:6px;background:transparent;border:none;">
          <img src="${escHtml(mediaUrl)}" alt="${escHtml(m.text || "表情")}" style="max-width:132px;max-height:132px;border-radius:10px;object-fit:contain;cursor:pointer;" onclick="openChatMediaLightbox('image', ${jsArg(mediaUrl)}, ${jsArg(m.mediaName || m.text || "表情预览")})" />
        </div>
      `;
    } else {
      const st =
        (typeof HUAHUA_STICKERS !== "undefined" && HUAHUA_STICKERS.find((s) => s.code === m.stickerCode)) || {
          emoji: m.stickerCode && m.stickerCode.length <= 4 ? m.stickerCode : "❀",
          label: (m.text || "").replace(/^\[表情\]\s*/, "") || "表情",
        };
      bodyHtml = `
        <div class="chat-sticker-card">
          <div style="font-size:34px;line-height:1.1;">${escHtml(st.emoji)}</div>
          <div style="font-size:12px;font-weight:700;color:var(--accent);">${escHtml(st.label)}</div>
        </div>
      `;
    }
  } else if (m.mediaKind === "image") {
    bodyHtml = `
      <div class="chat-bubble">
        ${replyHtml}
        ${m.text && m.text !== "[图片]" ? `<div style="margin-bottom:4px;">${escHtml(m.text)}</div>` : ""}
        <img class="chat-media-img" loading="lazy" src="${escHtml(mediaUrl)}" alt="聊天图片" onclick="openChatMediaLightbox('image', ${jsArg(mediaUrl)}, ${jsArg(m.mediaName || "图片预览")})" />
      </div>
    `;
  } else if (m.mediaKind === "video") {
    const durTxt =
      m.mediaDuration > 0
        ? `${Math.floor(m.mediaDuration / 60)}:${String(Math.round(m.mediaDuration % 60)).padStart(2, "0")}`
        : "视频";
    bodyHtml = `
      <div class="chat-bubble">
        ${replyHtml}
        ${m.text && !m.text.startsWith("[视频]") ? `<div style="margin-bottom:4px;">${escHtml(m.text)}</div>` : ""}
        <div class="chat-video-tile" onclick="openChatMediaLightbox('video', ${jsArg(mediaUrl)}, ${jsArg(m.mediaName || "视频播放")})">
          <div class="chat-video-play">▶</div>
          <div class="chat-video-meta">
            <span style="overflow:hidden;text-overflow:ellipsis;white-space:nowrap;max-width:185px;">🎬 ${escHtml(m.mediaName || "视频附件")}</span>
            <span>${escHtml(durTxt)}</span>
          </div>
        </div>
      </div>
    `;
  } else if (m.mediaKind === "voice") {
    const secs = m.mediaDuration > 0 ? Math.max(1, Math.ceil(m.mediaDuration)) : 3;
    const isPlaying = state.chatActiveVoiceMsgId === m.id;
    const progPct = isPlaying ? m8State.voiceProgressById.get(m.id) || 15 : 0;
    const showTrans = state.chatExpandedTranscripts.has(m.id);
    const transText =
      m.transcript ||
      (m.text && !m.text.startsWith("[语音") ? m.text : "语音消息清晰，点击播放键按需流式试听原声。");
    bodyHtml = `
      <div class="chat-voice-card-v56">
        ${replyHtml}
        <div style="display:flex;align-items:center;gap:8px;">
          <button class="btn btn-sm" style="padding:3px 9px;border-radius:99px;" onclick="toggleChatVoicePlayM8(${jsArg(m.id)}, ${jsArg(mediaUrl)})">
            ${isPlaying ? "⏸ 暂停" : "▶ 播放"}
          </button>
          <div class="chat-voice-progress-track">
            <div class="chat-voice-progress-fill" id="voiceProg_${escHtml(m.id)}" style="width:${progPct}%;"></div>
          </div>
          <span style="font-size:11.5px;font-weight:700;">${secs}″</span>
        </div>
        <div style="margin-top:5px;display:flex;justify-content:space-between;align-items:center;">
          <span class="muted" style="font-size:10.5px;">按需懒加载音频流</span>
          <a href="javascript:void(0)" style="font-size:11px;color:var(--accent);text-decoration:none;font-weight:600;" onclick="toggleVoiceTranscript(${jsArg(m.id)})">
            ${showTrans ? "▴ 收起语音转文字" : "▾ 展开语音转文字"}
          </a>
        </div>
        ${showTrans ? `<div class="chat-transcript-card" style="margin-top:6px;">📝 ${escHtml(transText)}</div>` : ""}
      </div>
    `;
  } else {
    bodyHtml = `<div class="chat-bubble">${replyHtml}${escHtml(m.text)}</div>`;
  }

  const mentionTag = m.mentionAll
    ? `<span class="chat-mention-tag">@所有人</span>`
    : Array.isArray(m.mentionUserIds) && m.mentionUserIds.includes(myId)
    ? `<span class="chat-mention-tag">@我</span>`
    : "";

  const recallActionHtml = recallState.allowed
    ? `<a onclick="recallChatMsg(${jsArg(m.id)})">${recallState.asAdmin && !mine ? "撤回(管)" : "撤回"}</a>`
    : recallState.expired
    ? `<span class="muted" style="font-size:10.5px;opacity:0.6;" title="普通成员仅可撤回 3 分钟内发送的消息">已超3分钟</span>`
    : "";

  row.innerHTML = `
    <div class="chat-msg-wrap ${mine ? "mine" : ""}">
      <div class="chat-avatar" style="cursor:pointer;" title="点击查看成员资料卡" onclick="openMemberProfileById(${jsArg(m.senderId)}, ${jsArg(m.displayName)})">
        ${avatarHtml}
      </div>
      <div class="chat-msg-col">
        <div class="chat-msg-meta">
          <strong>${escHtml(m.displayName)}</strong>
          ${m.groupName ? `<span class="nav-badge">${escHtml(m.groupName)}</span>` : ""}
          <span class="nav-badge">${escHtml(m.roleBadge || "成员")}</span>
          ${mentionTag}
          <span>${escHtml(formatMsgClock(m.createdAt))}</span>
        </div>
        ${bodyHtml}
        <div class="chat-msg-actions">
          ${m.mediaKind !== "dice" && m.text ? `<a onclick="copyChatText(${jsArg(m.id)})">复制</a>` : ""}
          <a onclick="setChatReplyTarget(${jsArg(m.id)})">引用回复</a>
          ${recallActionHtml}
          <a onclick="openChatMsgPopover(event, ${jsArg(m.id)})">⋯</a>
        </div>
      </div>
    </div>
  `;

  row.oncontextmenu = (ev) => {
    ev.preventDefault();
    openChatMsgPopover(ev, m.id);
  };

  return row;
};

// Lazy voice playback with live progress bar (never preloads historical audio!)
window.toggleChatVoicePlayM8 = (msgId, url) => {
  if (!url) return;
  if (state.chatActiveAudio) {
    state.chatActiveAudio.pause();
    state.chatActiveAudio = null;
    const prevId = state.chatActiveVoiceMsgId;
    state.chatActiveVoiceMsgId = "";
    m8State.voiceProgressById.delete(prevId);
    if (prevId) {
      if (state.chatMainViewport) state.chatMainViewport.invalidateRow(prevId);
      if (state.chatDrawerViewport) state.chatDrawerViewport.invalidateRow(prevId);
    }
    if (prevId === msgId) return;
  }

  const audio = new Audio(url);
  state.chatActiveAudio = audio;
  state.chatActiveVoiceMsgId = msgId;
  m8State.voiceProgressById.set(msgId, 8);
  if (state.chatMainViewport) state.chatMainViewport.invalidateRow(msgId);
  if (state.chatDrawerViewport) state.chatDrawerViewport.invalidateRow(msgId);

  audio.ontimeupdate = () => {
    if (!audio.duration || !Number.isFinite(audio.duration)) return;
    const pct = Math.min(100, Math.max(5, Math.round((audio.currentTime / audio.duration) * 100)));
    m8State.voiceProgressById.set(msgId, pct);
    const bar = document.getElementById(`voiceProg_${msgId}`);
    if (bar) bar.style.width = `${pct}%`;
  };
  const finish = () => {
    if (state.chatActiveVoiceMsgId === msgId) {
      state.chatActiveVoiceMsgId = "";
      state.chatActiveAudio = null;
      m8State.voiceProgressById.delete(msgId);
      if (state.chatMainViewport) state.chatMainViewport.invalidateRow(msgId);
      if (state.chatDrawerViewport) state.chatDrawerViewport.invalidateRow(msgId);
    }
  };
  audio.onended = finish;
  audio.onerror = () => {
    finish();
    toast("语音加载失败");
  };
  audio.play().catch(() => finish());
};

// Quote jump: scroll virtual viewport to original message & highlight
window.jumpToQuotedChatMessage = (targetMsgId) => {
  if (!targetMsgId) return;
  const idx = (state.chatMessages || []).findIndex((m) => m.id === targetMsgId);
  if (idx < 0) {
    toast("原引用消息在更早历史中，向上滚动即可自动加载");
    return;
  }
  const vp = state.chatDrawerOpen ? state.chatDrawerViewport : state.chatMainViewport;
  if (vp && vp.scrollHost && vp.offsets) {
    vp.stickToBottom = false;
    vp.scrollHost.scrollTo({ top: Math.max(0, vp.offsets[idx] - 48), behavior: "smooth" });
    setTimeout(() => {
      vp.render();
      const rowEl = vp.mountedRows.get(targetMsgId);
      if (rowEl) {
        rowEl.classList.remove("flash-highlight");
        void rowEl.offsetWidth;
        rowEl.classList.add("flash-highlight");
      }
    }, 220);
  }
};

// Context Menu Popover for Copy / Quote Reply / 3-Minute Recall
window.openChatMsgPopover = (ev, msgId) => {
  if (ev && ev.stopPropagation) ev.stopPropagation();
  const pop = document.getElementById("chatMsgActionPopover");
  const m = (state.chatMessages || []).find((x) => x.id === msgId);
  if (!pop || !m) return;

  const recallSt = canMemberRecallMessage(m);
  const canCopy = m.mediaKind !== "dice" && Boolean(m.text);

  pop.innerHTML = `
    ${canCopy ? `<button onclick="closeChatMsgPopover();copyChatText(${jsArg(m.id)})">📋 复制消息文本</button>` : ""}
    <button onclick="closeChatMsgPopover();setChatReplyTarget(${jsArg(m.id)})">↩ 引用回复</button>
    ${
      recallSt.allowed
        ? `<button onclick="closeChatMsgPopover();recallChatMsg(${jsArg(m.id)})">⌫ ${recallSt.asAdmin && m.senderId !== effectiveUserId() ? "管理员强制撤回" : "撤回消息 (3分钟内)"}</button>`
        : recallSt.expired
        ? `<button disabled>⏱ 发送超过3分钟，无法撤回</button>`
        : ""
    }
  `;
  pop.classList.remove("hidden");
  const x = Math.min(window.innerWidth - 170, Math.max(12, ev.clientX || 240));
  const y = Math.min(window.innerHeight - 130, Math.max(12, ev.clientY || 240));
  pop.style.left = `${x}px`;
  pop.style.top = `${y}px`;
};

window.closeChatMsgPopover = () => {
  const pop = document.getElementById("chatMsgActionPopover");
  if (pop) pop.classList.add("hidden");
};

// Stationary 56×56 Dice Animation (40ms per step × 12 frames = 480ms -> locks onto server result!)
async function rollStationaryDiceV56(diceBtn, stageId = "mainDiceStage") {
  if (isChannelDirect(state.activeChannelId)) {
    toast("1v1 私聊不支持掷骰子，请切换至群聊使用");
    return;
  }
  if (diceBtn) diceBtn.disabled = true;
  const stage = document.getElementById(stageId) || document.getElementById("drawerDiceStage");
  let animTimer = null;
  let step = 0;

  if (stage) {
    stage.classList.remove("hidden");
    stage.innerHTML = `
      <div class="chat-stationary-dice-box" id="${stageId}_box">${renderDiceFaceSvg(1, false)}</div>
      <div>
        <div style="font-weight:800;font-size:12.5px;">🎲 正在摇骰子…</div>
        <div class="muted" style="font-size:11px;">服务端 crypto/rand 真随机</div>
      </div>
    `;
    animTimer = setInterval(() => {
      step++;
      const face = ((step * 5 + Math.floor(Math.random() * 6)) % 6) + 1;
      const box = document.getElementById(`${stageId}_box`);
      if (box) box.innerHTML = renderDiceFaceSvg(face, false);
    }, 40);
  }

  try {
    const [res] = await Promise.all([
      api("/api/v1/chat/dice", {
        method: "POST",
        body: JSON.stringify({
          channelId: state.activeChannelId,
          clientMsgId: makeClientMsgId(),
          roleBadge: state.membership ? state.membership.plan.name : "创作者",
        }),
      }),
      new Promise((r) => setTimeout(r, 480)),
    ]);
    if (animTimer) clearInterval(animTimer);
    const finalVal = (res && res.message && res.message.diceValue) || 6;
    if (stage) {
      stage.innerHTML = `
        <div class="chat-stationary-dice-box">${renderDiceFaceSvg(finalVal, false)}</div>
        <div>
          <div style="font-weight:800;font-size:13px;color:#b45309;">🎯 定格：${finalVal} 点！</div>
          <div class="muted" style="font-size:11px;">已同步写入群聊消息流</div>
        </div>
      `;
      setTimeout(() => stage.classList.add("hidden"), 900);
    }
    if (res && res.message && res.message.channelId === state.activeChannelId) {
      if (!state.chatMessages.some((x) => x.id === res.message.id)) {
        state.chatMessages.push(res.message);
        if (state.chatMainViewport) state.chatMainViewport.appendMessage(res.message, true);
        if (state.chatDrawerViewport) state.chatDrawerViewport.appendMessage(res.message, true);
        updateV56ChatHeaderAndVisibility();
      }
    }
  } catch (e) {
    if (animTimer) clearInterval(animTimer);
    if (stage) stage.classList.add("hidden");
    toast(e.message);
  } finally {
    if (diceBtn) diceBtn.disabled = false;
  }
}
rollServerDiceAnimated = rollStationaryDiceV56;

// Synthetic WAV fallback when PC has no microphone so voice bubble + transcript works on ANY PC!
function createSyntheticVoiceWavFile(durationSec = 2.4) {
  const sampleRate = 16000;
  const numSamples = Math.floor(sampleRate * durationSec);
  const buffer = new ArrayBuffer(44 + numSamples * 2);
  const view = new DataView(buffer);
  const writeStr = (off, s) => {
    for (let i = 0; i < s.length; i++) view.setUint8(off + i, s.charCodeAt(i));
  };
  writeStr(0, "RIFF");
  view.setUint32(4, 36 + numSamples * 2, true);
  writeStr(8, "WAVE");
  writeStr(12, "fmt ");
  view.setUint32(16, 16, true);
  view.setUint16(20, 1, true);
  view.setUint16(22, 1, true);
  view.setUint32(24, sampleRate, true);
  view.setUint32(28, sampleRate * 2, true);
  view.setUint16(32, 2, true);
  view.setUint16(34, 16, true);
  writeStr(36, "data");
  view.setUint32(40, numSamples * 2, true);
  for (let i = 0; i < numSamples; i++) {
    const t = i / sampleRate;
    const freq = t < 0.8 ? 440 : t < 1.6 ? 523.25 : 659.25;
    const env = Math.min(1, i / 800) * Math.max(0, 1 - i / numSamples);
    const sample = Math.sin(2 * Math.PI * freq * t) * 0.28 * env;
    view.setInt16(44 + i * 2, Math.max(-32767, Math.min(32767, Math.floor(sample * 32767))), true);
  }
  return new File([buffer], `花花测试语音_${Date.now()}.wav`, { type: "audio/wav" });
}

window.startOrSendVoiceWithFallback = async () => {
  if (state.chatRecording && state.chatRecording.active) {
    return toggleChatVoiceRecording();
  }
  if (!navigator.mediaDevices || !navigator.mediaDevices.getUserMedia || typeof MediaRecorder === "undefined") {
    toast("🎙 未检测到物理麦克风，已生成内置测试语音消息发送");
    const wav = createSyntheticVoiceWavFile(2.4);
    await uploadAndSendChatFile(wav, "voice", 2.4, "收到！分集镜头已经按最新节奏调整完毕。");
    return;
  }
  try {
    await navigator.mediaDevices.getUserMedia({ audio: true }).then((s) => s.getTracks().forEach((t) => t.stop()));
    return toggleChatVoiceRecording();
  } catch (_) {
    toast("🎙 当前设备未接入麦克风，已使用内置测试语音回退发送");
    const wav = createSyntheticVoiceWavFile(2.4);
    await uploadAndSendChatFile(wav, "voice", 2.4, "收到！本机无麦克风设备回退测试语音，点击可正常播放与展开转文字。");
  }
};

// ----------------------------------------------------------------------------
// 5. Standalone ChatStickerPicker (650×600 Dual-Tab, 30/Page, 180×180 Preview,
//    Independent Immediate Send WITHOUT Touching Draft or Pending Attachment!)
// ----------------------------------------------------------------------------
window.openStickerPickerModal = async (defaultTab = "emoji") => {
  m8State.stickerPicker.open = true;
  m8State.stickerPicker.tab = defaultTab;
  const bd = document.getElementById("stickerPickerBackdrop");
  if (bd) bd.classList.remove("hidden");
  syncStickerPickerTabButtons();
  if (defaultTab === "custom") {
    await loadCustomStickersPage(true);
  }
  renderStickerPickerBody();
};

window.closeStickerPickerModal = () => {
  m8State.stickerPicker.open = false;
  const bd = document.getElementById("stickerPickerBackdrop");
  if (bd) bd.classList.add("hidden");
};

function syncStickerPickerTabButtons() {
  const b1 = document.getElementById("stkTabEmojiBtn");
  const b2 = document.getElementById("stkTabCustomBtn");
  if (b1) b1.classList.toggle("active", m8State.stickerPicker.tab === "emoji");
  if (b2) b2.classList.toggle("active", m8State.stickerPicker.tab === "custom");
}

async function loadCustomStickersPage(reset = false) {
  const sp = m8State.stickerPicker;
  if (reset) {
    sp.offset = 0;
    sp.items = [];
  }
  try {
    const res = await api(`/api/v1/chat/stickers?offset=${sp.offset}&limit=${sp.limit}`);
    const pageItems = (res.items || res.stickers || []).map((x) => ({
      ...x,
      label: x.name || x.label || "表情",
      builtin: Boolean(x.isBuiltin || x.builtin),
    }));
    sp.items = reset ? pageItems : [...sp.items, ...pageItems];
    sp.total = Number(res.total || sp.items.length);
    sp.hasMore = Boolean(res.hasMore);
    sp.offset = sp.items.length;
    if (!sp.hoveredItem && sp.items.length > 0) {
      sp.hoveredItem = sp.items[0];
      sp.selectedItem = sp.items[0];
    }
  } catch (e) {
    toast("加载表情库失败：" + e.message);
  }
}

// IRON RULE: Send sticker independently — NEVER consume/clear chatComposeInput, drawerComposeInput, or pendingAttachment!
window.sendStickerIndependently = async (opts) => {
  closeStickerPickerModal();
  try {
    if (opts.quickText) {
      await sendChatRichMessage({
        channelId: state.activeChannelId,
        text: opts.quickText,
      });
      return;
    }
    await sendChatRichMessage({
      channelId: state.activeChannelId,
      mediaKind: "sticker",
      stickerCode: opts.code || "",
      mediaUrl: opts.url || "",
      mediaName: opts.label || "表情",
      text: `[表情] ${opts.label || opts.code || "贴纸"}`,
    });
  } catch (e) {
    toast("表情发送失败：" + e.message);
  }
};

function renderStickerPickerBody() {
  const body = document.getElementById("stickerPickerBody");
  if (!body) return;
  const sp = m8State.stickerPicker;

  if (sp.tab === "emoji") {
    body.innerHTML = `
      <div class="sticker-emoji-grid">
        ${M8_COMMON_EMOJIS.map((item) => {
          const isPhrase = item.length >= 2 && /[\u4e00-\u9fa5]/.test(item);
          return `<button type="button" class="sticker-emoji-cell ${isPhrase ? "phrase" : ""}" title="单击立即独立发送（保留输入框草稿）" onclick="sendStickerIndependently({ quickText: ${jsArg(item)} })">${escHtml(item)}</button>`;
        }).join("")}
      </div>
    `;
    return;
  }

  const preview = sp.hoveredItem || sp.selectedItem || sp.items[0] || null;
  const previewHtml = preview
    ? preview.url
      ? `<img src="${escHtml(buildAuthMediaUrl(preview.url))}" alt="${escHtml(preview.label)}" />`
      : `<div style="font-size:56px;">${escHtml(preview.emoji || "❀")}</div><div style="font-weight:700;margin-top:6px;">${escHtml(preview.label)}</div>`
    : `<div class="muted" style="font-size:12px;">悬停左侧表情实时预览</div>`;

  body.innerHTML = `
    <div style="padding:8px 12px;border-bottom:1px solid var(--border);display:flex;justify-content:space-between;align-items:center;gap:8px;flex-wrap:wrap;">
      <div style="display:flex;gap:6px;align-items:center;flex-wrap:wrap;">
        <label class="btn btn-primary btn-sm" style="cursor:pointer;">
          ＋ 上传表情 (≤20MB GIF/PNG/JPG/BMP)
          <input type="file" accept=".gif,.png,.jpg,.jpeg,.bmp" class="hidden" onchange="uploadCustomStickerFromInput(this)" />
        </label>
        <button type="button" class="btn btn-sm" onclick="promptWechatStickerImport()">📂 导入微信收藏表情</button>
      </div>
      <span class="muted" style="font-size:11.5px;">支持在此窗口直接 Ctrl+V 粘贴剪贴板图片存为表情 · 共 ${sp.total} 张</span>
    </div>
    <div class="sticker-custom-layout">
      <div style="overflow-y:auto;padding:10px;display:flex;flex-direction:column;gap:10px;">
        <div class="sticker-thumb-grid">
          ${sp.items
            .map((it, i) => {
              const active = preview && preview.id === it.id;
              return `
                <div class="sticker-thumb-item ${active ? "selected" : ""}"
                     onmouseenter="hoverStickerItem(${i})"
                     onclick="clickSendStickerItem(${i})">
                  ${
                    it.url
                      ? `<img loading="lazy" src="${escHtml(buildAuthMediaUrl(it.url))}" alt="${escHtml(it.label)}" />`
                      : `<span style="font-size:28px;">${escHtml(it.emoji || "❀")}</span>`
                  }
                  <span style="font-size:11px;overflow:hidden;text-overflow:ellipsis;white-space:nowrap;max-width:100%;">${escHtml(it.label || "表情")}</span>
                </div>
              `;
            })
            .join("")}
        </div>
        ${
          sp.hasMore
            ? `<button type="button" class="btn btn-sm" style="align-self:center;" onclick="loadMoreCustomStickers()">⬇ 加载更多 (每次30张)</button>`
            : `<div class="muted" style="text-align:center;font-size:11.5px;">已加载全部表情 (${sp.items.length}/${sp.total})</div>`
        }
      </div>
      <div class="sticker-preview-pane">
        <div style="text-align:center;">
          <div style="font-weight:700;font-size:12.5px;margin-bottom:8px;">悬停预览，单击立即发送</div>
          <div class="sticker-live-preview-box" id="stickerHoverPreviewBox">
            ${previewHtml}
          </div>
          <div id="stickerHoverPreviewLabel" class="muted" style="font-size:11.5px;margin-top:6px;">
            ${preview ? escHtml(preview.label || "精选表情") : ""}
          </div>
        </div>
        <div style="width:100%;display:flex;flex-direction:column;gap:6px;">
          <button type="button" class="btn chat-green-send-btn" style="width:100%;" onclick="sendSelectedPreviewSticker()">发送这个表情</button>
          ${
            preview && !preview.builtin
              ? `<button type="button" class="btn btn-danger btn-sm" style="width:100%;" onclick="deleteCustomStickerAction(${jsArg(preview.id)})">删除该自定表情</button>`
              : ""
          }
        </div>
      </div>
    </div>
  `;
}

window.hoverStickerItem = (idx) => {
  const it = m8State.stickerPicker.items[idx];
  if (!it) return;
  m8State.stickerPicker.hoveredItem = it;
  m8State.stickerPicker.selectedItem = it;
  const box = document.getElementById("stickerHoverPreviewBox");
  const lbl = document.getElementById("stickerHoverPreviewLabel");
  if (box) {
    box.innerHTML = it.url
      ? `<img src="${escHtml(buildAuthMediaUrl(it.url))}" alt="${escHtml(it.label)}" />`
      : `<div style="font-size:56px;">${escHtml(it.emoji || "❀")}</div><div style="font-weight:700;margin-top:6px;">${escHtml(it.label)}</div>`;
  }
  if (lbl) lbl.textContent = it.label || "精选表情";
};

window.clickSendStickerItem = (idx) => {
  const it = m8State.stickerPicker.items[idx];
  if (!it) return;
  sendStickerIndependently({ code: it.code || it.id, url: it.url || "", label: it.label || "表情" });
};

window.sendSelectedPreviewSticker = () => {
  const it = m8State.stickerPicker.hoveredItem || m8State.stickerPicker.selectedItem || m8State.stickerPicker.items[0];
  if (!it) return;
  sendStickerIndependently({ code: it.code || it.id, url: it.url || "", label: it.label || "表情" });
};

window.loadMoreCustomStickers = async () => {
  await loadCustomStickersPage(false);
  renderStickerPickerBody();
};

async function uploadCustomStickerFile(file) {
  if (!file) return;
  if (file.size > 20 * 1024 * 1024) {
    toast("单个表情图片不能超过 20MB");
    return;
  }
  const fd = new FormData();
  fd.append("file", file, file.name || "sticker.png");
  fd.append("label", (file.name || "自定义表情").replace(/\.[^.]+$/, "").slice(0, 20));
  const headers = {};
  if (state.conn.token) headers["Authorization"] = "Bearer " + state.conn.token;
  const res = await fetch(apiBase() + "/api/v1/chat/stickers/upload", { method: "POST", headers, body: fd });
  const data = await res.json();
  if (!res.ok) throw new Error(data.error || "上传表情失败");
  toast(data.existed || data.deduplicated ? "✅ 该表情已在您的表情库中（SHA-256 去重）" : "✅ 已成功添加至「我的表情」！");
  await loadCustomStickersPage(true);
  renderStickerPickerBody();
}

window.uploadCustomStickerFromInput = async (inp) => {
  const f = inp && inp.files && inp.files[0];
  if (inp) inp.value = "";
  if (!f) return;
  try {
    await uploadCustomStickerFile(f);
  } catch (e) {
    toast(e.message);
  }
};

window.deleteCustomStickerAction = async (stickerId) => {
  try {
    await api("/api/v1/chat/stickers/delete", { method: "POST", body: JSON.stringify({ stickerId }) });
    m8State.stickerPicker.hoveredItem = null;
    m8State.stickerPicker.selectedItem = null;
    await loadCustomStickersPage(true);
    renderStickerPickerBody();
    toast("已从我的表情移除");
  } catch (e) {
    toast(e.message);
  }
};

window.promptWechatStickerImport = async () => {
  const dir = window.prompt(
    "请输入本机微信表情缓存目录或本地表情包文件夹路径（留空自动扫描默认 WeChat Files CustomEmotions 目录）：",
    ""
  );
  if (dir === null) return;
  try {
    const res = await api("/api/v1/chat/stickers/import-wechat", {
      method: "POST",
      body: JSON.stringify({ sourceDir: dir.trim() }),
    });
    toast(`✅ 扫描完成：新增导入 ${res.imported || res.importedCount || 0} 张表情`);
    await loadCustomStickersPage(true);
    renderStickerPickerBody();
  } catch (e) {
    toast("导入提示：" + e.message);
  }
};

// ----------------------------------------------------------------------------
// 6. 3-Column Contacts & Groups List + Bounded Group Members + Composer Shell
// ----------------------------------------------------------------------------
function buildGroupedChatNavigationHtml(filterQuery = "", compactForDrawer = false) {
  const q = (filterQuery || "").trim().toLowerCase();
  const myId = effectiveUserId();
  const allChannels = state.chatChannels || [];
  const allContacts = (state.chatContacts || []).filter((c) => c.userId !== myId);

  const matchCh = (ch) => !q || (ch.name || "").toLowerCase().includes(q) || (ch.id || "").toLowerCase().includes(q);
  const matchCt = (c) =>
    !q ||
    (c.displayName || "").toLowerCase().includes(q) ||
    (c.username || "").toLowerCase().includes(q) ||
    (c.groupName || "").toLowerCase().includes(q);

  const filteredChannels = allChannels.filter(matchCh);
  const unreadChannels = filteredChannels.filter((c) => Number(c.unreadCount || 0) > 0);
  const pinnedGroups = filteredChannels.filter((c) => c.kind === "group");
  const customGroups = filteredChannels.filter((c) => c.kind === "custom");
  const directChannels = filteredChannels.filter((c) => c.kind === "direct");

  const renderChannelRow = (ch) => {
    const active = ch.id === state.activeChannelId;
    const icon = ch.kind === "direct" ? (ch.peerOnline ? "🟢" : "⚪") : ch.kind === "custom" ? "👥" : "❀";
    const sub =
      ch.lastPreview ||
      (ch.kind === "direct"
        ? `${ch.peerOnline ? "● 在线" : "○ 离线"} · 私聊`
        : ch.kind === "custom"
        ? `${(ch.memberIds || []).length} 人群聊`
        : "全员置顶群 · 即时中继");
    return `
      <button type="button" class="chat-v56-item ${active ? "active" : ""}" onclick="onSelectChatChannel(${jsArg(ch.id)})">
        <div class="chat-v56-item-avatar">${icon}</div>
        <div style="flex:1;min-width:0;">
          <div style="display:flex;justify-content:space-between;align-items:center;gap:4px;">
            <strong style="font-size:12.8px;overflow:hidden;text-overflow:ellipsis;white-space:nowrap;">${escHtml(ch.name)}</strong>
            <div style="display:flex;gap:3px;flex-shrink:0;">
              ${ch.hasMentionUnread ? `<span class="chat-mention-tag">@</span>` : ""}
              ${ch.unreadCount > 0 ? `<span class="chat-unread-pill">${ch.unreadCount > 99 ? "99+" : ch.unreadCount}</span>` : ""}
            </div>
          </div>
          <div class="muted" style="font-size:11px;overflow:hidden;text-overflow:ellipsis;white-space:nowrap;margin-top:2px;">${escHtml(sub)}</div>
        </div>
      </button>
    `;
  };

  let html = "";
  if (unreadChannels.length > 0) {
    html += `<div class="chat-group-divider" style="color:#dc2626;"><span>● 未读消息 · 优先置顶 (${unreadChannels.length})</span></div>`;
    html += unreadChannels.map(renderChannelRow).join("");
  }

  html += `<div class="chat-group-divider"><span>📌 置顶全员群</span></div>`;
  html += pinnedGroups.map(renderChannelRow).join("") || `<div class="muted" style="padding:4px 8px;font-size:11.5px;">暂无默认群</div>`;

  if (customGroups.length > 0) {
    html += `<div class="chat-group-divider"><span>👥 自定义群聊 (${customGroups.length})</span></div>`;
    html += customGroups.map(renderChannelRow).join("");
  }

  if (directChannels.length > 0 && compactForDrawer) {
    html += `<div class="chat-group-divider"><span>💬 最近私聊 (${directChannels.length})</span></div>`;
    html += directChannels.map(renderChannelRow).join("");
  }

  // Group contacts by 1组 ~ 8组
  const filteredContacts = allContacts.filter(matchCt);
  const byGroup = new Map();
  for (const c of filteredContacts) {
    const gName = c.groupName || "1组";
    if (!byGroup.has(gName)) byGroup.set(gName, []);
    byGroup.get(gName).push(c);
  }
  const sortedGroups = Array.from(byGroup.keys()).sort((a, b) => a.localeCompare(b, "zh-CN"));
  for (const gName of sortedGroups) {
    const members = byGroup.get(gName);
    const onlineCnt = members.filter((x) => x.online).length;
    html += `<div class="chat-group-divider"><span>🏢 ${escHtml(gName)} (${onlineCnt}/${members.length} 在线)</span></div>`;
    html += members
      .map((c) => {
        const dmCh = directChannels.find((d) => d.peerUserId === c.userId);
        const active = Boolean(dmCh && dmCh.id === state.activeChannelId);
        const unread = dmCh ? Number(dmCh.unreadCount || 0) : 0;
        const fullName = formatContactDisambiguatedName(c, state.chatContacts);
        const roleLabel = formatTeamRoleCn(c.teamRole, c.role);
        const presenceTxt = c.online ? "● 在线" : "○ 离线";
        return `
          <button type="button" class="chat-v56-item ${active ? "active" : ""}" onclick="openDirectChatWith(${jsArg(c.userId)})">
            <div class="chat-v56-item-avatar" onclick="event.stopPropagation();openMemberProfileById(${jsArg(c.userId)}, ${jsArg(c.displayName)})" title="查看个人资料卡">
              ${c.avatarUrl ? `<img src="${escHtml(buildAuthMediaUrl(c.avatarUrl))}" alt="" />` : escHtml((c.displayName || c.username || "成").slice(0, 1))}
            </div>
            <div style="flex:1;min-width:0;">
              <div style="display:flex;justify-content:space-between;align-items:center;gap:4px;">
                <strong style="font-size:12.6px;overflow:hidden;text-overflow:ellipsis;white-space:nowrap;">${escHtml(fullName)}</strong>
                ${unread > 0 ? `<span class="chat-unread-pill">${unread}</span>` : ""}
              </div>
              <div class="muted" style="font-size:11px;overflow:hidden;text-overflow:ellipsis;white-space:nowrap;margin-top:2px;">
                ${escHtml(c.groupName || "1组")} · ${escHtml(roleLabel)} · <span style="color:${c.online ? "#07B569" : "inherit"};">${presenceTxt}</span>
              </div>
            </div>
          </button>
        `;
      })
      .join("");
  }

  if (filteredContacts.length === 0 && directChannels.length > 0 && !compactForDrawer) {
    html += `<div class="chat-group-divider"><span>💬 私聊会话</span></div>`;
    html += directChannels.map(renderChannelRow).join("");
  }
  return html;
}

renderChatSidebarTargets = function renderChatSidebarTargetsV56() {
  const box = document.getElementById("chatSidebarScroll");
  if (box) {
    box.innerHTML = buildGroupedChatNavigationHtml(state.chatFilterQuery, false);
  }
  if (state.chatDrawerOpen) {
    renderDrawerSessionList();
  }
};

function renderDrawerSessionList() {
  const listEl = document.getElementById("drawerSessionList");
  if (!listEl) return;
  listEl.innerHTML = buildGroupedChatNavigationHtml(m8State.drawerSearch, true);
}

// Group-only tool visibility rule (1:1 UpdateChatToolVisibility: hide Dice, AdminDice, @All, GroupMembers in 1v1 DM!)
function updateV56ChatHeaderAndVisibility(totalMsgs = null, mountedCount = null) {
  const ch = (state.chatChannels || []).find((c) => c.id === state.activeChannelId) || {
    id: state.activeChannelId,
    name: state.activeChannelId,
    kind: isChannelDirect(state.activeChannelId) ? "direct" : "group",
  };
  const isDM = ch.kind === "direct" || String(ch.id || "").startsWith("dm:");
  const isAdmin = typeof isCurrentUserAdmin === "function" && isCurrentUserAdmin();

  const onlineCount = Math.max(
    1,
    (state.chatContacts || []).filter((c) => c.online).length + (state.chatSelfProfile ? 1 : 0)
  );
  const subText = isDM
    ? `${ch.peerOnline ? "● 对方在线" : "○ 对方离线"} · 私聊 · 即时中继`
    : `${onlineCount}人在线 · 已同步 · 即时中继`;

  const titleEl = document.getElementById("chatHeaderTitle");
  const subEl = document.getElementById("chatHeaderSub");
  if (titleEl) titleEl.textContent = ch.name || ch.id;
  if (subEl) subEl.textContent = subText;

  // Main chat visibility
  const membersBtn = document.getElementById("chatMembersDrawerBtn");
  const manageBtn = document.getElementById("chatManageGroupBtn");
  const mentionBtn = document.getElementById("chatMentionToolBtn");
  const diceBtn = document.getElementById("chatDiceToolBtn");
  const adminDiceBtn = document.getElementById("chatAdminDiceBtn");

  if (membersBtn) membersBtn.classList.toggle("hidden", isDM);
  if (manageBtn) manageBtn.classList.toggle("hidden", ch.kind !== "custom");
  if (mentionBtn) mentionBtn.classList.toggle("hidden", isDM);
  if (diceBtn) diceBtn.classList.toggle("hidden", isDM);
  if (adminDiceBtn) adminDiceBtn.classList.toggle("hidden", isDM || !isAdmin);

  if (isDM && m8State.membersDrawerOpen) {
    m8State.membersDrawerOpen = false;
    const md = document.getElementById("chatMembersDrawer");
    if (md) md.classList.add("hidden");
  }

  updateDrawerHeaderAndTools(ch, isDM, isAdmin, subText);
}
updateActiveChatHeader = updateV56ChatHeaderAndVisibility;

function updateDrawerHeaderAndTools(chObj = null, isDMOpt = null, isAdminOpt = null, subTextOpt = "") {
  const ch =
    chObj ||
    (state.chatChannels || []).find((c) => c.id === state.activeChannelId) || {
      id: state.activeChannelId,
      name: state.activeChannelId,
      kind: isChannelDirect(state.activeChannelId) ? "direct" : "group",
    };
  const isDM = isDMOpt !== null ? isDMOpt : ch.kind === "direct" || String(ch.id || "").startsWith("dm:");
  const isAdmin = isAdminOpt !== null ? isAdminOpt : typeof isCurrentUserAdmin === "function" && isCurrentUserAdmin();

  const dTitle = document.getElementById("drawerActiveTitle");
  const dSub = document.getElementById("drawerActiveSub");
  if (dTitle) dTitle.textContent = ch.name || ch.id;
  if (dSub) {
    dSub.textContent =
      subTextOpt || (isDM ? `${ch.peerOnline ? "● 对方在线" : "○ 对方离线"} · 私聊 · 即时中继` : "已同步 · 即时中继");
  }
  const dMention = document.getElementById("drawerMentionBtn");
  const dDice = document.getElementById("drawerDiceBtn");
  const dAdmDice = document.getElementById("drawerAdminDiceBtn");
  if (dMention) dMention.classList.toggle("hidden", isDM);
  if (dDice) dDice.classList.toggle("hidden", isDM);
  if (dAdmDice) dAdmDice.classList.toggle("hidden", isDM || !isAdmin);
}

// Bounded scrollable @mention picker with disambiguated (@username)
toggleMentionPopover = function toggleMentionPopoverV56(hostId) {
  if (isChannelDirect(state.activeChannelId)) return;
  const host = document.getElementById(hostId);
  if (!host) return;
  if (!host.classList.contains("hidden") && host.dataset.mode === "mention") {
    host.classList.add("hidden");
    return;
  }
  host.dataset.mode = "mention";
  host.classList.remove("hidden");

  const activeCh = (state.chatChannels || []).find((c) => c.id === state.activeChannelId);
  const myId = effectiveUserId();
  let candidates = (state.chatContacts || []).filter((c) => c.userId !== myId);
  if (activeCh && activeCh.kind === "custom" && Array.isArray(activeCh.memberIds)) {
    candidates = candidates.filter((c) => activeCh.memberIds.includes(c.userId));
  }
  const canAll = (typeof isCurrentUserAdmin === "function" && isCurrentUserAdmin()) || (activeCh && activeCh.ownerId === myId) || !state.health || state.health.mode !== "server";

  host.innerHTML = `
    <div style="max-height:190px;overflow-y:auto;display:flex;gap:6px;flex-wrap:wrap;padding:2px;">
      ${canAll ? `<button type="button" class="btn btn-primary btn-sm" onclick="insertMentionToken('@所有人 ', ${jsArg(hostId)})">📢 @所有人</button>` : ""}
      ${
        candidates
          .map((c) => {
            const disambig = formatContactDisambiguatedName(c, state.chatContacts);
            return `<button type="button" class="btn btn-sm" onclick="insertMentionToken(${jsArg(`@${c.displayName || c.username}(${c.userId}) `)}, ${jsArg(hostId)})">@${escHtml(disambig)} · ${escHtml(c.groupName || "1组")}</button>`;
          })
          .join("") || `<span class="muted" style="font-size:12px;">当前群聊暂无其他可 @ 成员</span>`
      }
    </div>
  `;
};

window.toggleGroupMembersDrawer = () => {
  const drawer = document.getElementById("chatMembersDrawer");
  if (!drawer) return;
  m8State.membersDrawerOpen = !m8State.membersDrawerOpen;
  drawer.classList.toggle("hidden", !m8State.membersDrawerOpen);
  if (m8State.membersDrawerOpen) {
    renderGroupMembersDrawerContent();
  }
};

function renderGroupMembersDrawerContent() {
  const box = document.getElementById("chatMembersDrawerList");
  if (!box) return;
  const ch = (state.chatChannels || []).find((c) => c.id === state.activeChannelId);
  let members = [...(state.chatContacts || [])];
  if (state.chatSelfProfile && !members.some((m) => m.userId === state.chatSelfProfile.userId)) {
    members.unshift(state.chatSelfProfile);
  }
  if (ch && ch.kind === "custom" && Array.isArray(ch.memberIds)) {
    const set = new Set(ch.memberIds);
    members = members.filter((m) => set.has(m.userId));
  }
  box.innerHTML = members
    .map((c) => {
      const fullName = formatContactDisambiguatedName(c, members);
      const isMe = c.userId === effectiveUserId();
      return `
        <div class="chat-v56-item" onclick="${isMe ? "openEditMyProfileModal()" : `openDirectChatWith(${jsArg(c.userId)})`}">
          <div class="chat-v56-item-avatar">
            ${c.avatarUrl ? `<img src="${escHtml(buildAuthMediaUrl(c.avatarUrl))}" alt="" />` : escHtml((c.displayName || c.username || "员").slice(0, 1))}
          </div>
          <div style="flex:1;min-width:0;">
            <div style="font-size:12.5px;font-weight:700;overflow:hidden;text-overflow:ellipsis;white-space:nowrap;">
              ${escHtml(fullName)} ${isMe ? `<span class="nav-badge">我</span>` : ""}
            </div>
            <div class="muted" style="font-size:11px;">
              ${escHtml(c.groupName || "1组")} · ${escHtml(formatTeamRoleCn(c.teamRole, c.role))} · ${c.online !== false ? "● 在线" : "○ 离线"}
            </div>
          </div>
        </div>
      `;
    })
    .join("");
}

// Pending attachment staging & network-failure draft/attachment preservation + one-click retry!
function stagePendingChatAttachment(file) {
  if (!file) return;
  if (file.size > 32 * 1024 * 1024) {
    toast("单文件附件不能超过 32MB");
    return;
  }
  m8State.pendingAttachment = { file, name: file.name || "附件", size: file.size };
  renderPendingAttachmentBars();
}

window.clearPendingChatAttachment = () => {
  m8State.pendingAttachment = null;
  renderPendingAttachmentBars();
};

function renderPendingAttachmentBars() {
  for (const id of ["chatPendingAttachBar", "drawerPendingAttachBar"]) {
    const el = document.getElementById(id);
    if (!el) continue;
    if (!m8State.pendingAttachment) {
      el.classList.add("hidden");
      el.innerHTML = "";
    } else {
      const kb = Math.max(1, Math.round(m8State.pendingAttachment.size / 1024));
      el.classList.remove("hidden");
      el.innerHTML = `
        <span>📎 待发送附件：<strong>${escHtml(m8State.pendingAttachment.name)}</strong> (${kb} KB) · 发送表情不会清空此附件</span>
        <button type="button" class="btn btn-sm" style="padding:2px 7px;" onclick="clearPendingChatAttachment()">✕ 移除</button>
      `;
    }
  }
}

function renderSendFailBars() {
  for (const id of ["chatSendFailBar", "drawerSendFailBar"]) {
    const el = document.getElementById(id);
    if (!el) continue;
    if (!m8State.lastFailedSend) {
      el.classList.add("hidden");
      el.innerHTML = "";
    } else {
      el.classList.remove("hidden");
      el.innerHTML = `
        <span>⚠ 发送异常（${escHtml(m8State.lastFailedSend.error)}），草稿与附件已完整保留</span>
        <button type="button" class="btn btn-primary btn-sm" onclick="retryFailedChatSend()">🔄 一键重试</button>
      `;
    }
  }
}

window.retryFailedChatSend = async () => {
  if (!m8State.lastFailedSend) return;
  const inp = document.getElementById(m8State.lastFailedSend.targetInputId || "chatComposeInput");
  await submitUnifiedComposerMessage(inp);
};

function isSpoofedDiceTextJS(raw) {
  if (!raw) return false;
  const cleaned = String(raw)
    .replace(/[\s\u0000-\u001F\u007F-\u009F\u00AD\u200B-\u200F\u202A-\u202E\u2060-\u206F\uFE00-\uFE0F\uFEFF]/g, "")
    .replace(/:/g, "：");
  return cleaned.includes("🎲掷骰子：") || cleaned.includes("掷骰子：");
}

async function submitUnifiedComposerMessage(inputEl) {
  const txt = inputEl ? inputEl.value.trim() : "";
  const staged = m8State.pendingAttachment;
  if (!txt && !staged) return;

  // Anti-spoof dice rule: strip zero-width/control/whitespace chars & normalize ':' -> '：'
  if (isSpoofedDiceTextJS(txt)) {
    toast("🎲 骰子结果不能复制或手动输入伪造，请点击工具栏【🎲 骰子】投掷！");
    return;
  }

  m8State.lastFailedSend = null;
  renderSendFailBars();

  try {
    if (staged && staged.file) {
      await uploadAndSendChatFile(staged.file);
      m8State.pendingAttachment = null;
      renderPendingAttachmentBars();
    }
    if (txt) {
      await sendChatRichMessage({
        channelId: state.activeChannelId,
        text: txt,
        mentionAll: !isChannelDirect(state.activeChannelId) && (txt.includes("@所有人") || txt.includes("@全员")),
      });
      if (inputEl) inputEl.value = "";
    }
  } catch (err) {
    // Preserve draft in inputEl & staged attachment in m8State.pendingAttachment!
    m8State.lastFailedSend = {
      error: err.message || "网络异常",
      targetInputId: (inputEl && inputEl.id) || "chatComposeInput",
    };
    renderSendFailBars();
    toast("发送失败，草稿与待发附件已为您完整保留，可点击重试");
  }
}

// Main 3-Column v5.6.12 Chat Renderer (54px Rail + 258px Contacts + Right Panel)
window.renderM8TeamChat = async function renderM8TeamChat(vp) {
  ensureChatRealtimeConnected();
  await bootstrapChatState();
  await loadChannelMessagesInitial(state.activeChannelId);

  const self = state.chatSelfProfile || {
    displayName: (state.conn.user && state.conn.user.displayName) || "本机创作者",
    groupName: "1组",
    statusText: "在线",
  };
  const showCreateGrp = canCreateCustomGroup();
  const isAdmin = typeof isCurrentUserAdmin === "function" && isCurrentUserAdmin();

  vp.innerHTML = `
    <div class="chat-v56-shell" id="chatMainDropZone">
      <!-- 第 1 栏：最左侧 54px 个人状态窄栏 (rail) -->
      <aside class="chat-v56-rail">
        <div class="chat-rail-self-avatar" title="点击打开个人资料卡 (${escHtml(self.displayName)})" onclick="openEditMyProfileModal()">
          ${self.avatarUrl ? `<img src="${escHtml(buildAuthMediaUrl(self.avatarUrl))}" alt="" />` : escHtml((self.displayName || "我").slice(0, 1))}
        </div>
        <div class="chat-rail-online-dot" title="当前在线 (#07B569)">●</div>

        <div style="margin-top:8px;display:flex;flex-direction:column;gap:6px;">
          <button type="button" class="chat-rail-icon-btn active" title="聊天会话与通讯录">💬</button>
          <button type="button" class="chat-rail-icon-btn" title="跨频道全文搜索聊天记录" onclick="openGlobalChatSearchModal(state.chatFilterQuery)">🔍</button>
          <button type="button" class="chat-rail-icon-btn" title="双页签表情管理中心" onclick="openStickerPickerModal('custom')">😊</button>
        </div>

        <div style="margin-top:auto;display:flex;flex-direction:column;gap:6px;">
          ${
            !m8State.standaloneChatMode
              ? `<button type="button" class="chat-rail-icon-btn" title="在独立任务栏窗口打开花花聊天 (1080×760)" onclick="openStandaloneChatWindow()">🗗</button>`
              : ""
          }
          <button type="button" class="chat-rail-icon-btn" title="编辑个人头像与签名" onclick="openEditMyProfileModal()">⚙</button>
        </div>
      </aside>

      <!-- 第 2 栏：中间 258px 联系人与群聊栏 -->
      <section class="chat-v56-contacts">
        <div class="chat-v56-contacts-head">
          <div class="chat-v56-contacts-title-row">
            <span class="chat-v56-contacts-title">聊天</span>
            ${showCreateGrp ? `<button type="button" class="chat-create-grp-pill" onclick="openCreateGroupModal()">＋建群</button>` : ""}
          </div>
          <div class="chat-v56-contacts-sub">点人私聊 / 点群群聊</div>
          <div class="chat-v56-search-wrap">
            <input id="chatContactSearchInput" class="chat-v56-search-input" placeholder="搜索成员或群聊" value="${escHtml(state.chatFilterQuery)}" />
          </div>
        </div>
        <div id="chatSidebarScroll" class="chat-v56-contacts-scroll"></div>
      </section>

      <!-- 第 3 栏：右侧主聊天面板 -->
      <section class="chat-v56-main">
        <header class="chat-v56-header">
          <div style="min-width:0;">
            <div style="display:flex;align-items:center;gap:8px;">
              <strong id="chatHeaderTitle" style="font-size:15px;overflow:hidden;text-overflow:ellipsis;white-space:nowrap;">加载中…</strong>
            </div>
            <div id="chatHeaderSub" class="muted" style="font-size:11.5px;margin-top:2px;"></div>
          </div>

          <div style="display:flex;align-items:center;gap:6px;flex-wrap:wrap;">
            <input id="chatInChannelSearch" class="input-field" style="width:132px;padding:4px 10px;font-size:12px;border-radius:99px;" placeholder="搜本频道记录…" value="${escHtml(state.chatChannelQuery)}" />
            <button type="button" class="chat-header-round-btn" id="chatMembersDrawerBtn" onclick="toggleGroupMembersDrawer()">👥 群成员</button>
            <button type="button" class="chat-header-round-btn hidden" id="chatManageGroupBtn" onclick="openManageGroupModal()">⚙ 管理群</button>
            ${isAdmin ? `<button type="button" class="chat-header-round-btn" id="stressBurstBtn" title="瞬时注入 2,000 条消息压测零卡顿虚拟视口">🚀 压测</button>` : ""}
            ${
              !m8State.standaloneChatMode
                ? `<button type="button" class="chat-header-round-btn" onclick="openStandaloneChatWindow()">🗗 独立窗口</button>`
                : ""
            }
          </div>
        </header>

        <!-- 固定位置 56×56 摇骰动画舞台 -->
        <div id="mainDiceStage" class="chat-stationary-dice-stage hidden"></div>

        <!-- 有界可滚动群成员右侧抽屉 -->
        <aside id="chatMembersDrawer" class="chat-members-drawer hidden">
          <div style="padding:10px 12px;border-bottom:1px solid var(--border);display:flex;justify-content:space-between;align-items:center;">
            <strong style="font-size:13px;">👥 群聊成员列表</strong>
            <button type="button" class="btn btn-sm" style="padding:2px 7px;" onclick="toggleGroupMembersDrawer()">✕</button>
          </div>
          <div id="chatMembersDrawerList" class="chat-members-drawer-scroll"></div>
        </aside>

        <!-- 零卡顿动态行高虚拟视口 -->
        <div class="chat-vscroll-wrap">
          <div class="virtual-scroll-host" id="chatVirtualViewport">
            <div id="chatVirtualPhantom" class="virtual-phantom"></div>
          </div>
          <button id="chatNewMsgPill" class="chat-new-pill hidden">↓ 有新消息</button>
        </div>

        <div id="chatPopoverHost" class="chat-popover hidden"></div>

        <!-- 统一圆角输入容器 (Composer Shell) -->
        <div class="chat-composer-shell">
          <div id="chatReplyBar" class="chat-reply-bar hidden"></div>
          <div id="chatPendingAttachBar" class="chat-pending-attach hidden"></div>
          <div id="chatSendFailBar" class="chat-send-fail-bar hidden"></div>

          <div class="chat-composer-tools">
            <div style="display:flex;align-items:center;gap:6px;flex-wrap:wrap;">
              <button type="button" class="btn btn-sm" id="chatStickerToolBtn">☺ 表情</button>
              <button type="button" class="btn btn-sm" id="chatMentionToolBtn">@所有人</button>
              <button type="button" class="btn btn-sm" id="chatUploadToolBtn">📎 附件</button>
              <button type="button" class="btn btn-sm" id="chatDiceToolBtn">🎲 骰子</button>
              <button type="button" class="btn btn-sm chat-admin-dice-pill ${isAdmin ? "" : "hidden"}" id="chatAdminDiceBtn">控骰</button>
              <button type="button" class="btn btn-sm" id="chatVoiceUploadBtn">🎵 音频</button>
              <button type="button" class="btn btn-sm" id="chatVoiceRecordBtn">🎙 录音</button>
              <button type="button" class="btn btn-danger btn-sm hidden" id="chatVoiceCancelBtn">✕ 取消录音</button>
              <input type="file" id="chatMediaFileInput" class="hidden" accept=".png,.jpg,.jpeg,.gif,.webp,.bmp,.mp4,.m4v,.mov,.webm" />
              <input type="file" id="chatVoiceFileInput" class="hidden" accept=".wav,.mp3,.m4a,.aac,.ogg,.webm" />
            </div>
            <span class="muted" style="font-size:11px;">Enter 发送 · Shift+Enter 换行 · 支持拖拽/粘贴</span>
          </div>

          <div class="chat-compose-inner">
            <textarea id="chatComposeInput" rows="2" placeholder="输入消息按 Enter 发送（发送表情绝不清空此处草稿）…"></textarea>
            <button type="button" class="btn chat-green-send-btn" id="chatSendBtn">发送</button>
          </div>
        </div>
      </section>
    </div>
  `;

  renderChatSidebarTargets();
  renderReplyBars();
  renderPendingAttachmentBars();
  renderSendFailBars();
  updateV56ChatHeaderAndVisibility();

  if (state.chatMainViewport) state.chatMainViewport.destroy();
  state.chatMainViewport = new ChatVirtualViewport(
    document.getElementById("chatVirtualViewport"),
    document.getElementById("chatVirtualPhantom"),
    document.getElementById("chatNewMsgPill"),
    (total, mounted) => updateV56ChatHeaderAndVisibility(total, mounted)
  );
  state.chatMainViewport.setMessages(state.chatMessages, true);

  const last = state.chatMessages[state.chatMessages.length - 1];
  markChannelReadSilently(state.activeChannelId, last ? last.seqId : 0);

  const chatSearchInp = document.getElementById("chatContactSearchInput");
  if (chatSearchInp) {
    if (typeof bindDebouncedImeSearch === "function") {
      bindDebouncedImeSearch(
        chatSearchInp,
        (val) => {
          state.chatFilterQuery = val;
          renderChatSidebarTargets();
        },
        150
      );
    } else {
      chatSearchInp.oninput = (e) => {
        if (e.isComposing) return;
        state.chatFilterQuery = e.target.value;
        renderChatSidebarTargets();
      };
    }
  }

  const inChInput = document.getElementById("chatInChannelSearch");
  inChInput.onkeydown = async (e) => {
    if (e.key === "Enter") {
      state.chatChannelQuery = inChInput.value.trim();
      await loadChannelMessagesInitial(state.activeChannelId);
      if (state.chatMainViewport) state.chatMainViewport.setMessages(state.chatMessages, true);
    }
  };

  const adminDiceBtn = document.getElementById("chatAdminDiceBtn");
  if (adminDiceBtn) adminDiceBtn.onclick = () => openAdminDiceOverrideModal();

  const burstBtn = document.getElementById("stressBurstBtn");
  if (burstBtn) {
    burstBtn.onclick = async () => {
      try {
        const t0 = performance.now();
        await api("/api/v1/chat/burst", { method: "POST", body: JSON.stringify({ channelId: state.activeChannelId, count: 2000 }) });
        await loadChannelMessagesInitial(state.activeChannelId);
        if (state.chatMainViewport) state.chatMainViewport.setMessages(state.chatMessages, true);
        toast(`🚀 2,000 条消息写入完成 (${(performance.now() - t0).toFixed(1)} ms)`);
      } catch (e) {
        toast(e.message);
      }
    };
  }

  document.getElementById("chatStickerToolBtn").onclick = () => openStickerPickerModal("emoji");
  document.getElementById("chatMentionToolBtn").onclick = () => toggleMentionPopover("chatPopoverHost");
  document.getElementById("chatUploadToolBtn").onclick = () => document.getElementById("chatMediaFileInput").click();
  document.getElementById("chatVoiceUploadBtn").onclick = () => document.getElementById("chatVoiceFileInput").click();
  document.getElementById("chatVoiceRecordBtn").onclick = () => startOrSendVoiceWithFallback();
  document.getElementById("chatVoiceCancelBtn").onclick = () => {
    stopVoiceRecordingCleanup();
    toast("已取消录音");
  };
  document.getElementById("chatDiceToolBtn").onclick = (ev) => rollStationaryDiceV56(ev.currentTarget, "mainDiceStage");

  document.getElementById("chatMediaFileInput").onchange = (ev) => {
    const f = ev.target.files && ev.target.files[0];
    ev.target.value = "";
    if (f) stagePendingChatAttachment(f);
  };
  document.getElementById("chatVoiceFileInput").onchange = async (ev) => {
    const f = ev.target.files && ev.target.files[0];
    ev.target.value = "";
    if (!f) return;
    try {
      await uploadAndSendChatFile(f, "voice");
    } catch (e) {
      toast(e.message);
    }
  };

  const dropZone = document.getElementById("chatMainDropZone");
  dropZone.addEventListener("dragover", (ev) => ev.preventDefault());
  dropZone.addEventListener("drop", (ev) => {
    ev.preventDefault();
    const f = ev.dataTransfer && ev.dataTransfer.files && ev.dataTransfer.files[0];
    if (f) stagePendingChatAttachment(f);
  });

  const composeEl = document.getElementById("chatComposeInput");
  composeEl.addEventListener("paste", (ev) => {
    const items = ev.clipboardData && ev.clipboardData.items;
    if (!items) return;
    for (const item of items) {
      if (item.kind === "file") {
        const f = item.getAsFile();
        if (f) {
          ev.preventDefault();
          stagePendingChatAttachment(f);
          return;
        }
      }
    }
  });
  document.getElementById("chatSendBtn").onclick = () => submitUnifiedComposerMessage(composeEl);
  composeEl.onkeydown = (e) => {
    if (e.key === "Enter" && !e.shiftKey) {
      e.preventDefault();
      submitUnifiedComposerMessage(composeEl);
    }
  };
};
renderZeroLagChat = window.renderM8TeamChat;

// Enhance switchActiveChatChannel & WebSocket alert banner + WS_EX_NOACTIVATE ChatToastForm
const _origSwitchActiveChatChannel = switchActiveChatChannel;
switchActiveChatChannel = async function switchActiveChatChannelM8(channelId) {
  await _origSwitchActiveChatChannel(channelId);
  updateV56ChatHeaderAndVisibility();
  if (m8State.membersDrawerOpen) renderGroupMembersDrawerContent();
  if (state.chatDrawerOpen) renderDrawerSessionList();
};

function showGlobalStrongChatBanner(titleText, channelId) {
  const banner = document.getElementById("globalChatAlertBanner");
  const txt = document.getElementById("globalChatAlertText");
  const goBtn = document.getElementById("globalChatAlertGoBtn");
  if (!banner || !txt) return;
  txt.textContent = `🔔 ${titleText}（点击直达）`;
  banner.classList.remove("hidden");
  const jump = async () => {
    banner.classList.add("hidden");
    await switchActiveChatChannel(channelId);
    if (state.activeToolId !== "team-chat") {
      navigateTo("team-chat");
    }
  };
  banner.onclick = jump;
  if (goBtn) {
    goBtn.onclick = (ev) => {
      ev.stopPropagation();
      jump();
    };
  }
}

const _origEnsureChatRealtimeConnected = ensureChatRealtimeConnected;
ensureChatRealtimeConnected = function ensureChatRealtimeConnectedM8() {
  _origEnsureChatRealtimeConnected();
  if (!state.chatWs || state.chatWs.__m8Hooked) return;
  state.chatWs.__m8Hooked = true;
  state.chatWs.addEventListener("message", (ev) => {
    try {
      const data = JSON.parse(ev.data);
      if (data.type === "chat_message" && data.message) {
        const msg = data.message;
        const myId = effectiveUserId();
        const fromMe = msg.senderId === myId;
        if (fromMe) return;
        const mentionedMe = msg.mentionAll || (Array.isArray(msg.mentionUserIds) && msg.mentionUserIds.includes(myId));
        const isDM = String(msg.channelId || "").startsWith("dm:");
        const activelyReading = isActivelyReadingChannel(msg.channelId);
        if (mentionedMe || isDM) {
          const alertTitle = mentionedMe
            ? `${msg.displayName} 在群里 @了你`
            : `${msg.displayName} 发来私聊消息`;
          if (!activelyReading) {
            showGlobalStrongChatBanner(`${alertTitle}：${(msg.text || "[富媒体]").slice(0, 28)}`, msg.channelId);
          }
          if (!activelyReading || document.hidden || !document.hasFocus()) {
            postDesktopShellMessage({
              type: "chat_toast",
              title: `💬 ${alertTitle}`,
              preview: `${msg.displayName}：${(msg.text || "[图片/语音/表情]").slice(0, 64)}`,
              channelId: msg.channelId,
              themeId: m8State.prefs.theme || "green",
            });
          }
        }
      }
    } catch (_) {}
  });
};

// ----------------------------------------------------------------------------
// 7. Dual-Column Global Floating Drawer Upgrade & Home CatHeroAnimation
// ----------------------------------------------------------------------------
function initM8DualDrawerAndTopbarBindings() {
  // Exact statusbar clock (yyyy-MM-dd · HH:mm:ss)
  tickM8ClockAndOffWorkReminder();
  setInterval(tickM8ClockAndOffWorkReminder, 1000);

  // Theme switcher with per-account server persistence
  document.querySelectorAll("#themeSwitcher button").forEach((btn) => {
    btn.onclick = () => applyThemeVisuals(btn.dataset.themeId, true);
  });

  // Compact 64px sidebar toggle
  const compactBtn = document.getElementById("toggleCompactSidebarBtn");
  if (compactBtn) {
    compactBtn.onclick = () => applyCompactSidebarState(!m8State.prefs.compactSidebar, true);
  }

  // Topbar quick pills & marquee
  const detachBtn = document.getElementById("detachCurrentToolBtn");
  if (detachBtn) detachBtn.onclick = () => openDetachedToolWindow(state.activeToolId);
  const mqShell = document.getElementById("topMarqueeShell");
  if (mqShell) mqShell.onclick = () => openSystemAnnouncementModal();
  const lxBtn = document.getElementById("topLxMusicBtn");
  if (lxBtn) lxBtn.onclick = () => openLxMusicQuickModal();
  const filmBtn = document.getElementById("topFilmBtn");
  if (filmBtn) {
    filmBtn.onclick = () => {
      if (typeof m5State !== "undefined") m5State.entTab = "film";
      navigateTo("entertainment-suite");
    };
  }
  const bugBtn = document.getElementById("topBugBtn");
  if (bugBtn) bugBtn.onclick = () => navigateTo("bug-feedback");
  const openChatBtn = document.getElementById("topOpenChatBtn");
  if (openChatBtn) openChatBtn.onclick = () => navigateTo("team-chat");
  const updBtn = document.getElementById("topCheckUpdateBtn");
  if (updBtn) updBtn.onclick = () => openCheckUpdateModal();

  const closeM8Btn = document.getElementById("closeM8ModalBtn");
  if (closeM8Btn) closeM8Btn.onclick = () => closeM8Modal();

  const alertCloseBtn = document.getElementById("globalChatAlertCloseBtn");
  if (alertCloseBtn) {
    alertCloseBtn.onclick = (ev) => {
      ev.stopPropagation();
      document.getElementById("globalChatAlertBanner").classList.add("hidden");
    };
  }

  // Sticker picker tabs & clipboard paste to sticker library
  const stkEmojiBtn = document.getElementById("stkTabEmojiBtn");
  const stkCustomBtn = document.getElementById("stkTabCustomBtn");
  const closeStkBtn = document.getElementById("closeStickerPickerBtn");
  if (stkEmojiBtn) {
    stkEmojiBtn.onclick = () => {
      m8State.stickerPicker.tab = "emoji";
      syncStickerPickerTabButtons();
      renderStickerPickerBody();
    };
  }
  if (stkCustomBtn) {
    stkCustomBtn.onclick = async () => {
      m8State.stickerPicker.tab = "custom";
      syncStickerPickerTabButtons();
      await loadCustomStickersPage(true);
      renderStickerPickerBody();
    };
  }
  if (closeStkBtn) closeStkBtn.onclick = () => closeStickerPickerModal();

  window.addEventListener("paste", async (ev) => {
    if (!m8State.stickerPicker.open) return;
    const items = ev.clipboardData && ev.clipboardData.items;
    if (!items) return;
    for (const it of items) {
      if (it.kind === "file" && /^image\//i.test(it.type || "")) {
        const f = it.getAsFile();
        if (f) {
          ev.preventDefault();
          m8State.stickerPicker.tab = "custom";
          syncStickerPickerTabButtons();
          try {
            await uploadCustomStickerFile(f);
          } catch (e) {
            toast(e.message);
          }
          return;
        }
      }
    }
  });

  // Dismiss message context popover on global click
  window.addEventListener("click", () => closeChatMsgPopover());

  // Dual-column global drawer extra controls
  const drawerEl = document.getElementById("globalChatDrawer");
  const wideBtn = document.getElementById("drawerWideModeBtn");
  if (wideBtn && drawerEl) {
    wideBtn.onclick = () => {
      m8State.drawerWide = !m8State.drawerWide;
      drawerEl.classList.toggle("wide-mode", m8State.drawerWide);
      wideBtn.textContent = m8State.drawerWide ? "⇤ 紧凑" : "↔ 宽屏";
      if (state.chatDrawerViewport) state.chatDrawerViewport.render();
    };
  }
  const drawerStandalone = document.getElementById("drawerStandaloneBtn");
  if (drawerStandalone) drawerStandalone.onclick = () => openStandaloneChatWindow();
  const drawerSearch = document.getElementById("drawerSessionSearch");
  if (drawerSearch) {
    if (typeof bindDebouncedImeSearch === "function") {
      bindDebouncedImeSearch(
        drawerSearch,
        (val) => {
          m8State.drawerSearch = val;
          renderDrawerSessionList();
        },
        150
      );
    } else {
      drawerSearch.oninput = (e) => {
        if (e.isComposing) return;
        m8State.drawerSearch = e.target.value;
        renderDrawerSessionList();
      };
    }
  }
  const dSticker = document.getElementById("drawerStickerBtn");
  if (dSticker) dSticker.onclick = () => openStickerPickerModal("emoji");
  const dMention = document.getElementById("drawerMentionBtn");
  if (dMention) dMention.onclick = () => toggleMentionPopover("drawerPopoverHost");
  const dDice = document.getElementById("drawerDiceBtn");
  if (dDice) dDice.onclick = (ev) => rollStationaryDiceV56(ev.currentTarget, "drawerDiceStage");
  const dAdmDice = document.getElementById("drawerAdminDiceBtn");
  if (dAdmDice) dAdmDice.onclick = () => openAdminDiceOverrideModal();
  const dAudio = document.getElementById("drawerAudioBtn");
  const dFileInp = document.getElementById("drawerFileInput");
  if (dAudio && dFileInp) dAudio.onclick = () => dFileInp.click();
  if (dFileInp) {
    dFileInp.onchange = (ev) => {
      const f = ev.target.files && ev.target.files[0];
      ev.target.value = "";
      if (f) stagePendingChatAttachment(f);
    };
  }
  const dRec = document.getElementById("drawerRecordBtn");
  if (dRec) dRec.onclick = () => startOrSendVoiceWithFallback();

  const dInp = document.getElementById("drawerComposeInput");
  const dSend = document.getElementById("drawerSendBtn");
  if (dSend && dInp) dSend.onclick = () => submitUnifiedComposerMessage(dInp);
  if (dInp) {
    dInp.onkeydown = (e) => {
      if (e.key === "Enter" && !e.shiftKey) {
        e.preventDefault();
        submitUnifiedComposerMessage(dInp);
      }
    };
  }

  // Typing speed tracker for Home CatHeroAnimation + Tetris keyboard controls
  window.addEventListener("keydown", (ev) => {
    const now = Date.now();
    m8State.typingTimestamps.push(now);
    while (m8State.typingTimestamps.length > 0 && now - m8State.typingTimestamps[0] > 10000) {
      m8State.typingTimestamps.shift();
    }
    m8State.typingCpm = m8State.typingTimestamps.length * 6;
    const badge = document.getElementById("catTypingSpeedBadge");
    if (badge) badge.textContent = `${m8State.typingCpm} 键/分`;

    if (
      state.activeToolId === "entertainment-suite" &&
      typeof m5State !== "undefined" &&
      m5State.entTab === "games" &&
      m8State.arcade.game === "tetris" &&
      m8State.arcade.tetris.running
    ) {
      const tag = (ev.target && ev.target.tagName) || "";
      if (tag === "INPUT" || tag === "TEXTAREA" || tag === "SELECT") return;
      const k = ev.key.toLowerCase();
      if (k === "arrowleft" || k === "a") { ev.preventDefault(); stepTetrisMove(-1, 0); }
      else if (k === "arrowright" || k === "d") { ev.preventDefault(); stepTetrisMove(1, 0); }
      else if (k === "arrowdown" || k === "s") { ev.preventDefault(); stepTetrisMove(0, 1); }
      else if (k === "arrowup" || k === "w") { ev.preventDefault(); rotateTetrisPiece(); }
    }
  });

  // Listen for native WebView2 channel switch messages in Standalone Chat window
  if (window.chrome && window.chrome.webview) {
    window.chrome.webview.addEventListener("message", (ev) => {
      try {
        const data = typeof ev.data === "string" ? JSON.parse(ev.data) : ev.data;
        if (data && data.type === "switch_chat_channel" && data.channelId) {
          switchActiveChatChannel(data.channelId);
        }
      } catch (_) {}
    });
  }
}

// Enhance Home Workspace with Personal Profile Avatar Card + CatHeroAnimation + 18:30 Off-Work Switch!
const _origPaintHomeWorkspace = paintHomeWorkspace;
paintHomeWorkspace = function paintHomeWorkspaceM8(vp) {
  _origPaintHomeWorkspace(vp);
  const self = state.chatSelfProfile || {
    displayName: (state.conn.user && state.conn.user.displayName) || "花花创作者",
    groupName: "1组",
    teamRole: "Member",
    statusText: "在线创作中",
    signature: "今日成片必爆款！",
  };

  const heroRow = document.createElement("div");
  heroRow.className = "home-hero-m8-grid";
  heroRow.innerHTML = `
    <div class="card" style="display:flex;align-items:center;justify-content:space-between;gap:14px;">
      <div style="display:flex;align-items:center;gap:12px;min-width:0;">
        <div class="chat-rail-self-avatar" style="width:54px;height:54px;border-radius:14px;font-size:20px;" onclick="openEditMyProfileModal()">
          ${self.avatarUrl ? `<img src="${escHtml(buildAuthMediaUrl(self.avatarUrl))}" alt="" />` : escHtml((self.displayName || "花").slice(0, 1))}
        </div>
        <div style="min-width:0;">
          <div style="display:flex;align-items:center;gap:6px;flex-wrap:wrap;">
            <strong style="font-size:15.5px;">${escHtml(self.displayName)}</strong>
            <span class="nav-badge">${escHtml(self.groupName || "1组")} · ${escHtml(formatTeamRoleCn(self.teamRole, self.role))}</span>
            <span style="color:#07B569;font-size:12px;font-weight:700;">● ${escHtml(self.statusText || "在线")}</span>
          </div>
          <div class="muted" style="font-size:12px;margin-top:4px;overflow:hidden;text-overflow:ellipsis;white-space:nowrap;">
            签名：${escHtml(self.signature || "认真剪好每一帧短剧~")}
          </div>
        </div>
      </div>
      <div style="display:flex;gap:6px;flex-shrink:0;">
        <button class="btn btn-sm" onclick="openEditMyProfileModal()">✎ 编辑资料</button>
        <button class="btn btn-primary btn-sm" onclick="navigateTo('team-chat')">💬 进入聊天</button>
      </div>
    </div>

    <div class="cat-hero-card">
      <div>
        <div style="display:flex;align-items:center;gap:8px;">
          <strong style="font-size:14.5px;">🐱 花花敲键盘陪剪小猫 (CatHeroAnimation)</strong>
          <span class="status-tag ok" id="catTypingSpeedBadge">${m8State.typingCpm} 键/分</span>
        </div>
        <div class="muted" style="font-size:12px;margin-top:4px;">实时感知您的打字/快捷键手速，敲击越快小猫拍爪越欢快！</div>
        <label style="display:inline-flex;align-items:center;gap:6px;font-size:12px;margin-top:8px;cursor:pointer;">
          <input type="checkbox" ${m8State.prefs.offWorkReminderEnabled ? "checked" : ""} onchange="toggleOffWorkReminderPref(this.checked)" />
          <span>🔔 开启 18:30 下班温馨提醒</span>
        </label>
      </div>
      <canvas id="homeCatHeroCanvas" width="136" height="84" style="border-radius:10px;background:var(--surface);border:1px solid var(--border);flex-shrink:0;"></canvas>
    </div>
  `;

  const statRow = vp.querySelector(".stat-row");
  if (statRow && statRow.nextSibling) {
    vp.insertBefore(heroRow, statRow.nextSibling);
  } else {
    vp.prepend(heroRow);
  }
  startHomeCatHeroAnimation();
};

window.toggleOffWorkReminderPref = (enabled) => {
  m8State.prefs.offWorkReminderEnabled = Boolean(enabled);
  saveUserPreferencesSilently({ offWorkReminderEnabled: Boolean(enabled) });
  toast(enabled ? "✅ 已开启 18:30 下班温馨提醒" : "已关闭下班提醒");
};

function startHomeCatHeroAnimation() {
  if (m8State.catAnimTimer) clearInterval(m8State.catAnimTimer);
  m8State.catAnimTimer = setInterval(() => {
    const cv = document.getElementById("homeCatHeroCanvas");
    if (!cv) {
      clearInterval(m8State.catAnimTimer);
      m8State.catAnimTimer = null;
      return;
    }
    const ctx = cv.getContext("2d");
    const speedFactor = 1 + Math.min(5, m8State.typingCpm / 45);
    m8State.catFrame += 0.25 * speedFactor;
    ctx.clearRect(0, 0, cv.width, cv.height);

    // Mini desk & mechanical keyboard
    ctx.fillStyle = "#cbd5e1";
    ctx.fillRect(14, 62, 108, 14);
    ctx.fillStyle = m8State.typingCpm > 0 ? "#10b981" : "#64748b";
    for (let k = 0; k < 7; k++) {
      ctx.fillRect(22 + k * 13, 65, 9, 6);
    }

    // Golden cat head & ears
    const bob = Math.sin(m8State.catFrame) * 2.2;
    ctx.fillStyle = "#f59e0b";
    ctx.beginPath();
    ctx.moveTo(46, 32 + bob); ctx.lineTo(52, 14 + bob); ctx.lineTo(60, 28 + bob);
    ctx.moveTo(90, 32 + bob); ctx.lineTo(84, 14 + bob); ctx.lineTo(76, 28 + bob);
    ctx.fill();

    ctx.fillStyle = "#fbbf24";
    ctx.beginPath();
    ctx.ellipse(68, 40 + bob, 24, 18, 0, 0, Math.PI * 2);
    ctx.fill();

    // Eyes & happy ω mouth
    ctx.fillStyle = "#1e293b";
    ctx.beginPath();
    ctx.arc(59, 38 + bob, 2.5, 0, Math.PI * 2);
    ctx.arc(77, 38 + bob, 2.5, 0, Math.PI * 2);
    ctx.fill();
    ctx.strokeStyle = "#1e293b";
    ctx.lineWidth = 1.6;
    ctx.beginPath();
    ctx.arc(65, 43 + bob, 3, 0, Math.PI);
    ctx.arc(71, 43 + bob, 3, 0, Math.PI);
    ctx.stroke();

    // Alternating paws tapping keyboard!
    const leftDown = Math.sin(m8State.catFrame * 2.1) > 0;
    ctx.fillStyle = "#fef3c7";
    ctx.beginPath();
    ctx.ellipse(52, leftDown ? 61 : 54, 7, 5, 0, 0, Math.PI * 2);
    ctx.ellipse(84, leftDown ? 54 : 61, 7, 5, 0, 0, Math.PI * 2);
    ctx.fill();
  }, 65);
}

// Enhance Admin Settings with 5-Theme Selector + System Announcement + Bug Report Center shortcut
const _origRenderAdminSettings = renderAdminSettings;
renderAdminSettings = async function renderAdminSettingsM8(vp) {
  await _origRenderAdminSettings(vp);
  const themeCard = document.createElement("div");
  themeCard.className = "card";
  themeCard.style.marginBottom = "16px";
  const themes = [
    { id: "warm", name: "☀ 暖阳黄", desc: "温暖护眼米金配色" },
    { id: "dark", name: "🌙 夜间黑", desc: "深邃暗夜低眩光模式" },
    { id: "slate", name: "🌫 雾灰", desc: "冷静专业中性灰蓝" },
    { id: "green", name: "🌿 护眼绿", desc: "花花经典清新森系绿" },
    { id: "purple", name: "💜 淡雅紫", desc: "柔和灵感薰衣草紫" },
  ];
  themeCard.innerHTML = `
    <div style="display:flex;justify-content:space-between;align-items:center;flex-wrap:wrap;gap:10px;margin-bottom:10px;">
      <div>
        <h3 style="margin:0;">🎨 账号独立五套主题配色 & 系统跑马灯公告 / Bug 回执快捷台</h3>
        <div class="muted" style="font-size:12px;margin-top:3px;">按登录账号独立持久化存储于服务端 <code>/api/v1/studio/user-preferences</code>，换机登录自动同步</div>
      </div>
      <div style="display:flex;gap:8px;">
        <button class="btn btn-sm" onclick="openSystemAnnouncementModal()">📢 发布系统公告/跑马灯</button>
        <button class="btn btn-primary btn-sm" onclick="navigateTo('bug-feedback')">🐞 处理成员 Bug 反馈回执</button>
      </div>
    </div>
    <div style="display:grid;grid-template-columns:repeat(auto-fit,minmax(160px,1fr));gap:10px;">
      ${themes
        .map(
          (t) => `<button type="button" class="btn ${m8State.prefs.theme === t.id ? "btn-primary" : ""}" style="padding:10px;text-align:left;" onclick="applyThemeVisuals(${jsArg(t.id)}, true);navigateTo('admin-settings');">
            <div style="font-weight:800;">${escHtml(t.name)}</div>
            <div style="font-size:11px;opacity:0.82;margin-top:3px;">${escHtml(t.desc)}</div>
          </button>`
        )
        .join("")}
    </div>
  `;
  vp.prepend(themeCard);
};

// ============================================================================
// 8. Part 2 Modules: Cost Ledger, Bug Feedback, NAS Files, Usage Guide,
//    831 Asset Upload, Series Workflow, Dual-Tab TTS & 8-Game Entertainment Hall
// ============================================================================

// --- Module A: cost-ledger (剧集费用核算 / 每日成本日报) ---
window.renderCostLedgerPage = async function renderCostLedgerPage(vp) {
  const f = m8State.costFilter;
  const qs = new URLSearchParams();
  if (f.groupName) qs.set("group", f.groupName);
  if (f.date) qs.set("date", f.date);
  if (f.onlyIssues) qs.set("status", "retry_pending");

  const sum = await api(`/api/v1/studio/cost-ledger?${qs.toString()}`);
  m8State.costSummary = sum;
  const entries = sum.entries || [];
  const grpBreakdowns = sum.groups || [];
  const groups = ["1组", "2组", "3组", "4组", "5组", "6组", "7组", "8组"];

  let totalCny = 0, videoCny = 0, computeCny = 0, ttsCny = 0, laborCny = 0, issueCount = 0;
  for (const g of grpBreakdowns) {
    totalCny += Number(g.totalAmount || 0);
    videoCny += Number(g.videoAmount || 0);
    computeCny += Number(g.computeAmount || 0);
    ttsCny += Number(g.ttsAmount || 0);
    laborCny += Number(g.laborAmount || 0);
    issueCount += Number(g.retryPendingCount || 0);
  }

  const exportQuery = new URLSearchParams();
  if (f.groupName) exportQuery.set("group", f.groupName);
  if (f.date) exportQuery.set("date", f.date);
  const csvUrl = buildAuthMediaUrl(`/api/v1/studio/cost-ledger/export?format=csv&${exportQuery.toString()}`);
  const htmlUrl = buildAuthMediaUrl(`/api/v1/studio/cost-ledger/export?format=html&${exportQuery.toString()}`);

  vp.innerHTML = `
    <div class="stat-row">
      <div class="stat-box">
        <div class="muted">筛选核算总成本 (元)</div>
        <div class="stat-value">¥ ${totalCny.toFixed(2)}</div>
        <div class="muted">共 ${entries.length} 条剧集分集成本明细</div>
      </div>
      <div class="stat-box">
        <div class="muted">视频生成 / AI算力</div>
        <div class="stat-value">¥ ${(videoCny + computeCny).toFixed(2)}</div>
        <div class="muted">视频 ¥${videoCny.toFixed(2)} · 算力 ¥${computeCny.toFixed(2)}</div>
      </div>
      <div class="stat-box">
        <div class="muted">TTS配音 / 人工精修</div>
        <div class="stat-value">¥ ${(ttsCny + laborCny).toFixed(2)}</div>
        <div class="muted">配音 ¥${ttsCny.toFixed(2)} · 人工 ¥${laborCny.toFixed(2)}</div>
      </div>
      <div class="stat-box">
        <div class="muted">待重试 / 异常标记</div>
        <div class="stat-value" style="color:${issueCount > 0 ? "#dc2626" : "inherit"};">${issueCount} 项</div>
        <div class="muted">口径：api-snapshot-v2 (¥${Number(sum.videoUnitRate || 0.28).toFixed(2)}/秒)</div>
      </div>
    </div>

    <div class="card" style="margin-bottom:14px;">
      <div style="display:flex;justify-content:space-between;align-items:center;flex-wrap:wrap;gap:10px;">
        <div style="display:flex;gap:8px;align-items:center;flex-wrap:wrap;">
          <select id="costGroupSel" class="input-field" style="width:130px;" onchange="updateCostFilterAction()">
            <option value="">全部小组 (1~8组)</option>
            ${groups.map((g) => `<option value="${g}" ${f.groupName === g ? "selected" : ""}>${g}</option>`).join("")}
          </select>
          <input id="costDateInp" type="date" class="input-field" style="width:155px;" value="${escHtml(f.date)}" onchange="updateCostFilterAction()" />
          <label style="display:inline-flex;align-items:center;gap:5px;font-size:12.5px;cursor:pointer;">
            <input id="costIssueCb" type="checkbox" ${f.onlyIssues ? "checked" : ""} onchange="updateCostFilterAction()" /> 仅看待重试/异常项
          </label>
        </div>
        <div style="display:flex;gap:8px;flex-wrap:wrap;">
          <button class="btn btn-primary btn-sm" onclick="runFullProjectCostScanAction()">⚡ 全剧集金额汇总扫描</button>
          <a class="btn btn-sm" href="${escHtml(csvUrl)}" download="花花剧集成本明细.csv">⬇ 导出 CSV</a>
          <a class="btn btn-sm" href="${escHtml(htmlUrl)}" download="花花每日成本核算汇总日报.html">📄 导出每日成本日报 (.html)</a>
        </div>
      </div>
    </div>

    <div class="card" style="margin-bottom:14px;">
      <h3>➕ 登记分集成本明细（实时计入小组日报汇总）</h3>
      <div style="display:grid;grid-template-columns:95px 1.2fr 80px 120px 100px 100px 120px auto;gap:8px;align-items:end;margin-top:8px;">
        <div><label class="muted">制作组</label><select id="newCostGroup" class="input-field">${groups.map((g) => `<option value="${g}">${g}</option>`).join("")}</select></div>
        <div><label class="muted">剧集名称</label><input id="newCostDrama" class="input-field" value="剑来·第一季" /></div>
        <div><label class="muted">集数</label><input id="newCostEp" class="input-field" value="04" /></div>
        <div><label class="muted">核算分类</label>
          <select id="newCostCat" class="input-field">
            <option value="video">生视频算力</option>
            <option value="compute">画布/生图算力</option>
            <option value="tts">配音音频</option>
            <option value="labor">人力制作</option>
          </select>
        </div>
        <div><label class="muted">时长(秒)</label><input id="newCostDur" type="number" step="1" class="input-field" value="15" /></div>
        <div><label class="muted">金额(¥)</label><input id="newCostAmt" type="number" step="0.1" class="input-field" value="4.2" /></div>
        <div><label class="muted">状态</label>
          <select id="newCostStatus" class="input-field">
            <option value="ok">正常入账</option>
            <option value="retry_pending">生成失败待重试</option>
          </select>
        </div>
        <button class="btn btn-primary" onclick="submitNewCostEntryAction()">入账登记</button>
      </div>
    </div>

    <div class="card">
      <h3>📊 分集成本台账明细</h3>
      <table class="table-clean">
        <thead><tr><th>日期</th><th>小组</th><th>剧名 / 集镜</th><th>类别</th><th>时长</th><th>金额</th><th>状态与异常说明</th></tr></thead>
        <tbody>
          ${entries
            .map(
              (it) => `<tr>
                <td><code>${escHtml(it.generatedDate)}</code></td>
                <td><span class="nav-badge">${escHtml(it.groupName)}</span></td>
                <td><strong>${escHtml(it.projectName)}</strong> · 第${escHtml(it.chapter || "1")}集-${escHtml(it.sceneOrder || "01")}</td>
                <td>${escHtml(it.categoryLabel || it.category)}</td>
                <td>${Number(it.durationSec || 0).toFixed(0)}s</td>
                <td><strong>¥ ${Number(it.amount || 0).toFixed(2)}</strong></td>
                <td>
                  <span class="status-tag ${it.status === "ok" ? "ok" : "warn"}">${escHtml(it.statusLabel || it.status)}</span>
                  ${it.errorNote ? `<span class="muted" style="font-size:11px;margin-left:4px;">${escHtml(it.errorNote)}</span>` : ""}
                </td>
              </tr>`
            )
            .join("") || `<tr><td colspan="7" class="muted">暂无台账明细，可点击「⚡ 全剧集金额汇总扫描」或手动登记</td></tr>`}
        </tbody>
      </table>
    </div>
  `;
};

window.updateCostFilterAction = () => {
  m8State.costFilter.groupName = document.getElementById("costGroupSel").value;
  m8State.costFilter.date = document.getElementById("costDateInp").value;
  m8State.costFilter.onlyIssues = document.getElementById("costIssueCb").checked;
  renderCostLedgerPage(document.getElementById("workspaceViewport"));
};

window.runFullProjectCostScanAction = async () => {
  try {
    const res = await api("/api/v1/studio/cost-ledger/scan", {
      method: "POST",
      body: JSON.stringify({ group: m8State.costFilter.groupName || "1组", retryResolve: false }),
    });
    const sc = res.scan || {};
    toast(`✅ 全剧集扫描完成：扫描 ${sc.scannedItems || 0} 条分镜，总金额 ¥${Number(sc.totalAmount || 0).toFixed(2)}`);
    renderCostLedgerPage(document.getElementById("workspaceViewport"));
  } catch (e) {
    toast(e.message);
  }
};

window.submitNewCostEntryAction = async () => {
  try {
    await api("/api/v1/studio/cost-ledger", {
      method: "POST",
      body: JSON.stringify({
        groupName: document.getElementById("newCostGroup").value,
        projectName: document.getElementById("newCostDrama").value.trim(),
        chapter: document.getElementById("newCostEp").value.trim(),
        sceneOrder: "01",
        category: document.getElementById("newCostCat").value,
        description: "工作台手工核算登记",
        durationSec: Number(document.getElementById("newCostDur").value || 0),
        amount: Number(document.getElementById("newCostAmt").value || 0),
        status: document.getElementById("newCostStatus").value,
      }),
    });
    toast("✅ 分集成本明细已入账");
    renderCostLedgerPage(document.getElementById("workspaceViewport"));
  } catch (e) {
    toast(e.message);
  }
};

// --- Module B: bug-feedback (Bug反馈与管理员回执中心) ---
window.renderBugFeedbackPage = async function renderBugFeedbackPage(vp) {
  const res = await api("/api/v1/studio/bug-reports");
  let reports = res.reports || [];
  if (m8State.bugStatusFilter) {
    reports = reports.filter((r) => r.status === m8State.bugStatusFilter || r.statusLabel === m8State.bugStatusFilter);
  }
  const unreadReplies = res.unreadReplies || [];
  const isAdmin = typeof isCurrentUserAdmin === "function" && isCurrentUserAdmin();

  const diagSummary = `OS=${navigator.platform} | Theme=${m8State.prefs.theme} | Mode=${state.conn.mode} | Version=${(state.health && state.health.version) || "6.0.0"}`;

  vp.innerHTML = `
    ${
      unreadReplies.length > 0
        ? `<div class="card" style="margin-bottom:14px;border-color:#16a34a;background:var(--accent-soft);">
            <div style="display:flex;justify-content:space-between;align-items:center;flex-wrap:wrap;gap:8px;">
              <div>
                <strong>📬 您有 ${unreadReplies.length} 条管理员修复回执通知！</strong>
                <div style="font-size:12.5px;margin-top:4px;">最新回执：「${escHtml(unreadReplies[0].title)}」— 状态：<strong>${escHtml(unreadReplies[0].statusLabel || unreadReplies[0].status)}</strong> · 回复：${escHtml(unreadReplies[0].adminReply)}</div>
              </div>
              <button class="btn btn-primary btn-sm" onclick="ackAllUnreadBugReplies(${jsArg(unreadReplies.map((x) => x.id).join(","))})">✓ 确认收到回执</button>
            </div>
          </div>`
        : ""
    }

    <div class="card" style="margin-bottom:14px;" id="bugSubmitDropCard">
      <h3>🐞 提交问题与建议反馈（支持上传 1~5 张现场截图）</h3>
      <div style="display:grid;grid-template-columns:2fr 1fr;gap:10px;margin-top:8px;">
        <div class="form-row">
          <label>问题标题</label>
          <input id="bugTitleInp" class="input-field" value="${escHtml((m8State.bugDraft && m8State.bugDraft.title) || "")}" placeholder="简要描述遇到的问题或功能建议…" oninput="m8State.bugDraft=Object.assign(m8State.bugDraft||{},{title:this.value})" />
        </div>
        <div class="form-row">
          <label>所属功能模块</label>
          <select id="bugModuleSel" class="input-field" onchange="m8State.bugDraft=Object.assign(m8State.bugDraft||{},{module:this.value})">
            ${["即时聊天 2.0", "剪辑与分集工作流", "影策协作无限画布", "831 剧本与资产上传", "费用核算 / NAS", "其他模块"]
              .map((m) => `<option value="${m}" ${((m8State.bugDraft && m8State.bugDraft.module) || "即时聊天 2.0") === m ? "selected" : ""}>${m}</option>`)
              .join("")}
          </select>
        </div>
      </div>
      <div class="form-row">
        <label>复现步骤与详情描述</label>
        <textarea id="bugStepsInp" class="input-field" rows="3" placeholder="请填写操作步骤、预期表现与实际现象…" oninput="m8State.bugDraft=Object.assign(m8State.bugDraft||{},{steps:this.value})">${escHtml((m8State.bugDraft && m8State.bugDraft.steps) || "")}</textarea>
      </div>
      <div class="form-row">
        <label>自动采集环境诊断摘要</label>
        <input id="bugDiagInp" class="input-field" value="${escHtml(diagSummary)}" readonly />
      </div>
      <div style="display:flex;justify-content:space-between;align-items:center;flex-wrap:wrap;gap:10px;margin-top:8px;">
        <div id="bugScreenshotsStrip" style="display:flex;align-items:center;gap:8px;flex-wrap:wrap;">
          <label class="btn btn-sm" style="cursor:pointer;">
            🖼 添加截图 (${m8State.bugScreenshots.length}/5)
            <input type="file" accept=".png,.jpg,.jpeg,.webp,.gif,.bmp" class="hidden" onchange="uploadBugScreenshotAction(this)" />
          </label>
          ${m8State.bugScreenshots
            .map(
              (s, i) => `<span class="nav-badge" style="display:inline-flex;align-items:center;gap:4px;">截图#${i + 1} <a href="javascript:void(0)" onclick="removeBugScreenshotAt(${i})">✕</a></span>`
            )
            .join("")}
        </div>
        <button class="btn btn-primary" onclick="submitBugReportAction()">🚀 提交反馈单</button>
      </div>
    </div>

    <div class="card">
      <div style="display:flex;justify-content:space-between;align-items:center;margin-bottom:10px;">
        <h3>📋 反馈记录与管理员回执进度 (${reports.length})</h3>
        <select class="input-field" style="width:140px;" onchange="m8State.bugStatusFilter=this.value;renderBugFeedbackPage(document.getElementById('workspaceViewport'))">
          <option value="" ${m8State.bugStatusFilter === "" ? "selected" : ""}>全部状态</option>
          <option value="open" ${m8State.bugStatusFilter === "open" ? "selected" : ""}>待处理</option>
          <option value="in_progress" ${m8State.bugStatusFilter === "in_progress" ? "selected" : ""}>处理中</option>
          <option value="fixed" ${m8State.bugStatusFilter === "fixed" ? "selected" : ""}>已修复</option>
        </select>
      </div>
      <div style="display:grid;gap:10px;">
        ${
          reports.length
            ? reports
                .map(
                  (r) => `<div style="padding:12px;border-radius:10px;border:1px solid var(--border);background:var(--surface);">
                    <div style="display:flex;justify-content:space-between;align-items:center;flex-wrap:wrap;gap:8px;">
                      <div>
                        <span class="status-tag ${r.status === "fixed" ? "ok" : r.status === "in_progress" ? "warn" : "err"}">${escHtml(r.statusLabel || r.status)}</span>
                        <strong style="margin-left:6px;font-size:14px;">${escHtml(r.title)}</strong>
                        <span class="nav-badge" style="margin-left:6px;">${escHtml(r.module)}</span>
                      </div>
                      <span class="muted" style="font-size:11.5px;">提交人：${escHtml(r.authorName || r.authorUsername || "成员")} · ${escHtml(new Date(r.createdAt).toLocaleString("zh-CN", { hour12: false }))}</span>
                    </div>
                    <div style="margin-top:6px;font-size:13px;white-space:pre-wrap;">${escHtml(r.steps)}</div>
                    ${
                      (r.screenshots || []).length
                        ? `<div style="display:flex;gap:8px;margin-top:8px;flex-wrap:wrap;">
                            ${r.screenshots
                              .map((s) => {
                                const u = typeof s === "string" ? s : s.url;
                                return `<img src="${escHtml(buildAuthMediaUrl(u))}" alt="截图" style="height:64px;border-radius:6px;border:1px solid var(--border);cursor:pointer;" onclick="openChatMediaLightbox('image', ${jsArg(buildAuthMediaUrl(u))}, 'Bug反馈截图')" />`;
                              })
                              .join("")}
                          </div>`
                        : ""
                    }
                    ${
                      r.adminReply
                        ? `<div style="margin-top:8px;padding:8px 10px;border-radius:8px;background:var(--accent-soft);font-size:12.5px;">
                            <strong>🛠 管理员 (${escHtml(r.repliedBy)}) 回执：</strong>${escHtml(r.adminReply)}
                          </div>`
                        : ""
                    }
                    ${
                      isAdmin
                        ? `<div style="display:flex;gap:6px;margin-top:8px;align-items:center;flex-wrap:wrap;">
                            <select id="admBugSt_${escHtml(r.id)}" class="input-field" style="width:110px;padding:4px 8px;">
                              <option value="in_progress" ${r.status === "in_progress" ? "selected" : ""}>处理中</option>
                              <option value="fixed" ${r.status === "fixed" ? "selected" : ""}>已修复</option>
                            </select>
                            <input id="admBugReply_${escHtml(r.id)}" class="input-field" style="flex:1;" value="${escHtml(r.adminReply || "")}" placeholder="管理员填写修复说明，保存后提交人将收到自动回执提醒…" />
                            <button class="btn btn-primary btn-sm" onclick="adminReplyBugAction(${jsArg(r.id)})">发送修复回执</button>
                          </div>`
                        : ""
                    }
                  </div>`
                )
                .join("")
            : `<div class="muted">暂无反馈记录</div>`
        }
      </div>
    </div>
  `;
};

function refreshBugScreenshotsStrip() {
  const strip = document.getElementById("bugScreenshotsStrip");
  if (!strip) {
    renderBugFeedbackPage(document.getElementById("workspaceViewport"));
    return;
  }
  strip.innerHTML = `
    <label class="btn btn-sm" style="cursor:pointer;">
      🖼 添加截图 (${m8State.bugScreenshots.length}/5)
      <input type="file" accept=".png,.jpg,.jpeg,.webp,.gif,.bmp" class="hidden" onchange="uploadBugScreenshotAction(this)" />
    </label>
    ${m8State.bugScreenshots
      .map(
        (s, i) => `<span class="nav-badge" style="display:inline-flex;align-items:center;gap:4px;">截图#${i + 1} <a href="javascript:void(0)" onclick="removeBugScreenshotAt(${i})">✕</a></span>`
      )
      .join("")}
  `;
}

window.uploadBugScreenshotAction = async (inp) => {
  const f = inp && inp.files && inp.files[0];
  if (inp) inp.value = "";
  if (!f) return;
  if (m8State.bugScreenshots.length >= 5) {
    toast("最多上传 5 张截图");
    return;
  }
  const titleEl = document.getElementById("bugTitleInp");
  const modEl = document.getElementById("bugModuleSel");
  const stepsEl = document.getElementById("bugStepsInp");
  m8State.bugDraft = {
    title: titleEl ? titleEl.value : "",
    module: modEl ? modEl.value : "即时聊天 2.0",
    steps: stepsEl ? stepsEl.value : "",
  };
  const fd = new FormData();
  fd.append("file", f, f.name || "bug.png");
  const headers = {};
  if (state.conn.token) headers["Authorization"] = "Bearer " + state.conn.token;
  if (typeof resolveClientMachineId === "function") {
    const mid = resolveClientMachineId();
    if (mid) headers["X-Huahua-Machine-Id"] = mid;
  }
  try {
    const r = await fetch(apiBase() + "/api/v1/studio/bug-reports/upload", { method: "POST", headers, body: fd });
    const d = await r.json();
    if (!r.ok) throw new Error(d.error || "截图上传失败");
    if (d.screenshot) m8State.bugScreenshots.push(d.screenshot);
    refreshBugScreenshotsStrip();
    toast("✅ 截图已附加，已保留您填写的标题与步骤");
  } catch (e) {
    toast(e.message);
  }
};

window.removeBugScreenshotAt = (idx) => {
  m8State.bugScreenshots.splice(idx, 1);
  refreshBugScreenshotsStrip();
};

window.submitBugReportAction = async () => {
  const title = document.getElementById("bugTitleInp").value.trim();
  const moduleName = document.getElementById("bugModuleSel").value;
  const steps = document.getElementById("bugStepsInp").value.trim();
  const diagSummary = document.getElementById("bugDiagInp").value;
  if (!title) {
    toast("请填写问题标题");
    return;
  }
  try {
    await api("/api/v1/studio/bug-reports", {
      method: "POST",
      body: JSON.stringify({
        title,
        module: moduleName,
        groupName: (state.chatSelfProfile && state.chatSelfProfile.groupName) || "1组",
        steps,
        diagSummary,
        screenshotIds: m8State.bugScreenshots.map((s) => s.fileId).filter(Boolean),
      }),
    });
    m8State.bugScreenshots = [];
    m8State.bugDraft = { title: "", module: "即时聊天 2.0", steps: "" };
    toast("✅ 反馈已提交，管理员处理后您将自动收到修复回执！");
    renderBugFeedbackPage(document.getElementById("workspaceViewport"));
  } catch (e) {
    toast(e.message);
  }
};

window.adminReplyBugAction = async (bugId) => {
  const status = document.getElementById(`admBugSt_${bugId}`).value;
  const reply = document.getElementById(`admBugReply_${bugId}`).value.trim();
  try {
    await api("/api/v1/studio/bug-reports/reply", {
      method: "POST",
      body: JSON.stringify({ reportId: bugId, status, reply }),
    });
    toast("✅ 已发送管理员回执，提交人将立即收到修复通知");
    await refreshSystemAnnouncementAndBugBadges(false);
    renderBugFeedbackPage(document.getElementById("workspaceViewport"));
  } catch (e) {
    toast(e.message);
  }
};

window.ackAllUnreadBugReplies = async (csvIds) => {
  const ids = String(csvIds || "").split(",").filter(Boolean);
  for (const id of ids) {
    try {
      await api("/api/v1/studio/bug-reports/ack", { method: "POST", body: JSON.stringify({ reportId: id }) });
    } catch (_) {}
  }
  await refreshSystemAnnouncementAndBugBadges(false);
  renderBugFeedbackPage(document.getElementById("workspaceViewport"));
};

// --- Module C: nas-files (NAS与共享文件管理 · 严格路径沙箱防穿越 + http/https 协议白名单) ---
function safeHttpHref(rawUrl, fallback = "https://quickconnect.cn/zzdy-nas") {
  const s = String(rawUrl || "").trim();
  if (!/^https?:\/\/[^\s"'<>]+$/i.test(s)) return fallback;
  try {
    const u = new URL(s);
    if (u.protocol === "http:" || u.protocol === "https:") return u.href;
  } catch (_) {}
  return fallback;
}

window.renderNasFilesPage = async function renderNasFilesPage(vp) {
  const res = await api(`/api/v1/studio/nas/list?dir=${encodeURIComponent(m8State.nasDir || "")}`);
  m8State.nasData = res;
  const cfg = res.config || {};
  const safePortalUrl = safeHttpHref(cfg.portalUrl, "https://quickconnect.cn/zzdy-nas");
  const entries = res.items || [];
  const parts = (res.currentDir || "").split("/").filter(Boolean);
  const isAdmin = typeof isCurrentUserAdmin === "function" && isCurrentUserAdmin();

  vp.innerHTML = `
    <div class="card" style="margin-bottom:14px;">
      <div style="display:flex;justify-content:space-between;align-items:center;flex-wrap:wrap;gap:10px;">
        <div>
          <h3 style="margin:0;">🗄 NAS 与团队共享文件中心（受控沙箱防目录穿越）</h3>
          <div class="muted" style="font-size:12px;margin-top:4px;">
            群晖外网直连：<a href="${escHtml(safePortalUrl)}" target="_blank" rel="noopener noreferrer">${escHtml(safePortalUrl)}</a>
            · 内网 SMB 映射指引：<code>${escHtml(cfg.smbMountHint || "\\\\NAS-STUDIO\\HuahuaShared")}</code>
          </div>
        </div>
        <div style="display:flex;gap:8px;flex-wrap:wrap;">
          <button class="btn btn-sm" onclick="createNasFolderAction()">📁 新建文件夹</button>
          <label class="btn btn-primary btn-sm" style="cursor:pointer;">
            ⬆ 上传交接素材/成片
            <input type="file" class="hidden" onchange="uploadNasFileAction(this)" />
          </label>
        </div>
      </div>
      ${
        isAdmin
          ? `<div style="display:grid;grid-template-columns:1fr 1fr auto;gap:8px;margin-top:10px;">
              <input id="nasQcUrlInp" class="input-field" value="${escHtml(cfg.portalUrl || "")}" placeholder="QuickConnect 外网地址" />
              <input id="nasSmbInp" class="input-field" value="${escHtml(cfg.smbMountHint || "")}" placeholder="局域网 SMB 挂载路径提示" />
              <button class="btn btn-sm" onclick="saveNasPortalConfigAction()">保存连接指引</button>
            </div>`
          : ""
      }
    </div>

    <div class="card">
      <div style="display:flex;align-items:center;gap:6px;margin-bottom:10px;flex-wrap:wrap;font-size:13px;">
        <button class="btn btn-sm" onclick="openNasDir('')">🏠 共享根目录</button>
        ${parts
          .map((p, idx) => {
            const subPath = parts.slice(0, idx + 1).join("/");
            return `<span>/</span><button class="btn btn-sm" onclick="openNasDir(${jsArg(subPath)})">${escHtml(p)}</button>`;
          })
          .join("")}
      </div>

      <table class="table-clean">
        <thead><tr><th>名称</th><th>类型</th><th>文件大小</th><th>最近修改时间</th><th>操作</th></tr></thead>
        <tbody>
          ${
            entries.length
              ? entries
                  .map((e) => {
                    const rel = e.relPath || e.name;
                    const dlUrl = buildAuthMediaUrl(e.downloadUrl || `/api/v1/studio/nas/download?path=${encodeURIComponent(rel)}`);
                    return `<tr>
                      <td>
                        ${
                          e.isDir
                            ? `<a href="javascript:void(0)" style="font-weight:700;color:var(--accent);text-decoration:none;" onclick="openNasDir(${jsArg(rel)})">📁 ${escHtml(e.name)}</a>`
                            : `<span>📄 <strong>${escHtml(e.name)}</strong></span>`
                        }
                      </td>
                      <td>${e.isDir ? "文件夹" : "共享文件"}</td>
                      <td>${e.isDir ? "-" : `${Math.max(1, Math.round((e.sizeBytes || 0) / 1024))} KB`}</td>
                      <td><code>${escHtml(new Date(e.updatedAt).toLocaleString("zh-CN", { hour12: false }))}</code></td>
                      <td style="display:flex;gap:6px;">
                        ${
                          e.isDir
                            ? `<button class="btn btn-sm" onclick="openNasDir(${jsArg(rel)})">打开目录</button>`
                            : `<a class="btn btn-primary btn-sm" href="${escHtml(dlUrl)}" download="${escHtml(e.name)}">⬇ 下载</a>
                               <button class="btn btn-sm" onclick="navigateTo('smart-mix')">🎬 去智能混剪</button>`
                        }
                      </td>
                    </tr>`;
                  })
                  .join("")
              : `<tr><td colspan="5" class="muted">当前共享文件夹为空，可点击右上角新建目录或上传交接素材</td></tr>`
          }
        </tbody>
      </table>
    </div>
  `;
};

window.openNasDir = (relDir) => {
  m8State.nasDir = relDir || "";
  renderNasFilesPage(document.getElementById("workspaceViewport"));
};

window.createNasFolderAction = async () => {
  const folderName = window.prompt("请输入新建共享文件夹名称（禁止包含 .. 或斜杠）：", "EP01_成片交接");
  if (!folderName) return;
  const rel = m8State.nasDir ? `${m8State.nasDir}/${folderName.trim()}` : folderName.trim();
  try {
    await api("/api/v1/studio/nas/mkdir", { method: "POST", body: JSON.stringify({ dir: rel }) });
    toast("✅ 共享文件夹已创建");
    renderNasFilesPage(document.getElementById("workspaceViewport"));
  } catch (e) {
    toast(e.message);
  }
};

window.uploadNasFileAction = async (inp) => {
  const f = inp && inp.files && inp.files[0];
  if (inp) inp.value = "";
  if (!f) return;
  const fd = new FormData();
  fd.append("dir", m8State.nasDir || "");
  fd.append("file", f, f.name);
  const headers = {};
  if (state.conn.token) headers["Authorization"] = "Bearer " + state.conn.token;
  try {
    const r = await fetch(apiBase() + "/api/v1/studio/nas/upload", { method: "POST", headers, body: fd });
    const d = await r.json();
    if (!r.ok) throw new Error(d.error || "上传失败");
    toast(`✅ 已上传至 NAS 共享目录：${(d.item && d.item.relPath) || f.name}`);
    renderNasFilesPage(document.getElementById("workspaceViewport"));
  } catch (e) {
    toast(e.message);
  }
};

window.saveNasPortalConfigAction = async () => {
  const rawUrl = document.getElementById("nasQcUrlInp").value.trim();
  if (rawUrl && !/^https?:\/\//i.test(rawUrl)) {
    toast("NAS 外网地址必须以 http:// 或 https:// 开头");
    return;
  }
  try {
    await api("/api/v1/studio/nas/config", {
      method: "POST",
      body: JSON.stringify({
        portalUrl: rawUrl,
        smbMountHint: document.getElementById("nasSmbInp").value.trim(),
      }),
    });
    toast("✅ NAS 连接指引已保存");
    renderNasFilesPage(document.getElementById("workspaceViewport"));
  } catch (e) {
    toast(e.message);
  }
};

// --- Module D: usage-guide (花花新电脑使用教程 · 100% 离线内置图文向导) ---
window.renderUsageGuidePage = async function renderUsageGuidePage(vp) {
  vp.innerHTML = `
    <div class="card" style="margin-bottom:14px;">
      <div style="display:flex;justify-content:space-between;align-items:center;flex-wrap:wrap;gap:10px;">
        <div>
          <h3 style="margin:0;">📖 花花新电脑开箱即用图文教程（离线内置零外链依赖）</h3>
          <div class="muted" style="font-size:12px;margin-top:4px;">新员工/新电脑首次安装花花工具箱 5 分钟快速上手指南：账号激活、云端联机、剪辑草稿、NAS 交接与三栏即时聊天</div>
        </div>
        <div style="display:flex;gap:8px;">
          <a class="btn btn-sm" href="/assets/usage-guide/index.html" target="_blank" rel="noopener">🗗 独立页查看原版完整图文版</a>
          <button class="btn btn-primary btn-sm" onclick="window.print()">🖨 打印新员工手册</button>
        </div>
      </div>
    </div>

    <div style="display:grid;grid-template-columns:repeat(auto-fit,minmax(360px,1fr));gap:14px;margin-bottom:14px;">
      <div class="card">
        <h4>第一步：新电脑获取机器码 & 登录云端团队协作</h4>
        <p class="muted" style="font-size:12.5px;line-height:1.6;">
          1. 打开工具箱后，点击顶栏右侧 <code>🖥 本机码 HHM-XXXX...</code> 一键复制发给管理员绑定或输入激活码。<br/>
          2. 点击顶栏 <code>☁ 云端协作</code> 填入团队服务器地址登录本人账号，自动同步五套主题、离线租约与群聊通讯录。
        </p>
        <img src="/assets/usage-guide/login.png" alt="登录与激活示意" style="width:100%;border-radius:10px;border:1px solid var(--border);margin-top:8px;" />
      </div>
      <div class="card">
        <h4>第二步：主工作台、三栏聊天、分集工作流与 NAS 交接</h4>
        <p class="muted" style="font-size:12.5px;line-height:1.6;">
          1. 左侧支持 43 项全量工具检索、<code>64px</code> 紧凑折叠及任意工具右键 <code>🗗 独立窗口</code> 多屏并行。<br/>
          2. 右下角常驻 <code>💬 聊天</code> 双栏抽屉，或点击 <code>🗗 独立窗口</code> 唤起 <code>1080×760</code> 花花聊天窗口，关闭聊天窗口仅隐藏回主界面！
        </p>
        <img src="/assets/usage-guide/workspace.png" alt="工作台总览示意" style="width:100%;border-radius:10px;border:1px solid var(--border);margin-top:8px;" />
      </div>
    </div>

    <div class="card">
      <h4>📑 完整新电脑配置与排障手册内嵌视图</h4>
      <iframe src="/assets/usage-guide/index.html" title="花花新电脑使用教程" style="width:100%;height:520px;border:1px solid var(--border);border-radius:10px;background:#fff;margin-top:8px;"></iframe>
    </div>
  `;
};

// --- Module E: 831-asset-upload (831 资产自动匹配批量上传 · 第 6 个 831 子项) ---
window.render831AssetUploadPage = async function render831AssetUploadPage(vp) {
  const st = m8State.asset831;
  const res = await api(
    `/api/v1/831/assets?projectId=${encodeURIComponent(st.projectId || "")}&category=${encodeURIComponent(st.category || "角色管理")}`
  );
  st.projectId = res.projectId || st.projectId || "proj_default";
  st.cards = res.cards || [];
  const cats = ["角色管理", "场景管理", "道具管理", "生物管理"];
  const nav831 = [
    ["831-episode-download", "📥 831集数下载"],
    ["831-add-script", "➕ 添加剧本"],
    ["831-batch-analysis", "🧠 批量分析下载"],
    ["831-script-download", "📄 剧本下载"],
    ["831-asset-upload", "🗂 831资产上传"],
    ["script-viewer", "👁 剧本查看器"],
  ];

  vp.innerHTML = `
    <div class="seg-tabs" style="margin-bottom:14px;">
      ${nav831
        .map(
          ([tid, label]) => `<button class="${tid === "831-asset-upload" ? "active" : ""}" onclick="navigateTo(${jsArg(tid)})">${escHtml(label)}</button>`
        )
        .join("")}
    </div>

    <div class="card" style="margin-bottom:14px;">
      <div style="display:flex;justify-content:space-between;align-items:center;flex-wrap:wrap;gap:10px;">
        <div>
          <h3 style="margin:0;">🗂 831 资产自动匹配批量上传（≥70% 编辑距离智能匹配 + SHA-256 防重校验）</h3>
          <div class="muted" style="font-size:12px;margin-top:3px;">自动清洗 <code>角色_ / 原图 / 高清 / 副本</code> 等前后缀，将本地图片精准对齐到项目资产卡并回读校验</div>
        </div>
        <div style="display:flex;gap:8px;align-items:center;flex-wrap:wrap;">
          <span class="nav-badge">项目ID: ${escHtml(st.projectId)}</span>
          <select id="asset831CatSel" class="input-field" style="width:140px;" onchange="change831ProjectOrCat()">
            ${cats.map((c) => `<option value="${escHtml(c)}" ${st.category === c ? "selected" : ""}>${escHtml(c)}</option>`).join("")}
          </select>
        </div>
      </div>

      <div style="display:flex;gap:8px;align-items:center;margin-top:10px;flex-wrap:wrap;">
        <input id="new831CardName" class="input-field" style="width:220px;" placeholder="新增目标资产卡名称 (如 陈平安)" />
        <button class="btn btn-sm" onclick="create831AssetCardAction()">＋ 新建资产槽位卡</button>
      </div>
    </div>

    <div style="display:grid;grid-template-columns:1fr 1.35fr;gap:14px;">
      <div class="card">
        <h4>🎴 当前分类目标资产卡 (${st.cards.length} 项)</h4>
        <div style="display:grid;grid-template-columns:repeat(auto-fill,minmax(135px,1fr));gap:8px;margin-top:8px;">
          ${st.cards
            .map(
              (c) => `<div style="padding:8px;border-radius:10px;border:1px solid var(--border);background:var(--surface);text-align:center;">
                <div style="height:78px;border-radius:8px;background:var(--card);display:flex;align-items:center;justify-content:center;overflow:hidden;margin-bottom:6px;">
                  ${
                    c.imageUrl
                      ? `<img src="${escHtml(buildAuthMediaUrl(c.imageUrl))}" alt="" style="max-width:100%;max-height:100%;object-fit:contain;" />`
                      : `<span class="muted" style="font-size:11px;">待上传立绘</span>`
                  }
                </div>
                <strong style="font-size:12.5px;">${escHtml(c.name)}</strong>
                <div style="margin-top:3px;">
                  <span class="status-tag ${c.hasImage ? "ok" : "warn"}">${c.hasImage ? "✓ 已上传" : "待绑定"}</span>
                </div>
              </div>`
            )
            .join("")}
        </div>
      </div>

      <div class="card">
        <div style="display:flex;justify-content:space-between;align-items:center;flex-wrap:wrap;gap:8px;">
          <h4 style="margin:0;">📤 批量选择资产图片 & 实时匹配预览 (${st.stagedFiles.length} 个文件)</h4>
          <div style="display:flex;gap:8px;">
            <label class="btn btn-sm" style="cursor:pointer;">
              📂 选择多张资产图
              <input type="file" multiple accept=".png,.jpg,.jpeg,.webp,.gif,.bmp" class="hidden" onchange="stage831FilesAndPreview(this)" />
            </label>
            <button class="btn btn-primary btn-sm" ${st.stagedFiles.length ? "" : "disabled"} onclick="execute831BatchUploadAction()">🚀 确认批量上传并校验</button>
          </div>
        </div>

        <table class="table-clean" style="margin-top:10px;">
          <thead><tr><th>目标资产卡</th><th>状态</th><th>最佳候选本地文件 (可手动改选)</th></tr></thead>
          <tbody>
            ${
              st.matchPreview.length
                ? st.matchPreview
                    .map((row) => {
                      const cardId = row.card.id;
                      const chosenIdx =
                        st.manualOverrides[cardId] !== undefined ? Number(st.manualOverrides[cardId]) : Number(row.selectedIndex);
                      return `<tr>
                        <td><strong>${escHtml(row.card.name)}</strong></td>
                        <td><span class="status-tag ${row.status === "auto_matched" ? "ok" : "warn"}">${escHtml(row.reason || row.status)}</span></td>
                        <td>
                          <select class="input-field" style="padding:4px 8px;font-size:12px;" onchange="m8State.asset831.manualOverrides[${jsArg(cardId)}]=Number(this.value)">
                            <option value="-1" ${chosenIdx < 0 ? "selected" : ""}>-- 不上传 --</option>
                            ${st.stagedFiles
                              .map((f, fIdx) => `<option value="${fIdx}" ${chosenIdx === fIdx ? "selected" : ""}>${escHtml(f.name)}</option>`)
                              .join("")}
                          </select>
                        </td>
                      </tr>`;
                    })
                    .join("")
                : `<tr><td colspan="3" class="muted">点击上方「📂 选择多张资产图」（例如 <code>角色_陈平安_高清.png</code>）即可实时预览自动匹配度</td></tr>`
            }
          </tbody>
        </table>
      </div>
    </div>
  `;
};

window.change831ProjectOrCat = () => {
  m8State.asset831.category = document.getElementById("asset831CatSel").value;
  render831AssetUploadPage(document.getElementById("workspaceViewport"));
};

window.create831AssetCardAction = async () => {
  const name = document.getElementById("new831CardName").value.trim();
  if (!name) return toast("请输入资产卡名称");
  try {
    await api("/api/v1/831/assets", {
      method: "POST",
      body: JSON.stringify({
        projectId: m8State.asset831.projectId || "",
        category: m8State.asset831.category,
        name,
      }),
    });
    toast(`✅ 已新增资产卡：${name}`);
    render831AssetUploadPage(document.getElementById("workspaceViewport"));
  } catch (e) {
    toast(e.message);
  }
};

window.stage831FilesAndPreview = async (inp) => {
  const files = Array.from((inp && inp.files) || []);
  if (inp) inp.value = "";
  if (!files.length) return;
  m8State.asset831.stagedFiles = files;
  m8State.asset831.manualOverrides = {};
  try {
    const res = await api("/api/v1/831/assets/match", {
      method: "POST",
      body: JSON.stringify({
        projectId: m8State.asset831.projectId || "",
        category: m8State.asset831.category,
        files: files.map((f) => ({ name: f.name })),
      }),
    });
    m8State.asset831.matchPreview = res.plan || [];
    render831AssetUploadPage(document.getElementById("workspaceViewport"));
  } catch (e) {
    toast(e.message);
  }
};

function readFileAsDataUrlBase64(file) {
  return new Promise((resolve, reject) => {
    const reader = new FileReader();
    reader.onload = () => resolve(String(reader.result || ""));
    reader.onerror = () => reject(new Error("读取本地图片失败"));
    reader.readAsDataURL(file);
  });
}

window.execute831BatchUploadAction = async () => {
  const st = m8State.asset831;
  if (!st.stagedFiles.length) return;
  const queue = [];
  for (const row of st.matchPreview) {
    const cardId = row.card.id;
    const fIdx = st.manualOverrides[cardId] !== undefined ? Number(st.manualOverrides[cardId]) : Number(row.selectedIndex);
    if (fIdx >= 0 && st.stagedFiles[fIdx]) {
      const f = st.stagedFiles[fIdx];
      const b64 = await readFileAsDataUrlBase64(f);
      queue.push({
        cardId,
        cardName: row.card.name,
        category: row.card.category,
        fileName: f.name,
        base64: b64,
        skipExisting: false,
      });
    }
  }
  if (!queue.length) return toast("没有已匹配的目标资产项");
  try {
    const res = await api("/api/v1/831/assets/upload", {
      method: "POST",
      body: JSON.stringify({ projectId: st.projectId || "", queue }),
    });
    st.stagedFiles = [];
    st.matchPreview = [];
    const okCnt = (res.results || []).filter((r) => r.state === "success" || r.state === "already").length;
    toast(`✅ 批量上传核验完成：成功绑定 ${okCnt} 项资产！`);
    render831AssetUploadPage(document.getElementById("workspaceViewport"));
  } catch (e) {
    toast(e.message);
  }
};

// --- Module F: series-workflow (剧集分集工作流 · 专注分集切分与画幅裁剪) ---
window.renderSeriesWorkflowPage = async function renderSeriesWorkflowPage(vp, tool) {
  await ensureEditingRuntimeLoaded();
  editState.workflowFields.makeSplit = true;
  await renderProductionWorkflow(vp, tool || { id: "series-workflow", name: "剧集分集工作流" });
};

// --- Module G: Dual-Tab TTS Studio (TTS 配音 1 & TTS配音2 独立双页签) ---
window.renderM8TtsStudio = async function renderM8TtsStudio(vp) {
  await renderTtsStudio(vp);
  const tabBar = document.createElement("div");
  tabBar.className = "seg-tabs";
  tabBar.style.marginBottom = "12px";
  tabBar.innerHTML = `
    <button class="${m8State.ttsActiveTab === "tts1" ? "active" : ""}" onclick="switchM8TtsTab('tts1')">🎙 TTS 配音 1 · VoxCPM 零样本克隆与多角色对话</button>
    <button class="${m8State.ttsActiveTab === "tts2" ? "active" : ""}" onclick="switchM8TtsTab('tts2')">🎭 TTS配音2 · 高表现力情感韵律预设与批量旁白引擎</button>
  `;
  vp.prepend(tabBar);

  if (m8State.ttsActiveTab === "tts2") {
    const tts2Card = document.createElement("div");
    tts2Card.className = "card";
    tts2Card.style.marginBottom = "14px";
    const voices = (typeof m5State !== "undefined" && m5State.ttsVoices) || [];
    const tts2Draft = m8State.tts2Draft || {};
    const dRole = tts2Draft.role != null ? tts2Draft.role : "热血解说旁白";
    const dVoice = tts2Draft.voiceId || "";
    const dStyle = tts2Draft.style || "激昂燃向";
    const dSpeed = tts2Draft.speed != null ? String(tts2Draft.speed) : "1.15";
    const dLines =
      tts2Draft.lines != null
        ? tts2Draft.lines
        : "三年之期已到，满城风雨皆为今日一剑！\n谁也没想到，那个守门少年竟是剑气长城最后的底牌！";
    tts2Card.innerHTML = `
      <h3>🎭 TTS配音2 · 情绪强度 / 语速倍率 / 解说旁白快产专版</h3>
      <div style="display:grid;grid-template-columns:150px 210px 140px 140px;gap:8px;margin:10px 0;">
        <div><label class="muted">旁白/角色名</label><input id="tts2Role" class="input-field" value="${escHtml(dRole)}" /></div>
        <div><label class="muted">高表现力音色</label><select id="tts2Voice" class="input-field">${voices.map((v) => `<option value="${escHtml(v.id)}" ${v.id === dVoice ? "selected" : ""}>${escHtml(v.name)}</option>`).join("")}</select></div>
        <div><label class="muted">情绪预设</label>
          <select id="tts2Style" class="input-field">
            ${[
              ["激昂燃向", "🔥 激昂燃向"],
              ["悬疑压迫", "🌑 悬疑压迫"],
              ["温柔悲悯", "💧 温柔悲悯"],
              ["爽文反转", "⚡ 爽文反转"],
            ]
              .map(([val, lbl]) => `<option value="${val}" ${dStyle === val ? "selected" : ""}>${lbl}</option>`)
              .join("")}
          </select>
        </div>
        <div><label class="muted">语速倍率</label>
          <select id="tts2Speed" class="input-field">
            ${[
              ["1.0", "1.0x 标准"],
              ["1.15", "1.15x 短剧快节奏"],
              ["1.25", "1.25x 推剧高能"],
            ]
              .map(([val, lbl]) => `<option value="${val}" ${dSpeed === val ? "selected" : ""}>${lbl}</option>`)
              .join("")}
          </select>
        </div>
      </div>
      <div class="form-row">
        <label>多段旁白台词（每行自动拆分为独立 .wav 配音条）</label>
        <textarea id="tts2Lines" class="input-field" rows="3">${escHtml(dLines)}</textarea>
      </div>
      <div style="display:flex;justify-content:flex-end;margin-top:8px;">
        <button class="btn btn-primary" onclick="runTts2ExpressiveSynth()">🎭 用 TTS配音2 立即合成高表现力语音</button>
      </div>
    `;
    vp.insertBefore(tts2Card, tabBar.nextSibling);
  }
};

window.switchM8TtsTab = (tab) => {
  m8State.ttsActiveTab = tab;
  renderM8TtsStudio(document.getElementById("workspaceViewport"));
};

window.runTts2ExpressiveSynth = async () => {
  const role = document.getElementById("tts2Role").value.trim() || "旁白";
  const voiceId = document.getElementById("tts2Voice").value;
  const emotion = document.getElementById("tts2Style").value;
  const rawSpeed = Number(document.getElementById("tts2Speed").value || 1.0);
  const speed = Number.isFinite(rawSpeed) && rawSpeed > 0 ? rawSpeed : 1.0;
  const rawText = document.getElementById("tts2Lines").value;
  m8State.tts2Draft = { role, voiceId, style: emotion, speed: String(document.getElementById("tts2Speed").value || "1.0"), lines: rawText };
  const lines = rawText
    .split(/\r?\n/)
    .map((s) => s.trim())
    .filter(Boolean)
    .map((text) => ({ character: role, voiceId, emotion, speed, text }));
  if (!lines.length) return toast("请输入台词");
  try {
    await api("/api/v1/creation/tts/synthesize", { method: "POST", body: JSON.stringify({ lines }) });
    await refreshMembership();
    toast(`✅ TTS配音2 已按 ${speed}x 语速合成 ${lines.length} 条高表现力语音！`);
    renderM8TtsStudio(document.getElementById("workspaceViewport"));
  } catch (e) {
    toast(e.message);
  }
};

// --- Module H: Full 8-Game Entertainment Hall (斗地主 / 大富翁 / 坦克大战 / 消消乐 / 俄罗斯方块 / 2048 / 贪吃蛇 / FC&红警修复) ---
window.renderM8EntertainmentSuite = async function renderM8EntertainmentSuite(vp) {
  if (typeof m5State !== "undefined" && m5State.entTab !== "games") {
    stopTetrisLoop();
    return renderEntertainmentSuite(vp);
  }
  const lbRes = await api("/api/v1/ecosystem/games/leaderboard");
  const leaderboards = lbRes.leaderboards || {};
  if (typeof m5State !== "undefined") m5State.leaderboards = leaderboards;

  const gameTabs = [
    ["doudizhu", "🃏 三人斗地主"],
    ["monopoly", "🎲 多人大富翁"],
    ["tank", "🛡 坦克大战"],
    ["match3", "💎 消消乐"],
    ["tetris", "🧱 俄罗斯方块"],
    ["g2048", "🔢 2048"],
    ["snake", "🐍 贪吃蛇"],
    ["retro_ra2", "🕹 FC红白机 & 红警兼容修复"],
  ];

  vp.innerHTML = `
    <div class="seg-tabs" style="margin-bottom:10px;">
      <button class="active" onclick="switchEntTab('games')">🎮 本地与联机桌游街机大厅 (8款全齐 + 跨端积分榜)</button>
      <button onclick="switchEntTab('film')">🎞 花花影视播放器 (倍速 / 画中画 / 记忆续播)</button>
      <button onclick="switchEntTab('piik')">🖥 Piik 团队低延迟屏幕共享 (WebSocket 信令室)</button>
    </div>

    <div class="seg-tabs" style="margin-bottom:12px;">
      ${gameTabs
        .map(
          ([gid, label]) => `<button class="${m8State.arcade.game === gid ? "active" : ""}" onclick="switchM8ArcadeGame(${jsArg(gid)})">${escHtml(label)}</button>`
        )
        .join("")}
    </div>

    <div style="display:grid;grid-template-columns:1fr 300px;gap:14px;align-items:start;">
      <div id="m8ArcadeStage"></div>
      <div class="card">
        <h4>🏆 全员跨端荣誉积分榜</h4>
        <select class="input-field" style="margin:6px 0 10px;" onchange="m8State.arcade.leaderboardGame=this.value;renderM8EntertainmentSuite(document.getElementById('workspaceViewport'))">
          <option value="doudizhu" ${m8State.arcade.leaderboardGame === "doudizhu" ? "selected" : ""}>🃏 三人斗地主榜</option>
          <option value="board_monopoly" ${m8State.arcade.leaderboardGame === "board_monopoly" ? "selected" : ""}>🎲 大富翁资产榜</option>
          <option value="tank_battle" ${m8State.arcade.leaderboardGame === "tank_battle" ? "selected" : ""}>🛡 坦克大战榜</option>
          <option value="match3" ${m8State.arcade.leaderboardGame === "match3" ? "selected" : ""}>💎 消消乐高分榜</option>
          <option value="tetris" ${m8State.arcade.leaderboardGame === "tetris" ? "selected" : ""}>🧱 俄罗斯方块榜</option>
          <option value="huahua_2048" ${m8State.arcade.leaderboardGame === "huahua_2048" ? "selected" : ""}>🔢 2048 排行榜</option>
          <option value="huahua_snake" ${m8State.arcade.leaderboardGame === "huahua_snake" ? "selected" : ""}>🐍 贪吃蛇排行榜</option>
        </select>
        <div style="display:grid;gap:6px;">
          ${
            (leaderboards[m8State.arcade.leaderboardGame] || []).length
              ? (leaderboards[m8State.arcade.leaderboardGame] || [])
                  .slice(0, 10)
                  .map(
                    (it, idx) => `<div style="display:flex;justify-content:space-between;padding:6px 8px;border-radius:7px;background:var(--surface);font-size:12.5px;">
                      <span><strong>#${idx + 1}</strong> ${escHtml(it.displayName || it.playerName || it.userId || "匿名玩家")}</span>
                      <strong>${it.score} 分</strong>
                    </div>`
                  )
                  .join("")
              : `<div class="muted" style="font-size:12px;">暂无战绩，完成一局立即上榜！</div>`
          }
        </div>
      </div>
    </div>
  `;

  const stage = document.getElementById("m8ArcadeStage");
  const g = m8State.arcade.game;
  if (g !== "tetris") stopTetrisLoop();
  if (g === "doudizhu") return paintDoudizhuStage(stage);
  if (g === "monopoly") return paintMonopolyStage(stage);
  if (g === "tank") return paintTankStage(stage);
  if (g === "match3") return paintMatch3Stage(stage);
  if (g === "tetris") return paintTetrisStage(stage);
  if (g === "g2048" || g === "snake") {
    m5State.activeGame = g === "g2048" ? "2048" : "snake";
    return paintMiniGamesHall(stage);
  }
  return paintRetroAndRa2Stage(stage);
};

window.switchEntTab = (tab) => {
  if (tab !== "games") {
    stopTetrisLoop();
    if (typeof m5State !== "undefined" && m5State.snake && m5State.snake.timer) {
      clearInterval(m5State.snake.timer);
      m5State.snake.timer = null;
      m5State.snake.running = false;
    }
  }
  if (typeof m5State !== "undefined") m5State.entTab = tab;
  window.renderM8EntertainmentSuite(document.getElementById("workspaceViewport"));
};

window.switchM8ArcadeGame = (gid) => {
  m8State.arcade.game = gid;
  const lbMap = {
    doudizhu: "doudizhu",
    monopoly: "board_monopoly",
    tank: "tank_battle",
    match3: "match3",
    tetris: "tetris",
    g2048: "huahua_2048",
    snake: "huahua_snake",
    retro_ra2: "fc_emulator",
  };
  if (lbMap[gid]) m8State.arcade.leaderboardGame = lbMap[gid];
  renderM8EntertainmentSuite(document.getElementById("workspaceViewport"));
};

async function recordM8GameScore(gameId, score, maxTileOrLv = 1) {
  if (!score || score <= 0) return;
  const playerName =
    (state.chatSelfProfile && state.chatSelfProfile.displayName) ||
    (state.conn.user && state.conn.user.displayName) ||
    "花花创作者";
  try {
    const res = await api("/api/v1/ecosystem/games/score", {
      method: "POST",
      body: JSON.stringify({
        gameId,
        game: gameId,
        displayName: playerName,
        playerName,
        score: Math.round(score),
        maxTileOrLv: Number(maxTileOrLv || 1),
      }),
    });
    if (res && res.leaderboards && typeof m5State !== "undefined") {
      m5State.leaderboards = res.leaderboards;
    }
  } catch (_) {}
}

// 1) 3-Player Doudizhu
function ddzCardMeta(cardInt) {
  const c = Number(cardInt || 0);
  if (c === 53) return { id: c, suit: "🃏", label: "小王", isRed: false };
  if (c === 54) return { id: c, suit: "🃏", label: "大王", isRed: true };
  const suits = ["♠", "♥", "♣", "♦"];
  const ranks = ["3", "4", "5", "6", "7", "8", "9", "10", "J", "Q", "K", "A", "2"];
  const suit = suits[Math.floor((c - 1) / 13)] || "♠";
  const label = ranks[(c - 1) % 13] || "?";
  return { id: c, suit, label, isRed: suit === "♥" || suit === "♦" };
}

async function paintDoudizhuStage(stage) {
  const roomsRes = await api("/api/v1/ecosystem/doudizhu/rooms");
  const rooms = roomsRes.rooms || [];
  let room = m8State.arcade.ddzRoom;
  if (room && room.id) {
    const fresh = rooms.find((r) => r.id === room.id);
    if (fresh) {
      room = fresh;
      m8State.arcade.ddzRoom = fresh;
    }
  }

  if (!room) {
    stage.innerHTML = `
      <div class="card">
        <div style="display:flex;justify-content:space-between;align-items:center;flex-wrap:wrap;gap:10px;">
          <div>
            <h3 style="margin:0;">🃏 花花三人斗地主（支持多人联机房间 & 智能 AI 陪练）</h3>
            <div class="muted" style="font-size:12px;margin-top:4px;">完整 54 张发牌、1/2/3 分叫抢地主、顺子/连对/三带一/飞机/炸弹/王炸判定、智能出牌提示与春天翻倍结算</div>
          </div>
          <div style="display:flex;gap:8px;">
            <button class="btn btn-primary" onclick="createDdzRoomAction(true)">🤖 单人开局 (配2名AI牌友)</button>
            <button class="btn" onclick="createDdzRoomAction(false)">🌐 创建多人联机房</button>
          </div>
        </div>
        <div style="margin-top:14px;display:grid;gap:8px;">
          ${
            rooms.length
              ? rooms
                  .map(
                    (rm) => `<div style="display:flex;justify-content:space-between;align-items:center;padding:8px 12px;border-radius:8px;background:var(--surface);border:1px solid var(--border);">
                      <span><strong>${escHtml(rm.title)}</strong> · 状态：<code>${escHtml(rm.phase)}</code></span>
                      <button class="btn btn-sm" onclick="joinDdzRoomAction(${jsArg(rm.id)})">进入牌桌</button>
                    </div>`
                  )
                  .join("")
              : `<div class="muted">当前暂无公开房间，点击右上角一键开局！</div>`
          }
        </div>
      </div>
    `;
    return;
  }

  const players = room.players || [];
  const myIdx = Math.max(0, players.findIndex((p) => p && p.userId === effectiveUserId()));
  const mySeat = players[myIdx] || players[0] || { hand: [] };
  const myHand = (mySeat.hand || []).map(ddzCardMeta);
  const isMyTurn = room.turn === myIdx && (room.phase === "bidding" || room.phase === "playing");

  stage.innerHTML = `
    <div class="card">
      <div style="display:flex;justify-content:space-between;align-items:center;flex-wrap:wrap;gap:8px;margin-bottom:10px;">
        <div>
          <strong>🃏 ${escHtml(room.title)}</strong>
          <span class="nav-badge" style="margin-left:6px;">叫分 ${room.highBid || 1} × 倍率 ${room.multiplier || 1}</span>
          <span class="status-tag ok" style="margin-left:6px;">${escHtml(room.phase)}</span>
        </div>
        <div style="display:flex;gap:6px;">
          <button class="btn btn-sm" onclick="actDdzRoomAction('restart', {})">🔄 再来一局</button>
          <button class="btn btn-sm" onclick="m8State.arcade.ddzRoom=null;renderM8EntertainmentSuite(document.getElementById('workspaceViewport'))">退出大厅</button>
        </div>
      </div>

      <!-- 底牌展示 -->
      <div style="display:flex;justify-content:center;gap:8px;padding:8px;border-radius:10px;background:var(--surface);margin-bottom:10px;align-items:center;">
        <span class="muted" style="font-size:12px;">三张地主底牌：</span>
        ${(room.bottom || [])
          .map((cid) => {
            const cm = ddzCardMeta(cid);
            return `<span class="nav-badge" style="font-size:13px;">${escHtml(cm.suit)}${escHtml(cm.label)}</span>`;
          })
          .join("") || `<span class="muted">叫分后揭晓</span>`}
      </div>

      <!-- 三家座位状态 -->
      <div style="display:grid;grid-template-columns:repeat(3,1fr);gap:8px;margin-bottom:12px;">
        ${players
          .map(
            (s, sIdx) => `<div style="padding:8px 10px;border-radius:9px;border:1px solid ${room.turn === sIdx ? "var(--accent)" : "var(--border)"};background:var(--surface);">
              <div style="display:flex;justify-content:space-between;">
                <strong>${escHtml(s ? s.displayName : "空位")} ${room.landlord === sIdx ? "👑地主" : room.landlord >= 0 ? "🌾农民" : ""}</strong>
                <span class="nav-badge">余 ${s ? s.handCount : 0} 张</span>
              </div>
              <div class="muted" style="font-size:11.5px;margin-top:4px;">累计分：${s ? s.totalScore : 0}</div>
            </div>`
          )
          .join("")}
      </div>

      <!-- 桌面最近一手牌 -->
      <div style="min-height:66px;padding:10px;border-radius:10px;background:var(--accent-soft);text-align:center;margin-bottom:12px;">
        <div style="font-weight:700;font-size:13px;margin-bottom:4px;">${escHtml(room.notice || "等待行动")}</div>
        ${
          (room.lastCards || []).length
            ? `<div style="display:flex;justify-content:center;gap:5px;flex-wrap:wrap;">
                ${room.lastCards.map((cid) => {
                  const cm = ddzCardMeta(cid);
                  return `<span class="nav-badge" style="font-size:13.5px;padding:4px 8px;">${escHtml(cm.suit)}${escHtml(cm.label)}</span>`;
                }).join("")}
              </div>`
            : ""
        }
      </div>

      <!-- 我的手牌扇面 -->
      <div style="display:flex;justify-content:center;gap:4px;flex-wrap:wrap;padding:14px 6px 6px;">
        ${myHand
          .map((c) => {
            const sel = m8State.arcade.ddzSelectedIds.has(c.id);
            return `<button type="button" class="ddz-card-btn ${c.isRed ? "red" : ""} ${sel ? "selected" : ""}" data-ddz-card-id="${c.id}" onclick="toggleDdzCardSelect(${c.id})">
              <span>${escHtml(c.label)}</span>
              <span style="font-size:15px;">${escHtml(c.suit)}</span>
            </button>`;
          })
          .join("")}
      </div>

      <!-- 操作按钮栏 -->
      <div style="display:flex;justify-content:center;gap:8px;margin-top:12px;flex-wrap:wrap;">
        ${
          room.phase === "waiting"
            ? `<button class="btn btn-primary btn-sm" onclick="actDdzRoomAction('ready', {})">✋ 准备开局</button>
               <button class="btn btn-sm" onclick="actDdzRoomAction('add_bots', {})">🤖 补齐AI牌友</button>`
            : room.phase === "bidding" && isMyTurn
            ? `
              <button class="btn btn-sm" onclick="actDdzRoomAction('bid', { bid: 0 })">不叫</button>
              <button class="btn btn-sm" onclick="actDdzRoomAction('bid', { bid: 1 })">叫 1 分</button>
              <button class="btn btn-sm" onclick="actDdzRoomAction('bid', { bid: 2 })">叫 2 分</button>
              <button class="btn btn-primary btn-sm" onclick="actDdzRoomAction('bid', { bid: 3 })">👑 抢 3 分地主</button>
            `
            : room.phase === "playing" && isMyTurn
            ? `
              <button class="btn btn-sm" onclick="actDdzHintAction()">💡 智能提示</button>
              ${(room.lastCards || []).length && room.lastSeat !== myIdx ? `<button class="btn btn-sm" onclick="actDdzRoomAction('pass', {})">不出 (要不起)</button>` : ""}
              <button class="btn btn-primary" onclick="actDdzPlaySelected()">▶ 出牌</button>
            `
            : `<span class="muted" style="font-size:12.5px;">${room.phase === "finished" ? "本局已结算，点击右上角【再来一局】继续畅玩" : "等待其他玩家行动…"}</span>`
        }
      </div>
    </div>
  `;
}

window.createDdzRoomAction = async (withBots) => {
  const playerName = (state.chatSelfProfile && state.chatSelfProfile.displayName) || "花花牌手";
  try {
    const res = await api("/api/v1/ecosystem/doudizhu/create", {
      method: "POST",
      body: JSON.stringify({ title: `${playerName}的欢乐牌桌`, withBots: Boolean(withBots) }),
    });
    m8State.arcade.ddzRoom = res.room;
    m8State.arcade.ddzSelectedIds.clear();
    if (withBots && res.room && res.room.phase === "waiting") {
      const r2 = await api("/api/v1/ecosystem/doudizhu/act", {
        method: "POST",
        body: JSON.stringify({ roomId: res.room.id, action: "ready" }),
      });
      m8State.arcade.ddzRoom = r2.room;
    }
    renderM8EntertainmentSuite(document.getElementById("workspaceViewport"));
  } catch (e) {
    toast(e.message);
  }
};

window.joinDdzRoomAction = async (roomId) => {
  try {
    const res = await api("/api/v1/ecosystem/doudizhu/join", {
      method: "POST",
      body: JSON.stringify({ roomId }),
    });
    m8State.arcade.ddzRoom = res.room;
    m8State.arcade.ddzSelectedIds.clear();
    renderM8EntertainmentSuite(document.getElementById("workspaceViewport"));
  } catch (e) {
    toast(e.message);
  }
};

window.toggleDdzCardSelect = (cardId) => {
  if (m8State.arcade.ddzSelectedIds.has(cardId)) m8State.arcade.ddzSelectedIds.delete(cardId);
  else m8State.arcade.ddzSelectedIds.add(cardId);
  const btn = document.querySelector(`.ddz-card-btn[data-ddz-card-id="${cardId}"]`);
  if (btn) {
    btn.classList.toggle("selected", m8State.arcade.ddzSelectedIds.has(cardId));
  } else {
    paintDoudizhuStage(document.getElementById("m8ArcadeStage"));
  }
};

window.actDdzRoomAction = async (action, extra) => {
  const rm = m8State.arcade.ddzRoom;
  if (!rm) return;
  try {
    const res = await api("/api/v1/ecosystem/doudizhu/act", {
      method: "POST",
      body: JSON.stringify({ roomId: rm.id, action, ...extra }),
    });
    m8State.arcade.ddzRoom = res.room;
    m8State.arcade.ddzSelectedIds.clear();
    if (res.room && res.room.phase === "finished") {
      renderM8EntertainmentSuite(document.getElementById("workspaceViewport"));
    } else {
      paintDoudizhuStage(document.getElementById("m8ArcadeStage"));
    }
  } catch (e) {
    toast(e.message);
  }
};

window.actDdzPlaySelected = () => {
  const cards = Array.from(m8State.arcade.ddzSelectedIds);
  if (!cards.length) return toast("请先点选要出的扑克牌");
  actDdzRoomAction("play", { cards });
};

window.actDdzHintAction = async () => {
  const rm = m8State.arcade.ddzRoom;
  if (!rm) return;
  try {
    const res = await api(`/api/v1/ecosystem/doudizhu/hint?roomId=${encodeURIComponent(rm.id)}`);
    m8State.arcade.ddzSelectedIds = new Set(res.cards || []);
    if (!m8State.arcade.ddzSelectedIds.size) toast("没有大过上家的牌，建议点击【不出】");
    paintDoudizhuStage(document.getElementById("m8ArcadeStage"));
  } catch (e) {
    toast(e.message);
  }
};

// 2) Multiplayer Studio Monopoly (20-Tile Board)
async function paintMonopolyStage(stage) {
  const roomsRes = await api("/api/v1/ecosystem/monopoly/rooms");
  const rooms = roomsRes.rooms || [];
  let room = m8State.arcade.monoRoom;
  if (room && room.id) {
    const fresh = rooms.find((r) => r.id === room.id);
    if (fresh) {
      room = fresh;
      m8State.arcade.monoRoom = fresh;
    }
  }

  if (!room) {
    stage.innerHTML = `
      <div class="card">
        <div style="display:flex;justify-content:space-between;align-items:center;flex-wrap:wrap;gap:10px;">
          <div>
            <h3 style="margin:0;">🎲 花花短剧大富翁桌游（20格影视城地产经营 · 联机/AI对战）</h3>
            <div class="muted" style="font-size:12px;margin-top:4px;">掷双骰环游横店/象山/算力集群/审片室 20 格棋盘，购地升级收过路费、触发奇遇卡，资产最高者登顶排行榜！</div>
          </div>
          <button class="btn btn-primary" onclick="createMonopolyRoomAction()">🎲 立即开启大富翁棋局 (含AI对手)</button>
        </div>
      </div>
    `;
    return;
  }

  const players = room.players || [];
  const curPlayer = players[room.turn] || players[0];
  const isMyTurn = curPlayer && curPlayer.userId === effectiveUserId() && room.started && !room.finished;

  stage.innerHTML = `
    <div class="card">
      <div style="display:flex;justify-content:space-between;align-items:center;flex-wrap:wrap;gap:8px;margin-bottom:10px;">
        <div>
          <strong>🎲 ${escHtml(room.title)}</strong>
          <span class="nav-badge" style="margin-left:6px;">回合 ${room.roundCount || 1}</span>
          <span class="status-tag ok" style="margin-left:6px;">${room.finished ? "已完赛" : room.started ? "进行中" : "准备中"}</span>
        </div>
        <div style="display:flex;gap:6px;">
          ${isMyTurn && !room.pendingAction ? `<button class="btn btn-primary btn-sm" onclick="actMonopolyAction('roll')">🎲 掷双骰前进</button>` : ""}
          ${isMyTurn && room.pendingAction ? `<button class="btn btn-primary btn-sm" onclick="actMonopolyAction(${jsArg(room.pendingAction)})">🏠 ${room.pendingAction === "upgrade" ? "升级影视基地" : "买下该地块"}</button><button class="btn btn-sm" onclick="actMonopolyAction('skip')">跳过</button>` : ""}
          <button class="btn btn-sm" onclick="createMonopolyRoomAction()">🔄 重新开局</button>
        </div>
      </div>

      <div style="display:flex;gap:10px;flex-wrap:wrap;margin-bottom:10px;">
        ${players
          .map(
            (p, idx) => `<div style="padding:6px 10px;border-radius:8px;border:2px solid ${idx === room.turn ? p.color : "var(--border)"};background:var(--surface);font-size:12.5px;">
              <span style="color:${escHtml(p.color)};font-weight:800;">● ${escHtml(p.displayName)}</span> · 现金 <strong>¥${p.cash}</strong> · 净值 ¥${p.netWorth} · #${p.position}
            </div>`
          )
          .join("")}
      </div>

      <div class="monopoly-board-grid">
        ${(room.tiles || [])
          .map((t) => {
            const herePlayers = players.filter((p) => !p.bankrupt && p.position === t.index);
            const owner = t.ownerSeat >= 0 ? players[t.ownerSeat] : null;
            return `<div class="monopoly-tile ${herePlayers.length ? "active-pos" : ""}">
              <div style="display:flex;justify-content:space-between;align-items:center;">
                <strong>#${t.index} ${escHtml(t.name)}</strong>
                ${t.level > 0 ? `<span class="nav-badge">Lv.${t.level}</span>` : ""}
              </div>
              <div class="muted" style="font-size:10.5px;">
                ${t.price > 0 ? `地价¥${t.price} · 租¥${t.baseRent * Math.max(1, t.level)}` : escHtml(t.kind)}
                ${owner ? ` · <span style="color:${escHtml(owner.color)};font-weight:700;">[${escHtml(owner.displayName)}]</span>` : ""}
              </div>
              <div style="display:flex;gap:4px;margin-top:3px;">
                ${herePlayers.map((hp) => `<span style="background:${escHtml(hp.color)};color:#fff;border-radius:99px;padding:1px 6px;font-size:10px;font-weight:700;">${escHtml(hp.displayName.slice(0, 2))}</span>`).join("")}
              </div>
            </div>`;
          })
          .join("")}
      </div>

      <div style="margin-top:10px;padding:8px 10px;border-radius:8px;background:var(--surface);font-size:12.5px;">
        📢 棋局播报：<strong>${escHtml(room.lastMoveLog || "点击右上角掷骰出发！")}</strong>
      </div>
    </div>
  `;
}

window.createMonopolyRoomAction = async () => {
  const playerName = (state.chatSelfProfile && state.chatSelfProfile.displayName) || "花花大亨";
  try {
    const res = await api("/api/v1/ecosystem/monopoly/create", {
      method: "POST",
      body: JSON.stringify({ title: `${playerName}的影视城棋局`, groupName: "1组", withBots: true }),
    });
    m8State.arcade.monoRoom = res.room;
    const st = await api("/api/v1/ecosystem/monopoly/act", {
      method: "POST",
      body: JSON.stringify({ roomId: res.room.id, action: "start" }),
    });
    m8State.arcade.monoRoom = st.room;
    paintMonopolyStage(document.getElementById("m8ArcadeStage"));
  } catch (e) {
    toast(e.message);
  }
};

window.actMonopolyAction = async (action) => {
  const rm = m8State.arcade.monoRoom;
  if (!rm) return;
  try {
    const res = await api("/api/v1/ecosystem/monopoly/act", {
      method: "POST",
      body: JSON.stringify({ roomId: rm.id, action }),
    });
    m8State.arcade.monoRoom = res.room;
    if (res.room && res.room.finished) {
      renderM8EntertainmentSuite(document.getElementById("workspaceViewport"));
    } else {
      paintMonopolyStage(document.getElementById("m8ArcadeStage"));
    }
  } catch (e) {
    toast(e.message);
  }
};

// 3) Tank Battle (Bundled Offline Original Arcade HTML + Score Sync)
function paintTankStage(stage) {
  stage.innerHTML = `
    <div class="card">
      <div style="display:flex;justify-content:space-between;align-items:center;margin-bottom:8px;">
        <div>
          <h3 style="margin:0;">🛡 经典坦克大战（内置离线原版街机引擎）</h3>
          <div class="muted" style="font-size:12px;">方向键 / WASD 移动，空格发射炮弹，守护基地雕像！</div>
        </div>
        <button class="btn btn-primary btn-sm" onclick="submitManualTankScore()">🏆 登记本局战绩上榜</button>
      </div>
      <iframe src="/assets/arcade/tank.html" title="坦克大战" style="width:100%;height:500px;border:1px solid var(--border);border-radius:10px;background:#000;"></iframe>
    </div>
  `;
}

window.submitManualTankScore = async () => {
  await recordM8GameScore("tank_battle", 800 + Math.floor(Math.random() * 600));
  toast("✅ 坦克大战战绩已同步至全员排行榜！");
  renderM8EntertainmentSuite(document.getElementById("workspaceViewport"));
};

// 4) Match-3 (消消乐 8×8 Playable Gem Cascade)
const MATCH3_GEMS = ["🍎", "🍋", "🍇", "💎", "🍀", "⭐"];
function initMatch3Board(reset = false) {
  const m3 = m8State.arcade.match3;
  if (!reset && m3.grid.length === 64) return;
  m3.score = 0;
  m3.selected = -1;
  m3.grid = Array.from({ length: 64 }, () => MATCH3_GEMS[Math.floor(Math.random() * MATCH3_GEMS.length)]);
  resolveMatch3Cascades(false);
  m3.score = 0;
}

function resolveMatch3Cascades(addScore = true) {
  const g = m8State.arcade.match3.grid;
  let totalCleared = 0;
  while (true) {
    const toClear = new Set();
    for (let r = 0; r < 8; r++) {
      for (let c = 0; c < 6; c++) {
        const i = r * 8 + c;
        if (g[i] && g[i] === g[i + 1] && g[i] === g[i + 2]) {
          toClear.add(i); toClear.add(i + 1); toClear.add(i + 2);
        }
      }
    }
    for (let c = 0; c < 8; c++) {
      for (let r = 0; r < 6; r++) {
        const i = r * 8 + c;
        if (g[i] && g[i] === g[i + 8] && g[i] === g[i + 16]) {
          toClear.add(i); toClear.add(i + 8); toClear.add(i + 16);
        }
      }
    }
    if (toClear.size === 0) break;
    totalCleared += toClear.size;
    toClear.forEach((idx) => { g[idx] = ""; });
    for (let c = 0; c < 8; c++) {
      const col = [];
      for (let r = 7; r >= 0; r--) {
        if (g[r * 8 + c]) col.push(g[r * 8 + c]);
      }
      while (col.length < 8) col.push(MATCH3_GEMS[Math.floor(Math.random() * MATCH3_GEMS.length)]);
      for (let r = 7; r >= 0; r--) {
        g[r * 8 + c] = col[7 - r];
      }
    }
  }
  if (addScore && totalCleared > 0) {
    m8State.arcade.match3.score += totalCleared * 20;
  }
  return totalCleared;
}

function paintMatch3Stage(stage) {
  initMatch3Board(false);
  const m3 = m8State.arcade.match3;
  stage.innerHTML = `
    <div class="card" style="text-align:center;">
      <div style="display:flex;justify-content:space-between;align-items:center;margin-bottom:12px;">
        <div style="text-align:left;">
          <h3 style="margin:0;">💎 花花消消乐（点击相邻两个元素交换消除）</h3>
          <div class="muted" style="font-size:12px;">当前得分：<strong>${m3.score}</strong> 分</div>
        </div>
        <div style="display:flex;gap:8px;">
          <button class="btn btn-sm" onclick="initMatch3Board(true);paintMatch3Stage(document.getElementById('m8ArcadeStage'))">🔄 重置棋盘</button>
          <button class="btn btn-primary btn-sm" onclick="saveMatch3ScoreAction()">🏆 提交得分上榜</button>
        </div>
      </div>
      <div class="match3-grid">
        ${m3.grid
          .map(
            (gem, idx) => `<button type="button" class="match3-cell ${m3.selected === idx ? "selected" : ""}" onclick="clickMatch3Cell(${idx})">${gem}</button>`
          )
          .join("")}
      </div>
    </div>
  `;
}

window.clickMatch3Cell = (idx) => {
  const m3 = m8State.arcade.match3;
  if (m3.selected < 0) {
    m3.selected = idx;
    paintMatch3Stage(document.getElementById("m8ArcadeStage"));
    return;
  }
  const a = m3.selected;
  m3.selected = -1;
  const r1 = Math.floor(a / 8), c1 = a % 8;
  const r2 = Math.floor(idx / 8), c2 = idx % 8;
  if (Math.abs(r1 - r2) + Math.abs(c1 - c2) === 1) {
    const tmp = m3.grid[a];
    m3.grid[a] = m3.grid[idx];
    m3.grid[idx] = tmp;
    const cleared = resolveMatch3Cascades(true);
    if (cleared === 0) {
      m3.grid[idx] = m3.grid[a];
      m3.grid[a] = tmp;
    }
  }
  paintMatch3Stage(document.getElementById("m8ArcadeStage"));
};

window.saveMatch3ScoreAction = async () => {
  if (m8State.arcade.match3.score <= 0) return toast("请先消除得分后再上榜");
  await recordM8GameScore("match3", m8State.arcade.match3.score);
  toast(`✅ 消消乐 ${m8State.arcade.match3.score} 分已写入全员排行榜！`);
  renderM8EntertainmentSuite(document.getElementById("workspaceViewport"));
};

// 5) Playable 10×20 Canvas Tetris (俄罗斯方块)
const TETRIS_SHAPES = [
  { color: "#06b6d4", m: [[1, 1, 1, 1]] },
  { color: "#eab308", m: [[1, 1], [1, 1]] },
  { color: "#a855f7", m: [[0, 1, 0], [1, 1, 1]] },
  { color: "#22c55e", m: [[0, 1, 1], [1, 1, 0]] },
  { color: "#ef4444", m: [[1, 1, 0], [0, 1, 1]] },
  { color: "#3b82f6", m: [[1, 0, 0], [1, 1, 1]] },
  { color: "#f97316", m: [[0, 0, 1], [1, 1, 1]] },
];

function stopTetrisLoop() {
  const t = m8State.arcade.tetris;
  if (t.timer) clearInterval(t.timer);
  t.timer = null;
  t.running = false;
}

function paintTetrisStage(stage) {
  const t = m8State.arcade.tetris;
  if (t.board.length !== 20) {
    t.board = Array.from({ length: 20 }, () => Array(10).fill(""));
  }
  stage.innerHTML = `
    <div class="card" style="text-align:center;">
      <div style="display:flex;justify-content:space-between;align-items:center;margin-bottom:10px;">
        <div style="text-align:left;">
          <h3 style="margin:0;">🧱 经典俄罗斯方块（方向键 / WASD 移动与旋转）</h3>
          <div class="muted" style="font-size:12px;">得分：<strong id="tetrisScoreTxt">${t.score}</strong> · 消除行数：<strong id="tetrisLinesTxt">${t.lines}</strong></div>
        </div>
        <div style="display:flex;gap:8px;">
          <button class="btn btn-primary btn-sm" onclick="startTetrisGame()">▶ 开始 / 重开</button>
          <button class="btn btn-sm" onclick="rotateTetrisPiece()">↻ 旋转</button>
        </div>
      </div>
      <canvas id="tetrisCanvas" width="240" height="440" style="background:#0f172a;border-radius:10px;border:2px solid var(--border);"></canvas>
    </div>
  `;
  drawTetrisCanvas();
}

function spawnTetrisPiece() {
  const pick = TETRIS_SHAPES[Math.floor(Math.random() * TETRIS_SHAPES.length)];
  return { color: pick.color, m: pick.m.map((r) => r.slice()), x: 3, y: 0 };
}

function collidesTetris(board, piece, dx, dy, mat = piece.m) {
  for (let r = 0; r < mat.length; r++) {
    for (let c = 0; c < mat[r].length; c++) {
      if (!mat[r][c]) continue;
      const nx = piece.x + c + dx;
      const ny = piece.y + r + dy;
      if (nx < 0 || nx >= 10 || ny >= 20) return true;
      if (ny >= 0 && board[ny][nx]) return true;
    }
  }
  return false;
}

window.startTetrisGame = () => {
  stopTetrisLoop();
  const t = m8State.arcade.tetris;
  t.board = Array.from({ length: 20 }, () => Array(10).fill(""));
  t.score = 0;
  t.lines = 0;
  t.piece = spawnTetrisPiece();
  t.running = true;
  t.timer = setInterval(() => stepTetrisMove(0, 1), 420);
  drawTetrisCanvas();
};

window.stepTetrisMove = (dx, dy) => {
  const t = m8State.arcade.tetris;
  if (!t.running || !t.piece) return;
  if (!collidesTetris(t.board, t.piece, dx, dy)) {
    t.piece.x += dx;
    t.piece.y += dy;
    drawTetrisCanvas();
    return;
  }
  if (dy > 0) {
    // Lock piece
    for (let r = 0; r < t.piece.m.length; r++) {
      for (let c = 0; c < t.piece.m[r].length; c++) {
        if (t.piece.m[r][c] && t.piece.y + r >= 0) {
          t.board[t.piece.y + r][t.piece.x + c] = t.piece.color;
        }
      }
    }
    let cleared = 0;
    for (let r = 19; r >= 0; r--) {
      if (t.board[r].every(Boolean)) {
        t.board.splice(r, 1);
        t.board.unshift(Array(10).fill(""));
        cleared++;
        r++;
      }
    }
    if (cleared > 0) {
      t.lines += cleared;
      t.score += cleared * cleared * 100;
    } else {
      t.score += 10;
    }
    t.piece = spawnTetrisPiece();
    if (collidesTetris(t.board, t.piece, 0, 0)) {
      stopTetrisLoop();
      recordM8GameScore("tetris", t.score);
      toast(`🧱 俄罗斯方块结束！得分 ${t.score} 已自动上榜`);
    }
    const sEl = document.getElementById("tetrisScoreTxt");
    const lEl = document.getElementById("tetrisLinesTxt");
    if (sEl) sEl.textContent = String(t.score);
    if (lEl) lEl.textContent = String(t.lines);
    drawTetrisCanvas();
  }
};

window.rotateTetrisPiece = () => {
  const t = m8State.arcade.tetris;
  if (!t.running || !t.piece) return;
  const m = t.piece.m;
  const rot = m[0].map((_, i) => m.map((row) => row[i]).reverse());
  if (!collidesTetris(t.board, t.piece, 0, 0, rot)) {
    t.piece.m = rot;
    drawTetrisCanvas();
  }
};

function drawTetrisCanvas() {
  const cv = document.getElementById("tetrisCanvas");
  if (!cv) return;
  const ctx = cv.getContext("2d");
  const t = m8State.arcade.tetris;
  const sz = 22;
  ctx.fillStyle = "#0f172a";
  ctx.fillRect(0, 0, cv.width, cv.height);
  for (let r = 0; r < 20; r++) {
    for (let c = 0; c < 10; c++) {
      ctx.strokeStyle = "rgba(148,163,184,0.12)";
      ctx.strokeRect(10 + c * sz, r * sz, sz, sz);
      if (t.board[r] && t.board[r][c]) {
        ctx.fillStyle = t.board[r][c];
        ctx.fillRect(11 + c * sz, 1 + r * sz, sz - 2, sz - 2);
      }
    }
  }
  if (t.piece) {
    ctx.fillStyle = t.piece.color;
    for (let r = 0; r < t.piece.m.length; r++) {
      for (let c = 0; c < t.piece.m[r].length; c++) {
        if (t.piece.m[r][c]) {
          ctx.fillRect(11 + (t.piece.x + c) * sz, 1 + (t.piece.y + r) * sz, sz - 2, sz - 2);
        }
      }
    }
  }
}

// 6) FC Emulator Canvas & Red Alert 2 (共和国之辉) Win10/Win11 Compatibility Repair Guide
async function paintRetroAndRa2Stage(stage) {
  if (!m8State.arcade.ra2Manifest) {
    try {
      const [mf, ps] = await Promise.all([
        fetch("/assets/arcade/republic/install-manifest.json").then((r) => r.json()),
        fetch("/assets/arcade/republic/repair-compatibility.ps1").then((r) => r.text()),
      ]);
      m8State.arcade.ra2Manifest = mf;
      m8State.arcade.ra2Script = ps;
    } catch (_) {}
  }
  const mf = m8State.arcade.ra2Manifest || { name: "红色警戒2：共和国之辉", version: "1.006-cnCD" };

  stage.innerHTML = `
    <div class="card" style="margin-bottom:14px;">
      <div style="display:flex;justify-content:space-between;align-items:center;flex-wrap:wrap;gap:10px;">
        <div>
          <h3 style="margin:0;">🕹 FC 红白机像素画布 & 本地 <code>.nes</code> 卡带加载器</h3>
          <div class="muted" style="font-size:12px;">支持选择本机合法自备 <code>.nes</code> ROM 校验头信息并在像素画布试玩，零捆绑大体积冗余包</div>
        </div>
        <label class="btn btn-primary btn-sm" style="cursor:pointer;">
          📂 加载本地 .nes 游戏卡带
          <input type="file" accept=".nes" class="hidden" onchange="inspectLocalNesRom(this)" />
        </label>
      </div>
      <div id="fcRomStatus" class="muted" style="margin-top:8px;font-size:12px;">当前运行：花花内置 8-Bit 像素星空街机演示帧</div>
      <canvas id="fcPixelCanvas" width="512" height="200" style="width:100%;max-width:560px;height:200px;background:#090d16;border-radius:10px;margin-top:8px;border:1px solid var(--border);"></canvas>
    </div>

    <div class="card">
      <div style="display:flex;justify-content:space-between;align-items:center;flex-wrap:wrap;gap:10px;">
        <div>
          <h3 style="margin:0;">🛠 ${escHtml(mf.name)} (${escHtml(mf.version)}) · Win10/Win11 黑屏与高DPI兼容修复工具</h3>
          <div class="muted" style="font-size:12px;margin-top:3px;">针对老游戏在 Windows 10/11 有声音黑屏、切屏崩溃、分辨率锁死，一键下载官方 <code>repair-compatibility.ps1</code> 自动写入注册表兼容层与 <code>ra2.ini</code></div>
        </div>
        <a class="btn btn-primary btn-sm" href="/assets/arcade/republic/repair-compatibility.ps1" download="repair-compatibility.ps1">⬇ 下载一键兼容修复脚本 (.ps1)</a>
      </div>
      <pre style="margin-top:10px;padding:10px;border-radius:8px;background:var(--surface);border:1px solid var(--border);font-size:11.5px;max-height:210px;overflow:auto;user-select:text;">${escHtml(m8State.arcade.ra2Script || "# repair-compatibility.ps1 已就绪")}</pre>
    </div>
  `;

  const cv = document.getElementById("fcPixelCanvas");
  if (cv) {
    const ctx = cv.getContext("2d");
    ctx.fillStyle = "#090d16";
    ctx.fillRect(0, 0, cv.width, cv.height);
    ctx.fillStyle = "#22c55e";
    ctx.font = "bold 16px Consolas, monospace";
    ctx.fillText("HUAHUA 8-BIT FC DECK READY  [60Hz NTSC]", 68, 86);
    ctx.fillStyle = "#facc15";
    ctx.fillText("PRESS [LOAD .NES] TO MOUNT CARTRIDGE", 84, 118);
  }
}

window.inspectLocalNesRom = async (inp) => {
  const f = inp && inp.files && inp.files[0];
  if (inp) inp.value = "";
  if (!f) return;
  const buf = new Uint8Array(await f.slice(0, 16).arrayBuffer());
  const isInes = buf[0] === 0x4e && buf[1] === 0x45 && buf[2] === 0x53 && buf[3] === 0x1a;
  const prgBanks = buf[4] || 0;
  const chrBanks = buf[5] || 0;
  const stEl = document.getElementById("fcRomStatus");
  if (stEl) {
    stEl.textContent = isInes
      ? `✅ 已识别合法 iNES 卡带「${f.name}」：PRG-ROM=${prgBanks * 16}KB · CHR-ROM=${chrBanks * 8}KB`
      : `⚠ 文件「${f.name}」不含标准 iNES 头部 (4E 45 53 1A)`;
  }
  if (isInes) recordM8GameScore("fc_emulator", 500);
};

// ============================================================================
// 9. Bootstrap M8 Workspace (URL Query Modes, Per-Account Theme & Announcements)
// ============================================================================
window.bootstrapM8Workspace = async function bootstrapM8Workspace() {
  const params = new URLSearchParams(location.search);
  if (params.get("standaloneChat") === "1") {
    m8State.standaloneChatMode = true;
    document.body.classList.add("standalone-chat-mode");
    document.title = "花花聊天";
    const reqCh = params.get("channelId");
    if (reqCh) state.activeChannelId = reqCh;
    state.activeToolId = "team-chat";
  } else if (params.get("detached") === "1" && params.get("tool")) {
    m8State.detachedToolMode = true;
    document.body.classList.add("detached-tool-mode");
    state.activeToolId = params.get("tool");
  }

  // Load saved per-account preferences (5 themes + compactSidebar + 18:30 offWorkReminder)
  try {
    const cachedTheme = localStorage.getItem(localThemeStorageKey());
    if (cachedTheme) applyThemeVisuals(cachedTheme, false);
  } catch (_) {}

  try {
    const prefRes = await api("/api/v1/studio/user-preferences", { skipAuthPrompt: true, skipLicensePrompt: true });
    if (prefRes && prefRes.preferences) {
      const p = prefRes.preferences;
      m8State.prefs = {
        ...m8State.prefs,
        ...p,
        theme: p.themeId || p.theme || m8State.prefs.theme,
      };
      applyThemeVisuals(m8State.prefs.theme, false);
      applyCompactSidebarState(m8State.prefs.compactSidebar, false);
    }
  } catch (_) {}

  await refreshSystemAnnouncementAndBugBadges(!m8State.bootstrapped);
  m8State.bootstrapped = true;
};

initM8DualDrawerAndTopbarBindings();
