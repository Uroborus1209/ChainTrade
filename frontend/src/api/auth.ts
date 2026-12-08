import { request, record } from './client.ts'
export const roles=['ADMIN','EXPORTER','IMPORTER','CARRIER','BANK','CUSTOMS','INSPECTOR'] as const
export type Role=typeof roles[number]
export type Account={username:string;role:Role;identity_id:string}
export function account(v:unknown):Account{const x=record(v);if(typeof x.role!=='string'||!roles.includes(x.role as Role)||x.username!==x.role.toLowerCase()||x.identity_id!==x.role+'-001')throw new Error('invalid account binding');return {username:x.username as string,role:x.role as Role,identity_id:x.identity_id as string}}
export const authApi={login:async(username:string,password:string)=>account(await request('/api/v1/auth/login',{method:'POST',body:{username,password},login:true})),session:async()=>account(await request('/api/v1/auth/session')),logout:()=>request<void>('/api/v1/auth/logout',{method:'POST'})}
