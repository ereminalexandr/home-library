import { useCallback, useEffect, useState, type FormEvent } from 'react'
import { BrowserRouter, NavLink, Route, Routes } from 'react-router-dom'
import { AUTH_EVENT, api, type Me } from './api'
import { ErrorBox, Spinner } from './components'
import { PlacesProvider } from './places'
import { errMessage } from './util'
import BookList from './pages/BookList'
import BookView from './pages/BookView'
import BookForm from './pages/BookForm'
import Loans from './pages/Loans'
import Places from './pages/Places'
import DevicePage from './pages/Device'

export default function App() {
  const [me, setMe] = useState<Me | null>(null)
  const [error, setError] = useState<string | null>(null)

  const load = useCallback(async () => {
    try {
      setError(null)
      setMe(await api.me())
    } catch (e) {
      setError(errMessage(e))
    }
  }, [])

  useEffect(() => {
    load()
    // Если API ответит «устройство неизвестно» — заново спросить /auth/me и показать вход.
    window.addEventListener(AUTH_EVENT, load)
    return () => window.removeEventListener(AUTH_EVENT, load)
  }, [load])

  if (error) {
    return (
      <div className="gate">
        <h1 className="brand">Библиотека</h1>
        <ErrorBox error={error} />
        <button className="btn btn-primary" onClick={load}>Повторить</button>
      </div>
    )
  }
  if (!me) return <div className="gate"><Spinner /></div>
  if (!me.registered || !me.device) return <Register onDone={setMe} />
  if (!me.device.allowed) return <Pending me={me} onRetry={load} />

  return (
    <BrowserRouter>
      <PlacesProvider>
        <div className="app">
          <main className="content">
            <Routes>
              <Route path="/" element={<BookList />} />
              <Route path="/books/new" element={<BookForm />} />
              <Route path="/books/:id" element={<BookView />} />
              <Route path="/books/:id/edit" element={<BookForm />} />
              <Route path="/loans" element={<Loans />} />
              <Route path="/places" element={<Places />} />
              <Route path="/device" element={<DevicePage me={me} onChange={setMe} />} />
              <Route path="*" element={<p className="muted pad">Страница не найдена</p>} />
            </Routes>
          </main>
          <nav className="tabbar">
            <NavLink to="/" end><span className="tab-ico">📚</span>Книги</NavLink>
            <NavLink to="/loans"><span className="tab-ico">🤝</span>Выдачи</NavLink>
            <NavLink to="/places"><span className="tab-ico">🗄️</span>Места</NavLink>
            <NavLink to="/device"><span className="tab-ico">📱</span>Устройство</NavLink>
          </nav>
        </div>
      </PlacesProvider>
    </BrowserRouter>
  )
}

function guessDeviceName(): string {
  const ua = navigator.userAgent
  if (/iPhone/.test(ua)) return 'iPhone'
  if (/iPad/.test(ua)) return 'iPad'
  if (/Android/.test(ua)) return 'Android'
  if (/Mac OS X/.test(ua)) return 'Mac'
  if (/Windows/.test(ua)) return 'Компьютер'
  return ''
}

function Register({ onDone }: { onDone: (m: Me) => void }) {
  const [name, setName] = useState(guessDeviceName())
  const [error, setError] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)
  const submit = async (e: FormEvent) => {
    e.preventDefault()
    setBusy(true)
    setError(null)
    try {
      onDone(await api.register(name))
    } catch (err) {
      setError(errMessage(err))
    } finally {
      setBusy(false)
    }
  }
  return (
    <form className="gate" onSubmit={submit}>
      <h1 className="brand">Библиотека</h1>
      <p>Первый вход с этого устройства. Как его назвать?</p>
      <input autoFocus value={name} onChange={(e) => setName(e.target.value)}
        placeholder="Например, iPhone Маши" maxLength={60} />
      <p className="muted small">Имя будет видно в истории: кто добавил книгу или выдал её.</p>
      <ErrorBox error={error} />
      <button className="btn btn-primary btn-block" disabled={busy || !name.trim()}>Войти</button>
    </form>
  )
}

function Pending({ me, onRetry }: { me: Me; onRetry: () => void }) {
  return (
    <div className="gate">
      <h1 className="brand">Библиотека</h1>
      <p>Устройство <b>«{me.device?.name}»</b> зарегистрировано и ждёт одобрения.</p>
      <p className="muted small">Попросите администратора разрешить его в таблице устройств.</p>
      <button className="btn btn-ghost" onClick={onRetry}>Проверить ещё раз</button>
    </div>
  )
}
