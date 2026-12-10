using System;
using System.Collections.Generic;
using System.Diagnostics;
using System.Drawing;
using System.IO;
using System.Net;
using System.Net.Sockets;
using System.Text;
using System.Threading.Tasks;
using System.Web.Script.Serialization;
using System.Windows.Forms;
using Microsoft.Web.WebView2.Core;
using Microsoft.Web.WebView2.WinForms;

namespace HuahuaToolboxV6
{
    /// <summary>
    /// 1:1 port of original MainForm.Tts.cs (TtsUploadBridgeScript) and TtsReferenceAudio.cs.
    /// Intercepts Gradio audio upload clicks, opens a native OpenFileDialog, transcodes the selected
    /// reference clip via FFmpeg into 24kHz mono pcm_s16le WAV, and injects it directly into the
    /// Gradio file input via Chrome DevTools Protocol (DOM.setFileInputFiles) with zero Base64 overhead.
    /// Strictly C# 5.0 compatible (.NET Framework 4.8 csc.exe).
    /// </summary>
    internal static class TtsReferenceAudioBridge
    {
        internal const string TtsUploadBridgeScript = @"(function(){
if(window.__huahuaUploadBridge)return;window.__huahuaUploadBridge=true;
function isUploadSurface(el){if(!el||el.nodeType!==1)return false;
var marker=((el.getAttribute('data-testid')||'')+' '+(el.getAttribute('class')||'')+' '+(el.getAttribute('aria-label')||'')).toLowerCase();
if(/file[-_ ]?upload|upload[-_ ]?(container|button|area|zone)|drop[-_ ]?zone/.test(marker))return true;
var text=(el.innerText||el.textContent||'').replace(/\s+/g,' ').trim();
return text.length>0&&text.length<180&&/(点击.{0,8}上传|上传.{0,12}(音频|文件)|拖放|拖拽|drop.{0,12}file|click.{0,12}upload|browse)/i.test(text);}
document.addEventListener('click',function(e){var target=e.target;if(!target||!target.closest)return;
var input=target.closest('input[type=file]');
var interactive=target.closest('textarea,select,input:not([type=file]),button,a,[contenteditable=true],[role=button]');
if(!input&&interactive&&!isUploadSurface(interactive))return;
if(!input){var area=target.closest('[data-testid=file-upload],[data-testid=upload],.upload-container,.file-upload,[class*=dropzone],[class*=drop-zone]');if(area&&isUploadSurface(area))input=area.querySelector('input[type=file]');}
if(!input){var n=target;for(var k=0;n&&k<5;k++,n=n.parentElement){if(!isUploadSurface(n))continue;var rect=n.getBoundingClientRect?n.getBoundingClientRect():null;if(rect&&(rect.width>1000||rect.height>420))break;var files=n.querySelectorAll?n.querySelectorAll('input[type=file]'):[];if(files.length===1){input=files[0];break;}}}
if(!input)return;e.preventDefault();e.stopPropagation();e.stopImmediatePropagation();document.querySelectorAll('[data-huahua-upload]').forEach(function(n){n.removeAttribute('data-huahua-upload');});input.setAttribute('data-huahua-upload','active');window.__huahuaUploadInput=input;
chrome.webview.postMessage({type:'huahua-tts-file-picker',accept:input.accept||''});},true);})();";

        internal const string TtsCompactLayoutScript = @"(function(){
