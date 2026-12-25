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
  Heart,
  Pencil,
  CheckCircle2,
  RotateCcw,
  BookmarkCheck,
  X,
} from '@lucide/vue'
import {
  fetchAlbumDetail,
  patchAlbum,
  toggleAlbumFavorite,
  toggleMediaFavorite,
  updateAlbumProgress,
  type AlbumDetail,
  type MediaItem,
} from '@/api/client'
import LightboxViewer from '@/components/reader/LightboxViewer.vue'
import WebtoonReader from '@/components/reader/WebtoonReader.vue'
import MobileFloatingNav from '@/components/MobileFloatingNav.vue'
import { formatBytes, formatDuration, mediaThumbUrl } from '@/utils/format'
import { smartBack, useUiSyncStore } from '@/stores/uiSync'

defineOptions({
  name: 'AlbumDetailView',
})

const route = useRoute()
const router = useRouter()
const uiSyncStore = useUiSyncStore()

const albumId = computed(() => Number(route.params.id))
const album = ref<AlbumDetail | null>(null)
const loading = ref(true)
const errorMsg = ref('')

const selectedSectionId = ref<number | 'all' | 'root'>('all')
const mediaTypeFilter = ref<'all' | 'image' | 'video'>('all')
const denseGrid = ref(false)

const readerMode = ref<'closed' | 'lightbox' | 'webtoon'>('closed')
const readerStartIndex = ref(0)
const lastViewedFilteredIdx = ref<number | null>(null)
const highlightedGridIdx = ref<number | null>(null)
let highlightTimer: ReturnType<typeof setTimeout> | null = null

// 编辑套图元数据弹窗状态
const showEditModal = ref(false)
const editTheme = ref('')
const editIssue = ref('')
const editTagsText = ref('')
const savingEdit = ref(false)

const BATCH_STEP = 120
const visibleLimit = ref(BATCH_STEP)
const loadMoreTrigger = ref<HTMLElement | null>(null)
let bottomObserver: IntersectionObserver | null = null
let progressTimer: ReturnType<typeof setTimeout> | null = null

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

const canContinueReading = computed(() => {
  if (!album.value) return false
  return album.value.readStatus === 1 && album.value.lastReadIndex > 0
})

watch([selectedSectionId, mediaTypeFilter], () => {
  visibleLimit.value = BATCH_STEP
})

function syncMobileHeader() {
  if (!album.value) {
    uiSyncStore.setDetailHeader({
      title: '套图加载中...',
      subtitle: '',
      fallbackPath: '/albums',
    })
    return
  }
  const subParts: string[] = []
  if (album.value.coserName) subParts.push(album.value.coserName)
  if (album.value.imageCount > 0) subParts.push(`${album.value.imageCount}P`)
  if (album.value.videoCount > 0) subParts.push(`${album.value.videoCount}V`)
  uiSyncStore.setDetailHeader({
    title: album.value.themeTitle,
    subtitle: subParts.join(' · '),
    fallbackPath: album.value.coserId ? `/cosers/${album.value.coserId}` : '/albums',
  })
}

