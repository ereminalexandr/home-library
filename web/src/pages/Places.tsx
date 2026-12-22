import { useState, type FormEvent } from 'react'
import { Link } from 'react-router-dom'
import { api, type LocationKind, type Place } from '../api'
import { ErrorBox, Sheet } from '../components'
import { usePlaces } from '../places'
import { errMessage, kindLabel } from '../util'

const childKind: Record<LocationKind, LocationKind | null> = { room: 'cabinet', cabinet: 'shelf', shelf: null }
const kindIcon: Record<LocationKind, string> = { room: '🚪', cabinet: '🗄️', shelf: '▭' }

type Editing =
  | { mode: 'new'; kind: LocationKind; parent: Place | null }
  | { mode: 'edit'; place: Place }

export default function Places() {
  const { places, reload } = usePlaces()
  const [editing, setEditing] = useState<Editing | null>(null)
  const [error, setError] = useState<string | null>(null)

  const remove = async (p: Place) => {
    if (!confirm(`Удалить «${p.path}»?`)) return
    setError(null)
    try {
      await api.deletePlace(p.id)
      await reload()
    } catch (e) {
      setError(errMessage(e))
    }
  }

  return (
    <>
      <header className="topbar">
        <h1 className="brand">Места хранения</h1>
        <div className="btn-row">
          <button className="btn btn-ghost btn-sm" onClick={() => setEditing({ mode: 'new', kind: 'room', parent: null })}>+ Комната</button>
          <button className="btn btn-ghost btn-sm" onClick={() => setEditing({ mode: 'new', kind: 'cabinet', parent: null })}>+ Шкаф</button>
        </div>
      </header>
      <ErrorBox error={error} />
      {places.length === 0 && (
        <p className="muted pad">
          Мест пока нет. Создайте комнату или сразу шкаф, затем добавьте в шкаф полки.
        </p>
      )}
      <ul className="place-tree">
        {places.map((p) => {
          const next = childKind[p.kind]
          return (
            <li key={p.id} style={{ paddingLeft: `${0.75 + p.depth * 1.25}rem` }} className={'kind-' + p.kind}>
              <Link to={`/?loc=${p.id}`} className="place-name">
                <span className="place-ico" aria-hidden>{kindIcon[p.kind]}</span>
                {p.name}
                {p.note && <span className="muted small"> · {p.note}</span>}
              </Link>
              <div className="place-actions">
                {next && (
                  <button className="icon-btn" title={`Добавить: ${kindLabel[next].toLowerCase()}`}
                    onClick={() => setEditing({ mode: 'new', kind: next, parent: p })}>＋</button>
                )}
                <button className="icon-btn" title="Изменить" onClick={() => setEditing({ mode: 'edit', place: p })}>✎</button>
                <button className="icon-btn" title="Удалить" onClick={() => remove(p)}>🗑</button>
              </div>
            </li>
          )
        })}
      </ul>
      {editing && (
        <PlaceSheet editing={editing} onClose={() => setEditing(null)}
          onDone={async () => { setEditing(null); await reload() }} />
      )}
    </>
  )
}

function PlaceSheet({ editing, onClose, onDone }: { editing: Editing; onClose: () => void; onDone: () => void }) {
  const { places } = usePlaces()
  const initial = editing.mode === 'edit' ? editing.place : null
  const kind = initial?.kind ?? (editing.mode === 'new' ? editing.kind : 'shelf')
  const siblings = places.filter((p) =>
    p.parent_id === (initial ? initial.parent_id : editing.mode === 'new' ? editing.parent?.id ?? null : null) && p.kind === kind)

  // Подсказываем следующее имя: «Полка 4», если уже есть три.
  const nextNo = Math.max(0, ...siblings.map((p) => Number(p.name.match(/(\d+)\s*$/)?.[1] ?? 0))) + 1
  const suggested = kind === 'shelf' ? `Полка ${nextNo}` : kind === 'cabinet' ? `Шкаф ${nextNo}` : ''
  const [name, setName] = useState(initial?.name ?? suggested)
  const [note, setNote] = useState(initial?.note ?? '')
  const [sort, setSort] = useState(String(initial?.sort_order ?? nextNo))
  const [parentId, setParentId] = useState<string>(
    initial?.parent_id ?? (editing.mode === 'new' ? editing.parent?.id ?? '' : ''))
  const [error, setError] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)

  // Куда можно положить: только места «старшего» уровня и не сам объект.
  const rank: Record<LocationKind, number> = { room: 0, cabinet: 1, shelf: 2 }
  const parents = places.filter((p) => rank[p.kind] < rank[kind] && p.id !== initial?.id)

  const submit = async (e: FormEvent) => {
    e.preventDefault()
    setBusy(true)
    setError(null)
    const body = { kind, name, note, sort_order: Number(sort) || 0, parent_id: parentId || null }
    try {
      if (initial) await api.updatePlace(initial.id, body)
      else await api.createPlace(body)
      onDone()
    } catch (err) {
      setError(errMessage(err))
      setBusy(false)
    }
  }

  const title = (initial ? 'Изменить: ' : 'Новое место: ') + kindLabel[kind].toLowerCase()
  return (
    <Sheet title={title} onClose={onClose}>
      <form className="form" onSubmit={submit}>
        <label className="field">
          <span>Название</span>
          <input autoFocus value={name} onChange={(e) => setName(e.target.value)} />
        </label>
        {kind !== 'room' && (
          <label className="field">
            <span>Находится в</span>
            <select value={parentId} onChange={(e) => setParentId(e.target.value)}>
              <option value="">— верхний уровень —</option>
              {parents.map((p) => <option key={p.id} value={p.id}>{p.path}</option>)}
            </select>
          </label>
        )}
        <div className="row2">
          <label className="field">
            <span>Порядок</span>
            <input inputMode="numeric" value={sort} onChange={(e) => setSort(e.target.value)} />
          </label>
          <label className="field">
            <span>Заметка</span>
            <input value={note} onChange={(e) => setNote(e.target.value)} placeholder="верхняя, за стеклом…" />
          </label>
        </div>
        <ErrorBox error={error} />
        <button className="btn btn-primary btn-block" disabled={busy || !name.trim()}>Сохранить</button>
      </form>
    </Sheet>
  )
}
