import {id,request} from './client.ts'
import type {Role} from './auth.ts'
import type {Data,Operation} from './business.ts'
import type {Intent} from './orderWrites.ts'
import {int64} from '../utils/integers.ts'
import {operationView} from '../utils/operations.ts'
import {base} from './logisticsWrites.ts'
export const documentTypes=['TRADE_CONTRACT','BILL_OF_LADING','CERTIFICATE_OF_ORIGIN','CUSTOMS_DECLARATION'] as const
export type Field={key:string;label:string;kind:'id'|'num'|'text'|'upload'|'docs';optional?:boolean;max:number}
export type CompletionSpec={method:string;label:string;role:Role;verb:'POST'|'PUT';path:string;fields:Field[];category?:'COMMERCIAL_INVOICE'|'DELIVERY_RECEIPT';states?:string[]}
const f=(key:string,label:string,kind:Field['kind'],max:number,optional=false):Field=>({key,label,kind,max,optional})
const k=(key:string,label:string)=>f(key,label,'id',64),n=(key:string,label:string)=>f(key,label,'num',20),t=(key:string,label:string,max=256,optional=false)=>f(key,label,'text',max,optional)
const rev=n('expected_revision','交单预期修订号'),cv=n('contract_version','合同版本'),or=n('expected_order_revision','订单预期修订号'),lr=n('expected_lc_revision','信用证预期修订号'),br=n('expected_bl_revision','提单预期修订号'),sr=n('expected_shipment_revision','运输预期修订号'),reason=t('reason','原因',1024),why={...reason,optional:true}
const draft=[k('lc_id','信用证编号'),n('lc_version','信用证版本'),k('bl_id','提单编号'),n('bl_version','提单版本'),f('documents','单证选择（每行 类型,编号,版本）','docs',1024,true),t('remarks','备注',1024,true),t('invoice_no','商业发票号码',256,true),{...n('issue_date','发票日期（Unix秒）'),optional:true},f('upload_id','发票PDF上传编号','upload',32,true)]
const p='/presentations/:pid',basis=[cv,rev,or,lr,br]
export const completionSpecs:CompletionSpec[]=[
 {method:'CreateLCPresentation',label:'创建交单草稿',role:'EXPORTER',verb:'POST',path:'/presentations',fields:[cv,k('presentation_id','交单编号'),...draft],category:'COMMERCIAL_INVOICE'},
 {method:'UpdateLCPresentationDraft',label:'修改交单草稿',role:'EXPORTER',verb:'PUT',path:p+'/draft',fields:[cv,rev,...draft],category:'COMMERCIAL_INVOICE',states:['DRAFT']},
 {method:'SubmitLCPresentation',label:'正式交单',role:'EXPORTER',verb:'POST',path:p+'/submit',fields:basis,states:['DRAFT']},
 {method:'WithdrawLCPresentation',label:'撤回交单',role:'EXPORTER',verb:'POST',path:p+'/withdraw',fields:[cv,rev,why],states:['DRAFT','PENDING_REVIEW']},
 {method:'RejectLCPresentation',label:'银行拒绝交单',role:'BANK',verb:'POST',path:p+'/reject',fields:[cv,rev,reason],states:['PENDING_REVIEW']},
 {method:'ApproveLCPresentation',label:'银行批准交单并模拟结算',role:'BANK',verb:'POST',path:p+'/approve',fields:[...basis,k('settlement_id','结算凭证编号'),why],states:['PENDING_REVIEW']},
 {method:'DeliverGoods',label:'货物交付并完成订单',role:'CARRIER',verb:'POST',path:'/deliveries',fields:[k('delivery_id','交付编号'),k('event_id','交付事件编号'),k('shipment_id','运输编号'),k('bl_id','提单编号'),k('release_id','海关放行编号'),sr,br,or,n('delivery_time','交付时间（Unix秒）'),t('delivery_place','交付地点'),t('remarks','备注',4096,true),f('upload_id','交付凭证PDF上传编号','upload',32)],category:'DELIVERY_RECEIPT'}]
