<script setup lang="ts">
import { ElConfigProvider } from 'element-plus'
import zhCn from 'element-plus/es/locale/lang/zh-cn'
import { RouterView } from 'vue-router'
</script>

<template>
  <ElConfigProvider :locale="zhCn" size="default">
    <div class="app-root"><RouterView /></div>
  </ElConfigProvider>
</template>
