<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { RouterLink, useRoute, useRouter } from 'vue-router'
import {
  ArrowLeft,
  Columns2,
  ScrollText,
  Film,
  Image as ImageIcon,
  Play,
  FolderOpen,
  LayoutGrid,
} from '@lucide/vue'
import { fetchAlbumDetail, type AlbumDetail, type MediaItem } from '@/api/client'
import LightboxViewer from '@/components/reader/LightboxViewer.vue'
import WebtoonReader from '@/components/reader/WebtoonReader.vue'
import { formatBytes, formatDuration, mediaThumbUrl } from '@/utils/format'

const route = useRoute()
const router = useRouter()

const albumId = computed(() => Number(route.params.id))
const album = ref<AlbumDetail | null>(null)
const loading = ref(true)
const errorMsg = ref('')

// 子分组与媒体类型筛选
const selectedSectionId = ref<number | 'all' | 'root'>('all')
const mediaTypeFilter = ref<'all' | 'image' | 'video'>('all')
const denseGrid = ref(false)

// 双模阅读器打开状态
const readerMode = ref<'closed' | 'lightbox' | 'webtoon'>('closed')
const readerStartIndex = ref(0)

// 渐进式挂载控制（保证单套 1100+ 张图首屏秒开）
const BATCH_STEP = 120
const visibleLimit = ref(BATCH_STEP)
const loadMoreTrigger = ref<HTMLElement | null>(null)
let bottomObserver: IntersectionObserver | null = null

const hasRootDirectMedia = computed(() => {
  if (!album.value) return false
  return album.value.mediaItems.some((m) => m.sectionId === null)
})

const filteredItems = computed<MediaItem[]>(() => {
  if (!album.value) return []
  return album.value.mediaItems.filter((item) => {
    if (selectedSectionId.value === 'root' && item.sectionId !== null) return false
    if (
      typeof selectedSectionId.value === 'number' &&
      item.sectionId !== selectedSectionId.value
    ) {
      return false
    }
    if (mediaTypeFilter.value === 'image' && item.mediaType !== 'image') return false
    if (mediaTypeFilter.value === 'video' && item.mediaType !== 'video') return false
    return true
  })
})

const displayedGridItems = computed(() => filteredItems.value.slice(0, visibleLimit.value))

watch([selectedSectionId, mediaTypeFilter], () => {
  visibleLimit.value = BATCH_STEP
})

async function loadAlbum() {
  if (!albumId.value) return
  loading.value = true
  errorMsg.value = ''
  try {
    album.value = await fetchAlbumDetail(albumId.value)
    selectedSectionId.value = 'all'
    mediaTypeFilter.value = 'all'
    visibleLimit.value = BATCH_STEP
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : '加载套图失败'
  } finally {
    loading.value = false
    nextTick(() => setupBottomObserver())
  }
}

function setupBottomObserver() {
  bottomObserver?.disconnect()
  if (!loadMoreTrigger.value) return
  bottomObserver = new IntersectionObserver(
    (entries) => {
      if (entries[0]?.isIntersecting && visibleLimit.value < filteredItems.value.length) {
        visibleLimit.value += BATCH_STEP
      }
    },
    { rootMargin: '600px 0px' },
  )
  bottomObserver.observe(loadMoreTrigger.value)
}

function openReader(mode: 'lightbox' | 'webtoon', indexInFiltered = 0) {
  if (filteredItems.value.length === 0) return
  readerStartIndex.value = Math.max(0, Math.min(filteredItems.value.length - 1, indexInFiltered))
  readerMode.value = mode
}

function openFirstVideo() {
  const idx = filteredItems.value.findIndex((m) => m.mediaType === 'video')
  if (idx >= 0) {
    openReader('lightbox', idx)
  } else if (album.value) {
    mediaTypeFilter.value = 'all'
    selectedSectionId.value = 'all'
    nextTick(() => {
      const fullIdx = filteredItems.value.findIndex((m) => m.mediaType === 'video')
      if (fullIdx >= 0) openReader('lightbox', fullIdx)
    })
  }
}

