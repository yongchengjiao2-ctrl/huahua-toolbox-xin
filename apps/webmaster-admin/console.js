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
    cutServices:'M7 6l-5 6 5 6M17 6l5 6-5 6M14 3l-4 18',
    cutProgress:'M3 12h4l3-8 4 16 3-8h4',
    features:'M4 17L17 4a2 2 0 0 1 3 3L7 20l-4 1zM14 7l3 3m-5 11h9',
    skills:'M10 4l2 6 6 2-6 2-2 6-2-6-6-2 6-2zM19 2v5m-2.5-2.5h5M19 17v4m-2-2h4',
    modelConnections:'M12 2l10 5-10 5L2 7zM2 12l10 5 10-5M2 17l10 5 10-5',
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
  const aliases = {members:'plans',active:'cutProgress',failed:'bugs',issues:'cutBilling',
    tasks:'modelConnections',news:'announcements',releases:'configRelease'};
  const icon = key => `<svg aria-hidden="true" width="18" height="18" viewBox="0 0 24 24" stroke-width="1.7" stroke="currentColor" fill="none" stroke-linejoin="round" stroke-linecap="round"><path d="${paths[aliases[key] || key]}"/></svg>`;
  const nav = document.querySelector('#mainNav');
  const sidebar = document.querySelector('#sidebar');
  const trigger = document.querySelector('#mobileMenuBtn');
  const mobile = matchMedia('(max-width:820px)');
  trigger.innerHTML = icon('menu');
  document.querySelector('#refreshAllBtn').innerHTML = icon('refresh') + '刷新';
  nav.querySelectorAll('.nav-section').forEach((section, i) => {
    const heading = section.querySelector('h2');
    const toggle = document.createElement('button');
    const items = document.createElement('div');
    items.id = 'navItems' + i;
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
  nav.addEventListener('click', e => {
    if (e.target.closest('#cutServices,#modelConnections')) menu(false);
  }, true);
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