const cacheName = 'chat-shell'

async function keep(): Promise<void> {
  await navigator.serviceWorker.register('sw.js')
  await navigator.serviceWorker.ready
  await document.fonts.ready
  const home = new URL('./', document.baseURI).href
  const loaded = performance.getEntriesByType('resource').map((entry) => entry.name)
  const cache = await caches.open(cacheName)
  await cache.addAll([home, ...new Set(loaded.filter((name) => name.startsWith(`${home}assets/`)))])
}

export function keepShell(): void {
  if (window.go || !('serviceWorker' in navigator)) return
  window.addEventListener('load', () => void keep().catch(() => undefined))
}
