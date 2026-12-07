using System;
using System.Collections.Generic;
using System.Diagnostics;
using System.Drawing;
using System.Drawing.Drawing2D;
using System.Drawing.Imaging;
using System.Drawing.Text;
using System.IO;
using System.Runtime.InteropServices;
using System.Security.Cryptography;
using System.Text;
using System.Web.Script.Serialization;
using System.Windows.Forms;

namespace HuahuaToolboxV6
{
    /// <summary>
    /// Metadata entry loaded from tools\pet-library\catalog.json (469 real RGBA sprite companions).
    /// </summary>
    internal sealed class PetSpriteCatalogEntry
    {
        public string id { get; set; }
        public string name { get; set; }
        public string source { get; set; }
        public string license { get; set; }
        public string author { get; set; }
        public string url { get; set; }
        public string sha256 { get; set; }
        public string blobSha1 { get; set; }
        public string kind { get; set; }
        public string bundled { get; set; }
        public int frames { get; set; }
        public int columns { get; set; }

        public PetSpriteCatalogEntry()
        {
            id = "";
            name = "";
            source = "";
            license = "MIT";
            author = "";
            url = "";
            sha256 = "";
            blobSha1 = "";
            kind = "atlas";
            bundled = "";
            frames = 48;
            columns = 8;
        }
    }

    /// <summary>
    /// Shared asset discovery and catalog loader for tools\pet-library\ (469 real RGBA sprites)
    /// and graceful fallback transparent golden tabby cat image (huahua-wave-256.png).
    /// </summary>
    internal static class PetSpriteLibraryResolver
    {
        private static readonly object CacheLock = new object();
        private static string cachedLibDir = "";
        private static List<PetSpriteCatalogEntry> cachedEntries;

        public static string ResolvePetLibraryDir(string baseDir)
        {
            string localApp = Environment.GetFolderPath(Environment.SpecialFolder.LocalApplicationData);
            string[] candidates = new string[]
            {
                Path.Combine(baseDir ?? "", "tools", "pet-library"),
                RuntimeLinksStore.ReadLink("pet-library"),
                Environment.GetEnvironmentVariable("HUAHUA_PET_LIBRARY_DIR"),
                Path.Combine(RuntimeLinksStore.GetDataRoot(), "runtimes", "pet-library"),
                Path.Combine(localApp, "花花的工具箱", "tools", "pet-library"),
                Path.Combine(localApp, "HuahuaToolboxV6", "tools", "pet-library")
            };

            for (int i = 0; i < candidates.Length; i++)
            {
                string valid = NormalizePetLibraryDir(candidates[i]);
                if (!string.IsNullOrEmpty(valid))
                {
                    return valid;
                }
            }

            // Walk upward from baseDir for dev/staging layouts
            string cur = baseDir;
            for (int depth = 0; depth < 6 && !string.IsNullOrEmpty(cur); depth++)
            {
                string valid = NormalizePetLibraryDir(Path.Combine(cur, "tools", "pet-library"));
                if (!string.IsNullOrEmpty(valid))
                {
                    return valid;
                }
                cur = Path.GetDirectoryName(cur);
            }
            return "";
        }

        public static string NormalizePetLibraryDir(string rawPath)
        {
            if (string.IsNullOrWhiteSpace(rawPath)) return "";
            string clean = rawPath.Trim();
            try
            {
                if (File.Exists(clean)) clean = Path.GetDirectoryName(clean);
                if (string.IsNullOrEmpty(clean) || !Directory.Exists(clean)) return "";

                string[] tries = new string[]
                {
                    clean,
                    Path.Combine(clean, "tools", "pet-library"),
                    Path.Combine(clean, "pet-library")
                };
                for (int i = 0; i < tries.Length; i++)
                {
                    string d = tries[i];
                    if (Directory.Exists(d) && File.Exists(Path.Combine(d, "catalog.json")))
                    {
                        return Path.GetFullPath(d);
                    }
                }
            }
            catch
            {
            }
            return "";
        }

        public static string ResolveFallbackHuahuaPng(string baseDir)
        {
            List<string> candidates = new List<string>();
            if (!string.IsNullOrEmpty(baseDir))
            {
                candidates.Add(Path.Combine(baseDir, "ui", "brand", "huahua-wave-256.png"));
                candidates.Add(Path.Combine(baseDir, "brand", "huahua-wave-256.png"));
                candidates.Add(Path.Combine(baseDir, "assets", "huahua-wave-256.png"));
            }
            string cur = baseDir;
            for (int depth = 0; depth < 6 && !string.IsNullOrEmpty(cur); depth++)
            {
                candidates.Add(Path.Combine(cur, "apps", "workspace-ui", "public", "brand", "huahua-wave-256.png"));
                candidates.Add(Path.Combine(cur, "apps", "workspace-web", "brand", "huahua-wave-256.png"));
                candidates.Add(Path.Combine(cur, "ui", "brand", "huahua-wave-256.png"));
                cur = Path.GetDirectoryName(cur);
            }
            for (int i = 0; i < candidates.Count; i++)
            {
                try
                {
                    if (File.Exists(candidates[i])) return Path.GetFullPath(candidates[i]);
                }
                catch
                {
                }
            }
            return "";
        }

