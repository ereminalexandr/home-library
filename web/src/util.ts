import type { Place } from './api'

const months = ['янв', 'фев', 'мар', 'апр', 'мая', 'июн', 'июл', 'авг', 'сен', 'окт', 'ноя', 'дек']

/** "2026-03-08" → "8 мар 2026" */
export function fmtDate(d: string | null | undefined): string {
  if (!d) return ''
  const [y, m, day] = d.slice(0, 10).split('-').map(Number)
  if (!y || !m || !day) return d
  const thisYear = new Date().getFullYear()
  return `${day} ${months[m - 1]}${y === thisYear ? '' : ' ' + y}`
}

export function todayISO(): string {
  const d = new Date()
  const p = (n: number) => String(n).padStart(2, '0')
  return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())}`
}

/** plural(5, 'книга', 'книги', 'книг') → "книг" */
export function plural(n: number, one: string, few: string, many: string): string {
  const n10 = n % 10, n100 = n % 100
  if (n10 === 1 && n100 !== 11) return one
  if (n10 >= 2 && n10 <= 4 && (n100 < 10 || n100 >= 20)) return few
  return many
}

/** id места и всех вложенных — чтобы фильтр «Шкаф 1» показывал книги со всех его полок. */
export function withDescendants(places: Place[], id: string): string[] {
  const out = [id]
  for (let i = 0; i < out.length; i++) {
    for (const p of places) if (p.parent_id === out[i]) out.push(p.id)
  }
  return out
}

export const kindLabel: Record<string, string> = { room: 'Комната', cabinet: 'Шкаф', shelf: 'Полка' }

/** ISBN-13 → 978-5-17-090630-7 (упрощённо, без таблицы диапазонов — только для читаемости). */
export function prettyIsbn(isbn: string): string {
  if (isbn.length !== 13) return isbn
  return `${isbn.slice(0, 3)}-${isbn.slice(3, 12)}-${isbn.slice(12)}`
}

/** Цвет обложки-заглушки по названию — у каждой книги свой, но стабильный. */
export function coverHue(title: string): number {
  let h = 0
  for (const ch of title) h = (h * 31 + ch.charCodeAt(0)) % 360
  return h
}

export function errMessage(e: unknown): string {
  return e instanceof Error ? e.message : String(e)
}
