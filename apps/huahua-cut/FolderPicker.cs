using System;
using System.Collections.Generic;
using System.IO;
using System.Runtime.InteropServices;
using System.Windows.Forms;

namespace HuahuaCut;

/// <summary>
/// 资源管理器样式的文件夹选择框（IFileOpenDialog + FOS_PICKFOLDERS），可多选；
/// 系统不支持时退回老式 FolderBrowserDialog。
/// </summary>
internal static class FolderPicker
{
    private const uint FOS_NOCHANGEDIR = 0x8, FOS_PICKFOLDERS = 0x20, FOS_FORCEFILESYSTEM = 0x40, FOS_ALLOWMULTISELECT = 0x200, FOS_PATHMUSTEXIST = 0x800;
    private const uint SIGDN_FILESYSPATH = 0x80058000;
    private const uint ERROR_CANCELLED = 0x800704C7;

    [DllImport("shell32.dll", CharSet = CharSet.Unicode, PreserveSig = true)]
    private static extern int SHCreateItemFromParsingName([MarshalAs(UnmanagedType.LPWStr)] string path, IntPtr pbc, ref Guid riid, [MarshalAs(UnmanagedType.Interface)] out IShellItem item);

    [ComImport, Guid("DC1C5A9C-E88A-4DDE-A5A1-60F82A20AEF7")]
    private class FileOpenDialogCom { }

    [ComImport, Guid("d57c7288-d4ad-4768-be02-9d969532d960"), InterfaceType(ComInterfaceType.InterfaceIsIUnknown)]
    private interface IFileOpenDialog
    {
        [PreserveSig] uint Show([In] IntPtr owner);
        void SetFileTypes([In] uint n, [In] IntPtr spec);
        void SetFileTypeIndex([In] uint i);
        void GetFileTypeIndex(out uint i);
        void Advise([In] IntPtr pfde, out uint cookie);
        void Unadvise([In] uint cookie);
        void SetOptions([In] uint fos);
        void GetOptions(out uint fos);
        void SetDefaultFolder([In, MarshalAs(UnmanagedType.Interface)] IShellItem si);
        void SetFolder([In, MarshalAs(UnmanagedType.Interface)] IShellItem si);
        void GetFolder([MarshalAs(UnmanagedType.Interface)] out IShellItem si);
        void GetCurrentSelection([MarshalAs(UnmanagedType.Interface)] out IShellItem si);
        void SetFileName([In, MarshalAs(UnmanagedType.LPWStr)] string name);
        void GetFileName([MarshalAs(UnmanagedType.LPWStr)] out string name);
        void SetTitle([In, MarshalAs(UnmanagedType.LPWStr)] string title);
        void SetOkButtonLabel([In, MarshalAs(UnmanagedType.LPWStr)] string text);
        void SetFileNameLabel([In, MarshalAs(UnmanagedType.LPWStr)] string label);
        void GetResult([MarshalAs(UnmanagedType.Interface)] out IShellItem si);
        void AddPlace([In, MarshalAs(UnmanagedType.Interface)] IShellItem si, int fdap);
        void SetDefaultExtension([In, MarshalAs(UnmanagedType.LPWStr)] string ext);
        void Close([MarshalAs(UnmanagedType.Error)] int hr);
        void SetClientGuid([In] ref Guid guid);
        void ClearClientData();
        void SetFilter([In] IntPtr filter);
        void GetResults([MarshalAs(UnmanagedType.Interface)] out IShellItemArray items);
        void GetSelectedItems([MarshalAs(UnmanagedType.Interface)] out IShellItemArray items);
    }

    [ComImport, Guid("43826d1e-e718-42ee-bc55-a1e261c37bfe"), InterfaceType(ComInterfaceType.InterfaceIsIUnknown)]
    private interface IShellItem
    {
        void BindToHandler(IntPtr pbc, [In] ref Guid bhid, [In] ref Guid riid, out IntPtr ppv);
        void GetParent([MarshalAs(UnmanagedType.Interface)] out IShellItem si);
        void GetDisplayName([In] uint sigdn, [MarshalAs(UnmanagedType.LPWStr)] out string name);
        void GetAttributes([In] uint mask, out uint attribs);
        void Compare([In, MarshalAs(UnmanagedType.Interface)] IShellItem si, [In] uint hint, out int order);
    }

