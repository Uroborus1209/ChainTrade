import {id,request,ApiError} from './client.ts'
import type {Data,categories} from './business.ts'
import type {Role} from './auth.ts'
import type {Intent} from './orderWrites.ts'
import {int64} from '../utils/integers.ts'
export type Field={key:string;label:string;kind:'id'|'number'|'text'|'scope'|'upload'|'hs';optional?:boolean;max:number;min?:number}
export type Spec={method:string;label:string;role:Role;path:string;verb:'POST'|'PUT';fields:Field[];category?:typeof categories[number];check?:string;states?:string[]}
const text=(key:string,label:string,max=256,optional=false):Field=>({key,label,kind:'text',max,optional})
const key=(key:string,label:string):Field=>({key,label,kind:'id',max:64})
const num=(key:string,label:string,min=1):Field=>({key,label,kind:'number',max:20,min})
const up:Field={key:'upload_id',label:'PDF上传编号',kind:'upload',max:32}
const reason=text('reason','原因',1024),why={...reason,optional:true},rev=num('expected_revision','预期修订号'),bl=num('expected_bl_revision','提单预期修订号'),sr=num('expected_shipment_revision','运输预期修订号'),cv=num('contract_version','合同版本'),bv=num('base_version','基础版本',0),scope:Field={key:'scope',label:'授权范围',kind:'scope',max:32},who=key('identity_id','监管身份'),event=key('event_id','事件编号'),sid=key('shipment_id','运输编号'),loc=text('location','地点'),time=num('event_time','事件时间（Unix秒）'),desc=text('description','说明',4096,true),optionalUp={...up,optional:true},ins=key('inspector_id','检验机构身份'),app=key('application_id','申请编号'),doc=key('document_id','正式单证编号'),orgFields=[text('origin_country','原产国'),text('origin_criterion','原产标准',1024),text('origin_statement','原产声明',4096,true)],cusFields=[num('bl_version','提单版本'),text('origin_country','原产国'),{key:'hs_code',label:'HS编码',kind:'hs',max:10} as Field,text('declaration_place','报关地点'),text('declaration_remarks','报关说明',4096,true),up],report=[rev,bl,key('report_id','报告编号'),text('inspection_place','检验地点'),num('inspection_time','检验时间（Unix秒）'),num('inspected_quantity','检验数量',0),text('findings','检验结论',1024,true),up]
const S='/shipments/:sid',I='/inspections/:iid',O='/origin-applications/:aid',C='/customs-applications/:aid',G='/regulatory/bl/grants',T='/regulatory/trade/grants'
const spec=(method:string,label:string,role:Role,path:string,fields:Field[],category?:Spec['category'],check?:string,states?:string[],verb:Spec['verb']='POST'):Spec=>({method,label,role,path,fields,category,check,states,verb})
export const logisticsSpecs:Spec[]=[
 spec('GrantBLRegulatoryAccess','授予提单监管权限','ADMIN',G,[who,num('expected_revision','授权预期修订号',0),why]),
 spec('RevokeBLRegulatoryAccess','撤销提单监管权限','ADMIN',G+'/:identity/revoke',[rev,reason],undefined,G+'/:identity',['ACTIVE']),
 spec('GrantTradeRegulatoryAccess','授予贸易监管权限','ADMIN',T,[who,scope,num('expected_revision','授权预期修订号',0),why]),
 spec('RevokeTradeRegulatoryAccess','撤销贸易监管权限','ADMIN',T+'/:identity/:scope/revoke',[rev,reason],undefined,T+'/:identity/:scope',['ACTIVE']),
 spec('CreateShipment','建立运输记录','CARRIER','/shipments',[sid,key('bl_id','提单编号'),event,bl]),
 spec('RecordDeparture','记录离港','CARRIER',S+'/departure',[event,rev,bl,time,loc,desc,optionalUp],'SHIPMENT_EVIDENCE',S,['ON_BOARD']),
 spec('RecordTransitEvent','记录在途事件','CARRIER',S+'/transit-events',[event,rev,bl,time,loc,desc,optionalUp],'SHIPMENT_EVIDENCE',S,['DEPARTED','IN_TRANSIT']),
 spec('RecordArrival','记录到港','CARRIER',S+'/arrival',[event,rev,bl,time,loc,desc,optionalUp],'SHIPMENT_EVIDENCE',S,['DEPARTED','IN_TRANSIT']),
 spec('RecordShipmentRemark','记录运输备注','CARRIER',S+'/remarks',[event,rev,time,{...desc,optional:false},optionalUp],'SHIPMENT_EVIDENCE',S,['ON_BOARD','DEPARTED','IN_TRANSIT','ARRIVED']),
 spec('RequestInspection','申请检验','IMPORTER','/inspections',[key('inspection_id','检验编号'),sid,ins,sr,why]),
 spec('WithdrawInspection','撤回检验','IMPORTER',I+'/withdraw',[rev,reason],undefined,I,['PENDING']),
 spec('ApproveInspection','检验通过','INSPECTOR',I+'/approve',report,'INSPECTION_REPORT',I,['PENDING']),
 spec('RejectInspection','检验不通过','INSPECTOR',I+'/reject',report.map(f=>f.key==='findings'?{...f,optional:false}:f),'INSPECTION_REPORT',I,['PENDING']),
 spec('CreateOriginApplication','创建原产地证申请','EXPORTER','/origin-applications',[app,key('origin_id','原产地证编号'),ins,cv,bv,...orgFields,why]),
 spec('UpdateOriginApplicationDraft','修改原产地证草稿','EXPORTER',O+'/draft',[rev,...orgFields],undefined,O,['DRAFT'],'PUT'),
 spec('SubmitOriginApplication','提交原产地证申请','EXPORTER',O+'/submit',[rev],undefined,O,['DRAFT']),
 spec('WithdrawOriginApplication','撤回原产地证申请','EXPORTER',O+'/withdraw',[rev,reason],undefined,O,['DRAFT','PENDING_REVIEW']),
 spec('ApproveOriginApplication','批准并签发原产地证','INSPECTOR',O+'/approve',[rev,num('expected_origin_revision','证书预期修订号',0),doc,why,up],'CERTIFICATE_OF_ORIGIN',O,['PENDING_REVIEW']),
 spec('RejectOriginApplication','拒绝原产地证申请','INSPECTOR',O+'/reject',[rev,reason],undefined,O,['PENDING_REVIEW']),
 spec('CreateCustomsApplication','创建报关申请','IMPORTER','/customs-applications',[app,key('declaration_id','报关单编号'),key('customs_id','海关身份'),cv,bv,...cusFields,why],'CUSTOMS_DECLARATION'),
 spec('UpdateCustomsApplicationDraft','修改报关草稿','IMPORTER',C+'/draft',[rev,...cusFields],'CUSTOMS_DECLARATION',C,['DRAFT'],'PUT'),
 spec('SubmitCustomsApplication','提交报关申请','IMPORTER',C+'/submit',[rev,bl],undefined,C,['DRAFT']),
 spec('WithdrawCustomsApplication','撤回报关申请','IMPORTER',C+'/withdraw',[rev,reason],undefined,C,['DRAFT','PENDING_REVIEW']),
 spec('ApproveCustomsApplication','批准报关申请','CUSTOMS',C+'/approve',[rev,bl,num('expected_customs_revision','报关单预期修订号',0),doc,why],undefined,C,['PENDING_REVIEW']),
 spec('RejectCustomsApplication','拒绝报关申请','CUSTOMS',C+'/reject',[rev,reason],undefined,C,['PENDING_REVIEW']),
 spec('ReleaseCustoms','海关放行','CUSTOMS','/customs/:cid/release',[key('release_id','放行编号'),num('expected_order_revision','订单预期修订号'),sr,bl,num('expected_origin_revision','原产地证预期修订号'),num('expected_customs_revision','报关单预期修订号'),text('release_place','放行地点'),why],undefined,'/customs/:cid',['APPROVED'])]
