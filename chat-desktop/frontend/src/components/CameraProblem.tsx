import { CameraOff } from 'lucide-react'
import type { CameraProblem as Problem } from '../hooks/useCamera'
import Button from '../ui/Button'

const texts: Record<Problem, { title: string; text: string }> = {
  denied: { title: 'Нет доступа к камере', text: 'Разреши доступ к камере в настройках телефона и нажми «Повторить».' },
  missing: { title: 'Камера не найдена', text: 'Сними фото в другом приложении и выбери его из галереи.' },
  busy: { title: 'Камера занята', text: 'Её использует другое приложение. Закрой его и нажми «Повторить».' },
  unsupported: { title: 'Камера здесь недоступна', text: 'Выбери фото из галереи.' },
  other: { title: 'Камера не запустилась', text: 'Попробуй ещё раз или выбери фото из галереи.' },
}

export default function CameraProblem({ problem, onGallery, onRetry }: { problem: Problem; onGallery: () => void; onRetry: () => void }) {
  const { title, text } = texts[problem]
  return (
    <div data-testid="camera-problem" className="absolute inset-0 flex flex-col items-center justify-center gap-3 px-8 text-center">
      <CameraOff size={40} className="text-light" aria-hidden />
      <h2 className="text-body font-semibold">{title}</h2>
      <p className="max-w-xs text-sub text-white">{text}</p>
      <div className="mt-2 flex w-full max-w-xs flex-col gap-2">
        <Button variant="primary" wide onClick={onRetry} className="ring-1 ring-white/40">
          Повторить
        </Button>
        <Button variant="tonal" wide onClick={onGallery}>
          Выбрать из галереи
        </Button>
      </div>
    </div>
  )
}
