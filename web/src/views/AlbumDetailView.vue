<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import { RouterLink, useRoute, useRouter } from 'vue-router'
import {
  ArrowLeft,
  ArrowRight,
  Columns2,
  ScrollText,
  Film,
  Image as ImageIcon,
  Play,
  FolderOpen,
  FolderKanban,
  LayoutGrid,
  Heart,
  Pencil,
  Check,
  CheckCircle2,
  RotateCcw,
  BookmarkCheck,
  Download,
  Dices,
  Sparkles,
  X,
} from '@lucide/vue'
import {
  batchSetMediaFavorite,
  buildExportZipUrl,
  fetchAlbumDetail,
  fetchCosers,
  fetchRandomAlbum,
  patchAlbum,
  submitAlbumAITagFeedback,
  toggleAlbumFavorite,
  toggleMediaFavorite,
  updateAlbumProgress,
  type AlbumDetail,
  type Coser,
  type MediaItem,
} from '@/api/client'
import PlaylistPickerModal from '@/components/PlaylistPickerModal.vue'
import LightboxViewer from '@/components/reader/LightboxViewer.vue'
import WebtoonReader from '@/components/reader/WebtoonReader.vue'
import MobileFloatingNav from '@/components/MobileFloatingNav.vue'
import { masonryMediaBoxStyle, useMasonryColumns } from '@/composables/useMasonryColumns'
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
const rollingNextRandom = ref(false)

const selectedSectionId = ref<number | 'all' | 'root'>('all')
const mediaTypeFilter = ref<'all' | 'image' | 'video'>('all')
const denseGrid = ref(false)

const readerMode = ref<'closed' | 'lightbox' | 'webtoon'>('closed')
const readerStartIndex = ref(0)
// 当用户在灯箱或条漫内点击「连看下一期 / 随机下一套」跳转路由时，加载完新套图自动沿用相同阅读模式秒开
let pendingSeamlessReaderMode: 'lightbox' | 'webtoon' | null = null

const lastViewedFilteredIdx = ref<number | null>(null)
const highlightedGridIdx = ref<number | null>(null)
let highlightTimer: ReturnType<typeof setTimeout> | null = null

// 编辑套图元数据弹窗状态（含所属 Coser 划转）
const showEditModal = ref(false)
const editTheme = ref('')
const editIssue = ref('')
const editTagsText = ref('')
const editCoserId = ref<number>(0)
const allCosers = ref<Coser[]>([])
const savingEdit = ref(false)

// 多选批量策展与加入主题画册状态
const batchMode = ref(false)
const selectedMediaIds = reactive(new Set<number>())
const showPlaylistModal = ref(false)
const playlistTargetAlbumMode = ref(false)
const bannerNotice = ref('')

function showActionNotice(msg: string) {
  bannerNotice.value = msg
  setTimeout(() => {
    if (bannerNotice.value === msg) bannerNotice.value = ''
  }, 2800)
}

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

const { columns: masonryGridCols } = useMasonryColumns(displayedGridItems, {
  dense: denseGrid,
})

const canContinueReading = computed(() => {
  if (!album.value) return false
  return album.value.readStatus === 1 && album.value.lastReadIndex > 0
})

const favoriteMediaCountInAlbum = computed(() => {
  if (!album.value) return 0
  return album.value.mediaItems.filter((m) => m.isFavorite).length
})

function toggleBatchMode() {
  batchMode.value = !batchMode.value
  selectedMediaIds.clear()
}

function toggleSelectAllFiltered() {
  if (selectedMediaIds.size === filteredItems.value.length) {
    selectedMediaIds.clear()
  } else {
    for (const m of filteredItems.value) {
      selectedMediaIds.add(m.id)
    }
  }
}

function handleGridCardClick(item: MediaItem, idxInFiltered: number) {
  if (batchMode.value) {
    if (selectedMediaIds.has(item.id)) {
      selectedMediaIds.delete(item.id)
    } else {
      selectedMediaIds.add(item.id)
    }
    return
  }
  openReader('lightbox', idxInFiltered)
}