export function documentSelection(raw:string):Data[]{const a=raw.trim()?raw.trim().split(/\r?\n/).map(line=>{const v=line.split(',').map(x=>x.trim());if(v.length!==3||!documentTypes.includes(v[0] as typeof documentTypes[number]))throw new TypeError('document_type');const version=positive(v[2]!);return {document_type:v[0],document_id:id(v[1]!),document_version:version}}):[];if(a.length>4||new Set(a.map(x=>x.document_type)).size!==a.length)throw new TypeError('documents');return a.sort((a,b)=>String(a.document_type).localeCompare(String(b.document_type)))}
function positive(v:string){const x=int64(v);if(x<1n||x===9223372036854775807n)throw new RangeError('positive int64');return x}
export function completionIntent(s:CompletionSpec,role:Role,order:string,pid:string,values:Record<string,string>,req:string):Intent{
 if(!completionSpecs.includes(s)||role!==s.role)throw new TypeError('role');const body:Data={request_id:id(req)};const inv:Data={};const isDraft=s.category==='COMMERCIAL_INVOICE';
 for(const f of s.fields){const v=(values[f.key]??'').trim();if(v.includes('\0')||new TextEncoder().encode(v).length>f.max||!v&&!f.optional)throw new TypeError(f.key);if(!v&&f.optional&&f.kind!=='docs')continue;let out:unknown=v;if(f.kind==='id')out=id(v);if(f.kind==='num')out=positive(v);if(f.kind==='upload'&&!/^[a-f0-9]{32}$/.test(v))throw new TypeError('upload_id');if(f.kind==='docs')out=documentSelection(v);if(isDraft&&['invoice_no','issue_date','upload_id'].includes(f.key))inv[f.key]=out;else body[f.key]=out}
 if(Object.keys(inv).length){if(Object.keys(inv).length!==3)throw new TypeError('invoice');body.invoice=inv}
 return {method:s.method,verb:s.verb,path:base(order)+s.path.replace(':pid',s.path.includes(':pid')?id(pid):''),businessId:order,body}
}
export const success=(o:Operation)=>['CONFIRMED','RECONCILED_SUCCESS'].includes(operationView(o))&&['RECORDED','NOT_REQUIRED'].includes(o.reference_status??'')
export const terminal=(o:Operation)=>success(o)||['REJECTED','RECONCILED_REJECTED'].includes(operationView(o))
export type CompletionRead={key:string;label:string;path:string;roles:readonly Role[];param?:'cursor'|'start_revision'|'presentation_id'|'file_hash'|'data_hash';pdf?:boolean}
const party:Role[]=['EXPORTER','IMPORTER','BANK'],trade:Role[]=[...party,'CARRIER']
const r=(key:string,label:string,path:string,roles:Role[],param?:CompletionRead['param'],pdf=false):CompletionRead=>({key,label,path,roles,param,pdf})
export const completionReads=[r('list','交单列表','/presentations',party,'cursor'),r('eligibility','正式交单条件','/presentations/eligibility',['EXPORTER'],'presentation_id'),r('detail','交单详情与不可变快照',p,party),r('history','交单历史',p+'/history',party,'start_revision'),r('invoice','发票原件',p+'/invoice/file',party,undefined,true),r('invoiceIntegrity','发票原件完整性',p+'/invoice/integrity',party),r('invoiceHash','发票哈希验证',p+'/verify-invoice-hash',party,'file_hash'),r('settlementEligibility','模拟结算条件',p+'/settlement-eligibility',party),r('settlement','订单结算凭证','/settlements',party),r('settlementDetail','结算凭证详情','/settlements/:sid',party),r('settlementHash','结算凭证哈希验证','/settlements/:sid/verify-hash',party,'data_hash'),r('delivery','订单交付凭证','/deliveries',trade),r('deliveryDetail','交付凭证详情','/deliveries/:did',trade),r('deliveryFile','交付凭证原件','/deliveries/:did/file',trade,undefined,true),r('deliveryIntegrity','交付凭证完整性','/deliveries/:did/integrity',trade),r('deliveryHash','交付凭证数据哈希','/deliveries/:did/verify-hash',trade,'data_hash'),r('deliveryFileHash','交付凭证文件哈希','/deliveries/:did/verify-hash',trade,'file_hash'),r('deliveryEligibility','交付条件','/delivery-eligibility',trade),r('completionEligibility','订单完成条件','/completion-eligibility',trade),r('lifecycle','生命周期与完成记录','/lifecycle',trade),r('fulfillment','综合履约状态','/fulfillment',trade)]
export function completionReadPath(s:CompletionRead,role:Role,order:string,ids:Record<string,string>,value=''){if(!completionReads.includes(s)||!s.roles.includes(role))throw new TypeError('role');const path=base(order)+s.path.replace(/:([a-z]+)/g,(_,k:string)=>id(ids[k]??'')),q=new URLSearchParams();if(s.param==='cursor'){q.set('limit','20');if(value)q.set('cursor',id(value))}else if(s.param==='start_revision'){if(int64(value)<0n)throw new RangeError('revision');q.set('start_revision',value);q.set('limit','20')}else if(s.param==='presentation_id'){if(value)q.set(s.param,id(value))}else if(s.param){if(!/^[a-f0-9]{64}$/.test(value))throw new TypeError('hash');q.set(s.param,value)}return path+(q.size?'?'+q.toString():'')}
export const getCompletion=(order:string,path:string)=>request<Data>(base(order)+path)
