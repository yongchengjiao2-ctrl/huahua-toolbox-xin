using System;
using System.Collections;
using System.Collections.Generic;
using System.Diagnostics;
using System.IO;
using System.Runtime.InteropServices;
using System.Windows.Forms;

namespace HuahuaToolboxV6
{
    internal sealed class NativeFileFilter
    {
        public string Name;
        public string Extensions;
    }

    internal sealed class NativeDialogResult
    {
        public bool Ok;
        public bool Cancelled;
        public string Path;
        public string[] Paths;
        public string Error;

        public static NativeDialogResult MakeCancelled()
        {
            return new NativeDialogResult
            {
                Ok = false,
                Cancelled = true,
                Path = "",
                Paths = new string[0],
                Error = ""
            };
        }

        public static NativeDialogResult MakeError(string message)
        {
            return new NativeDialogResult
            {
                Ok = false,
                Cancelled = false,
                Path = "",
                Paths = new string[0],
                Error = message != null ? message : "操作失败"
            };
        }

        public static NativeDialogResult MakeSuccess(string singlePath)
        {
            string clean = singlePath != null ? singlePath : "";
            return new NativeDialogResult
            {
                Ok = true,
                Cancelled = false,
                Path = clean,
                Paths = string.IsNullOrEmpty(clean) ? new string[0] : new string[] { clean },
                Error = ""
            };
        }

        public static NativeDialogResult MakeSuccess(string[] multiPaths)
        {
            string[] list = multiPaths != null ? multiPaths : new string[0];
            return new NativeDialogResult
            {
                Ok = true,
                Cancelled = false,
                Path = list.Length > 0 ? list[0] : "",
                Paths = list,
                Error = ""
            };
        }
    }

    /// <summary>
    /// Modern Windows Explorer file and folder picker dialogs based on COM IFileOpenDialog
    /// (CLSID DC1C5A9C-E88A-4DDE-A5A1-60F82A20AEF7), supporting single/multi folder selection,
    /// address-bar pasting (local &amp; UNC paths), Open/Save file dialogs, and Explorer reveal.
    /// Strictly C# 5.0 compatible with .NET Framework 4.8 csc.exe.
    /// </summary>
    internal static class NativeFileDialogs
    {
        private const uint FOS_NOCHANGEDIR = 0x00000008;
        private const uint FOS_PICKFOLDERS = 0x00000020;
        private const uint FOS_FORCEFILESYSTEM = 0x00000040;
        private const uint FOS_ALLOWMULTISELECT = 0x00000200;
        private const uint FOS_PATHMUSTEXIST = 0x00000800;
        private const uint SIGDN_FILESYSPATH = 0x80058000;
        private const uint ERROR_CANCELLED = 0x800704C7;

        private static readonly Guid IID_IShellItem = new Guid("43826d1e-e718-42ee-bc55-a1e261c37bfe");

        [DllImport("shell32.dll", CharSet = CharSet.Unicode, PreserveSig = true)]
        private static extern int SHCreateItemFromParsingName(
            [MarshalAs(UnmanagedType.LPWStr)] string pszPath,
            IntPtr pbc,
            ref Guid riid,
            [MarshalAs(UnmanagedType.Interface)] out IShellItem ppv);

        [ComImport]
        [Guid("DC1C5A9C-E88A-4DDE-A5A1-60F82A20AEF7")]
        private class FileOpenDialogComObject
        {
        }

        [ComImport]
        [Guid("d57c7288-d4ad-4768-be02-9d969532d960")]
        [InterfaceType(ComInterfaceType.InterfaceIsIUnknown)]
        private interface IFileOpenDialog
        {
            // IModalWindow
            [PreserveSig]
            uint Show([In] IntPtr hwndOwner);

            // IFileDialog
            void SetFileTypes([In] uint cFileTypes, [In] IntPtr rgFilterSpec);
            void SetFileTypeIndex([In] uint iFileType);
            void GetFileTypeIndex(out uint piFileType);
            void Advise([In] IntPtr pfde, out uint pdwCookie);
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
            void AddPlace([In, MarshalAs(UnmanagedType.Interface)] IShellItem psi, int fdap);
            void SetDefaultExtension([In, MarshalAs(UnmanagedType.LPWStr)] string pszDefaultExtension);
            void Close([MarshalAs(UnmanagedType.Error)] int hr);
            void SetClientGuid([In] ref Guid guid);
            void ClearClientData();
            void SetFilter([In] IntPtr pFilter);

