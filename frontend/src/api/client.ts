import { parseExact, stringifyExact } from '../utils/integers.ts'
export class ApiError extends Error {
  readonly status: number
  readonly code: string
  readonly detail: unknown
  constructor(status: number, code: string, detail?: unknown) { super(code); this.name='ApiError'; this.status=status; this.code=code; this.detail=detail }
}
export function record(v: unknown): Record<string,unknown> {
  if (v === null || typeof v !== 'object' || Array.isArray(v)) throw new ApiError(502,'INVALID_RESPONSE')
  return v as Record<string,unknown>
}
export function csrfCookie(cookie: string): string {
  const matches = cookie.split(';').map(x=>x.trim()).filter(x=>x.startsWith('ct_csrf='))
  if (matches.length!==1) throw new ApiError(403,'CSRF_COOKIE_MISSING')
  const token = matches[0]!.slice(8)
  if (!/^[A-Za-z0-9_-]{43}$/.test(token)) throw new ApiError(403,'CSRF_COOKIE_INVALID')
  return token
}
export type Method = 'GET'|'POST'|'PUT'
export type ClientOptions = {method?:Method; body?:unknown; multipart?:FormData; login?:boolean; pdf?:boolean; signal?:AbortSignal}
let generation = 0
let expired: (()=>void)|undefined
export function changeSession(): void { generation++ }
export function onExpired(fn: ()=>void): void { expired=fn }
export function apiPath(path: string): string {
  if (!/^\/api\/v1\/[A-Za-z0-9_/-]+(?:\?[^#\r\n]*)?$/.test(path) || path.includes('//') || path.split('?')[0]!.split('/').some(x=>x==='..'||x==='.')) throw new TypeError('invalid API path')
  return path
}
export async function request<T>(path: string, options: ClientOptions = {}): Promise<T> {
  apiPath(path)
  const method=options.method??'GET', stamp=generation
  const headers=new Headers({Accept:options.pdf?'application/pdf':'application/json'})
  let body: BodyInit|undefined
  if(method!=='GET' && !options.login) headers.set('X-CSRF-Token',csrfCookie(document.cookie))
  if(options.multipart) body=options.multipart
  else if(options.body!==undefined){ headers.set('Content-Type','application/json'); body=stringifyExact(options.body) }
  let response: Response
  try { response=await fetch(path,{method,headers,body,credentials:'same-origin',cache:'no-store',redirect:'error',signal:options.signal}) }
  catch { throw new ApiError(0,'NETWORK_UNCERTAIN') }
  if(stamp!==generation) throw new ApiError(0,'SESSION_CHANGED')
  if(response.status===401 && !options.login) { changeSession(); expired?.() }
  if(response.ok && options.pdf){ if(!response.headers.get('content-type')?.startsWith('application/pdf'))throw new ApiError(502,'INVALID_FILE_RESPONSE'); const blob=await response.blob(); if(stamp!==generation)throw new ApiError(0,'SESSION_CHANGED'); return blob as T }
  if(response.status===204) return undefined as T
  let result:unknown
  try{result=parseExact(await response.text())}catch{throw new ApiError(response.ok?502:response.status,'INVALID_RESPONSE')}
  if(!response.ok){const obj=record(result);throw new ApiError(response.status,typeof obj.error==='string'?obj.error:typeof obj.error_code==='string'?obj.error_code:'HTTP_ERROR',result)}
  if(stamp!==generation) throw new ApiError(0,'SESSION_CHANGED')
  return result as T
}
export function id(value:string):string { if(!/^[A-Za-z0-9][A-Za-z0-9_-]{0,63}$/.test(value))throw new TypeError('invalid ID');return value }
export function pageQuery(size=20,cursor='',status?:string):string {if(!Number.isInteger(size)||size<1||size>100)throw new RangeError('page size');const p=new URLSearchParams({page_size:String(size)});if(cursor)p.set('cursor',cursor);if(status)p.set('status',status);return '?'+p.toString()}
