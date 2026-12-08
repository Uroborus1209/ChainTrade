export type Int64 = number | bigint
const MIN = -(1n << 63n), MAX = (1n << 63n) - 1n
const integer = /^-?(?:0|[1-9]\d*)$/
const parseWithSource = JSON.parse as (text: string, reviver: (key: string, value: unknown, context?: {source?: string}) => unknown) => unknown
const rawJSON = (JSON as typeof JSON & {rawJSON?: (text: string) => unknown}).rawJSON
export function requireLossless(): void {
  if (typeof rawJSON !== 'function' || parseWithSource('9007199254740993', (_k,_v,c)=>c?.source) !== '9007199254740993') throw new Error('浏览器不支持无损整数，请升级浏览器。')
}
export function int64(value: string | Int64): bigint {
  if (typeof value === 'number' && !Number.isSafeInteger(value)) throw new RangeError('unsafe integer')
  if (typeof value === 'string' && !integer.test(value)) throw new RangeError('invalid integer')
  const n = BigInt(value)
  if (n < MIN || n > MAX) throw new RangeError('int64 overflow')
  return n
}
// 接口数值使用整数；拒绝小数和指数格式，避免精度变化。
export function parseExact(text: string): unknown {
  requireLossless()
  return parseWithSource(text, (_key, value, context) => {
    if (typeof value !== 'number') return value
    if (!context?.source || !integer.test(context.source)) throw new RangeError('non-integer API token')
    const n = int64(context.source)
    return n >= BigInt(Number.MIN_SAFE_INTEGER) && n <= BigInt(Number.MAX_SAFE_INTEGER) ? Number(n) : n
  })
}
export function stringifyExact(value: unknown): string {
  requireLossless()
  const encoded = JSON.stringify(value, (_key, v: unknown) => {
    if (typeof v === 'bigint') return rawJSON!(int64(v).toString())
    if (typeof v === 'number' && !Number.isSafeInteger(v)) throw new RangeError('unsafe number; use bigint')
    return v
  })
  if (encoded === undefined) throw new TypeError('invalid JSON body')
  return encoded
}
export function formatMinor(value: Int64 | string, digits: number): string {
  if (!Number.isInteger(digits) || digits < 0 || digits > 9) throw new RangeError('currency digits')
  const n = int64(value), s = (n < 0n ? -n : n).toString().padStart(digits + 1, '0')
  return (n < 0n ? '-' : '') + (digits ? `${s.slice(0,-digits)}.${s.slice(-digits)}` : s)
}
