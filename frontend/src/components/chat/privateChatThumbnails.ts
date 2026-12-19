// Only short-lived ciphertext is persistent. The server releases the matching
// key after checking the current account, operator, message and object version.
const TTL = 7 * 86400000
type Row = { hash: string; expires: number; revision: string; iv: Uint8Array<ArrayBuffer>; data: ArrayBuffer }
let database: Promise<IDBDatabase> | undefined
async function store() {
  if (!database) database = new Promise<IDBDatabase>((resolve, reject) => {
    const req = indexedDB.open('clarin-private-chat-previews', 1)
    req.onupgradeneeded = () => req.result.createObjectStore('images', { keyPath: 'hash' }).createIndex('expires', 'expires')
    req.onerror = () => reject(req.error)
    req.onblocked = () => reject(new Error('Unavailable'))
    req.onsuccess = () => resolve(req.result)
  })
  return database
}
function done<T>(req: IDBRequest<T>) {
  return new Promise<T>((resolve, reject) => {
    req.onsuccess = () => resolve(req.result)
    req.onerror = () => reject(req.error)
  })
}
export async function imageHash(path: string) {
  const digest = await crypto.subtle.digest('SHA-256', new TextEncoder().encode(path))
  return btoa(String.fromCharCode(...new Uint8Array(digest)))
}
export async function lookupPreview(hash: string): Promise<Row | undefined> {
  const db = await store()
  const row = await done<Row | undefined>(db.transaction('images').objectStore('images').get(hash))
  if (row && row.expires > Date.now() && /^[a-f0-9]{64}$/.test(row.revision)) return row
}
function importKey(secret: string) {
  return crypto.subtle.importKey('raw', Uint8Array.from(atob(secret), c => c.charCodeAt(0)), 'AES-GCM', false, ['encrypt','decrypt'])
}
export async function openPreview(row: Row, secret: string) {
  const data = await crypto.subtle.decrypt({ name: 'AES-GCM', iv: row.iv }, await importKey(secret), row.data)
  return new Blob([data], { type: 'image/jpeg' })
}
export async function savePreview(hash: string, revision: string, secret: string, blob: Blob, current: () => boolean) {
  if (blob.size > 320 * 1024 || blob.type !== 'image/jpeg' || !current()) return
  const iv = crypto.getRandomValues(new Uint8Array(12))
  const data = await crypto.subtle.encrypt({ name: 'AES-GCM', iv }, await importKey(secret), await blob.arrayBuffer())
  const db = await store()
  if (!current()) return
  const images = db.transaction('images','readwrite').objectStore('images')
  images.put({ hash, revision, iv, data, expires: Date.now() + TTL })
  const count = images.count()
  count.onsuccess = () => {
    let excess = count.result - 160
    const old = images.index('expires').openKeyCursor()
    old.onsuccess = () => {
      const cursor = old.result
      if (cursor && (excess-- > 0 || Number(cursor.key) <= Date.now())) {
        images.delete(cursor.primaryKey)
        cursor.continue()
      }
    }
  }
}
