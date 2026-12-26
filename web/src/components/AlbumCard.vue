<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { RouterLink } from 'vue-router'
import { Check, Film, Heart, Image as ImageIcon, Images } from '@lucide/vue'
import type { Album } from '@/api/client'
import { formatBytes, mediaThumbUrl } from '@/utils/format'
import { useUiSyncStore } from '@/stores/uiSync'

const props = withDefaults(
  defineProps<{
    album: Album
    showCoser?: boolean
  }>(),
  {
    showCoser: true,
  },
)

const uiSyncStore = useUiSyncStore()

// 合并详情页产生的增量变更（阅读进度、收藏红心、标题期号、新封面），确保 KeepAlive 返回零闪烁同步
const viewAlbum = computed<Album>(() => {
  const patch = uiSyncStore.albumPatches[props.album.id]
  return patch ? { ...props.album, ...patch } : props.album
})

// 组合最多 5 张均布代表预览帧（首帧始终对齐最新封面）
const previewIds = computed<number[]>(() => {
  const raw = viewAlbum.value.previewMediaIds
  const cover = viewAlbum.value.coverMediaId
  if (raw && raw.length > 0) {
    if (cover && raw[0] !== cover) {
      return [cover, ...raw.filter((id) => id !== cover)].slice(0, 5)
    }
    return raw.slice(0, 5)
  }
  return cover ? [cover] : []
})

const activeFrameIdx = ref(0)
const isHovering = ref(false)
const imgLoaded = ref(false)
const imgFailed = ref(false)

let preloadedFrames = false
let autoCycleTimer: ReturnType<typeof setInterval> | null = null
let lastScrubAt = 0

const activeMediaId = computed<number | null>(() => {
  if (previewIds.value.length === 0) return null
  const idx = Math.max(0, Math.min(previewIds.value.length - 1, activeFrameIdx.value))
  return previewIds.value[idx] ?? null
})

watch(
  () => [viewAlbum.value.id, viewAlbum.value.coverMediaId],
  () => {
    stopAutoCycle()
    activeFrameIdx.value = 0
    preloadedFrames = false
    imgLoaded.value = false
    imgFailed.value = false
  },
)

function preloadRemainingFrames() {
  if (preloadedFrames || previewIds.value.length <= 1) return
  preloadedFrames = true
  for (let i = 1; i < previewIds.value.length; i++) {
    const pre = new Image()
    pre.decoding = 'async'
    pre.src = mediaThumbUrl(previewIds.value[i])
  }
}

function stopAutoCycle() {
  if (autoCycleTimer) {
    clearInterval(autoCycleTimer)
    autoCycleTimer = null
  }
}

function onCardMouseEnter() {
  if (previewIds.value.length <= 1) return
  isHovering.value = true
  preloadRemainingFrames()
  stopAutoCycle()
  autoCycleTimer = setInterval(() => {
    // 若用户正在横向滑动鼠标 Scrubbing，则让位给鼠标坐标映射
    if (Date.now() - lastScrubAt < 900) return
    activeFrameIdx.value = (activeFrameIdx.value + 1) % previewIds.value.length
  }, 1150)
}

function onCoverMouseMove(e: MouseEvent) {
  const count = previewIds.value.length
  if (count <= 1 || !isHovering.value) return
  const target = e.currentTarget as HTMLElement | null
  if (!target) return
  const rect = target.getBoundingClientRect()
  if (rect.width <= 0) return
  const ratio = Math.max(0, Math.min(0.999, (e.clientX - rect.left) / rect.width))
  const nextIdx = Math.floor(ratio * count)
  if (nextIdx !== activeFrameIdx.value) {
    lastScrubAt = Date.now()
    activeFrameIdx.value = nextIdx
  }
}

function onCardMouseLeave() {
  isHovering.value = false
  stopAutoCycle()
  activeFrameIdx.value = 0
}

// 移动端无鼠标悬停：点击叠图小角标即可原地循环翻看 5 张代表预览帧
function cycleFrameManually() {
  if (previewIds.value.length <= 1) return
  preloadRemainingFrames()
  activeFrameIdx.value = (activeFrameIdx.value + 1) % previewIds.value.length
}

const totalMediaCount = computed(() =>
  Math.max(1, viewAlbum.value.imageCount + viewAlbum.value.videoCount),
)
const readProgressPct = computed(() => {
  if (viewAlbum.value.readStatus === 2) return 100
  if (viewAlbum.value.readStatus === 1) {
    return Math.min(
      98,
      Math.max(
        5,
        Math.round(((viewAlbum.value.lastReadIndex + 1) / totalMediaCount.value) * 100),
      ),
    )
  }
  return 0
})

onBeforeUnmount(() => {
  stopAutoCycle()
})
</script>

