import {id,request,ApiError} from './client.ts'
import type {Data,Page} from './business.ts'
import type {Role} from './auth.ts'
import type {Intent} from './orderWrites.ts'
import {int64} from '../utils/integers.ts'
export type FinanceField={key:string;label:string;kind:'id'|'integer'|'text'|'upload'|'list'|'documents'|'freight';optional?:boolean;max?:number;source?:string}
export type FinanceSpec={method:string;label:string;verb:'POST'|'PUT';path:string;roles:Role[];fields:FinanceField[];target:'application'|'lc'|'bl'|'newLC'|'newBL';category?:'LETTER_OF_CREDIT'|'BILL_OF_LADING'}
const f=(key:string,label:string,kind:FinanceField['kind']='text',optional=false,max=256,source?:string):FinanceField=>({key,label,kind,optional,max,source})
const k=(key:string,label:string)=>f(key,label,'id',false,64)
const n=(key:string,label:string,source?:string)=>f(key,label,'integer',false,20,source)
const rev=n('expected_revision','预期修订号','target'),orderRev=n('expected_order_revision','订单预期修订号','order'),contract=n('contract_version','关联合同版本','contract'),ar=n('expected_application_revision','申请预期修订号','pending'),amr=n('expected_amendment_revision','变更预期修订号','pending')
const reason=f('reason','原因','text',false,1024),optionalReason={...reason,optional:true},up=f('upload_id','PDF上传编号','upload',false,32)
export const requiredDocs=['TRADE_CONTRACT','COMMERCIAL_INVOICE','BILL_OF_LADING','CERTIFICATE_OF_ORIGIN','CUSTOMS_DECLARATION']
const terms=[n('expiry_at','到期时间（Unix秒）'),n('latest_shipment_at','最迟装运（Unix秒）'),n('presentation_days','交单期限（天）'),f('required_documents','必需单证','documents'),f('additional_terms','附加条款','text',true,4096)]
const transport=[f('vessel_name','船名','text',false,128),f('voyage_no','航次','text',false,64),f('port_of_loading','装运港','text',false,128),f('port_of_discharge','卸货港','text',false,128),f('place_of_issue','签发地点','text',false,128),f('package_type','包装类型','text',false,64),f('shipping_marks','唛头','text',true,512),f('freight_term','运费条款','freight'),f('remarks','备注','text',true,2048),n('on_board_date','装船时间（Unix秒）'),n('package_count','包装件数'),n('gross_weight_gram','毛重（克）'),n('measurement_cm3','体积（立方厘米）'),f('container_numbers','集装箱编号（每行一个）','list',true,6600),f('seal_numbers','封条编号（每行一个）','list',true,6600),up]
const I:Role[]=['IMPORTER'],E:Role[]=['EXPORTER'],B:Role[]=['BANK'],C:Role[]=['CARRIER'],EB:Role[]=['EXPORTER','BANK'],BI:Role[]=['BANK','IMPORTER']
const A='/lc-applications/:aid', L='/lc/:lcid', M=L+'/amendments/:amid', D='/bl/:bid', N=D+'/amendments/:amid', T=D+'/transfers/:tid', S=D+'/surrenders/:sid'
const spec=(method:string,label:string,path:string,roles:Role[],target:FinanceSpec['target'],fields:FinanceField[],category?:FinanceSpec['category'],verb:FinanceSpec['verb']='POST'):FinanceSpec=>({method,label,path,roles,target,fields,category,verb})
export const financeSpecs:FinanceSpec[]=[
 spec('CreateLCApplication','创建信用证申请','/lc-applications',I,'newLC',[k('application_id','申请编号'),contract,...terms]),
 spec('UpdateLCApplicationDraft','修改信用证草稿',A+'/draft',I,'application',[rev,...terms],undefined,'PUT'),
 spec('SubmitLCApplication','提交信用证申请',A+'/submit',I,'application',[rev]),
 spec('WithdrawLCApplication','撤回信用证申请',A+'/withdraw',I,'application',[rev,reason]),
 spec('RejectLCApplication','拒绝信用证申请',A+'/reject',B,'application',[rev,reason]),
 spec('ApproveLCApplication','批准并开立信用证',A+'/approve',B,'application',[k('lc_id','信用证编号'),n('expected_application_revision','申请预期修订号','target'),orderRev,up,optionalReason],'LETTER_OF_CREDIT'),
 spec('AcceptLC','接受信用证',L+'/accept',E,'lc',[rev,optionalReason]),
 spec('ObjectLC','信用证异议',L+'/object',E,'lc',[rev,reason]),
 spec('ProposeLCAmendment','提出信用证变更',L+'/amendments',I,'lc',[k('amendment_id','变更编号'),rev,...terms,reason]),
 spec('ApproveLCAmendment','银行批准信用证变更',M+'/approve',B,'lc',[rev,amr,up,optionalReason],'LETTER_OF_CREDIT'),
 spec('RejectLCAmendment','银行拒绝信用证变更',M+'/reject',B,'lc',[rev,amr,reason]),
 spec('AcceptLCAmendment','受益人接受信用证变更',M+'/accept',E,'lc',[rev,amr,optionalReason]),
 spec('RejectLCAmendmentByBeneficiary','受益人拒绝信用证变更',M+'/beneficiary-reject',E,'lc',[rev,amr,reason]),
 spec('CreateBLDraft','创建提单草稿','/bl-drafts',C,'newBL',[k('bl_id','提单编号'),contract,...transport],'BILL_OF_LADING'),
 spec('UpdateBLDraft','修改提单草稿',D+'/draft',C,'bl',[rev,...transport],'BILL_OF_LADING','PUT'),
 spec('WithdrawBLDraft','撤回提单草稿',D+'/withdraw',C,'bl',[rev,reason]),
 spec('IssueBL','正式签发提单',D+'/issue',C,'bl',[k('document_id','提单单证编号'),rev,orderRev,n('expected_lc_revision','经贸易方确认的信用证修订号')]),
 spec('AcceptBL','接受提单',D+'/accept',E,'bl',[rev,optionalReason]),
 spec('ObjectBL','提单异议',D+'/object',E,'bl',[rev,reason]),
 spec('ProposeBLAmendment','提出提单变更',D+'/amendments',C,'bl',[k('amendment_id','变更编号'),rev,...transport,reason],'BILL_OF_LADING'),
 spec('ApproveBLAmendment','批准提单变更',N+'/approve',E,'bl',[rev,ar,optionalReason]),
 spec('RejectBLAmendment','拒绝提单变更',N+'/reject',E,'bl',[rev,ar,reason]),
 spec('ProposeBLTransfer','发起提单转让',D+'/transfers',EB,'bl',[k('transfer_id','转让编号'),k('to_holder_id','接收人身份'),rev,optionalReason]),
 spec('AcceptBLTransfer','接受提单转让',T+'/accept',BI,'bl',[rev,ar,optionalReason]),
 spec('RejectBLTransfer','拒绝提单转让',T+'/reject',BI,'bl',[rev,ar,reason]),
 spec('WithdrawBLTransfer','撤回提单转让',T+'/withdraw',EB,'bl',[rev,ar,reason]),
 spec('RequestBLSurrender','申请提单交回',D+'/surrenders',I,'bl',[k('surrender_id','交回申请编号'),rev,optionalReason]),
 spec('ApproveBLSurrender','批准提单交回',S+'/approve',C,'bl',[rev,ar,optionalReason]),
 spec('RejectBLSurrender','拒绝提单交回',S+'/reject',C,'bl',[rev,ar,reason]),
 spec('WithdrawBLSurrender','撤回提单交回',S+'/withdraw',I,'bl',[rev,ar,reason])]
