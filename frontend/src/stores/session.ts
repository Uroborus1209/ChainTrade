import {defineStore} from 'pinia'
import {ref} from 'vue'
import {authApi,type Account} from '../api/auth.ts'
import {ApiError,changeSession,onExpired} from '../api/client.ts'
export const useSession=defineStore('session',()=>{
 const principal=ref<Account|null>(null), verified=ref(false), busy=ref(false), failure=ref('')
 let pending:Promise<void>|null=null
 onExpired(()=>{principal.value=null;verified.value=true;failure.value='SESSION_INVALID'})
 async function restore(){if(pending)return pending;if(busy.value)return;pending=(async()=>{try{principal.value=await authApi.session();verified.value=true;failure.value=''}catch(e){principal.value=null;verified.value=e instanceof ApiError&&e.status===401;failure.value=verified.value?'':'SESSION_UNAVAILABLE'}finally{pending=null}})();return pending}
 async function login(user:string,password:string){if(busy.value||pending)throw new Error('AUTH_BUSY');busy.value=true;failure.value='';changeSession();principal.value=null;verified.value=false;try{principal.value=await authApi.login(user,password);verified.value=true}catch(e){failure.value=e instanceof ApiError?e.code:'LOGIN_FAILED';throw e}finally{busy.value=false}}
 async function logout(){if(busy.value||pending)return;busy.value=true;try{await authApi.logout();changeSession();principal.value=null;verified.value=true;failure.value=''}catch(e){if(!(e instanceof ApiError&&e.status===401)){principal.value=null;verified.value=false;failure.value='LOGOUT_UNCONFIRMED';throw e}}finally{busy.value=false}}
 return {principal,verified,busy,failure,restore,login,logout}
})
