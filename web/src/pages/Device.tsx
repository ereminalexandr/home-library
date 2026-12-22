import { useState, type FormEvent } from 'react'
import { api, type Me } from '../api'
import { ErrorBox } from '../components'
import { errMessage } from '../util'

export default function DevicePage({ me, onChange }: { me: Me; onChange: (m: Me) => void }) {
  const [name, setName] = useState(me.device?.name ?? '')
  const [error, setError] = useState<string | null>(null)
  const [saved, setSaved] = useState(false)

  const submit = async (e: FormEvent) => {
    e.preventDefault()
    setError(null)
    setSaved(false)
    try {
      onChange(await api.renameDevice(name))
      setSaved(true)
    } catch (err) {
      setError(errMessage(err))
    }
  }

  const standalone = window.matchMedia('(display-mode: standalone)').matches

  return (
    <>
      <header className="topbar"><h1 className="brand">Это устройство</h1></header>
      <form className="form pad" onSubmit={submit}>
        <label className="field">
          <span>Имя устройства</span>
          <input value={name} onChange={(e) => { setName(e.target.value); setSaved(false) }} maxLength={60} />
        </label>
        <ErrorBox error={error} />
        {saved && <p className="ok-text small">Сохранено</p>}
        <button className="btn btn-primary" disabled={!name.trim() || name === me.device?.name}>Переименовать</button>
      </form>

      <section className="card pad-x">
        <div className="label">Режим доступа</div>
        <p>
          {me.mode === 'open'
            ? 'Открытый: новые устройства входят сразу.'
            : 'Белый список: новые устройства ждут одобрения.'}
        </p>
      </section>

      {!standalone && (
        <section className="card pad-x">
          <div className="label">Установить как приложение</div>
          <p className="small">
            iPhone: в Safari нажмите «Поделиться» → «На экран „Домой“».<br />
            Android: в Chrome меню ⋮ → «Добавить на главный экран».
          </p>
          <p className="small muted">
            На iPhone приложение с экрана «Домой» хранит данные отдельно от Safari,
            поэтому там устройство нужно будет назвать ещё раз.
          </p>
        </section>
      )}
    </>
  )
}
