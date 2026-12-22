import { useEffect, useState, type ChangeEvent } from 'react'
import { photoUrl } from './api'
import { errMessage } from './util'

const MAX_SIDE = 1600

/**
 * Уменьшаем фото прямо в телефоне: снимок iPhone весит 3–5 МБ, после — около 0,5 МБ.
 * Заодно браузер сам разворачивает кадр как надо и превращает HEIC в обычный JPEG.
 */
export async function shrinkPhoto(file: File): Promise<Blob> {
  const url = URL.createObjectURL(file)
  try {
    const img = new Image()
    img.src = url
    try {
      await img.decode()
    } catch {
      throw new Error('Не удалось открыть фото. Выберите снимок в формате JPEG или PNG.')
    }
    const k = Math.min(1, MAX_SIDE / Math.max(img.naturalWidth, img.naturalHeight))
    const canvas = document.createElement('canvas')
    canvas.width = Math.max(1, Math.round(img.naturalWidth * k))
    canvas.height = Math.max(1, Math.round(img.naturalHeight * k))
    const ctx = canvas.getContext('2d')!
    ctx.fillStyle = '#fff' // у PNG бывает прозрачный фон, в JPEG он стал бы чёрным
    ctx.fillRect(0, 0, canvas.width, canvas.height)
    ctx.drawImage(img, 0, 0, canvas.width, canvas.height)
    const blob = await new Promise<Blob | null>((done) => canvas.toBlob(done, 'image/jpeg', 0.85))
    if (!blob) throw new Error('Не удалось обработать фото')
    return blob
  } finally {
    URL.revokeObjectURL(url)
  }
}

/** Одно фото в форме книги: снять, выбрать из галереи, убрать. На сервер уходит при сохранении книги. */
export function PhotoField({ label, photoId, blob, onPick, onClear }: {
  label: string
  /** Уже сохранённое фото. */
  photoId: string | null
  /** Новое, ещё не загруженное — показываем вместо сохранённого. */
  blob?: Blob
  onPick: (b: Blob) => void
  onClear: () => void
}) {
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const [preview, setPreview] = useState<string | null>(null)

  useEffect(() => {
    if (!blob) {
      setPreview(null)
      return
    }
    const url = URL.createObjectURL(blob)
    setPreview(url)
    return () => URL.revokeObjectURL(url)
  }, [blob])

  const pick = async (e: ChangeEvent<HTMLInputElement>) => {
    const file = e.target.files?.[0]
    e.target.value = '' // чтобы то же фото можно было выбрать ещё раз
    if (!file) return
    setBusy(true)
    setError(null)
    try {
      onPick(await shrinkPhoto(file))
    } catch (err) {
      setError(errMessage(err))
    } finally {
      setBusy(false)
    }
  }

  const src = preview ?? (photoId && !blob ? photoUrl(photoId, true) : null)
  return (
    <div className="photo-field" role="group" aria-label={label}>
      <div className="photo-frame">
        {src ? <img src={src} alt={label} /> : <span className="muted small">{busy ? 'Обрабатываю…' : 'нет фото'}</span>}
      </div>
      <div className="photo-actions">
        <b>{label}</b>
        <label className="btn btn-ghost btn-sm">
          📷 Снять
          {/* capture сразу открывает камеру; работает и без HTTPS. */}
          <input type="file" accept="image/*" capture="environment" className="visually-hidden" onChange={pick} disabled={busy} />
        </label>
        <label className="btn btn-ghost btn-sm">
          Из галереи
          <input type="file" accept="image/*" className="visually-hidden" onChange={pick} disabled={busy} />
        </label>
        {src && <button type="button" className="btn btn-ghost btn-sm warn-text" onClick={onClear}>Убрать</button>}
        {error && <span className="small warn-text" role="alert">{error}</span>}
      </div>
    </div>
  )
}

/** Фото на весь экран; закрывается касанием или Esc. */
export function PhotoViewer({ id, alt, onClose }: { id: string; alt: string; onClose: () => void }) {
  useEffect(() => {
    const onEsc = (e: KeyboardEvent) => e.key === 'Escape' && onClose()
    window.addEventListener('keydown', onEsc)
    return () => window.removeEventListener('keydown', onEsc)
  }, [onClose])
  return (
    <div className="photo-viewer" role="dialog" aria-label={alt} onClick={onClose}>
      <img src={photoUrl(id)} alt={alt} />
      <button className="icon-btn" aria-label="Закрыть" autoFocus>✕</button>
    </div>
  )
}
