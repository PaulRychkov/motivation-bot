const patience = 3_000

function listed(page) {
  const found = page.match(/<script id="build" type="application\/json">([\s\S]*?)<\/script>/)
  return found ? JSON.parse(found[1]).files : null
}

async function takeLatest() {
  const response = await fetch(home.href, { cache: 'no-store', signal: AbortSignal.timeout(silence) })
  if (!response.ok) return false
  const page = await response.clone().text()
  const files = listed(page)
  if (!files || !(await whole(files))) return false
  const cache = await caches.open(shell)
  const before = await (await cache.match(home.href))?.text()
  await cache.put(home.href, response)
  if (before !== undefined && before !== page) await forget([...files, ...(listed(before) ?? [])])
  return true
}

const refresh = () => once('page', () => takeLatest().catch(() => false))

const waitingPage = () =>
  new Response(
    '<!doctype html><html lang="ru"><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">' +
      '<meta http-equiv="refresh" content="4"><title>Чат</title><body style="margin:0;height:100vh;display:flex;align-items:center;' +
      'justify-content:center;background:#f8fafc;color:#64748b;font:14px Inter,system-ui,sans-serif">Загружаю…</body></html>',
    { headers: { 'Content-Type': 'text/html; charset=utf-8' } },
  )

async function openPage(event) {
  const cache = await caches.open(shell)
  if (!(await cache.match(home.href))) {
    return fetch(event.request).then((response) => (response.status < 500 ? response : waitingPage()), waitingPage)
  }
  const newest = refresh()
  event.waitUntil(newest)
  await Promise.race([newest, pause(patience)])
  return cache.match(home.href)
}

async function builtFile(request) {
  const cache = await caches.open(shell)
  const held = await cache.match(request, { ignoreVary: true })
  if (held) return held
  const response = await fetch(request)
  if (response.ok) await cache.put(request, response.clone()).catch(() => undefined)
  return response
}

self.addEventListener('install', () => self.skipWaiting())
self.addEventListener('activate', (event) => event.waitUntil(self.clients.claim()))

self.addEventListener('message', (event) => {
  const [port] = event.ports
  const files = event.data?.files
  const work = event.data === 'ping' ? Promise.resolve('pong') : files ? whole(files) : refresh()
  event.waitUntil(
    work.then(
      (answer) => port?.postMessage(answer),
      () => port?.postMessage(false),
    ),
  )
})

self.addEventListener('fetch', (event) => {
  const { request } = event
  if (request.method !== 'GET') return
  const url = new URL(request.url)
  if (request.mode === 'navigate' && url.origin === home.origin && url.pathname === home.pathname) event.respondWith(openPage(event))
  else if (request.url.startsWith(built)) event.respondWith(builtFile(request))
})
