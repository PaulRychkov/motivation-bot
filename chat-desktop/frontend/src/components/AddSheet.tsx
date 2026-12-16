import { Camera, Dumbbell, Image as ImageIcon, Utensils } from 'lucide-react'
import Row from '../ui/Row'
import Sheet from '../ui/Sheet'

interface AddSheetProps {
  onClose: () => void
  onCamera: () => void
  onGallery: () => void
  onMeal: () => void
  onWorkout: () => void
}

export default function AddSheet({ onClose, onCamera, onGallery, onMeal, onWorkout }: AddSheetProps) {
  const pick = (action: () => void) => () => {
    onClose()
    action()
  }
  const icon = (Icon: typeof Camera) => <Icon size={24} aria-hidden className="text-accent" />
  return (
    <Sheet title="Добавить" onClose={onClose}>
      <ul>
        <Row leading={icon(Camera)} title="Снять фото" onClick={pick(onCamera)} />
        <Row leading={icon(ImageIcon)} title="Выбрать из галереи" onClick={pick(onGallery)} />
        <Row leading={icon(Utensils)} title="Частые блюда" onClick={pick(onMeal)} />
        <Row leading={icon(Dumbbell)} title="Записать тренировку" onClick={pick(onWorkout)} />
      </ul>
    </Sheet>
  )
}
