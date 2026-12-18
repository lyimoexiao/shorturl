<script setup lang="ts">
import { computed } from 'vue'

const props = defineProps<{ currentPage: number; pageSize: number; total: number }>()
const emit = defineEmits<{ 'update:currentPage': [value: number]; 'update:pageSize': [value: number] }>()

const currentPage = computed({
  get: () => props.currentPage,
  set: value => emit('update:currentPage', value)
})
const pageSize = computed({
  get: () => props.pageSize,
  set: value => emit('update:pageSize', value)
})
</script>

<template>
  <div v-if="total" class="table-pagination">
    <el-pagination v-model:current-page="currentPage" v-model:page-size="pageSize" :page-sizes="[10, 20, 50]" layout="total, sizes, prev, pager, next, jumper" :total="total" background />
  </div>
</template>
