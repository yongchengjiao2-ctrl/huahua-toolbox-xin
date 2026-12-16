// Appended only to the bundled player's download handler.
function cutDownloads(app) {
  const config = process.env.HUAHUA_CUT_LX_FOLDER_FILE;
  if (config && fs.existsSync(config)) {
    const dir = fs.readFileSync(config, 'utf8').trim();
    if (dir && path.isAbsolute(dir)) return dir;
  }
  return app.getPath('downloads');
}