            // IFileOpenDialog
            void GetResults([MarshalAs(UnmanagedType.Interface)] out IShellItemArray ppenum);
            void GetSelectedItems([MarshalAs(UnmanagedType.Interface)] out IShellItemArray ppsai);
        }

        [ComImport]
        [Guid("43826d1e-e718-42ee-bc55-a1e261c37bfe")]
        [InterfaceType(ComInterfaceType.InterfaceIsIUnknown)]
        private interface IShellItem
        {
            void BindToHandler(IntPtr pbc, [In] ref Guid bhid, [In] ref Guid riid, out IntPtr ppv);
            void GetParent([MarshalAs(UnmanagedType.Interface)] out IShellItem ppsi);
            void GetDisplayName([In] uint sigdnName, [MarshalAs(UnmanagedType.LPWStr)] out string ppszName);
            void GetAttributes([In] uint sfgaoMask, out uint psfgaoAttribs);
            void Compare([In, MarshalAs(UnmanagedType.Interface)] IShellItem psi, [In] uint hint, out int piOrder);
        }

        [ComImport]
        [Guid("b63ea76d-1f85-456f-a19c-48159efa858b")]
        [InterfaceType(ComInterfaceType.InterfaceIsIUnknown)]
        private interface IShellItemArray
        {
            void BindToHandler(IntPtr pbc, [In] ref Guid bhid, [In] ref Guid riid, out IntPtr ppvOut);
            void GetPropertyStore([In] int flags, [In] ref Guid riid, out IntPtr ppv);
            void GetPropertyDescriptionList([In] IntPtr keyType, [In] ref Guid riid, out IntPtr ppv);
            void GetAttributes([In] int attribFlags, [In] uint sfgaoMask, out uint psfgaoAttribs);
            void GetCount(out uint pdwNumItems);
            void GetItemAt([In] uint dwIndex, [MarshalAs(UnmanagedType.Interface)] out IShellItem ppsi);
            void EnumItems(out IntPtr ppenumShellItems);
        }

        public static NativeDialogResult PickFolder(IWin32Window owner, string title, string initialDir)
        {
            return PickFoldersInternal(owner, title, initialDir, false);
        }

        public static NativeDialogResult PickFolders(IWin32Window owner, string title, string initialDir)
        {
            return PickFoldersInternal(owner, title, initialDir, true);
        }

        private static NativeDialogResult PickFoldersInternal(
            IWin32Window owner,
            string title,
            string initialDir,
            bool multiSelect)
        {
            IFileOpenDialog dialog = null;
            IShellItem folderItem = null;
            IShellItem resultItem = null;
            IShellItemArray resultsArray = null;
            try
            {
                dialog = (IFileOpenDialog)new FileOpenDialogComObject();

                uint options;
                dialog.GetOptions(out options);
                options |= FOS_PICKFOLDERS | FOS_FORCEFILESYSTEM | FOS_PATHMUSTEXIST | FOS_NOCHANGEDIR;
                if (multiSelect)
                {
                    options |= FOS_ALLOWMULTISELECT;
                }
                else
                {
                    options &= ~FOS_ALLOWMULTISELECT;
                }
                dialog.SetOptions(options);

                string safeTitle = !string.IsNullOrWhiteSpace(title)
                    ? title.Trim()
                    : (multiSelect ? "选择文件夹（可按住 Ctrl / Shift 多选）" : "选择文件夹");
                dialog.SetTitle(safeTitle);
                dialog.SetOkButtonLabel("选择文件夹");

                string resolvedInitial = ResolveExistingDirectory(initialDir);
                if (!string.IsNullOrEmpty(resolvedInitial))
                {
                    Guid iid = IID_IShellItem;
                    int hrInit = SHCreateItemFromParsingName(resolvedInitial, IntPtr.Zero, ref iid, out folderItem);
                    if (hrInit == 0 && folderItem != null)
                    {
                        try { dialog.SetFolder(folderItem); } catch { }
                    }
                }

                IntPtr hwnd = owner != null ? owner.Handle : IntPtr.Zero;
                uint hr = dialog.Show(hwnd);
                if (hr == ERROR_CANCELLED)
                {
                    return NativeDialogResult.MakeCancelled();
                }
                if (hr != 0)
                {
                    return NativeDialogResult.MakeError("打开系统文件夹选择器失败 (0x" + hr.ToString("X8") + ")");
                }

                if (multiSelect)
                {
                    dialog.GetResults(out resultsArray);
                    var picked = new List<string>();
                    if (resultsArray != null)
                    {
                        uint count;
                        resultsArray.GetCount(out count);
                        for (uint i = 0; i < count; i++)
                        {
                            IShellItem item = null;
                            try
                            {
                                resultsArray.GetItemAt(i, out item);
                                if (item != null)
                                {
                                    string path;
                                    item.GetDisplayName(SIGDN_FILESYSPATH, out path);
                                    if (!string.IsNullOrWhiteSpace(path))
                                    {
                                        picked.Add(path.Trim());
                                    }
                                }
                            }
                            finally
                            {
                                SafeReleaseCom(item);
                            }
                        }
                    }
                    if (picked.Count == 0)
                    {
                        return NativeDialogResult.MakeCancelled();
                    }
                    return NativeDialogResult.MakeSuccess(picked.ToArray());
                }
                else
                {
                    dialog.GetResult(out resultItem);
                    if (resultItem == null)
                    {
                        return NativeDialogResult.MakeCancelled();
                    }
                    string selectedPath;
                    resultItem.GetDisplayName(SIGDN_FILESYSPATH, out selectedPath);
                    if (string.IsNullOrWhiteSpace(selectedPath))
                    {
                        return NativeDialogResult.MakeCancelled();
                    }
                    return NativeDialogResult.MakeSuccess(selectedPath.Trim());
                }
            }
            catch (COMException)
            {
                return FallbackPickFolderLegacy(owner, title, initialDir);
            }
            catch (Exception ex)
            {
                return NativeDialogResult.MakeError(ex.Message);
            }
            finally
            {
                SafeReleaseCom(resultsArray);
                SafeReleaseCom(resultItem);
                SafeReleaseCom(folderItem);
                SafeReleaseCom(dialog);
            }
        }

