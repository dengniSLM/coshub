<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import { X, Maximize2, Columns2, Film, Heart } from '@lucide/vue'
import { toggleMediaFavorite, type MediaItem } from '@/api/client'
import {
  formatBytes,
  formatDuration,
  mediaPreviewUrl,
  mediaStreamUrl,
  mediaThumbUrl,
} from '@/utils/format'

const props = defineProps<{
  items: MediaItem[]
  startIndex: number
  albumTitle: string
}>()

const emit = defineEmits<{
  close: []
  switchToLightbox: [index: number]
  pageChange: [index: number, item: MediaItem]
}>()

const scrollContainer = ref<HTMLElement | null>(null)
const activeIndex = ref(props.startIndex)
const widthMode = ref<'comfortable' | 'wide' | 'full'>('comfortable')

const mountedSet = reactive(new Set<number>())
const playingVideoSet = reactive(new Set<number>())

let visibilityObserver: IntersectionObserver | null = null
let activeTrackObserver: IntersectionObserver | null = null

const containerMaxWidthClass = computed(() => {
  switch (widthMode.value) {
    case 'comfortable':
      return 'max-w-3xl'
    case 'wide':
      return 'max-w-5xl'
    case 'full':
      return 'max-w-none'
  }
})

watch(activeIndex, (idx) => {
  const item = props.items[idx]
  if (item) {
    emit('pageChange', idx, item)
  }
})

async function handleToggleItemFav(item: MediaItem) {
  const res = await toggleMediaFavorite(item.id)
  item.isFavorite = res.isFavorite
}

function itemAspectRatioStyle(item: MediaItem): Record<string, string> {
  const bg = item.dominantColor || '#18181d'
  if (item.width > 0 && item.height > 0) {
    return {
      aspectRatio: `${item.width} / ${item.height}`,
      backgroundColor: bg,
    }
  }
  return {
    minHeight: item.mediaType === 'video' ? '320px' : '480px',
    backgroundColor: bg,
  }
}

function activateRangeAround(centerIdx: number) {
  const from = Math.max(0, centerIdx - 6)
  const to = Math.min(props.items.length - 1, centerIdx + 8)
  for (let i = from; i <= to; i++) {
    mountedSet.add(i)
  }
}

function scrollToPage(idx: number, smooth = false) {
  const container = scrollContainer.value
  if (!container) return
  const clamped = Math.max(0, Math.min(props.items.length - 1, idx))
  activateRangeAround(clamped)
  activeIndex.value = clamped
  nextTick(() => {
    const el = container.querySelector<HTMLElement>(`[data-webtoon-idx="${clamped}"]`)
    el?.scrollIntoView({ behavior: smooth ? 'smooth' : 'auto', block: 'start' })
  })
}

function setupObservers() {
  const root = scrollContainer.value
  if (!root) return

  visibilityObserver = new IntersectionObserver(
    (entries) => {
      for (const entry of entries) {
        const raw = (entry.target as HTMLElement).dataset.webtoonIdx
        if (raw === undefined) continue
        const idx = Number(raw)
        if (entry.isIntersecting) {
          mountedSet.add(idx)
        } else if (Math.abs(idx - activeIndex.value) > 18) {
          mountedSet.delete(idx)
        }
      }
    },
    {
      root,
      rootMargin: '2400px 0px 2800px 0px',
    },
  )

  activeTrackObserver = new IntersectionObserver(
    (entries) => {
      for (const entry of entries) {
        if (entry.isIntersecting) {
          const raw = (entry.target as HTMLElement).dataset.webtoonIdx
          if (raw !== undefined) {
            activeIndex.value = Number(raw)
          }
        }
      }
    },
    {
      root,
      rootMargin: '-42% 0px -48% 0px',
    },
  )

  const nodes = root.querySelectorAll<HTMLElement>('[data-webtoon-idx]')
  nodes.forEach((node) => {
    visibilityObserver?.observe(node)
    activeTrackObserver?.observe(node)
  })
}

