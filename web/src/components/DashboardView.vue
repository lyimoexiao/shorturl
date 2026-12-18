<script setup lang="ts">
import { nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { BarChart } from 'echarts/charts'
import { GridComponent, TooltipComponent } from 'echarts/components'
import { init, use, type EChartsType } from 'echarts/core'
import { CanvasRenderer } from 'echarts/renderers'
import { useAdminStore } from '../stores/admin'
import { useThemeStore } from '../stores/theme'

use([BarChart, GridComponent, TooltipComponent, CanvasRenderer])

const admin = useAdminStore()
const theme = useThemeStore()
const chartElement = ref<HTMLDivElement>()
let chart: EChartsType | undefined

function cssVariable(styles: CSSStyleDeclaration, name: string, fallback: string) {
  return styles.getPropertyValue(name).trim() || fallback
}

function renderChart() {
  if (!chartElement.value) return
  chart ??= init(chartElement.value)
  const styles = getComputedStyle(document.documentElement)
  const palette = {
    primary: cssVariable(styles, '--el-color-primary', '#409eff'),
    textPrimary: cssVariable(styles, '--el-text-color-primary', '#303133'),
    textSecondary: cssVariable(styles, '--el-text-color-secondary', '#909399'),
    axisLine: cssVariable(styles, '--el-border-color-light', '#e4e7ed'),
    splitLine: cssVariable(styles, '--el-border-color-lighter', '#ebeef5'),
    tooltipBackground: cssVariable(styles, '--el-bg-color-overlay', '#fff'),
    tooltipBorder: cssVariable(styles, '--el-border-color-light', '#e4e7ed')
  }
  chart.setOption({
    backgroundColor: 'transparent',
    tooltip: {
      trigger: 'axis',
      backgroundColor: palette.tooltipBackground,
      borderColor: palette.tooltipBorder,
      textStyle: { color: palette.textPrimary }
    },
    grid: { left: 32, right: 16, top: 16, bottom: 24 },
    xAxis: {
      type: 'category',
      data: admin.stats.top_links.map(item => item.code),
      axisLine: { lineStyle: { color: palette.axisLine } },
      axisTick: { show: false },
      axisLabel: { color: palette.textSecondary }
    },
    yAxis: {
      type: 'value',
      axisLine: { show: false },
      axisTick: { show: false },
      axisLabel: { color: palette.textSecondary },
      splitLine: { lineStyle: { color: palette.splitLine } }
    },
    series: [{
      type: 'bar',
      data: admin.stats.top_links.map(item => item.count),
      barMaxWidth: 36,
      itemStyle: { color: palette.primary, borderRadius: [4, 4, 0, 0] }
    }]
  }, true)
}

onMounted(() => nextTick(renderChart))
watch([() => admin.stats.top_links, () => theme.mode], () => nextTick(renderChart), { deep: true })
onBeforeUnmount(() => {
  chart?.dispose()
  chart = undefined
})
</script>

<template>
  <div class="page-view">
    <el-row :gutter="16" class="metric-row">
      <el-col :span="6"><el-card shadow="never"><el-statistic title="短链总数" :value="admin.links.length" /><el-text type="info" size="small">当前账户可见</el-text></el-card></el-col>
      <el-col :span="6"><el-card shadow="never"><el-statistic title="总访问量" :value="admin.stats.total_visits" /><el-text type="info" size="small">已保留记录</el-text></el-card></el-col>
      <el-col :span="6"><el-card shadow="never"><el-statistic title="独立访客" :value="admin.stats.unique_visitors" /><el-text type="info" size="small">按 IP 聚合</el-text></el-card></el-col>
      <el-col :span="6"><el-card shadow="never"><el-statistic title="有效 API Key" :value="admin.apiKeys.filter(item => !item.revoked_at).length" /><el-text type="info" size="small">当前账户密钥</el-text></el-card></el-col>
    </el-row>
    <el-row :gutter="16">
      <el-col :span="14"><el-card shadow="never"><template #header><div class="card-header"><strong>热门短链</strong><el-tag size="small" effect="plain">Top 10</el-tag></div></template><div ref="chartElement" class="traffic-chart"></div></el-card></el-col>
      <el-col :span="10">
        <el-card shadow="never">
          <template #header>
            <div class="card-header">
              <strong>最近短链</strong>
              <el-tag size="small" type="info" effect="plain">{{ admin.links.length }} 条</el-tag>
            </div>
          </template>
          <el-table :data="admin.links.slice(0, 5)" size="small" :height="300">
            <el-table-column prop="code" label="短码" width="90">
              <template #default="scope">
                <el-tag effect="plain">{{ scope.row.code }}</el-tag>
              </template>
            </el-table-column>
            <el-table-column prop="destination_url" label="目标地址" show-overflow-tooltip />
            <el-table-column label="状态" width="70">
              <template #default="scope">
                <el-tag :type="scope.row.active ? 'success' : 'info'" size="small">{{ scope.row.active ? '启用' : '停用' }}</el-tag>
              </template>
            </el-table-column>
            <template #empty>
              <el-empty description="还没有短链" :image-size="64" />
            </template>
          </el-table>
        </el-card>
      </el-col>
    </el-row>
  </div>
</template>
