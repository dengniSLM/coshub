<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import {
  X,
  ChevronLeft,
  ChevronRight,
  ZoomIn,
  ZoomOut,
  RotateCcw,
  Download,
  ScrollText,
  Play,
  Pause,
  Sparkles,
  RefreshCw,
} from '@lucide/vue'
import type { MediaItem } from '@/api/client'
import {
  formatBytes,
  formatDuration,
  mediaOriginalUrl,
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
  switchToWebtoon: [index: number]
}>()

const currentIndex = ref(props.startIndex)
const useOriginal = ref(false)
const imgLoading = ref(true)
const scale = ref(1)
const translateX = ref(0)
const translateY = ref(0)
const showControls = ref(true)
const showFilmstrip = ref(true)
const slideshowPlaying = ref(false)

// 视频播放回退转码与连播状态
const forceTranscode = ref(false)
const autoPlayNextVideo = ref(true)
const playbackRate = ref(1)
const videoEl = ref<HTMLVideoElement | null>(null)

// 鼠标拖拽与触屏手势状态
const isDragging = ref(false)
let dragStartX = 0
let dragStartY = 0
let startTransX = 0
let startTransY = 0

let touchStartX = 0
let touchStartY = 0
let initialPinchDist = 0
let initialPinchScale = 1
let lastTapAt = 0

let slideshowTimer: ReturnType<typeof setInterval> | null = null
const filmstripRef = ref<HTMLElement | null>(null)

const currentItem = computed(() => props.items[currentIndex.value] ?? null)

const currentImageSrc = computed(() => {
  const item = currentItem.value
  if (!item || item.mediaType !== 'image') return ''
  return useOriginal.value ? mediaOriginalUrl(item.id) : mediaPreviewUrl(item.id)
})

const currentVideoSrc = computed(() => {
  const item = currentItem.value
  if (!item || item.mediaType !== 'video') return ''
  return mediaStreamUrl(item.id, forceTranscode.value)
})

function resetTransform() {
  scale.value = 1
  translateX.value = 0
  translateY.value = 0
}

function goTo(idx: number) {
  if (props.items.length === 0) return
  const clamped = Math.max(0, Math.min(props.items.length - 1, idx))
  if (clamped === currentIndex.value) return
  currentIndex.value = clamped
}

function prev() {
  if (currentIndex.value > 0) {
    goTo(currentIndex.value - 1)
  }
}

function next() {
  if (currentIndex.value < props.items.length - 1) {
    goTo(currentIndex.value + 1)
  } else if (slideshowPlaying.value) {
    stopSlideshow()
  }
}

function preloadNeighbors(idx: number) {
  for (const offset of [-1, 1, 2]) {
    const target = props.items[idx + offset]
    if (target && target.mediaType === 'image') {
      const preImg = new Image()
      preImg.src = mediaPreviewUrl(target.id)
    }
  }
}

function scrollFilmstripToActive() {
  nextTick(() => {
    const container = filmstripRef.value
    if (!container) return
    const activeBtn = container.querySelector<HTMLElement>(`[data-idx="${currentIndex.value}"]`)
    activeBtn?.scrollIntoView({ behavior: 'smooth', inline: 'center', block: 'nearest' })
  })
}

watch(currentIndex, (idx) => {
  resetTransform()
  useOriginal.value = false
  forceTranscode.value = false
  imgLoading.value = true
  preloadNeighbors(idx)
  scrollFilmstripToActive()
})

watch(useOriginal, () => {
  imgLoading.value = true
})

function zoomBy(delta: number) {
  const nextScale = Math.min(5, Math.max(1, Number((scale.value + delta).toFixed(2))))
  scale.value = nextScale
  if (nextScale === 1) {
    translateX.value = 0
    translateY.value = 0
  }
}

function toggleDoubleZoom() {
  if (scale.value > 1) {
    resetTransform()
  } else {
    scale.value = 2.5
  }
}

