<script setup lang="ts">
import StatusTag from './StatusTag.vue'
defineProps<{value:unknown}>()
</script>
<template><StatusTag :value="value"/></template>
