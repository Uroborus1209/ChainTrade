// 查询交付资格；与结算及订单完成资格分别判断。
export function deliveryEligible(value:unknown):boolean {
 return value!==null && typeof value==='object' && !Array.isArray(value) && (value as Record<string,unknown>).is_delivery_eligible===true
}