function switchToWebtoon(idx: number) {
  readerStartIndex.value = idx
  readerMode.value = 'webtoon'
}

function switchToLightbox(idx: number) {
  readerStartIndex.value = idx
  readerMode.value = 'lightbox'
}

watch(albumId, () => {
  readerMode.value = 'closed'
  loadAlbum()
})

onMounted(() => {
  loadAlbum()
})

onBeforeUnmount(() => {
  bottomObserver?.disconnect()
})
</script>

<template>
  <div class="mx-auto max-w-7xl px-4 py-6 sm:px-6 lg:px-8">
    <!-- 顶部返回导航 -->
    <div class="flex items-center justify-between gap-2">
      <button
        type="button"
        class="inline-flex items-center gap-1.5 text-xs font-medium text-zinc-400 transition hover:text-white"
        @click="router.back()"
      >
        <ArrowLeft class="h-4 w-4" />
        返回上一页
      </button>

      <RouterLink
        v-if="album"
        :to="`/cosers/${album.coserId}`"
        class="text-xs font-medium text-accent hover:underline"
      >
        查看 {{ album.coserName }} 的全部作品 →
      </RouterLink>
    </div>

    <div v-if="loading" class="py-20 text-center text-sm text-zinc-500">正在加载套图内容...</div>

    <div
      v-else-if="errorMsg"
      class="mt-6 rounded-2xl border border-rose-500/30 bg-rose-500/10 p-8 text-center text-sm text-rose-300"
    >
      {{ errorMsg }}
    </div>

    <template v-else-if="album">
      <!-- 套图头部信息与双模式一键开读卡片 -->
      <section
        class="mt-4 flex flex-col gap-5 rounded-2xl border border-canvas-border bg-canvas-card p-5 sm:flex-row sm:items-center sm:p-6"
      >
        <div
          v-if="album.coverMediaId"
          class="mx-auto h-36 w-28 shrink-0 overflow-hidden rounded-xl bg-zinc-900 shadow-lg sm:mx-0"
        >
          <img
            :src="mediaThumbUrl(album.coverMediaId)"
            :alt="album.themeTitle"
            class="h-full w-full object-cover"
          />
        </div>

        <div class="min-w-0 flex-1">
          <div class="flex flex-wrap items-center gap-2">
            <RouterLink
              :to="`/cosers/${album.coserId}`"
              class="rounded-lg bg-accent/15 px-2.5 py-0.5 text-xs font-semibold text-accent transition hover:bg-accent hover:text-white"
            >
              {{ album.coserName }}
            </RouterLink>
            <span
              v-if="album.collectionName"
              class="rounded-lg bg-zinc-800 px-2.5 py-0.5 text-xs text-zinc-300"
            >
              {{ album.collectionName }}
            </span>
            <span
              v-if="album.issueCode"
              class="rounded-lg border border-zinc-700 px-2 py-0.5 font-mono text-xs text-zinc-300"
            >
              {{ album.issueCode }}
            </span>
          </div>

          <h1 class="mt-2.5 text-xl font-bold leading-snug text-white sm:text-2xl">
            {{ album.themeTitle }}
          </h1>
          <p class="mt-1 truncate font-mono text-xs text-zinc-500" :title="album.relPath">
            <FolderOpen class="mr-1 inline h-3.5 w-3.5 align-text-bottom" />
            {{ album.relPath }}
          </p>

          <div class="mt-3 flex flex-wrap items-center gap-x-4 gap-y-1 text-xs text-zinc-300">
            <span class="inline-flex items-center gap-1">
              <ImageIcon class="h-3.5 w-3.5 text-sky-400" />
              <strong class="text-white">{{ album.imageCount }}</strong> 张图片
            </span>
            <span v-if="album.videoCount > 0" class="inline-flex items-center gap-1">
              <Film class="h-3.5 w-3.5 text-emerald-400" />
              <strong class="text-emerald-400">{{ album.videoCount }}</strong> 个视频
            </span>
            <span class="text-zinc-400">总体积 {{ formatBytes(album.totalSizeBytes) }}</span>
          </div>

          <!-- 阅读模式快捷启动栏 -->
          <div class="mt-4 flex flex-wrap items-center gap-2.5">
            <button
              type="button"
              :disabled="filteredItems.length === 0"
              class="inline-flex items-center gap-2 rounded-xl bg-accent px-4 py-2 text-xs font-semibold text-white shadow-lg shadow-accent/20 transition hover:bg-accent-hover disabled:opacity-50"
              @click="openReader('lightbox', 0)"
            >
              <Columns2 class="h-4 w-4" />
              灯箱翻页阅读
            </button>

            <button
              type="button"
              :disabled="filteredItems.length === 0"
              class="inline-flex items-center gap-2 rounded-xl border border-zinc-700 bg-zinc-800/80 px-4 py-2 text-xs font-semibold text-zinc-100 transition hover:border-accent hover:text-accent disabled:opacity-50"
              @click="openReader('webtoon', 0)"
            >
              <ScrollText class="h-4 w-4" />
              条漫下拉看全套
            </button>

            <button
              v-if="album.videoCount > 0"
              type="button"
              class="inline-flex items-center gap-1.5 rounded-xl border border-emerald-500/30 bg-emerald-500/15 px-3.5 py-2 text-xs font-medium text-emerald-300 transition hover:bg-emerald-500/25"
              @click="openFirstVideo"
            >
              <Play class="h-3.5 w-3.5" />
              播放视频 ({{ album.videoCount }})
            </button>
          </div>
        </div>
      </section>

      <!-- 子分组切换栏（正片 / 自拍 / SP / 原片）与媒体类型过滤 -->
      <section class="mt-6 flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
        <div class="flex items-center gap-1.5 overflow-x-auto pb-1">
          <button
            type="button"
            class="shrink-0 rounded-full px-3.5 py-1.5 text-xs font-medium transition"
            :class="
              selectedSectionId === 'all'
                ? 'bg-accent text-white'
                : 'border border-canvas-border bg-canvas-card text-zinc-300 hover:border-zinc-600'
            "
            @click="selectedSectionId = 'all'"
          >
            全部 ({{ album.mediaItems.length }})
          </button>

          <button
            v-if="album.sections.length > 0 && hasRootDirectMedia"
            type="button"
            class="shrink-0 rounded-full px-3.5 py-1.5 text-xs font-medium transition"
            :class="
              selectedSectionId === 'root'
                ? 'bg-accent text-white'
                : 'border border-canvas-border bg-canvas-card text-zinc-300 hover:border-zinc-600'
            "
            @click="selectedSectionId = 'root'"
          >
            主目录
          </button>

          <button
            v-for="sec in album.sections"
            :key="sec.id"
            type="button"
            class="shrink-0 rounded-full px-3.5 py-1.5 text-xs font-medium transition"
            :class="
              selectedSectionId === sec.id
                ? 'bg-accent text-white'
                : 'border border-canvas-border bg-canvas-card text-zinc-300 hover:border-zinc-600'
            "
            @click="selectedSectionId = sec.id"
          >
            {{ sec.name }} ({{ sec.mediaCount }})
          </button>
        </div>

        <div class="flex items-center gap-2 self-end sm:self-auto">
          <!-- 图片/视频筛选（仅在混排套图下展示） -->
          <div
            v-if="album.imageCount > 0 && album.videoCount > 0"
            class="flex items-center gap-1 rounded-xl border border-canvas-border bg-canvas-card p-1"
          >
            <button
              type="button"
              class="rounded-lg px-2.5 py-1 text-xs font-medium transition"
              :class="mediaTypeFilter === 'all' ? 'bg-zinc-700 text-white' : 'text-zinc-400'"
              @click="mediaTypeFilter = 'all'"
            >
              全部
            </button>
            <button
              type="button"
              class="rounded-lg px-2.5 py-1 text-xs font-medium transition"
              :class="mediaTypeFilter === 'image' ? 'bg-zinc-700 text-white' : 'text-zinc-400'"
              @click="mediaTypeFilter = 'image'"
            >
              图片
            </button>
            <button
              type="button"
              class="rounded-lg px-2.5 py-1 text-xs font-medium transition"
              :class="mediaTypeFilter === 'video' ? 'bg-zinc-700 text-white' : 'text-zinc-400'"
              @click="mediaTypeFilter = 'video'"
            >
              视频
            </button>
          </div>

          <!-- 紧凑/标准网格切换 -->
          <button
            type="button"
            class="inline-flex items-center gap-1 rounded-xl border border-canvas-border bg-canvas-card px-2.5 py-1.5 text-xs text-zinc-300 hover:border-zinc-600"
            title="切换缩略图网格密度"
            @click="denseGrid = !denseGrid"
          >
            <LayoutGrid class="h-3.5 w-3.5" />
            <span>{{ denseGrid ? '紧凑' : '舒适' }}</span>
          </button>
        </div>
      </section>

      <!-- 缩略图挑图网格 -->
      <section class="mt-4">
        <div
          class="grid gap-2.5 sm:gap-3.5"
          :class="
            denseGrid
              ? 'grid-cols-3 sm:grid-cols-4 md:grid-cols-6 lg:grid-cols-8'
              : 'grid-cols-2 sm:grid-cols-3 md:grid-cols-4 lg:grid-cols-6'
          "
        >
          <button
            v-for="(item, idx) in displayedGridItems"
            :key="item.id"
            type="button"
            class="group relative aspect-[3/4] w-full overflow-hidden rounded-xl border border-canvas-border text-left transition hover:border-accent/80 hover:shadow-lg"
            :style="{ backgroundColor: item.dominantColor || '#18181d' }"
            @click="openReader('lightbox', idx)"
          >
            <img
              :src="mediaThumbUrl(item.id)"
              :alt="item.fileName"
              loading="lazy"
              decoding="async"
              class="h-full w-full object-cover transition duration-300 group-hover:scale-105"
            />

            <!-- 序号微标 -->
            <span
              class="absolute left-1.5 top-1.5 rounded bg-black/60 px-1.5 py-0.5 font-mono text-[10px] text-zinc-300 backdrop-blur-sm"
            >
              {{ idx + 1 }}
            </span>

            <!-- 视频角标与中央播放指示 -->
            <template v-if="item.mediaType === 'video'">
              <div class="absolute inset-0 flex items-center justify-center bg-black/25">
                <div
                  class="flex h-10 w-10 items-center justify-center rounded-full bg-accent/90 text-white shadow-md transition group-hover:scale-110"
                >
                  <Play class="ml-0.5 h-4 w-4" />
                </div>
              </div>
              <span
                class="absolute bottom-1.5 right-1.5 rounded bg-black/75 px-1.5 py-0.5 font-mono text-[10px] font-medium text-emerald-300"
              >
                {{ item.durationSec ? formatDuration(item.durationSec) : 'VIDEO' }}
              </span>
            </template>
          </button>
        </div>

        <!-- 滚动自动续接哨兵 -->
        <div
          ref="loadMoreTrigger"
          class="py-6 text-center text-xs text-zinc-500"
        >
          <span v-if="visibleLimit < filteredItems.length">
            正在加载更多缩略图 ({{ displayedGridItems.length }} / {{ filteredItems.length }})...
          </span>
          <span v-else-if="filteredItems.length > 0">
            已展示全部 {{ filteredItems.length }} 项媒体
          </span>
        </div>
      </section>

      <!-- 模式一：全屏灯箱查看器 -->
      <LightboxViewer
        v-if="readerMode === 'lightbox'"
        :items="filteredItems"
        :start-index="readerStartIndex"
        :album-title="album.themeTitle"
        @close="readerMode = 'closed'"
        @switch-to-webtoon="switchToWebtoon"
      />

      <!-- 模式二：全屏条漫纵向连续阅读器 -->
      <WebtoonReader
        v-if="readerMode === 'webtoon'"
        :items="filteredItems"
        :start-index="readerStartIndex"
        :album-title="album.themeTitle"
        @close="readerMode = 'closed'"
        @switch-to-lightbox="switchToLightbox"
      />
    </template>
  </div>
</template>