        private static NativeDialogResult FallbackPickFolderLegacy(IWin32Window owner, string title, string initialDir)
        {
            try
            {
                using (var dlg = new FolderBrowserDialog())
                {
                    dlg.Description = !string.IsNullOrWhiteSpace(title) ? title.Trim() : "选择文件夹";
                    dlg.ShowNewFolderButton = true;
                    string resolvedInitial = ResolveExistingDirectory(initialDir);
                    if (!string.IsNullOrEmpty(resolvedInitial))
                    {
                        dlg.SelectedPath = resolvedInitial;
                    }
                    if (dlg.ShowDialog(owner) != DialogResult.OK || string.IsNullOrWhiteSpace(dlg.SelectedPath))
                    {
                        return NativeDialogResult.MakeCancelled();
                    }
                    return NativeDialogResult.MakeSuccess(dlg.SelectedPath.Trim());
                }
            }
            catch (Exception ex)
            {
                return NativeDialogResult.MakeError(ex.Message);
            }
        }

        public static NativeDialogResult PickFile(
            IWin32Window owner,
            string title,
            string initialDir,
            List<NativeFileFilter> filters)
        {
            return PickFilesInternal(owner, title, initialDir, filters, false);
        }

        public static NativeDialogResult PickFiles(
            IWin32Window owner,
            string title,
            string initialDir,
            List<NativeFileFilter> filters)
        {
            return PickFilesInternal(owner, title, initialDir, filters, true);
        }

        private static NativeDialogResult PickFilesInternal(
            IWin32Window owner,
            string title,
            string initialDir,
            List<NativeFileFilter> filters,
            bool multiSelect)
        {
            try
            {
                using (var dlg = new OpenFileDialog())
                {
                    dlg.AutoUpgradeEnabled = true;
                    dlg.CheckFileExists = true;
                    dlg.CheckPathExists = true;
                    dlg.RestoreDirectory = true;
                    dlg.Multiselect = multiSelect;
                    dlg.Title = !string.IsNullOrWhiteSpace(title)
                        ? title.Trim()
                        : (multiSelect ? "选择文件（可多选）" : "选择文件");
                    dlg.Filter = BuildWinFormsFilter(filters);
                    dlg.FilterIndex = 1;

                    string resolvedInitial = ResolveExistingDirectory(initialDir);
                    if (!string.IsNullOrEmpty(resolvedInitial))
                    {
                        dlg.InitialDirectory = resolvedInitial;
                    }

                    if (dlg.ShowDialog(owner) != DialogResult.OK)
                    {
                        return NativeDialogResult.MakeCancelled();
                    }

                    if (multiSelect)
                    {
                        string[] names = dlg.FileNames;
                        if (names == null || names.Length == 0)
                        {
                            return NativeDialogResult.MakeCancelled();
                        }
                        return NativeDialogResult.MakeSuccess(names);
                    }

                    if (string.IsNullOrWhiteSpace(dlg.FileName))
                    {
                        return NativeDialogResult.MakeCancelled();
                    }
                    return NativeDialogResult.MakeSuccess(dlg.FileName);
                }
            }
            catch (Exception ex)
            {
                return NativeDialogResult.MakeError(ex.Message);
            }
        }

