<script setup lang="ts">
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { RouterLink } from 'vue-router'
import {
  Heart,
  Images,
  Users,
  Sparkles,
  Play,
  Shuffle,
  Film,
  Columns2,
  LayoutGrid,
  FolderKanban,
  Plus,
  Download,
  Trash2,
  Pencil,
  Check,
  ArrowLeft,
  X,
} from '@lucide/vue'
import {
  batchSetMediaFavorite,
  buildExportZipUrl,
  createPlaylist,
  deletePlaylist,
  fetchAlbums,
  fetchCosers,
  fetchFavoriteMedia,
  fetchPlaylistDetail,
  fetchPlaylists,
  patchPlaylist,
  removePlaylistItems,
  toggleMediaFavorite,
  type Album,
  type Coser,
  type MediaWithContext,
  type Playlist,
  type PlaylistDetail,
} from '@/api/client'
import AlbumCard from '@/components/AlbumCard.vue'
import CoserCard from '@/components/CoserCard.vue'
import PlaylistPickerModal from '@/components/PlaylistPickerModal.vue'
import LightboxViewer from '@/components/reader/LightboxViewer.vue'
import MobileFloatingNav from '@/components/MobileFloatingNav.vue'
import { masonryMediaBoxStyle, useMasonryColumns } from '@/composables/useMasonryColumns'
import { formatBytes, formatDuration, mediaThumbUrl } from '@/utils/format'
import { useUiSyncStore } from '@/stores/uiSync'

defineOptions({
  name: 'FavoritesView',
})

const uiSyncStore = useUiSyncStore()

const activeTab = ref<'highlights' | 'playlists' | 'albums' | 'cosers'>('highlights')
const bannerMsg = ref('')

// Tab 1: 单张精选神图 & 视频墙 + 批量选择模式
const mediaFilter = ref<'' | 'image' | 'video'>('')
const selectedCoserId = ref<number>(0)
const allCosers = ref<Coser[]>([])
const sortMode = ref<'recent' | 'random'>('recent')
const highlights = ref<MediaWithContext[]>([])
const totalHighlights = ref(0)
const loadingHighlights = ref(false)
const PAGE_SIZE = 48

const batchSelectMode = ref(false)
const selectedHighlightIds = reactive(new Set<number>())
const showBatchPlaylistPicker = ref(false)

const { columns: highlightMasonryCols } = useMasonryColumns(highlights, {
  hasCaptionFooter: true,
})

const lightboxOpen = ref(false)
const lightboxStartIdx = ref(0)
const lightboxSource = ref<'highlights' | 'playlist'>('highlights')

// Tab 2: 自定义主题画册 / 视频播单 (Playlists)
const playlists = ref<Playlist[]>([])
const loadingPlaylists = ref(false)
const activePlaylist = ref<PlaylistDetail | null>(null)
const loadingPlaylistDetail = ref(false)
const plMediaFilter = ref<'' | 'image' | 'video'>('')
const plSortMode = ref<'recent' | 'random'>('recent')

const showCreatePlaylistModal = ref(false)
const newPlName = ref('')
const newPlDesc = ref('')
const savingPlaylist = ref(false)
const editingPlaylistId = ref<number | null>(null)

const playlistItems = computed<MediaWithContext[]>(() => activePlaylist.value?.items ?? [])
const { columns: playlistMasonryCols } = useMasonryColumns(playlistItems, {
  hasCaptionFooter: true,
})

// Tab 3: 收藏的套图
const favAlbums = ref<Album[]>([])
const totalFavAlbums = ref(0)
const loadingAlbums = ref(false)

// Tab 4: 收藏的 Coser
const favCosers = ref<Coser[]>([])
const loadingCosers = ref(false)

const activeLightboxItems = computed<MediaWithContext[]>(() =>
  lightboxSource.value === 'playlist' ? playlistItems.value : highlights.value,
)
const activeLightboxTitle = computed(() =>
  lightboxSource.value === 'playlist' && activePlaylist.value
    ? `画册 · ${activePlaylist.value.name}`
    : '单张精选墙',
)

function showToastBanner(msg: string) {
  bannerMsg.value = msg
  setTimeout(() => {
    if (bannerMsg.value === msg) bannerMsg.value = ''
  }, 2800)
}

async function loadHighlights(reset = true) {
  loadingHighlights.value = true
  try {
    const offset = reset ? 0 : highlights.value.length
    const res = await fetchFavoriteMedia({
      coserId: selectedCoserId.value || undefined,
      mediaType: mediaFilter.value,
      sort: sortMode.value,
      limit: PAGE_SIZE,
      offset,
    })
    highlights.value = reset ? res.items : [...highlights.value, ...res.items]
    totalHighlights.value = res.total
    if (reset) selectedHighlightIds.clear()
  } finally {
    loadingHighlights.value = false
  }
}

async function loadPlaylists() {
  loadingPlaylists.value = true
  try {
    const res = await fetchPlaylists()
    playlists.value = res.items
  } finally {
    loadingPlaylists.value = false
  }
}

async function openPlaylistDetail(playlistId: number, reset = true) {
  loadingPlaylistDetail.value = true
  try {
    const offset = reset || !activePlaylist.value ? 0 : activePlaylist.value.items.length
    const res = await fetchPlaylistDetail(playlistId, {
      mediaType: plMediaFilter.value,
      sort: plSortMode.value,
      limit: 72,
      offset,
    })
    if (!reset && activePlaylist.value && activePlaylist.value.id === playlistId) {
      activePlaylist.value = {
        ...res,
        items: [...activePlaylist.value.items, ...res.items],
      }
    } else {
      activePlaylist.value = res
    }
  } finally {
    loadingPlaylistDetail.value = false
  }
}