function onWheel(e: WheelEvent) {
  if (currentItem.value?.mediaType !== 'image') return
  e.preventDefault()
  zoomBy(e.deltaY < 0 ? 0.25 : -0.25)
}

function onMouseDown(e: MouseEvent) {
  if (scale.value <= 1 || currentItem.value?.mediaType !== 'image') return
  e.preventDefault()
  isDragging.value = true
  dragStartX = e.clientX
  dragStartY = e.clientY
  startTransX = translateX.value
  startTransY = translateY.value
}

function onMouseMove(e: MouseEvent) {
  if (!isDragging.value) return
  translateX.value = startTransX + (e.clientX - dragStartX)
  translateY.value = startTransY + (e.clientY - dragStartY)
}

function onMouseUp() {
  isDragging.value = false
}

function getTouchDist(t1: Touch, t2: Touch): number {
  const dx = t1.clientX - t2.clientX
  const dy = t1.clientY - t2.clientY
  return Math.hypot(dx, dy)
}

function onTouchStart(e: TouchEvent) {
  if (e.touches.length === 2) {
    initialPinchDist = getTouchDist(e.touches[0], e.touches[1])
    initialPinchScale = scale.value
    return
  }
  if (e.touches.length === 1) {
    const t = e.touches[0]
    touchStartX = t.clientX
    touchStartY = t.clientY
    startTransX = translateX.value
    startTransY = translateY.value

    // 检测移动端双击缩放
    const now = Date.now()
    if (now - lastTapAt < 260 && currentItem.value?.mediaType === 'image') {
      toggleDoubleZoom()
      lastTapAt = 0
    } else {
      lastTapAt = now
    }
  }
}

function onTouchMove(e: TouchEvent) {
  if (e.touches.length === 2 && initialPinchDist > 0 && currentItem.value?.mediaType === 'image') {
    e.preventDefault()
    const dist = getTouchDist(e.touches[0], e.touches[1])
    const nextScale = Math.min(4, Math.max(1, (dist / initialPinchDist) * initialPinchScale))
    scale.value = nextScale
    if (nextScale === 1) {
      translateX.value = 0
      translateY.value = 0
    }
    return
  }
  if (e.touches.length === 1 && scale.value > 1) {
    e.preventDefault()
    const t = e.touches[0]
    translateX.value = startTransX + (t.clientX - touchStartX)
    translateY.value = startTransY + (t.clientY - touchStartY)
  }
}

function onTouchEnd(e: TouchEvent) {
  if (e.touches.length < 2) {
    initialPinchDist = 0
  }
  if (scale.value > 1 || e.changedTouches.length !== 1) return

  const t = e.changedTouches[0]
  const dx = t.clientX - touchStartX
  const dy = t.clientY - touchStartY

  if (Math.abs(dx) > 55 && Math.abs(dx) > Math.abs(dy) * 1.3) {
    if (dx < 0) next()
    else prev()
  } else if (dy > 95 && Math.abs(dy) > Math.abs(dx) * 1.5) {
    emit('close')
  }
}

function toggleSlideshow() {
  if (slideshowPlaying.value) {
    stopSlideshow()
  } else {
    slideshowPlaying.value = true
    slideshowTimer = setInterval(() => {
      next()
    }, 4000)
  }
}

function stopSlideshow() {
  slideshowPlaying.value = false
  if (slideshowTimer) {
    clearInterval(slideshowTimer)
    slideshowTimer = null
  }
}

function handleVideoError() {
  if (!forceTranscode.value) {
    forceTranscode.value = true
  }
}

function handleVideoEnded() {
  if (!autoPlayNextVideo.value) return
  for (let i = currentIndex.value + 1; i < props.items.length; i++) {
    if (props.items[i].mediaType === 'video') {
      goTo(i)
      return
    }
  }
}

function applyPlaybackRate(rate: number) {
  playbackRate.value = rate
  if (videoEl.value) {
    videoEl.value.playbackRate = rate
  }
}

