<script setup lang="ts">
defineProps<{message:string}>()
</script>
<template><section class="panel"><h1>{{message}}</h1><RouterLink to="/">重新进入工作台</RouterLink></section></template>