function openCreatePlaylist() {
  editingPlaylistId.value = null
  newPlName.value = ''
  newPlDesc.value = ''
  showCreatePlaylistModal.value = true
}

function openEditCurrentPlaylist() {
  if (!activePlaylist.value) return
  editingPlaylistId.value = activePlaylist.value.id
  newPlName.value = activePlaylist.value.name
  newPlDesc.value = activePlaylist.value.description || ''
  showCreatePlaylistModal.value = true
}

async function submitPlaylistForm() {
  const name = newPlName.value.trim()
  if (!name || savingPlaylist.value) return
  savingPlaylist.value = true
  try {
    if (editingPlaylistId.value) {
      const updated = await patchPlaylist(editingPlaylistId.value, {
        name,
        description: newPlDesc.value.trim(),
      })
      if (activePlaylist.value && activePlaylist.value.id === updated.id) {
        activePlaylist.value.name = updated.name
        activePlaylist.value.description = updated.description
      }
      showToastBanner(`已更新画册「${updated.name}」`)
    } else {
      const created = await createPlaylist({
        name,
        description: newPlDesc.value.trim(),
      })
      showToastBanner(`已新建主题画册「${created.name}」`)
    }
    showCreatePlaylistModal.value = false
    await loadPlaylists()
  } finally {
    savingPlaylist.value = false
  }
}

async function handleDeleteCurrentPlaylist() {
  if (!activePlaylist.value) return
  if (!window.confirm(`确认删除主题画册「${activePlaylist.value.name}」？（不会删除任何底层原图或红心收藏）`)) {
    return
  }
  await deletePlaylist(activePlaylist.value.id)
  showToastBanner(`已删除画册「${activePlaylist.value.name}」`)
  activePlaylist.value = null
  await loadPlaylists()
}

async function handleRemoveFromPlaylist(mediaId: number) {
  if (!activePlaylist.value) return
  await removePlaylistItems(activePlaylist.value.id, [mediaId])
  activePlaylist.value.items = activePlaylist.value.items.filter((x) => x.id !== mediaId)
  activePlaylist.value.total = Math.max(0, activePlaylist.value.total - 1)
  activePlaylist.value.itemCount = Math.max(0, activePlaylist.value.itemCount - 1)
  loadPlaylists()
}

async function handleSetPlaylistCover(mediaId: number) {
  if (!activePlaylist.value) return
  const updated = await patchPlaylist(activePlaylist.value.id, { coverMediaId: mediaId })
  activePlaylist.value.coverMediaId = updated.coverMediaId
  showToastBanner('已设为画册封面')
  loadPlaylists()
}

async function loadFavAlbums(reset = true) {
  loadingAlbums.value = true
  try {
    const offset = reset ? 0 : favAlbums.value.length
    const res = await fetchAlbums({
      favoriteOnly: true,
      sort: 'recent',
      limit: PAGE_SIZE,
      offset,
    })
    favAlbums.value = reset ? res.items : [...favAlbums.value, ...res.items]
    totalFavAlbums.value = res.total
    uiSyncStore.clearFreshAlbumPatches(res.items)
  } finally {
    loadingAlbums.value = false
  }
}

async function loadFavCosers() {
  loadingCosers.value = true
  try {
    const [favRes, allRes] = await Promise.all([
      fetchCosers({ favoriteOnly: true, sort: 'albums' }),
      fetchCosers({ sort: 'albums' }),
    ])
    favCosers.value = favRes.items
    allCosers.value = allRes.items
    uiSyncStore.clearFreshCoserPatches(favRes.items)
  } finally {
    loadingCosers.value = false
  }
}

function onHighlightCardClick(item: MediaWithContext, idx: number) {
  if (batchSelectMode.value) {
    if (selectedHighlightIds.has(item.id)) {
      selectedHighlightIds.delete(item.id)
    } else {
      selectedHighlightIds.add(item.id)
    }
    return
  }
  lightboxSource.value = 'highlights'
  lightboxStartIdx.value = idx
  lightboxOpen.value = true
}

function openPlaylistLightbox(idx: number) {
  lightboxSource.value = 'playlist'
  lightboxStartIdx.value = idx
  lightboxOpen.value = true
}

function toggleBatchSelectMode() {
  batchSelectMode.value = !batchSelectMode.value
  selectedHighlightIds.clear()
}

function selectAllLoadedHighlights() {
  if (selectedHighlightIds.size === highlights.value.length) {
    selectedHighlightIds.clear()
  } else {
    for (const h of highlights.value) {
      selectedHighlightIds.add(h.id)
    }
  }
}

async function handleBatchUnfavoriteSelected() {
  const ids = Array.from(selectedHighlightIds)
  if (ids.length === 0) return
  await batchSetMediaFavorite(ids, false)
  const removeSet = new Set(ids)
  highlights.value = highlights.value.filter((x) => !removeSet.has(x.id))
  totalHighlights.value = Math.max(0, totalHighlights.value - ids.length)
  selectedHighlightIds.clear()
  showToastBanner(`已将 ${ids.length} 项移出精选墙`)
}

function handlePlaylistAdded(name: string, count: number) {
  showToastBanner(`已收入画册「${name}」（新增 ${count} 项）`)
  batchSelectMode.value = false
  selectedHighlightIds.clear()
  loadPlaylists()
}

async function handleToggleCardFav(item: MediaWithContext) {
  const res = await toggleMediaFavorite(item.id)
  item.isFavorite = res.isFavorite
  if (!res.isFavorite) {
    highlights.value = highlights.value.filter((x) => x.id !== item.id)
    totalHighlights.value = Math.max(0, totalHighlights.value - 1)
    selectedHighlightIds.delete(item.id)
  }
}

