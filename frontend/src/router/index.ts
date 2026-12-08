import {createRouter,createWebHistory,type RouteRecordRaw} from 'vue-router'
import type {Pinia} from 'pinia'
import {useSession} from '../stores/session.ts'
import {allowed,tradeRoles,regulatoryRoles,fileRoles} from './permissions.ts'
import type {Role} from '../api/auth.ts'
const notice=()=>import('../views/Notice.vue')
const routes:RouteRecordRaw[]=[
 {path:'/login',name:'login',component:()=>import('../views/Login.vue'),meta:{public:true}},
 {path:'/',name:'home',component:()=>import('../views/Dashboard.vue')},
 {path:'/orders',component:()=>import('../views/Orders.vue'),meta:{roles:tradeRoles}},
 {path:'/orders/new',component:()=>import('../views/OrderManage.vue'),meta:{roles:['EXPORTER']}},
 {path:'/completion',component:()=>import('../views/Completion.vue'),meta:{roles:tradeRoles}},
 {path:'/orders/:id/completion',component:()=>import('../views/Completion.vue'),meta:{roles:tradeRoles}},
 {path:'/logistics',component:()=>import('../views/Logistics.vue')},
 {path:'/orders/:id/logistics',component:()=>import('../views/Logistics.vue')},
 {path:'/orders/:id/finance',component:()=>import('../views/Finance.vue'),meta:{roles:tradeRoles}},
 {path:'/orders/:id/manage',component:()=>import('../views/OrderManage.vue'),meta:{roles:tradeRoles}},
 {path:'/orders/:id',component:()=>import('../views/OrderDetail.vue'),meta:{roles:tradeRoles}},
 {path:'/files',component:()=>import('../views/Files.vue'),meta:{roles:fileRoles}},
 {path:'/regulatory',component:()=>import('../views/Regulatory.vue'),meta:{roles:regulatoryRoles}},
 {path:'/operations',component:()=>import('../views/Operations.vue')},
 {path:'/profile',component:()=>import('../views/Profile.vue')},
 {path:'/system',component:()=>import('../views/System.vue')},
 {path:'/403',name:'forbidden',component:notice,props:{message:'无权限访问此页面'}},
 {path:'/unavailable',name:'unavailable',component:notice,props:{message:'会话暂时无法验证，请重新检查。'},meta:{public:true}},
 {path:'/:pathMatch(.*)*',component:notice,props:{message:'页面不存在'},meta:{public:true}}
]
export function createAppRouter(pinia:Pinia){const router=createRouter({history:createWebHistory(),routes});router.beforeEach(async to=>{const s=useSession(pinia);if(to.name==='login'){if(!s.verified)await s.restore();if(!s.verified)return {name:'unavailable'};if(s.principal)return {name:'home'};return true}if(to.meta.public)return true;if(!s.verified)await s.restore();if(!s.verified)return {name:'unavailable'};if(!s.principal)return {name:'login'};if(!allowed(s.principal.role,to.meta.roles as readonly Role[]|undefined))return {name:'forbidden'};return true});return router}
