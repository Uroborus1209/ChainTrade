import {ref,shallowRef,onUnmounted} from 'vue'
import type {Page} from '../api/business.ts'
import {message} from '../utils/display.ts'
export function usePage<T>(fetchPage:(cursor:string)=>Promise<Page<T>>){
 const rows=shallowRef<T[]>([]),busy=ref(false),error=ref(''),cursor=ref(''),next=ref(''),more=ref(false),back=ref<string[]>([]);let serial=0
 async function load(target='',previous:string[]=[]){const n=++serial;busy.value=true;error.value='';try{const p=await fetchPage(target);if(n!==serial)return;if(!Array.isArray(p.items)||typeof p.has_more!=='boolean'||typeof p.next_cursor!=='string'||(p.has_more&&(!p.next_cursor||p.next_cursor===target)))throw new Error('invalid page');rows.value=p.items;cursor.value=target;next.value=p.next_cursor;more.value=p.has_more;back.value=previous}catch(e){if(n===serial){error.value=message(e);rows.value=[];more.value=false;next.value='';cursor.value='';back.value=[]}}finally{if(n===serial)busy.value=false}}
 function forward(){if(!busy.value&&more.value)void load(next.value,[...back.value,cursor.value])}
 function previous(){if(!busy.value&&back.value.length)void load(back.value.at(-1)!,back.value.slice(0,-1))}
 onUnmounted(()=>{serial++});return {rows,busy,error,back,more,load,forward,previous}
}
