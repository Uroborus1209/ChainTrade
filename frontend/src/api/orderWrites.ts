import {id,request,ApiError,record} from './client.ts'
import type {Data,Operation} from './business.ts'
import {int64} from '../utils/integers.ts'
import type {Role} from './auth.ts'
export type Field={key:string;label:string;kind:'text'|'id'|'integer'|'upload'|'currency'|'term';max?:number;optional?:boolean}
const field=(key:string,label:string,kind:Field['kind']='text',max=256,optional=false):Field=>({key,label,kind,max,optional})
const key=(k:string,l:string)=>field(k,l,'id',64)
const rev=field('expected_revision','预期修订号','integer'), ver=field('expected_version','预期正式版本','integer'), reason=field('reason','原因','text',1024), review=field('review_reason','审核意见','text',1024,true), upload=field('upload_id','合同PDF上传编号','upload')
export const contractFields=[field('goods_name','商品名称'),field('goods_desc','商品描述','text',4096,true),field('quantity','数量','integer'),field('quantity_unit','数量单位','text',32),field('amount','金额（最小货币单位）','integer'),field('currency','币种','currency'),field('departure_port','装运港'),field('destination_port','卸货港'),field('trade_term','贸易术语','term'),upload]
type Spec={method:string;label:string;verb:'POST'|'PUT';path:string;roles:Role[];fields:Field[];states:string[];doc?:boolean;related?:string;nested?:boolean}
const E:Role[]=['EXPORTER'], I:Role[]=['IMPORTER'], B:Role[]=['EXPORTER','IMPORTER']
export const specs:Spec[]=[
 {method:'CreateTradeOrder',label:'创建贸易订单',verb:'POST',path:'',roles:E,fields:[key('order_id','订单编号'),key('contract_no','合同编号'),key('importer_id','进口商身份'),key('carrier_id','承运人身份'),key('bank_id','银行身份'),...contractFields],states:[]},
 {method:'UpdateDraftOrder',label:'修改订单草稿',verb:'PUT',path:'/:id/draft',roles:E,fields:[rev,...contractFields],states:['DRAFT']},
 {method:'SubmitTradeOrder',label:'提交订单',verb:'POST',path:'/:id/submit',roles:E,fields:[rev],states:['DRAFT']},
 {method:'SendOrderForConfirmation',label:'发送确认申请',verb:'POST',path:'/:id/send-confirmation',roles:E,fields:[rev],states:['SUBMITTED']},
 {method:'ConfirmTradeOrder',label:'确认订单',verb:'POST',path:'/:id/confirm',roles:I,fields:[rev,ver],states:['PENDING_CONFIRMATION']},
 {method:'RejectTradeOrder',label:'拒绝订单',verb:'POST',path:'/:id/reject',roles:I,fields:[rev,ver,reason],states:['PENDING_CONFIRMATION']},
 {method:'ProposeOrderAmendment',label:'提出订单变更',verb:'POST',path:'/:id/amendments',roles:I,fields:[rev,ver,key('amendment_id','变更申请编号'),reason,...contractFields],states:['CONFIRMED'],nested:true},
 {method:'ApproveOrderAmendment',label:'批准订单变更',verb:'POST',path:'/:id/amendments/:related/approve',roles:E,fields:[rev,ver,review],states:['CONFIRMED'],related:'amendment_id'},
 {method:'RejectOrderAmendment',label:'拒绝订单变更',verb:'POST',path:'/:id/amendments/:related/reject',roles:E,fields:[rev,ver,{...review,optional:false}],states:['CONFIRMED'],related:'amendment_id'},
 {method:'CancelDraftOrder',label:'取消订单草稿',verb:'POST',path:'/:id/cancel-draft',roles:E,fields:[rev,reason],states:['DRAFT']},
 {method:'ProposeOrderCancellation',label:'提出取消申请',verb:'POST',path:'/:id/cancellations',roles:B,fields:[rev,ver,key('cancellation_id','取消申请编号'),reason],states:['CONFIRMED']},
 {method:'ApproveOrderCancellation',label:'批准取消申请',verb:'POST',path:'/:id/cancellations/:related/approve',roles:B,fields:[rev,ver,review],states:['CONFIRMED'],related:'cancellation_id'},
 {method:'RejectOrderCancellation',label:'拒绝取消申请',verb:'POST',path:'/:id/cancellations/:related/reject',roles:B,fields:[rev,ver,{...review,optional:false}],states:['CONFIRMED'],related:'cancellation_id'},
 {method:'CreateDocument',label:'创建合同单证',verb:'POST',path:'/:id/documents',roles:E,fields:[key('document_id','单证编号'),field('contract_version','关联合同版本','integer')],states:['CONFIRMED'],doc:true},
 {method:'UpdateDocumentDraft',label:'修改单证草稿',verb:'PUT',path:'/:id/documents/:related/draft',roles:E,fields:[rev,upload],states:['DRAFT'],doc:true,related:'document_id'},
 {method:'SubmitDocument',label:'提交单证审核',verb:'POST',path:'/:id/documents/:related/submit',roles:E,fields:[rev],states:['DRAFT'],doc:true,related:'document_id'},
 {method:'CreateDocumentVersion',label:'创建单证候选版本',verb:'POST',path:'/:id/documents/:related/versions',roles:E,fields:[rev,upload],states:['APPROVED','REJECTED'],doc:true,related:'document_id'},
 {method:'ApproveDocument',label:'批准合同单证',verb:'POST',path:'/:id/documents/:related/approve',roles:I,fields:[rev,{...reason,optional:true}],states:['PENDING_REVIEW'],doc:true,related:'document_id'},
 {method:'RejectDocument',label:'拒绝合同单证',verb:'POST',path:'/:id/documents/:related/reject',roles:I,fields:[rev,reason],states:['PENDING_REVIEW'],doc:true,related:'document_id'}]
