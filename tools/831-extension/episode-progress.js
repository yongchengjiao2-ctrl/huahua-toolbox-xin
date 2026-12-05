/* Progress uses verified chapter counts; unknown video totals are never presented as final. */
globalThis.EpisodeProgress = {
  totals(rows) {
    const total = rows.length;
    const scanned = rows.filter(r => r.scanDone).length;
    const completed = rows.filter(r => r.complete && !r.error).length;
    const saved = rows.reduce((n, r) => n + (Number(r.success) || 0), 0);
    const known = rows.reduce((n, r) => n + Math.max(Number(r.plannedFiles) || 0, Number(r.expectedVideos) || 0, Number(r.success) || 0), 0);
    return { total, scanned, completed, saved, known, remaining: total - completed,
      percent: total ? Math.floor(completed / total * 100) : 0 };
  },
  chapters: [],
  activeIndexes: [],
  initialize(chapters) {
    this.chapters = chapters;
    this.activeIndexes = [];
    const list = document.getElementById('episodeList');
    list.replaceChildren();
    list.style.display = 'block';
    chapters.forEach((chapter, index) => {
      const row = document.createElement('label'); row.className = 'episode-choice';
      const checkbox = document.createElement('input'); checkbox.type = 'checkbox'; checkbox.value = index; checkbox.checked = true;
      const body = document.createElement('span'); body.className = 'episode-choice-body';
      const title = document.createElement('strong'); title.textContent = chapter.title || chapter.name;
      const count = document.createElement('span'); count.className = 'episode-choice-count';
      count.textContent = Number.isFinite(chapter.displayedVideoCount) ? `页面视频 ${chapter.displayedVideoCount} 个 · 已下载 0 个` : '视频数待识别 · 已下载 0 个';
      const state = document.createElement('span'); state.className = 'episode-choice-state';
      const progress = document.createElement('progress'); progress.hidden = true;
      body.append(title, count, state, progress); row.append(checkbox, body); list.appendChild(row);
    });
  },
  begin(episodes) {
    this.activeIndexes = episodes.map(ep => this.chapters.indexOf(ep));
    this.render(episodes.map(ep => ({ title: ep.title, complete: false })));
  },
  render(rows, finished = false) {
    globalThis.huahuaPublishRoughCutDownload?.(rows,finished?'checking':'running');
    const totals = this.totals(rows);
    const panel = document.getElementById('episodeProgress');
    panel.hidden = false;
    document.getElementById('episodeProgressFill').style.width = `${totals.percent}%`;
    document.getElementById('episodeProgressText').textContent = `${finished ? (totals.remaining ? '已结束（有未完成项） · ' : '已完成 · ') : ''}已完成 ${totals.completed}/${totals.total} 章 · 已下载 ${totals.saved}/${totals.known} 个视频${totals.scanned < totals.total ? '（总数识别中）' : ''}`;
    const choices = document.querySelectorAll('#episodeList .episode-choice');
    rows.forEach((r, i) => {
      const index = this.activeIndexes[i];
      const row = choices[index];
      if (!row) return;
      const files = Math.max(Number(r.plannedFiles) || 0, Number(r.expectedVideos) || 0, Number(r.success) || 0);
      const saved = Number(r.success) || 0;
      const known = r.scanDone || files > 0;
      const preview = this.chapters[index]?.displayedVideoCount;
      row.querySelector('.episode-choice-count').textContent = `${known ? `视频 ${files} 个` : Number.isFinite(preview) ? `页面视频 ${preview} 个` : '视频数待识别'} · 已下载 ${saved} 个${!r.scanDone ? '（识别中）' : ''}`;
      const state = row.querySelector('.episode-choice-state');
      state.textContent = r.error ? `${finished ? '异常 / 已停止' : '异常 / 待补扫'}：${r.error}` : r.complete ? '完成' : finished ? '未完成' : r.scanning ? `扫描中 · ${r.completedShots || 0}/${r.expectedShots || '待识别'} 个分镜` : r.scanDone ? '下载中' : '等待扫描';
      state.classList.toggle('episode-task-error', Boolean(r.error));
      const progress = row.querySelector('progress'); progress.hidden = false;
      progress.max = Math.max(1, files); progress.value = r.complete && !r.error && !files ? 1 : saved;
    });
  }
};
