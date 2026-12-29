const cacheName = 'chat-shell'
const filesKept = 12
const patience = 8_000

const home = new URL('./', self.location.href)
const built = new URL('assets/', home).href

self.addEventListener('install', () => self.skipWaiting())
self.addEventListener('activate', (event) => event.waitUntil(self.clients.claim()))

async function trim(cache) {
  const held = (await cache.keys()).filter((request) => request.url.startsWith(built))
  await Promise.all(held.slice(0, Math.max(0, held.length - filesKept)).map((request) => cache.delete(request)))
}

async function latestPage(request) {
  const cache = await caches.open(cacheName)
  try {
    const response = await fetch(request, { signal: AbortSignal.timeout(patience) })
    if (response.ok) await cache.put(home.href, response.clone())
    if (response.status < 500) return response
    return (await cache.match(home.href)) ?? response
  } catch (error) {
    const held = await cache.match(home.href)
    if (held) return held
    throw error
  }
}

async function builtFile(request) {
  const cache = await caches.open(cacheName)
  const held = await cache.match(request, { ignoreVary: true })
  if (held) return held
  const response = await fetch(request)
  if (response.ok) {
    await cache.put(request, response.clone())
    await trim(cache)
  }
  return response
}

self.addEventListener('fetch', (event) => {
  const { request } = event
  if (request.method !== 'GET') return
  const url = new URL(request.url)
  if (request.mode === 'navigate' && url.origin === home.origin && url.pathname === home.pathname) event.respondWith(latestPage(request))
  else if (request.url.startsWith(built)) event.respondWith(builtFile(request))
})