        public static NativeDialogResult SaveFile(
            IWin32Window owner,
            string title,
            string initialDir,
            string defaultFileName,
            List<NativeFileFilter> filters)
        {
            try
            {
                using (var dlg = new SaveFileDialog())
                {
                    dlg.AutoUpgradeEnabled = true;
                    dlg.RestoreDirectory = true;
                    dlg.OverwritePrompt = true;
                    dlg.AddExtension = true;
                    dlg.Title = !string.IsNullOrWhiteSpace(title) ? title.Trim() : "保存文件";
                    dlg.Filter = BuildWinFormsFilter(filters);
                    dlg.FilterIndex = 1;

                    if (!string.IsNullOrWhiteSpace(defaultFileName))
                    {
                        string safeName = defaultFileName.Trim();
                        dlg.FileName = safeName;
                        string ext = Path.GetExtension(safeName);
                        if (!string.IsNullOrEmpty(ext))
                        {
                            dlg.DefaultExt = ext.TrimStart('.');
                        }
                    }

                    string resolvedInitial = ResolveExistingDirectory(initialDir);
                    if (!string.IsNullOrEmpty(resolvedInitial))
                    {
                        dlg.InitialDirectory = resolvedInitial;
                    }

                    if (dlg.ShowDialog(owner) != DialogResult.OK || string.IsNullOrWhiteSpace(dlg.FileName))
                    {
                        return NativeDialogResult.MakeCancelled();
                    }
                    return NativeDialogResult.MakeSuccess(dlg.FileName);
                }
            }
            catch (Exception ex)
            {
                return NativeDialogResult.MakeError(ex.Message);
            }
        }

        public static NativeDialogResult OpenInExplorer(string rawPath, bool selectFile)
        {
            if (string.IsNullOrWhiteSpace(rawPath))
            {
                return NativeDialogResult.MakeError("请先指定要打开的本地路径");
            }

            try
            {
                string cleaned = rawPath.Trim().Trim('"');
                string full = Path.GetFullPath(cleaned);

                if (File.Exists(full))
                {
                    string args = selectFile ? ("/select,\"" + full + "\"") : ("\"" + Path.GetDirectoryName(full) + "\"");
                    StartExplorer(args);
                    return NativeDialogResult.MakeSuccess(full);
                }

                if (Directory.Exists(full))
                {
                    string args = selectFile ? ("/select,\"" + full + "\"") : ("\"" + full + "\"");
                    StartExplorer(args);
                    return NativeDialogResult.MakeSuccess(full);
                }

                string parent = Path.GetDirectoryName(full);
                if (!string.IsNullOrEmpty(parent) && Directory.Exists(parent))
                {
                    StartExplorer("\"" + parent + "\"");
                    return NativeDialogResult.MakeSuccess(parent);
                }

                return NativeDialogResult.MakeError("本地路径不存在：" + full);
            }
            catch (Exception ex)
            {
                return NativeDialogResult.MakeError("无法在资源管理器中打开路径：" + ex.Message);
            }
        }

        private static void StartExplorer(string arguments)
        {
            var psi = new ProcessStartInfo("explorer.exe", arguments)
            {
                UseShellExecute = false
            };
            using (Process proc = Process.Start(psi))
            {
                // Explorer hands off to shell window immediately
            }
        }