        public static List<PetSpriteCatalogEntry> LoadCatalog(string baseDir, out string detectedDir)
        {
            detectedDir = ResolvePetLibraryDir(baseDir);
            lock (CacheLock)
            {
                if (cachedEntries != null && string.Equals(cachedLibDir, detectedDir, StringComparison.OrdinalIgnoreCase))
                {
                    return cachedEntries;
                }
                List<PetSpriteCatalogEntry> loaded = new List<PetSpriteCatalogEntry>();
                if (!string.IsNullOrEmpty(detectedDir))
                {
                    string catFile = Path.Combine(detectedDir, "catalog.json");
                    if (File.Exists(catFile))
                    {
                        try
                        {
                            string raw = File.ReadAllText(catFile, Encoding.UTF8);
                            var js = new JavaScriptSerializer();
                            js.MaxJsonLength = 16 * 1024 * 1024;
                            List<PetSpriteCatalogEntry> parsed = js.Deserialize<List<PetSpriteCatalogEntry>>(raw);
                            if (parsed != null) loaded = parsed;
                        }
                        catch
                        {
                        }
                    }
                }
                cachedLibDir = detectedDir;
                cachedEntries = loaded;
                return cachedEntries;
            }
        }

        public static string ResolveSpriteFile(string libDir, PetSpriteCatalogEntry entry, string requestedId)
        {
            if (!string.IsNullOrEmpty(libDir))
            {
                if (entry != null && !string.IsNullOrEmpty(entry.bundled) &&
                    string.Equals(Path.GetFileName(entry.bundled), entry.bundled, StringComparison.OrdinalIgnoreCase))
                {
                    string bundledPath = Path.Combine(libDir, entry.bundled);
                    if (File.Exists(bundledPath)) return bundledPath;
                }

                string idLow = (requestedId ?? "").Trim().ToLowerInvariant();
                string alias = "";
                if (idLow == "corgi-companion" || idLow == "corgi-companion--cxian0928-afk")
                {
                    alias = "corgi-companion--cxian0928-afk.png";
                }
                else if (idLow == "desk-otter" || idLow == "desk-otter--zihualiu1997")
                {
                    alias = "desk-otter--zihualiu1997.png";
                }
                else if (idLow == "dsh-default" || idLow == "default-dsh")
                {
                    alias = "default-dsh.png";
                }
                if (!string.IsNullOrEmpty(alias))
                {
                    string aliasPath = Path.Combine(libDir, alias);
                    if (File.Exists(aliasPath)) return aliasPath;
                }
            }

            string idKey = entry != null && !string.IsNullOrEmpty(entry.id) ? entry.id : (requestedId ?? "");
            if (!string.IsNullOrEmpty(idKey))
            {
                string cached = GetV5CachedSpritePath(idKey);
                if (!string.IsNullOrEmpty(cached) && File.Exists(cached)) return cached;
            }
            return "";
        }

        public static string GetV5CachedSpritePath(string petId)
        {
            if (string.IsNullOrWhiteSpace(petId)) return "";
            try
            {
                string localApp = Environment.GetFolderPath(Environment.SpecialFolder.LocalApplicationData);
                byte[] hashBytes;
                using (SHA256 sha = SHA256.Create())
                {
                    hashBytes = sha.ComputeHash(Encoding.UTF8.GetBytes(petId));
                }
                string hex = BitConverter.ToString(hashBytes).Replace("-", "").ToLowerInvariant();
                return Path.Combine(localApp, "HuahuaToolbox", "DesktopPets", "cache", hex + ".png");
            }
            catch
            {
                return "";
            }
        }
    }

    /// <summary>
    /// Decodes a real RGBA spritesheet (atlas or video-tile PNG) or single transparent PNG
    /// and computes exact per-cell visible alpha bounding box for flicker-free UpdateLayeredWindow blitting.
    /// </summary>
    internal sealed class PetSpriteAnimation : IDisposable
    {
        public readonly Bitmap Atlas;
        public readonly int CellWidth;
        public readonly int CellHeight;
        public readonly Rectangle Crop;
        public readonly List<int>[] Rows;
        public readonly bool IsSingleFrame;