export function financeIntent(s:FinanceSpec,role:Role,order:string,ids:Record<string,string>,values:Record<string,string>,requestId:string):Intent{
 if(financeSpecs.find(x=>x.method===s.method)!==s||!s.roles.includes(role))throw new TypeError('invalid operation')
 const body:Data={request_id:id(requestId)};for(const x of s.fields){const v=(values[x.key]??'').trim();if((!x.optional&&!v)||v.includes('\0')||new TextEncoder().encode(v).length>(x.max??256))throw new TypeError(x.key);let b:unknown=v;
 if(x.kind==='integer'){const z=int64(v);if(z<0n||(z===0n&&x.key!=='measurement_cm3'))throw new RangeError(x.key);b=z}
 else if(x.kind==='id')b=id(v);else if(x.kind==='upload'&&!/^[a-f0-9]{32}$/.test(v))throw new TypeError(x.key);else if(x.kind==='freight'&&!['PREPAID','COLLECT'].includes(v))throw new TypeError(x.key);else if(x.kind==='list'||x.kind==='documents'){const a=v?v.split(/\r?\n/).map(z=>z.trim()):[];if(a.length>(x.kind==='list'?100:5)||new Set(a).size!==a.length||a.some(z=>!z||new TextEncoder().encode(z).length>64)||(x.kind==='documents'&&(!a.length||a.some(z=>!requiredDocs.includes(z)))))throw new TypeError(x.key);b=a}body[x.key]=b}
 if(typeof body.expiry_at==='bigint'&&typeof body.latest_shipment_at==='bigint'&&(body.expiry_at<body.latest_shipment_at||(body.presentation_days as bigint)>365n))throw new RangeError('LC dates');if(Array.isArray(body.seal_numbers)&&body.seal_numbers.length&&body.seal_numbers.length!==(body.container_numbers as string[]).length)throw new TypeError('seal_numbers')
 const path='/api/v1/orders/'+id(order)+s.path.replace(/:([a-z]+)/g,(_,p:string)=>id(ids[p]??''));return {path,verb:s.verb,body,method:s.method,businessId:order}
}
const base=(o:string)=>'/api/v1/orders/'+id(o)
async function optional(p:string){try{return await request<Data>(p)}catch(e){if(e instanceof ApiError&&e.status===404&&['ERR_LC_NOT_FOUND','ERR_BL_NOT_FOUND'].includes(e.code))return null;throw e}}
async function list(p:string){const out:Data[]=[];let c='';for(let i=0;i<100;i++){const q=await request<Page<Data>>(p+'?limit=20'+(c?'&cursor='+id(c):''));out.push(...q.items);if(!q.has_more)return out;if(!q.next_cursor||q.next_cursor===c)throw new Error('invalid cursor');c=q.next_cursor}throw new Error('page limit')}
export const financeRead={lc:(o:string)=>optional(base(o)+'/lc'),bl:(o:string)=>optional(base(o)+'/bl'),applications:(o:string)=>list(base(o)+'/lc-applications'),drafts:(o:string)=>list(base(o)+'/bl-drafts'),application:(o:string,a:string)=>request<Data>(base(o)+'/lc-applications/'+id(a)),blDetail:(o:string,b:string)=>request<Data>(base(o)+'/bl/'+id(b)),amendment:(o:string,l:string,a:string)=>request<Data>(base(o)+'/lc/'+id(l)+'/amendments/'+id(a)),history:(o:string,kind:'lc'|'bl'|'lc-applications',key:string,which:'history'|'versions',start:string)=>request<Data>(base(o)+'/'+kind+'/'+id(key)+'/'+which+'?limit=20&'+(which==='history'?'start_revision':'start_version')+'='+String(int64(start))),related:(o:string,kind:'lc'|'bl',key:string,which:'amendments'|'transfers'|'surrenders')=>list(base(o)+'/'+kind+'/'+id(key)+'/'+which),file:(o:string,kind:'lc'|'bl',key:string,v:string,integrity:boolean)=>request<Data|Blob>(base(o)+'/'+kind+'/'+id(key)+'/versions/'+id(v)+'/'+(integrity?'integrity':'file'),{pdf:!integrity})}
