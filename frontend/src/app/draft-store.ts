export interface LocalDraft {
  key: string;
  subject: string;
  sceneId: string;
  text: string;
  updatedAt: number;
}

const DB_NAME = 'bear-lore-drafts';
const STORE_NAME = 'drafts';

function openDraftDb(): Promise<IDBDatabase> {
  return new Promise((resolve, reject) => {
    const req = indexedDB.open(DB_NAME, 1);
    req.onupgradeneeded = () => {
      if (!req.result.objectStoreNames.contains(STORE_NAME)) {
        req.result.createObjectStore(STORE_NAME, { keyPath: 'key' });
      }
    };
    req.onsuccess = () => resolve(req.result);
    req.onerror = () => reject(req.error);
  });
}

export async function saveLocalDraft(subject: string, sceneId: string, text: string): Promise<void> {
  if (!subject || !sceneId || typeof indexedDB === 'undefined') return;
  const db = await openDraftDb();
  const key = `${subject}:${sceneId}`;
  await new Promise<void>((resolve, reject) => {
    const tx = db.transaction(STORE_NAME, 'readwrite');
    tx.objectStore(STORE_NAME).put({ key, subject, sceneId, text, updatedAt: Date.now() } satisfies LocalDraft);
    tx.oncomplete = () => resolve();
    tx.onerror = () => reject(tx.error);
  });
  db.close();
}

export async function loadLocalDraft(subject: string, sceneId: string): Promise<LocalDraft | null> {
  if (!subject || !sceneId || typeof indexedDB === 'undefined') return null;
  const db = await openDraftDb();
  const key = `${subject}:${sceneId}`;
  const result = await new Promise<LocalDraft | null>((resolve, reject) => {
    const tx = db.transaction(STORE_NAME, 'readonly');
    const req = tx.objectStore(STORE_NAME).get(key);
    req.onsuccess = () => resolve((req.result as LocalDraft | undefined) ?? null);
    req.onerror = () => reject(req.error);
  });
  db.close();
  return result;
}

export async function clearLocalDraft(subject: string, sceneId: string): Promise<void> {
  if (!subject || !sceneId || typeof indexedDB === 'undefined') return;
  const db = await openDraftDb();
  const key = `${subject}:${sceneId}`;
  await new Promise<void>((resolve, reject) => {
    const tx = db.transaction(STORE_NAME, 'readwrite');
    tx.objectStore(STORE_NAME).delete(key);
    tx.oncomplete = () => resolve();
    tx.onerror = () => reject(tx.error);
  });
  db.close();
}