        public PetSpriteAnimation(string path, PetSpriteCatalogEntry entry)
        {
            using (Image source = Image.FromFile(path))
            {
                Atlas = new Bitmap(source.Width, source.Height, PixelFormat.Format32bppArgb);
                using (Graphics g = Graphics.FromImage(Atlas))
                {
                    g.CompositingMode = CompositingMode.SourceCopy;
                    g.DrawImageUnscaled(source, 0, 0);
                }
            }

            bool single = entry == null || (entry.columns <= 1 && entry.frames <= 1) || Atlas.Width < 512;
            if (single)
            {
                IsSingleFrame = true;
                CellWidth = Atlas.Width;
                CellHeight = Atlas.Height;
                Crop = ComputeOpaqueBounds(Atlas, 0, 0, Atlas.Width, Atlas.Height);
                Rows = new List<int>[] { new List<int> { 0 } };
                return;
            }

            IsSingleFrame = false;
            int columns = entry.columns > 0 ? entry.columns : 8;
            bool isAtlas = string.Equals(entry.kind, "atlas", StringComparison.OrdinalIgnoreCase);
            int rowCount = isAtlas ? 9 : (int)Math.Ceiling((double)Math.Max(1, entry.frames) / columns);
            if (rowCount < 1) rowCount = 1;

            CellWidth = Atlas.Width / columns;
            CellHeight = isAtlas && Atlas.Height >= 208 * rowCount ? 208 : Atlas.Height / rowCount;
            if (CellWidth < 1 || CellHeight < 1)
            {
                IsSingleFrame = true;
                CellWidth = Atlas.Width;
                CellHeight = Atlas.Height;
                Crop = new Rectangle(0, 0, Atlas.Width, Atlas.Height);
                Rows = new List<int>[] { new List<int> { 0 } };
                return;
            }

            Rows = new List<int>[isAtlas ? rowCount : 1];
            for (int r = 0; r < Rows.Length; r++)
            {
                Rows[r] = new List<int>();
            }

            BitmapData locked = Atlas.LockBits(
                new Rectangle(0, 0, Atlas.Width, Atlas.Height),
                ImageLockMode.ReadWrite,
                PixelFormat.Format32bppArgb);

            int left = CellWidth;
            int top = CellHeight;
            int right = -1;
            int bottom = -1;
            try
            {
                int stride = Math.Abs(locked.Stride);
                byte[] pixels = new byte[stride * Atlas.Height];
                Marshal.Copy(locked.Scan0, pixels, 0, pixels.Length);

                for (int index = 0; index < rowCount * columns; index++)
                {
                    int cx = (index % columns) * CellWidth;
                    int cy = (index / columns) * CellHeight;
                    if (cx + CellWidth > Atlas.Width || cy + CellHeight > Atlas.Height) continue;

                    bool found = false;
                    for (int y = 0; y < CellHeight; y++)
                    {
                        int rowOffset = (cy + y) * stride;
                        for (int x = 0; x < CellWidth; x++)
                        {
                            int alphaIndex = rowOffset + (cx + x) * 4 + 3;
                            if (pixels[alphaIndex] < 10)
                            {
                                pixels[alphaIndex] = 0;
                                continue;
                            }
                            found = true;
                            if (x < left) left = x;
                            if (y < top) top = y;
                            if (x > right) right = x;
                            if (y > bottom) bottom = y;
                        }
                    }
                    if (found)
                    {
                        Rows[isAtlas ? (index / columns) : 0].Add(index);
                    }
                }
                Marshal.Copy(pixels, 0, locked.Scan0, pixels.Length);
            }
            finally
            {
                Atlas.UnlockBits(locked);
            }

            if (right < left || bottom < top)
            {
                Crop = new Rectangle(0, 0, CellWidth, CellHeight);
            }
            else
            {
                Crop = Rectangle.FromLTRB(left, top, right + 1, bottom + 1);
            }

            int fallbackFrame = 0;
            for (int r = 0; r < Rows.Length; r++)
            {
                if (Rows[r].Count > 0)
                {
                    fallbackFrame = Rows[r][0];
                    break;
                }
            }
            for (int r = 0; r < Rows.Length; r++)
            {
                if (Rows[r].Count == 0) Rows[r].Add(fallbackFrame);
            }
        }

        private static Rectangle ComputeOpaqueBounds(Bitmap bmp, int ox, int oy, int w, int h)
        {
            BitmapData locked = bmp.LockBits(new Rectangle(ox, oy, w, h), ImageLockMode.ReadOnly, PixelFormat.Format32bppArgb);
            int left = w;
            int top = h;
            int right = -1;
            int bottom = -1;
            try
            {
                int stride = Math.Abs(locked.Stride);
                byte[] pixels = new byte[stride * h];
                Marshal.Copy(locked.Scan0, pixels, 0, pixels.Length);
                for (int y = 0; y < h; y++)
                {
                    int ro = y * stride;
                    for (int x = 0; x < w; x++)
                    {
                        if (pixels[ro + x * 4 + 3] >= 12)
                        {
                            if (x < left) left = x;
                            if (y < top) top = y;
                            if (x > right) right = x;
                            if (y > bottom) bottom = y;
                        }
                    }
                }
            }
            finally
            {
                bmp.UnlockBits(locked);
            }
            if (right < left || bottom < top) return new Rectangle(0, 0, w, h);
            return Rectangle.FromLTRB(left, top, right + 1, bottom + 1);
        }

        public Rectangle GetSourceFrame(int row, int frameIndex)
        {
            if (IsSingleFrame || Rows == null || Rows.Length == 0)
            {
                return Crop;
            }
            int safeRow = Math.Abs(row) % Rows.Length;
            List<int> list = Rows[safeRow];
            int idx = list[Math.Abs(frameIndex) % list.Count];
            int cols = Math.Max(1, Atlas.Width / CellWidth);
            int sx = (idx % cols) * CellWidth + Crop.X;
            int sy = (idx / cols) * CellHeight + Crop.Y;
            return new Rectangle(sx, sy, Crop.Width, Crop.Height);
        }

        public void Dispose()
        {
            if (Atlas != null)
            {
                Atlas.Dispose();
            }
        }
    }

