// Клиент API. Все запросы идут на тот же адрес, с которого загружен сайт:
// Traefik сам разводит /api/* и /auth/* по сервисам.

export type LocationKind = 'room' | 'cabinet' | 'shelf'

export interface Place {
  id: string
  parent_id: string | null
  kind: LocationKind
  name: string
  sort_order: number
  note: string
  path: string
  depth: number
}

export interface Loan {
  id: string
  book_id: string
  book_title?: string
  borrower: string
  loaned_at: string
  due_at: string | null
  returned_at: string | null
  overdue: boolean
  note: string
  created_by: string
  returned_by: string
}

export interface BookInput {
  isbn: string
  title: string
  subtitle: string
  authors: string[]
  translators: string[]
  publisher: string
  year: number | null
  series: string
  series_number: string
  language: string
  pages: number | null
  genres: string[]
  tags: string[]
  description: string
  cover_url: string
  binding: string
  location_id: string | null
  condition: string
  purchase_date: string | null
  purchase_price: number | null
  notes: string
  /** Свои фото обложки и корешка (id в media-сервисе). */
  cover_photo_id: string | null
  spine_photo_id: string | null
}

export interface Book extends BookInput {
  id: string
  status: 'available' | 'loaned'
  active_loan: Loan | null
  created_at: string
  updated_at: string
  created_by: string
  updated_by: string
}

export interface IsbnInfo {
  isbn: string
  title: string
  subtitle: string
  authors: string[] | null
  translators: string[] | null
  series: string
  series_number: string
  publisher: string
  year: number | null
  pages: number | null
  language: string
  description: string
  cover_url: string
  genres: string[] | null
  sources: string[]
}

export interface Device {
  id: string
  name: string
  allowed: boolean
}

export interface Me {
  mode: 'open' | 'whitelist'
  registered: boolean
  device?: Device
}

export const emptyBook: BookInput = {
  isbn: '', title: '', subtitle: '', authors: [], translators: [], publisher: '',
  year: null, series: '', series_number: '', language: '', pages: null, genres: [],
  tags: [], description: '', cover_url: '', binding: '', location_id: null,
  condition: '', purchase_date: null, purchase_price: null, notes: '',
  cover_photo_id: null, spine_photo_id: null,
}

export class ApiError extends Error {
  status: number
  code: string
  constructor(status: number, code: string, message: string) {
    super(message)
    this.status = status
    this.code = code
  }
}

/** Событие: устройство не зарегистрировано или не одобрено — показать экран входа. */
export const AUTH_EVENT = 'library:auth-required'

/** Адрес фото: thumb — уменьшенная копия для списков и карточек. */
export const photoUrl = (id: string, thumb = false) => `/api/media/${id}${thumb ? '/thumb' : ''}`

async function request<T>(method: string, path: string, body?: unknown): Promise<T> {
  // Фото (Blob) отправляем как есть, всё остальное — JSON.
  const isBlob = body instanceof Blob
  let res: Response
  try {
    res = await fetch(path, {
      method,
      credentials: 'same-origin',
      headers: body !== undefined ? { 'Content-Type': isBlob ? body.type : 'application/json' } : undefined,
      body: isBlob ? body : body !== undefined ? JSON.stringify(body) : undefined,
    })
  } catch {
    throw new ApiError(0, 'network', 'Нет связи с сервером')
  }
  if (res.status === 204) return undefined as T
  const data = await res.json().catch(() => null)
  if (!res.ok) {
    const err = data?.error
    const apiErr = new ApiError(res.status, err?.code ?? 'http_' + res.status,
      err?.message ?? `Ошибка сервера (${res.status})`)
    if (apiErr.code === 'device_unknown' || apiErr.code === 'device_pending') {
      window.dispatchEvent(new Event(AUTH_EVENT))
    }
    throw apiErr
  }
  return data as T
}

const qs = (params: Record<string, string | string[] | undefined>) => {
  const u = new URLSearchParams()
  for (const [k, v] of Object.entries(params)) {
    if (v === undefined || v === '') continue
    for (const item of Array.isArray(v) ? v : [v]) u.append(k, item)
  }
  const s = u.toString()
  return s ? '?' + s : ''
}

export const api = {
  me: () => request<Me>('GET', '/auth/me'),
  register: (name: string) => request<Me>('POST', '/auth/register', { name }),
  renameDevice: (name: string) => request<Me>('PATCH', '/auth/me', { name }),

  books: (p: {
    q?: string; status?: string; location_id?: string[]; no_location?: string
    isbn?: string; sort?: string; limit?: string; offset?: string
  }) => request<{ items: Book[]; total: number }>('GET', '/api/books' + qs(p)),
  book: (id: string) => request<Book>('GET', `/api/books/${id}`),
  createBook: (b: BookInput) => request<Book>('POST', '/api/books', b),
  updateBook: (id: string, b: BookInput) => request<Book>('PUT', `/api/books/${id}`, b),
  deleteBook: (id: string) => request<void>('DELETE', `/api/books/${id}`),

  uploadPhoto: (photo: Blob) => request<{ id: string }>('POST', '/api/media', photo),

  bookLoans: (id: string) => request<Loan[]>('GET', `/api/books/${id}/loans`),
  lend: (id: string, b: { borrower: string; due_at?: string; note?: string }) =>
    request<Loan>('POST', `/api/books/${id}/loans`, b),
  returnLoan: (loanId: string) => request<Loan>('POST', `/api/loans/${loanId}/return`),
  loans: (p: { active?: string; borrower?: string }) => request<Loan[]>('GET', '/api/loans' + qs(p)),
  borrowers: () => request<string[]>('GET', '/api/borrowers'),

  places: () => request<Place[]>('GET', '/api/locations'),
  createPlace: (p: Partial<Place>) => request<Place>('POST', '/api/locations', p),
  updatePlace: (id: string, p: Partial<Place>) => request<Place>('PUT', `/api/locations/${id}`, p),
  deletePlace: (id: string) => request<void>('DELETE', `/api/locations/${id}`),

  isbn: (isbn: string) => request<IsbnInfo>('GET', `/api/isbn/${encodeURIComponent(isbn)}`),
}
