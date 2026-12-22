import { createContext, useCallback, useContext, useEffect, useState, type ReactNode } from 'react'
import { api, type Place } from './api'

// Места хранения нужны почти на каждом экране (фильтр, форма, карточка),
// поэтому загружаем их один раз и раздаём через контекст.
interface PlacesCtx {
  places: Place[]
  byId: Map<string, Place>
  reload: () => Promise<void>
}

const Ctx = createContext<PlacesCtx>({ places: [], byId: new Map(), reload: async () => {} })

export function PlacesProvider({ children }: { children: ReactNode }) {
  const [places, setPlaces] = useState<Place[]>([])
  const reload = useCallback(async () => {
    try {
      setPlaces(await api.places())
    } catch {
      /* ошибка покажется на экране, где места действительно нужны */
    }
  }, [])
  useEffect(() => { reload() }, [reload])
  const byId = new Map(places.map((p) => [p.id, p]))
  return <Ctx.Provider value={{ places, byId, reload }}>{children}</Ctx.Provider>
}

export const usePlaces = () => useContext(Ctx)

/** Выпадающий список мест с отступами по уровню вложенности. */
export function PlaceSelect({ value, onChange, emptyLabel = '— не указано —', id }: {
  value: string | null
  onChange: (id: string | null) => void
  emptyLabel?: string
  id?: string
}) {
  const { places } = usePlaces()
  return (
    <select id={id} value={value ?? ''} onChange={(e) => onChange(e.target.value || null)}>
      <option value="">{emptyLabel}</option>
      {places.map((p) => (
        <option key={p.id} value={p.id}>
          {'\u00a0\u00a0\u00a0'.repeat(p.depth) + p.name}
        </option>
      ))}
    </select>
  )
}