async function loadAlbum() {
  if (!albumId.value) return
  loading.value = true
  errorMsg.value = ''
  syncMobileHeader()
  try {
    album.value = await fetchAlbumDetail(albumId.value)
    selectedSectionId.value = 'all'
    mediaTypeFilter.value = 'all'
    visibleLimit.value = BATCH_STEP
    syncMobileHeader()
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
  const clamped = Math.max(0, Math.min(filteredItems.value.length - 1, indexInFiltered))
  readerStartIndex.value = clamped
  lastViewedFilteredIdx.value = clamped
  readerMode.value = mode
}

function handleCloseReader() {
  readerMode.value = 'closed'
  const targetIdx = lastViewedFilteredIdx.value
  if (targetIdx === null || targetIdx < 0) return

  if (targetIdx >= visibleLimit.value) {
    visibleLimit.value = Math.min(filteredItems.value.length, targetIdx + BATCH_STEP)
  }

  highlightedGridIdx.value = targetIdx
  if (highlightTimer) clearTimeout(highlightTimer)
  highlightTimer = setTimeout(() => {
    highlightedGridIdx.value = null
  }, 2200)

  nextTick(() => {
    const el = document.querySelector<HTMLElement>(`[data-grid-idx="${targetIdx}"]`)
    if (!el) return
    const rect = el.getBoundingClientRect()
    if (rect.top < 76 || rect.bottom > window.innerHeight - 36) {
      el.scrollIntoView({ block: 'center', behavior: 'auto' })
    }
  })
}

function continueFromLastProgress() {
  if (!album.value) return
  selectedSectionId.value = 'all'
  mediaTypeFilter.value = 'all'
  nextTick(() => {
    let targetIdx = album.value ? album.value.lastReadIndex : 0
    if (album.value?.lastReadMediaId) {
      const found = filteredItems.value.findIndex((m) => m.id === album.value?.lastReadMediaId)
      if (found >= 0) targetIdx = found
    }
    openReader('lightbox', targetIdx)
  })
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

function handleReaderPageChange(filteredIdx: number, item: MediaItem) {
  lastViewedFilteredIdx.value = filteredIdx
  if (!album.value) return
  const globalIdx = album.value.mediaItems.findIndex((m) => m.id === item.id)
  if (globalIdx < 0) return

  const total = album.value.mediaItems.length
  const nextStatus = globalIdx >= total - 1 ? 2 : album.value.readStatus === 2 ? 2 : 1

  album.value.lastReadMediaId = item.id
  album.value.lastReadIndex = globalIdx
  album.value.readStatus = nextStatus
  uiSyncStore.patchAlbumCache(album.value.id, {
    lastReadMediaId: item.id,
    lastReadIndex: globalIdx,
    readStatus: nextStatus,
  })

  if (progressTimer) clearTimeout(progressTimer)
  const aid = album.value.id
  progressTimer = setTimeout(() => {
    updateAlbumProgress(aid, {
      lastReadMediaId: item.id,
      lastReadIndex: globalIdx,
      readStatus: nextStatus,
    }).catch(() => {})
  }, 600)
}

async function setManualReadStatus(status: 0 | 2) {
  if (!album.value) return
  const lastIdx = status === 2 ? Math.max(0, album.value.mediaItems.length - 1) : 0
  const lastMediaId = status === 2 ? (album.value.mediaItems[lastIdx]?.id ?? null) : null
  await updateAlbumProgress(album.value.id, {
    lastReadMediaId: lastMediaId,
    lastReadIndex: lastIdx,
    readStatus: status,
  })
  album.value.readStatus = status
  album.value.lastReadIndex = lastIdx
  if (status === 0) album.value.lastReadMediaId = null
  uiSyncStore.patchAlbumCache(album.value.id, {
    readStatus: status,
    lastReadIndex: lastIdx,
    lastReadMediaId: lastMediaId,
  })
}

async function handleToggleAlbumFav() {
  if (!album.value) return
  const res = await toggleAlbumFavorite(album.value.id)
  album.value.isFavorite = res.isFavorite
  uiSyncStore.patchAlbumCache(album.value.id, {
    isFavorite: res.isFavorite,
  })
}

async function handleToggleGridMediaFav(item: MediaItem) {
  const res = await toggleMediaFavorite(item.id)
  item.isFavorite = res.isFavorite
}

function openEditModal() {
  if (!album.value) return
  editTheme.value = album.value.themeTitle
  editIssue.value = album.value.issueCode
  editTagsText.value = (album.value.tags || []).join(', ')
  showEditModal.value = true
}

async function submitEdit() {
  if (!album.value || !editTheme.value.trim()) return
  savingEdit.value = true
  try {
    const tags = editTagsText.value
      .split(/[,，\s#]+/)
      .map((s) => s.trim())
      .filter(Boolean)
    album.value = await patchAlbum(album.value.id, {
      themeTitle: editTheme.value.trim(),
      issueCode: editIssue.value.trim(),
      tags,
    })
    uiSyncStore.patchAlbumCache(album.value.id, {
      themeTitle: album.value.themeTitle,
      issueCode: album.value.issueCode,
      isManualOverride: album.value.isManualOverride,
    })
    syncMobileHeader()
    showEditModal.value = false
  } finally {
    savingEdit.value = false
  }
}

function handleCoverUpdated(mediaId: number) {
  if (album.value) {
    album.value.coverMediaId = mediaId
    uiSyncStore.patchAlbumCache(album.value.id, { coverMediaId: mediaId })
  }
}

function handleBackClick() {
  const fallback = album.value?.coserId ? `/cosers/${album.value.coserId}` : '/albums'
  smartBack(router, fallback)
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
  if (progressTimer) clearTimeout(progressTimer)
  if (highlightTimer) clearTimeout(highlightTimer)
})
</script>

<template>
  <div class="mx-auto max-w-7xl px-4 py-4 sm:px-6 sm:py-6 lg:px-8">
    <div class="flex items-center justify-between gap-2">
      <button
        type="button"
        class="hidden items-center gap-1.5 text-xs font-medium text-zinc-400 transition hover:text-white md:inline-flex"
        @click="handleBackClick"
      >
        <ArrowLeft class="h-4 w-4" />
        返回上一页
      </button>

      <RouterLink
        v-if="album"
        :to="`/cosers/${album.coserId}`"
        class="ml-auto text-xs font-medium text-accent hover:underline"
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
      <!-- 套图头部信息与个性化操作卡片 -->
      <section
        class="mt-4 flex flex-col gap-5 rounded-2xl border border-canvas-border bg-canvas-card p-5 sm:flex-row sm:items-start sm:p-6"
      >
        <div
          v-if="album.coverMediaId"
          class="mx-auto h-40 w-30 shrink-0 overflow-hidden rounded-xl bg-zinc-900 shadow-lg sm:mx-0"
        >
          <img
            :src="mediaThumbUrl(album.coverMediaId)"
            :alt="album.themeTitle"
            class="h-full w-full object-cover"
          />
        </div>

        <div class="min-w-0 flex-1">
          <div class="flex flex-wrap items-center justify-between gap-2">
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
              <span
                v-if="album.readStatus === 2"
                class="inline-flex items-center gap-1 rounded-lg bg-emerald-500/15 px-2 py-0.5 text-xs font-medium text-emerald-400"
              >
                <CheckCircle2 class="h-3 w-3" />
                已看完
              </span>
            </div>

            <!-- 右上角收藏套图、标记状态与编辑按钮 -->
            <div class="flex flex-wrap items-center gap-2">
              <button
                type="button"
                class="inline-flex items-center gap-1.5 rounded-xl border px-3 py-1.5 text-xs font-medium transition"
                :class="
                  album.isFavorite
                    ? 'border-rose-500/50 bg-rose-500/15 text-rose-400'
                    : 'border-canvas-border bg-canvas-elevated text-zinc-300 hover:border-zinc-600'
                "
                @click="handleToggleAlbumFav"
              >
                <Heart class="h-3.5 w-3.5" :class="{ 'fill-current': album.isFavorite }" />
                {{ album.isFavorite ? '已收藏套图' : '收藏套图' }}
              </button>

              <button
                v-if="album.readStatus !== 2"
                type="button"
                class="inline-flex items-center gap-1 rounded-xl border border-canvas-border bg-canvas-elevated px-2.5 py-1.5 text-xs text-zinc-300 hover:border-zinc-600 hover:text-white"
                title="标记整套已读完"
                @click="setManualReadStatus(2)"
              >
                <BookmarkCheck class="h-3.5 w-3.5" />
                标为已读
              </button>
              <button
                v-else
                type="button"
                class="inline-flex items-center gap-1 rounded-xl border border-canvas-border bg-canvas-elevated px-2.5 py-1.5 text-xs text-zinc-400 hover:border-zinc-600 hover:text-white"
                title="重置阅读进度为未读"
                @click="setManualReadStatus(0)"
              >
                <RotateCcw class="h-3.5 w-3.5" />
                重置未读
              </button>

              <button
                type="button"
                class="inline-flex items-center gap-1 rounded-xl border border-canvas-border bg-canvas-elevated px-2.5 py-1.5 text-xs text-zinc-300 hover:border-zinc-600 hover:text-white"
                @click="openEditModal"
              >
                <Pencil class="h-3.5 w-3.5" />
                编辑
              </button>
            </div>
          </div>

          <h1 class="mt-2.5 text-xl font-bold leading-snug text-white sm:text-2xl">
            {{ album.themeTitle }}
          </h1>

          <!-- 自定义标签胶囊 -->
          <div v-if="album.tags && album.tags.length > 0" class="mt-2 flex flex-wrap gap-1.5">
            <RouterLink
              v-for="tag in album.tags"
              :key="tag"
              :to="{ path: '/albums', query: { q: tag } }"
              class="rounded-full border border-zinc-700 bg-zinc-800/80 px-2.5 py-0.5 text-[11px] text-zinc-300 transition hover:border-accent hover:text-accent"
            >
              #{{ tag }}
            </RouterLink>
          </div>

          <p class="mt-1.5 truncate font-mono text-xs text-zinc-500" :title="album.relPath">
            <FolderOpen class="mr-1 inline h-3.5 w-3.5 align-text-bottom" />
            {{ album.relPath }}
            <span v-if="album.isManualOverride" class="ml-2 text-amber-400/90">· 已开启重扫保护</span>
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
              v-if="canContinueReading"
              type="button"
              class="inline-flex items-center gap-2 rounded-xl bg-accent px-4 py-2 text-xs font-semibold text-white shadow-lg shadow-accent/20 transition hover:bg-accent-hover"
              @click="continueFromLastProgress"
            >
              <Play class="h-4 w-4" />
              继续上次阅读（第 {{ album.lastReadIndex + 1 }} / {{ album.mediaItems.length }} 项）
            </button>

            <button
              type="button"
              :disabled="filteredItems.length === 0"
              class="inline-flex items-center gap-2 rounded-xl px-4 py-2 text-xs font-semibold transition disabled:opacity-50"
              :class="
                canContinueReading
                  ? 'border border-zinc-700 bg-zinc-800/80 text-zinc-100 hover:border-accent hover:text-accent'
                  : 'bg-accent text-white shadow-lg shadow-accent/20 hover:bg-accent-hover'
              "
              @click="openReader('lightbox', 0)"
            >
              <Columns2 class="h-4 w-4" />
              从头灯箱翻页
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

      <!-- 子分组切换栏与媒体类型过滤 -->
      <section class="mt-6 flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
        <div class="smooth-x-scroll flex items-center gap-1.5 overflow-x-auto pb-1">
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
          <div
            v-for="(item, idx) in displayedGridItems"
            :key="item.id"
            :data-grid-idx="idx"
            class="group relative aspect-[3/4] w-full cursor-pointer overflow-hidden rounded-xl border transition hover:border-accent/80 hover:shadow-lg"
            :class="
              highlightedGridIdx === idx
                ? 'border-accent ring-2 ring-accent ring-offset-2 ring-offset-canvas'
                : 'border-canvas-border'
            "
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

            <span
              class="absolute left-1.5 top-1.5 rounded bg-black/60 px-1.5 py-0.5 font-mono text-[10px] text-zinc-300 backdrop-blur-sm"
            >
              {{ idx + 1 }}
            </span>

            <!-- 单张红心精选按钮（移动端半透明微显可直接点击，桌面端悬停浮现） -->
            <button
              type="button"
              class="absolute right-1.5 top-1.5 z-10 rounded-lg p-1.5 backdrop-blur-sm transition"
              :class="
                item.isFavorite
                  ? 'bg-rose-500 text-white opacity-100'
                  : 'bg-black/55 text-zinc-200 opacity-75 hover:bg-rose-500 hover:text-white sm:opacity-0 sm:group-hover:opacity-100'
              "
              title="精选此画面"
              @click.stop="handleToggleGridMediaFav(item)"
            >
              <Heart class="h-3 w-3" :class="{ 'fill-current': item.isFavorite }" />
            </button>

            <template v-if="item.mediaType === 'video'">
              <div class="pointer-events-none absolute inset-0 flex items-center justify-center bg-black/25">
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
          </div>
        </div>

        <div ref="loadMoreTrigger" class="py-6 text-center text-xs text-zinc-500">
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
        :album-id="album.id"
        :coser-id="album.coserId"
        @close="handleCloseReader"
        @switch-to-webtoon="switchToWebtoon"
        @page-change="handleReaderPageChange"
        @cover-updated="handleCoverUpdated"
      />

      <!-- 模式二：全屏条漫纵向连续阅读器 -->
      <WebtoonReader
        v-if="readerMode === 'webtoon'"
        :items="filteredItems"
        :start-index="readerStartIndex"
        :album-title="album.themeTitle"
        @close="handleCloseReader"
        @switch-to-lightbox="switchToLightbox"
        @page-change="handleReaderPageChange"
      />

      <!-- 编辑套图元数据弹窗 -->
      <div
        v-if="showEditModal"
        class="fixed inset-0 z-50 flex items-center justify-center bg-black/75 p-4 backdrop-blur-sm"
        @click.self="showEditModal = false"
      >
        <div class="w-full max-w-md rounded-2xl border border-canvas-border bg-canvas-card p-6 shadow-2xl">
          <div class="flex items-center justify-between">
            <h3 class="text-base font-semibold text-white">编辑作品信息</h3>
            <button
              type="button"
              class="rounded-lg p-1 text-zinc-400 hover:bg-white/10 hover:text-white"
              @click="showEditModal = false"
            >
              <X class="h-4 w-4" />
            </button>
          </div>

          <div class="mt-4 space-y-4 text-xs">
            <div>
              <label class="mb-1.5 block font-medium text-zinc-300">作品主题 / 角色名</label>
              <input
                v-model="editTheme"
                type="text"
                class="w-full rounded-xl border border-canvas-border bg-canvas-elevated px-3 py-2 text-sm text-white outline-none focus:border-accent"
              />
            </div>

            <div>
              <label class="mb-1.5 block font-medium text-zinc-300">期号 / 编号</label>
              <input
                v-model="editIssue"
                type="text"
                placeholder="如：NO.001 或 2024.05"
                class="w-full rounded-xl border border-canvas-border bg-canvas-elevated px-3 py-2 text-sm text-white outline-none focus:border-accent"
              />
            </div>

            <div>
              <label class="mb-1.5 block font-medium text-zinc-300">自定义标签（逗号或空格分隔）</label>
              <input
                v-model="editTagsText"
                type="text"
                placeholder="如：蕾姆 花嫁 白丝"
                class="w-full rounded-xl border border-canvas-border bg-canvas-elevated px-3 py-2 text-sm text-white outline-none focus:border-accent"
              />
            </div>

            <p class="text-[11px] text-zinc-500">
              自定义标签可直接用于全局主题搜索；所有修改均受重扫保护，不改动源目录结构。
            </p>
          </div>

          <div class="mt-6 flex justify-end gap-2.5">
            <button
              type="button"
              class="rounded-xl border border-canvas-border px-4 py-2 text-xs text-zinc-300 hover:border-zinc-600"
              @click="showEditModal = false"
            >
              取消
            </button>
            <button
              type="button"
              :disabled="savingEdit || !editTheme.trim()"
              class="rounded-xl bg-accent px-4 py-2 text-xs font-semibold text-white hover:bg-accent-hover disabled:opacity-50"
              @click="submitEdit"
            >
              {{ savingEdit ? '保存中...' : '保存修改' }}
            </button>
          </div>
        </div>
      </div>
    </template>

    <!-- 移动端右下角单手拇指悬浮快捷胶囊（返回上一页 / 回到顶部） -->
    <MobileFloatingNav
      v-if="readerMode === 'closed'"
      :show-back="true"
      :has-bottom-tab="false"
      :threshold="200"
      :fallback-path="album?.coserId ? `/cosers/${album.coserId}` : '/albums'"
    />
  </div>
</template>
