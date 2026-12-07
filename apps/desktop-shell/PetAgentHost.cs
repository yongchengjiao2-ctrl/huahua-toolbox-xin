using System;
using System.Collections.Generic;
using System.Drawing;
using System.Globalization;
using System.Runtime.InteropServices;
using System.Threading.Tasks;
using System.Windows.Forms;
using Microsoft.Web.WebView2.Core;
using Microsoft.Web.WebView2.WinForms;

namespace HuahuaToolboxV6
{
    /// <summary>
    /// Floating TopMost Desktop Pet AI Agent companion window (/?petAgentPopup=1).
    /// Strictly C# 5.0 compatible for Windows built-in Framework64 v4.0.30319 csc.exe (/langversion:5 /warnaserror+).
    /// </summary>
    internal sealed class PetAgentFloatingForm : Form
    {
        private const int DWMWA_WINDOW_CORNER_PREFERENCE = 33;
        private const int DWMWCP_ROUND = 2;

        [DllImport("dwmapi.dll")]
        private static extern int DwmSetWindowAttribute(IntPtr hwnd, int attr, ref int attrValue, int attrSize);

        private readonly StudioShellForm ownerShell;
        private readonly CoreWebView2Environment webEnv;
        private readonly WebView2 agentWebView = new WebView2 { Dock = DockStyle.Fill };
        private bool initialized;

        public PetAgentFloatingForm(StudioShellForm owner, CoreWebView2Environment env, Icon appIcon)
        {
            ownerShell = owner;
            webEnv = env;

            Text = "花花桌宠智能体";
            FormBorderStyle = FormBorderStyle.None;
            StartPosition = FormStartPosition.Manual;
            Size = new Size(400, 540);
            MinimumSize = new Size(360, 480);
            ShowInTaskbar = false;
            TopMost = true;
            BackColor = Color.FromArgb(28, 26, 35);
            agentWebView.DefaultBackgroundColor = Color.FromArgb(28, 26, 35);
            if (appIcon != null)
            {
                Icon = appIcon;
            }

            Controls.Add(agentWebView);

            FormClosing += delegate(object s, FormClosingEventArgs e)
            {
                if (!ownerShell.IsShellClosing && e.CloseReason == CloseReason.UserClosing)
                {
                    e.Cancel = true;
                    Hide();
                }
            };
        }

        protected override void OnHandleCreated(EventArgs e)
        {
            base.OnHandleCreated(e);
            try
            {
                int pref = DWMWCP_ROUND;
                DwmSetWindowAttribute(Handle, DWMWA_WINDOW_CORNER_PREFERENCE, ref pref, sizeof(int));
            }
            catch
            {
            }
        }

        public bool OwnsCoreWebView(CoreWebView2 core)
        {
            return core != null && !IsDisposed && agentWebView != null && !agentWebView.IsDisposed &&
                   ReferenceEquals(agentWebView.CoreWebView2, core);
        }

        public async Task EnsureLoadedAsync(string targetUrl)
        {
            if (IsDisposed) return;
            if (!initialized)
            {
                await agentWebView.EnsureCoreWebView2Async(webEnv);
                await ownerShell.ConfigureWebViewBridgeAsync(agentWebView.CoreWebView2);
                initialized = true;
                agentWebView.CoreWebView2.Navigate(targetUrl);
            }
        }

        public void PositionBesidePet(Rectangle petBounds)
        {
            Point refPt = petBounds.Width > 0 ? petBounds.Location : Cursor.Position;
            Rectangle work = Screen.FromPoint(refPt).WorkingArea;
            if (work.Width <= 0 || work.Height <= 0)
            {
                work = Screen.PrimaryScreen != null
                    ? Screen.PrimaryScreen.WorkingArea
                    : new Rectangle(0, 0, 1440, 900);
            }

            int x;
            int y;
            if (petBounds.Width > 0 && petBounds.Height > 0)
            {
                // Prefer placing to the left of the desktop pet if there is room, else to its right
                int leftCandidate = petBounds.Left - Width - 12;
                if (leftCandidate >= work.Left + 8)
                {
                    x = leftCandidate;
                }
                else
                {
                    x = petBounds.Right + 12;
                }
                y = petBounds.Bottom - Height;
            }
            else
            {
                x = work.Right - Width - 28;
                y = work.Bottom - Height - 84;
            }

            int clampedX = Math.Max(work.Left + 8, Math.Min(x, work.Right - Width - 8));
            int clampedY = Math.Max(work.Top + 8, Math.Min(y, work.Bottom - Height - 8));
            Location = new Point(clampedX, clampedY);
        }

