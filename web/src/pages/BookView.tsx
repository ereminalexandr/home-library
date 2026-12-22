import { useEffect, useState, type FormEvent } from 'react'
import { Link, useNavigate, useParams } from 'react-router-dom'
import { api, photoUrl, type Book, type Loan } from '../api'
import { Cover, ErrorBox, Sheet, Spinner } from '../components'
import { PhotoViewer } from '../photos'
import { usePlaces } from '../places'
import { errMessage, fmtDate, prettyIsbn } from '../util'

export default function BookView() {
  const { id = '' } = useParams()
  const nav = useNavigate()
  const { byId } = usePlaces()
  const [book, setBook] = useState<Book | null>(null)
  const [loans, setLoans] = useState<Loan[]>([])
  const [error, setError] = useState<string | null>(null)
  const [lending, setLending] = useState(false)
  const [busy, setBusy] = useState(false)
  const [viewing, setViewing] = useState<{ id: string; alt: string } | null>(null)

  const load = async () => {
    try {
      const [b, l] = await Promise.all([api.book(id), api.bookLoans(id)])
      setBook(b)
      setLoans(l)
    } catch (e) {
      setError(errMessage(e))
    }
  }
  useEffect(() => { load() }, [id]) // eslint-disable-line react-hooks/exhaustive-deps

  const giveBack = async () => {
    if (!book?.active_loan) return
    setBusy(true)
    try {
      await api.returnLoan(book.active_loan.id)
      await load()
    } catch (e) {
      setError(errMessage(e))
    } finally {
      setBusy(false)
    }
  }

  const remove = async () => {
    if (!book || !confirm(`Удалить «${book.title}» вместе с историей выдачи?`)) return
    try {
      await api.deleteBook(book.id)
      nav('/', { replace: true })
    } catch (e) {
      setError(errMessage(e))
    }
  }

  if (!book) return <>{error ? <ErrorBox error={error} /> : <Spinner />}</>

  const place = book.location_id ? byId.get(book.location_id) : undefined
  const series = book.series && (book.series + (book.series_number ? ` · № ${book.series_number}` : ''))
  const facts: [string, string | number | null | undefined][] = [
    ['Издательство', book.publisher],
    ['Год', book.year],
    ['Серия', series],
    ['Переводчики', book.translators.join(', ')],
    ['Страниц', book.pages],
    ['Язык', book.language],
    ['Переплёт', book.binding],
    ['Жанры', book.genres.join(', ')],
    ['Теги', book.tags.join(', ')],
    ['ISBN', book.isbn && prettyIsbn(book.isbn)],
    ['Состояние', book.condition],
    ['Куплена', [fmtDate(book.purchase_date), book.purchase_price != null ? `${book.purchase_price} ₽` : '']
      .filter(Boolean).join(', ')],
  ]

  return (
    <article className="book-view">
      <header className="subbar">
        <button className="icon-btn" onClick={() => nav(-1)} aria-label="Назад">‹</button>
        <div className="spacer" />
        <Link className="btn btn-ghost btn-sm" to={`/books/${book.id}/edit`}>Изменить</Link>
      </header>

      <div className="hero">
        {book.cover_photo_id ? (
          <button className="photo-btn" aria-label="Открыть фото обложки"
            onClick={() => setViewing({ id: book.cover_photo_id!, alt: 'Обложка' })}>
            <Cover photoId={book.cover_photo_id} url="" title={book.title} size="lg" />
          </button>
        ) : (
          <Cover url={book.cover_url} title={book.title} size="lg" />
        )}
        {book.spine_photo_id && (
          <button className="photo-btn" aria-label="Открыть фото корешка"
            onClick={() => setViewing({ id: book.spine_photo_id!, alt: 'Корешок' })}>
            <img className="spine" src={photoUrl(book.spine_photo_id, true)} alt="" />
          </button>
        )}
        <div className="hero-text">
          <h1>{book.title}</h1>
          {book.subtitle && <p className="subtitle">{book.subtitle}</p>}
          {book.authors.length > 0 && <p className="authors">{book.authors.join(', ')}</p>}
        </div>
      </div>

      <ErrorBox error={error} />

      <section className="card place-card">
        <div>
          <div className="label">Где стоит</div>
          <div className="place-path">
            {place ? place.path : <span className="muted">место не указано</span>}
          </div>
        </div>
        {book.active_loan ? (
          <div className={'loan-now' + (book.active_loan.overdue ? ' overdue' : '')}>
            <div>
              <div className="label">Сейчас у</div>
              <b>{book.active_loan.borrower}</b>
              <div className="small muted">
                с {fmtDate(book.active_loan.loaned_at)}
                {book.active_loan.due_at && `, вернуть до ${fmtDate(book.active_loan.due_at)}`}
                {book.active_loan.overdue && ' — просрочено'}
              </div>
            </div>
            <button className="btn btn-primary" onClick={giveBack} disabled={busy}>Вернули</button>
          </div>
        ) : (
          <button className="btn btn-primary btn-block" onClick={() => setLending(true)}>Выдать книгу</button>
        )}
      </section>

      {book.description && <p className="description">{book.description}</p>}

      <dl className="facts">
        {facts.filter(([, v]) => v !== null && v !== undefined && v !== '').map(([k, v]) => (
          <div key={k}><dt>{k}</dt><dd>{v}</dd></div>
        ))}
      </dl>

      {book.notes && <section className="card"><div className="label">Заметки</div><p className="pre">{book.notes}</p></section>}

      {loans.length > 0 && (
        <section>
          <h2 className="section-title">История выдачи</h2>
          <ul className="loan-list">
            {loans.map((l) => (
              <li key={l.id}>
                <b>{l.borrower}</b>
                <span className="muted small">
                  {fmtDate(l.loaned_at)} → {l.returned_at ? fmtDate(l.returned_at) : 'ещё не вернули'}
                </span>
              </li>
            ))}
          </ul>
        </section>
      )}

      <p className="muted small meta-line">
        Добавил(а): {book.created_by || '—'}, {fmtDate(book.created_at)}
        {book.updated_at !== book.created_at && <> · изменено: {book.updated_by}, {fmtDate(book.updated_at)}</>}
      </p>

      <button className="btn btn-danger-ghost btn-block" onClick={remove}>Удалить книгу</button>

      {viewing && <PhotoViewer {...viewing} onClose={() => setViewing(null)} />}
      {lending && <LendSheet bookId={book.id} onClose={() => setLending(false)} onDone={() => { setLending(false); load() }} />}
    </article>
  )
}

