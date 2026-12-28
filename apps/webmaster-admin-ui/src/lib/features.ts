/** 功能编号 → 站长认得的名字。编号放在悬停提示里，需要查日志时还能看到 */
const NAMES: Record<string, string> = {
  "cut.agent": "对话改片",
  "cut.copywrite": "剧本粗剪",
  "cut.vision": "画面识别",
  "cut.asr": "语音识别",
  "cut.tts": "配音",
  "cut.title": "标题生成",
  "cut.translate": "字幕翻译",
  "cut.cover": "封面生成",
  "cut.sound": "声音设计",
  "cut.sound.design": "声音设计",
  "cut.sound.split": "拆分声音",
  "cut.sfx.text": "文字音效",
  "cut.sfx.video": "视频配声",
  "cut.sfx.separate": "音乐与人声分离",
};
export const featureName = (id?: string) => (id && NAMES[id]) || id || "未记录";