export const scopes=['CARGO_INSPECTION','ORIGIN_CERTIFICATION','CUSTOMS_REVIEW','CUSTOMS_RELEASE']
export const base=(order:string)=>'/api/v1/orders/'+id(order)
export function pathOf(path:string,ids:Record<string,string>){return path.replace(/:([a-z]+)/g,(_,k:string)=>{const v=ids[k]??'';if(k==='scope'&&!scopes.includes(v))throw new TypeError('scope');return id(v)})}
export function logisticsIntent(s:Spec,role:Role,order:string,ids:Record<string,string>,values:Record<string,string>,req:string):Intent{
 if(!logisticsSpecs.includes(s)||s.role!==role)throw new TypeError('role')
 const body:Data={request_id:id(req)}
 for(const f of s.fields){const v=(values[f.key]??'').trim();if(!v&&f.optional)continue;if(!v||v.includes('\0')||new TextEncoder().encode(v).length>f.max)throw new TypeError(f.key);let out:unknown=v;if(f.kind==='number'){const n=int64(v);if(n<BigInt(f.min??1)||(f.key.startsWith('expected_')&&n===9223372036854775807n)||(s.role==='CARRIER'&&f.key==='expected_revision'&&n>=9223372036854775806n))throw new RangeError(f.key);out=n}else if(f.kind==='id')out=id(v);else if(f.kind==='scope'&&!scopes.includes(v))throw new TypeError(f.key);else if(f.kind==='upload'&&!/^[a-f0-9]{32}$/.test(v))throw new TypeError(f.key);else if(f.kind==='hs'&&!/^\d{6,10}$/.test(v))throw new TypeError(f.key);body[f.key]=out}
 if(s.method==='GrantTradeRegulatoryAccess'&&!(String(body.identity_id).length))throw new TypeError('identity')
 return {method:s.method,verb:s.verb,path:base(order)+pathOf(s.path,ids),body,businessId:order}
}
export function entity(v:Data):Data {for(const k of ['application','declaration','certificate','shipment']){const x=v[k];if(x&&typeof x==='object'&&!Array.isArray(x))return x as Data}return v}
// 监管申报可能不返回状态和修订号；
// 不得仅凭证书或版本存在推断已批准。
export function releaseState(v:Data):string|undefined {
 const t=entity(v), found=[t.status,t.declaration_status,t.customs_status].filter(x=>x!==undefined&&x!==null&&x!=='');
 if(found.some(x=>typeof x!=='string')||new Set(found).size>1)throw new Error('报关状态字段不一致');
 if(t.is_released===true||typeof t.release_id==='string'&&t.release_id!=='')return 'RELEASED';
 return found[0] as string|undefined
}
export function verifyTarget(s:Spec,v:Data,values:Record<string,string>,identity:string,confirmedRedacted=false,expectedID?:string){
 const t=entity(v);
 if(s.method==='ReleaseCustoms'){
  if(expectedID!==undefined&&String(t.declaration_id??'')!==expectedID)throw new Error('报关单编号不一致');
  const state=releaseState(v);
  if(state!==undefined&&state!=='APPROVED')throw new Error('报关单不是已批准状态');
  if(state===undefined&&!confirmedRedacted)throw new Error('监管摘要不含当前状态，请先确认贸易方提供的已批准状态及修订号');
  if(t.revision!==undefined&&String(t.revision)!==values.expected_customs_revision)throw new Error('报关单修订号已变化');
 }else if(s.states&&!s.states.includes(String(t.status)))throw new Error('业务状态已变化');
 if(values.expected_revision!==undefined&&String(t.revision)!==values.expected_revision)throw new Error('预期修订号已变化');
 if(s.role==='INSPECTOR'&&t.inspector_id!==undefined&&t.inspector_id!==identity||s.role==='CUSTOMS'&&t.customs_id!==undefined&&t.customs_id!==identity)throw new Error('非本人任务')
}
export const readTarget=(order:string,path:string,ids:Record<string,string>)=>request<Data>(base(order)+pathOf(path,ids))

export async function verifyGrant(s:Spec,order:string,values:Record<string,string>){if(!['GrantBLRegulatoryAccess','GrantTradeRegulatoryAccess'].includes(s.method))return;const trade=s.method==='GrantTradeRegulatoryAccess',identity=id(values.identity_id??''),sc=values.scope??'';if(trade&&!scopes.includes(sc))throw new TypeError('scope');const path=trade?T+'/'+identity+'/'+sc:G+'/'+identity;let v:Data;try{v=await request<Data>(base(order)+path)}catch(e){if(e instanceof ApiError&&e.status===403&&e.code===(trade?'ERR_TRADE_REGULATORY_ACCESS_REQUIRED':'ERR_BL_REGULATORY_ACCESS_REQUIRED')&&values.expected_revision==='0')return;throw e}if(v.status!=='REVOKED'||String(v.revision)!==values.expected_revision)throw new Error('授权状态或修订号已变化')}
