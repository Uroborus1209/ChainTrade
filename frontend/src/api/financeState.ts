import type {Data} from './business.ts'
import type {Role} from './auth.ts'
import type {FinanceSpec} from './financeWrites.ts'
export type FinanceState={order:Data;applications:Data[];drafts:Data[];application:Data|null;lc:Data|null;lcAmend:Data|null;bl:Data|null;issued:Data|null}
export function obj(value:unknown):Data|null{return value&&typeof value==='object'&&!Array.isArray(value)?value as Data:null}
export function target(s:FinanceSpec,v:FinanceState):Data|null{return s.target==='application'?v.application:s.target==='lc'?obj(v.lc?.lc):s.target==='bl'?obj(v.bl?.bl):null}
export function pending(s:FinanceSpec,v:FinanceState):Data|null{return s.target==='lc'?v.lcAmend:s.path.includes('/amendments/')?obj(v.bl?.pending_amendment):s.path.includes('/transfers/')?obj(v.bl?.pending_transfer):s.path.includes('/surrenders/')?obj(v.bl?.pending_surrender):null}
export function financeIds(v:FinanceState):Record<string,string>{const l=obj(v.lc?.lc),b=obj(v.bl?.bl);return {aid:String(v.application?.application_id??''),lcid:String(l?.lc_id??''),bid:String(b?.bl_id??''),amid:String(v.lcAmend?.amendment_id??obj(v.bl?.pending_amendment)?.amendment_id??''),tid:String(obj(v.bl?.pending_transfer)?.transfer_id??''),sid:String(obj(v.bl?.pending_surrender)?.surrender_id??'')}}
export function operationIds(s:FinanceSpec,v:FinanceState){const ids=financeIds(v);if(s.target==='bl')ids.amid=String(obj(v.bl?.pending_amendment)?.amendment_id??'');return ids}
export function available(s:FinanceSpec,v:FinanceState,role:Role,who:string):boolean{
 if(!s.roles.includes(role)||v.order.status!=='CONFIRMED')return false
 const a=v.application,l=obj(v.lc?.lc),b=obj(v.bl?.bl),p=pending(s,v),t=target(s,v),m=s.method
 if(s.target==='newLC')return !l&&!v.applications.some(x=>['DRAFT','PENDING_REVIEW'].includes(String(x.status))&&String(x.contract_version)===String(v.order.version))
 if(s.target==='newBL')return !v.issued&&!v.drafts.some(x=>obj(x.bl)?.status==='DRAFT'&&x.is_current_contract===true)
 if(!t||String(t.contract_version)!==String(v.order.version))return false
 if(s.target==='application')return ['UpdateLCApplicationDraft','SubmitLCApplication','WithdrawLCApplication'].includes(m)?a?.status==='DRAFT'||(m==='WithdrawLCApplication'&&a?.status==='PENDING_REVIEW'):a?.status==='PENDING_REVIEW'
 if(s.target==='lc'){
  if(v.lc?.settlement_status==='SETTLED')return false
  if(m==='ObjectLC')return !l?.pending_amendment_id&&l?.beneficiary_status==='PENDING'
  if(m==='AcceptLC')return !l?.pending_amendment_id&&['PENDING','OBJECTED'].includes(String(l?.beneficiary_status))
  if(m==='ProposeLCAmendment')return !l?.pending_amendment_id
  if(['ApproveLCAmendment','RejectLCAmendment'].includes(m))return p?.status==='PENDING_BANK_REVIEW'
  return p?.status==='PENDING_BENEFICIARY'
 }
 if(!b)return false
 if(['UpdateBLDraft','WithdrawBLDraft','IssueBL'].includes(m))return b.status==='DRAFT'&&v.bl?.is_content_locked===false
 if(b.status!=='ISSUED')return false
 if(m==='ObjectBL')return b.confirmation_status==='PENDING'&&!b.pending_amendment_id&&!v.bl?.is_content_locked
 if(m==='AcceptBL')return ['PENDING','OBJECTED'].includes(String(b.confirmation_status))&&!b.pending_amendment_id&&!v.bl?.is_content_locked
 if(m==='ProposeBLAmendment')return !v.bl?.is_content_locked&&!b.pending_amendment_id
 if(['ApproveBLAmendment','RejectBLAmendment'].includes(m))return p?.status==='PENDING_HOLDER_REVIEW'&&!v.bl?.is_content_locked
 if(m==='ProposeBLTransfer')return v.bl?.is_transferable===true&&b.holder_id===who
 if(m==='RequestBLSurrender')return v.bl?.is_surrenderable===true&&b.holder_id===who
 if(m==='WithdrawBLTransfer')return p?.status==='PENDING'&&p.from_holder_id===who
 if(['AcceptBLTransfer','RejectBLTransfer'].includes(m))return p?.status==='PENDING'&&p.to_holder_id===who
 if(m==='WithdrawBLSurrender')return p?.status==='PENDING'&&p.holder_id===who
 return p?.status==='PENDING'&&p.carrier_id===who
}
export function sourced(f: {key:string;source?:string},s:FinanceSpec,v:FinanceState):unknown {switch(f.source){case 'target':return target(s,v)?.revision;case 'order':return v.order.revision;case 'contract':return v.order.version;case 'pending':return pending(s,v)?.revision;default:return undefined}}
export function defaults(s:FinanceSpec,v:FinanceState):Record<string,string>{const t=target(s,v),basis=s.target==='application'?t:s.target==='lc'?obj(v.lc?.effective_version):s.target==='bl'?(obj(v.bl?.effective_version)??obj(v.bl?.draft)):null;const vals:Record<string,string>={};for(const f of s.fields){let x=sourced(f,s,v)??basis?.[f.key];if(f.key==='port_of_loading'||f.key==='place_of_issue')x=x??v.order.departure_port;if(f.key==='port_of_discharge')x=x??v.order.destination_port;if(f.key==='to_holder_id')x=String(t?.holder_id)===String(v.order.exporter_id)?v.order.bank_id:v.order.importer_id;if(f.key==='freight_term')x=x??'PREPAID';if(f.kind==='upload'||f.key==='reason'||f.key==='amendment_id'||f.key==='transfer_id'||f.key==='surrender_id'||f.key==='document_id'||f.key==='lc_id'||f.key==='bl_id'||f.key==='application_id')x='';vals[f.key]=Array.isArray(x)?x.join('\n'):String(x??'')}return vals}
