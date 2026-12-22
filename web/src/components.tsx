import { useEffect, useState, type KeyboardEvent, type ReactNode } from 'react'
import { photoUrl } from './api'
import { coverHue } from './util'

/** Обложка: своё фото, иначе картинка по ссылке, иначе цветная заглушка с названием. */
export function Cover({ photoId, url: link, title, size = 'sm' }: {
  photoId?: string | null; url: string; title: string; size?: 'sm' | 'lg'
}) {
  const url = photoId ? photoUrl(photoId, true) : link
  const [broken, setBroken] = useState(false)
  useEffect(() => setBroken(false), [url])
  const cls = `cover cover-${size}`
  if (url && !broken) {
    return <img className={cls} src={url} alt="" loading="lazy" referrerPolicy="no-referrer" onError={() => setBroken(true)} />
  }
  const hue = coverHue(title)
  return (
    <div className={cls + ' cover-blank'} style={{ background: `hsl(${hue} 32% 38%)` }} aria-hidden>
      <span>{title}</span>
    </div>
  )
}

/** Поле для списка значений (авторы, теги): Enter или запятая добавляют значение. */
export function ChipsInput({ value, onChange, placeholder, id, splitComma = true }: {
  value: string[]
  onChange: (v: string[]) => void
  placeholder?: string
  id?: string
  /** У авторов запятая бывает внутри имени («Толстой, Лев»), поэтому для них её отключаем. */
  splitComma?: boolean
}) {
  const [draft, setDraft] = useState('')
  const commit = () => {
    const parts = (splitComma ? draft.split(',') : [draft]).map((s) => s.trim()).filter(Boolean)
    const next = [...value]
    for (const p of parts) if (!next.some((v) => v.toLowerCase() === p.toLowerCase())) next.push(p)
    if (parts.length) onChange(next)
    setDraft('')
  }
  const onKey = (e: KeyboardEvent<HTMLInputElement>) => {
    if (e.key === 'Enter' || (splitComma && e.key === ',')) {
      e.preventDefault()
      commit()
    } else if (e.key === 'Backspace' && !draft && value.length) {
      onChange(value.slice(0, -1))
    }
  }
  return (
    <div className="chips">
      {value.map((v, i) => (
        <span className="chip" key={v + i}>
          {v}
          <button type="button" aria-label={`Убрать ${v}`} onClick={() => onChange(value.filter((_, j) => j !== i))}>×</button>
        </span>
      ))}
      <input
        id={id}
        value={draft}
        placeholder={value.length ? '' : placeholder}
        onChange={(e) => setDraft(e.target.value)}
        onKeyDown={onKey}
        onBlur={commit}
        enterKeyHint="done"
      />
    </div>
  )
}

/** Нижняя «шторка» поверх экрана. */
export function Sheet({ title, onClose, children }: { title: string; onClose: () => void; children: ReactNode }) {
  useEffect(() => {
    const onEsc = (e: globalThis.KeyboardEvent) => e.key === 'Escape' && onClose()
    window.addEventListener('keydown', onEsc)
    return () => window.removeEventListener('keydown', onEsc)
  }, [onClose])
  return (
    <div className="sheet-backdrop" onClick={onClose}>
      <div className="sheet" role="dialog" aria-label={title} onClick={(e) => e.stopPropagation()}>
        <div className="sheet-head">
          <h2>{title}</h2>
          <button className="icon-btn" onClick={onClose} aria-label="Закрыть">✕</button>
        </div>
        {children}
      </div>
    </div>
  )
}

export function ErrorBox({ error }: { error: string | null }) {
  if (!error) return null
  return <div className="error" role="alert">{error}</div>
}

export function Spinner() {
  return <div className="spinner" aria-label="Загрузка" />
}
