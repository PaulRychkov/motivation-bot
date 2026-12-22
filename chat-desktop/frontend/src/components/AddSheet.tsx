import { Camera, Dumbbell, Image as ImageIcon, Utensils } from 'lucide-react'
import type { ReactNode } from 'react'
import Row from '../ui/Row'
import Sheet from '../ui/Sheet'

interface AddSheetProps {
  onClose: () => void
  onCamera: () => void
  onGallery: () => void
  onMeal: () => void
  onWorkout: () => void
}

function Group({ title, children }: { title: string; children: ReactNode }) {
  return (
    <section>
      <h3 className="px-4 pb-1 pt-3 text-cap font-medium text-muted md:px-6">{title}</h3>
      <ul>{children}</ul>
    </section>
  )
}

export default function AddSheet({ onClose, onCamera, onGallery, onMeal, onWorkout }: AddSheetProps) {
  const pick = (action: () => void) => () => {
    onClose()
    action()
  }
  const icon = (Icon: typeof Camera) => (
    <span className="flex h-10 w-10 items-center justify-center rounded-full bg-tint text-accent">
      <Icon size={22} aria-hidden />
    </span>
  )
  return (
    <Sheet title="Добавить" onClose={onClose}>
      <Group title="Фото">
        <Row centered leading={icon(Camera)} title="Снять фото" onClick={pick(onCamera)} />
        <Row centered leading={icon(ImageIcon)} title="Выбрать из галереи" onClick={pick(onGallery)} />
      </Group>
      <Group title="Записать">
        <Row centered leading={icon(Utensils)} title="Частые блюда" onClick={pick(onMeal)} />
        <Row centered leading={icon(Dumbbell)} title="Записать тренировку" onClick={pick(onWorkout)} />
      </Group>
    </Sheet>
  )
}
