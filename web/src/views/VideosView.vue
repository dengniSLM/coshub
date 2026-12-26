<script setup lang="ts">
import { onActivated, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { RouterLink, useRoute, useRouter } from 'vue-router'
import {
  Search,
  X,
  Film,
  Heart,
  Play,
  Shuffle,
  FolderKanban,
} from '@lucide/vue'
import {
  fetchCosers,
  fetchVideos,
  toggleMediaFavorite,
  type Coser,
  type MediaWithContext,
} from '@/api/client'
import PlaylistPickerModal from '@/components/PlaylistPickerModal.vue'
import LightboxViewer from '@/components/reader/LightboxViewer.vue'
import MobileFloatingNav from '@/components/MobileFloatingNav.vue'
import { formatBytes, formatDuration, mediaThumbUrl } from '@/utils/format'

defineOptions({
  name: 'VideosView',
})

const route = useRoute()
const router = useRouter()

const query = ref(typeof route.query.q === 'string' ? route.query.q : '')
const selectedCoserId = ref<number>(route.query.coserId ? Number(route.query.coserId) : 0)
const favoriteOnly = ref(route.query.favoriteOnly === 'true')
const durationBucket = ref<'' | 'short' | 'medium' | 'long'>(
  route.query.duration === 'short' ||
    route.query.duration === 'medium' ||
    route.query.duration === 'long'
    ? route.query.duration
    : '',
)
const sortBy = ref(typeof route.query.sort === 'string' ? route.query.sort : 'recent')

const videos = ref<MediaWithContext[]>([])
const total = ref(0)
const allCosers = ref<Coser[]>([])
const loading = ref(false)
const PAGE_SIZE = 48

const playerOpen = ref(false)
const playerStartIdx = ref(0)

const pickerTargetVideo = ref<MediaWithContext | null>(null)
const bannerMsg = ref('')

let debounceTimer: ReturnType<typeof setTimeout> | null = null
let suppressWatch = false

function showNotice(msg: string) {
  bannerMsg.value = msg
  setTimeout(() => {
    if (bannerMsg.value === msg) bannerMsg.value = ''
  }, 2600)
}

function resolutionLabel(v: MediaWithContext): string {
  const maxSide = Math.max(v.width || 0, v.height || 0)
  if (maxSide >= 3600) return '4K'
  if (maxSide >= 2400) return '2K'
  if (maxSide >= 1800) return '1080P'
  if (maxSide >= 1200) return '720P'
  return ''
}

function watchProgressPct(v: MediaWithContext): number {
  if (!v.lastPositionSec || v.lastPositionSec <= 1 || !v.durationSec || v.durationSec <= 0) {
    return 0
  }
  return Math.min(98, Math.max(4, Math.round((v.lastPositionSec / v.durationSec) * 100)))
}

async function loadVideos(reset = true) {
  loading.value = true
  try {
    const offset = reset ? 0 : videos.value.length
    const res = await fetchVideos({
      q: query.value.trim() || undefined,
      coserId: selectedCoserId.value || undefined,
      favoriteOnly: favoriteOnly.value,
      duration: durationBucket.value,
      sort: sortBy.value,
      limit: PAGE_SIZE,
      offset,
    })
    videos.value = reset ? res.items : [...videos.value, ...res.items]
    total.value = res.total
  } finally {
    loading.value = false
  }
}

async function loadCoserOptions() {
  try {
    const res = await fetchCosers({ sort: 'albums' })
    allCosers.value = res.items.filter((c) => c.videoCount > 0)
  } catch {
    // ignore coser filter options error
  }
}

function syncUrlQuery() {
  const nextQuery: Record<string, string> = {}
  if (query.value.trim()) nextQuery.q = query.value.trim()
  if (selectedCoserId.value > 0) nextQuery.coserId = String(selectedCoserId.value)
  if (favoriteOnly.value) nextQuery.favoriteOnly = 'true'
  if (durationBucket.value) nextQuery.duration = durationBucket.value
  if (sortBy.value !== 'recent') nextQuery.sort = sortBy.value
  router.replace({ query: nextQuery })
}

function openVideoPlayer(idx: number) {
  if (videos.value.length === 0) return
  playerStartIdx.value = idx
  playerOpen.value = true
}

async function shuffleAndPlayAll() {
  suppressWatch = true
  sortBy.value = 'random'
  suppressWatch = false
  syncUrlQuery()
  await loadVideos(true)
  if (videos.value.length > 0) {
    openVideoPlayer(0)
  }
}

async function handleToggleVideoFav(v: MediaWithContext) {
  const res = await toggleMediaFavorite(v.id)
  v.isFavorite = res.isFavorite
}

watch([selectedCoserId, favoriteOnly, durationBucket, sortBy], () => {
  if (suppressWatch) return
  syncUrlQuery()
  loadVideos(true)
})

watch(query, () => {
  if (suppressWatch) return
  if (debounceTimer) clearTimeout(debounceTimer)
  debounceTimer = setTimeout(() => {
    syncUrlQuery()
    loadVideos(true)
  }, 220)
})

onMounted(() => {
  loadVideos(true)
  loadCoserOptions()
})

onActivated(() => {
  const nextQ = typeof route.query.q === 'string' ? route.query.q : ''
  if (nextQ !== query.value) {
    suppressWatch = true
    query.value = nextQ
    suppressWatch = false
    loadVideos(true)
  }
})

onBeforeUnmount(() => {
  if (debounceTimer) clearTimeout(debounceTimer)
})
</script>

<template>
  <div class="mx-auto max-w-7xl px-4 py-6 sm:px-6 lg:px-8">
    <div class="flex flex-col gap-4 lg:flex-row lg:items-end lg:justify-between">
      <div>
        <h1 class="inline-flex items-center gap-2.5 text-2xl font-bold tracking-tight text-white sm:text-3xl">
          <Film class="h-7 w-7 text-emerald-400" />
          <span>视频馆</span>
        </h1>
        <p class="mt-1 text-xs text-zinc-400 sm:text-sm">
          跨套图聚合全库 <span class="font-semibold text-zinc-200">{{ total.toLocaleString() }}</span> 个视频，支持自动连播、转码精准拖拽与一键收入播单
        </p>
      </div>

      <div class="flex flex-wrap items-center gap-2">
        <button
          type="button"
          :disabled="loading"
          class="inline-flex items-center gap-1.5 rounded-xl border border-canvas-border bg-canvas-card px-3.5 py-2 text-xs font-medium text-zinc-200 transition hover:border-amber-400/50 hover:text-amber-300 disabled:opacity-50"
          @click="shuffleAndPlayAll"
        >
          <Shuffle class="h-3.5 w-3.5 text-amber-400" />
          <span>随机洗牌连播</span>
        </button>

        <button
          v-if="videos.length > 0"
          type="button"
          class="inline-flex items-center gap-1.5 rounded-xl bg-accent px-4 py-2 text-xs font-semibold text-white shadow-lg shadow-accent/20 transition hover:bg-accent-hover"
          @click="openVideoPlayer(0)"
        >
          <Play class="h-3.5 w-3.5" />
          <span>全屏连续刷片</span>
        </button>
      </div>
    </div>

    <div
      v-if="bannerMsg"
      class="mt-4 rounded-xl border border-emerald-500/35 bg-emerald-500/10 px-4 py-2.5 text-xs font-medium text-emerald-300"
    >
      {{ bannerMsg }}
    </div>

    <!-- 多维筛选与排序工具栏 -->
    <div class="mt-5 flex flex-col gap-2.5 sm:flex-row sm:flex-wrap sm:items-center">
      <div class="relative w-full sm:w-64">
        <Search class="pointer-events-none absolute left-3 top-1/2 h-4 w-4 -translate-y-1/2 text-zinc-400" />
        <input
          v-model="query"
          type="search"
          placeholder="搜视频名、作品主题或 Coser..."
          class="w-full rounded-xl border border-canvas-border bg-canvas-card py-2 pl-9 pr-8 text-sm text-white placeholder-zinc-500 outline-none transition focus:border-accent"
        />
        <button
          v-if="query"
          type="button"
          class="absolute right-2 top-1/2 -translate-y-1/2 p-1 text-zinc-400 hover:text-white"
          @click="query = ''"
        >
          <X class="h-3.5 w-3.5" />
        </button>
      </div>

      <select
        v-if="allCosers.length > 0"
        v-model.number="selectedCoserId"
        class="rounded-xl border border-canvas-border bg-canvas-card px-3 py-2 text-xs text-zinc-200 outline-none focus:border-accent"
      >
        <option :value="0">全部含视频 Coser ({{ allCosers.length }})</option>
        <option v-for="c in allCosers" :key="c.id" :value="c.id">
          {{ c.name }} ({{ c.videoCount }}V)
        </option>
      </select>

      <button
        type="button"
        class="inline-flex items-center justify-center gap-1.5 rounded-xl border px-3 py-2 text-xs font-medium transition"
        :class="
          favoriteOnly
            ? 'border-rose-500/50 bg-rose-500/15 text-rose-400'
            : 'border-canvas-border bg-canvas-card text-zinc-300 hover:border-zinc-600'
        "
        @click="favoriteOnly = !favoriteOnly"
      >
        <Heart class="h-3.5 w-3.5" :class="{ 'fill-current': favoriteOnly }" />
        仅看精选
      </button>

      <!-- 时长分段胶囊 -->
      <div class="flex items-center gap-1 rounded-xl border border-canvas-border bg-canvas-card p-1">
        <button
          type="button"
          class="rounded-lg px-2.5 py-1.5 text-xs font-medium transition"
          :class="durationBucket === '' ? 'bg-accent text-white' : 'text-zinc-400 hover:text-zinc-200'"
          @click="durationBucket = ''"
        >
          全部时长
        </button>
        <button
          type="button"
          class="rounded-lg px-2.5 py-1.5 text-xs font-medium transition"
          :class="durationBucket === 'short' ? 'bg-accent text-white' : 'text-zinc-400 hover:text-zinc-200'"
          @click="durationBucket = 'short'"
        >
          &lt;1分钟
        </button>
        <button
          type="button"
          class="rounded-lg px-2.5 py-1.5 text-xs font-medium transition"
          :class="durationBucket === 'medium' ? 'bg-accent text-white' : 'text-zinc-400 hover:text-zinc-200'"
          @click="durationBucket = 'medium'"
        >
          1~5分钟
        </button>
        <button
          type="button"
          class="rounded-lg px-2.5 py-1.5 text-xs font-medium transition"
          :class="durationBucket === 'long' ? 'bg-accent text-white' : 'text-zinc-400 hover:text-zinc-200'"
          @click="durationBucket = 'long'"
        >
          &gt;5分钟
        </button>
      </div>

      <select
        v-model="sortBy"
        class="rounded-xl border border-canvas-border bg-canvas-card px-3 py-2 text-xs text-zinc-200 outline-none focus:border-accent"
      >
        <option value="recent">最新入库</option>
        <option value="last_played">在看 / 最近观看</option>
        <option value="duration">时长最长</option>
        <option value="size">体积最大</option>
        <option value="random">随机打乱</option>
      </select>
    </div>

    <!-- 视频海报墙 -->
    <div
      v-if="videos.length === 0 && !loading"
      class="mt-10 rounded-2xl border border-canvas-border bg-canvas-card/50 py-16 text-center text-sm text-zinc-500"
    >
      未找到符合筛选条件的视频
    </div>

    <div
      v-else
      class="mt-6 grid grid-cols-1 gap-4 sm:grid-cols-2 md:grid-cols-3 lg:grid-cols-4"
    >
      <div
        v-for="(vid, idx) in videos"
        :key="vid.id"
        class="group flex flex-col overflow-hidden rounded-2xl border border-canvas-border bg-canvas-card transition hover:-translate-y-0.5 hover:border-zinc-700 hover:shadow-xl"
      >
        <div
          class="relative aspect-video w-full cursor-pointer overflow-hidden bg-zinc-900"
          :style="{ backgroundColor: vid.dominantColor || '#141418' }"
          @click="openVideoPlayer(idx)"
        >
          <img
            :src="mediaThumbUrl(vid.id)"
            :alt="vid.fileName"
            loading="lazy"
            decoding="async"
            class="h-full w-full object-cover transition duration-500 group-hover:scale-105"
          />

          <div class="pointer-events-none absolute inset-0 flex items-center justify-center bg-black/25 transition group-hover:bg-black/15">
            <div class="flex h-11 w-11 items-center justify-center rounded-full bg-accent/90 text-white shadow-lg transition group-hover:scale-110">
              <Play class="ml-0.5 h-4 w-4" />
            </div>
          </div>

          <!-- 左上角清晰度与编码徽标 -->
          <div class="absolute left-2.5 top-2.5 flex items-center gap-1">
            <span
              v-if="resolutionLabel(vid)"
              class="rounded bg-black/75 px-1.5 py-0.5 font-mono text-[10px] font-semibold text-amber-300 backdrop-blur-sm"
            >
              {{ resolutionLabel(vid) }}
            </span>
            <span
              v-if="vid.videoCodec"
              class="rounded bg-black/65 px-1.5 py-0.5 font-mono text-[10px] uppercase text-zinc-300 backdrop-blur-sm"
            >
              {{ vid.videoCodec }}
            </span>
          </div>

          <!-- 右上角红心精选与收入播单快捷按钮 -->
          <div class="absolute right-2 top-2 z-10 flex items-center gap-1">
            <button
              type="button"
              class="rounded-lg bg-black/60 p-1.5 text-zinc-200 opacity-85 backdrop-blur-sm transition hover:bg-accent hover:text-white sm:opacity-0 sm:group-hover:opacity-100"
              title="收入主题播单"
              @click.stop="pickerTargetVideo = vid"
            >
              <FolderKanban class="h-3.5 w-3.5" />
            </button>

            <button
              type="button"
              class="rounded-lg p-1.5 backdrop-blur-sm transition"
              :class="
                vid.isFavorite
                  ? 'bg-rose-500 text-white opacity-100'
                  : 'bg-black/60 text-zinc-200 opacity-85 hover:bg-rose-500 hover:text-white sm:opacity-0 sm:group-hover:opacity-100'
              "
              title="精选此视频"
              @click.stop="handleToggleVideoFav(vid)"
            >
              <Heart class="h-3.5 w-3.5" :class="{ 'fill-current': vid.isFavorite }" />
            </button>
          </div>

          <!-- 右下角时长与文件大小 -->
          <div class="absolute bottom-2 right-2 flex items-center gap-1.5">
            <span class="rounded bg-black/70 px-1.5 py-0.5 font-mono text-[10px] text-zinc-300">
              {{ formatBytes(vid.fileSizeBytes) }}
            </span>
            <span class="rounded bg-black/80 px-1.5 py-0.5 font-mono text-[11px] font-semibold text-emerald-300">
              {{ vid.durationSec ? formatDuration(vid.durationSec) : 'VIDEO' }}
            </span>
          </div>

          <!-- 上次播放进度细条 -->
          <div v-if="watchProgressPct(vid) > 0" class="absolute inset-x-0 bottom-0 h-1 bg-black/65">
            <div class="h-full bg-emerald-400" :style="{ width: `${watchProgressPct(vid)}%` }" />
          </div>
        </div>

        <div class="flex flex-1 flex-col justify-between p-3.5">
          <div
            class="cursor-pointer truncate text-xs font-semibold text-white hover:text-accent sm:text-sm"
            :title="vid.fileName"
            @click="openVideoPlayer(idx)"
          >
            {{ vid.albumTitle }} · {{ vid.fileName }}
          </div>

          <div class="mt-2 flex items-center justify-between gap-2 text-xs text-zinc-400">
            <RouterLink
              :to="`/cosers/${vid.coserId}`"
              class="truncate font-medium text-zinc-300 hover:text-accent"
            >
              {{ vid.coserName }}
            </RouterLink>
            <RouterLink
              :to="`/albums/${vid.albumId}`"
              class="shrink-0 text-[11px] text-zinc-500 hover:text-accent hover:underline"
            >
              看原套图 →
            </RouterLink>
          </div>
        </div>
      </div>
    </div>

    <div v-if="videos.length < total && sortBy !== 'random'" class="mt-8 text-center">
      <button
        type="button"
        :disabled="loading"
        class="rounded-xl border border-canvas-border bg-canvas-card px-6 py-2.5 text-xs font-medium text-zinc-200 transition hover:border-zinc-600 disabled:opacity-50"
        @click="loadVideos(false)"
      >
        {{ loading ? '正在加载...' : `加载更多 (${videos.length} / ${total})` }}
      </button>
    </div>

    <!-- 收入主题播单弹窗 -->
    <PlaylistPickerModal
      :open="Boolean(pickerTargetVideo)"
      :media-ids="pickerTargetVideo ? [pickerTargetVideo.id] : undefined"
      :summary-label="pickerTargetVideo ? `将视频「${pickerTargetVideo.fileName}」收入播单` : ''"
      @close="pickerTargetVideo = null"
      @added="(name) => showNotice(`已收入播单「${name}」`)"
    />

    <!-- 全屏流式视频连播灯箱 -->
    <LightboxViewer
      v-if="playerOpen"
      :items="videos"
      :start-index="playerStartIdx"
      album-title="视频馆连播"
      :allow-switch-webtoon="false"
      @close="playerOpen = false"
    />

    <MobileFloatingNav :show-back="false" :has-bottom-tab="true" :threshold="480" />
  </div>
</template>
