using System;
using System.IO;

namespace HuahuaSetup
{
    internal static class R17Rollback
    {
        public static int Main(string[] args)
        {
            if (args.Length == 1 && args[0] == "--probe") return 17;
            string dir = Path.Combine(Path.GetTempPath(), Guid.NewGuid().ToString("N"));
            Directory.CreateDirectory(dir);
            string existing = Path.Combine(dir, "asset.js");
            string previousExe = Path.Combine(dir, "previous.exe");
            File.Copy(System.Reflection.Assembly.GetExecutingAssembly().Location, previousExe);
            string created = Path.Combine(dir, "new.css");
            string user = Path.Combine(dir, "untouched.txt");
            try
            {
                File.WriteAllText(existing, "old");
                File.WriteAllText(user, "preserve");
                try
                {
                    using (var tx = new SetupProgram.InstallTransaction(dir))
                    {
                        tx.Save(previousExe);
                        File.WriteAllText(previousExe, "broken");
                        tx.Save(existing);
                        File.WriteAllText(existing, "new");
                        tx.Save(created);
                        File.WriteAllText(created, "new");
                        throw new InvalidDataException("synthetic failure");
                    }
                }
                catch (InvalidDataException) { }
                using (var process = System.Diagnostics.Process.Start(new System.Diagnostics.ProcessStartInfo(previousExe, "--probe") { UseShellExecute=false, CreateNoWindow=true }))
                {
                    if (!process.WaitForExit(10000) || process.ExitCode != 17) return 3;
                }
                if (File.Exists(created) || File.ReadAllText(existing) != "old" || File.ReadAllText(user) != "preserve") return 1;
                using (var tx = new SetupProgram.InstallTransaction(dir))
                {
                    tx.Save(existing);
                    File.WriteAllText(existing, "new");
                    tx.Commit();
                }
                return File.ReadAllText(existing) == "new" && Directory.GetDirectories(dir).Length == 0 ? 0 : 2;
            }
            finally { Directory.Delete(dir, true); }
        }
    }
}