    /// <summary>
    /// R8 True RGBA Sprite Desktop Pet Overlay Window.
    /// Replaces legacy GDI+ circle-ball drawing with real 469-pet RGBA spritesheets
    /// rendered via Win32 UpdateLayeredWindow + WS_EX_LAYERED | WS_EX_TOOLWINDOW | WS_EX_TOPMOST
    /// with ShowWithoutActivation = true so it NEVER steals foreground focus.
    /// Falls back gracefully to huahua-wave-256.png when pet-library is unavailable.
    ///
    /// Integration contract for Program.cs (R-INT2):
    ///   - Instantiate: new PetSpriteOverlay(NotifyPetStateToWeb, AppDomain.CurrentDomain.BaseDirectory)
    ///   - On "desktop_pet_update": ApplyPetState(characterId, characterName, action, sizePx, topMost)
    ///   - On Boss Key: HideForBossKey() / RestoreFromBossKey()
    /// </summary>
    internal sealed class PetSpriteOverlay : Form
    {
        private const int WS_EX_LAYERED = 0x00080000;
        private const int WS_EX_TOOLWINDOW = 0x00000080;
        private const int WS_EX_TOPMOST = 0x00000008;
        private const byte AC_SRC_OVER = 0x00;
        private const byte AC_SRC_ALPHA = 0x01;
        private const int ULW_ALPHA = 0x00000002;

        [StructLayout(LayoutKind.Sequential)]
        private struct POINT
        {
            public int x;
            public int y;
            public POINT(int px, int py) { x = px; y = py; }
        }

        [StructLayout(LayoutKind.Sequential)]
        private struct SIZE
        {
            public int cx;
            public int cy;
            public SIZE(int w, int h) { cx = w; cy = h; }
        }

        [StructLayout(LayoutKind.Sequential, Pack = 1)]
        private struct BLENDFUNCTION
        {
            public byte BlendOp;
            public byte BlendFlags;
            public byte SourceConstantAlpha;
            public byte AlphaFormat;
        }

        [DllImport("user32.dll", ExactSpelling = true, SetLastError = true)]
        private static extern bool UpdateLayeredWindow(
            IntPtr hwnd, IntPtr hdcDst, ref POINT pptDst, ref SIZE psize,
            IntPtr hdcSrc, ref POINT pptSrc, int crKey, ref BLENDFUNCTION pblend, int dwFlags);

        [DllImport("user32.dll", ExactSpelling = true, SetLastError = true)]
        private static extern IntPtr GetDC(IntPtr hWnd);

        [DllImport("user32.dll", ExactSpelling = true, SetLastError = true)]
        private static extern int ReleaseDC(IntPtr hWnd, IntPtr hDC);

        [DllImport("gdi32.dll", ExactSpelling = true, SetLastError = true)]
        private static extern IntPtr CreateCompatibleDC(IntPtr hDC);

        [DllImport("gdi32.dll", ExactSpelling = true, SetLastError = true)]
        private static extern bool DeleteDC(IntPtr hdc);

        [DllImport("gdi32.dll", ExactSpelling = true, SetLastError = true)]
        private static extern IntPtr SelectObject(IntPtr hDC, IntPtr hObject);

        [DllImport("gdi32.dll", ExactSpelling = true, SetLastError = true)]
        private static extern bool DeleteObject(IntPtr hObject);

        private readonly Action<bool, string, string, int, bool> syncCallback;
        private readonly string appBaseDir;
        private readonly Timer animTimer = new Timer { Interval = 110 };
        private readonly Stopwatch clock = Stopwatch.StartNew();
        private readonly Random rng = new Random();
        private readonly ContextMenuStrip petMenu = new ContextMenuStrip();

        private ToolStripMenuItem topMostItem;
        private ToolStripMenuItem walkItem;
        private PetSpriteAnimation currentAnim;
        private string detectedLibraryDir = "";
        private int catalogCount;

        private string characterId = "dsh-default";
        private string characterName = "DSH 动画伙伴 · 待机呼吸休闲";
        private string actionMode = "idle";
        private int petSizePx = 205;
        private int frameIndex;
        private int animRow;
        private long resetRowAtMs;
        private bool facingLeft;
        private int walkSpeedPx = 3;
        private bool hiddenByBossKey;
        private bool wasVisibleBeforeBoss;

        private bool dragging;
        private bool movedDuringDrag;
        private Point dragCursorStart;
        private Point dragFormStart;

        private Action<string> agentCommandCallback;
        private string bubbleText = "";
        private string bubbleTone = "info";
        private long bubbleExpireAtMs;

        public PetSpriteOverlay(Action<bool, string, string, int, bool> onSyncToWeb, string baseDir)
        {
            syncCallback = onSyncToWeb;
            appBaseDir = string.IsNullOrWhiteSpace(baseDir) ? AppDomain.CurrentDomain.BaseDirectory : baseDir;

            Text = "花花桌面精灵";
            FormBorderStyle = FormBorderStyle.None;
            ShowInTaskbar = false;
            TopMost = true;
            StartPosition = FormStartPosition.Manual;
            Size = new Size(petSizePx, petSizePx + 12);

            Rectangle work = Screen.PrimaryScreen != null
                ? Screen.PrimaryScreen.WorkingArea
                : new Rectangle(0, 0, 1440, 900);
            Location = new Point(Math.Max(work.Left + 16, work.Right - Width - 28), Math.Max(work.Top + 16, work.Bottom - Height - 18));

            BuildContextMenu();
            ContextMenuStrip = petMenu;

            LoadCharacterSprite(characterId, characterName);

            MouseDown += OnSpriteMouseDown;
            MouseMove += OnSpriteMouseMove;
            MouseUp += OnSpriteMouseUp;
            MouseDoubleClick += delegate
            {
                TriggerReaction("jump");
                EmitSync(true);
            };
            MouseWheel += delegate(object s, MouseEventArgs e)
            {
                ResizePet(e.Delta > 0 ? 16 : -16);
                EmitSync(true);
            };

            animTimer.Tick += OnAnimationTick;
            Shown += delegate
            {
                RenderLayeredFrame();
                animTimer.Start();
            };
            VisibleChanged += delegate
            {
                if (Visible)
                {
                    RenderLayeredFrame();
                    animTimer.Start();
                }
                else
                {
                    animTimer.Stop();
                }
            };
        }

