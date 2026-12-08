import {createApp,watch} from 'vue'
import {createPinia} from 'pinia'
import App from './App.vue'
import {createAppRouter} from './router/index.ts'
import {useSession} from './stores/session.ts'
import {requireLossless} from './utils/integers.ts'
import './styles/base.css'
try{requireLossless();const pinia=createPinia(),router=createAppRouter(pinia);const app=createApp(App);app.use(pinia).use(router);const session=useSession(pinia);watch(()=>session.principal,(v,old)=>{if(!v&&old&&!router.currentRoute.value.meta.public)void router.replace({name:session.verified?'login':'unavailable'})});app.mount('#app')}catch{document.getElementById('app')!.textContent='前端初始化失败，请检查浏览器是否支持无损整数功能。'}