function onKeyDown(e: KeyboardEvent) {
  if (e.key === 'Escape') {
    emit('close')
  } else if (e.key === 'm' || e.key === 'M') {
    emit('switchToLightbox', activeIndex.value)
  } else if (e.key === 's' || e.key === 'S' || e.key === 'f' || e.key === 'F') {
    const cur = props.items[activeIndex.value]
    if (cur) handleToggleItemFav(cur)
  }
}

onMounted(() => {
  document.body.style.overflow = 'hidden'
  window.addEventListener('keydown', onKeyDown)
  activateRangeAround(props.startIndex)
  const initItem = props.items[props.startIndex]
  if (initItem) {
    emit('pageChange', props.startIndex, initItem)
  }
  nextTick(() => {
    setupObservers()
    if (props.startIndex > 0) {
      scrollToPage(props.startIndex, false)
    }
  })
})

onBeforeUnmount(() => {
  document.body.style.overflow = ''
  window.removeEventListener('keydown', onKeyDown)
  visibilityObserver?.disconnect()
  activeTrackObserver?.disconnect()
})
</script>

<template>
  <div class="fixed inset-0 z-50 flex flex-col bg-zinc-950">
    <header
      class="z-20 flex flex-wrap items-center justify-between gap-2 border-b border-white/10 bg-black/80 px-3 py-2.5 backdrop-blur-md sm:px-6"
    >
      <div class="flex min-w-0 items-center gap-3">
        <button
          type="button"
          class="rounded-xl bg-white/10 p-2 text-zinc-200 transition hover:bg-white/20 hover:text-white"
          title="返回网格页 (Esc)"
          @click="emit('close')"
        >
          <X class="h-4 w-4" />
        </button>

        <div class="min-w-0">
          <div class="truncate text-xs font-medium text-white sm:text-sm">{{ albumTitle }}</div>
          <div class="font-mono text-[11px] text-zinc-400">
            条漫阅读 · 第 <span class="text-white">{{ activeIndex + 1 }}</span> / {{ items.length }} 项
          </div>
        </div>
      </div>

      <div class="flex items-center gap-2">
        <button
          v-if="items[activeIndex]"
          type="button"
          class="inline-flex items-center gap-1 rounded-xl border px-2.5 py-1.5 text-xs font-medium transition"
          :class="
            items[activeIndex].isFavorite
              ? 'border-rose-500 bg-rose-500/20 text-rose-300'
              : 'border-white/15 bg-white/10 text-zinc-200 hover:bg-white/20'
          "
          title="收藏当前可见图片 (S / F)"
          @click="handleToggleItemFav(items[activeIndex])"
        >
          <Heart
            class="h-3.5 w-3.5"
            :class="{ 'fill-current text-rose-400': items[activeIndex].isFavorite }"
          />
          <span class="hidden sm:inline">精选</span>
        </button>

        <div class="hidden items-center gap-1 rounded-xl border border-white/10 bg-white/5 p-1 md:flex">
          <button
            type="button"
            class="rounded-lg px-2 py-1 text-[11px] font-medium transition"
            :class="widthMode === 'comfortable' ? 'bg-accent text-white' : 'text-zinc-400 hover:text-white'"
            @click="widthMode = 'comfortable'"
          >
            适中
          </button>
          <button
            type="button"
            class="rounded-lg px-2 py-1 text-[11px] font-medium transition"
            :class="widthMode === 'wide' ? 'bg-accent text-white' : 'text-zinc-400 hover:text-white'"
            @click="widthMode = 'wide'"
          >
            宽幅
          </button>
          <button
            type="button"
            class="rounded-lg px-2 py-1 text-[11px] font-medium transition"
            :class="widthMode === 'full' ? 'bg-accent text-white' : 'text-zinc-400 hover:text-white'"
            @click="widthMode = 'full'"
          >
            全宽
          </button>
        </div>

        <button
          type="button"
          class="inline-flex items-center gap-1.5 rounded-xl border border-white/15 bg-white/10 px-3 py-1.5 text-xs font-medium text-white transition hover:border-accent hover:bg-accent"
          title="切换至灯箱翻页/缩放模式 (M)"
          @click="emit('switchToLightbox', activeIndex)"
        >
          <Columns2 class="h-3.5 w-3.5" />
          <span>切至灯箱</span>
        </button>
      </div>
    </header>

    <div ref="scrollContainer" class="flex-1 overflow-y-auto scroll-smooth">
      <div class="mx-auto w-full space-y-1.5 pb-24" :class="containerMaxWidthClass">
        <div
          v-for="(item, idx) in items"
          :key="item.id"
          :data-webtoon-idx="idx"
          class="group relative w-full overflow-hidden"
          :style="itemAspectRatioStyle(item)"
        >
          <template v-if="item.mediaType === 'image'">
            <img
              v-if="mountedSet.has(idx)"
              :src="mediaPreviewUrl(item.id)"
              :alt="item.fileName"
              decoding="async"
              class="block h-full w-full object-contain"
            />
            <div class="absolute right-2.5 top-2.5 flex items-center gap-1.5">
              <button
                type="button"
                class="rounded-lg p-1.5 backdrop-blur-md transition"
                :class="
                  item.isFavorite
                    ? 'bg-rose-500 text-white'
                    : 'bg-black/55 text-zinc-300 opacity-75 hover:bg-rose-500 hover:text-white'
                "
                title="精选此图"
                @click.stop="handleToggleItemFav(item)"
              >
                <Heart class="h-3.5 w-3.5" :class="{ 'fill-current': item.isFavorite }" />
              </button>

              <button
                type="button"
                class="rounded-lg bg-black/55 px-2 py-1 text-[10px] text-zinc-300 opacity-75 backdrop-blur-md transition hover:bg-accent hover:text-white"
                title="在灯箱中放大查看此图"
                @click="emit('switchToLightbox', idx)"
              >
                <span class="inline-flex items-center gap-1">
                  <Maximize2 class="h-3 w-3" />
                  #{{ idx + 1 }}
                </span>
              </button>
            </div>
          </template>

          <template v-else>
            <div class="flex h-full min-h-[260px] w-full flex-col items-center justify-center bg-zinc-900 p-4">
              <video
                v-if="playingVideoSet.has(idx)"
                :src="mediaStreamUrl(item.id)"
                :poster="mediaThumbUrl(item.id)"
                controls
                autoplay
                playsinline
                class="max-h-[80vh] w-full rounded-xl bg-black"
              />
              <button
                v-else
                type="button"
                class="group relative flex w-full max-w-xl flex-col items-center justify-center overflow-hidden rounded-xl border border-white/10 bg-black"
                @click="playingVideoSet.add(idx)"
              >
                <img
                  v-if="mountedSet.has(idx)"
                  :src="mediaThumbUrl(item.id)"
                  :alt="item.fileName"
                  class="max-h-96 w-full object-cover opacity-75 transition group-hover:opacity-95"
                />
                <div class="absolute inset-0 flex flex-col items-center justify-center gap-2 bg-black/35">
                  <div class="flex h-14 w-14 items-center justify-center rounded-full bg-accent text-white shadow-lg">
                    <Film class="h-6 w-6" />
                  </div>
                  <div class="rounded-full bg-black/70 px-3 py-1 text-xs text-white">
                    点击播放视频 · {{ item.durationSec ? formatDuration(item.durationSec) : formatBytes(item.fileSizeBytes) }}
                  </div>
                </div>
              </button>
            </div>
          </template>
        </div>
      </div>
    </div>

    <footer
      v-if="items.length > 1"
      class="z-20 flex items-center gap-3 border-t border-white/10 bg-black/80 px-4 py-2 backdrop-blur-md sm:px-8"
    >
      <span class="w-16 shrink-0 font-mono text-xs text-zinc-400">
        {{ activeIndex + 1 }} / {{ items.length }}
      </span>
      <input
        type="range"
        :min="0"
        :max="items.length - 1"
        :value="activeIndex"
        class="h-1.5 flex-1 cursor-pointer accent-rose-500"
        @input="scrollToPage(Number(($event.target as HTMLInputElement).value), false)"
      />
    </footer>
  </div>
</template>
