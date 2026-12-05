// Only new work resets the deadline; retry messages and regressing counters do not.
globalThis.EpisodeWatchdog = class EpisodeWatchdog {
  constructor(onStop, timeoutMs = 5 * 60 * 1000, now = () => Date.now()) {
    this.now = now;
    this.timeoutMs = timeoutMs;
    this.lastProgress = now();
    this.highWater = new Map();
    this.controllers = new Set();
    this.workerUrls = new Set();
    this.onStop = onStop;
    this.stopped = false;
  }
  advance(key, value) {
    value = Number(value) || 0;
    if (!this.stopped && value > (this.highWater.get(key) || 0)) {
      this.highWater.set(key, value);
      this.lastProgress = this.now();
      return true;
    }
  }
  observe(rows) {
    rows.forEach((row, index) => {
      for (const key of ['completedShots', 'plannedFiles', 'success', 'scanDone', 'complete'])
        this.advance(`${index}:${key}`, row[key]);
    });
  }
  stop(reason) {
    if (this.stopped) return;
    this.stopped = true;
    this.reason = reason;
    for (const controller of this.controllers) controller.abort();
    this.onStop?.(reason);
  }
  assertActive() {
    if (this.stopped) throw new Error(this.reason);
  }
  run(task) {
    return new Promise((resolve, reject) => {
      const timer = setInterval(() => {
        if (!this.stopped && this.now() - this.lastProgress >= this.timeoutMs)
          this.stop('连续5分钟没有新增扫描结果或下载进展，已停止等待；已保存文件和断点保留。');
        if (this.stopped) { clearInterval(timer); reject(new Error(this.reason)); }
      }, 250);
      Promise.resolve(task).then(value => {
        clearInterval(timer);
        if (this.stopped) reject(new Error(this.reason)); else resolve(value);
      }, error => { clearInterval(timer); reject(error); });
    });
  }
};
