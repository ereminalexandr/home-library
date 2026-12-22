import { useEffect, useRef, useState, type ChangeEvent } from 'react'
import { BrowserMultiFormatReader, type IScannerControls } from '@zxing/browser'
import { BarcodeFormat, DecodeHintType } from '@zxing/library'
import { Sheet } from './components'

// На книгах ISBN напечатан штрихкодом EAN-13 (начинается с 978 или 979).
const hints = new Map<DecodeHintType, unknown>([
  [DecodeHintType.POSSIBLE_FORMATS, [BarcodeFormat.EAN_13]],
  [DecodeHintType.TRY_HARDER, true],
])

const isIsbn = (code: string) => /^97[89]\d{10}$/.test(code)

/** Камера в браузере доступна только по HTTPS (или на localhost). */
const liveCameraAvailable = () => window.isSecureContext && !!navigator.mediaDevices?.getUserMedia

export function Scanner({ onResult, onClose }: { onResult: (isbn: string) => void; onClose: () => void }) {
  const live = liveCameraAvailable()
  const videoRef = useRef<HTMLVideoElement>(null)
  const [status, setStatus] = useState<string>(live ? 'Наведите камеру на штрихкод' : '')
  const [busy, setBusy] = useState(false)
  // Через ref, чтобы новая функция onResult при каждом рендере родителя не перезапускала камеру.
  const onResultRef = useRef(onResult)
  onResultRef.current = onResult

  // Режим «живой камеры».
  useEffect(() => {
    if (!live || !videoRef.current) return
    let controls: IScannerControls | undefined
    let stopped = false
    const reader = new BrowserMultiFormatReader(hints)
    reader
      .decodeFromConstraints({ video: { facingMode: 'environment' } }, videoRef.current, (result, _err, c) => {
        if (stopped || !result) return
        const text = result.getText()
        if (isIsbn(text)) {
          stopped = true
          c.stop()
          navigator.vibrate?.(60)
          onResultRef.current(text)
        } else {
          setStatus(`Это не ISBN книги: ${text}`)
        }
      })
      .then((c) => {
        controls = c
        if (stopped) c.stop()
      })
      .catch(() => setStatus('Не удалось включить камеру — разрешите доступ или сфотографируйте штрихкод'))
    return () => {
      stopped = true
      controls?.stop()
    }
  }, [live])

  // Режим «фото»: работает и по HTTP — телефон сам открывает камеру для выбора файла.
  const onPhoto = async (e: ChangeEvent<HTMLInputElement>) => {
    const file = e.target.files?.[0]
    e.target.value = ''
    if (!file) return
    setBusy(true)
    setStatus('Ищу штрихкод на фото…')
    try {
      const code = await decodePhoto(file)
      if (code && isIsbn(code)) {
        onResult(code)
        return
      }
      setStatus(code
        ? `Найден код ${code}, но это не ISBN книги`
        : 'Штрихкод не найден. Снимите ближе, ровно и без бликов — или введите цифры под штрихкодом вручную.')
    } finally {
      setBusy(false)
    }
  }

  return (
    <Sheet title="Сканировать ISBN" onClose={onClose}>
      {live && <video ref={videoRef} className="scanner-video" muted playsInline />}
      {!live && (
        <p className="muted">
          Живая камера в браузере работает только по HTTPS — включим её на следующем этапе.
          Пока сфотографируйте штрихкод на обороте книги.
        </p>
      )}
      {status && <p className="scanner-status">{status}</p>}
      <label className={'btn ' + (live ? 'btn-ghost' : 'btn-primary') + ' btn-block'}>
        {busy ? 'Обрабатываю…' : '📷 Сфотографировать штрихкод'}
        <input type="file" accept="image/*" capture="environment" hidden onChange={onPhoto} disabled={busy} />
      </label>
    </Sheet>
  )
}

/** Уменьшаем фото (у iPhone 12+ Мп — распознавание было бы медленным) и ищем штрихкод. */
async function decodePhoto(file: File): Promise<string | null> {
  const url = URL.createObjectURL(file)
  try {
    const img = new Image()
    img.src = url
    await img.decode()
    const reader = new BrowserMultiFormatReader(hints)
    // Пробуем несколько масштабов: на мелком штрихкоде помогает большее разрешение.
    for (const maxSide of [1200, 1800, 800]) {
      const k = Math.min(1, maxSide / Math.max(img.naturalWidth, img.naturalHeight))
      const canvas = document.createElement('canvas')
      canvas.width = Math.round(img.naturalWidth * k)
      canvas.height = Math.round(img.naturalHeight * k)
      canvas.getContext('2d')!.drawImage(img, 0, 0, canvas.width, canvas.height)
      try {
        return reader.decodeFromCanvas(canvas).getText()
      } catch {
        /* не нашли на этом масштабе — пробуем следующий */
      }
    }
    return null
  } catch {
    return null
  } finally {
    URL.revokeObjectURL(url)
  }
}