export const terms=['EXW','FCA','CPT','CIP','DAP','DPU','DDP','FAS','FOB','CFR','CIF']
export function buildIntent(method:string,role:Role,order:string,related:string,values:Record<string,string>,requestId:string){const s=specs.find(x=>x.method===method);if(!s||!s.roles.includes(role))throw new TypeError('invalid operation');const body:Data={request_id:id(requestId)},nested:Data={};for(const f of s.fields){const v=values[f.key]??'';if((!f.optional&&!v.trim())||v.includes('\0')||[...v].length>(f.max??256))throw new TypeError(f.key);let result:unknown=v;if(f.kind==='integer'){result=int64(v);if((result as bigint)<=0n)throw new RangeError(f.key)}else if(f.kind==='id')result=id(v);else if(f.kind==='upload'&&!/^[0-9a-f]{32}$/.test(v))throw new TypeError(f.key);else if(f.kind==='currency'&&!/^[A-Z]{3}$/.test(v))throw new TypeError(f.key);else if(f.kind==='term'&&!terms.includes(v))throw new TypeError(f.key);if(s.nested&&contractFields.some(x=>x.key===f.key))nested[f.key]=result;else body[f.key]=result}if(s.nested)body.new_order_data=nested;let path='/api/v1/orders'+s.path;if(s.path.includes(':id'))path=path.replace(':id',id(order));if(s.related)path=path.replace(':related',id(related));return {path,verb:s.verb,body,method:s.method,businessId:s.method==='CreateTradeOrder'?String(body.order_id):order}}
export type Intent=ReturnType<typeof buildIntent>
export async function executeIntent(i:Intent,identity:string):Promise<Operation>{let o:Operation;try{o=await request<Operation>(i.path,{method:i.verb,body:i.body})}catch(e){if(!(e instanceof ApiError&&e.status===409))throw e;o=record(e.detail) as Operation;if(o.outcome!=='REJECTED')throw e}if(o.identity_id!==identity||o.method!==i.method||o.business_id!==i.businessId||o.request_id!==i.body.request_id||!o.operation_id||!o.status)throw new Error('operation evidence mismatch');return o}
const base=(order:string)=>'/api/v1/orders/'+id(order)
export const manageApi={documents:(o:string,cursor='')=>request<{items:Data[];has_more:boolean;next_cursor:string}>(base(o)+'/documents?limit=20'+(cursor?'&cursor='+id(cursor):'')),document:(o:string,d:string)=>request<Data>(base(o)+'/documents/'+id(d)),pending:(o:string,k:'amendments'|'cancellations')=>request<Data|null>(base(o)+'/'+k+'/pending'),history:(o:string,d:string,kind:'history'|'versions',start:string)=>request<Data>(base(o)+(d?'/documents/'+id(d):'')+'/'+kind+'?limit=20&'+(kind==='history'?(d?'start_revision':'start_sequence'):'start_version')+'='+String(int64(start))),file:(o:string,d:string,v:string,integrity:boolean)=>request<Data|Blob>(base(o)+(d?'/documents/'+id(d):'')+'/versions/'+id(v)+'/'+(integrity?'integrity':'file'),{pdf:!integrity})}