        /// <summary>
        /// Critical Win32 focus guard: showing the transparent pet overlay NEVER steals foreground focus!
        /// </summary>
        protected override bool ShowWithoutActivation
        {
            get { return true; }
        }

        protected override CreateParams CreateParams
        {
            get
            {
                CreateParams cp = base.CreateParams;
                cp.ExStyle |= WS_EX_LAYERED | WS_EX_TOOLWINDOW | WS_EX_TOPMOST;
                return cp;
            }
        }

        public int GetCatalogCount()
        {
            return catalogCount;
        }

        public string GetDetectedPetLibraryPath()
        {
            return detectedLibraryDir;
        }

        public void SetAgentCommandCallback(Action<string> callback)
        {
            agentCommandCallback = callback;
        }

        public void ShowSpeechBubble(string text, string tone, int durationMs)
        {
            if (IsDisposed) return;
            string clean = (text ?? "").Trim();
            bubbleText = clean;
            bubbleTone = string.IsNullOrWhiteSpace(tone) ? "info" : tone.Trim().ToLowerInvariant();
            if (string.IsNullOrEmpty(clean) || durationMs <= 0)
            {
                bubbleExpireAtMs = 0;
            }
            else
            {
                bubbleExpireAtMs = clock.ElapsedMilliseconds + Math.Max(1200, Math.Min(30000, durationMs));
            }
            if (IsHandleCreated && Visible)
            {
                RenderLayeredFrame();
            }
        }

        private void EmitAgentCommand(string cmd)
        {
            Action<string> cb = agentCommandCallback;
            if (cb == null) return;
            try
            {
                cb(cmd);
            }
            catch
            {
            }
        }

        public void ApplyPetState(string charId, string charName, string action, int sizePx, bool topMost)
        {
            string nextId = string.IsNullOrWhiteSpace(charId) ? "huahua-kitten" : charId.Trim();
            string nextName = string.IsNullOrWhiteSpace(charName) ? nextId : charName.Trim();
            string nextAction = string.IsNullOrWhiteSpace(action) ? "idle" : action.Trim().ToLowerInvariant();
            int nextSize = Math.Max(120, Math.Min(360, sizePx <= 0 ? 205 : sizePx));

            bool changedChar = !string.Equals(characterId, nextId, StringComparison.OrdinalIgnoreCase);
            characterId = nextId;
            characterName = nextName;
            actionMode = nextAction;
            petSizePx = nextSize;
            TopMost = topMost;

            if (topMostItem != null) topMostItem.Checked = topMost;
            if (walkItem != null) walkItem.Checked = string.Equals(actionMode, "walk", StringComparison.OrdinalIgnoreCase);

            if (changedChar || currentAnim == null)
            {
                LoadCharacterSprite(characterId, characterName);
            }

            ApplyActionRow(actionMode);

            if (Width != petSizePx || Height != petSizePx + 12)
            {
                Size = new Size(petSizePx, petSizePx + 12);
                KeepOnScreen();
            }

            if (IsHandleCreated && Visible)
            {
                RenderLayeredFrame();
            }
        }

        public void TriggerReaction(string reactionAction)
        {
            actionMode = string.IsNullOrWhiteSpace(reactionAction) ? "jump" : reactionAction.Trim().ToLowerInvariant();
            if (currentAnim != null && currentAnim.Rows != null && currentAnim.Rows.Length > 1)
            {
                animRow = rng.Next(1, currentAnim.Rows.Length);
            }
            else
            {
                animRow = 0;
            }
            frameIndex = 0;
            resetRowAtMs = clock.ElapsedMilliseconds + 2500;
            if (IsHandleCreated && Visible)
            {
                RenderLayeredFrame();
            }
        }

        public void HideForBossKey()
        {
            if (IsDisposed) return;
            wasVisibleBeforeBoss = Visible;
            hiddenByBossKey = true;
            if (Visible)
            {
                Hide();
            }
        }

        public void RestoreFromBossKey()
        {
            if (IsDisposed || !hiddenByBossKey) return;
            hiddenByBossKey = false;
            if (wasVisibleBeforeBoss && !Visible)
            {
                Show();
                RenderLayeredFrame();
            }
        }

