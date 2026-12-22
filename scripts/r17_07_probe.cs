using System;
using System.IO;
using System.Reflection;
using System.Diagnostics;
using System.Security.Cryptography;
using System.Text;
using System.Collections.Generic;

namespace HuahuaSetup {
    internal static class R17Probe {
        public static readonly HashSet<string> Suppressed = new HashSet<string>();
        public static bool Isolate(string name) { Suppressed.Add(name); return true; }

        static string Digest(string file) {
            using (var sha = SHA256.Create())
            using (var stream = File.OpenRead(file))
                return BitConverter.ToString(sha.ComputeHash(stream)).Replace("-", "").ToLowerInvariant();
        }
        static string Seed(string dir, string name, string content) {
            var path = Path.Combine(dir, name);
            Directory.CreateDirectory(Path.GetDirectoryName(path));
            File.WriteAllText(path, content);
            return Digest(path) + "  " + name.Replace('\\','/') + "\n";
        }
        static string AddOld(string source,string target,string name) {
            var path = Path.Combine(target,name);
            Directory.CreateDirectory(Path.GetDirectoryName(path));
            File.Copy(source,path);
            return Digest(path) + "  " + name.Replace('\\','/') + "\n";
        }

        static string Previous(string target) {
            var build = Environment.GetEnvironmentVariable("HH07_OLD");
            var shell = Path.Combine(build,@"apps\desktop-shell\bin\Release\net48");
            var cut = Path.Combine(build,@"apps\huahua-cut\bin\Release\net48");
            var manifest = new StringBuilder();
            foreach (string path in Directory.GetFiles(shell,"*",SearchOption.AllDirectories)) {
                if (path.EndsWith(".pdb") || path.EndsWith("HuahuaToolbox.exe.config")) continue;
                manifest.Append(AddOld(path,target,path.Substring(shell.Length+1)));
            }
            foreach (string name in new[]{"HuahuaCut.exe","HuahuaCut.exe.config"})
                manifest.Append(AddOld(Path.Combine(cut,name),target,name));
            foreach (string name in new[]{"core-engine.exe","cut-engine.exe"})
                manifest.Append(AddOld(Path.Combine(build,name),target,name));
            if (FileVersionInfo.GetVersionInfo(Path.Combine(target,"HuahuaToolbox.exe")).FileVersion!="6.9.16.0")
                throw new Exception("baseline version");
            Console.WriteLine("old=6.9.16.0 baseline=f788fb54 files={0} shell={1} engine={2}",manifest.ToString().Split('\n').Length-1,
                Digest(Path.Combine(target,"HuahuaToolbox.exe")), Digest(Path.Combine(target,"core-engine.exe")));
            return manifest.ToString();
        }
        static int Verify(string dir) {
            var seen = new HashSet<string>(StringComparer.OrdinalIgnoreCase);
            foreach (var line in File.ReadAllLines(Path.Combine(dir,"managed-files.sha256"))) {
                if (line.Trim().Length == 0) continue;
                var path = Path.GetFullPath(Path.Combine(dir,line.Substring(64).Trim()));
                if (!path.StartsWith(dir + "\\",StringComparison.OrdinalIgnoreCase) || !seen.Add(path) ||
                    !String.Equals(Digest(path),line.Substring(0,64),StringComparison.OrdinalIgnoreCase))
                    throw new InvalidDataException(path);
            }
            foreach (var name in new[]{"HuahuaToolbox.exe","HuahuaCut.exe","core-engine.exe","cut-engine.exe","Uninstall.exe","cut-ui/index.html"}) {
                if (!seen.Contains(Path.GetFullPath(Path.Combine(dir,name)))) throw new Exception("missing " + name);
            }
            if (FileVersionInfo.GetVersionInfo(Path.Combine(dir,"HuahuaToolbox.exe")).FileVersion != "6.9.17.0")
                throw new Exception("shell version");
            return seen.Count;
        }
        public static int Main(string[] args) {
            try {
                var file = Path.GetFullPath(args[0]);
                if (Digest(file) != args[1] || FileVersionInfo.GetVersionInfo(file).FileVersion != "6.9.17.0")
                    throw new Exception("installer fingerprint mismatch");
                var root = Path.Combine(Path.GetTempPath(),"HH07-"+Guid.NewGuid().ToString("N"));
                Directory.CreateDirectory(root);
                // Only read resources from the verified package. Never invoke its entry point.
                var assembly = Assembly.LoadFile(file);
                var dir = Path.Combine(root,"app");
                Console.WriteLine("payload {0} sha256={1}",new FileInfo(file).Length,args[1]);
                var user = Environment.GetEnvironmentVariable("HUAHUA_DATA_DIR");
                var data = Seed(user,"drafts/example.json","{\"synthetic\":true}");
                string prior = null;
                if (args[2]=="upgrade") {
                    prior = Previous(dir) +
                        Seed(dir,"ui/obsolete07.js","old") + Seed(dir,"ui/edited07.js","old");
                    Seed(dir,"ui/edited07.js","edited");
                    Seed(dir,"r17-unmanaged.txt","keep");
                    Seed(dir,"managed-files.sha256",prior);
                }
                for (int pass=0; pass<(prior==null?2:1); pass++) {
                    using (var payload=assembly.GetManifestResourceStream("HuahuaPayload.zip")) {
                        if (payload==null) throw new Exception("no embedded resource");
                        var info = SetupProgram.InstallFromPayloadStream(payload,dir,false,false,null);
                        var count = Verify(dir);
                        if (count!=info.TotalManagedFiles || info.WrittenFiles+info.SkippedUnchangedFiles!=count ||
                            (pass==1 && info.WrittenFiles!=0)) throw new Exception("manifest counts");
                        Console.WriteLine("{0} pass={1} files={2} written={3} skipped={4} removed={5} preserved={6} manifest={7}",
                            args[2],pass+1,count,info.WrittenFiles,info.SkippedUnchangedFiles,info.RemovedObsoleteFiles,
                            info.PreservedModifiedFiles,Digest(Path.Combine(dir,"managed-files.sha256")));
                    }
                }
                if (prior!=null && (File.ReadAllText(Path.Combine(dir,"previous-managed-files.sha256"))!=prior ||
                    File.Exists(Path.Combine(dir,"ui/obsolete07.js")) || File.ReadAllText(Path.Combine(dir,"ui/edited07.js"))!="edited" ||
                    File.ReadAllText(Path.Combine(dir,"r17-unmanaged.txt"))!="keep")) throw new Exception("obsolete or unmanaged files");
                if (!data.StartsWith(Digest(Path.Combine(user,"drafts/example.json"))) || Suppressed.Count!=4)
                    throw new Exception("data or isolation error");
                Console.WriteLine("preserved synthetic draft; isolated " + String.Join(",",Suppressed));
                return 0;
            } catch (Exception err) { Console.Error.WriteLine(err); return 1; }
        }
    }
}
