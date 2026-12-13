using System;
using System.IO;
using System.Runtime.InteropServices;
using System.Windows.Forms;

namespace TikTokDramaDownloader
{
    internal static class NativeWin32
    {
        private const int DWMWA_USE_IMMERSIVE_DARK_MODE = 20;
        private const int DWMWA_USE_IMMERSIVE_DARK_MODE_OLD = 19;
        private const int DWMWA_WINDOW_CORNER_PREFERENCE = 33;
        private const int DWMWCP_ROUND = 2;

        [DllImport("user32.dll")]
        private static extern bool SetProcessDPIAware();

        [DllImport("user32.dll")]
        private static extern bool SetProcessDpiAwarenessContext(IntPtr value);

        [DllImport("shcore.dll")]
        private static extern int SetProcessDpiAwareness(int awareness);

        [DllImport("dwmapi.dll")]
        private static extern int DwmSetWindowAttribute(IntPtr hwnd, int attr, ref int attrValue, int attrSize);

        public static void EnablePerMonitorDpi()
        {
            try
            {
                if (SetProcessDpiAwarenessContext(new IntPtr(-4))) return;
            }
            catch { }
            try
            {
                if (SetProcessDpiAwareness(2) == 0) return;
            }
            catch { }
            try
            {
                SetProcessDPIAware();
            }
            catch { }
        }

        public static void ApplyModernWindowChrome(IntPtr hwnd)
        {
            if (hwnd == IntPtr.Zero) return;
            try
            {
                int dark = 1;
                if (DwmSetWindowAttribute(hwnd, DWMWA_USE_IMMERSIVE_DARK_MODE, ref dark, sizeof(int)) != 0)
                {
                    DwmSetWindowAttribute(hwnd, DWMWA_USE_IMMERSIVE_DARK_MODE_OLD, ref dark, sizeof(int));
                }
            }
            catch { }

            try
            {
                int corner = DWMWCP_ROUND;
                DwmSetWindowAttribute(hwnd, DWMWA_WINDOW_CORNER_PREFERENCE, ref corner, sizeof(int));
            }
            catch { }
        }
    }

    /// <summary>
    /// Modern Vista/Win10/Win11 IFileOpenDialog folder picker (FOS_PICKFOLDERS),
    /// with graceful fallback to FolderBrowserDialog.
    /// </summary>
    internal static class ModernFolderPicker
    {
        public static string PickFolder(IWin32Window owner, string title, string initialDirectory)
        {
            try
            {
                var dialog = (IFileOpenDialog)new FileOpenDialogRCW();
                try
                {
                    dialog.GetOptions(out uint options);
                    options |= 0x00000020u /* FOS_PICKFOLDERS */ | 0x00000040u /* FOS_FORCEFILESYSTEM */ | 0x00000008u /* FOS_NOCHANGEDIR */;
                    dialog.SetOptions(options);
                    if (!string.IsNullOrWhiteSpace(title))
                        dialog.SetTitle(title);

                    if (!string.IsNullOrWhiteSpace(initialDirectory) && Directory.Exists(initialDirectory))
                    {
                        Guid iidShellItem = typeof(IShellItem).GUID;
                        if (SHCreateItemFromParsingName(initialDirectory, IntPtr.Zero, ref iidShellItem, out IShellItem folderItem) == 0 && folderItem != null)
                        {
                            dialog.SetFolder(folderItem);
                            Marshal.ReleaseComObject(folderItem);
                        }
                    }

                    int hr = dialog.Show(owner != null ? owner.Handle : IntPtr.Zero);
                    if (hr == 0)
                    {
                        dialog.GetResult(out IShellItem resultItem);
                        if (resultItem != null)
                        {
                            try
                            {
                                resultItem.GetDisplayName(0x80058000u /* SIGDN_FILESYSPATH */, out string path);
                                return path;
                            }
                            finally
                            {
                                Marshal.ReleaseComObject(resultItem);
                            }
                        }
                    }
                    else
                    {
                        // Cancelled by user (ERROR_CANCELLED = 0x800704C7)
                        return null;
                    }
                }
                finally
                {
                    Marshal.ReleaseComObject(dialog);
                }
            }
            catch
            {
                using (var fbd = new FolderBrowserDialog())
                {
                    fbd.Description = title ?? "选择短剧视频下载保存目录";
                    fbd.ShowNewFolderButton = true;
                    if (!string.IsNullOrWhiteSpace(initialDirectory) && Directory.Exists(initialDirectory))
                        fbd.SelectedPath = initialDirectory;
                    return fbd.ShowDialog(owner) == DialogResult.OK ? fbd.SelectedPath : null;
                }
            }
            return null;
        }

