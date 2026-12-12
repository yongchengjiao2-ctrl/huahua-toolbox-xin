using System;
using System.IO;
using System.Linq;

namespace HuahuaToolboxV6
{
    internal static class FilmBundle
    {
        private const string Prefix = "FilmBundle/";

        internal static bool IsAvailable
        {
            get { return typeof(FilmBundle).Assembly.GetManifestResourceInfo(Prefix + "HuahuaFilm.exe") != null; }
        }

        // Installed clients remain usable in read-only installation directories.
        // Only extract the embedded client when the original layout is incomplete.
        internal static string EnsureClient(string installed)
        {
            var assembly = typeof(FilmBundle).Assembly;
            var names = assembly.GetManifestResourceNames()
                .Where(n => n.StartsWith(Prefix, StringComparison.Ordinal)).ToArray();
            if (names.Length == 0 && File.Exists(installed)) return installed;
            if (!names.Contains(Prefix + "HuahuaFilm.exe") || !names.Contains(Prefix + "tools/huahua-film/index.html"))
                throw new InvalidDataException("当前工具箱缺少内置花花影视，请更新完整客户端。");
            if (File.Exists(installed) && names.All(n => File.Exists(Path.Combine(Path.GetDirectoryName(installed), n.Substring(Prefix.Length)))))
                return installed;

            string root = Path.Combine(Environment.GetFolderPath(Environment.SpecialFolder.LocalApplicationData),
                "HuahuaToolboxV6", "FilmClient", assembly.ManifestModule.ModuleVersionId.ToString("N"));
            foreach (string name in names)
            {
                string target = Path.Combine(root, name.Substring(Prefix.Length));
                Directory.CreateDirectory(Path.GetDirectoryName(target));
                using (Stream source = assembly.GetManifestResourceStream(name))
                {
                    if (File.Exists(target) && SameContent(source, target)) continue;
                    source.Position = 0;
                    string staging = target + "." + Guid.NewGuid().ToString("N") + ".tmp";
                    try
                    {
                        using (var output = new FileStream(staging, FileMode.CreateNew, FileAccess.Write))
                            source.CopyTo(output);
                        if (File.Exists(target)) File.Replace(staging, target, null);
                        else File.Move(staging, target);
                    }
                    finally { if (File.Exists(staging)) File.Delete(staging); }
                }
            }
            return Path.Combine(root, "HuahuaFilm.exe");
        }

        private static bool SameContent(Stream source, string target)
        {
            using (var sha = System.Security.Cryptography.SHA256.Create())
            using (var existing = File.OpenRead(target))
                return source.Length == existing.Length && sha.ComputeHash(source).SequenceEqual(sha.ComputeHash(existing));
        }
    }
}