        private void ApplyActionRow(string mode)
        {
            if (currentAnim == null || currentAnim.Rows == null || currentAnim.Rows.Length <= 1)
            {
                animRow = 0;
                resetRowAtMs = 0;
                return;
            }
            int rowCount = currentAnim.Rows.Length;
            switch (mode)
            {
                case "walk":
                    animRow = Math.Min(1, rowCount - 1);
                    resetRowAtMs = 0;
                    break;
                case "wave":
                    animRow = Math.Min(2, rowCount - 1);
                    resetRowAtMs = clock.ElapsedMilliseconds + 3200;
                    break;
                case "jump":
                    animRow = Math.Min(3, rowCount - 1);
                    resetRowAtMs = clock.ElapsedMilliseconds + 2600;
                    break;
                case "focus":
                    animRow = Math.Min(4, rowCount - 1);
                    resetRowAtMs = 0;
                    break;
                default:
                    animRow = 0;
                    resetRowAtMs = 0;
                    break;
            }
        }

        private void LoadCharacterSprite(string id, string displayName)
        {
            string dir;
            List<PetSpriteCatalogEntry> catalog = PetSpriteLibraryResolver.LoadCatalog(appBaseDir, out dir);
            detectedLibraryDir = dir;
            catalogCount = catalog != null ? catalog.Count : 0;

            PetSpriteCatalogEntry matched = null;
            if (catalog != null)
            {
                for (int i = 0; i < catalog.Count; i++)
                {
                    if (string.Equals(catalog[i].id, id, StringComparison.OrdinalIgnoreCase))
                    {
                        matched = catalog[i];
                        break;
                    }
                }
            }

            string spritePath = "";
            bool wantsHuahuaFallback = string.Equals(id, "huahua-kitten", StringComparison.OrdinalIgnoreCase);

            if (!wantsHuahuaFallback)
            {
                spritePath = PetSpriteLibraryResolver.ResolveSpriteFile(dir, matched, id);
            }

            // Graceful fallback to bundled golden tabby cat transparent PNG (huahua-wave-256.png)
            if (string.IsNullOrEmpty(spritePath))
            {
                spritePath = PetSpriteLibraryResolver.ResolveFallbackHuahuaPng(appBaseDir);
                matched = null;
            }

            // Secondary fallback to default-dsh.png if huahua-wave-256.png wasn't found in dev cwd
            if (string.IsNullOrEmpty(spritePath) && !string.IsNullOrEmpty(dir))
            {
                string dsh = Path.Combine(dir, "default-dsh.png");
                if (File.Exists(dsh))
                {
                    spritePath = dsh;
                    if (catalog != null)
                    {
                        for (int i = 0; i < catalog.Count; i++)
                        {
                            if (string.Equals(catalog[i].id, "dsh-default", StringComparison.OrdinalIgnoreCase))
                            {
                                matched = catalog[i];
                                break;
                            }
                        }
                    }
                }
            }

            if (string.IsNullOrEmpty(spritePath) || !File.Exists(spritePath))
            {
                return;
            }

            try
            {
                PetSpriteAnimation next = new PetSpriteAnimation(spritePath, matched);
                PetSpriteAnimation old = currentAnim;
                currentAnim = next;
                if (old != null) old.Dispose();
                if (matched != null && !string.IsNullOrEmpty(matched.name) && string.IsNullOrEmpty(displayName))
                {
                    characterName = matched.name;
                }
                frameIndex = 0;
                animRow = 0;
            }
            catch
            {
            }
        }

        private void OnAnimationTick(object sender, EventArgs e)
        {
            if (!Visible || IsDisposed || currentAnim == null) return;

            if (!string.IsNullOrEmpty(bubbleText) && bubbleExpireAtMs > 0 && clock.ElapsedMilliseconds >= bubbleExpireAtMs)
            {
                bubbleText = "";
                bubbleExpireAtMs = 0;
            }

            if (animRow != 0 && resetRowAtMs > 0 && clock.ElapsedMilliseconds >= resetRowAtMs)
            {
                animRow = 0;
                resetRowAtMs = 0;
                if (actionMode == "jump" || actionMode == "wave")
                {
                    actionMode = "idle";
                }
            }

            if (!dragging && string.Equals(actionMode, "walk", StringComparison.OrdinalIgnoreCase))
            {
                Rectangle work = Screen.FromPoint(Location).WorkingArea;
                int nextX = Left + (facingLeft ? -walkSpeedPx : walkSpeedPx);
                if (nextX <= work.Left + 8)
                {
                    nextX = work.Left + 8;
                    facingLeft = false;
                }
                else if (nextX + Width >= work.Right - 8)
                {
                    nextX = work.Right - Width - 8;
                    facingLeft = true;
                }
                Location = new Point(nextX, Top);
            }

            frameIndex++;
            RenderLayeredFrame();
        }

        private void OnSpriteMouseDown(object sender, MouseEventArgs e)
        {
            if (e.Button != MouseButtons.Left) return;
            dragging = true;
            movedDuringDrag = false;
            Capture = true;
            dragCursorStart = Cursor.Position;
            dragFormStart = Location;
        }

        private void OnSpriteMouseMove(object sender, MouseEventArgs e)
        {
            if (!dragging || !Capture) return;
            Point cur = Cursor.Position;
            int dx = cur.X - dragCursorStart.X;
            int dy = cur.Y - dragCursorStart.Y;
            if (Math.Abs(dx) + Math.Abs(dy) > 5)
            {
                movedDuringDrag = true;
            }
            Location = new Point(dragFormStart.X + dx, dragFormStart.Y + dy);
            RenderLayeredFrame();
        }