try{
var id='huahua-tts-warm-skin-v695';
if(!document.getElementById(id)){
var s=document.createElement('style');s.id=id;
s.textContent=':root,.dark,.gradio-container,.dark .gradio-container{--hh-bg: #fffcf7;--hh-surface: #ffffff;--hh-surface-2: #fffaf2;--hh-line: rgba(150,100,40,0.13);--hh-line-strong: rgba(150,100,40,0.24);--hh-text: #2b2117;--hh-text-2: #6a5a48;--hh-text-3: #a3927e;--hh-accent: #fa9a1f;--hh-accent-2: #ff7b3d;--hh-accent-soft: #fff3df;--body-background-fill: var(--hh-bg) !important;--background-fill-primary: var(--hh-surface) !important;--background-fill-secondary: var(--hh-surface-2) !important;--block-background-fill: var(--hh-surface) !important;--block-border-color: var(--hh-line) !important;--block-border-width: 1px !important;--block-radius: 14px !important;--block-shadow: 0 1px 2px rgba(140,90,30,0.06) !important;--block-padding: 12px 14px !important;--block-label-background-fill: var(--hh-accent-soft) !important;--block-label-text-color: #c46a00 !important;--block-label-border-color: transparent !important;--block-label-radius: 8px !important;--block-title-text-color: var(--hh-text) !important;--block-info-text-color: var(--hh-text-3) !important;--body-text-color: var(--hh-text) !important;--body-text-color-subdued: var(--hh-text-2) !important;--border-color-primary: var(--hh-line) !important;--border-color-accent: var(--hh-accent) !important;--panel-background-fill: var(--hh-surface-2) !important;--panel-border-color: var(--hh-line) !important;--input-background-fill: #fffdf9 !important;--input-background-fill-focus: #ffffff !important;--input-border-color: var(--hh-line-strong) !important;--input-border-color-focus: var(--hh-accent) !important;--input-shadow-focus: 0 0 0 3px rgba(250,154,31,0.18) !important;--input-radius: 10px !important;--color-accent: var(--hh-accent) !important;--color-accent-soft: var(--hh-accent-soft) !important;--slider-color: var(--hh-accent) !important;--checkbox-background-color-selected: var(--hh-accent) !important;--checkbox-border-color-selected: var(--hh-accent) !important;--checkbox-label-background-fill-selected: var(--hh-accent-soft) !important;--checkbox-label-border-color-selected: var(--hh-accent) !important;--checkbox-label-text-color-selected: #8a4a00 !important;--checkbox-label-background-fill: #fffdf9 !important;--checkbox-label-border-color: var(--hh-line) !important;--button-primary-background-fill: linear-gradient(120deg,#ffc84a 0%,#ffa12e 52%,#ff7b3d 100%) !important;--button-primary-background-fill-hover: linear-gradient(120deg,#ffbf33 0%,#ff9419 52%,#f56a2a 100%) !important;--button-primary-text-color: #ffffff !important;--button-primary-border-color: transparent !important;--button-secondary-background-fill: #ffffff !important;--button-secondary-background-fill-hover: var(--hh-surface-2) !important;--button-secondary-text-color: var(--hh-text) !important;--button-secondary-border-color: var(--hh-line-strong) !important;--button-large-radius: 12px !important;--button-small-radius: 9px !important;--link-text-color: #c46a00 !important;--table-even-background-fill: #ffffff !important;--table-odd-background-fill: var(--hh-surface-2) !important;--table-border-color: var(--hh-line) !important;--font: ""Inter"",""Microsoft YaHei UI"",""PingFang SC"",""Noto Sans SC"",system-ui,sans-serif !important;color-scheme: light;}html,body,gradio-app{background: var(--hh-bg) !important;color: var(--hh-text) !important;}gradio-app,.gradio-container,.gradio-container>.main,.gradio-container .contain{max-width: 100% !important;width: 100% !important;margin: 0 !important;}.gradio-container{padding: 10px 14px 18px !important;background: radial-gradient(900px 420px at 12% -8%,rgba(255,214,150,0.32),transparent 70%),var(--hh-bg) !important;}footer,.show-api,.built-with{display: none !important;}.hh-brandbar{display: flex;align-items: center;gap: 12px;padding: 10px 14px;margin-bottom: 6px;border-radius: 14px;background: rgba(255,255,255,0.78);border: 1px solid var(--hh-line);box-shadow: 0 10px 28px -18px rgba(170,110,30,0.35);}.hh-brandbar .hh-dot{width: 30px;height: 30px;border-radius: 9px;display: grid;place-items: center;background: linear-gradient(120deg,#ffc84a,#ff7b3d);color: #fff;font-weight: 800;font-size: 15px;}.hh-brandbar b{font-size: 15px;color: var(--hh-text);}.hh-brandbar small{color: var(--hh-text-3);font-size: 12px;}.hh-brandbar .hh-chip{margin-left: auto;padding: 3px 10px;border-radius: 999px;background: var(--hh-accent-soft);color: #c46a00;font-size: 12px;font-weight: 600;}.hh-step{display: flex;align-items: center;gap: 8px;margin: 2px 0 2px;font-size: 13px;font-weight: 700;color: var(--hh-text);}.hh-step i{font-style: normal;width: 20px;height: 20px;border-radius: 6px;display: inline-grid;place-items: center;font-size: 11px;color: #fff;background: linear-gradient(120deg,#ffc84a,#ff7b3d);}.hh-step span{font-weight: 400;color: var(--hh-text-3);font-size: 12px;}.hh-card{background: var(--hh-surface) !important;border: 1px solid var(--hh-line) !important;border-radius: 16px !important;padding: 12px !important;box-shadow: 0 12px 30px -22px rgba(170,110,30,0.4) !important;gap: 10px !important;}.tab-nav,[role=""tablist""]{border-bottom: 1px solid var(--hh-line) !important;gap: 4px !important;}.tab-nav button,[role=""tablist""]>button{border-radius: 10px 10px 0 0 !important;color: var(--hh-text-2) !important;font-weight: 600 !important;}.tab-nav button.selected,[role=""tablist""]>button.selected,[role=""tablist""]>button[aria-selected=""true""]{color: #c46a00 !important;border-color: var(--hh-accent) !important;background: transparent !important;}button.primary,.primary.lg,button.lg.primary{min-height: 46px !important;font-size: 15px !important;font-weight: 700 !important;letter-spacing: 0.04em;box-shadow: 0 10px 24px -12px rgba(255,123,61,0.65) !important;}textarea{line-height: 1.7 !important;font-size: 14px !important;}h1,h2{color: var(--hh-text) !important;}::-webkit-scrollbar{width: 10px;height: 10px;}::-webkit-scrollbar-thumb{background: rgba(150,100,40,0.22);border-radius: 999px;border: 2px solid transparent;background-clip: content-box;}';
(document.head||document.documentElement).appendChild(s);
}
}catch(e){}})();";

        internal static string ResolveFFmpegExe(string appBaseDir)
        {
            string linked = RuntimeLinksStore.ReadLink("ffmpeg");
            string localApp = Environment.GetFolderPath(Environment.SpecialFolder.LocalApplicationData);
            string dataRoot = RuntimeLinksStore.GetDataRoot();

            var candidates = new List<string>();
            if (!string.IsNullOrWhiteSpace(linked))
            {
                candidates.Add(linked);
                candidates.Add(Path.Combine(linked, "ffmpeg.exe"));
                candidates.Add(Path.Combine(linked, "bin", "ffmpeg.exe"));
            }
            if (!string.IsNullOrWhiteSpace(appBaseDir))
            {
                candidates.Add(Path.Combine(appBaseDir, "tools", "ffmpeg", "bin", "ffmpeg.exe"));
                candidates.Add(Path.Combine(appBaseDir, "runtime", "ffmpeg", "bin", "ffmpeg.exe"));
            }
            candidates.Add(Path.Combine(dataRoot, "runtimes", "ffmpeg", "bin", "ffmpeg.exe"));
            candidates.Add(Path.Combine(localApp, "HuahuaToolboxV6", "runtimes", "ffmpeg", "bin", "ffmpeg.exe"));
            candidates.Add(Path.Combine(localApp, "花花的工具箱", "tools", "ffmpeg", "bin", "ffmpeg.exe"));
            candidates.Add(@"D:\ffmpeg\bin\ffmpeg.exe");
            candidates.Add(@"C:\ffmpeg\bin\ffmpeg.exe");

            string pathEnv = Environment.GetEnvironmentVariable("PATH") ?? "";
            string[] pathDirs = pathEnv.Split(new char[] { ';' }, StringSplitOptions.RemoveEmptyEntries);
            for (int i = 0; i < pathDirs.Length; i++)
            {
                string d = pathDirs[i].Trim();
                if (!string.IsNullOrEmpty(d))
                {
                    candidates.Add(Path.Combine(d, "ffmpeg.exe"));
                }
            }

            for (int i = 0; i < candidates.Count; i++)
            {
                string c = candidates[i];
                try
                {
                    if (!string.IsNullOrWhiteSpace(c) && File.Exists(c) &&
                        string.Equals(Path.GetFileName(c), "ffmpeg.exe", StringComparison.OrdinalIgnoreCase))
                    {
                        return Path.GetFullPath(c);
                    }
                }
                catch { }
            }
            return "";
        }

        internal static async Task<string> PrepareNormalizedWavAsync(string inputPath, string ffmpegExe, string outputDir)
        {
            if (string.IsNullOrWhiteSpace(inputPath) || !File.Exists(inputPath))
            {
                throw new FileNotFoundException("参考音频不存在。", inputPath);
            }
            if (string.IsNullOrWhiteSpace(ffmpegExe) || !File.Exists(ffmpegExe))
            {
                // Fallback only if user already picked a standard .wav file
                if (string.Equals(Path.GetExtension(inputPath), ".wav", StringComparison.OrdinalIgnoreCase) &&
                    new FileInfo(inputPath).Length > 44)
                {
                    return inputPath;
                }
                throw new FileNotFoundException("缺少 FFmpeg 音频转换组件，请先在「运行库管理中心」配置 FFmpeg。", ffmpegExe);
            }

            Directory.CreateDirectory(outputDir);
            string outputPath = Path.Combine(outputDir, "ref_" + Guid.NewGuid().ToString("N") + ".wav");

            var info = new ProcessStartInfo(ffmpegExe)
            {
                Arguments = "-nostdin -hide_banner -loglevel error -y -i \"" + inputPath + "\" -vn -ac 1 -ar 24000 -c:a pcm_s16le \"" + outputPath + "\"",
                UseShellExecute = false,
                CreateNoWindow = true,
                RedirectStandardError = true
            };

            try
            {
                using (Process process = Process.Start(info))
                {
                    if (process == null)
                    {
                        throw new InvalidOperationException("无法启动 FFmpeg 进行参考音频转码。");
                    }
                    Task<string> errorsTask = process.StandardError.ReadToEndAsync();
                    bool exited = await Task.Run(delegate { return process.WaitForExit(120000); });
                    if (!exited)
                    {
                        try { process.Kill(); } catch { }
                        throw new TimeoutException("参考音频转换超时，请选择较短的参考片段后重试。");
                    }
                    string detail = await errorsTask;
                    if (process.ExitCode != 0 || !File.Exists(outputPath) || new FileInfo(outputPath).Length <= 44)
                    {
                        string clipped = detail != null && detail.Length > 600 ? detail.Substring(0, 600) : (detail ?? "");
                        throw new InvalidDataException("参考音频无法解码，请检查文件是否完整。" + clipped);
                    }
                    return outputPath;
                }
            }
            catch
            {
                try
                {
                    if (File.Exists(outputPath)) File.Delete(outputPath);
                }
                catch { }
                throw;
            }
        }

        internal static async Task AttachViaCdpAsync(CoreWebView2 core, string normalizedWavPath)
        {
            if (core == null)
            {
                throw new InvalidOperationException("WebView2 尚未初始化完成。");
            }
            var json = new JavaScriptSerializer();
            string docRaw = await core.CallDevToolsProtocolMethodAsync("DOM.getDocument", "{}");
            Dictionary<string, object> document = json.Deserialize<Dictionary<string, object>>(docRaw);
            Dictionary<string, object> root = document["root"] as Dictionary<string, object>;
            if (root == null)
            {
                throw new InvalidOperationException("无法读取页面 DOM 根节点，请重试上传。");
            }

            var queryPayload = new Dictionary<string, object>();
            queryPayload["nodeId"] = root["nodeId"];
            queryPayload["selector"] = "input[type=file][data-huahua-upload=active]";

            string selRaw = await core.CallDevToolsProtocolMethodAsync("DOM.querySelector", json.Serialize(queryPayload));
            Dictionary<string, object> selected = json.Deserialize<Dictionary<string, object>>(selRaw);
            int nodeId = Convert.ToInt32(selected["nodeId"]);
            if (nodeId == 0)
            {
                throw new InvalidOperationException("上传区域已经变化，请重新点击上传参考音频。");
            }

            var setFilesPayload = new Dictionary<string, object>();
            setFilesPayload["nodeId"] = nodeId;
            setFilesPayload["files"] = new string[] { normalizedWavPath };
            await core.CallDevToolsProtocolMethodAsync("DOM.setFileInputFiles", json.Serialize(setFilesPayload));
        }

        internal static bool IsTrustedTtsOrigin(string sourceUrl)
        {
            Uri uri;
            if (!Uri.TryCreate(sourceUrl, UriKind.Absolute, out uri)) return false;
            bool isLoopback = string.Equals(uri.Host, "127.0.0.1", StringComparison.OrdinalIgnoreCase) ||
                              string.Equals(uri.Host, "localhost", StringComparison.OrdinalIgnoreCase);
            if (!isLoopback) return false;
            return uri.Port == 7860 || uri.Port == 8808;
        }
    }

    /// <summary>
    /// Persistent single-engine WebView2 pane for Index-TTS2 (7860) or VoxCPM2 (8808).
    /// Keeps page DOM, user-entered script text, and uploaded reference audio alive across tab switches.
    /// </summary>
    internal sealed class TtsEngineWebViewPane : UserControl
    {
        private readonly string engineKey;
        private readonly string displayName;
        private readonly int expectedPort;
        private readonly string baseDir;
        private readonly WebView2 webView;
        private readonly Panel loadingOverlay;
        private readonly Label loadingTitle;
        private readonly Label loadingDesc;

        private bool coreReady;
        private bool bridgeAttached;
        private bool lastNavigationSucceeded;
        private string loadedUrl = "";

        public string EngineKey
        {
            get { return engineKey; }
        }

        public string LoadedUrl
        {
            get { return loadedUrl; }
        }

        public TtsEngineWebViewPane(string engine, string title, int port, string appBaseDir)
        {
            engineKey = engine;
            displayName = title;
            expectedPort = port;
            baseDir = appBaseDir ?? AppDomain.CurrentDomain.BaseDirectory;

            Dock = DockStyle.Fill;
            BackColor = Color.FromArgb(255, 251, 245);

            webView = new WebView2
            {
                Dock = DockStyle.Fill,
                DefaultBackgroundColor = Color.FromArgb(255, 251, 245)
            };

            loadingOverlay = new Panel
            {
                Dock = DockStyle.Fill,
                BackColor = Color.FromArgb(255, 250, 240)
            };

            var card = new Panel
            {
                Size = new Size(560, 210),
                BackColor = Color.White,
                BorderStyle = BorderStyle.FixedSingle
            };

            loadingTitle = new Label
            {
                Text = title,
                Font = new Font("Microsoft YaHei UI", 13.5f, FontStyle.Bold),
                ForeColor = Color.FromArgb(146, 64, 14),
                Location = new Point(26, 26),
                Size = new Size(508, 32)
            };

            loadingDesc = new Label
            {
                Text = "正在连接本地原生 Gradio 配音界面（http://127.0.0.1:" + port + "）…",
                Font = new Font("Microsoft YaHei UI", 9.6f),
                ForeColor = Color.FromArgb(92, 68, 44),
                Location = new Point(26, 68),
                Size = new Size(508, 110)
            };

            card.Controls.Add(loadingTitle);
            card.Controls.Add(loadingDesc);
            loadingOverlay.Controls.Add(card);
            loadingOverlay.Resize += delegate
            {
                if (!loadingOverlay.IsDisposed)
                {
                    card.Location = new Point(
                        Math.Max(16, (loadingOverlay.ClientSize.Width - card.Width) / 2),
                        Math.Max(16, (loadingOverlay.ClientSize.Height - card.Height) / 2));
                }
            };

            Controls.Add(webView);
            Controls.Add(loadingOverlay);
            loadingOverlay.BringToFront();
        }

        public async Task EnsureLoadedAsync(CoreWebView2Environment env, string targetUrl, bool forceReload)
        {
            if (IsDisposed) return;

            string safeUrl = NormalizeTargetUrl(targetUrl);
            if (!coreReady)
            {
                ShowStatus("正在初始化原生 WebView2 配音视口…");
                await webView.EnsureCoreWebView2Async(env);
                if (IsDisposed) return;

                CoreWebView2 core = webView.CoreWebView2;
                core.Settings.AreHostObjectsAllowed = false;
                core.Settings.IsWebMessageEnabled = true;
                try { webView.ZoomFactor = 0.82; } catch { }

                core.NavigationStarting += OnNavigationStarting;
                core.NewWindowRequested += OnNewWindowRequested;
                core.NavigationCompleted += OnNavigationCompleted;

                await AttachUploadBridgeAsync(core);
                coreReady = true;
            }

            if (forceReload || !lastNavigationSucceeded || !string.Equals(loadedUrl, safeUrl, StringComparison.OrdinalIgnoreCase))
            {
                ShowStatus("正在加载 " + displayName + " (" + safeUrl + ")…");
                loadedUrl = safeUrl;
                webView.CoreWebView2.Navigate(safeUrl);
            }
            else
            {
                loadingOverlay.Visible = false;
            }
        }

        public void Reload()
        {
            if (IsDisposed || !coreReady || webView.CoreWebView2 == null) return;
            if (!string.IsNullOrEmpty(loadedUrl))
            {
                webView.CoreWebView2.Navigate(loadedUrl);
            }
            else
            {
                webView.CoreWebView2.Reload();
            }
        }

        private string NormalizeTargetUrl(string raw)
        {
            Uri uri;
            if (!string.IsNullOrWhiteSpace(raw) && Uri.TryCreate(raw.Trim(), UriKind.Absolute, out uri))
            {
                bool isLoopback = string.Equals(uri.Host, "127.0.0.1", StringComparison.OrdinalIgnoreCase) ||
                                  string.Equals(uri.Host, "localhost", StringComparison.OrdinalIgnoreCase);
                if (isLoopback && (uri.Port == 7860 || uri.Port == 8808))
                {
                    return uri.AbsoluteUri;
                }
            }
            return "http://127.0.0.1:" + expectedPort + "/";
        }

        public void ShowStatus(string message)
        {
            if (IsDisposed) return;
            loadingDesc.Text = message;
            loadingOverlay.Visible = true;
            loadingOverlay.BringToFront();
        }

        private async Task AttachUploadBridgeAsync(CoreWebView2 core)
        {
            if (core == null || bridgeAttached) return;
            bridgeAttached = true;

            await core.AddScriptToExecuteOnDocumentCreatedAsync(TtsReferenceAudioBridge.TtsUploadBridgeScript);
            await core.AddScriptToExecuteOnDocumentCreatedAsync(TtsReferenceAudioBridge.TtsCompactLayoutScript);
            core.NavigationCompleted += async delegate
            {
                try
                {
                    if (!IsDisposed && webView.CoreWebView2 != null)
                    {
                        await webView.CoreWebView2.ExecuteScriptAsync(TtsReferenceAudioBridge.TtsUploadBridgeScript);
                        await webView.CoreWebView2.ExecuteScriptAsync(TtsReferenceAudioBridge.TtsCompactLayoutScript);
                    }
                }
                catch { }
            };

            core.WebMessageReceived += delegate(object sender, CoreWebView2WebMessageReceivedEventArgs args)
            {
                if (IsDisposed || !IsHandleCreated || args == null) return;
                string rawJson = "";
                string source = "";
                try
                {
                    rawJson = args.WebMessageAsJson ?? "";
                    source = args.Source ?? "";
                }
                catch
                {
                    return;
                }
                if (rawJson.IndexOf("huahua-tts-file-picker", StringComparison.Ordinal) < 0) return;
                if (!TtsReferenceAudioBridge.IsTrustedTtsOrigin(source)) return;

                // Deadlock rule: ALWAYS exit WebView2 COM callback stack via BeginInvoke before OpenFileDialog.ShowDialog().
                BeginInvoke(new Action(delegate
                {
                    if (!IsDisposed)
                    {
                        Task ignored = HandleReferenceAudioPickerAsync();
                    }
                }));
            };
        }

        private async Task HandleReferenceAudioPickerAsync()
        {
            if (IsDisposed) return;
            try
            {
                string pickedFile = null;
                using (var dialog = new OpenFileDialog())
                {
                    dialog.Title = "选择音色参考音频（将自动转为 24kHz 单声道 WAV）";
                    dialog.Filter = "音频文件|*.wav;*.mp3;*.m4a;*.flac;*.ogg;*.aac;*.wma|所有文件|*.*";
                    dialog.Multiselect = false;
                    if (dialog.ShowDialog(FindForm()) != DialogResult.OK) return;
                    pickedFile = dialog.FileName;
                }

                string refDir = Path.Combine(
                    Environment.GetFolderPath(Environment.SpecialFolder.LocalApplicationData),
                    "HuahuaToolbox", "tts-references");
                string ffmpeg = TtsReferenceAudioBridge.ResolveFFmpegExe(baseDir);
                string normalized = await TtsReferenceAudioBridge.PrepareNormalizedWavAsync(pickedFile, ffmpeg, refDir);
                if (IsDisposed || webView.CoreWebView2 == null) return;

                await TtsReferenceAudioBridge.AttachViaCdpAsync(webView.CoreWebView2, normalized);
            }
            catch (Exception ex)
            {
                if (!IsDisposed)
                {
                    MessageBox.Show(FindForm(), "参考音频转码或上传失败：" + ex.Message, "TTS 参考音频上传", MessageBoxButtons.OK, MessageBoxIcon.Warning);
                }
            }
        }

        private void OnNavigationStarting(object sender, CoreWebView2NavigationStartingEventArgs e)
        {
            if (string.IsNullOrEmpty(e.Uri)) return;
            if (e.Uri.StartsWith("about:", StringComparison.OrdinalIgnoreCase) ||
                e.Uri.StartsWith("data:", StringComparison.OrdinalIgnoreCase) ||
                e.Uri.StartsWith("blob:", StringComparison.OrdinalIgnoreCase))
            {
                return;
            }
            if (TtsReferenceAudioBridge.IsTrustedTtsOrigin(e.Uri))
            {
                return;
            }
            e.Cancel = true;
            Uri externalUri;
            if (Uri.TryCreate(e.Uri, UriKind.Absolute, out externalUri) &&
                (string.Equals(externalUri.Scheme, "http", StringComparison.OrdinalIgnoreCase) ||
                 string.Equals(externalUri.Scheme, "https", StringComparison.OrdinalIgnoreCase)))
            {
                try { Process.Start(new ProcessStartInfo(externalUri.AbsoluteUri) { UseShellExecute = true }); } catch { }
            }
        }

        private static void OnNewWindowRequested(object sender, CoreWebView2NewWindowRequestedEventArgs e)
        {
            e.Handled = true;
            Uri uri;
            if (Uri.TryCreate(e.Uri, UriKind.Absolute, out uri) &&
                (string.Equals(uri.Scheme, "http", StringComparison.OrdinalIgnoreCase) ||
                 string.Equals(uri.Scheme, "https", StringComparison.OrdinalIgnoreCase)))
            {
                try { Process.Start(new ProcessStartInfo(uri.AbsoluteUri) { UseShellExecute = true }); } catch { }
            }
        }

        private void OnNavigationCompleted(object sender, CoreWebView2NavigationCompletedEventArgs e)
        {
            if (IsDisposed) return;
            lastNavigationSucceeded = e.IsSuccess;
            if (e.IsSuccess)
            {
                loadingOverlay.Visible = false;
            }
            else
            {
                ShowStatus("无法连接到 " + displayName + "（" + loadedUrl + "，状态：" + e.WebErrorStatus + "）。\n请先确认本机模型服务已启动，然后点击上方「刷新」。");
            }
        }

        protected override void Dispose(bool disposing)
        {
            if (disposing)
            {
                if (webView != null)
                {
                    try { webView.Dispose(); } catch { }
                }
            }
            base.Dispose(disposing);
        }
    }

    /// <summary>
    /// Dual keep-alive native WebView2 container hosting both Index-TTS2 (7860) and VoxCPM2 (8808).
    /// Switching tabs or hiding on route change NEVER destroys either WebView2 instance, preserving
    /// user text and uploaded reference audio clips seamlessly.
    /// </summary>
    internal sealed class TtsWorkspacePanel : UserControl
    {
        private readonly string baseDir;
        private readonly Action onToggleWindowMode;
        private readonly Action<string> onEngineSwitched;

        private readonly Panel topBar;
        private readonly Label titleLabel;
        private readonly Button btnTts1;
        private readonly Button btnTts2;
        private readonly Button btnReload;
        private readonly Button btnBrowser;
        private readonly Button btnPopout;

        private readonly Panel stagePanel;
        private readonly TtsEngineWebViewPane tts1Pane;
        private readonly TtsEngineWebViewPane tts2Pane;

        private CoreWebView2Environment sharedEnv;
        private string activeEngine = "tts1";
        private string coreOrigin = "";
        private int activationGen;
        private bool standaloneMode;

        public string ActiveEngine
        {
            get { return activeEngine; }
        }

        public string CoreOrigin
        {
            get { return coreOrigin; }
            set { coreOrigin = value ?? ""; }
        }

        public TtsWorkspacePanel(string appBaseDir, Action toggleWindowModeCallback, Action<string> engineSwitchedCallback)
        {
            baseDir = appBaseDir ?? AppDomain.CurrentDomain.BaseDirectory;
            onToggleWindowMode = toggleWindowModeCallback;
            onEngineSwitched = engineSwitchedCallback;

            BackColor = Color.FromArgb(255, 250, 240);
            Font = new Font("Microsoft YaHei UI", 9f);

            topBar = new Panel
            {
                Dock = DockStyle.Top,
                Height = 38,
                Visible = false,
                BackColor = Color.FromArgb(255, 247, 232),
                Padding = new Padding(10, 4, 10, 4)
            };
            topBar.Paint += delegate(object s, PaintEventArgs pe)
            {
                using (var pen = new Pen(Color.FromArgb(238, 214, 178)))
                {
                    pe.Graphics.DrawLine(pen, 0, topBar.Height - 1, topBar.Width, topBar.Height - 1);
                }
            };

            titleLabel = new Label
            {
                Text = "🎙 原生配音引擎 · Index-TTS2 (7860)",
                Dock = DockStyle.Fill,
                TextAlign = ContentAlignment.MiddleLeft,
                ForeColor = Color.FromArgb(120, 53, 15),
                Font = new Font("Microsoft YaHei UI", 9.2f, FontStyle.Bold),
                AutoEllipsis = true
            };

            btnTts1 = CreateBarButton("TTS1 · 7860", 92, true);
            btnTts1.Click += delegate
            {
                Task ignored = ActivateEngineAsync("tts1", "http://127.0.0.1:7860/", false);
            };

            btnTts2 = CreateBarButton("TTS2 · 8808", 92, false);
            btnTts2.Click += delegate
            {
                Task ignored = ActivateEngineAsync("tts2", "http://127.0.0.1:8808/", false);
            };

            btnReload = CreateBarButton("🔄 刷新", 72, false);
            btnReload.Click += delegate { ReloadActive(); };

            btnBrowser = CreateBarButton("🌐 浏览器打开", 104, false);
            btnBrowser.Click += delegate
            {
                string u = activeEngine == "tts2" ? "http://127.0.0.1:8808/" : "http://127.0.0.1:7860/";
                try { Process.Start(new ProcessStartInfo(u) { UseShellExecute = true }); } catch { }
            };

            btnPopout = CreateBarButton("🗗 独立大窗", 96, true);
            btnPopout.Click += delegate
            {
                if (onToggleWindowMode != null) onToggleWindowMode();
            };

            var rightFlow = new FlowLayoutPanel
            {
                Dock = DockStyle.Right,
                AutoSize = true,
                WrapContents = false,
                FlowDirection = FlowDirection.LeftToRight,
                BackColor = Color.Transparent,
                Padding = new Padding(0, 1, 0, 0)
            };
            rightFlow.Controls.Add(btnTts1);
            rightFlow.Controls.Add(btnTts2);
            rightFlow.Controls.Add(btnReload);
            rightFlow.Controls.Add(btnBrowser);
            rightFlow.Controls.Add(btnPopout);

            topBar.Controls.Add(titleLabel);
            topBar.Controls.Add(rightFlow);

            stagePanel = new Panel
            {
                Dock = DockStyle.Fill,
                BackColor = Color.FromArgb(255, 251, 245)
            };

            tts1Pane = new TtsEngineWebViewPane("tts1", "Index-TTS2 原生配音工作台", 7860, baseDir);
            tts2Pane = new TtsEngineWebViewPane("tts2", "VoxCPM2 情感克隆工作台", 8808, baseDir);
            tts2Pane.Visible = false;

            stagePanel.Controls.Add(tts2Pane);
            stagePanel.Controls.Add(tts1Pane);
            tts1Pane.BringToFront();

            Controls.Add(stagePanel);
            Controls.Add(topBar);
        }

        private static Button CreateBarButton(string text, int width, bool primary)
        {
            var btn = new Button
            {
                Text = text,
                Width = width,
                Height = 28,
                FlatStyle = FlatStyle.Flat,
                Cursor = Cursors.Hand,
                Margin = new Padding(6, 0, 0, 0),
                Font = new Font("Microsoft YaHei UI", 8.6f, primary ? FontStyle.Bold : FontStyle.Regular),
                BackColor = primary ? Color.FromArgb(194, 98, 22) : Color.White,
                ForeColor = primary ? Color.White : Color.FromArgb(120, 53, 15)
            };
            btn.FlatAppearance.BorderSize = primary ? 0 : 1;
            btn.FlatAppearance.BorderColor = Color.FromArgb(228, 194, 146);
            return btn;
        }

        public void SetStandaloneMode(bool isStandalone)
        {
            standaloneMode = isStandalone;
            topBar.Visible = isStandalone;
            btnPopout.Text = standaloneMode ? "⤵ 停靠回工作台" : "🗗 独立大窗";
        }

        private static bool IsLocalPortAccepting(int port, int timeoutMs)
        {
            try
            {
                using (var client = new TcpClient())
                {
                    IAsyncResult ar = client.BeginConnect("127.0.0.1", port, null, null);
                    bool signaled = ar.AsyncWaitHandle.WaitOne(timeoutMs);
                    if (!signaled)
                    {
                        return false;
                    }
                    client.EndConnect(ar);
                    return client.Connected;
                }
            }
            catch
            {
                return false;
            }
        }

        private static Task<string> RequestStartTtsBackendAsync(string origin, string engine)
        {
            string cleanOrigin = (origin ?? "").Trim().TrimEnd('/');
            if (string.IsNullOrEmpty(cleanOrigin))
            {
                return Task.FromResult("");
            }
            return Task.Run(delegate
            {
                try
                {
                    string apiUrl = cleanOrigin + "/api/v1/tts/" + engine + "/start";
                    byte[] body = Encoding.UTF8.GetBytes("{\"devicePolicy\":\"auto\"}");
                    var req = (HttpWebRequest)WebRequest.Create(apiUrl);
                    req.Method = "POST";
                    req.ContentType = "application/json; charset=utf-8";
                    req.Timeout = 40000;
                    req.ReadWriteTimeout = 40000;
                    req.Proxy = null;
                    req.ContentLength = body.Length;
                    using (Stream reqStream = req.GetRequestStream())
                    {
                        reqStream.Write(body, 0, body.Length);
                    }
                    using (req.GetResponse())
                    {
                        return "";
                    }
                }
                catch (WebException wex)
                {
                    try
                    {
                        if (wex.Response != null)
                        {
                            using (Stream errStream = wex.Response.GetResponseStream())
                            {
                                if (errStream != null)
                                {
                                    using (var reader = new StreamReader(errStream, Encoding.UTF8))
                                    {
                                        string raw = reader.ReadToEnd();
                                        Dictionary<string, object> obj = JsonHelper.ParseObject(raw);
                                        string errMsg = JsonHelper.GetString(obj, "error", "");
                                        if (string.IsNullOrEmpty(errMsg))
                                        {
                                            errMsg = JsonHelper.GetString(obj, "message", "");
                                        }
                                        if (!string.IsNullOrEmpty(errMsg))
                                        {
                                            return errMsg;
                                        }
                                    }
                                }
                            }
                        }
                    }
                    catch
                    {
                    }
                    return "";
                }
                catch
                {
                    return "";
                }
            });
        }

        public async Task ActivateEngineAsync(string engine, string targetUrl, bool forceReload)
        {
            if (IsDisposed) return;
            string norm = string.Equals(engine, "tts2", StringComparison.OrdinalIgnoreCase) ? "tts2" : "tts1";
            int myGen = ++activationGen;
            activeEngine = norm;

            UpdateHeaderHighlight();

            TtsEngineWebViewPane activePane;
            int targetPort;
            string resolvedUrl;
            if (norm == "tts2")
            {
                tts1Pane.Visible = false;
                tts2Pane.Visible = true;
                tts2Pane.BringToFront();
                activePane = tts2Pane;
                targetPort = 8808;
                resolvedUrl = string.IsNullOrWhiteSpace(targetUrl) ? "http://127.0.0.1:8808/" : targetUrl;
            }
            else
            {
                tts2Pane.Visible = false;
                tts1Pane.Visible = true;
                tts1Pane.BringToFront();
                activePane = tts1Pane;
                targetPort = 7860;
                resolvedUrl = string.IsNullOrWhiteSpace(targetUrl) ? "http://127.0.0.1:7860/" : targetUrl;
            }

            if (onEngineSwitched != null)
            {
                onEngineSwitched(activeEngine);
            }

            bool portAlive = await Task.Run(delegate { return IsLocalPortAccepting(targetPort, 250); });
            if (IsDisposed || myGen != activationGen) return;

            if (!portAlive)
            {
                activePane.ShowStatus("正在自动启动本地配音模型，请稍候…");
                Task<string> startTask = RequestStartTtsBackendAsync(coreOrigin, norm);

                DateTime deadline = DateTime.UtcNow.AddSeconds(35);
                while (DateTime.UtcNow < deadline)
                {
                    await Task.Delay(600);
                    if (IsDisposed || myGen != activationGen) return;

                    portAlive = await Task.Run(delegate { return IsLocalPortAccepting(targetPort, 250); });
                    if (IsDisposed || myGen != activationGen) return;
                    if (portAlive)
                    {
                        break;
                    }
                    if (startTask != null && startTask.IsCompleted)
                    {
                        string startErr = "";
                        try { startErr = startTask.Result ?? ""; } catch { }
                        if (!string.IsNullOrEmpty(startErr))
                        {
                            activePane.ShowStatus("本地配音模型未能自动启动：" + startErr + "\n请先在运行库管理中心挂载对应模型目录，然后点击上方「刷新」。");
                            return;
                        }
                    }
                }

                if (!portAlive)
                {
                    activePane.ShowStatus("等待本地配音模型端口（127.0.0.1:" + targetPort + "）就绪超时（35 秒）。\n模型首次加载权重可能较慢，请稍候点击上方「刷新」重试。");
                    return;
                }
            }

            if (sharedEnv == null)
            {
                string userData = Path.Combine(
                    Environment.GetFolderPath(Environment.SpecialFolder.LocalApplicationData),
                    "HuahuaToolbox", "WebView2-TTS");
                Directory.CreateDirectory(userData);
                sharedEnv = await CoreWebView2Environment.CreateAsync(null, userData, new CoreWebView2EnvironmentOptions());
                if (IsDisposed || myGen != activationGen) return;
            }

            await activePane.EnsureLoadedAsync(sharedEnv, resolvedUrl, forceReload);
        }

        public void ReloadActive()
        {
            if (IsDisposed) return;
            Task ignored = ActivateEngineAsync(activeEngine, "", true);
        }

        private void UpdateHeaderHighlight()
        {
            bool isTts1 = activeEngine != "tts2";
            titleLabel.Text = isTts1
                ? "🎙 原生配音引擎 · Index-TTS2 (127.0.0.1:7860)"
                : "🎙 原生配音引擎 · VoxCPM2 (127.0.0.1:8808)";

            btnTts1.BackColor = isTts1 ? Color.FromArgb(194, 98, 22) : Color.White;
            btnTts1.ForeColor = isTts1 ? Color.White : Color.FromArgb(120, 53, 15);
            btnTts1.FlatAppearance.BorderSize = isTts1 ? 0 : 1;

            btnTts2.BackColor = !isTts1 ? Color.FromArgb(194, 98, 22) : Color.White;
            btnTts2.ForeColor = !isTts1 ? Color.White : Color.FromArgb(120, 53, 15);
            btnTts2.FlatAppearance.BorderSize = !isTts1 ? 0 : 1;
        }

        protected override void Dispose(bool disposing)
        {
            if (disposing)
            {
                try { tts1Pane.Dispose(); } catch { }
                try { tts2Pane.Dispose(); } catch { }
            }
            base.Dispose(disposing);
        }
    }

    /// <summary>
    /// Coordinates the dual keep-alive TtsWorkspacePanel between docked overlay mode inside StudioShellForm
    /// and a detached standalone top-level window without restarting or losing WebView2 session state.
    /// </summary>
    internal sealed class TtsHostController : IDisposable
    {
        private readonly StudioShellForm ownerShell;
        private readonly string baseDir;
        private readonly Action<string, string, bool> onStateChanged;

        private TtsWorkspacePanel panel;
        private Form standaloneForm;
        private bool isDocked;
        private string coreOrigin = "";
        private Rectangle lastDockBounds = Rectangle.Empty;

        public string CoreOrigin
        {
            get { return coreOrigin; }
            set
            {
                coreOrigin = value ?? "";
                if (panel != null && !panel.IsDisposed)
                {
                    panel.CoreOrigin = coreOrigin;
                }
            }
        }

        public string ActiveEngine
        {
            get { return panel != null && !panel.IsDisposed ? panel.ActiveEngine : "tts1"; }
        }

        public bool IsStandalone
        {
            get { return standaloneForm != null && !standaloneForm.IsDisposed && standaloneForm.Visible; }
        }

        public TtsHostController(StudioShellForm shell, string appBaseDir, Action<string, string, bool> stateChangedCallback)
        {
            ownerShell = shell;
            baseDir = appBaseDir ?? AppDomain.CurrentDomain.BaseDirectory;
            onStateChanged = stateChangedCallback;
        }

        private TtsWorkspacePanel EnsurePanel()
        {
            if (panel == null || panel.IsDisposed)
            {
                panel = new TtsWorkspacePanel(baseDir, ToggleDockWindowMode, delegate(string eng)
                {
                    NotifyState(eng, isDocked ? "dock" : "window", true);
                });
            }
            string resolvedOrigin = !string.IsNullOrEmpty(coreOrigin)
                ? coreOrigin
                : (ownerShell != null ? ownerShell.CoreOrigin : "");
            panel.CoreOrigin = resolvedOrigin;
            return panel;
        }

        public async Task OpenAsync(string engine, string mode, string url, Rectangle dockBounds)
        {
            if (ownerShell.IsDisposed) return;
            TtsWorkspacePanel p = EnsurePanel();
            bool openWindow = string.Equals(mode, "window", StringComparison.OrdinalIgnoreCase);

            if (openWindow)
            {
                AttachToStandaloneWindow(p);
            }
            else
            {
                AttachDocked(p, dockBounds);
            }
            await p.ActivateEngineAsync(engine, url, false);
            NotifyState(p.ActiveEngine, openWindow ? "window" : "dock", true);
        }

        public void ReloadActive()
        {
            if (panel != null && !panel.IsDisposed)
            {
                panel.ReloadActive();
            }
        }

        public void UpdateDockBounds(Rectangle dockBounds)
        {
            if (dockBounds.Width <= 0 || dockBounds.Height <= 0) return;
            lastDockBounds = ClampToShellClient(dockBounds);
            if (isDocked && panel != null && !panel.IsDisposed && ReferenceEquals(panel.Parent, ownerShell))
            {
                panel.Bounds = lastDockBounds;
            }
        }

        public void HideDock()
        {
            if (panel != null && !panel.IsDisposed && isDocked && ReferenceEquals(panel.Parent, ownerShell))
            {
                panel.Visible = false;
                NotifyState(panel.ActiveEngine, "dock", false);
            }
        }

        private void ToggleDockWindowMode()
        {
            if (panel == null || panel.IsDisposed) return;
            if (isDocked)
            {
                AttachToStandaloneWindow(panel);
                NotifyState(panel.ActiveEngine, "window", true);
            }
            else
            {
                Rectangle target = !lastDockBounds.IsEmpty
                    ? lastDockBounds
                    : new Rectangle(240, 120, Math.Max(480, ownerShell.ClientSize.Width - 260), Math.Max(360, ownerShell.ClientSize.Height - 140));
                AttachDocked(panel, target);
                NotifyState(panel.ActiveEngine, "dock", true);
            }
        }

        private void AttachDocked(TtsWorkspacePanel p, Rectangle bounds)
        {
            if (standaloneForm != null && !standaloneForm.IsDisposed)
            {
                if (ReferenceEquals(p.Parent, standaloneForm))
                {
                    standaloneForm.Controls.Remove(p);
                }
                standaloneForm.Hide();
            }

            Rectangle rect = ClampToShellClient(bounds);
            lastDockBounds = rect;
            p.Dock = DockStyle.None;
            p.Bounds = rect;
            p.SetStandaloneMode(false);

            if (!ReferenceEquals(p.Parent, ownerShell))
            {
                ownerShell.Controls.Add(p);
            }
            p.Visible = true;
            p.BringToFront();
            isDocked = true;
        }

        private void AttachToStandaloneWindow(TtsWorkspacePanel p)
        {
            if (ReferenceEquals(p.Parent, ownerShell))
            {
                ownerShell.Controls.Remove(p);
            }
            isDocked = false;

            if (standaloneForm == null || standaloneForm.IsDisposed)
            {
                standaloneForm = new Form
                {
                    Text = "🎙 花花 TTS 配音原生工作台（Index-TTS2 · VoxCPM2）",
                    Size = new Size(1380, 880),
                    MinimumSize = new Size(920, 620),
                    StartPosition = FormStartPosition.CenterScreen,
                    ShowInTaskbar = true,
                    BackColor = Color.FromArgb(255, 251, 245)
                };
                if (ownerShell.Icon != null) standaloneForm.Icon = ownerShell.Icon;
                standaloneForm.FormClosing += delegate(object s, FormClosingEventArgs e)
                {
                    if (!ownerShell.IsShellClosing && e.CloseReason == CloseReason.UserClosing)
                    {
                        e.Cancel = true;
                        standaloneForm.Hide();
                        NotifyState(ActiveEngine, "window", false);
                    }
                };
            }

            p.Dock = DockStyle.Fill;
            p.SetStandaloneMode(true);
            if (!ReferenceEquals(p.Parent, standaloneForm))
            {
                standaloneForm.Controls.Add(p);
            }
            p.Visible = true;

            if (!standaloneForm.Visible) standaloneForm.Show();
            if (standaloneForm.WindowState == FormWindowState.Minimized) standaloneForm.WindowState = FormWindowState.Normal;
            standaloneForm.BringToFront();
            standaloneForm.Activate();
        }

        private Rectangle ClampToShellClient(Rectangle raw)
        {
            int cw = Math.Max(320, ownerShell.ClientSize.Width);
            int ch = Math.Max(240, ownerShell.ClientSize.Height);
            if (raw.Width < 100 || raw.Height < 100)
            {
                return new Rectangle(240, 120, Math.Max(320, cw - 260), Math.Max(240, ch - 140));
            }
            int x = Math.Max(0, Math.Min(cw - 120, raw.X));
            int y = Math.Max(0, Math.Min(ch - 120, raw.Y));
            int w = Math.Max(120, Math.Min(cw - x, raw.Width));
            int h = Math.Max(120, Math.Min(ch - y, raw.Height));
            return new Rectangle(x, y, w, h);
        }

        private void NotifyState(string engine, string mode, bool visible)
        {
            if (onStateChanged != null)
            {
                try { onStateChanged(engine, mode, visible); } catch { }
            }
        }

        public void Dispose()
        {
            if (panel != null)
            {
                try { panel.Dispose(); } catch { }
                panel = null;
            }
            if (standaloneForm != null)
            {
                try
                {
                    if (!standaloneForm.IsDisposed) standaloneForm.Close();
                    standaloneForm.Dispose();
                }
                catch { }
                standaloneForm = null;
            }
        }
    }
}