        public void PostMessageToAgentWeb(Dictionary<string, object> payload)
        {
            if (IsDisposed || !initialized || agentWebView == null || agentWebView.CoreWebView2 == null)
            {
                return;
            }
            try
            {
                agentWebView.CoreWebView2.PostWebMessageAsJson(JsonHelper.Serialize(payload));
            }
            catch
            {
            }
        }

        protected override void Dispose(bool disposing)
        {
            if (disposing)
            {
                agentWebView.Dispose();
            }
            base.Dispose(disposing);
        }
    }

    internal sealed class PetAgentHostController : IDisposable
    {
        private readonly StudioShellForm ownerShell;
        private PetAgentFloatingForm popupForm;
        private bool disposed;

        public PetAgentHostController(StudioShellForm owner)
        {
            ownerShell = owner;
        }

        public bool HandleShortcutKey(Keys keyData)
        {
            if (keyData == (Keys.Control | Keys.Shift | Keys.A))
            {
                ownerShell.TriggerTogglePetAgentFromShortcut();
                return true;
            }
            return false;
        }

        public async Task OpenPopupAsync(CoreWebView2Environment env, string coreOrigin, Icon appIcon, Rectangle petBounds, bool startRealtime)
        {
            if (disposed || ownerShell == null || ownerShell.IsDisposed || env == null || string.IsNullOrWhiteSpace(coreOrigin))
            {
                return;
            }

            string url = string.Format(CultureInfo.InvariantCulture, "{0}/?petAgentPopup=1", coreOrigin.TrimEnd('/'));
            if (popupForm == null || popupForm.IsDisposed)
            {
                popupForm = new PetAgentFloatingForm(ownerShell, env, appIcon);
                popupForm.PositionBesidePet(petBounds);
                await popupForm.EnsureLoadedAsync(url);
                popupForm.Show();
                popupForm.BringToFront();
                popupForm.Activate();
            }
            else
            {
                if (!popupForm.Visible)
                {
                    popupForm.PositionBesidePet(petBounds);
                    popupForm.Show();
                }
                if (popupForm.WindowState == FormWindowState.Minimized)
                {
                    popupForm.WindowState = FormWindowState.Normal;
                }
                popupForm.BringToFront();
                popupForm.Activate();
            }

            if (startRealtime)
            {
                var msg = new Dictionary<string, object>
                {
                    { "type", "toggle_pet_realtime_voice" }
                };
                popupForm.PostMessageToAgentWeb(msg);
            }
        }

        public async Task TogglePopupAsync(CoreWebView2Environment env, string coreOrigin, Icon appIcon, Rectangle petBounds)
        {
            if (popupForm != null && !popupForm.IsDisposed && popupForm.Visible)
            {
                popupForm.Hide();
                return;
            }
            await OpenPopupAsync(env, coreOrigin, appIcon, petBounds, false);
        }

        public void HidePopup()
        {
            if (popupForm != null && !popupForm.IsDisposed && popupForm.Visible)
            {
                popupForm.Hide();
            }
        }

        public IntPtr GetPopupHandle()
        {
            if (popupForm != null && !popupForm.IsDisposed && popupForm.IsHandleCreated)
            {
                return popupForm.Handle;
            }
            return IntPtr.Zero;
        }

        public Form GetPopupFormIfOwns(CoreWebView2 core)
        {
            if (popupForm != null && !popupForm.IsDisposed && popupForm.OwnsCoreWebView(core))
            {
                return popupForm;
            }
            return null;
        }

        public void Dispose()
        {
            if (disposed) return;
            disposed = true;
            var form = popupForm;
            popupForm = null;
            if (form != null)
            {
                try
                {
                    if (!form.IsDisposed) form.Close();
                    form.Dispose();
                }
                catch
                {
                }
            }
        }
    }
}
