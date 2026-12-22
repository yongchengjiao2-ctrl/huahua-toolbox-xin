(() => {
  const get = id => document.getElementById(id);
  const sample = get('skillExample'), preset = get('skillPreset'), sound = get('skillAudio');
  const preview = get('skillPreview'), summary = get('skillSummary');
  const bilingual = () => preset.value === 'manju-bilingual';
  function clear() {
    preview.replaceChildren();
    summary.textContent = '修改后请重新运行测试。';
  }
  function reset() {
    clear();
    get('skillSource').textContent = window.cutSkillText?.[preset.value] || '';
    sample.value = bilingual() ? '等一下，我有话要说。 | Wait, I need to tell you something.\n别回头，快走！ | Keep going. Don’t look back!' :
      '等一下，我有话要说。\n别回头，快走！';
  }
  function run() {
    clear();
    const source = get('skillSource').textContent;
    const checks = [
      ['名称', source.includes('name: ' + preset.value + '\n')],
      ['字幕规则', bilingual() ? /中文在上英文在下/.test(source) : /一条字幕轨/.test(source)],
      ['首次剧本', source.includes('剧本')],
      ['镜头分割', source.includes('rc.quickcut') && source.includes('clipIds')],
      ['声音来源', source.includes(['design_sound', 'open_lx_search', '报价'][sound.selectedIndex])],
      ['手动导出', /手动导出/.test(source)]
    ];
    const errors = checks.filter(([,ok]) => !ok).map(([name]) => '规则缺失 · ' + name);
    const rows = sample.value.trim().split(/\r?\n/).map(line => line.split(/[|｜]/).map(t => t.trim()));
    rows.forEach((parts,i) => {
      if (parts.length !== (bilingual() ? 2 : 1) || parts.some(t => !t))
        errors.push('第 ' + (i+1) + ' 行请填写' + (bilingual() ? '中文 | 英文' : '单句台词'));
      else if (bilingual() && (!/\p{Script=Han}/u.test(parts[0]) || !/[a-z]/i.test(parts[1])))
        errors.push('第 ' + (i+1) + ' 行需中文在前、英文在后');
    });
    if (errors.length) {
      summary.textContent = '未通过 · ' + errors.slice(0,4).join('。');
      return;
    }
    summary.textContent = '通过 ' + checks.length + ' 项规则检查 · ' + sound.value + ' · ' +
      rows.length + ' 句 · ' + (bilingual() ? '中文在上，英文在下' : '单行字幕');
    for (const parts of rows) {
      const card = document.createElement('div');
      card.textContent = parts.join('\n');
      preview.append(card);
    }
  }
  preset.onchange = reset;
  sound.onchange = sample.oninput = clear;
  get('skillRun').onclick = run;
  get('skillReset').onclick = reset;
  reset();
})();