function LendSheet({ bookId, onClose, onDone }: { bookId: string; onClose: () => void; onDone: () => void }) {
  const [borrower, setBorrower] = useState('')
  const [due, setDue] = useState('')
  const [note, setNote] = useState('')
  const [known, setKnown] = useState<string[]>([])
  const [error, setError] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)

  useEffect(() => { api.borrowers().then(setKnown).catch(() => {}) }, [])

  const submit = async (e: FormEvent) => {
    e.preventDefault()
    setBusy(true)
    setError(null)
    try {
      await api.lend(bookId, { borrower, due_at: due || undefined, note: note || undefined })
      onDone()
    } catch (err) {
      setError(errMessage(err))
      setBusy(false)
    }
  }

  return (
    <Sheet title="Выдать книгу" onClose={onClose}>
      <form onSubmit={submit} className="form">
        <label className="field">
          <span>Кому</span>
          <input autoFocus list="borrowers" value={borrower} onChange={(e) => setBorrower(e.target.value)} placeholder="Имя" />
          <datalist id="borrowers">{known.map((b) => <option key={b} value={b} />)}</datalist>
        </label>
        {known.length > 0 && (
          <div className="quick-picks">
            {known.slice(0, 6).map((b) => (
              <button type="button" key={b} className="chip chip-btn" onClick={() => setBorrower(b)}>{b}</button>
            ))}
          </div>
        )}
        <label className="field">
          <span>Вернуть до <i className="muted">(необязательно)</i></span>
          <input type="date" value={due} onChange={(e) => setDue(e.target.value)} />
        </label>
        <label className="field">
          <span>Заметка</span>
          <input value={note} onChange={(e) => setNote(e.target.value)} placeholder="Например, «взял на дачу»" />
        </label>
        <ErrorBox error={error} />
        <button className="btn btn-primary btn-block" disabled={busy || !borrower.trim()}>Выдать</button>
      </form>
    </Sheet>
  )
}
