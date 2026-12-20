import dayjs from 'dayjs'
import relativeTime from 'dayjs/plugin/relativeTime'
import 'dayjs/locale/zh-cn'

dayjs.extend(relativeTime)
dayjs.locale('zh-cn')

export function fromNow(value?: string | null): string {
  if (!value) return ''
  return dayjs(value).fromNow()
}

export function formatDate(value?: string | null, fmt = 'YYYY-MM-DD HH:mm'): string {
  if (!value) return ''
  return dayjs(value).format(fmt)
}

export function compactNumber(n: number): string {
  if (n < 1000) return String(n)
  if (n < 10_000) return `${(n / 1000).toFixed(1)}k`
  return `${(n / 10_000).toFixed(1)}万`
}
