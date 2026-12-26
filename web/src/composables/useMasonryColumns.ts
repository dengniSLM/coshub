import { computed, onBeforeUnmount, onMounted, ref, toValue, type MaybeRefOrGetter } from 'vue'

export interface MasonryMediaLike {
  id: number
  width: number
  height: number
  mediaType: 'image' | 'video'
  dominantColor?: string
}

export interface MasonryIndexedItem<T> {
  item: T
  index: number
}

/**
 * 计算单张媒体在原比例瀑布流中的高宽比（height / width），
 * 将极端长条图温柔钳制在 [0.42, 2.35] 内，确保正常 16:9 横片与 2:3 竖片 100% 零裁切，同时避免超长单图撑爆单列。
 */
export function resolveMediaHeightRatio(item: MasonryMediaLike): number {
  if (item.width > 0 && item.height > 0) {
    const raw = item.height / item.width
    return Math.min(2.35, Math.max(0.42, raw))
  }
  return item.mediaType === 'video' ? 9 / 16 : 4 / 3
}

/**
 * 返回原比例瀑布流卡片媒体容器的精确内联样式（依赖数据库预存宽高实现 0 布局抖动）
 */
export function masonryMediaBoxStyle(item: MasonryMediaLike): Record<string, string> {
  const bg = item.dominantColor || '#18181d'
  if (item.width > 0 && item.height > 0) {
    const raw = item.height / item.width
    if (raw > 2.35) {
      return {
        aspectRatio: '100 / 235',
        backgroundColor: bg,
      }
    }
    if (raw < 0.42) {
      return {
        aspectRatio: '100 / 42',
        backgroundColor: bg,
      }
    }
    return {
      aspectRatio: `${item.width} / ${item.height}`,
      backgroundColor: bg,
    }
  }
  return {
    aspectRatio: item.mediaType === 'video' ? '16 / 9' : '3 / 4',
    backgroundColor: bg,
  }
}

/**
 * 响应式最短列优先（Shortest-Column）多列瀑布流分桶器：
 * - 保持从左到右的自然阅读顺序（克服 CSS column-count 先排完第一列再排第二列的乱序缺陷）；
 * - 触底追加新分页数据时，已有元素的所在列保持稳定不跳变。
 */
export function useMasonryColumns<T extends MasonryMediaLike>(
  itemsSource: MaybeRefOrGetter<T[]>,
  options?: {
    dense?: MaybeRefOrGetter<boolean>
    hasCaptionFooter?: boolean
  },
) {
  const viewportWidth = ref(typeof window !== 'undefined' ? window.innerWidth : 1280)

  function handleResize() {
    viewportWidth.value = window.innerWidth
  }

  onMounted(() => {
    viewportWidth.value = window.innerWidth
    window.addEventListener('resize', handleResize, { passive: true })
  })

  onBeforeUnmount(() => {
    window.removeEventListener('resize', handleResize)
  })

  const columnCount = computed(() => {
    const w = viewportWidth.value
    const isDense = Boolean(toValue(options?.dense))
    if (isDense) {
      if (w >= 1024) return 8
      if (w >= 768) return 6
      if (w >= 640) return 4
      return 3
    }
    if (w >= 1024) return 6
    if (w >= 768) return 4
    if (w >= 640) return 3
    return 2
  })

  const columns = computed<Array<Array<MasonryIndexedItem<T>>>>(() => {
    const list = toValue(itemsSource) || []
    const count = Math.max(1, columnCount.value)
    const buckets: Array<Array<MasonryIndexedItem<T>>> = Array.from({ length: count }, () => [])
    const heights = new Array<number>(count).fill(0)
    const footerWeight = options?.hasCaptionFooter ? 0.24 : 0.06

    for (let i = 0; i < list.length; i++) {
      const item = list[i]
      let targetCol = 0
      let minH = heights[0]
      for (let c = 1; c < count; c++) {
        if (heights[c] < minH - 0.01) {
          minH = heights[c]
          targetCol = c
        }
      }
      buckets[targetCol].push({ item, index: i })
      heights[targetCol] += resolveMediaHeightRatio(item) + footerWeight
    }

    return buckets
  })

  return {
    columnCount,
    columns,
  }
}