<template>
  <RouterLink
    :to="`/albums/${viewAlbum.id}`"
    class="group flex flex-col overflow-hidden rounded-2xl border border-canvas-border bg-canvas-card transition-all duration-300 hover:-translate-y-0.5 hover:border-zinc-700 hover:shadow-xl hover:shadow-black/40"
    @mouseenter="onCardMouseEnter"
    @mouseleave="onCardMouseLeave"
  >
    <div
      class="relative aspect-[3/4] w-full overflow-hidden bg-zinc-900"
      @mousemove="onCoverMouseMove"
    >
      <img
        v-if="activeMediaId && !imgFailed"
        :src="mediaThumbUrl(activeMediaId)"
        :alt="viewAlbum.themeTitle"
        loading="lazy"
        decoding="async"
        class="h-full w-full object-cover transition-transform duration-500 group-hover:scale-105"
        :class="imgLoaded ? 'opacity-100' : 'opacity-0'"
        @load="imgLoaded = true"
        @error="imgFailed = true"
      />
      <div
        v-if="!activeMediaId || imgFailed || !imgLoaded"
        class="absolute inset-0 flex flex-col items-center justify-center gap-2 bg-gradient-to-br from-zinc-800/80 to-zinc-950 p-4 text-center text-zinc-600"
      >
        <ImageIcon class="h-8 w-8 opacity-60" />
      </div>

      <!-- 多图预览顶部极细进度分段条（悬停或手动切帧时浮现） -->
      <div
        v-if="previewIds.length > 1 && (isHovering || activeFrameIdx > 0)"
        class="pointer-events-none absolute inset-x-2 top-1.5 z-10 flex gap-1"
      >
        <span
          v-for="(pid, fIdx) in previewIds"
          :key="pid"
          class="h-0.5 flex-1 rounded-full transition-colors duration-150"
          :class="fIdx === activeFrameIdx ? 'bg-white shadow-sm' : 'bg-white/30'"
        />
      </div>

      <!-- 顶部期号、收藏红心与媒体数量角标 -->
      <div
        class="absolute inset-x-2.5 flex items-start justify-between gap-1.5 transition-all"
        :class="previewIds.length > 1 && (isHovering || activeFrameIdx > 0) ? 'top-3.5' : 'top-2.5'"
      >
        <div class="flex min-w-0 items-center gap-1">
          <span
            v-if="viewAlbum.isFavorite"
            class="inline-flex h-5 w-5 shrink-0 items-center justify-center rounded-md bg-rose-500/90 text-white shadow-sm backdrop-blur-md"
            title="已收藏套图"
          >
            <Heart class="h-3 w-3 fill-current" />
          </span>
          <span
            v-if="viewAlbum.issueCode"
            class="truncate rounded-md bg-black/70 px-2 py-0.5 font-mono text-[11px] font-medium text-zinc-200 backdrop-blur-md"
          >
            {{ viewAlbum.issueCode }}
          </span>
        </div>

        <div class="flex shrink-0 items-center gap-1">
          <span
            v-if="viewAlbum.imageCount > 0"
            class="rounded-md bg-black/70 px-1.5 py-0.5 text-[11px] font-medium text-zinc-200 backdrop-blur-md"
          >
            {{ viewAlbum.imageCount }}P
          </span>
          <span
            v-if="viewAlbum.videoCount > 0"
            class="inline-flex items-center gap-0.5 rounded-md bg-accent/90 px-1.5 py-0.5 text-[11px] font-semibold text-white backdrop-blur-md"
          >
            <Film class="h-3 w-3" />
            {{ viewAlbum.videoCount }}V
          </span>
        </div>
      </div>

      <!-- 底部二级分类、移动端切帧预览按钮与阅读状态角标 -->
      <div class="absolute inset-x-2.5 bottom-2.5 flex items-center justify-between gap-1.5">
        <div class="flex min-w-0 items-center gap-1">
          <button
            v-if="previewIds.length > 1"
            type="button"
            class="inline-flex shrink-0 items-center gap-1 rounded-md bg-black/70 px-1.5 py-0.5 font-mono text-[10px] text-zinc-200 backdrop-blur-md transition hover:bg-accent hover:text-white md:hidden"
            title="点击快速翻看套图内代表画面"
            @click.prevent.stop="cycleFrameManually"
          >
            <Images class="h-2.5 w-2.5" />
            <span>{{ activeFrameIdx + 1 }}/{{ previewIds.length }}</span>
          </button>

          <span
            v-if="viewAlbum.collectionName"
            class="truncate rounded-md bg-black/65 px-2 py-0.5 text-[10px] text-zinc-300 backdrop-blur-md"
          >
            {{ viewAlbum.collectionName }}
          </span>
        </div>

        <span
          v-if="viewAlbum.readStatus === 2"
          class="inline-flex shrink-0 items-center gap-0.5 rounded-md bg-emerald-500/85 px-1.5 py-0.5 text-[10px] font-semibold text-zinc-950 backdrop-blur-md"
        >
          <Check class="h-2.5 w-2.5" />
          已读
        </span>
        <span
          v-else-if="viewAlbum.readStatus === 1"
          class="shrink-0 rounded-md bg-black/75 px-1.5 py-0.5 font-mono text-[10px] text-accent backdrop-blur-md"
        >
          {{ viewAlbum.lastReadIndex + 1 }}/{{ totalMediaCount }}
        </span>
      </div>

      <!-- 阅读中底部细进度条 -->
      <div v-if="viewAlbum.readStatus === 1" class="absolute inset-x-0 bottom-0 h-1 bg-black/60">
        <div class="h-full bg-accent transition-all" :style="{ width: `${readProgressPct}%` }" />
      </div>
    </div>

    <div class="flex flex-1 flex-col justify-between p-3.5">
      <div>
        <h3
          class="line-clamp-2 text-sm font-medium leading-snug text-zinc-100 transition-colors group-hover:text-accent"
          :title="viewAlbum.rawDirName"
        >
          {{ viewAlbum.themeTitle }}
        </h3>
      </div>

      <div class="mt-2.5 flex items-center justify-between gap-2 text-xs text-zinc-400">
        <span v-if="showCoser && viewAlbum.coserName" class="truncate font-medium text-zinc-300">
          {{ viewAlbum.coserName }}
        </span>
        <span v-else class="truncate text-[11px] text-zinc-500">
          {{ viewAlbum.declaredSpec || '' }}
        </span>
        <span class="shrink-0 text-[11px] text-zinc-500">
          {{ formatBytes(viewAlbum.totalSizeBytes) }}
        </span>
      </div>
    </div>
  </RouterLink>
</template>
