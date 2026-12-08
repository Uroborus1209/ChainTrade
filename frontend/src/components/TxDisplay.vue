<script setup lang="ts">
import HashDisplay from './HashDisplay.vue'
defineProps<{value:unknown}>()
</script>
<template><HashDisplay :value="value"/></template>
