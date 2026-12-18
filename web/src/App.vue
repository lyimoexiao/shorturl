<script setup lang="ts">
import { ElConfigProvider } from 'element-plus'
import { RouterView } from 'vue-router'
</script>

<template>
  <ElConfigProvider size="default">
    <div class="app-root"><RouterView /></div>
  </ElConfigProvider>
</template>
