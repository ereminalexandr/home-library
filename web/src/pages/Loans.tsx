import { useEffect, useState } from 'react'
import { Link } from 'react-router-dom'
import { api, type Loan } from '../api'
import { ErrorBox, Spinner } from '../components'
import { errMessage, fmtDate, plural } from '../util'

export default function Loans() {
  const [tab, setTab] = useState<'active' | 'all'>('active')
  const [loans, setLoans] = useState<Loan[] | null>(null)
  const [error, setError] = useState<string | null>(null)

  const load = async () => {
    setError(null)
    try {
      setLoans(await api.loans({ active: tab === 'active' ? 'true' : undefined }))
    } catch (e) {
      setError(errMessage(e))
    }
  }
  useEffect(() => { setLoans(null); load() }, [tab]) // eslint-disable-line react-hooks/exhaustive-deps

  const giveBack = async (l: Loan) => {
    try {
      await api.returnLoan(l.id)
      load()
    } catch (e) {
      setError(errMessage(e))
    }
  }

  // Активные выдачи группируем по людям: «что сейчас у Пети».
  const groups = new Map<string, Loan[]>()
  for (const l of loans ?? []) {
    const key = tab === 'active' ? l.borrower : ''
    groups.set(key, [...(groups.get(key) ?? []), l])
  }
  const overdue = (loans ?? []).filter((l) => l.overdue).length

  return (
    <>
      <header className="topbar">
        <h1 className="brand">Выдачи</h1>
        <div className="seg">
          <button className={tab === 'active' ? 'on' : ''} onClick={() => setTab('active')}>Сейчас на руках</button>
          <button className={tab === 'all' ? 'on' : ''} onClick={() => setTab('all')}>Вся история</button>
        </div>
      </header>
      <ErrorBox error={error} />
      {!loans && !error && <Spinner />}
      {loans && loans.length === 0 && (
        <p className="muted pad">{tab === 'active' ? 'Все книги дома.' : 'Книги ещё никому не выдавали.'}</p>
      )}
      {tab === 'active' && overdue > 0 && (
        <div className="notice notice-warn">Просрочено: {overdue} {plural(overdue, 'книга', 'книги', 'книг')}</div>
      )}
      {[...groups.entries()].map(([who, list]) => (
        <section key={who || 'all'}>
          {who && <h2 className="section-title">{who} <span className="muted small">· {list.length}</span></h2>}
          <ul className="loan-list">
            {list.map((l) => (
              <li key={l.id} className={l.overdue ? 'overdue' : ''}>
                <div className="loan-main">
                  <Link to={`/books/${l.book_id}`}>{l.book_title}</Link>
                  <span className="muted small">
                    {!who && <>{l.borrower} · </>}
                    {fmtDate(l.loaned_at)}
                    {l.returned_at ? ` → ${fmtDate(l.returned_at)}` : l.due_at ? `, до ${fmtDate(l.due_at)}` : ''}
                    {l.overdue && ' · просрочено'}
                  </span>
                </div>
                {!l.returned_at && (
                  <button className="btn btn-ghost btn-sm" onClick={() => giveBack(l)}>Вернули</button>
                )}
              </li>
            ))}
          </ul>
        </section>
      ))}
    </>
  )
}
