import type {Role} from '../api/auth.ts'
export const tradeRoles:readonly Role[]=['EXPORTER','IMPORTER','CARRIER','BANK']
export const regulatoryRoles:readonly Role[]=['CUSTOMS','INSPECTOR']
export const fileRoles:readonly Role[]=[...tradeRoles,...regulatoryRoles]
export function allowed(role:Role,roles?:readonly Role[]):boolean{return roles===undefined||roles.includes(role)}
