<script setup lang="ts">
import { onMounted, ref, watch } from 'vue'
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
} from '@lucide/vue'
import {
  fetchAlbums,
  fetchCosers,
  fetchFavoriteMedia,
  toggleMediaFavorite,
  type Album,
  type Coser,
  type MediaWithContext,
} from '@/api/client'
import AlbumCard from '@/components/AlbumCard.vue'
import CoserCard from '@/components/CoserCard.vue'
import LightboxViewer from '@/components/reader/LightboxViewer.vue'
import MobileFloatingNav from '@/components/MobileFloatingNav.vue'
import { masonryMediaBoxStyle, useMasonryColumns } from '@/composables/useMasonryColumns'
import { formatDuration, mediaThumbUrl } from '@/utils/format'
import { useUiSyncStore } from '@/stores/uiSync'

defineOptions({
  name: 'FavoritesView',
})

const uiSyncStore = useUiSyncStore()

const activeTab = ref<'highlights' | 'albums' | 'cosers'>('highlights')

// Tab 1: 单张精选神图 & 视频墙
const mediaFilter = ref<'' | 'image' | 'video'>('')
const selectedCoserId = ref<number>(0)
const allCosers = ref<Coser[]>([])
const sortMode = ref<'recent' | 'random'>('recent')
const highlights = ref<MediaWithContext[]>([])
const totalHighlights = ref(0)
const loadingHighlights = ref(false)
const PAGE_SIZE = 48

const { columns: highlightMasonryCols } = useMasonryColumns(highlights, {
  hasCaptionFooter: true,
})

const lightboxOpen = ref(false)
const lightboxStartIdx = ref(0)

// Tab 2: 收藏的套图
const favAlbums = ref<Album[]>([])
const totalFavAlbums = ref(0)
const loadingAlbums = ref(false)

// Tab 3: 收藏的 Coser
const favCosers = ref<Coser[]>([])
const loadingCosers = ref(false)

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
  } finally {
    loadingHighlights.value = false
  }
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

function openHighlightLightbox(idx: number) {
  lightboxStartIdx.value = idx
  lightboxOpen.value = true
}

async function handleToggleCardFav(item: MediaWithContext) {
  const res = await toggleMediaFavorite(item.id)
  item.isFavorite = res.isFavorite
  if (!res.isFavorite) {
    highlights.value = highlights.value.filter((x) => x.id !== item.id)
    totalHighlights.value = Math.max(0, totalHighlights.value - 1)
  }
}

function reshuffleHighlights() {
  sortMode.value = 'random'
  loadHighlights(true)
}

watch([mediaFilter, selectedCoserId, sortMode], () => {
  loadHighlights(true)
})

onMounted(() => {
  Promise.all([loadHighlights(true), loadFavAlbums(true), loadFavCosers()])
})
</script>

<template>
  <div class="mx-auto max-w-7xl px-4 py-6 sm:px-6 lg:px-8">
    <div class="flex flex-col gap-3 sm:flex-row sm:items-end sm:justify-between">
      <div>
        <h1 class="text-2xl font-bold tracking-tight text-white sm:text-3xl">精选与收藏</h1>
        <p class="mt-1 text-xs text-zinc-400 sm:text-sm">
          跨套图汇聚你点亮过的每一张神图、经典作品套图与常看本命 Coser
        </p>
      </div>
    </div>

    <!-- 三级收藏切换 Tab -->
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
              title="按照片真实长宽比排布"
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
              title="统一 3:4 海报网格"
              @click="uiSyncStore.setGalleryLayout('grid')"
            >
              <LayoutGrid class="h-3.5 w-3.5" />
              <span>3:4</span>
            </button>
          </div>

          <button
            type="button"
            class="inline-flex items-center gap-1.5 rounded-xl border border-canvas-border bg-canvas-card px-3 py-1.5 text-xs font-medium text-zinc-200 transition hover:border-zinc-600"
            @click="reshuffleHighlights"
          >
            <Shuffle class="h-3.5 w-3.5 text-amber-400" />
            随机洗牌
          </button>

          <button
            v-if="highlights.length > 0"
            type="button"
            class="inline-flex items-center gap-1.5 rounded-xl bg-accent px-3.5 py-1.5 text-xs font-semibold text-white shadow-lg shadow-accent/20 transition hover:bg-accent-hover"
            @click="openHighlightLightbox(0)"
          >
            <Play class="h-3.5 w-3.5" />
            全屏画廊欣赏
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
            class="group relative flex flex-col overflow-hidden rounded-2xl border border-canvas-border bg-canvas-card transition hover:-translate-y-0.5 hover:border-zinc-700"
          >
            <div
              class="relative w-full cursor-pointer overflow-hidden"
              :style="masonryMediaBoxStyle(entry.item)"
              @click="openHighlightLightbox(entry.index)"
            >
              <img
                :src="mediaThumbUrl(entry.item.id)"
                :alt="entry.item.fileName"
                loading="lazy"
                decoding="async"
                class="h-full w-full object-cover transition duration-500 group-hover:scale-105"
              />

              <button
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
          class="group relative flex flex-col overflow-hidden rounded-2xl border border-canvas-border bg-canvas-card transition hover:-translate-y-0.5 hover:border-zinc-700"
        >
          <div
            class="relative aspect-[3/4] w-full cursor-pointer overflow-hidden"
            :style="{ backgroundColor: item.dominantColor || '#18181d' }"
            @click="openHighlightLightbox(idx)"
          >
            <img
              :src="mediaThumbUrl(item.id)"
              :alt="item.fileName"
              loading="lazy"
              decoding="async"
              class="h-full w-full object-cover transition duration-500 group-hover:scale-105"
            />

            <button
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

    <!-- Tab 2: 收藏的套图 -->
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

    <!-- Tab 3: 收藏的 Coser -->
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

    <!-- 精选墙全屏灯箱（支持跨套图连看与一键溯源看原套图 / Coser 主页） -->
    <LightboxViewer
      v-if="lightboxOpen"
      :items="highlights"
      :start-index="lightboxStartIdx"
      album-title="单张精选墙"
      :allow-switch-webtoon="false"
      @close="lightboxOpen = false"
    />

    <MobileFloatingNav :show-back="false" :has-bottom-tab="true" :threshold="480" />
  </div>
</template>