        private void OnSpriteMouseUp(object sender, MouseEventArgs e)
        {
            if (e.Button != MouseButtons.Left || !dragging) return;
            dragging = false;
            Capture = false;
            KeepOnScreen();
            if (!movedDuringDrag)
            {
                TriggerReaction("wave");
                EmitSync(true);
                EmitAgentCommand("toggle_popup");
            }
            else
            {
                RenderLayeredFrame();
            }
        }

        private void ResizePet(int delta)
        {
            petSizePx = Math.Max(120, Math.Min(360, petSizePx + delta));
            Size = new Size(petSizePx, petSizePx + 12);
            KeepOnScreen();
            if (IsHandleCreated && Visible)
            {
                RenderLayeredFrame();
            }
        }

        private void KeepOnScreen()
        {
            Rectangle work = Screen.FromPoint(Location).WorkingArea;
            int clampedX = Math.Max(work.Left, Math.Min(Left, work.Right - Width));
            int clampedY = Math.Max(work.Top, Math.Min(Top, work.Bottom - Height));
            Location = new Point(clampedX, clampedY);
        }

        private void BuildContextMenu()
        {
            petMenu.Items.Add("召唤花花 AI 智能体 (一句话干活 · Ctrl+Shift+A)", null, delegate
            {
                TriggerReaction("wave");
                EmitAgentCommand("open_popup");
            });
            petMenu.Items.Add("开启 / 结束全双工实时语音陪伴", null, delegate
            {
                TriggerReaction("focus");
                EmitAgentCommand("toggle_realtime");
            });
            petMenu.Items.Add(new ToolStripSeparator());

            petMenu.Items.Add("切换：金渐层小猫（花花）", null, delegate
            {
                ApplyPetState("huahua-kitten", "花花金渐层小猫", "wave", petSizePx, TopMost);
                EmitSync(true);
            });
            petMenu.Items.Add("切换：DSH 呼吸伙伴", null, delegate
            {
                ApplyPetState("dsh-default", "DSH 动画伙伴 · 待机呼吸休闲", "idle", petSizePx, TopMost);
                EmitSync(true);
            });
            petMenu.Items.Add("切换：元气柯基伴侣", null, delegate
            {
                ApplyPetState("corgi-companion--cxian0928-afk", "Corgi Companion", "walk", petSizePx, TopMost);
                EmitSync(true);
            });
            petMenu.Items.Add("切换：治愈桌面小水獭", null, delegate
            {
                ApplyPetState("desk-otter--zihualiu1997", "Desk Otter", "idle", petSizePx, TopMost);
                EmitSync(true);
            });
            petMenu.Items.Add(new ToolStripSeparator());

            walkItem = new ToolStripMenuItem("桌面巡逻走路");
            walkItem.Click += delegate
            {
                string next = string.Equals(actionMode, "walk", StringComparison.OrdinalIgnoreCase) ? "idle" : "walk";
                ApplyPetState(characterId, characterName, next, petSizePx, TopMost);
                EmitSync(true);
            };
            petMenu.Items.Add(walkItem);

            petMenu.Items.Add("随机互动动作", null, delegate
            {
                TriggerReaction("jump");
                EmitSync(true);
            });
            petMenu.Items.Add(new ToolStripSeparator());

            petMenu.Items.Add("放大 (+20px)", null, delegate { ResizePet(20); EmitSync(true); });
            petMenu.Items.Add("缩小 (-20px)", null, delegate { ResizePet(-20); EmitSync(true); });
            petMenu.Items.Add("恢复默认 205px", null, delegate { ResizePet(205 - petSizePx); EmitSync(true); });
            petMenu.Items.Add(new ToolStripSeparator());

            topMostItem = new ToolStripMenuItem("始终置顶 (TopMost)");
            topMostItem.Checked = true;
            topMostItem.Click += delegate
            {
                TopMost = !TopMost;
                topMostItem.Checked = TopMost;
                EmitSync(true);
            };
            petMenu.Items.Add(topMostItem);

            petMenu.Items.Add("隐藏桌宠", null, delegate
            {
                Hide();
                EmitSync(false);
            });
        }

        private void EmitSync(bool enabled)
        {
            if (syncCallback == null) return;
            try
            {
                syncCallback(enabled, characterId, actionMode, petSizePx, TopMost);
            }
            catch
            {
            }
        }

        private static GraphicsPath CreateRoundedRectPath(RectangleF bounds, float radius)
        {
            GraphicsPath path = new GraphicsPath();
            float d = radius * 2f;
            path.AddArc(bounds.X, bounds.Y, d, d, 180f, 90f);
            path.AddArc(bounds.Right - d, bounds.Y, d, d, 270f, 90f);
            path.AddArc(bounds.Right - d, bounds.Bottom - d, d, d, 0f, 90f);
            path.AddArc(bounds.X, bounds.Bottom - d, d, d, 90f, 90f);
            path.CloseFigure();
            return path;
        }

