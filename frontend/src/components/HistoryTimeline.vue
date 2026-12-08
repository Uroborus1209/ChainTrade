<script setup lang="ts">
import type {Data} from '../api/business.ts'
import {display} from '../utils/display.ts'
import TxDisplay from './TxDisplay.vue'
defineProps<{items:readonly Data[]}>()
</script>
<template><p v-if="!items.length" class="empty">当前加载范围没有历史记录</p><ol v-else class="history-timeline"><li v-for="(item,index) in items" :key="index"><strong>{{display(item.operation)}}</strong><p>操作者：{{display(item.operator_id)}} · 时间戳：{{display(item.created_at)}}</p><TxDisplay :value="item.tx_id"/></li></ol></template>
<style scoped>.history-timeline{border-left:2px solid #b7d5e7;margin:10px;padding-left:25px}.history-timeline li{padding:8px 0 18px}.history-timeline p{font-size:13px;color:#647d90;margin:4px 0}</style>
