import { lazy, Suspense, useEffect, useRef, useState, type FormEvent, type ReactNode } from 'react'
import { Link, useNavigate, useParams } from 'react-router-dom'
import { api, ApiError, emptyBook, type Book, type BookInput, type IsbnInfo } from '../api'
import { ChipsInput, Cover, ErrorBox, Spinner } from '../components'
import { PhotoField } from '../photos'
import { PlaceSelect } from '../places'
import { errMessage } from '../util'

// Числа в форме храним строками, чтобы поле можно было очистить; переводим при сохранении.
type FormState = Omit<BookInput, 'year' | 'pages' | 'purchase_price' | 'purchase_date'> & {
  year: string; pages: string; purchase_price: string; purchase_date: string
}

// Берём только поля формы: сервер отвергает лишние (id, status…), чтобы ловить опечатки.
const pickInput = (b: BookInput): BookInput =>
  Object.fromEntries(Object.keys(emptyBook).map((k) => [k, b[k as keyof BookInput]])) as unknown as BookInput

const toForm = (src: BookInput): FormState => {
  const b = pickInput(src)
  return {
  ...b,
  year: b.year?.toString() ?? '',
  pages: b.pages?.toString() ?? '',
  purchase_price: b.purchase_price?.toString() ?? '',
  purchase_date: b.purchase_date ?? '',
  }
}

const num = (s: string): number | null => {
  const v = s.trim().replace(',', '.')
  if (!v) return null
  const n = Number(v)
  return Number.isFinite(n) ? n : null
}

const fromForm = (f: FormState): BookInput => ({
  ...f,
  year: num(f.year),
  pages: num(f.pages),
  purchase_price: num(f.purchase_price),
  purchase_date: f.purchase_date || null,
})

// Снятые, но ещё не отправленные фото. Загружаем их при сохранении книги, чтобы после
// «передумал добавлять» на сервере не оставались ничьи файлы.
type PhotoKey = 'cover_photo_id' | 'spine_photo_id'
type NewPhotos = Partial<Record<PhotoKey, Blob>>

const LAST_PLACE = 'library.lastLocation'

// Распознаватель штрихкодов весит ~500 КБ — грузим его, только когда открыли сканер.
const Scanner = lazy(() => import('../Scanner').then((m) => ({ default: m.Scanner })))

