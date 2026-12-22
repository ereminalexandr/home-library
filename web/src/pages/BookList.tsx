import { useEffect, useMemo, useState } from 'react'
import { Link, useSearchParams } from 'react-router-dom'
import { api, type Book } from '../api'
import { Cover, ErrorBox, Spinner } from '../components'
import { usePlaces } from '../places'
import { errMessage, fmtDate, plural, withDescendants } from '../util'

const PAGE = 40

export default function BookList() {
  // Фильтры живут в адресе страницы: «назад» из карточки вернёт тот же список.
  const [params, setParams] = useSearchParams()
  const q = params.get('q') ?? ''
  const status = params.get('status') ?? ''
  const loc = params.get('loc') ?? ''
  const sort = params.get('sort') ?? 'title'

  const { places, byId } = usePlaces()
  const [text, setText] = useState(q)
  const [items, setItems] = useState<Book[]>([])
  const [total, setTotal] = useState(0)
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState<string | null>(null)
  const [showFilters, setShowFilters] = useState(!!(status || loc || sort !== 'title'))

  const set = (key: string, value: string) => {
    const next = new URLSearchParams(params)
    if (value) next.set(key, value)
    else next.delete(key)
    setParams(next, { replace: true })
  }

  // Поиск запускаем, когда пользователь перестал печатать на 300 мс.
  useEffect(() => {
    const t = setTimeout(() => { if (text !== q) set('q', text) }, 300)
    return () => clearTimeout(t)
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [text])

  const locationIds = useMemo(
    () => (loc && loc !== 'none' ? withDescendants(places, loc) : undefined),
    [loc, places],
  )

  const fetchPage = async (offset: number) => {
    const res = await api.books({
      q, status, sort,
      location_id: locationIds,
      no_location: loc === 'none' ? 'true' : undefined,
      limit: String(PAGE), offset: String(offset),
    })
    setTotal(res.total)
    return res.items
  }

  useEffect(() => {
    let cancelled = false
    setLoading(true)
    setError(null)
    fetchPage(0)
      .then((list) => { if (!cancelled) setItems(list) })
      .catch((e) => { if (!cancelled) setError(errMessage(e)) })
      .finally(() => { if (!cancelled) setLoading(false) })
    return () => { cancelled = true }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [q, status, sort, loc, locationIds?.join()])

  const more = async () => {
    setLoading(true)
    try {
      const list = await fetchPage(items.length)
      setItems((prev) => [...prev, ...list])
    } catch (e) {
      setError(errMessage(e))
    } finally {
      setLoading(false)
    }
  }

  const filtered = !!(q || status || loc)

  return (
    <>
      <header className="topbar">
        <h1 className="brand">Библиотека</h1>
        <div className="search">
          <input type="search" value={text} onChange={(e) => setText(e.target.value)}
            placeholder="Название, автор, серия, ISBN…" enterKeyHint="search" />
          <button className={'icon-btn' + (showFilters ? ' active' : '')} onClick={() => setShowFilters(!showFilters)}
            aria-label="Фильтры">⚙︎</button>
        </div>
        {showFilters && (
          <div className="filters">
            <div className="seg">
              {[['', 'Все'], ['available', 'На месте'], ['loaned', 'Выданы']].map(([v, l]) => (
                <button key={v} className={status === v ? 'on' : ''} onClick={() => set('status', v)}>{l}</button>
              ))}
            </div>
            <div className="row2">
              <label>
                <span>Где</span>
                <select value={loc} onChange={(e) => set('loc', e.target.value)}>
                  <option value="">Везде</option>
                  <option value="none">Без места</option>
                  {places.map((p) => (
                    <option key={p.id} value={p.id}>{'\u00a0\u00a0\u00a0'.repeat(p.depth) + p.name}</option>
                  ))}
                </select>
              </label>
              <label>
                <span>Порядок</span>
                <select value={sort} onChange={(e) => set('sort', e.target.value === 'title' ? '' : e.target.value)}>
                  <option value="title">По названию</option>
                  <option value="author">По автору</option>
                  <option value="created">Новые сверху</option>
                  <option value="year">По году</option>
                </select>
              </label>
            </div>
          </div>
        )}
      </header>

      <ErrorBox error={error} />

      {!loading && !error && (
        <p className="count muted small">
          {total === 0
            ? (filtered ? 'Ничего не нашлось' : 'Пока пусто — добавьте первую книгу кнопкой «+»')
            : `${total} ${plural(total, 'книга', 'книги', 'книг')}`}
        </p>
      )}

      <ul className="book-list">
        {items.map((b) => (
          <li key={b.id}>
            <Link to={`/books/${b.id}`} className="book-row">
              <Cover photoId={b.cover_photo_id} url={b.cover_url} title={b.title} />
              <div className="book-meta">
                <div className="book-title">{b.title}</div>
                {b.authors.length > 0 && <div className="book-authors">{b.authors.join(', ')}</div>}
                <div className="book-sub">
                  {b.location_id && byId.get(b.location_id) ? byId.get(b.location_id)!.path : ''}
                  {b.year ? (b.location_id ? ' · ' : '') + b.year : ''}
                </div>
                {b.active_loan && (
                  <span className={'badge ' + (b.active_loan.overdue ? 'badge-danger' : 'badge-warn')}>
                    {b.active_loan.overdue ? 'просрочена' : 'выдана'}: {b.active_loan.borrower}
                    {b.active_loan.due_at ? `, до ${fmtDate(b.active_loan.due_at)}` : ''}
                  </span>
                )}
              </div>
            </Link>
          </li>
        ))}
      </ul>

      {loading && <Spinner />}
      {!loading && items.length < total && (
        <button className="btn btn-ghost btn-block" onClick={more}>Показать ещё</button>
      )}

      <Link to="/books/new" className="fab" aria-label="Добавить книгу">+</Link>
    </>
  )
}

