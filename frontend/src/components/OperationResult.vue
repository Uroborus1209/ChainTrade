<script setup lang="ts">
import type {Operation} from '../api/business.ts'
import {operationView} from '../utils/operations.ts'
import StatusTag from './StatusTag.vue'
defineProps<{operation:Operation}>()
</script>
<template><StatusTag :value="operationView(operation)"/></template>