function reshuffleHighlights() {
  sortMode.value = 'random'
  loadHighlights(true)
}

watch([mediaFilter, selectedCoserId, sortMode], () => {
  loadHighlights(true)
})

watch([plMediaFilter, plSortMode], () => {
  if (activePlaylist.value) {
    openPlaylistDetail(activePlaylist.value.id, true)
  }
})

onMounted(() => {
  Promise.all([loadHighlights(true), loadPlaylists(), loadFavAlbums(true), loadFavCosers()])
})
</script>

<template>
  <div class="mx-auto max-w-7xl px-4 py-6 sm:px-6 lg:px-8">
    <div class="flex flex-col gap-3 sm:flex-row sm:items-end sm:justify-between">
      <div>
        <h1 class="text-2xl font-bold tracking-tight text-white sm:text-3xl">精选与专题策展</h1>
        <p class="mt-1 text-xs text-zinc-400 sm:text-sm">
          跨套图汇聚你点亮过的每一张神图、自定义主题画册/播单、经典套图与常看本命 Coser
        </p>
      </div>
    </div>

    <div
      v-if="bannerMsg"
      class="mt-4 rounded-xl border border-emerald-500/35 bg-emerald-500/10 px-4 py-2.5 text-xs font-medium text-emerald-300"
    >
      {{ bannerMsg }}
    </div>

    <!-- 四维收藏与画册切换 Tab -->
    <div class="smooth-x-scroll mt-6 flex items-center gap-2 overflow-x-auto border-b border-canvas-border">
      <button
        type="button"
        class="inline-flex shrink-0 items-center gap-2 border-b-2 px-4 py-3 text-sm font-medium transition"
        :class="
          activeTab === 'highlights'
            ? 'border-accent text-accent'
            : 'border-transparent text-zinc-400 hover:text-zinc-200'
        "
        @click="activeTab = 'highlights'"
      >
        <Sparkles class="h-4 w-4" />
        单张精选墙 ({{ totalHighlights }})
      </button>

      <button
        type="button"
        class="inline-flex shrink-0 items-center gap-2 border-b-2 px-4 py-3 text-sm font-medium transition"
        :class="
          activeTab === 'playlists'
            ? 'border-accent text-accent'
            : 'border-transparent text-zinc-400 hover:text-zinc-200'
        "
        @click="activeTab = 'playlists'"
      >
        <FolderKanban class="h-4 w-4" />
        主题画册 / 播单 ({{ playlists.length }})
      </button>

      <button
        type="button"
        class="inline-flex shrink-0 items-center gap-2 border-b-2 px-4 py-3 text-sm font-medium transition"
        :class="
          activeTab === 'albums'
            ? 'border-accent text-accent'
            : 'border-transparent text-zinc-400 hover:text-zinc-200'
        "
        @click="activeTab = 'albums'"
      >
        <Images class="h-4 w-4" />
        收藏的套图 ({{ totalFavAlbums }})
      </button>

      <button
        type="button"
        class="inline-flex shrink-0 items-center gap-2 border-b-2 px-4 py-3 text-sm font-medium transition"
        :class="
          activeTab === 'cosers'
            ? 'border-accent text-accent'
            : 'border-transparent text-zinc-400 hover:text-zinc-200'
        "
        @click="activeTab = 'cosers'"
      >
        <Users class="h-4 w-4" />
        收藏的 Coser ({{ favCosers.length }})
      </button>
    </div>

    <!-- Tab 1: 单张精选神图 & 视频墙 -->
    <section v-if="activeTab === 'highlights'" class="mt-5">
      <div class="mb-5 flex flex-wrap items-center justify-between gap-3">
        <div class="flex flex-wrap items-center gap-2.5">
          <div class="flex items-center gap-1 rounded-xl border border-canvas-border bg-canvas-card p-1">
            <button
              type="button"
              class="rounded-lg px-3 py-1.5 text-xs font-medium transition"
              :class="mediaFilter === '' ? 'bg-accent text-white' : 'text-zinc-400 hover:text-zinc-200'"
              @click="mediaFilter = ''"
            >
              全部
            </button>
            <button
              type="button"
              class="rounded-lg px-3 py-1.5 text-xs font-medium transition"
              :class="mediaFilter === 'image' ? 'bg-accent text-white' : 'text-zinc-400 hover:text-zinc-200'"
              @click="mediaFilter = 'image'"
            >
              仅图片
            </button>
            <button
              type="button"
              class="inline-flex items-center gap-1 rounded-lg px-3 py-1.5 text-xs font-medium transition"
              :class="mediaFilter === 'video' ? 'bg-accent text-white' : 'text-zinc-400 hover:text-zinc-200'"
              @click="mediaFilter = 'video'"
            >
              <Film class="h-3.5 w-3.5" />
              仅视频
            </button>
          </div>

          <select
            v-if="allCosers.length > 0"
            v-model.number="selectedCoserId"
            class="rounded-xl border border-canvas-border bg-canvas-card px-3 py-1.5 text-xs font-medium text-zinc-200 outline-none transition focus:border-accent"
          >
            <option :value="0">全部 Coser</option>
            <option v-for="c in allCosers" :key="c.id" :value="c.id">
              {{ c.name }} ({{ c.albumCount }})
            </option>
          </select>
        </div>

        <div class="flex flex-wrap items-center gap-2">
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
              @click="uiSyncStore.setGalleryLayout('grid')"
            >
              <LayoutGrid class="h-3.5 w-3.5" />
              <span>3:4</span>
            </button>
          </div>

          <button
            v-if="highlights.length > 0"
            type="button"
            class="inline-flex items-center gap-1.5 rounded-xl border px-3 py-1.5 text-xs font-medium transition"
            :class="
              batchSelectMode
                ? 'border-accent bg-accent/15 text-accent'
                : 'border-canvas-border bg-canvas-card text-zinc-200 hover:border-zinc-600'
            "
            @click="toggleBatchSelectMode"
          >
            <Check class="h-3.5 w-3.5" />
            <span>{{ batchSelectMode ? '退出多选' : '批量策展' }}</span>
          </button>

          <button
            type="button"
            class="inline-flex items-center gap-1.5 rounded-xl border border-canvas-border bg-canvas-card px-3 py-1.5 text-xs font-medium text-zinc-200 transition hover:border-zinc-600"
            @click="reshuffleHighlights"
          >
            <Shuffle class="h-3.5 w-3.5 text-amber-400" />
            随机洗牌
          </button>

          <button
            v-if="highlights.length > 0 && !batchSelectMode"
            type="button"
            class="inline-flex items-center gap-1.5 rounded-xl bg-accent px-3.5 py-1.5 text-xs font-semibold text-white shadow-lg shadow-accent/20 transition hover:bg-accent-hover"
            @click="onHighlightCardClick(highlights[0], 0)"
          >
            <Play class="h-3.5 w-3.5" />
            全屏画廊欣赏
          </button>
        </div>
      </div>

      <!-- 批量选择操作浮栏 -->
      <div
        v-if="batchSelectMode"
        class="mb-4 flex flex-wrap items-center justify-between gap-2.5 rounded-2xl border border-accent/40 bg-accent/10 px-4 py-3 text-xs"
      >
        <div class="flex items-center gap-3">
          <span class="font-semibold text-white">已勾选 {{ selectedHighlightIds.size }} 项</span>
          <button
            type="button"
            class="text-accent hover:underline"
            @click="selectAllLoadedHighlights"
          >
            {{ selectedHighlightIds.size === highlights.length ? '取消全选' : `全选当前 ${highlights.length} 项` }}
          </button>
        </div>

        <div class="flex flex-wrap items-center gap-2">
          <button
            type="button"
            :disabled="selectedHighlightIds.size === 0"
            class="inline-flex items-center gap-1.5 rounded-xl bg-accent px-3.5 py-1.5 font-semibold text-white transition hover:bg-accent-hover disabled:opacity-45"
            @click="showBatchPlaylistPicker = true"
          >
            <FolderKanban class="h-3.5 w-3.5" />
            <span>收入主题画册</span>
          </button>

          <a
            v-if="selectedHighlightIds.size > 0"
            :href="buildExportZipUrl({ mediaIds: Array.from(selectedHighlightIds) })"
            class="inline-flex items-center gap-1.5 rounded-xl border border-canvas-border bg-canvas-card px-3.5 py-1.5 font-medium text-zinc-100 transition hover:border-accent hover:text-accent"
          >
            <Download class="h-3.5 w-3.5" />
            <span>打包下载原图 (.zip)</span>
          </a>

          <button
            type="button"
            :disabled="selectedHighlightIds.size === 0"
            class="inline-flex items-center gap-1.5 rounded-xl border border-rose-500/40 bg-rose-500/15 px-3 py-1.5 font-medium text-rose-300 transition hover:bg-rose-500/25 disabled:opacity-45"
            @click="handleBatchUnfavoriteSelected"
          >
            <Trash2 class="h-3.5 w-3.5" />
            <span>取消精选</span>
          </button>
        </div>
      </div>

      <div
        v-if="highlights.length === 0 && !loadingHighlights"
        class="rounded-2xl border border-dashed border-zinc-700 bg-canvas-card/50 py-16 text-center"
      >
        <Heart class="mx-auto h-9 w-9 text-zinc-600" />
        <p class="mt-3 text-sm font-medium text-zinc-300">精选墙还是空的</p>
        <p class="mt-1 text-xs text-zinc-500">
          在浏览套图或看图灯箱时按键盘 <kbd class="rounded bg-zinc-800 px-1.5 py-0.5 text-zinc-300">S</kbd> 或点击红心，即可将神图收入此处
        </p>
      </div>

      <!-- 布局 A：原比例瀑布流 -->
      <div
        v-else-if="uiSyncStore.galleryLayout === 'masonry'"
        class="flex items-start gap-3 sm:gap-4"
      >
        <div
          v-for="(col, colIdx) in highlightMasonryCols"
          :key="`fav-col-${colIdx}`"
          class="flex min-w-0 flex-1 flex-col gap-3 sm:gap-4"
        >
          <div
            v-for="entry in col"
            :key="entry.item.id"
            class="group relative flex flex-col overflow-hidden rounded-2xl border bg-canvas-card transition hover:-translate-y-0.5"
            :class="
              batchSelectMode && selectedHighlightIds.has(entry.item.id)
                ? 'border-accent ring-2 ring-accent'
                : 'border-canvas-border hover:border-zinc-700'
            "
          >
            <div
              class="relative w-full cursor-pointer overflow-hidden"
              :style="masonryMediaBoxStyle(entry.item)"
              @click="onHighlightCardClick(entry.item, entry.index)"
            >
              <img
                :src="mediaThumbUrl(entry.item.id)"
                :alt="entry.item.fileName"
                loading="lazy"
                decoding="async"
                class="h-full w-full object-cover transition duration-500 group-hover:scale-105"
              />

              <span
                v-if="batchSelectMode"
                class="absolute left-2 top-2 z-10 flex h-6 w-6 items-center justify-center rounded-lg border shadow"
                :class="
                  selectedHighlightIds.has(entry.item.id)
                    ? 'border-accent bg-accent text-white'
                    : 'border-white/40 bg-black/60 text-transparent'
                "
              >
                <Check class="h-3.5 w-3.5" />
              </span>

              <button
                v-else
                type="button"
                class="absolute right-2 top-2 z-10 rounded-lg bg-rose-500/90 p-1.5 text-white shadow backdrop-blur-sm transition hover:bg-zinc-900/80"
                title="取消精选"
                @click.stop="handleToggleCardFav(entry.item)"
              >
                <Heart class="h-3.5 w-3.5 fill-current" />
              </button>

              <template v-if="entry.item.mediaType === 'video'">
                <div class="pointer-events-none absolute inset-0 flex items-center justify-center bg-black/25">
                  <div class="flex h-10 w-10 items-center justify-center rounded-full bg-accent/90 text-white">
                    <Play class="ml-0.5 h-4 w-4" />
                  </div>
                </div>
                <span
                  class="absolute bottom-2 right-2 rounded bg-black/75 px-1.5 py-0.5 font-mono text-[10px] text-emerald-300"
                >
                  {{ entry.item.durationSec ? formatDuration(entry.item.durationSec) : 'VIDEO' }}
                </span>
              </template>
            </div>

            <div class="flex items-center justify-between gap-1.5 px-3 py-2.5 text-xs">
              <RouterLink
                :to="`/albums/${entry.item.albumId}`"
                class="min-w-0 flex-1 truncate text-zinc-300 hover:text-accent"
                :title="`${entry.item.coserName} · ${entry.item.albumTitle}`"
              >
                <span class="font-medium text-white">{{ entry.item.coserName }}</span>
                <span class="mx-1 text-zinc-600">·</span>
                <span>{{ entry.item.albumTitle }}</span>
              </RouterLink>
            </div>
          </div>
        </div>
      </div>

      <!-- 布局 B：整齐 3:4 海报网格 -->
      <div
        v-else
        class="grid grid-cols-2 gap-3 sm:grid-cols-3 md:grid-cols-4 lg:grid-cols-5 xl:grid-cols-6 sm:gap-4"
      >
        <div
          v-for="(item, idx) in highlights"
          :key="item.id"
          class="group relative flex flex-col overflow-hidden rounded-2xl border bg-canvas-card transition hover:-translate-y-0.5"
          :class="
            batchSelectMode && selectedHighlightIds.has(item.id)
              ? 'border-accent ring-2 ring-accent'
              : 'border-canvas-border hover:border-zinc-700'
          "
        >
          <div
            class="relative aspect-[3/4] w-full cursor-pointer overflow-hidden"
            :style="{ backgroundColor: item.dominantColor || '#18181d' }"
            @click="onHighlightCardClick(item, idx)"
          >
            <img
              :src="mediaThumbUrl(item.id)"
              :alt="item.fileName"
              loading="lazy"
              decoding="async"
              class="h-full w-full object-cover transition duration-500 group-hover:scale-105"
            />

            <span
              v-if="batchSelectMode"
              class="absolute left-2 top-2 z-10 flex h-6 w-6 items-center justify-center rounded-lg border shadow"
              :class="
                selectedHighlightIds.has(item.id)
                  ? 'border-accent bg-accent text-white'
                  : 'border-white/40 bg-black/60 text-transparent'
              "
            >
              <Check class="h-3.5 w-3.5" />
            </span>

            <button
              v-else
              type="button"
              class="absolute right-2 top-2 z-10 rounded-lg bg-rose-500/90 p-1.5 text-white shadow backdrop-blur-sm transition hover:bg-zinc-900/80"
              title="取消精选"
              @click.stop="handleToggleCardFav(item)"
            >
              <Heart class="h-3.5 w-3.5 fill-current" />
            </button>

            <template v-if="item.mediaType === 'video'">
              <div class="pointer-events-none absolute inset-0 flex items-center justify-center bg-black/25">
                <div class="flex h-10 w-10 items-center justify-center rounded-full bg-accent/90 text-white">
                  <Play class="ml-0.5 h-4 w-4" />
                </div>
              </div>
              <span
                class="absolute bottom-2 right-2 rounded bg-black/75 px-1.5 py-0.5 font-mono text-[10px] text-emerald-300"
              >
                {{ item.durationSec ? formatDuration(item.durationSec) : 'VIDEO' }}
              </span>
            </template>
          </div>

          <div class="flex items-center justify-between gap-1.5 px-3 py-2.5 text-xs">
            <RouterLink
              :to="`/albums/${item.albumId}`"
              class="min-w-0 flex-1 truncate text-zinc-300 hover:text-accent"
              :title="`${item.coserName} · ${item.albumTitle}`"
            >
              <span class="font-medium text-white">{{ item.coserName }}</span>
              <span class="mx-1 text-zinc-600">·</span>
              <span>{{ item.albumTitle }}</span>
            </RouterLink>
          </div>
        </div>
      </div>

      <div v-if="highlights.length < totalHighlights && sortMode === 'recent'" class="mt-8 text-center">
        <button
          type="button"
          :disabled="loadingHighlights"
          class="rounded-xl border border-canvas-border bg-canvas-card px-6 py-2.5 text-xs font-medium text-zinc-200 hover:border-zinc-600 disabled:opacity-50"
          @click="loadHighlights(false)"
        >
          {{ loadingHighlights ? '加载中...' : `加载更多 (${highlights.length} / ${totalHighlights})` }}
        </button>
      </div>
    </section>

    <!-- Tab 2: 自定义主题画册 / 视频播单 -->
    <section v-if="activeTab === 'playlists'" class="mt-5">
      <!-- 子态 A：画册卡片总览墙 -->
      <template v-if="!activePlaylist">
        <div class="mb-5 flex items-center justify-between">
          <p class="text-xs text-zinc-400">
            按风格、角色或用途建立多个独立专题画册，支持一键全屏轮播或流式打包下载原图
          </p>
          <button
            type="button"
            class="inline-flex items-center gap-1.5 rounded-xl bg-accent px-4 py-2 text-xs font-semibold text-white shadow-lg shadow-accent/20 transition hover:bg-accent-hover"
            @click="openCreatePlaylist"
          >
            <Plus class="h-4 w-4" />
            <span>新建主题画册</span>
          </button>
        </div>

        <div
          v-if="playlists.length === 0 && !loadingPlaylists"
          class="rounded-2xl border border-dashed border-zinc-700 bg-canvas-card/50 py-16 text-center"
        >
          <FolderKanban class="mx-auto h-10 w-10 text-zinc-600" />
          <p class="mt-3 text-sm font-medium text-zinc-300">尚未创建自定义主题画册</p>
          <p class="mt-1 text-xs text-zinc-500">
            点击右上角「新建主题画册」，或在套图详情、看图灯箱、精选墙多选栏中一键将喜欢的画面收入画册
          </p>
        </div>

        <div
          v-else
          class="grid grid-cols-1 gap-4 sm:grid-cols-2 md:grid-cols-3 lg:grid-cols-4"
        >
          <button
            v-for="pl in playlists"
            :key="pl.id"
            type="button"
            class="group flex flex-col overflow-hidden rounded-2xl border border-canvas-border bg-canvas-card text-left transition hover:-translate-y-0.5 hover:border-accent/60 hover:shadow-xl"
            @click="openPlaylistDetail(pl.id, true)"
          >
            <!-- 四宫格拼贴或主封面 -->
            <div class="relative aspect-[4/3] w-full overflow-hidden bg-zinc-900">
              <div
                v-if="pl.previewMediaIds && pl.previewMediaIds.length >= 4 && !pl.coverMediaId"
                class="grid h-full w-full grid-cols-2 grid-rows-2 gap-0.5"
              >
                <img
                  v-for="pid in pl.previewMediaIds.slice(0, 4)"
                  :key="pid"
                  :src="mediaThumbUrl(pid)"
                  :alt="pl.name"
                  loading="lazy"
                  class="h-full w-full object-cover"
                />
              </div>
              <img
                v-else-if="pl.coverMediaId"
                :src="mediaThumbUrl(pl.coverMediaId)"
                :alt="pl.name"
                loading="lazy"
                class="h-full w-full object-cover transition duration-500 group-hover:scale-105"
              />
              <div
                v-else
                class="flex h-full w-full items-center justify-center text-zinc-600"
              >
                <FolderKanban class="h-10 w-10" />
              </div>

              <div class="absolute right-2.5 top-2.5 flex items-center gap-1 rounded-md bg-black/75 px-2 py-0.5 text-[11px] font-medium text-white backdrop-blur-md">
                <span>{{ pl.itemCount }} 项</span>
                <span v-if="pl.videoCount > 0" class="text-emerald-300">· {{ pl.videoCount }}V</span>
              </div>
            </div>

            <div class="flex flex-1 flex-col justify-between p-4">
              <div>
                <h3 class="truncate text-sm font-semibold text-white group-hover:text-accent">
                  {{ pl.name }}
                </h3>
                <p v-if="pl.description" class="mt-1 line-clamp-2 text-xs text-zinc-400">
                  {{ pl.description }}
                </p>
              </div>
              <div class="mt-3 flex items-center justify-between text-[11px] text-zinc-500">
                <span>{{ pl.imageCount }}P · {{ pl.videoCount }}V</span>
                <span>{{ formatBytes(pl.totalSizeBytes) }}</span>
              </div>
            </div>
          </button>
        </div>
      </template>

      <!-- 子态 B：单个主题画册详情与播单画廊 -->
      <template v-else>
        <div class="mb-5 rounded-2xl border border-canvas-border bg-canvas-card p-4 sm:p-5">
          <div class="flex flex-wrap items-start justify-between gap-3">
            <div>
              <button
                type="button"
                class="inline-flex items-center gap-1 text-xs font-medium text-zinc-400 hover:text-white"
                @click="activePlaylist = null"
              >
                <ArrowLeft class="h-3.5 w-3.5" />
                <span>返回画册列表</span>
              </button>
              <h2 class="mt-2 text-xl font-bold text-white">{{ activePlaylist.name }}</h2>
              <p v-if="activePlaylist.description" class="mt-1 text-xs text-zinc-400">
                {{ activePlaylist.description }}
              </p>
              <div class="mt-2 text-xs text-zinc-500">
                共 {{ activePlaylist.itemCount }} 项（{{ activePlaylist.imageCount }} 张图 · {{ activePlaylist.videoCount }} 个视频 · {{ formatBytes(activePlaylist.totalSizeBytes) }}）
              </div>
            </div>

            <div class="flex flex-wrap items-center gap-2">
              <button
                v-if="playlistItems.length > 0"
                type="button"
                class="inline-flex items-center gap-1.5 rounded-xl bg-accent px-4 py-2 text-xs font-semibold text-white shadow-lg shadow-accent/20 transition hover:bg-accent-hover"
                @click="openPlaylistLightbox(0)"
              >
                <Play class="h-3.5 w-3.5" />
                <span>全屏画廊 / 连播</span>
              </button>

              <a
                v-if="activePlaylist.itemCount > 0"
                :href="buildExportZipUrl({ playlistId: activePlaylist.id })"
                class="inline-flex items-center gap-1.5 rounded-xl border border-canvas-border bg-canvas-elevated px-3.5 py-2 text-xs font-medium text-zinc-200 transition hover:border-accent hover:text-accent"
              >
                <Download class="h-3.5 w-3.5" />
                <span>导出画册 (.zip)</span>
              </a>

              <button
                type="button"
                class="inline-flex items-center gap-1 rounded-xl border border-canvas-border bg-canvas-elevated px-3 py-2 text-xs text-zinc-300 hover:text-white"
                @click="openEditCurrentPlaylist"
              >
                <Pencil class="h-3.5 w-3.5" />
                <span>编辑</span>
              </button>

              <button
                type="button"
                class="inline-flex items-center gap-1 rounded-xl border border-rose-500/35 bg-rose-500/10 px-3 py-2 text-xs text-rose-300 hover:bg-rose-500/20"
                @click="handleDeleteCurrentPlaylist"
              >
                <Trash2 class="h-3.5 w-3.5" />
                <span>删除画册</span>
              </button>
            </div>
          </div>

          <div class="mt-4 flex flex-wrap items-center justify-between gap-2 border-t border-canvas-border pt-3">
            <div class="flex items-center gap-1 rounded-xl border border-canvas-border bg-canvas-elevated p-1">
              <button
                type="button"
                class="rounded-lg px-2.5 py-1 text-xs font-medium"
                :class="plMediaFilter === '' ? 'bg-accent text-white' : 'text-zinc-400'"
                @click="plMediaFilter = ''"
              >
                全部
              </button>
              <button
                type="button"
                class="rounded-lg px-2.5 py-1 text-xs font-medium"
                :class="plMediaFilter === 'image' ? 'bg-accent text-white' : 'text-zinc-400'"
                @click="plMediaFilter = 'image'"
              >
                图片
              </button>
              <button
                type="button"
                class="rounded-lg px-2.5 py-1 text-xs font-medium"
                :class="plMediaFilter === 'video' ? 'bg-accent text-white' : 'text-zinc-400'"
                @click="plMediaFilter = 'video'"
              >
                视频
              </button>
            </div>

            <button
              type="button"
              class="inline-flex items-center gap-1.5 rounded-xl border border-canvas-border bg-canvas-elevated px-3 py-1.5 text-xs text-zinc-200 hover:border-zinc-600"
              @click="
                plSortMode = 'random';
                openPlaylistDetail(activePlaylist.id, true)
              "
            >
              <Shuffle class="h-3.5 w-3.5 text-amber-400" />
              <span>随机打乱</span>
            </button>
          </div>
        </div>

        <div
          v-if="playlistItems.length === 0 && !loadingPlaylistDetail"
          class="rounded-2xl border border-dashed border-zinc-700 py-14 text-center text-xs text-zinc-500"
        >
          该画册内暂无符合条件的媒体文件
        </div>

        <div v-else class="flex items-start gap-3 sm:gap-4">
          <div
            v-for="(col, colIdx) in playlistMasonryCols"
            :key="`pl-col-${colIdx}`"
            class="flex min-w-0 flex-1 flex-col gap-3 sm:gap-4"
          >
            <div
              v-for="entry in col"
              :key="entry.item.id"
              class="group relative flex flex-col overflow-hidden rounded-2xl border border-canvas-border bg-canvas-card"
            >
              <div
                class="relative w-full cursor-pointer overflow-hidden"
                :style="masonryMediaBoxStyle(entry.item)"
                @click="openPlaylistLightbox(entry.index)"
              >
                <img
                  :src="mediaThumbUrl(entry.item.id)"
                  :alt="entry.item.fileName"
                  loading="lazy"
                  decoding="async"
                  class="h-full w-full object-cover transition duration-500 group-hover:scale-105"
                />

                <div class="absolute right-2 top-2 z-10 flex items-center gap-1 opacity-85 sm:opacity-0 sm:group-hover:opacity-100">
                  <button
                    type="button"
                    class="rounded-lg bg-black/70 px-2 py-1 text-[10px] text-zinc-200 backdrop-blur-sm hover:bg-accent hover:text-white"
                    title="设为该画册封面"
                    @click.stop="handleSetPlaylistCover(entry.item.id)"
                  >
                    设封面
                  </button>
                  <button
                    type="button"
                    class="rounded-lg bg-black/70 p-1.5 text-zinc-300 backdrop-blur-sm hover:bg-rose-500 hover:text-white"
                    title="从画册移除"
                    @click.stop="handleRemoveFromPlaylist(entry.item.id)"
                  >
                    <X class="h-3 w-3" />
                  </button>
                </div>

                <template v-if="entry.item.mediaType === 'video'">
                  <div class="pointer-events-none absolute inset-0 flex items-center justify-center bg-black/25">
                    <div class="flex h-10 w-10 items-center justify-center rounded-full bg-accent/90 text-white">
                      <Play class="ml-0.5 h-4 w-4" />
                    </div>
                  </div>
                  <span class="absolute bottom-2 right-2 rounded bg-black/75 px-1.5 py-0.5 font-mono text-[10px] text-emerald-300">
                    {{ entry.item.durationSec ? formatDuration(entry.item.durationSec) : 'VIDEO' }}
                  </span>
                </template>
              </div>

              <div class="px-3 py-2 text-xs">
                <RouterLink
                  :to="`/albums/${entry.item.albumId}`"
                  class="block truncate text-zinc-300 hover:text-accent"
                >
                  <span class="font-medium text-white">{{ entry.item.coserName }}</span>
                  <span class="mx-1 text-zinc-600">·</span>
                  <span>{{ entry.item.albumTitle }}</span>
                </RouterLink>
              </div>
            </div>
          </div>
        </div>

        <div
          v-if="playlistItems.length < activePlaylist.total && plSortMode === 'recent'"
          class="mt-8 text-center"
        >
          <button
            type="button"
            :disabled="loadingPlaylistDetail"
            class="rounded-xl border border-canvas-border bg-canvas-card px-6 py-2.5 text-xs font-medium text-zinc-200"
            @click="openPlaylistDetail(activePlaylist.id, false)"
          >
            {{ loadingPlaylistDetail ? '加载中...' : `加载更多 (${playlistItems.length} / ${activePlaylist.total})` }}
          </button>
        </div>
      </template>
    </section>

    <!-- Tab 3: 收藏的套图 -->
    <section v-if="activeTab === 'albums'" class="mt-5">
      <div
        v-if="favAlbums.length === 0 && !loadingAlbums"
        class="rounded-2xl border border-dashed border-zinc-700 bg-canvas-card/50 py-16 text-center text-sm text-zinc-500"
      >
        暂无收藏的作品套图
      </div>
      <div
        v-else
        class="grid grid-cols-2 gap-3 sm:grid-cols-3 md:grid-cols-4 lg:grid-cols-5 xl:grid-cols-6 sm:gap-4"
      >
        <AlbumCard v-for="alb in favAlbums" :key="alb.id" :album="alb" />
      </div>

      <div v-if="favAlbums.length < totalFavAlbums" class="mt-8 text-center">
        <button
          type="button"
          :disabled="loadingAlbums"
          class="rounded-xl border border-canvas-border bg-canvas-card px-6 py-2.5 text-xs font-medium text-zinc-200 hover:border-zinc-600 disabled:opacity-50"
          @click="loadFavAlbums(false)"
        >
          {{ loadingAlbums ? '加载中...' : `加载更多 (${favAlbums.length} / ${totalFavAlbums})` }}
        </button>
      </div>
    </section>

    <!-- Tab 4: 收藏的 Coser -->
    <section v-if="activeTab === 'cosers'" class="mt-5">
      <div
        v-if="favCosers.length === 0 && !loadingCosers"
        class="rounded-2xl border border-dashed border-zinc-700 bg-canvas-card/50 py-16 text-center text-sm text-zinc-500"
      >
        暂无收藏的 Coser
      </div>
      <div
        v-else
        class="grid grid-cols-2 gap-3 sm:grid-cols-3 md:grid-cols-4 lg:grid-cols-5 xl:grid-cols-6 sm:gap-4"
      >
        <CoserCard v-for="c in favCosers" :key="c.id" :coser="c" />
      </div>
    </section>

    <!-- 新建 / 编辑主题画册模态框 -->
    <div
      v-if="showCreatePlaylistModal"
      class="fixed inset-0 z-50 flex items-center justify-center bg-black/75 p-4 backdrop-blur-sm"
      @click.self="showCreatePlaylistModal = false"
    >
      <div class="w-full max-w-md rounded-2xl border border-canvas-border bg-canvas-card p-6 shadow-2xl">
        <div class="flex items-center justify-between">
          <h3 class="text-base font-semibold text-white">
            {{ editingPlaylistId ? '编辑主题画册' : '新建主题画册 / 播单' }}
          </h3>
          <button
            type="button"
            class="rounded-lg p-1 text-zinc-400 hover:bg-white/10 hover:text-white"
            @click="showCreatePlaylistModal = false"
          >
            <X class="h-4 w-4" />
          </button>
        </div>

        <div class="mt-4 space-y-4 text-xs">
          <div>
            <label class="mb-1.5 block font-medium text-zinc-300">画册名称</label>
            <input
              v-model="newPlName"
              type="text"
              placeholder="如：4K 竖屏手机壁纸、舞蹈视频精选..."
              class="w-full rounded-xl border border-canvas-border bg-canvas-elevated px-3 py-2 text-sm text-white outline-none focus:border-accent"
              @keydown.enter="submitPlaylistForm"
            />
          </div>
          <div>
            <label class="mb-1.5 block font-medium text-zinc-300">简介备注（可选）</label>
            <textarea
              v-model="newPlDesc"
              rows="2"
              placeholder="记录该专题画册的选图偏好或用途..."
              class="w-full rounded-xl border border-canvas-border bg-canvas-elevated px-3 py-2 text-sm text-white outline-none focus:border-accent"
            />
          </div>
        </div>

        <div class="mt-6 flex justify-end gap-2.5">
          <button
            type="button"
            class="rounded-xl border border-canvas-border px-4 py-2 text-xs text-zinc-300"
            @click="showCreatePlaylistModal = false"
          >
            取消
          </button>
          <button
            type="button"
            :disabled="!newPlName.trim() || savingPlaylist"
            class="rounded-xl bg-accent px-4 py-2 text-xs font-semibold text-white disabled:opacity-50"
            @click="submitPlaylistForm"
          >
            {{ savingPlaylist ? '保存中...' : '保存' }}
          </button>
        </div>
      </div>
    </div>

    <!-- 精选墙批量加入画册弹窗 -->
    <PlaylistPickerModal
      :open="showBatchPlaylistPicker"
      :media-ids="Array.from(selectedHighlightIds)"
      :summary-label="`将勾选的 ${selectedHighlightIds.size} 项媒体收入画册`"
      @close="showBatchPlaylistPicker = false"
      @added="handlePlaylistAdded"
    />

    <!-- 全屏灯箱（精选墙或当前画册） -->
    <LightboxViewer
      v-if="lightboxOpen"
      :items="activeLightboxItems"
      :start-index="lightboxStartIdx"
      :album-title="activeLightboxTitle"
      :allow-switch-webtoon="false"
      @close="lightboxOpen = false"
    />

    <MobileFloatingNav :show-back="false" :has-bottom-tab="true" :threshold="480" />
  </div>
</template>
