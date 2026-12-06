using System.Web.Script.Serialization;

namespace HuahuaToolboxV6
{
    /// <summary>
    /// 1:1 port of original MeowToolbox.MangaPromptInsertion.
    /// Safely injects long multi-paragraph Skill/combat/BGM/manga prompts into React/Slate/Quill/contenteditable
    /// chat boxes across Doubao, Jimeng, Kling, DeepSeek, Kimi, Qwen, Gemini, ChatGPT, and LiblibAI
    /// without overwriting an existing user draft. Strict C# 5.0 for .NET Framework 4.8.
    /// </summary>
    internal static class MangaPromptInsertion
    {
        public static string Script(string prompt)
        {
            return BuildScript(prompt);
        }

        public static string BuildScript(string prompt)
        {
            var serializer = new JavaScriptSerializer();
            serializer.MaxJsonLength = 16 * 1024 * 1024;
            string serialized = serializer.Serialize(prompt ?? "");
            return @"(() => {
const text = " + serialized + @";
const visible = el => el && !el.disabled && !el.readOnly && el.getClientRects().length > 0 && getComputedStyle(el).visibility !== 'hidden';
const selectors = ['#prompt-textarea', 'textarea', 'rich-textarea [contenteditable=true]', '[contenteditable=true][role=textbox]', '.ql-editor[contenteditable=true]', '[data-slate-editor=true]', '[contenteditable=true]'];
const seen = new Set();
const candidates = [];
for (let si = 0; si < selectors.length; si++) {
  const nodes = document.querySelectorAll(selectors[si]);
  for (let ni = 0; ni < nodes.length; ni++) {
    const node = nodes[ni];
    if (!seen.has(node)) {
      seen.add(node);
      if (visible(node)) candidates.push(node);
    }
  }
}
const el = candidates[0];
if (!el) return 'missing';
const plain = el instanceof HTMLTextAreaElement || el instanceof HTMLInputElement;
const value = () => plain ? el.value : (el.innerText || el.textContent || '');
const normalize = s => (s || '').replace(/\r\n/g, '\n').trim();
const current = normalize(value());
if (current === normalize(text)) return 'inserted';
if (current && current !== normalize(el.__huahuaInsertedPrompt)) return 'draft';
el.focus();
if (plain) {
  const proto = el instanceof HTMLTextAreaElement ? HTMLTextAreaElement.prototype : HTMLInputElement.prototype;
  const desc = Object.getOwnPropertyDescriptor(proto, 'value');
  const setter = desc ? desc.set : null;
  if (setter) setter.call(el, text); else el.value = text;
} else {
  const selection = window.getSelection();
  const range = document.createRange();
  range.selectNodeContents(el);
  selection.removeAllRanges();
  selection.addRange(range);
  let inserted = false;
  try { inserted = document.execCommand('insertText', false, text); } catch (_) {}
  if (!inserted) el.textContent = text;
}
try {
  el.dispatchEvent(new InputEvent('input', { bubbles: true, inputType: 'insertText', data: text }));
} catch (_) {
  el.dispatchEvent(new Event('input', { bubbles: true }));
}
el.dispatchEvent(new Event('change', { bubbles: true }));
if (normalize(value()) !== normalize(text)) return 'rejected';
el.__huahuaInsertedPrompt = text;
return 'inserted';
})();";
        }
    }
}
