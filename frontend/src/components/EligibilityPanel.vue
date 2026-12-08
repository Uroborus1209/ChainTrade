<script setup lang="ts">
defineProps<{eligible:boolean|null;reasons:readonly string[]}>()
</script>
<template><div class="eligibility"><strong>{{eligible===true?'链上资格检查通过':eligible===false?'链上资格检查未通过':'资格尚未核验'}}</strong><ul v-if="reasons.length"><li v-for="(reason,index) in reasons" :key="index">{{reason}}</li></ul><p class="muted">查询时点的资格结果，不代表后续业务交易必然成功。</p></div></template>
<style scoped>.eligibility{padding:16px;border:1px solid #dce5ed;border-radius:8px;background:#f7f9fb}</style>