export default function BookForm() {
  const { id } = useParams()
  const editing = !!id
  const nav = useNavigate()
  const [form, setForm] = useState<FormState | null>(editing ? null : () =>
    toForm({ ...emptyBook, location_id: localStorage.getItem(LAST_PLACE) || null }))
  const [error, setError] = useState<string | null>(null)
  const [lookup, setLookup] = useState<{ state: 'idle' | 'busy' | 'ok' | 'fail'; text?: string }>({ state: 'idle' })
  const [dupes, setDupes] = useState<Book[]>([])
  const [scanning, setScanning] = useState(false)
  const [saving, setSaving] = useState(false)
  const [added, setAdded] = useState<string | null>(null)
  const [photos, setPhotos] = useState<NewPhotos>({})
  const isbnRef = useRef<HTMLInputElement>(null)

  useEffect(() => {
    if (!id) return
    api.book(id).then((b) => setForm(toForm(b))).catch((e) => setError(errMessage(e)))
  }, [id])

  if (!form) return error ? <ErrorBox error={error} /> : <Spinner />

  const set = <K extends keyof FormState>(k: K, v: FormState[K]) => setForm((f) => (f ? { ...f, [k]: v } : f))

  const setPhoto = (k: PhotoKey, blob?: Blob) => setPhotos((p) => ({ ...p, [k]: blob }))

  const photoField = (k: PhotoKey, label: string) => (
    <PhotoField label={label} photoId={form[k]} blob={photos[k]}
      onPick={(b) => setPhoto(k, b)} onClear={() => { setPhoto(k); set(k, null) }} />
  )

  /** Подставляем найденное только в пустые поля — то, что человек уже ввёл, не трогаем. */
  const applyInfo = (info: IsbnInfo) => setForm((f) => {
    if (!f) return f
    const fillS = (cur: string, v: string | null | undefined) => cur || v || ''
    const fillA = (cur: string[], v: string[] | null) => (cur.length ? cur : v ?? [])
    return {
      ...f,
      isbn: info.isbn,
      title: fillS(f.title, info.title),
      subtitle: fillS(f.subtitle, info.subtitle),
      authors: fillA(f.authors, info.authors),
      translators: fillA(f.translators, info.translators),
      series: fillS(f.series, info.series),
      series_number: fillS(f.series_number, info.series_number),
      publisher: fillS(f.publisher, info.publisher),
      year: fillS(f.year, info.year?.toString()),
      pages: fillS(f.pages, info.pages?.toString()),
      language: fillS(f.language, info.language),
      description: fillS(f.description, info.description),
      cover_url: fillS(f.cover_url, info.cover_url),
      genres: fillA(f.genres, info.genres),
    }
  })

  const findIsbn = async (raw?: string) => {
    const code = (raw ?? form.isbn).trim()
    if (!code) return
    setLookup({ state: 'busy' })
    checkDupes(code)
    try {
      const info = await api.isbn(code)
      applyInfo(info)
      setLookup({ state: 'ok', text: `Заполнено из: ${info.sources.join(', ')}. Проверьте поля.` })
    } catch (e) {
      setLookup({ state: 'fail', text: errMessage(e) })
    }
  }

  const checkDupes = async (code: string) => {
    try {
      const res = await api.books({ isbn: code, limit: '5' })
      setDupes(res.items.filter((b) => b.id !== id))
    } catch {
      setDupes([]) // неверный ISBN — об этом скажет поиск
    }
  }

  const onScan = (code: string) => {
    setScanning(false)
    set('isbn', code)
    findIsbn(code)
  }

  const save = async (andMore: boolean) => {
    setSaving(true)
    setError(null)
    try {
      const data = fromForm(form)
      for (const k of ['cover_photo_id', 'spine_photo_id'] as const) {
        const blob = photos[k]
        if (!blob) continue
        data[k] = (await api.uploadPhoto(blob)).id
        // Запоминаем сразу: если книга не сохранится, повторно фото не отправляем.
        set(k, data[k])
        setPhoto(k)
      }
      const saved = editing ? await api.updateBook(id!, data) : await api.createBook(data)
      if (data.location_id) localStorage.setItem(LAST_PLACE, data.location_id)
      if (andMore) {
        // Режим «разбора полки»: место хранения запоминаем, остальное очищаем.
        setForm(toForm({ ...emptyBook, location_id: data.location_id }))
        setPhotos({})
        setLookup({ state: 'idle' })
        setDupes([])
        setAdded(saved.title)
        window.scrollTo(0, 0)
        isbnRef.current?.focus()
      } else {
        nav(`/books/${saved.id}`, { replace: true })
      }
    } catch (e) {
      setError(e instanceof ApiError ? e.message : errMessage(e))
    } finally {
      setSaving(false)
    }
  }

  const submit = (e: FormEvent) => {
    e.preventDefault()
    save(false)
  }

  return (
    <form className="form book-form" onSubmit={submit}>
      <header className="subbar">
        <button type="button" className="icon-btn" onClick={() => nav(-1)} aria-label="Назад">‹</button>
        <h1>{editing ? 'Изменить книгу' : 'Новая книга'}</h1>
      </header>

      {added && <div className="notice">Добавлено: «{added}». Следующая книга:</div>}

      <Group title="ISBN">
        <div className="isbn-row">
          <input ref={isbnRef} value={form.isbn} onChange={(e) => set('isbn', e.target.value)}
            inputMode="numeric" placeholder="978-5-…" autoComplete="off"
            onKeyDown={(e) => { if (e.key === 'Enter') { e.preventDefault(); findIsbn() } }} />
          <button type="button" className="btn btn-ghost" onClick={() => findIsbn()}
            disabled={!form.isbn.trim() || lookup.state === 'busy'}>
            {lookup.state === 'busy' ? '…' : 'Найти'}
          </button>
          <button type="button" className="btn btn-primary" onClick={() => setScanning(true)} aria-label="Сканировать">📷</button>
        </div>
        {lookup.text && <p className={'small ' + (lookup.state === 'fail' ? 'warn-text' : 'ok-text')}>{lookup.text}</p>}
        {dupes.length > 0 && (
          <div className="notice notice-warn">
            Такая книга уже есть:{' '}
            {dupes.map((b, i) => (
              <span key={b.id}>{i > 0 && ', '}<Link to={`/books/${b.id}`}>{b.title}</Link></span>
            ))}
            . Если это второй экземпляр — сохраняйте.
          </div>
        )}
      </Group>

      <Group title="Основное">
        <Field label="Название *"><input value={form.title} onChange={(e) => set('title', e.target.value)} required /></Field>
        <Field label="Подзаголовок"><input value={form.subtitle} onChange={(e) => set('subtitle', e.target.value)} /></Field>
        <Field label="Авторы" hint="Enter — добавить ещё одного">
          <ChipsInput value={form.authors} onChange={(v) => set('authors', v)} placeholder="Имя автора" splitComma={false} />
        </Field>
        <Field label="Переводчики">
          <ChipsInput value={form.translators} onChange={(v) => set('translators', v)} splitComma={false} />
        </Field>
      </Group>

      <Group title="Фото">
        <div className="photo-fields">
          {photoField('cover_photo_id', 'Обложка')}
          {photoField('spine_photo_id', 'Корешок')}
        </div>
      </Group>

      <Group title="Где стоит">
        <Field label="Место хранения"><PlaceSelect value={form.location_id} onChange={(v) => set('location_id', v)} /></Field>
        <Field label="Состояние">
          <input list="conditions" value={form.condition} onChange={(e) => set('condition', e.target.value)} />
          <datalist id="conditions">
            {['новая', 'отличное', 'хорошее', 'потрёпанная', 'требует ремонта'].map((v) => <option key={v} value={v} />)}
          </datalist>
        </Field>
      </Group>

      <Group title="Издание">
        <Field label="Издательство"><input value={form.publisher} onChange={(e) => set('publisher', e.target.value)} /></Field>
        <div className="row2">
          <Field label="Год"><input inputMode="numeric" value={form.year} onChange={(e) => set('year', e.target.value)} /></Field>
          <Field label="Страниц"><input inputMode="numeric" value={form.pages} onChange={(e) => set('pages', e.target.value)} /></Field>
        </div>
        <div className="row2 row-wide-first">
          <Field label="Серия"><input value={form.series} onChange={(e) => set('series', e.target.value)} /></Field>
          <Field label="№ в серии"><input value={form.series_number} onChange={(e) => set('series_number', e.target.value)} /></Field>
        </div>
        <div className="row2">
          <Field label="Язык">
            <input list="langs" value={form.language} onChange={(e) => set('language', e.target.value)} placeholder="ru" />
            <datalist id="langs">{['ru', 'en', 'de', 'fr', 'uk', 'es', 'it'].map((v) => <option key={v} value={v} />)}</datalist>
          </Field>
          <Field label="Переплёт">
            <input list="bindings" value={form.binding} onChange={(e) => set('binding', e.target.value)} />
            <datalist id="bindings">
              {['твёрдый', 'мягкий', 'интегральный', 'суперобложка', 'подарочное'].map((v) => <option key={v} value={v} />)}
            </datalist>
          </Field>
        </div>
      </Group>

      <Group title="Описание">
        <Field label="Жанры"><ChipsInput value={form.genres} onChange={(v) => set('genres', v)} placeholder="роман, фантастика…" /></Field>
        <Field label="Теги"><ChipsInput value={form.tags} onChange={(v) => set('tags', v)} placeholder="любимое, детям…" /></Field>
        <Field label="Аннотация">
          <textarea rows={4} value={form.description} onChange={(e) => set('description', e.target.value)} />
        </Field>
        <Field label="Обложка из интернета (ссылка)" hint="видна, если нет своего фото">
          <div className="cover-row">
            <input type="url" value={form.cover_url} onChange={(e) => set('cover_url', e.target.value)} placeholder="https://…" />
            <Cover url={form.cover_url} title={form.title || '?'} />
          </div>
        </Field>
      </Group>

      <Group title="Покупка">
        <div className="row2">
          <Field label="Дата"><input type="date" value={form.purchase_date} onChange={(e) => set('purchase_date', e.target.value)} /></Field>
          <Field label="Цена, ₽"><input inputMode="decimal" value={form.purchase_price} onChange={(e) => set('purchase_price', e.target.value)} /></Field>
        </div>
      </Group>

      <Group title="Заметки">
        <textarea rows={3} value={form.notes} onChange={(e) => set('notes', e.target.value)} />
      </Group>

      <ErrorBox error={error} />

      <div className="form-actions">
        <button className="btn btn-primary btn-block" disabled={saving || !form.title.trim()}>
          {saving ? 'Сохраняю…' : 'Сохранить'}
        </button>
        {!editing && (
          <button type="button" className="btn btn-ghost btn-block" disabled={saving || !form.title.trim()}
            onClick={() => save(true)}>
            Сохранить и добавить ещё
          </button>
        )}
      </div>

      {scanning && (
        <Suspense fallback={<Spinner />}>
          <Scanner onResult={onScan} onClose={() => setScanning(false)} />
        </Suspense>
      )}
    </form>
  )
}

function Group({ title, children }: { title: string; children: ReactNode }) {
  return (
    <fieldset className="group">
      <legend>{title}</legend>
      {children}
    </fieldset>
  )
}

function Field({ label, hint, children }: { label: string; hint?: string; children: ReactNode }) {
  return (
    <label className="field">
      <span>{label}{hint && <i className="muted"> — {hint}</i>}</span>
      {children}
    </label>
  )
}