        [DllImport("shell32.dll", CharSet = CharSet.Unicode)]
        private static extern int SHCreateItemFromParsingName(
            [MarshalAs(UnmanagedType.LPWStr)] string pszPath,
            IntPtr pbc,
            ref Guid riid,
            [MarshalAs(UnmanagedType.Interface)] out IShellItem ppv);

        [ComImport]
        [Guid("DC1C5A9C-E88A-4dde-A5A1-60F82A20AEF7")]
        private class FileOpenDialogRCW { }

        [ComImport]
        [Guid("42f85136-db7e-439c-85f1-e4075d135fc8")]
        [InterfaceType(ComInterfaceType.InterfaceIsIUnknown)]
        private interface IFileOpenDialog
        {
            [PreserveSig] int Show([In] IntPtr parent);
            void SetFileTypes([In] uint cFileTypes, [In] IntPtr rgFilterSpec);
            void SetFileTypeIndex([In] uint iFileType);
            void GetFileTypeIndex(out uint piFileType);
            void Advise([In, MarshalAs(UnmanagedType.Interface)] object pfde, out uint pdwCookie);
            void Unadvise([In] uint dwCookie);
            void SetOptions([In] uint fos);
            void GetOptions(out uint pfos);
            void SetDefaultFolder([In, MarshalAs(UnmanagedType.Interface)] IShellItem psi);
            void SetFolder([In, MarshalAs(UnmanagedType.Interface)] IShellItem psi);
            void GetFolder([MarshalAs(UnmanagedType.Interface)] out IShellItem ppsi);
            void GetCurrentSelection([MarshalAs(UnmanagedType.Interface)] out IShellItem ppsi);
            void SetFileName([In, MarshalAs(UnmanagedType.LPWStr)] string pszName);
            void GetFileName([MarshalAs(UnmanagedType.LPWStr)] out string pszName);
            void SetTitle([In, MarshalAs(UnmanagedType.LPWStr)] string pszTitle);
            void SetOkButtonLabel([In, MarshalAs(UnmanagedType.LPWStr)] string pszText);
            void SetFileNameLabel([In, MarshalAs(UnmanagedType.LPWStr)] string pszLabel);
            void GetResult([MarshalAs(UnmanagedType.Interface)] out IShellItem ppsi);
        }

        [ComImport]
        [Guid("43826D1E-E718-42EE-BC55-A1E261C37BFE")]
        [InterfaceType(ComInterfaceType.InterfaceIsIUnknown)]
        private interface IShellItem
        {
            void BindToHandler([In] IntPtr pbc, [In] ref Guid bhid, [In] ref Guid riid, out IntPtr ppv);
            void GetParent([MarshalAs(UnmanagedType.Interface)] out IShellItem ppsi);
            void GetDisplayName([In] uint sigdnName, [MarshalAs(UnmanagedType.LPWStr)] out string ppszName);
            void GetAttributes([In] uint sfgaoMask, out uint psfgaoAttribs);
            void Compare([In, MarshalAs(UnmanagedType.Interface)] IShellItem psi, [In] uint hint, out int piOrder);
        }
    }
}
