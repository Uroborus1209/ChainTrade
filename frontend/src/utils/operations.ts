import type {Operation} from '../api/business.ts'
export type OperationView='PREPARED'|'SUBMITTING'|'CONFIRMED'|'REJECTED'|'UNKNOWN'|'RECONCILED_SUCCESS'|'RECONCILED_REJECTED'|'UNVERIFIED'
export function operationView(o:Pick<Operation,'status'|'outcome'>):OperationView{
 if(o.status==='CONFIRMED'&&o.outcome==='SUCCESS')return 'CONFIRMED'
 if(o.status==='REJECTED'&&o.outcome==='REJECTED')return 'REJECTED'
 if(o.status==='RECONCILED'&&o.outcome==='SUCCESS')return 'RECONCILED_SUCCESS'
 if(o.status==='RECONCILED'&&o.outcome==='REJECTED')return 'RECONCILED_REJECTED'
 if(o.outcome===''&&(o.status==='PREPARED'||o.status==='SUBMITTING'||o.status==='UNKNOWN'))return o.status
 return 'UNVERIFIED'
}
// 每次新业务意图仅生成一次请求编号；状态核对时沿用该编号。
export function newRequestId():string{return 'REQ-'+crypto.randomUUID()}
