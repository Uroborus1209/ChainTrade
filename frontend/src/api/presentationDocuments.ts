import {id} from './client.ts'
import type {Data} from './business.ts'

// 公共单证接口仅提供贸易合同；专用单证
// 必须使用对应的授权查询接口，不得根据 404 推断单证状态。
const obj=(v:unknown):Data=>{if(!v||typeof v!=='object'||Array.isArray(v))throw new Error('单证响应结构异常');return v as Data}
const check=(ok:boolean,why:string)=>{if(!ok)throw new Error('交单单证依据异常：'+why)}
const key=(v:unknown)=>{if(typeof v!=='string')throw new Error('单证编号缺失');return id(v)}
const ver=(v:unknown)=>{if(typeof v!=='number'||!Number.isSafeInteger(v)||v<1)throw new Error('单证版本异常');return v}
const hash=(v:unknown)=>typeof v==='string'&&/^[a-f0-9]{64}$/.test(v)
export type SelectedDocument={document_type:string;document_id:string;document_version:number;contract_version:number;file_hash:unknown;file_name:unknown;file_uri:unknown;entity_id?:string;entity_version?:number;entity_data_hash?:unknown}
export async function readPresentationDocuments(read:(path:string)=>Promise<Data>,order:string,cv:number,afterDelivery=false):Promise<SelectedDocument[]> {
 const prefix='/api/v1/orders/'+id(order),get=(path:string)=>read(prefix+path)
 const lc=await get('/lc'),terms=obj(lc.effective_version),lm=obj(lc.lc)
 check(lm.order_id===order&&lm.contract_version===cv&&terms.contract_version===cv,'信用证合同绑定')
 const cid=key(terms.contract_document_id),cver=ver(terms.contract_document_version)
 const c=await get('/documents/'+cid),cm=obj(c.document),ce=obj(c.effective)
 check(cm.document_id===cid&&cm.document_type==='TRADE_CONTRACT'&&cm.order_id===order&&cm.contract_version===cv&&cm.effective_version===cver&&ce.document_id===cid&&ce.version===cver&&ce.status==='APPROVED'&&ce.file_hash===terms.contract_document_hash&&c.is_current_contract===true,'合同有效版本')
 const result:SelectedDocument[]=[]
 async function add(type:string,docId:string,docVer:number,e:Data,path:string,entity?:{id:string;version:number}){
  check(hash(e.file_hash)&&typeof e.file_name==='string'&&e.file_name.length>0&&typeof e.file_uri==='string'&&e.file_uri.length>0,type+' 文件元数据')
  const integrity=await get(path+'/integrity');check(integrity.status==='MATCH'&&integrity.expected_hash===e.file_hash&&integrity.actual_hash===e.file_hash,type+' 文件完整性')
  const row:SelectedDocument={document_type:type,document_id:docId,document_version:docVer,contract_version:cv,file_hash:e.file_hash,file_name:e.file_name,file_uri:e.file_uri}
  if(entity){check(hash(e.data_hash),type+' 数据哈希');row.entity_id=entity.id;row.entity_version=entity.version;row.entity_data_hash=e.data_hash}
  result.push(row)
 }
 await add('TRADE_CONTRACT',cid,cver,ce,'/documents/'+cid+'/versions/'+cver)
 const b=await get('/bl'),bm=obj(b.bl),be=obj(b.effective_version),bid=key(bm.bl_id),bv=ver(bm.version),bd=key(bm.document_id),bdv=ver(be.document_version)
 check(bm.order_id===order&&bm.contract_version===cv&&be.order_id===order&&be.contract_version===cv&&be.bl_id===bid&&be.version===bv&&be.document_id===bd&&bm.confirmation_status==='ACCEPTED'&&b.is_current_contract===true&&bm.lc_id===lm.lc_id&&bm.lc_version===lm.version&&bm.status===(afterDelivery?'DELIVERED':'ISSUED'),'提单有效版本')
 await add('BILL_OF_LADING',bd,bdv,be,'/bl/'+bid+'/versions/'+bv,{id:bid,version:bv})
 const o=await get('/origins'),om=obj(o.certificate),oe=obj(o.effective_version),oid=key(om.origin_id),ov=ver(om.version),od=key(om.document_id),odv=ver(oe.document_version)
 check(om.order_id===order&&om.contract_version===cv&&oe.order_id===order&&oe.contract_version===cv&&oe.origin_id===oid&&oe.version===ov&&oe.document_id===od&&om.status==='ISSUED'&&o.is_current_contract===true,'原产地证有效版本')
 await add('CERTIFICATE_OF_ORIGIN',od,odv,oe,'/origins/'+oid+'/versions/'+ov,{id:oid,version:ov})
 const d=await get('/customs'),dm=obj(d.declaration),de=obj(d.effective_version),did=key(dm.declaration_id),dv=ver(dm.version),dd=key(dm.document_id),ddv=ver(de.document_version),br=obj(de.bl_ref)
 check(dm.order_id===order&&dm.contract_version===cv&&de.order_id===order&&de.contract_version===cv&&de.declaration_id===did&&de.version===dv&&de.document_id===dd&&['APPROVED','RELEASED'].includes(String(dm.status))&&d.is_current_bl_version===true&&br.id===bid&&br.version===bv&&br.data_hash===be.data_hash,'报关单有效版本及提单绑定')
 await add('CUSTOMS_DECLARATION',dd,ddv,de,'/customs/'+did+'/versions/'+dv,{id:did,version:dv})
 check(new Set(result.map(x=>x.document_id)).size===4,'重复单证编号')
 return result
}