function onKeyDown(e: KeyboardEvent) {
  switch (e.key) {
    case 'Escape':
      emit('close')
      break
    case 'ArrowLeft':
    case 'a':
    case 'A':
      if (currentItem.value?.mediaType === 'image') prev()
      break
    case 'ArrowRight':
    case 'd':
    case 'D':
      if (currentItem.value?.mediaType === 'image') next()
      break
    case 'o':
    case 'O':
      if (currentItem.value?.mediaType === 'image') {
        useOriginal.value = !useOriginal.value
      }
      break
    case 'm':
    case 'M':
      emit('switchToWebtoon', currentIndex.value)
      break
    case ' ':
      if (currentItem.value?.mediaType === 'image') {
        e.preventDefault()
        toggleSlideshow()
      }
      break
  }
}

onMounted(() => {
  document.body.style.overflow = 'hidden'
  window.addEventListener('keydown', onKeyDown)
  window.addEventListener('mouseup', onMouseUp)
  preloadNeighbors(currentIndex.value)
  scrollFilmstripToActive()
})

onBeforeUnmount(() => {
  document.body.style.overflow = ''
  window.removeEventListener('keydown', onKeyDown)
  window.removeEventListener('mouseup', onMouseUp)
  stopSlideshow()
})
</script>

<template>
  <div
    class="fixed inset-0 z-50 flex select-none flex-col bg-black/95 backdrop-blur-sm"
    @mousemove="onMouseMove"
  >
    <!-- 顶部悬浮控制栏 -->
    <header
      v-show="showControls"
      class="z-20 flex flex-wrap items-center justify-between gap-2 border-b border-white/10 bg-black/75 px-3 py-2.5 backdrop-blur-md sm:px-5"
    >
      <div class="flex min-w-0 items-center gap-3">
        <button
          type="button"
          class="rounded-xl bg-white/10 p-2 text-zinc-200 transition hover:bg-white/20 hover:text-white"
          title="关闭 (Esc)"
          @click="emit('close')"
        >
          <X class="h-4 w-4" />
        </button>

        <div class="min-w-0">
          <div class="truncate text-xs font-medium text-zinc-200 sm:text-sm">
            {{ albumTitle }}
          </div>
          <div v-if="currentItem" class="flex items-center gap-2 text-[11px] text-zinc-400">
            <span class="font-mono text-white">
              {{ currentIndex + 1 }} / {{ items.length }}
            </span>
            <span class="truncate">{{ currentItem.fileName }}</span>
            <span v-if="currentItem.width && currentItem.height" class="hidden sm:inline">
              · {{ currentItem.width }}×{{ currentItem.height }}
            </span>
          </div>
        </div>
      </div>

      <!-- 右侧工具按钮组 -->
      <div v-if="currentItem" class="flex items-center gap-1.5 sm:gap-2">
        <!-- 切换条漫模式按钮（无缝携带当前页码） -->
        <button
          type="button"
          class="inline-flex items-center gap-1.5 rounded-xl border border-white/15 bg-white/10 px-2.5 py-1.5 text-xs font-medium text-zinc-100 transition hover:bg-accent hover:border-accent"
          title="切换至条漫连续下拉模式 (M)"
          @click="emit('switchToWebtoon', currentIndex)"
        >
          <ScrollText class="h-3.5 w-3.5" />
          <span class="hidden sm:inline">条漫模式</span>
        </button>

        <!-- 图片专属工具：原图切换、缩放、幻灯片 -->
        <template v-if="currentItem.mediaType === 'image'">
          <button
            type="button"
            class="inline-flex items-center gap-1 rounded-xl border px-2.5 py-1.5 text-xs font-medium transition"
            :class="
              useOriginal
                ? 'border-amber-400 bg-amber-400/20 text-amber-300'
                : 'border-white/15 bg-white/5 text-zinc-300 hover:bg-white/15'
            "
            title="切换 4K 原始大图 (O)"
            @click="useOriginal = !useOriginal"
          >
            <Sparkles class="h-3.5 w-3.5" />
            <span>{{ useOriginal ? `原图 (${formatBytes(currentItem.fileSizeBytes)})` : 'HD 预览' }}</span>
          </button>

          <button
            type="button"
            class="hidden rounded-xl bg-white/10 p-2 text-zinc-300 hover:bg-white/20 hover:text-white sm:inline-flex"
            title="缩小"
            @click="zoomBy(-0.25)"
          >
            <ZoomOut class="h-4 w-4" />
          </button>
          <button
            type="button"
            class="hidden rounded-xl bg-white/10 p-2 text-zinc-300 hover:bg-white/20 hover:text-white sm:inline-flex"
            title="放大"
            @click="zoomBy(0.25)"
          >
            <ZoomIn class="h-4 w-4" />
          </button>
          <button
            v-if="scale > 1"
            type="button"
            class="rounded-xl bg-white/10 p-2 text-zinc-300 hover:bg-white/20 hover:text-white"
            title="复位缩放"
            @click="resetTransform"
          >
            <RotateCcw class="h-4 w-4" />
          </button>

          <button
            type="button"
            class="rounded-xl p-2 transition"
            :class="
              slideshowPlaying
                ? 'bg-accent text-white'
                : 'bg-white/10 text-zinc-300 hover:bg-white/20 hover:text-white'
            "
            title="幻灯片自动播放 (Space)"
            @click="toggleSlideshow"
          >
            <Pause v-if="slideshowPlaying" class="h-4 w-4" />
            <Play v-else class="h-4 w-4" />
          </button>
        </template>

        <!-- 视频专属工具：倍速与转码兜底切换 -->
        <template v-else>
          <select
            :value="playbackRate"
            class="rounded-xl border border-white/15 bg-zinc-900 px-2 py-1.5 text-xs text-zinc-200 outline-none"
            @change="applyPlaybackRate(Number(($event.target as HTMLSelectElement).value))"
          >
            <option :value="0.75">0.75x</option>
            <option :value="1">1.0x</option>
            <option :value="1.25">1.25x</option>
            <option :value="1.5">1.5x</option>
            <option :value="2">2.0x</option>
          </select>

          <button
            type="button"
            class="rounded-xl border px-2.5 py-1.5 text-xs font-medium transition"
            :class="
              forceTranscode
                ? 'border-emerald-400 bg-emerald-400/20 text-emerald-300'
                : 'border-white/15 bg-white/5 text-zinc-300 hover:bg-white/15'
            "
            title="兼容转码模式"
            @click="forceTranscode = !forceTranscode"
          >
            {{ forceTranscode ? 'FFmpeg 转码中' : '原码直出' }}
          </button>
        </template>

        <a
          :href="mediaOriginalUrl(currentItem.id, true)"
          download
          class="rounded-xl bg-white/10 p-2 text-zinc-300 transition hover:bg-white/20 hover:text-white"
          title="下载原文件"
        >
          <Download class="h-4 w-4" />
        </a>
      </div>
    </header>

    <!-- 中央画布舞台区 -->
    <div
      class="relative flex flex-1 items-center justify-center overflow-hidden"
      @wheel="onWheel"
      @touchstart.passive="false"
      @touchstart="onTouchStart"
      @touchmove="onTouchMove"
      @touchend="onTouchEnd"
    >
      <!-- PC 左右翻页热区按钮 -->
      <button
        v-if="currentIndex > 0"
        type="button"
        class="absolute left-3 z-10 hidden rounded-full bg-black/60 p-3 text-zinc-200 ring-1 ring-white/15 backdrop-blur-md transition hover:bg-accent hover:text-white md:inline-flex"
        @click.stop="prev"
      >
        <ChevronLeft class="h-6 w-6" />
      </button>

      <button
        v-if="currentIndex < items.length - 1"
        type="button"
        class="absolute right-3 z-10 hidden rounded-full bg-black/60 p-3 text-zinc-200 ring-1 ring-white/15 backdrop-blur-md transition hover:bg-accent hover:text-white md:inline-flex"
        @click.stop="next"
      >
        <ChevronRight class="h-6 w-6" />
      </button>

      <!-- 图片渲染 -->
      <template v-if="currentItem && currentItem.mediaType === 'image'">
        <div
          v-if="imgLoading"
          class="pointer-events-none absolute inset-0 flex items-center justify-center"
        >
          <RefreshCw class="h-7 w-7 animate-spin text-zinc-400" />
        </div>

        <img
          :key="`${currentItem.id}-${useOriginal}`"
          :src="currentImageSrc"
          :alt="currentItem.fileName"
          draggable="false"
          class="max-h-full max-w-full object-contain transition-opacity duration-150"
          :class="[
            imgLoading ? 'opacity-40' : 'opacity-100',
            scale > 1 ? 'cursor-grab active:cursor-grabbing' : 'cursor-zoom-in',
          ]"
          :style="{
            transform: `translate3d(${translateX}px, ${translateY}px, 0) scale(${scale})`,
          }"
          @load="imgLoading = false"
          @mousedown="onMouseDown"
          @dblclick="toggleDoubleZoom"
          @click.self="showControls = !showControls"
        />
      </template>

      <!-- 视频播放器渲染 -->
      <template v-else-if="currentItem && currentItem.mediaType === 'video'">
        <div class="flex h-full w-full max-w-5xl flex-col items-center justify-center px-2 py-4">
          <video
            ref="videoEl"
            :key="`${currentItem.id}-${forceTranscode}`"
            :src="currentVideoSrc"
            :poster="mediaThumbUrl(currentItem.id)"
            controls
            autoplay
            playsinline
            class="max-h-[76vh] w-full rounded-xl bg-black shadow-2xl"
            @loadedmetadata="applyPlaybackRate(playbackRate)"
            @error="handleVideoError"
            @ended="handleVideoEnded"
          />
          <div class="mt-2.5 flex items-center gap-4 text-xs text-zinc-400">
            <span>{{ currentItem.fileName }}</span>
            <span>{{ formatBytes(currentItem.fileSizeBytes) }}</span>
            <label class="inline-flex cursor-pointer items-center gap-1.5 text-zinc-300">
              <input
                v-model="autoPlayNextVideo"
                type="checkbox"
                class="rounded border-zinc-600 bg-zinc-800 text-accent focus:ring-0"
              />
              自动连播同套下一个视频
            </label>
          </div>
        </div>
      </template>
    </div>

    <!-- 底部缩略图胶片条 -->
    <footer
      v-show="showControls && showFilmstrip && items.length > 1"
      class="z-20 border-t border-white/10 bg-black/80 px-3 py-2 backdrop-blur-md"
    >
      <div
        ref="filmstripRef"
        class="flex items-center gap-2 overflow-x-auto py-1"
      >
        <button
          v-for="(item, idx) in items"
          :key="item.id"
          :data-idx="idx"
          type="button"
          class="relative h-14 w-11 shrink-0 overflow-hidden rounded-lg border-2 transition"
          :class="
            idx === currentIndex
              ? 'border-accent ring-2 ring-accent/40'
              : 'border-transparent opacity-55 hover:opacity-90'
          "
          @click="goTo(idx)"
        >
          <img
            :src="mediaThumbUrl(item.id)"
            :alt="item.fileName"
            loading="lazy"
            class="h-full w-full object-cover"
          />
          <span
            v-if="item.mediaType === 'video'"
            class="absolute inset-x-0 bottom-0 bg-accent/90 text-center text-[9px] font-bold text-white"
          >
            {{ item.durationSec ? formatDuration(item.durationSec) : 'VID' }}
          </span>
        </button>
      </div>
    </footer>
  </div>
</template>
