import { useCallback, useEffect, useRef, useState } from 'react'
import type { Api } from '../api'
import { shrinkFile } from '../photo'

export interface Photo {
  key: number
  preview: string
  state: 'loading' | 'ready' | 'failed'
}

export const photoLimit = 8
const noticeFor = 4_000

export function usePhotos(api: Api) {
  const [photos, setPhotos] = useState<Photo[]>([])
  const [notice, setNotice] = useState('')
  const held = useRef<Photo[]>([])
  const blobs = useRef(new Map<number, Blob>())
  const saved = useRef(new Map<number, Promise<string>>())
  const aborts = useRef(new Map<number, AbortController>())
  const nextKey = useRef(1)
  const noticeTimer = useRef(0)

  const say = useCallback((message: string) => {
    setNotice(message)
    window.clearTimeout(noticeTimer.current)
    noticeTimer.current = window.setTimeout(() => setNotice(''), noticeFor)
  }, [])
  useEffect(() => () => window.clearTimeout(noticeTimer.current), [])

  const commit = useCallback((next: Photo[]) => {
    held.current = next
    setPhotos(next)
  }, [])
  const patch = useCallback((key: number, state: Photo['state']) => commit(held.current.map((p) => (p.key === key ? { ...p, state } : p))), [commit])

  const startUpload = useCallback(
    (key: number, blob: Blob) => {
      const abort = new AbortController()
      aborts.current.set(key, abort)
      const promise = api.upload(blob, abort.signal)
      saved.current.set(key, promise)
      promise.then(
        () => patch(key, 'ready'),
        () => !abort.signal.aborted && patch(key, 'failed'),
      )
    },
    [api, patch],
  )

  const add = useCallback(
    (blob: Blob): boolean => {
      if (held.current.length >= photoLimit) {
        say(`Максимум ${photoLimit} фото`)
        return false
      }
      const key = nextKey.current++
      blobs.current.set(key, blob)
      commit([...held.current, { key, preview: URL.createObjectURL(blob), state: 'loading' }])
      startUpload(key, blob)
      return true
    },
    [commit, say, startUpload],
  )

  const addFiles = useCallback(
    async (files: Iterable<File>) => {
      const images = Array.from(files).filter((f) => f.type.startsWith('image/'))
      let skipped = 0
      for (const file of images) {
        if (!add(await shrinkFile(file))) skipped += 1
      }
      if (skipped > 0) say(`Добавлено ${images.length - skipped} из ${images.length}: максимум ${photoLimit} фото`)
    },
    [add, say],
  )

  const forget = useCallback((gone: Photo[]) => {
    for (const { key, preview } of gone) {
      URL.revokeObjectURL(preview)
      blobs.current.delete(key)
      saved.current.delete(key)
      aborts.current.delete(key)
    }
  }, [])
  const take = useCallback(
    (taken: Photo[]) => {
      const keys = new Set(taken.map((p) => p.key))
      commit(held.current.filter((p) => !keys.has(p.key)))
    },
    [commit],
  )
  const putBack = useCallback((taken: Photo[]) => commit([...taken, ...held.current]), [commit])

  const remove = useCallback(
    (key: number) => {
      aborts.current.get(key)?.abort()
      const gone = held.current.filter((p) => p.key === key)
      take(gone)
      forget(gone)
    },
    [forget, take],
  )

  const retry = useCallback(
    (key: number) => {
      const blob = blobs.current.get(key)
      if (!blob) return
      patch(key, 'loading')
      startUpload(key, blob)
    },
    [patch, startUpload],
  )

  const uploaded = useCallback((taken: Photo[]) => Promise.all(taken.map((p) => saved.current.get(p.key) ?? Promise.reject(new Error('нет загрузки')))), [])

  return { photos, notice, say, add, addFiles, remove, retry, uploaded, take, putBack, forget }
}