    [ComImport, Guid("b63ea76d-1f85-456f-a19c-48159efa858b"), InterfaceType(ComInterfaceType.InterfaceIsIUnknown)]
    private interface IShellItemArray
    {
        void BindToHandler(IntPtr pbc, [In] ref Guid bhid, [In] ref Guid riid, out IntPtr ppv);
        void GetPropertyStore([In] int flags, [In] ref Guid riid, out IntPtr ppv);
        void GetPropertyDescriptionList([In] IntPtr keyType, [In] ref Guid riid, out IntPtr ppv);
        void GetAttributes([In] int flags, [In] uint mask, out uint attribs);
        void GetCount(out uint n);
        void GetItemAt([In] uint i, [MarshalAs(UnmanagedType.Interface)] out IShellItem si);
        void EnumItems(out IntPtr e);
    }

    /// <summary>选文件夹；multi=true 时可按住 Ctrl / Shift 多选。取消返回空数组。</summary>
    public static string[] Pick(IWin32Window owner, string title, string initial, bool multi)
    {
        IFileOpenDialog dlg = null;
        try
        {
            dlg = (IFileOpenDialog)new FileOpenDialogCom();
            dlg.GetOptions(out uint fos);
            fos |= FOS_PICKFOLDERS | FOS_FORCEFILESYSTEM | FOS_PATHMUSTEXIST | FOS_NOCHANGEDIR;
            fos = multi ? fos | FOS_ALLOWMULTISELECT : fos & ~FOS_ALLOWMULTISELECT;
            dlg.SetOptions(fos);
            dlg.SetTitle(string.IsNullOrWhiteSpace(title) ? "选择文件夹" : title);
            dlg.SetOkButtonLabel("选择文件夹");
            if (!string.IsNullOrEmpty(initial) && Directory.Exists(initial))
            {
                var iid = new Guid("43826d1e-e718-42ee-bc55-a1e261c37bfe");
                if (SHCreateItemFromParsingName(initial, IntPtr.Zero, ref iid, out IShellItem start) == 0 && start != null)
                {
                    try { dlg.SetFolder(start); } catch { }
                    Marshal.ReleaseComObject(start);
                }
            }
            uint hr = dlg.Show(owner?.Handle ?? IntPtr.Zero);
            if (hr == ERROR_CANCELLED) return Array.Empty<string>();
            if (hr != 0) Marshal.ThrowExceptionForHR(unchecked((int)hr));
            if (!multi)
            {
                dlg.GetResult(out IShellItem single);
                try
                {
                    single.GetDisplayName(SIGDN_FILESYSPATH, out string selected);
                    return new[] { selected };
                }
                finally { Marshal.ReleaseComObject(single); }
            }
            var list = new List<string>();
            dlg.GetResults(out IShellItemArray arr);
            if (arr != null)
            {
                arr.GetCount(out uint n);
                for (uint i = 0; i < n; i++)
                {
                    arr.GetItemAt(i, out IShellItem it);
                    if (it == null) continue;
                    it.GetDisplayName(SIGDN_FILESYSPATH, out string path);
                    if (!string.IsNullOrWhiteSpace(path)) list.Add(path);
                    Marshal.ReleaseComObject(it);
                }
                Marshal.ReleaseComObject(arr);
            }
            return list.ToArray();
        }
        catch (COMException)
        {
            using var legacy = new FolderBrowserDialog { Description = title, ShowNewFolderButton = true, SelectedPath = Directory.Exists(initial) ? initial : "" };
            return legacy.ShowDialog(owner) == DialogResult.OK ? new[] { legacy.SelectedPath } : new string[0];
        }
        finally
        {
            if (dlg != null) Marshal.ReleaseComObject(dlg);
        }
    }
}
