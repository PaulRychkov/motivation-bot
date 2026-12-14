import { Camera as CameraIcon, Dumbbell, LoaderCircle, Paperclip, SendHorizontal, Utensils, X } from 'lucide-react'
import { useEffect, useRef, useState, type ClipboardEvent, type DragEvent, type KeyboardEvent } from 'react'
import type { Api } from '../api'
import { shrinkFile } from '../photo'
import Camera from './Camera'

interface Photo {
  key: number
  preview: string
  saved: Promise<string>
  state: 'loading' | 'ready' | 'failed'
}

const photosAtOnce = 8
const tallest = 160

export default function Composer({
  api,
  onSend,
  onForm,
  onProblem,
}: {
  api: Api
  onSend: (text: string, attachments: string[]) => Promise<boolean>
  onForm: (kind: 'meal' | 'workout') => Promise<void>
  onProblem: (text: string) => void
}) {
  const [text, setText] = useState('')
  const [photos, setPhotos] = useState<Photo[]>([])
  const [camera, setCamera] = useState(false)
  const [busy, setBusy] = useState(false)
  const area = useRef<HTMLTextAreaElement>(null)
  const files = useRef<HTMLInputElement>(null)
  const system = useRef<HTMLInputElement>(null)
  const nextKey = useRef(1)

  useEffect(() => {
    if (!area.current) return
    area.current.style.height = 'auto'
    area.current.style.height = `${Math.min(area.current.scrollHeight, tallest)}px`
  }, [text])

  const add = (blob: Blob) => {
    const key = nextKey.current++
    const saved = api.upload(blob)
    const mark = (state: Photo['state']) => setPhotos((old) => old.map((p) => (p.key === key ? { ...p, state } : p)))
    setPhotos((old) => [...old, { key, preview: URL.createObjectURL(blob), saved, state: 'loading' as const }].slice(0, photosAtOnce))
    saved.then(
      () => mark('ready'),
      () => mark('failed'),
    )
  }
  const addFiles = (list: Iterable<File>) => {
    for (const file of list) if (file.type.startsWith('image/')) void shrinkFile(file).then(add)
  }
  const drop = (photo: Photo) => {
    URL.revokeObjectURL(photo.preview)
    setPhotos((old) => old.filter((p) => p.key !== photo.key))
  }

  const ready = (text.trim() !== '' || photos.length > 0) && !busy
  const send = async () => {
    if (!ready) return
    setBusy(true)
    const ids = await Promise.allSettled(photos.map((p) => p.saved))
    if (ids.some((r) => r.status === 'rejected')) {
      onProblem('Фото не загрузилось: убери его крестиком или сними ещё раз')
    } else if (await onSend(text.trim(), ids.map((r) => (r as PromiseFulfilledResult<string>).value))) {
      photos.forEach((p) => URL.revokeObjectURL(p.preview))
      setPhotos([])
      setText('')
    }
    setBusy(false)
    area.current?.focus()
  }
  const onKey = (e: KeyboardEvent) => {
    if (e.key !== 'Enter' || e.shiftKey || e.nativeEvent.isComposing || window.matchMedia('(pointer: coarse)').matches) return
    e.preventDefault()
    void send()
  }
  const onPaste = (e: ClipboardEvent) => {
    if (e.clipboardData.files.length === 0) return
    e.preventDefault()
    addFiles(e.clipboardData.files)
  }
  const onDrop = (e: DragEvent) => {
    e.preventDefault()
    addFiles(e.dataTransfer.files)
  }
  const openCamera = () => {
    if ('mediaDevices' in navigator) setCamera(true)
    else system.current?.click()
  }

  return (
    <div className="border-t border-slate-200 bg-surface px-3 pb-[max(0.75rem,env(safe-area-inset-bottom))] pt-2" onDrop={onDrop} onDragOver={(e) => e.preventDefault()}>
      <div className="mx-auto max-w-3xl space-y-2">
        <div className="flex gap-2 overflow-x-auto">
          <button type="button" className="btn-outline shrink-0 px-3 py-1.5 text-xs" onClick={() => void onForm('meal')}>
            <Utensils size={14} /> Частые блюда
          </button>
          <button type="button" className="btn-outline shrink-0 px-3 py-1.5 text-xs" onClick={() => void onForm('workout')}>
            <Dumbbell size={14} /> Записать тренировку
          </button>
        </div>
        {photos.length > 0 && (
          <div className="flex gap-2 overflow-x-auto py-1">
            {photos.map((photo) => (
              <div key={photo.key} data-testid="photo" className="relative shrink-0">
                <img src={photo.preview} alt="" className={`h-20 w-20 rounded-xl object-cover ${photo.state === 'failed' ? 'ring-2 ring-danger' : ''}`} />
                {photo.state === 'loading' && <LoaderCircle size={20} className="absolute left-7 top-7 animate-spin text-white drop-shadow" />}
                <button type="button" aria-label="Убрать фото" onClick={() => drop(photo)} className="absolute right-1 top-1 rounded-full bg-ink/70 p-1 text-white">
                  <X size={14} />
                </button>
              </div>
            ))}
          </div>
        )}
        <div className="flex items-end gap-1.5">
          <button type="button" aria-label="Сфотографировать" onClick={openCamera} className="btn-ghost h-11 w-11 shrink-0 p-0">
            <CameraIcon size={22} />
          </button>
          <button type="button" aria-label="Приложить фото" onClick={() => files.current?.click()} className="btn-ghost h-11 w-9 shrink-0 p-0">
            <Paperclip size={19} />
          </button>
          <textarea
            ref={area}
            rows={1}
            value={text}
            placeholder="Сообщение"
            aria-label="Сообщение"
            onChange={(e) => setText(e.target.value)}
            onKeyDown={onKey}
            onPaste={onPaste}
            className="input min-h-11 resize-none py-2.5"
          />
          <button type="button" aria-label="Отправить" disabled={!ready} onClick={() => void send()} className="btn-primary h-11 w-11 shrink-0 p-0">
            {busy ? <LoaderCircle size={18} className="animate-spin" /> : <SendHorizontal size={18} />}
          </button>
        </div>
      </div>
      <input ref={files} type="file" accept="image/*" multiple hidden onChange={(e) => e.target.files && addFiles(Array.from(e.target.files))} />
      <input ref={system} type="file" accept="image/*" capture="environment" hidden onChange={(e) => e.target.files && addFiles(Array.from(e.target.files))} />
      {camera && (
        <Camera
          onClose={() => setCamera(false)}
          onMissing={() => {
            setCamera(false)
            system.current?.click()
          }}
          onShot={(photo) => {
            setCamera(false)
            add(photo)
          }}
        />
      )}
    </div>
  )
}
