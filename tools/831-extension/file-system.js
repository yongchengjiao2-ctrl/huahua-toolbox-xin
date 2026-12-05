(function (scope) {
  const DB_NAME = "831-material-downloader";
  const STORE_NAME = "settings";
  const HANDLE_KEY = "output-directory";

  function openDb() {
    return new Promise((resolve, reject) => {
      const request = indexedDB.open(DB_NAME, 1);
      request.onupgradeneeded = () => {
        if (!request.result.objectStoreNames.contains(STORE_NAME)) {
          request.result.createObjectStore(STORE_NAME);
        }
      };
      request.onsuccess = () => resolve(request.result);
      request.onerror = () => reject(request.error);
    });
  }

  async function run(mode, action) {
    const db = await openDb();
    return new Promise((resolve, reject) => {
      const tx = db.transaction(STORE_NAME, mode);
      const store = tx.objectStore(STORE_NAME);
      const request = action(store);
      request.onsuccess = () => resolve(request.result);
      request.onerror = () => reject(request.error);
      tx.oncomplete = () => db.close();
    });
  }

  scope.FolderStore = {
    get: () => run("readonly", (store) => store.get(HANDLE_KEY)),
    set: (handle) => run("readwrite", (store) => store.put(handle, HANDLE_KEY)),
    clear: () => run("readwrite", (store) => store.delete(HANDLE_KEY))
  };
})(globalThis);
