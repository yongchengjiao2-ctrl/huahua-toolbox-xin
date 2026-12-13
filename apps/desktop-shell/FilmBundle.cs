using System;
using System.IO;
using System.Linq;

namespace HuahuaToolboxV6
{
    internal static class FilmBundle
    {
        // Use flat resource identifiers. Windows build tools may rewrite path separators.
        private static string RelativePath(string name)
        {
            if (name.StartsWith("FilmBundle_Root_", StringComparison.Ordinal)) return name.Substring("FilmBundle_Root_".Length);
            if (name.StartsWith("FilmBundle_Page_", StringComparison.Ordinal)) return "tools/huahua-film/" + name.Substring("FilmBundle_Page_".Length);
            if (name.StartsWith("FilmBundle_X64_", StringComparison.Ordinal)) return "x64/" + name.Substring("FilmBundle_X64_".Length);
            string normalized = name.Replace('\\', '/');
            return normalized.StartsWith("FilmBundle/", StringComparison.Ordinal) ? normalized.Substring("FilmBundle/".Length) : null;
        }

        internal static bool IsAvailable
        {
            get { return typeof(FilmBundle).Assembly.GetManifestResourceNames().Any(n => RelativePath(n) == "HuahuaFilm.exe"); }
        }

        internal static string EnsureClient(string installed)
        {
            var assembly = typeof(FilmBundle).Assembly;
            var names = assembly.GetManifestResourceNames().Where(n => RelativePath(n) != null).ToArray();
            // A valid standalone client must not be blocked by an incomplete embedded copy.
            bool hasClient = File.Exists(installed) && new FileInfo(installed).Length > 0;
            if (hasClient && names.All(n => File.Exists(Path.Combine(Path.GetDirectoryName(installed), RelativePath(n)))))
                return installed;
            if (!names.Any(n => RelativePath(n) == "HuahuaFilm.exe") || !names.Any(n => RelativePath(n) == "tools/huahua-film/index.html"))
            {
                if (hasClient) return installed;
                throw new InvalidDataException("未找到影视客户端。请将修复包解压至 " + AppDomain.CurrentDomain.BaseDirectory);
            }

            string root = Path.Combine(Environment.GetFolderPath(Environment.SpecialFolder.LocalApplicationData),
                "HuahuaToolboxV6", "FilmClient", assembly.ManifestModule.ModuleVersionId.ToString("N"));
            foreach (string name in names)
            {
                string target = Path.Combine(root, RelativePath(name));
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
