import { useEffect, useRef } from 'react'

interface Layer {
  current: () => void
}

const layers: Layer[] = []
let installed = false

function install(): void {
  if (installed) return
  installed = true
  window.addEventListener('app-back', (e) => {
    const top = layers[layers.length - 1]
    if (!top) return
    e.preventDefault()
    top.current()
  })
  window.addEventListener('keydown', (e) => {
    if (e.key === 'Escape') layers[layers.length - 1]?.current()
  })
}

export function useBack(active: boolean, close: () => void): void {
  const layer = useRef<Layer>({ current: close })
  layer.current.current = close
  useEffect(() => {
    if (!active) return
    install()
    const mine = layer.current
    layers.push(mine)
    return () => {
      const at = layers.indexOf(mine)
      if (at >= 0) layers.splice(at, 1)
    }
  }, [active])
}
