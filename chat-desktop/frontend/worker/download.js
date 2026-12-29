const shell = 'chat-shell'
const unfinished = 'chat-parts'
const silence = 10_000
const idleTries = 3

const home = new URL('./', self.location.href)
const built = new URL('assets/', home).href
const running = new Map()

const pause = (ms) => new Promise((resolve) => setTimeout(resolve, ms))
const address = (file) => new URL(file, home).href

const once = (key, work) => {
  if (!running.has(key)) running.set(key, work().finally(() => running.delete(key)))
  return running.get(key)
}

async function receive(url, size) {
  const parts = await caches.open(unfinished)
  const left = await parts.match(url)
  const kept = left ? await left.blob() : new Blob()
  const held = kept.size < size ? kept : new Blob()
  const pieces = [held]
  const stop = new AbortController()
  let timer = 0
  const heard = () => {
    clearTimeout(timer)
    timer = setTimeout(() => stop.abort(), silence)
  }
  let type = 'application/octet-stream'
  try {
    heard()
    const rest = held.size ? { cache: 'no-store', headers: { Range: `bytes=${held.size}-` } } : {}
    const response = await fetch(url, { ...rest, signal: stop.signal })
    if (!response.ok) {
      if (response.status === 416) await parts.delete(url)
      return 'stuck'
    }
    if (response.status !== 206) pieces.length = 0
    type = response.headers.get('Content-Type') ?? type
    const reader = response.body.getReader()
    for (;;) {
      const { done, value } = await reader.read()
      if (done) break
      heard()
      pieces.push(value)
    }
  } catch {
    stop.abort()
  } finally {
    clearTimeout(timer)
  }
  const got = new Blob(pieces)
  if (got.size > size) {
    await parts.delete(url)
    return 'stuck'
  }
  if (got.size < size) {
    await parts.put(url, new Response(got))
    return got.size > held.size ? 'moved' : 'stuck'
  }
  const cache = await caches.open(shell)
  await cache.put(url, new Response(got, { headers: { 'Content-Type': type } }))
  await parts.delete(url)
  return 'done'
}

async function download(url, size) {
  const cache = await caches.open(shell)
  if (await cache.match(url, { ignoreVary: true })) return true
  for (let idle = 0; idle < idleTries; ) {
    const outcome = await receive(url, size)
    if (outcome === 'done') return true
    idle = outcome === 'moved' ? 0 : idle + 1
    await pause(idle * 1_000)
  }
  return false
}

async function whole(files) {
  const all = await Promise.all(files.map(([file, size]) => once(file, () => download(address(file), size))))
  return all.every(Boolean)
}

async function forget(files) {
  const wanted = new Set(files.map(([file]) => address(file)))
  for (const name of [shell, unfinished]) {
    const cache = await caches.open(name)
    const old = (await cache.keys()).filter((request) => request.url.startsWith(built) && !wanted.has(request.url))
    await Promise.all(old.map((request) => cache.delete(request)))
  }
}
