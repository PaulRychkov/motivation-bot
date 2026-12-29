(() => {
  const build = JSON.parse(document.getElementById('build').textContent)
  const note = document.getElementById('boot-note')
  const retryAfter = 4_000
  const handshake = 3_000
  const takeover = 10_000
  const worker = 'serviceWorker' in navigator && !window.go && location.hostname !== 'wails.localhost'

  const pause = (ms) => new Promise((resolve) => setTimeout(resolve, ms))
  const address = (file) => new URL(file, document.baseURI).href
  const complain = () => {
    note.textContent = 'Связь плохая, пробую ещё раз…'
  }

  const add = (tag, values) =>
    new Promise((resolve, reject) => {
      document.head.append(Object.assign(document.createElement(tag), values, { crossOrigin: '', onload: resolve, onerror: reject }))
    })

  const start = async ({ preload, style, script }) => {
    preload.forEach((file) => void add('link', { rel: 'modulepreload', href: address(file) }).catch(() => undefined))
    await add('link', { rel: 'stylesheet', href: address(style) })
    await add('script', { type: 'module', src: address(script) })
  }

  const show = () =>
    start(build).catch(() => {
      complain()
      setTimeout(() => location.reload(), retryAfter)
    })

  const cached = async () => {
    const cache = await caches.open('chat-shell')
    const found = await Promise.all(build.files.map(([file]) => cache.match(address(file), { ignoreVary: true })))
    return found.every(Boolean)
  }

  const earlier = async () => {
    const cache = await caches.open('chat-shell')
    const held = (await cache.keys()).map((request) => request.url)
    const current = new Set(build.files.map(([file]) => address(file)))
    const entries = (kind) => held.filter((url) => new RegExp(`/assets/index-[\\w-]+\\.${kind}$`).test(url))
    const other = (urls) => urls.filter((url) => !current.has(url)).pop()
    const script = other(entries('js'))
    const style = other(entries('css')) ?? entries('css').pop()
    return script && style ? { preload: [], style, script } : null
  }

  const ask = (message, patience) =>
    new Promise((resolve) => {
      const channel = new MessageChannel()
      if (patience) setTimeout(() => resolve(null), patience)
      channel.port1.onmessage = (event) => resolve(event.data)
      navigator.serviceWorker.controller.postMessage(message, [channel.port2])
    })

  const controlled = () =>
    new Promise((resolve) => {
      if (navigator.serviceWorker.controller) return resolve()
      navigator.serviceWorker.addEventListener('controllerchange', () => resolve(), { once: true })
      setTimeout(resolve, takeover)
    })

  const answering = async (registration) => {
    await controlled()
    if (!navigator.serviceWorker.controller) return false
    if ((await ask('ping', handshake)) === 'pong') return true
    await registration.update()
    await pause(handshake)
    return (await ask('ping', handshake)) === 'pong'
  }

  const gather = async (registered) => {
    const registration = await Promise.race([registered, pause(takeover)])
    if (!registration || !(await answering(registration))) return
    while (!(await ask({ files: build.files }))) {
      complain()
      await pause(retryAfter)
    }
  }

  const keepUp = () => {
    if (document.visibilityState === 'visible') navigator.serviceWorker.controller?.postMessage('refresh')
  }

  const open = async (registered) => {
    if (await cached()) return show()
    const before = await earlier()
    if (before && (await start(before).then(() => true, () => false))) return gather(registered).catch(() => undefined)
    await gather(registered).catch(() => undefined)
    return show()
  }

  if (!worker) return void show()
  const registered = navigator.serviceWorker.register('sw.js').catch(() => null)
  open(registered).catch(show).then(keepUp)
  addEventListener('online', keepUp)
  document.addEventListener('visibilitychange', keepUp)
})()
