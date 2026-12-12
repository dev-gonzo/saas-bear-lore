const { contextBridge, ipcRenderer } = require('electron');

contextBridge.exposeInMainWorld('bearLore', {
  ping: () => ipcRenderer.invoke('bearLore:ping'),
  window: {
    minimize: () => ipcRenderer.send('bearLore:window:minimize'),
    toggleMaximize: () => ipcRenderer.send('bearLore:window:toggle-maximize'),
    close: () => ipcRenderer.send('bearLore:window:close'),
    setTheme: (theme) => ipcRenderer.send('bearLore:window:set-theme', theme)
  },
  runtime: {
    getStatus: () => ipcRenderer.invoke('bearLore:runtime:get-status'),
    onStatusChanged: (callback) => {
      const handler = (_event, status) => callback(status);
      ipcRenderer.on('bearLore:runtime:status-changed', handler);
      return () => ipcRenderer.removeListener('bearLore:runtime:status-changed', handler);
    }
  },
  settings: {
    get: () => ipcRenderer.invoke('bearLore:settings:get'),
    update: (patch) => ipcRenderer.invoke('bearLore:settings:update', patch),
    openDataDir: () => ipcRenderer.invoke('bearLore:settings:open-data-dir')
  },
  ollama: {
    getStatus: () => ipcRenderer.invoke('bearLore:ollama:get-status'),
    setEnabled: (enabled) => ipcRenderer.invoke('bearLore:ollama:set-enabled', Boolean(enabled)),
    listModels: () => ipcRenderer.invoke('bearLore:ollama:list-models'),
    pullModel: (name) => ipcRenderer.invoke('bearLore:ollama:pull-model', String(name || '')),
    deleteModel: (name) => ipcRenderer.invoke('bearLore:ollama:delete-model', String(name || '')),
    onPullProgress: (callback) => {
      const handler = (_event, evt) => callback(evt);
      ipcRenderer.on('bearLore:ollama:pull-progress', handler);
      return () => ipcRenderer.removeListener('bearLore:ollama:pull-progress', handler);
    }
  }
});
