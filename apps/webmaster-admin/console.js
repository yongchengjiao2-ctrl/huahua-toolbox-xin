const adminShellUI = (() => {
  const paths = {
    overview:'M3 3h7v7H3zM14 3h7v7h-7zM3 14h7v7H3zM14 14h7v7h-7z',
    users:'M15 21v-2a6 5 0 0 0-12 0v2M9 11a4 4 0 1 0 0-8 4 4 0 1 0 0 8M16 4a4 4 0 0 1 0 7m1 4q5 1 4 6',
    plans:'M3 6l5 5 4-8 4 8 5-5-2 11H5zM6 21h12',
    businessReport:'M3 3v18h18M8 16v-5m5 5V4m5 12V8',
    cutBilling:'M5 3h14v18l-4-2-3 2-3-2-4 2zM9 8h6m-6 5h4',
    payments:'M2 5h20v14H2zM2 10h20M6 15h3',
    applications:'M3 4h18v16H3zM3 9h18M9 9v11',
    entitlements:'M3 6h7m4 0h7M3 18h12m4 0h2M3 12h2m4 0h12M10 4h4v4h-4zM5 10h4v4H5zM15 16h4v4h-4z',
    apiLibrary:'M7 6l-5 6 5 6M17 6l5 6-5 6M14 3l-4 18',
    cutProgress:'M3 12h4l3-8 4 16 3-8h4',
    features:'M9 4H4v5h5zM20 4h-5v5h5zM4 15h5v5H4zM17 12v10m-5-5h10',
    channels:'M8 3v5m8-5v5M5 8h14v3a7 7 0 0 1-14 0zM12 18v4',
    models:'M12 2l10 5-10 5L2 7zM2 12l10 5 10-5M2 17l10 5 10-5',
    prompts:'M4 4h16v13H9l-5 4zM8 9h8m-8 4h5',
    close:'M5 5l14 14M19 5 5 19',
    exit:'M10 4H4v16h6M9 12h12m-5-5 5 5-5 5',
    search:'M17 10a7 7 0 1 1-14 0 7 7 0 1 1 14 0M15 15l6 6',
    copy:'M8 8h13v13H8zM4 16H3V3h13v1',
    delete:'M3 6h18M9 6V3h6v3M5 6l1 15h12l1-15M10 10v7m4-7v7',
    test:'M6 3v18l14-9z',
    back:'M20 12H4m7-7-7 7 7 7',
    add:'M12 4v16M4 12h16',
    save:'M4 3h12l5 5v13H3V3zM8 3v6h8V3M8 21v-7h8v7',
    publish:'M3 10l18-7-7 18-3-8zM11 13 21 3',
    external:'M14 3h7v7m0-7L10 14M10 5H4v15h15v-6',
    check:'M4 12l5 5L20 6',
    prev:'M15 6l-6 6 6 6',
    up:'M12 20V4M5 11l7-7 7 7',
    down:'M12 4v16m-7-7 7 7 7-7',
    image:'M3 4h18v16H3zM3 17l6-6 4 4 3-3 5 5M16 8h.1',
    edit:'M4 17L17 4a2 2 0 0 1 3 3L7 20l-4 1zM14 7l3 3m-5 11h9',
    announcements:'M3 9h5l12-5v15L8 14H3zM8 9v5l2 7H6l-2-7',
    media:'M9 17V6l11-3v12M9 17a3 3 0 1 0-6 0 3 3 0 1 0 6 0M20 15a3 3 0 1 0-6 0 3 3 0 1 0 6 0',
    configRelease:'M12 16V3m-6 6 6-6 6 6M3 15v6h18v-6',
    website:'M12 2a10 10 0 1 0 0 20 10 10 0 1 0 0-20M2 12h20M12 2q-8 10 0 20 8-10 0-20',
    support:'M3 4h18v14H9l-6 4zM7 10h10M7 14h6',
    bugs:'M12 3L2 21h20zM12 10v4m0 3v.1',
    contact:'M2 5h20v14H2zM2 6l10 8L22 6',
    login:'M14 3h7v18h-7M2 12h13m-5-5 5 5-5 5',
    downloads:'M12 3v13m-5-5 5 5 5-5M3 16v5h18v-5',
    cash:'M3 6h18v14H3zM3 6l14-4v4M21 11h-6v4h6',
    pending:'M12 2a10 10 0 1 0 0 20 10 10 0 1 0 0-20M12 6v6l4 2',
    arrow:'M9 6l6 6-6 6', menu:'M3 6h18M3 12h18M3 18h18',
    refresh:'M20 11a8 8 0 1 0-1 6M20 4v7h-7',
    moon:'M21 14A9 9 0 0 1 10 3a9 9 0 1 0 11 11',
    sun:'M17 12a5 5 0 1 0-10 0 5 5 0 1 0 10 0M12 2v2m0 16v2M2 12h2m16 0h2M5 5l1 1m12 12 1 1M5 19l1-1M18 6l1-1'
  };
  const aliases = {ledger:'cutBilling',calls:'cutProgress',members:'plans',active:'cutProgress',failed:'bugs',issues:'cutBilling',
    tasks:'apiLibrary',news:'announcements',releases:'configRelease'};
  const icon = key => `<svg aria-hidden="true" width="18" height="18" viewBox="0 0 24 24" stroke-width="1.7" stroke="currentColor" fill="none" stroke-linejoin="round" stroke-linecap="round"><path d="${paths[aliases[key] || key]}"/></svg>`;
  const nav = document.querySelector('#mainNav');
  const sidebar = document.querySelector('#sidebar');
  const trigger = document.querySelector('#mobileMenuBtn');
  const mobile = matchMedia('(max-width:820px)');
  trigger.innerHTML = icon('menu');
  // Preserve button text for callbacks, including actions rendered after API loads.
  const actions = [
    [/^上一页$/, 'prev'], [/^下一页$/, 'arrow'], [/^↑$/, 'up'], [/^↓$/, 'down'],
    [/^标记已完结$/, 'check',true], [/^登录$/, 'login',true], [/^重试$|^重新开启会话$/, 'refresh',true],
    [/^刷新|^重新读取$|^重新核对$/, 'refresh'], [/^(修改|编辑|载入编辑|去配置|定价)$/, 'edit'],
    [/^(删除|移除)$/, 'delete'], [/^(查询|搜索|查找)$/, 'search'], [/^复制/, 'copy'],
    [/^(测试|运行测试|测试连接|测试接口|试算)$/, 'test'], [/^返回/, 'back'],
    [/^(关闭|✕|×|✖)$/, 'close'], [/^退出$/, 'exit'], [/^发图片$/, 'image'],
    [/^(新增|添加|新建)/, 'add',true], [/^保存/, 'save',true],
    [/^(发布|确认发布|发送|回复)/, 'publish',true], [/^检查配置$/, 'check',true], [/^启用已就绪项/, 'check',true], [/^确认删除/, 'delete',true]
  ];
  function decorate(button) {
    if (!button.matches('button') || button.closest('#aiPreferences,#featureDialog,#mainNav,#aiNav,.seg')) return;
    if (button.children.length) return;
    const text = button.textContent.trim();
    const action = actions.find(([pattern]) => pattern.test(text));
    button.classList.remove('action-only','action-label');
    if (button.dataset.autoLabel) {
      button.removeAttribute('aria-label');
      delete button.dataset.autoLabel;
    }
    if (button.dataset.autoTitle) {
      button.removeAttribute('title');
      delete button.dataset.autoTitle;
    }
    if (!action) return;
    const [,key,keep] = action;
    if (!button.hasAttribute('aria-label')) {
      button.setAttribute('aria-label',key === 'close' ? '关闭' : text);
      button.dataset.autoLabel = '1';
    }
    if (!button.title) {
      button.title = button.getAttribute('aria-label');
      button.dataset.autoTitle = '1';
    }
    button.classList.add(keep ? 'action-label' : 'action-only');
    button.insertAdjacentHTML('afterbegin',icon(key));
  }
  document.querySelectorAll('.foot-links a').forEach(a => a.insertAdjacentHTML('beforeend',icon('external')));
  document.querySelectorAll('button').forEach(decorate);
  new MutationObserver(records => {
    for (const {target,addedNodes} of records) {
      if (target.tagName === 'BUTTON') decorate(target);
      for (const node of addedNodes) {
        if (node.nodeType !== 1 || node.tagName === 'svg') continue;
        if (node.tagName === 'BUTTON') decorate(node);
        else node.querySelectorAll('button').forEach(decorate);
      }
    }
  }).observe(document.body,{subtree:true,childList:true});
  nav.querySelectorAll('.nav-section').forEach((section, i) => {
    const heading = section.querySelector('h2');
    const toggle = document.createElement('button');
    const items = document.createElement('div');
    items.id = section.querySelector('[data-ai]') ? 'aiNav' : 'navItems' + i;
    toggle.type = 'button';
    toggle.textContent = heading.textContent;
    toggle.insertAdjacentHTML('beforeend', icon('arrow'));
    toggle.setAttribute('aria-controls', items.id);
    toggle.setAttribute('aria-expanded', 'true');
    toggle.onclick = () => {
      items.hidden = !items.hidden;
      toggle.setAttribute('aria-expanded', String(!items.hidden));
    };
    heading.replaceChildren(toggle);
    section.querySelectorAll('.nav-item').forEach(item => {
      item.insertAdjacentHTML('afterbegin', icon(item.dataset.tab || item.id));
      items.append(item);
    });
    section.append(items);
  });

  function menu(open) {
    const wasOpen = sidebar.classList.contains('open');
    sidebar.classList.toggle('open', open);
    sidebar.inert = mobile.matches && !open;
    document.querySelector('.workspace').inert = open;
    trigger.setAttribute('aria-expanded', String(open));
    if (open) (nav.querySelector('.active:not([hidden] *)') || nav.querySelector('section:not(.hidden) h2 button'))?.focus();
    else if (wasOpen && mobile.matches) trigger.focus();
  }
  trigger.onclick = () => menu(true);
  document.querySelector('#navShade').onclick = () => menu(false);
  document.addEventListener('keydown', e => {
    if (e.key === 'Escape' && sidebar.classList.contains('open')) menu(false);
  });
  mobile.addEventListener('change', () => menu(false));
  menu(false);

  function selectTab() {
    const item = nav.querySelector('.active');
    if (item?.parentElement.hidden) item.closest('section').querySelector('h2 button').click();
    if (!mobile.matches) item?.scrollIntoView({block:'nearest'});
    menu(false);
  }

  document.querySelectorAll('#superOverview .panel').forEach(panel => {
    const details = document.createElement('details');
    const title = panel.querySelector('h2');
    const summary = document.createElement('summary');
    summary.textContent = title.textContent;
    if (panel.querySelector('#maintList')) {
      summary.insertAdjacentHTML('beforeend','<span id="maintenanceCount"></span>');
    }
    summary.insertAdjacentHTML('beforeend', icon('arrow'));
    title.remove();
    if (!panel.firstElementChild.children.length) panel.firstElementChild.remove();
    details.append(summary, ...panel.children);
    panel.append(details);
  });

  function overview(cards, stamp, esc, yuan) {
    const core = ['cash','active','members','users'];
    const metrics = core.map(key => cards.find(c => c.Key === key)).filter(Boolean);
    const pending = cards.find(c => c.Key === 'pending' && c.Total);
    const priority = !pending && cards.find(c => c.Todo && c.Total);
    const card = c => `<button type="button" class="ops-card ${c.Todo && c.Total ? 'ops-due' : ''}" data-ops="${esc(c.Key)}" title="北京时间 ${esc(stamp)}">
      <span class="metric-icon">${icon(c.Key)}</span>
      <span class="kpi-head">${esc(c.Title)}</span>
      <strong class="kpi-val">${c.Key === 'cash' ? yuan(c.Fen) : c.Total}</strong>
      <span class="kpi-foot">${esc(c.Period)}<span class="metric-time"> · 北京时间 ${esc(stamp)}</span></span>${icon('arrow')}</button>`;
    const group = (title, items) => items.length ? `<section class="metric-list"><h2>${title}</h2>${items.map(card).join('')}</section>` : '';
    return `<div class="ops-heading"><h2>经营概览</h2><span>北京时间 · ${esc(stamp)}</span></div>
      ${pending ? `<div class="ops-priority">${icon('pending')}<div><b>待核实充值 · ${pending.Total} 笔</b>
        <div>应收合计 ${yuan(pending.Fen)} · 尚未计入实收</div></div>
        <button type="button" id="opsFirst" class="btn btn-primary">核实最早一笔 ${icon('arrow')}</button></div>` : ''}
      ${priority ? `<div class="ops-priority">${icon(priority.Key)}<div><b>${esc(priority.Title)} · ${priority.Total}</b>
        <div>${esc(priority.Period)}</div></div>
        <button type="button" id="opsPriorityAction" class="btn btn-primary">查看明细 ${icon('arrow')}</button></div>` : ''}
      ${metrics.length ? `<div class="metrics">${metrics.map(card).join('')}</div>` : ''}
      <div class="metric-groups">
        ${group('待办与异常',cards.filter(c => c.Todo))}
        ${group('业务动态',cards.filter(c => !c.Todo && !core.includes(c.Key)))}
      </div>`;
  }
  return {selectTab, overview, icon};
})();