// ECharts 按需引入，并提供一个随容器尺寸自适应的组合式函数。
import * as echarts from 'echarts/core'
import { LineChart, BarChart } from 'echarts/charts'
import { GridComponent, TooltipComponent, MarkLineComponent, LegendComponent } from 'echarts/components'
import { CanvasRenderer } from 'echarts/renderers'
import { onBeforeUnmount, onMounted, type Ref } from 'vue'

echarts.use([LineChart, BarChart, GridComponent, TooltipComponent, MarkLineComponent, LegendComponent, CanvasRenderer])

export function useChart(el: Ref<HTMLElement | undefined>, render: (c: echarts.ECharts) => void) {
  let chart: echarts.ECharts | null = null
  let ro: ResizeObserver | null = null
  onMounted(() => {
    chart = echarts.init(el.value!, undefined, { renderer: 'canvas' })
    render(chart)
    ro = new ResizeObserver(() => chart?.resize())
    ro.observe(el.value!)
  })
  onBeforeUnmount(() => {
    ro?.disconnect()
    chart?.dispose()
  })
  return {
    update: () => chart && render(chart),
  }
}

export const darkAxis = {
  axisLine: { lineStyle: { color: '#1f3b57' } },
  axisTick: { show: false },
  axisLabel: { color: '#6d859b', fontFamily: 'Barlow Condensed', fontSize: 12 },
  splitLine: { lineStyle: { color: 'rgba(31,59,87,0.55)' } },
}

export const lightAxis = {
  axisLine: { lineStyle: { color: '#e1e7ef' } },
  axisTick: { show: false },
  axisLabel: { color: '#8592a8', fontFamily: 'Barlow Condensed', fontSize: 12 },
  splitLine: { lineStyle: { color: '#edf1f6' } },
}

export { echarts }