        /// <summary>
        /// Renders the current RGBA sprite frame (and optional live AI status pill) via Win32 UpdateLayeredWindow.
        /// </summary>
        public void RenderLayeredFrame()
        {
            if (!IsHandleCreated || IsDisposed || currentAnim == null || Width <= 0 || Height <= 0) return;

            bool hasBubble = !string.IsNullOrEmpty(bubbleText);
            int topReserve = hasBubble ? 36 : 0;

            using (Bitmap canvas = new Bitmap(Width, Height, PixelFormat.Format32bppArgb))
            {
                using (Graphics g = Graphics.FromImage(canvas))
                {
                    g.Clear(Color.Transparent);
                    g.SmoothingMode = SmoothingMode.HighQuality;
                    g.InterpolationMode = InterpolationMode.HighQualityBicubic;
                    g.PixelOffsetMode = PixelOffsetMode.HighQuality;
                    g.TextRenderingHint = TextRenderingHint.AntiAliasGridFit;

                    Rectangle src = currentAnim.GetSourceFrame(animRow, frameIndex);
                    float maxW = Math.Max(16f, Width - 8f);
                    float maxH = Math.Max(16f, Height - 14f - topReserve);
                    float scale = Math.Min(maxW / Math.Max(1, src.Width), maxH / Math.Max(1, src.Height));
                    float drawW = src.Width * scale;
                    float drawH = src.Height * scale;

                    float bobY = 0f;
                    if (currentAnim.IsSingleFrame)
                    {
                        double phase = frameIndex * 0.32;
                        if (actionMode == "jump")
                        {
                            bobY = (float)(-Math.Abs(Math.Sin(phase * 1.4)) * 14.0);
                        }
                        else if (actionMode == "walk")
                        {
                            bobY = (float)(-Math.Abs(Math.Sin(phase * 1.8)) * 6.0);
                        }
                        else
                        {
                            float breathe = (float)(1.0 + Math.Sin(phase * 0.65) * 0.025);
                            drawH = drawH * breathe;
                        }
                    }

                    float dx = (Width - drawW) / 2f;
                    float dy = Height - drawH - 4f + bobY;

                    GraphicsState savedState = g.Save();
                    if (facingLeft)
                    {
                        g.TranslateTransform(Width, 0f);
                        g.ScaleTransform(-1f, 1f);
                        dx = (Width - drawW) / 2f;
                    }
                    g.DrawImage(currentAnim.Atlas, new RectangleF(dx, dy, drawW, drawH), src, GraphicsUnit.Pixel);
                    g.Restore(savedState);

                    if (hasBubble)
                    {
                        RectangleF pillRect = new RectangleF(4f, 2f, Math.Max(60f, Width - 8f), 30f);
                        Color borderColor = Color.FromArgb(220, 244, 176, 74);
                        if (bubbleTone == "voice")
                        {
                            borderColor = Color.FromArgb(230, 62, 201, 138);
                        }
                        using (GraphicsPath pillPath = CreateRoundedRectPath(pillRect, 9f))
                        using (SolidBrush bgBrush = new SolidBrush(Color.FromArgb(232, 28, 26, 35)))
                        using (Pen borderPen = new Pen(borderColor, 1.3f))
                        using (Font font = new Font("Microsoft YaHei UI", 8.5f, FontStyle.Regular, GraphicsUnit.Point))
                        using (SolidBrush txtBrush = new SolidBrush(Color.FromArgb(248, 246, 241, 231)))
                        using (StringFormat sf = new StringFormat())
                        {
                            sf.Alignment = StringAlignment.Center;
                            sf.LineAlignment = StringAlignment.Center;
                            sf.Trimming = StringTrimming.EllipsisCharacter;
                            sf.FormatFlags = StringFormatFlags.NoWrap;
                            g.FillPath(bgBrush, pillPath);
                            g.DrawPath(borderPen, pillPath);
                            RectangleF txtRect = new RectangleF(pillRect.X + 6f, pillRect.Y + 1f, pillRect.Width - 12f, pillRect.Height - 2f);
                            g.DrawString(bubbleText, font, txtBrush, txtRect, sf);
                        }
                    }
                }

                IntPtr screenDc = GetDC(IntPtr.Zero);
                IntPtr memDc = CreateCompatibleDC(screenDc);
                IntPtr hBitmap = IntPtr.Zero;
                IntPtr oldBitmap = IntPtr.Zero;
                try
                {
                    hBitmap = canvas.GetHbitmap(Color.FromArgb(0));
                    oldBitmap = SelectObject(memDc, hBitmap);
                    POINT dst = new POINT(Left, Top);
                    POINT srcPt = new POINT(0, 0);
                    SIZE sz = new SIZE(Width, Height);
                    BLENDFUNCTION blend = new BLENDFUNCTION();
                    blend.BlendOp = AC_SRC_OVER;
                    blend.BlendFlags = 0;
                    blend.SourceConstantAlpha = 255;
                    blend.AlphaFormat = AC_SRC_ALPHA;
                    UpdateLayeredWindow(Handle, screenDc, ref dst, ref sz, memDc, ref srcPt, 0, ref blend, ULW_ALPHA);
                }
                finally
                {
                    if (oldBitmap != IntPtr.Zero) SelectObject(memDc, oldBitmap);
                    if (hBitmap != IntPtr.Zero) DeleteObject(hBitmap);
                    DeleteDC(memDc);
                    ReleaseDC(IntPtr.Zero, screenDc);
                }
            }
        }

        protected override void Dispose(bool disposing)
        {
            if (disposing)
            {
                animTimer.Stop();
                animTimer.Dispose();
                if (currentAnim != null)
                {
                    currentAnim.Dispose();
                    currentAnim = null;
                }
                petMenu.Dispose();
            }
            base.Dispose(disposing);
        }
    }
}
