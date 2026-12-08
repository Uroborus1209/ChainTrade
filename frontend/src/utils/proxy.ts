// 仅用于本地 Vite 开发服务；不得改写未经校验的 Origin。
export const FRONT_HOST='127.0.0.1:5173', FRONT_ORIGIN='http://'+FRONT_HOST
export const BACK_HOST='127.0.0.1:8080', BACK_ORIGIN='http://'+BACK_HOST
export function proxyAllowed(method:string, rawHeaders:readonly string[]):boolean{
 const vals=(name:string)=>{const found:string[]=[];for(let i=0;i<rawHeaders.length;i+=2)if(rawHeaders[i]?.toLowerCase()===name)found.push(rawHeaders[i+1]??'');return found}
 const host=vals('host'),origin=vals('origin'),site=vals('sec-fetch-site');const safe=method==='GET'||method==='HEAD'
 return ['GET','HEAD','POST','PUT'].includes(method)&&host.length===1&&host[0]===FRONT_HOST&&origin.length<=1&&(origin.length===0?safe:origin[0]===FRONT_ORIGIN)&&site.length<=1&&(site.length===0||site[0]==='same-origin'||site[0]==='none')
}

// 本地只读演示模式：代理前拒绝除认证外的所有写操作。
export function demoAllowed(method:string,url:string):boolean{const path=url.split('?')[0];return method==='GET'||method==='HEAD'||(method==='POST'&&(path==='/api/v1/auth/login'||path==='/api/v1/auth/logout'))}