        public static List<NativeFileFilter> ParseFiltersFromJson(Dictionary<string, object> root, string key)
        {
            var result = new List<NativeFileFilter>();
            if (root == null || string.IsNullOrEmpty(key)) return result;

            object rawVal;
            if (!root.TryGetValue(key, out rawVal) || rawVal == null) return result;

            IEnumerable items = rawVal as IEnumerable;
            if (items == null || rawVal is string) return result;

            foreach (object item in items)
            {
                Dictionary<string, object> fObj = item as Dictionary<string, object>;
                if (fObj == null) continue;

                string name = JsonHelper.GetString(fObj, "name", "");
                string extJoined = "";

                object extRaw;
                if (fObj.TryGetValue("extensions", out extRaw) && extRaw != null)
                {
                    string extStr = extRaw as string;
                    if (extStr != null)
                    {
                        extJoined = extStr;
                    }
                    else
                    {
                        IEnumerable extList = extRaw as IEnumerable;
                        if (extList != null)
                        {
                            var parts = new List<string>();
                            foreach (object eItem in extList)
                            {
                                if (eItem == null) continue;
                                string s = Convert.ToString(eItem);
                                if (!string.IsNullOrWhiteSpace(s)) parts.Add(s.Trim());
                            }
                            extJoined = string.Join(";", parts.ToArray());
                        }
                    }
                }

                if (!string.IsNullOrWhiteSpace(extJoined))
                {
                    result.Add(new NativeFileFilter
                    {
                        Name = !string.IsNullOrWhiteSpace(name) ? name.Trim() : "文件",
                        Extensions = extJoined
                    });
                }
            }
            return result;
        }

        public static string BuildWinFormsFilter(List<NativeFileFilter> filters)
        {
            var segments = new List<string>();
            bool hasAllFiles = false;

            if (filters != null)
            {
                foreach (NativeFileFilter f in filters)
                {
                    if (f == null || string.IsNullOrWhiteSpace(f.Extensions)) continue;
                    string pattern = NormalizeFilterPattern(f.Extensions);
                    if (string.IsNullOrEmpty(pattern)) continue;
                    if (pattern == "*.*") hasAllFiles = true;
                    string label = !string.IsNullOrWhiteSpace(f.Name) ? f.Name.Trim().Replace("|", " ") : "支持的文件";
                    if (label.IndexOf("(*.", StringComparison.Ordinal) < 0 && label.IndexOf("(*", StringComparison.Ordinal) < 0)
                    {
                        label = label + " (" + pattern + ")";
                    }
                    segments.Add(label + "|" + pattern);
                }
            }

            if (!hasAllFiles)
            {
                segments.Add("所有文件 (*.*)|*.*");
            }
            return string.Join("|", segments.ToArray());
        }

        private static string NormalizeFilterPattern(string raw)
        {
            if (string.IsNullOrWhiteSpace(raw)) return "";
            string[] tokens = raw.Split(new char[] { ';', ',', ' ' }, StringSplitOptions.RemoveEmptyEntries);
            var clean = new List<string>();
            foreach (string t in tokens)
            {
                string item = t.Trim();
                if (string.IsNullOrEmpty(item)) continue;
                if (item == "*" || item == "*.*")
                {
                    if (!clean.Contains("*.*")) clean.Add("*.*");
                    continue;
                }
                if (item.StartsWith("*.", StringComparison.Ordinal))
                {
                    if (!clean.Contains(item)) clean.Add(item);
                }
                else if (item.StartsWith(".", StringComparison.Ordinal))
                {
                    string pat = "*" + item;
                    if (!clean.Contains(pat)) clean.Add(pat);
                }
                else
                {
                    string pat = "*." + item.TrimStart('*').TrimStart('.');
                    if (pat.Length > 2 && !clean.Contains(pat)) clean.Add(pat);
                }
            }
            return string.Join(";", clean.ToArray());
        }

        private static string ResolveExistingDirectory(string rawDir)
        {
            if (string.IsNullOrWhiteSpace(rawDir)) return "";
            try
            {
                string clean = rawDir.Trim().Trim('"');
                if (Directory.Exists(clean)) return Path.GetFullPath(clean);
                if (File.Exists(clean))
                {
                    string parent = Path.GetDirectoryName(clean);
                    if (!string.IsNullOrEmpty(parent) && Directory.Exists(parent))
                    {
                        return Path.GetFullPath(parent);
                    }
                }
                string up = Path.GetDirectoryName(clean);
                if (!string.IsNullOrEmpty(up) && Directory.Exists(up))
                {
                    return Path.GetFullPath(up);
                }
            }
            catch { }
            return "";
        }

        private static void SafeReleaseCom(object obj)
        {
            if (obj == null) return;
            try
            {
                if (Marshal.IsComObject(obj))
                {
                    Marshal.ReleaseComObject(obj);
                }
            }
            catch { }
        }
    }
}