async function handleBatchFavoriteInAlbum(fav: boolean) {
  const ids = Array.from(selectedMediaIds)
  if (ids.length === 0 || !album.value) return
  await batchSetMediaFavorite(ids, fav)
  const idSet = new Set(ids)
  for (const m of album.value.mediaItems) {
    if (idSet.has(m.id)) {
      m.isFavorite = fav
    }
  }
  showActionNotice(fav ? `已将选定的 ${ids.length} 项加入精选墙` : `已取消 ${ids.length} 项的精选状态`)
}

function openAddWholeAlbumToPlaylist() {
  playlistTargetAlbumMode.value = true
  showPlaylistModal.value = true
}

function openAddSelectedToPlaylist() {
  if (selectedMediaIds.size === 0) return
  playlistTargetAlbumMode.value = false
  showPlaylistModal.value = true
}

function handlePlaylistAddedNotice(name: string, count: number) {
  showActionNotice(`已收入主题画册「${name}」（新增 ${count} 项）`)
  if (!playlistTargetAlbumMode.value) {
    batchMode.value = false
    selectedMediaIds.clear()
  }
}

async function handleAITagFeedback(tagName: string, action: 'promote' | 'reject') {
  if (!album.value) return
  try {
    const updated = await submitAlbumAITagFeedback(album.value.id, {
      tag: tagName,
      action,
    })
    album.value.tags = updated.tags
    album.value.aiTags = updated.aiTags
    uiSyncStore.invalidateThemesCache()
    showActionNotice(
      action === 'promote'
        ? `已将 AI 视觉标签「#${tagName}」采纳为永久手工标签`
        : `已移除误标词「${tagName}」（后续重算不再出现）`,
    )
  } catch {
    // ignore
  }
}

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
  const autoOpenMode = pendingSeamlessReaderMode
  pendingSeamlessReaderMode = null
  syncMobileHeader()
  try {
    album.value = await fetchAlbumDetail(albumId.value)
    selectedSectionId.value = 'all'
    mediaTypeFilter.value = 'all'
    visibleLimit.value = BATCH_STEP
    batchMode.value = false
    selectedMediaIds.clear()
    syncMobileHeader()
    if (autoOpenMode && album.value.mediaItems.length > 0) {
      openReader(autoOpenMode, 0)
    } else {
      window.scrollTo({ top: 0, behavior: 'auto' })
    }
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

function handleReaderNavigateAlbum(targetAlbumId: number) {
  if (!targetAlbumId || targetAlbumId === albumId.value) return
  if (readerMode.value === 'lightbox' || readerMode.value === 'webtoon') {
    pendingSeamlessReaderMode = readerMode.value
  }
  router.push(`/albums/${targetAlbumId}`)
}

async function handleRandomNextAlbum(keepReaderMode = false) {
  if (rollingNextRandom.value) return
  rollingNextRandom.value = true
  try {
    let target
    try {
      target = await fetchRandomAlbum({ unreadOnly: true })
    } catch {
      target = await fetchRandomAlbum({ unreadOnly: false })
    }
    if (target && target.id) {
      if (keepReaderMode && (readerMode.value === 'lightbox' || readerMode.value === 'webtoon')) {
        pendingSeamlessReaderMode = readerMode.value
      }
      if (target.id === albumId.value && pendingSeamlessReaderMode) {
        readerStartIndex.value = 0
        return
      }
      router.push(`/albums/${target.id}`)
    }
  } finally {
    rollingNextRandom.value = false
  }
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

async function openEditModal() {
  if (!album.value) return
  editTheme.value = album.value.themeTitle
  editIssue.value = album.value.issueCode
  editTagsText.value = (album.value.tags || []).join(', ')
  editCoserId.value = album.value.coserId
  showEditModal.value = true
  if (allCosers.value.length === 0) {
    try {
      const res = await fetchCosers({ sort: 'name' })
      allCosers.value = res.items
    } catch {
      // ignore coser list error
    }
  }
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
      coserId: editCoserId.value > 0 ? editCoserId.value : undefined,
      tags,
    })
    uiSyncStore.patchAlbumCache(album.value.id, {
      themeTitle: album.value.themeTitle,
      issueCode: album.value.issueCode,
      coserId: album.value.coserId,
      coserName: album.value.coserName,
      isManualOverride: album.value.isManualOverride,
    })
    uiSyncStore.invalidateThemesCache()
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
    <div class="flex flex-wrap items-center justify-between gap-2">
      <button
        type="button"
        class="hidden items-center gap-1.5 text-xs font-medium text-zinc-400 transition hover:text-white md:inline-flex"
        @click="handleBackClick"
      >
        <ArrowLeft class="h-4 w-4" />
        返回上一页
      </button>

      <div v-if="album" class="ml-auto flex flex-wrap items-center gap-3 text-xs">
        <RouterLink
          v-if="album.prevAlbum"
          :to="`/albums/${album.prevAlbum.id}`"
          class="hidden max-w-[11rem] items-center gap-1 truncate text-zinc-400 transition hover:text-white sm:inline-flex"
          :title="`上一期：${album.prevAlbum.issueCode} ${album.prevAlbum.themeTitle}`"
        >
          <ArrowLeft class="h-3.5 w-3.5 shrink-0" />
          <span class="truncate">
            {{ album.prevAlbum.issueCode || '上一期' }} {{ album.prevAlbum.themeTitle }}
          </span>
        </RouterLink>

        <RouterLink
          v-if="album.nextAlbum"
          :to="`/albums/${album.nextAlbum.id}`"
          class="hidden max-w-[11rem] items-center gap-1 truncate text-zinc-300 transition hover:text-accent sm:inline-flex"
          :title="`下一期：${album.nextAlbum.issueCode} ${album.nextAlbum.themeTitle}`"
        >
          <span class="truncate">
            {{ album.nextAlbum.issueCode || '下一期' }} {{ album.nextAlbum.themeTitle }}
          </span>
          <ArrowRight class="h-3.5 w-3.5 shrink-0" />
        </RouterLink>

        <RouterLink
          :to="`/cosers/${album.coserId}`"
          class="font-medium text-accent hover:underline"
        >
          查看 {{ album.coserName }} 全部作品 →
        </RouterLink>
      </div>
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
                class="inline-flex items-center gap-1 rounded-xl border border-canvas-border bg-canvas-elevated px-2.5 py-1.5 text-xs text-zinc-300 hover:border-accent hover:text-accent"
                title="将整套作品加入自定义主题画册"
                @click="openAddWholeAlbumToPlaylist"
              >
                <FolderKanban class="h-3.5 w-3.5" />
                入画册
              </button>

              <a
                v-if="favoriteMediaCountInAlbum > 0"
                :href="buildExportZipUrl({ albumId: album.id, favoritesOnly: true })"
                class="inline-flex items-center gap-1 rounded-xl border border-rose-500/35 bg-rose-500/10 px-2.5 py-1.5 text-xs font-medium text-rose-300 transition hover:bg-rose-500/20"
                title="零临时文件流式打包下载本套内已点红心的精选原图"
              >
                <Download class="h-3.5 w-3.5" />
                导出精选 ({{ favoriteMediaCountInAlbum }})
              </a>

              <a
                :href="buildExportZipUrl({ albumId: album.id })"
                class="inline-flex items-center gap-1 rounded-xl border border-canvas-border bg-canvas-elevated px-2.5 py-1.5 text-xs text-zinc-300 transition hover:border-zinc-600 hover:text-white"
                title="流式打包下载整套原文件 (.zip)"
              >
                <Download class="h-3.5 w-3.5" />
                整套 ZIP
              </a>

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

          <!-- 手工自定义标签 + 离线 AI 视觉识别标签胶囊 -->
          <div
            v-if="
              (album.tags && album.tags.length > 0) ||
              (album.aiTags && album.aiTags.length > 0)
            "
            class="mt-2 flex flex-wrap items-center gap-1.5"
          >
            <RouterLink
              v-for="tag in album.tags"
              :key="`manual-${tag}`"
              :to="{ path: '/albums', query: { q: tag } }"
              class="rounded-full border border-accent/40 bg-accent/10 px-2.5 py-0.5 text-[11px] font-medium text-accent transition hover:bg-accent hover:text-white"
              title="手工标签：点击查找同标签作品"
            >
              #{{ tag }}
            </RouterLink>

            <div
              v-for="aiBadge in album.aiTags"
              :key="`ai-${aiBadge.name}`"
              class="group inline-flex items-center overflow-hidden rounded-full border border-purple-500/35 bg-purple-500/10 text-[11px] text-purple-200 transition hover:border-purple-400"
            >
              <RouterLink
                :to="{ path: '/albums', query: { q: aiBadge.name } }"
                class="inline-flex items-center gap-1 py-0.5 pl-2.5 pr-1.5 transition hover:text-white"
                :title="`离线 AI 视觉识别标签（置信度 ${Math.round(aiBadge.confidence * 100)}%）：点击查看全部含「${aiBadge.name}」的作品`"
              >
                <Sparkles class="h-2.5 w-2.5 text-purple-400" />
                <span>{{ aiBadge.name }}</span>
              </RouterLink>
              <button
                type="button"
                class="px-1 py-0.5 text-purple-300/70 transition hover:bg-emerald-500/25 hover:text-emerald-300"
                title="采纳转正为永久手工标签"
                @click="handleAITagFeedback(aiBadge.name, 'promote')"
              >
                <Check class="h-3 w-3" />
              </button>
              <button
                type="button"
                class="py-0.5 pl-1 pr-2 text-purple-300/70 transition hover:bg-rose-500/25 hover:text-rose-300"
                title="剔除此误标词（重算永不回弹）"
                @click="handleAITagFeedback(aiBadge.name, 'reject')"
              >
                <X class="h-3 w-3" />
              </button>
            </div>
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

      <!-- 子分组切换栏、媒体过滤与瀑布流/3:4 网格切换 -->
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

        <div class="flex flex-wrap items-center gap-2 self-end sm:self-auto">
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

          <!-- 原比例瀑布流 vs 3:4 网格切换 -->
          <div class="flex items-center gap-1 rounded-xl border border-canvas-border bg-canvas-card p-1">
            <button
              type="button"
              class="inline-flex items-center gap-1 rounded-lg px-2.5 py-1 text-xs font-medium transition"
              :class="
                uiSyncStore.galleryLayout === 'masonry'
                  ? 'bg-accent text-white'
                  : 'text-zinc-400 hover:text-zinc-200'
              "
              title="按照片真实长宽比排布，完整展示横版宽幅摄影大片"
              @click="uiSyncStore.setGalleryLayout('masonry')"
            >
              <Columns2 class="h-3.5 w-3.5" />
              <span>原比例</span>
            </button>
            <button
              type="button"
              class="inline-flex items-center gap-1 rounded-lg px-2.5 py-1 text-xs font-medium transition"
              :class="
                uiSyncStore.galleryLayout === 'grid'
                  ? 'bg-accent text-white'
                  : 'text-zinc-400 hover:text-zinc-200'
              "
              title="统一 3:4 海报比例整齐网格"
              @click="uiSyncStore.setGalleryLayout('grid')"
            >
              <LayoutGrid class="h-3.5 w-3.5" />
              <span>3:4</span>
            </button>
          </div>

          <button
            type="button"
            class="inline-flex items-center gap-1 rounded-xl border px-2.5 py-1.5 text-xs font-medium transition"
            :class="
              batchMode
                ? 'border-accent bg-accent/15 text-accent'
                : 'border-canvas-border bg-canvas-card text-zinc-300 hover:border-zinc-600'
            "
            title="开启多选模式以批量精选、收入画册或打包下载原图"
            @click="toggleBatchMode"
          >
            <Check class="h-3.5 w-3.5" />
            <span>{{ batchMode ? '退出多选' : '多选' }}</span>
          </button>

          <button
            type="button"
            class="inline-flex items-center gap-1 rounded-xl border border-canvas-border bg-canvas-card px-2.5 py-1.5 text-xs text-zinc-300 hover:border-zinc-600"
            title="切换缩略图列数密度"
            @click="denseGrid = !denseGrid"
          >
            <span>{{ denseGrid ? '紧凑' : '舒适' }}</span>
          </button>
        </div>
      </section>

      <div
        v-if="bannerNotice"
        class="mt-3 rounded-xl border border-emerald-500/35 bg-emerald-500/10 px-4 py-2.5 text-xs font-medium text-emerald-300"
      >
        {{ bannerNotice }}
      </div>

      <!-- 多选批量策展与导出工具栏 -->
      <div
        v-if="batchMode"
        class="mt-3 flex flex-wrap items-center justify-between gap-2.5 rounded-2xl border border-accent/40 bg-accent/10 px-4 py-3 text-xs"
      >
        <div class="flex items-center gap-3">
          <span class="font-semibold text-white">已勾选 {{ selectedMediaIds.size }} 项</span>
          <button
            type="button"
            class="text-accent hover:underline"
            @click="toggleSelectAllFiltered"
          >
            {{
              selectedMediaIds.size === filteredItems.length
                ? '取消全选'
                : `全选当前列表 (${filteredItems.length})`
            }}
          </button>
        </div>

        <div class="flex flex-wrap items-center gap-2">
          <button
            type="button"
            :disabled="selectedMediaIds.size === 0"
            class="inline-flex items-center gap-1 rounded-xl border border-rose-500/40 bg-rose-500/15 px-3 py-1.5 font-medium text-rose-300 transition hover:bg-rose-500/25 disabled:opacity-45"
            @click="handleBatchFavoriteInAlbum(true)"
          >
            <Heart class="h-3.5 w-3.5 fill-current" />
            <span>批量精选</span>
          </button>

          <button
            type="button"
            :disabled="selectedMediaIds.size === 0"
            class="inline-flex items-center gap-1.5 rounded-xl bg-accent px-3.5 py-1.5 font-semibold text-white transition hover:bg-accent-hover disabled:opacity-45"
            @click="openAddSelectedToPlaylist"
          >
            <FolderKanban class="h-3.5 w-3.5" />
            <span>收入画册</span>
          </button>

          <a
            v-if="selectedMediaIds.size > 0"
            :href="buildExportZipUrl({ albumId: album.id, mediaIds: Array.from(selectedMediaIds) })"
            class="inline-flex items-center gap-1.5 rounded-xl border border-canvas-border bg-canvas-card px-3.5 py-1.5 font-medium text-zinc-100 transition hover:border-accent hover:text-accent"
          >
            <Download class="h-3.5 w-3.5" />
            <span>打包下载 (.zip)</span>
          </a>
        </div>
      </div>

      <!-- 缩略图挑图画廊（支持原比例无裁切瀑布流与整齐 3:4 网格） -->
      <section class="mt-4">
        <!-- 布局 A：原比例最短列瀑布流 -->
        <div
          v-if="uiSyncStore.galleryLayout === 'masonry'"
          class="flex items-start"
          :class="denseGrid ? 'gap-2 sm:gap-2.5' : 'gap-2.5 sm:gap-3.5'"
        >
          <div
            v-for="(col, colIdx) in masonryGridCols"
            :key="`alb-col-${colIdx}`"
            class="flex min-w-0 flex-1 flex-col"
            :class="denseGrid ? 'gap-2 sm:gap-2.5' : 'gap-2.5 sm:gap-3.5'"
          >
            <div
              v-for="entry in col"
              :key="entry.item.id"
              :data-grid-idx="entry.index"
              class="group relative w-full cursor-pointer overflow-hidden rounded-xl border transition hover:border-accent/80 hover:shadow-lg"
              :class="
                batchMode && selectedMediaIds.has(entry.item.id)
                  ? 'border-accent ring-2 ring-accent'
                  : highlightedGridIdx === entry.index
                    ? 'border-accent ring-2 ring-accent ring-offset-2 ring-offset-canvas'
                    : 'border-canvas-border'
              "
              :style="masonryMediaBoxStyle(entry.item)"
              @click="handleGridCardClick(entry.item, entry.index)"
            >
              <img
                :src="mediaThumbUrl(entry.item.id)"
                :alt="entry.item.fileName"
                loading="lazy"
                decoding="async"
                class="h-full w-full object-cover transition duration-300 group-hover:scale-105"
              />

              <span
                v-if="batchMode"
                class="absolute left-1.5 top-1.5 z-10 flex h-5 w-5 items-center justify-center rounded-md border shadow"
                :class="
                  selectedMediaIds.has(entry.item.id)
                    ? 'border-accent bg-accent text-white'
                    : 'border-white/40 bg-black/60 text-transparent'
                "
              >
                <Check class="h-3 w-3" />
              </span>
              <span
                v-else
                class="absolute left-1.5 top-1.5 rounded bg-black/60 px-1.5 py-0.5 font-mono text-[10px] text-zinc-300 backdrop-blur-sm"
              >
                {{ entry.index + 1 }}
              </span>

              <button
                type="button"
                class="absolute right-1.5 top-1.5 z-10 rounded-lg p-1.5 backdrop-blur-sm transition"
                :class="
                  entry.item.isFavorite
                    ? 'bg-rose-500 text-white opacity-100'
                    : 'bg-black/55 text-zinc-200 opacity-75 hover:bg-rose-500 hover:text-white sm:opacity-0 sm:group-hover:opacity-100'
                "
                title="精选此画面"
                @click.stop="handleToggleGridMediaFav(entry.item)"
              >
                <Heart class="h-3 w-3" :class="{ 'fill-current': entry.item.isFavorite }" />
              </button>

              <template v-if="entry.item.mediaType === 'video'">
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
                  {{ entry.item.durationSec ? formatDuration(entry.item.durationSec) : 'VIDEO' }}
                </span>
              </template>
            </div>
          </div>
        </div>

        <!-- 布局 B：整齐 3:4 海报网格 -->
        <div
          v-else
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
              batchMode && selectedMediaIds.has(item.id)
                ? 'border-accent ring-2 ring-accent'
                : highlightedGridIdx === idx
                  ? 'border-accent ring-2 ring-accent ring-offset-2 ring-offset-canvas'
                  : 'border-canvas-border'
            "
            :style="{ backgroundColor: item.dominantColor || '#18181d' }"
            @click="handleGridCardClick(item, idx)"
          >
            <img
              :src="mediaThumbUrl(item.id)"
              :alt="item.fileName"
              loading="lazy"
              decoding="async"
              class="h-full w-full object-cover transition duration-300 group-hover:scale-105"
            />

            <span
              v-if="batchMode"
              class="absolute left-1.5 top-1.5 z-10 flex h-5 w-5 items-center justify-center rounded-md border shadow"
              :class="
                selectedMediaIds.has(item.id)
                  ? 'border-accent bg-accent text-white'
                  : 'border-white/40 bg-black/60 text-transparent'
              "
            >
              <Check class="h-3 w-3" />
            </span>
            <span
              v-else
              class="absolute left-1.5 top-1.5 rounded bg-black/60 px-1.5 py-0.5 font-mono text-[10px] text-zinc-300 backdrop-blur-sm"
            >
              {{ idx + 1 }}
            </span>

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

      <!-- 底部相邻套图与随机连续漫游衔接栏 -->
      <section class="mt-4 rounded-2xl border border-canvas-border bg-canvas-card p-4 sm:p-5">
        <div class="flex flex-wrap items-center justify-between gap-2 text-xs text-zinc-400">
          <span>{{ album.coserName }} · 连续漫游导航</span>
          <button
            type="button"
            :disabled="rollingNextRandom"
            class="inline-flex items-center gap-1.5 rounded-xl border border-canvas-border bg-canvas-elevated px-3 py-1.5 text-xs font-medium text-zinc-200 transition hover:border-amber-400/50 hover:text-amber-300 disabled:opacity-50"
            @click="handleRandomNextAlbum(false)"
          >
            <Dices class="h-3.5 w-3.5 text-amber-400" :class="{ 'animate-spin': rollingNextRandom }" />
            <span>随机抽一套未看</span>
          </button>
        </div>

        <div
          v-if="album.prevAlbum || album.nextAlbum"
          class="mt-3.5 grid grid-cols-1 gap-3 sm:grid-cols-2"
        >
          <RouterLink
            v-if="album.prevAlbum"
            :to="`/albums/${album.prevAlbum.id}`"
            class="group flex items-center gap-3 rounded-xl border border-canvas-border bg-canvas-elevated p-3 transition hover:border-accent/60"
          >
            <ArrowLeft class="h-4 w-4 shrink-0 text-zinc-400 transition group-hover:-translate-x-0.5 group-hover:text-accent" />
            <img
              v-if="album.prevAlbum.coverMediaId"
              :src="mediaThumbUrl(album.prevAlbum.coverMediaId)"
              :alt="album.prevAlbum.themeTitle"
              class="h-12 w-9 shrink-0 rounded-lg object-cover"
            />
            <div class="min-w-0 flex-1">
              <div class="text-[11px] text-zinc-400">
                上一期
                <span v-if="album.prevAlbum.issueCode" class="ml-1 font-mono text-zinc-300">
                  {{ album.prevAlbum.issueCode }}
                </span>
              </div>
              <div class="truncate text-xs font-semibold text-white group-hover:text-accent sm:text-sm">
                {{ album.prevAlbum.themeTitle }}
              </div>
              <div class="text-[11px] text-zinc-500">
                {{ album.prevAlbum.imageCount }}P
                <template v-if="album.prevAlbum.videoCount > 0">
                  · {{ album.prevAlbum.videoCount }}V
                </template>
              </div>
            </div>
          </RouterLink>
          <div v-else class="hidden sm:block" />

          <RouterLink
            v-if="album.nextAlbum"
            :to="`/albums/${album.nextAlbum.id}`"
            class="group flex items-center justify-end gap-3 rounded-xl border border-canvas-border bg-canvas-elevated p-3 text-right transition hover:border-accent/60"
          >
            <div class="min-w-0 flex-1">
              <div class="text-[11px] text-zinc-400">
                <span v-if="album.nextAlbum.issueCode" class="mr-1 font-mono text-zinc-300">
                  {{ album.nextAlbum.issueCode }}
                </span>
                下一期
              </div>
              <div class="truncate text-xs font-semibold text-white group-hover:text-accent sm:text-sm">
                {{ album.nextAlbum.themeTitle }}
              </div>
              <div class="text-[11px] text-zinc-500">
                {{ album.nextAlbum.imageCount }}P
                <template v-if="album.nextAlbum.videoCount > 0">
                  · {{ album.nextAlbum.videoCount }}V
                </template>
              </div>
            </div>
            <img
              v-if="album.nextAlbum.coverMediaId"
              :src="mediaThumbUrl(album.nextAlbum.coverMediaId)"
              :alt="album.nextAlbum.themeTitle"
              class="h-12 w-9 shrink-0 rounded-lg object-cover"
            />
            <ArrowRight class="h-4 w-4 shrink-0 text-zinc-400 transition group-hover:translate-x-0.5 group-hover:text-accent" />
          </RouterLink>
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
        :coser-name="album.coserName"
        :prev-album="album.prevAlbum"
        :next-album="album.nextAlbum"
        @close="handleCloseReader"
        @switch-to-webtoon="switchToWebtoon"
        @page-change="handleReaderPageChange"
        @cover-updated="handleCoverUpdated"
        @navigate-album="handleReaderNavigateAlbum"
        @random-next-album="handleRandomNextAlbum(true)"
      />

      <!-- 模式二：全屏条漫纵向连续阅读器 -->
      <WebtoonReader
        v-if="readerMode === 'webtoon'"
        :items="filteredItems"
        :start-index="readerStartIndex"
        :album-title="album.themeTitle"
        :coser-name="album.coserName"
        :prev-album="album.prevAlbum"
        :next-album="album.nextAlbum"
        @close="handleCloseReader"
        @switch-to-lightbox="switchToLightbox"
        @page-change="handleReaderPageChange"
        @navigate-album="handleReaderNavigateAlbum"
        @random-next-album="handleRandomNextAlbum(true)"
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

            <div v-if="allCosers.length > 0">
              <label class="mb-1.5 block font-medium text-zinc-300">所属 Coser 归属</label>
              <select
                v-model.number="editCoserId"
                class="w-full rounded-xl border border-canvas-border bg-canvas-elevated px-3 py-2 text-sm text-white outline-none focus:border-accent"
              >
                <option v-for="c in allCosers" :key="c.id" :value="c.id">
                  {{ c.codePrefix ? `#${c.codePrefix} ` : '' }}{{ c.name }}
                </option>
              </select>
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

      <!-- 收入主题画册弹窗 -->
      <PlaylistPickerModal
        :open="showPlaylistModal"
        :album-id="playlistTargetAlbumMode ? album.id : undefined"
        :media-ids="playlistTargetAlbumMode ? undefined : Array.from(selectedMediaIds)"
        :summary-label="
          playlistTargetAlbumMode
            ? `将整套《${album.themeTitle}》全部媒体收入画册`
            : `将勾选的 ${selectedMediaIds.size} 项媒体收入画册`
        "
        @close="showPlaylistModal = false"
        @added="handlePlaylistAddedNotice"
      />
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
