<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { RouterLink, useRouter } from 'vue-router'
import {
  Search,
  X,
  Users,
  Images,
  Film,
  Heart,
  RefreshCw,
  ArrowRight,
  Sparkles,
  Dices,
  BookOpen,
  Columns2,
  LayoutGrid,
  Plus,
} from '@lucide/vue'
import {
  fetchExploreOverview,
  fetchGlobalSearch,
  fetchRandomAlbum,
  fetchRandomMedia,
  toggleMediaFavorite,
  triggerLibraryScan,
  type GlobalSearchResponse,
  type LibraryOverview,
  type MediaItem,
  type MediaWithContext,
  type ThemeChip,
} from '@/api/client'
import AlbumCard from '@/components/AlbumCard.vue'
import LightboxViewer from '@/components/reader/LightboxViewer.vue'
import { masonryMediaBoxStyle, useMasonryColumns } from '@/composables/useMasonryColumns'
import { formatBytes, mediaThumbUrl } from '@/utils/format'
import { useUiSyncStore } from '@/stores/uiSync'

defineOptions({
  name: 'ExploreView',
})

const router = useRouter()
const uiSyncStore = useUiSyncStore()
const overview = ref<LibraryOverview | null>(null)
const loading = ref(true)
const scanStarting = ref(false)

// 随机探索与无限续杯状态
const rollingAlbum = ref(false)
const randomFeed = ref<MediaWithContext[]>([])
const loadingRandomFeed = ref(false)
const appendingRandomFeed = ref(false)
const infiniteRandomEnabled = ref(false)
const randomLightboxOpen = ref(false)
const randomLightboxIdx = ref(0)
const randomSentinelRef = ref<HTMLElement | null>(null)
let randomObserver: IntersectionObserver | null = null

const { columns: randomMasonryCols } = useMasonryColumns(randomFeed, {
  hasCaptionFooter: true,
})

const searchQuery = ref('')
const aiQuickQuery = ref('')
const searching = ref(false)
const searchResult = ref<GlobalSearchResponse | null>(null)
const showAllThemes = ref(false)
let debounceTimer: ReturnType<typeof setTimeout> | null = null

const EXPLORE_AI_PROMPTS = [
  '海边 逆光 白裙',
  '黑丝 女仆 室内',
  '水手服 教室 阳光',
  '古风 汉服 油纸伞',
  '兔女郎 渔网袜',
  '夜景 赛博 霓虹',
]

const allThemeChips = computed<ThemeChip[]>(() => {
  const cache = uiSyncStore.themesCache
  if (!cache) return []
  return [...cache.customTags, ...(cache.aiTags ?? []), ...cache.autoThemes]
})

function submitAISemanticSearch(promptText?: string) {
  const target = (promptText ?? aiQuickQuery.value ?? searchQuery.value).trim()
  router.push({
    path: '/albums',
    query: target ? { mode: 'ai', q: target } : { mode: 'ai' },
  })
}

const displayedThemeChips = computed<ThemeChip[]>(() =>
  showAllThemes.value ? allThemeChips.value : allThemeChips.value.slice(0, 18),
)

async function loadOverview() {
  loading.value = true
  try {
    overview.value = await fetchExploreOverview()
    if (overview.value.continueAlbums) {
      uiSyncStore.clearFreshAlbumPatches(overview.value.continueAlbums)
    }
    if (overview.value.recentAlbums) {
      uiSyncStore.clearFreshAlbumPatches(overview.value.recentAlbums)
    }
  } finally {
    loading.value = false
  }
}

async function refreshRandomFeed() {
  loadingRandomFeed.value = true
  try {
    const res = await fetchRandomMedia({ limit: 18, mediaType: 'image' })
    randomFeed.value = res.items
  } finally {
    loadingRandomFeed.value = false
  }
}

async function appendMoreRandomFeed(batchSize = 18) {
  if (appendingRandomFeed.value || loadingRandomFeed.value) return
  appendingRandomFeed.value = true
  try {
    const existingIds = randomFeed.value.map((m) => m.id)
    const res = await fetchRandomMedia({
      limit: batchSize,
      mediaType: 'image',
      excludeIds: existingIds,
    })
    if (res.items.length > 0) {
      const seen = new Set(existingIds)
      const fresh = res.items.filter((item) => !seen.has(item.id))
      // 若全库图片均已在当前流展示过，则允许循环拼接新洗牌批次以保持无限流不断流
      randomFeed.value = [...randomFeed.value, ...(fresh.length > 0 ? fresh : res.items)]
    }
  } finally {
    appendingRandomFeed.value = false
  }
}

function setupRandomInfiniteObserver() {
  randomObserver?.disconnect()
  if (!infiniteRandomEnabled.value || !randomSentinelRef.value) return
  randomObserver = new IntersectionObserver(
    (entries) => {
      if (entries[0]?.isIntersecting) {
        appendMoreRandomFeed(18)
      }
    },
    { rootMargin: '520px 0px' },
  )
  randomObserver.observe(randomSentinelRef.value)
}

watch(infiniteRandomEnabled, (enabled) => {
  if (enabled) {
    appendMoreRandomFeed(18)
    nextTick(() => setupRandomInfiniteObserver())
  } else {
    randomObserver?.disconnect()
  }
})

async function openRandomBlindBox(unreadOnly: boolean) {
  rollingAlbum.value = true
  try {
    const alb = await fetchRandomAlbum({ unreadOnly })
    router.push(`/albums/${alb.id}`)
  } catch {
    // 若无未看套图则退回全库随机
    if (unreadOnly) {
      const alb = await fetchRandomAlbum({ unreadOnly: false })
      router.push(`/albums/${alb.id}`)
    }
  } finally {
    rollingAlbum.value = false
  }
}

async function handleToggleRandomItemFav(item: MediaWithContext) {
  const res = await toggleMediaFavorite(item.id)
  item.isFavorite = res.isFavorite
  if (overview.value) {
    overview.value.favoriteMediaCount = Math.max(
      0,
      overview.value.favoriteMediaCount + (res.isFavorite ? 1 : -1),
    )
  }
}

function openRandomLightbox(idx: number) {
  randomLightboxIdx.value = idx
  randomLightboxOpen.value = true
  if (idx >= randomFeed.value.length - 3) {
    appendMoreRandomFeed(18)
  }
}

function handleRandomLightboxPageChange(idx: number, _item: MediaItem) {
  randomLightboxIdx.value = idx
  if (idx >= randomFeed.value.length - 3) {
    appendMoreRandomFeed(18)
  }
}

watch(searchQuery, (q) => {
  if (debounceTimer) clearTimeout(debounceTimer)
  const trimmed = q.trim()
  if (!trimmed) {
    searchResult.value = null
    searching.value = false
    return
  }
  searching.value = true
  debounceTimer = setTimeout(async () => {
    try {
      searchResult.value = await fetchGlobalSearch(trimmed)
    } finally {
      searching.value = false
    }
  }, 220)
})

function submitFullThemeSearch() {
  const q = searchQuery.value.trim()
  if (!q) return
  router.push({ path: '/albums', query: { q } })
}

async function startInitialScan() {
  scanStarting.value = true
  try {
    await triggerLibraryScan('full')
    router.push('/library')
  } finally {
    scanStarting.value = false
  }
}

onMounted(async () => {
  await Promise.all([
    loadOverview(),
    refreshRandomFeed(),
    uiSyncStore.ensureThemesLoaded().catch(() => {}),
  ])
  nextTick(() => setupRandomInfiniteObserver())
})

onBeforeUnmount(() => {
  if (debounceTimer) clearTimeout(debounceTimer)
  randomObserver?.disconnect()
})
</script>

<template>
  <div class="mx-auto max-w-7xl px-4 py-6 sm:px-6 lg:px-8">
    <!-- 顶部标题、随机抽卡盲盒按钮与全局主题搜索框 -->
    <div class="flex flex-col gap-4 lg:flex-row lg:items-center lg:justify-between">
      <div>
        <h1 class="text-2xl font-bold tracking-tight text-white sm:text-3xl">探索馆藏</h1>
        <p class="mt-1 text-xs text-zinc-400 sm:text-sm">
          按主题、角色名、标签或 Coser 别名即时检索，或开启随机盲盒探索
        </p>
      </div>

      <div class="flex flex-col gap-2.5 sm:flex-row sm:items-center">
        <div
          v-if="overview && overview.albumCount > 0"
          class="flex items-center gap-2"
        >
          <button
            type="button"
            :disabled="rollingAlbum"
            class="inline-flex flex-1 items-center justify-center gap-1.5 rounded-xl bg-accent px-3.5 py-2.5 text-xs font-semibold text-white shadow-lg shadow-accent/20 transition hover:bg-accent-hover disabled:opacity-50 sm:flex-none"
            @click="openRandomBlindBox(true)"
          >
            <Dices class="h-4 w-4" :class="{ 'animate-spin': rollingAlbum }" />
            随机抽一套未看
          </button>

          <button
            type="button"
            :disabled="rollingAlbum"
            class="inline-flex items-center justify-center gap-1.5 rounded-xl border border-canvas-border bg-canvas-card px-3 py-2.5 text-xs font-medium text-zinc-200 transition hover:border-zinc-600 disabled:opacity-50"
            title="全库随机抽一套作品"
            @click="openRandomBlindBox(false)"
          >
            全库随机
          </button>
        </div>

        <div class="relative w-full sm:w-80 lg:w-96">
          <Search class="pointer-events-none absolute left-3.5 top-1/2 h-4 w-4 -translate-y-1/2 text-zinc-400" />
          <input
            v-model="searchQuery"
            type="search"
            placeholder="搜主题 / 角色 / 标签 / Coser（如：蕾姆、修女）"
            class="w-full rounded-xl border border-canvas-border bg-canvas-card py-2.5 pl-10 pr-9 text-sm text-white placeholder-zinc-500 outline-none transition focus:border-accent focus:ring-2 focus:ring-accent/20"
            @keydown.enter="submitFullThemeSearch"
            @keydown.esc="searchQuery = ''"
          />
          <button
            v-if="searchQuery"
            type="button"
            class="absolute right-2.5 top-1/2 -translate-y-1/2 rounded-md p-1 text-zinc-400 hover:text-white"
            @click="searchQuery = ''"
          >
            <X class="h-4 w-4" />
          </button>
        </div>
      </div>
    </div>

    <!-- 即时搜索结果面板 -->
    <section
      v-if="searchQuery.trim()"
      class="mt-6 rounded-2xl border border-canvas-border bg-canvas-elevated p-4 sm:p-6"
    >
      <div class="flex items-center justify-between">
        <h2 class="text-sm font-semibold text-zinc-200">
          「{{ searchQuery.trim() }}」的即时检索结果
        </h2>
        <button
          v-if="searchResult && searchResult.totalAlbums > 0"
          type="button"
          class="inline-flex items-center gap-1 text-xs font-medium text-accent hover:underline"
          @click="submitFullThemeSearch"
        >
          在作品库查看全部 {{ searchResult.totalAlbums }} 套
          <ArrowRight class="h-3.5 w-3.5" />
        </button>
      </div>

      <div v-if="searching" class="py-8 text-center text-sm text-zinc-500">正在检索...</div>

      <div v-else-if="searchResult" class="mt-4 space-y-6">
        <div v-if="searchResult.themes && searchResult.themes.length > 0">
          <div class="mb-2.5 text-xs font-medium text-zinc-400">匹配的标签与主题专题</div>
          <div class="flex flex-wrap gap-2">
            <RouterLink
              v-for="chip in searchResult.themes"
              :key="`sr-${chip.kind}-${chip.name}`"
              :to="{ path: '/albums', query: { q: chip.name } }"
              class="inline-flex items-center gap-1.5 rounded-full border border-canvas-border bg-canvas-card px-3 py-1 text-xs text-zinc-200 transition hover:border-accent hover:text-accent"
            >
              <span>{{ chip.kind === 'tag' ? `#${chip.name}` : chip.name }}</span>
              <span class="font-mono text-[10px] text-zinc-500">{{ chip.albumCount }}</span>
            </RouterLink>
          </div>
        </div>

        <div v-if="searchResult.cosers.length > 0">
          <div class="mb-2.5 text-xs font-medium text-zinc-400">匹配的 Coser</div>
          <div class="flex flex-wrap gap-2.5">
            <RouterLink
              v-for="c in searchResult.cosers"
              :key="c.id"
              :to="`/cosers/${c.id}`"
              class="flex items-center gap-2.5 rounded-xl border border-canvas-border bg-canvas-card px-3 py-2 transition hover:border-accent/60"
            >
              <img
                v-if="c.avatarMediaId"
                :src="mediaThumbUrl(c.avatarMediaId)"
                :alt="c.name"
                class="h-8 w-8 rounded-lg object-cover"
              />
              <div
                v-else
                class="flex h-8 w-8 items-center justify-center rounded-lg bg-zinc-800 text-xs font-bold text-zinc-400"
              >
                {{ c.name.slice(0, 1) }}
              </div>
              <div>
                <div class="text-xs font-semibold text-white">{{ c.name }}</div>
                <div class="text-[11px] text-zinc-400">{{ c.albumCount }} 套作品</div>
              </div>
            </RouterLink>
          </div>
        </div>

        <div v-if="searchResult.albums.length > 0">
          <div class="mb-3 text-xs font-medium text-zinc-400">
            匹配的主题作品（{{ searchResult.totalAlbums }} 套）
          </div>
          <div class="grid grid-cols-2 gap-3 sm:grid-cols-3 md:grid-cols-4 lg:grid-cols-6 sm:gap-4">
            <AlbumCard v-for="alb in searchResult.albums.slice(0, 12)" :key="alb.id" :album="alb" />
          </div>
        </div>

        <div
          v-if="searchResult.cosers.length === 0 && searchResult.albums.length === 0"
          class="py-8 text-center text-sm text-zinc-500"
        >
          未找到匹配的 Coser 或作品主题
        </div>
      </div>
    </section>

    <!-- 全库核心统计指标卡片 -->
    <section v-if="overview" class="mt-6 grid grid-cols-2 gap-3 lg:grid-cols-4 sm:gap-4">
      <RouterLink
        to="/cosers"
        class="rounded-2xl border border-canvas-border bg-canvas-card p-4 transition hover:border-zinc-700"
      >
        <div class="flex items-center justify-between text-xs text-zinc-400">
          <span>收录 Coser</span>
          <Users class="h-4 w-4 text-accent" />
        </div>
        <div class="mt-2 text-2xl font-bold text-white">{{ overview.coserCount }}</div>
        <div class="mt-1 text-[11px] text-zinc-500">
          总容量 {{ formatBytes(overview.totalSizeBytes) }}
        </div>
      </RouterLink>

      <RouterLink
        to="/albums"
        class="rounded-2xl border border-canvas-border bg-canvas-card p-4 transition hover:border-zinc-700"
      >
        <div class="flex items-center justify-between text-xs text-zinc-400">
          <span>已解压套图</span>
          <Images class="h-4 w-4 text-sky-400" />
        </div>
        <div class="mt-2 text-2xl font-bold text-white">
          {{ overview.albumCount.toLocaleString() }}
        </div>
        <div class="mt-1 text-[11px] text-zinc-500">
          {{ overview.imageCount.toLocaleString() }} 张高清图片
        </div>
      </RouterLink>

      <RouterLink
        to="/videos"
        class="rounded-2xl border border-canvas-border bg-canvas-card p-4 transition hover:border-zinc-700"
      >
        <div class="flex items-center justify-between text-xs text-zinc-400">
          <span>视频馆</span>
          <Film class="h-4 w-4 text-emerald-400" />
        </div>
        <div class="mt-2 text-2xl font-bold text-white">
          {{ overview.videoCount.toLocaleString() }}
        </div>
        <div class="mt-1 text-[11px] text-zinc-500">
          另有 {{ overview.archiveCount }} 个待解压包
        </div>
      </RouterLink>

      <RouterLink
        to="/favorites"
        class="rounded-2xl border border-canvas-border bg-canvas-card p-4 transition hover:border-zinc-700"
      >
        <div class="flex items-center justify-between text-xs text-zinc-400">
          <span>精选与收藏</span>
          <Heart class="h-4 w-4 text-rose-400" />
        </div>
        <div class="mt-2 text-2xl font-bold text-white">
          {{ overview.favoriteMediaCount.toLocaleString() }}
        </div>
        <div class="mt-1 text-[11px] text-zinc-500">
          {{ overview.favoriteAlbumCount }} 套作品 · {{ overview.favoriteCoserCount }} 位 Coser
        </div>
      </RouterLink>
    </section>

    <!-- Phase 5: 离线 AI 自然语言以文搜图快捷卡片 -->
    <section
      class="mt-6 rounded-2xl border border-purple-500/30 bg-gradient-to-r from-purple-950/35 via-canvas-card to-canvas-card p-4 sm:p-5"
    >
      <div class="flex flex-col gap-3 lg:flex-row lg:items-center lg:justify-between">
        <div>
          <div class="flex items-center gap-2">
            <Sparkles class="h-4 w-4 text-purple-400" />
            <h2 class="text-sm font-semibold text-white">离线 AI 自然语言以文搜图</h2>
            <span class="rounded-full bg-purple-500/20 px-2 py-0.5 text-[10px] font-medium text-purple-300">
              纯内网零外传
            </span>
          </div>
          <p class="mt-1 text-xs text-zinc-400">
            基于本地 Chinese-CLIP 视觉向量，直接描述服饰、丝袜、发色、场景或光影氛围跨库寻图
          </p>
        </div>

        <form
          class="flex w-full gap-2 lg:w-[26rem]"
          @submit.prevent="submitAISemanticSearch()"
        >
          <input
            v-model="aiQuickQuery"
            type="text"
            placeholder="例如：海边 逆光 白裙 / 黑丝 女仆 沙发..."
            class="min-w-0 flex-1 rounded-xl border border-purple-500/35 bg-canvas-elevated px-3.5 py-2 text-xs text-white placeholder-zinc-500 outline-none focus:border-purple-400"
          />
          <button
            type="submit"
            class="inline-flex shrink-0 items-center gap-1.5 rounded-xl bg-purple-600 px-3.5 py-2 text-xs font-semibold text-white shadow-md shadow-purple-600/25 transition hover:bg-purple-500"
          >
            <Sparkles class="h-3.5 w-3.5" />
            AI 搜图
          </button>
        </form>
      </div>

      <div class="mt-3 flex flex-wrap items-center gap-1.5">
        <span class="mr-1 text-[11px] text-zinc-500">试试搜索：</span>
        <button
          v-for="p in EXPLORE_AI_PROMPTS"
          :key="p"
          type="button"
          class="rounded-full border border-purple-500/25 bg-purple-500/10 px-2.5 py-0.5 text-[11px] text-purple-200 transition hover:border-purple-400 hover:bg-purple-500/25"
          @click="submitAISemanticSearch(p)"
        >
          {{ p }}
        </button>
      </div>
    </section>

    <!-- 热门标签与高频主题聚合漫游墙 -->
    <section
      v-if="allThemeChips.length > 0"
      class="mt-6 rounded-2xl border border-canvas-border bg-canvas-card p-4 sm:p-5"
    >
      <div class="flex items-center justify-between gap-2">
        <div class="flex items-center gap-2">
          <h2 class="text-sm font-semibold text-white">热门标签与高频主题漫游</h2>
          <span class="hidden text-xs text-zinc-500 sm:inline">
            自动聚合全库自定义 #标签 与高频角色/穿搭词，点击一键筛选专题
          </span>
        </div>
        <button
          v-if="allThemeChips.length > 18"
          type="button"
          class="shrink-0 text-xs font-medium text-accent hover:underline"
          @click="showAllThemes = !showAllThemes"
        >
          {{ showAllThemes ? '收起' : `展开全部 (${allThemeChips.length})` }}
        </button>
      </div>

      <div class="mt-3 flex flex-wrap gap-2">
        <RouterLink
          v-for="chip in displayedThemeChips"
          :key="`${chip.kind}-${chip.name}`"
          :to="{ path: '/albums', query: { q: chip.name } }"
          class="inline-flex items-center gap-1.5 rounded-full border px-3 py-1 text-xs transition"
          :class="
            chip.kind === 'tag'
              ? 'border-accent/40 bg-accent/10 font-medium text-accent hover:bg-accent hover:text-white'
              : chip.kind === 'ai_tag'
                ? 'border-purple-500/40 bg-purple-500/10 font-medium text-purple-300 hover:bg-purple-600 hover:text-white'
                : 'border-canvas-border bg-canvas-elevated text-zinc-200 hover:border-accent/60 hover:text-accent'
          "
        >
          <Sparkles v-if="chip.kind === 'ai_tag'" class="h-3 w-3" />
          <span>{{ chip.kind === 'tag' ? `#${chip.name}` : chip.name }}</span>
          <span class="font-mono text-[10px] opacity-65">{{ chip.albumCount }}</span>
        </RouterLink>
      </div>
    </section>

    <!-- 首次空库引导卡片 -->
    <section
      v-if="!loading && overview && overview.albumCount === 0 && overview.archiveCount === 0"
      class="mt-8 rounded-2xl border border-dashed border-zinc-700 bg-canvas-card/60 p-8 text-center sm:p-12"
    >
      <Sparkles class="mx-auto h-10 w-10 text-accent" />
      <h2 class="mt-4 text-lg font-semibold text-white">媒体库尚未执行首次索引</h2>
      <p class="mx-auto mt-2 max-w-lg text-sm text-zinc-400">
        点击下方按钮开始扫描挂载的 Cosplay 目录，系统将自动识别多层目录结构、提取 Coser 与作品主题，并在后台静默生成 WebP 高清缩略图（源目录零写入）。
      </p>
      <button
        type="button"
        :disabled="scanStarting"
        class="mt-6 inline-flex items-center gap-2 rounded-xl bg-accent px-5 py-2.5 text-sm font-semibold text-white shadow-lg shadow-accent/25 transition hover:bg-accent-hover disabled:opacity-50"
        @click="startInitialScan"
      >
        <RefreshCw class="h-4 w-4" :class="{ 'animate-spin': scanStarting }" />
        {{ scanStarting ? '正在启动扫描...' : '立即开始首次全量扫描' }}
      </button>
    </section>

    <!-- 继续上次浏览专区（有阅读中作品时自动出现） -->
    <section
      v-if="overview && overview.continueAlbums && overview.continueAlbums.length > 0"
      class="mt-8"
    >
      <div class="mb-4 flex items-center justify-between">
        <h2 class="inline-flex items-center gap-2 text-lg font-semibold text-white">
          <BookOpen class="h-5 w-5 text-accent" />
          继续上次浏览
        </h2>
        <RouterLink
          :to="{ path: '/albums', query: { readStatus: '1', sort: 'last_read' } }"
          class="inline-flex items-center gap-1 text-xs font-medium text-zinc-400 hover:text-accent"
        >
          全部阅读中
          <ArrowRight class="h-3.5 w-3.5" />
        </RouterLink>
      </div>

      <div class="grid grid-cols-2 gap-3 sm:grid-cols-3 md:grid-cols-4 lg:grid-cols-6 sm:gap-4">
        <AlbumCard v-for="alb in overview.continueAlbums.slice(0, 6)" :key="alb.id" :album="alb" />
      </div>
    </section>

    <!-- 随机神图探索流（支持原比例瀑布流与无限续杯） -->
    <section v-if="randomFeed.length > 0" class="mt-8">
      <div class="mb-4 flex flex-wrap items-center justify-between gap-2.5">
        <div class="flex items-center gap-2">
          <h2 class="inline-flex items-center gap-2 text-lg font-semibold text-white">
            <Sparkles class="h-5 w-5 text-amber-400" />
            随机神图探索
          </h2>
          <span class="rounded-full bg-zinc-800 px-2 py-0.5 font-mono text-[11px] text-zinc-400">
            {{ randomFeed.length }}P
          </span>
        </div>

        <div class="flex flex-wrap items-center gap-2">
          <!-- 原比例瀑布流 vs 3:4 网格切换胶囊 -->
          <div class="flex items-center gap-1 rounded-xl border border-canvas-border bg-canvas-card p-1">
            <button
              type="button"
              class="inline-flex items-center gap-1 rounded-lg px-2.5 py-1 text-xs font-medium transition"
              :class="
                uiSyncStore.galleryLayout === 'masonry'
                  ? 'bg-accent text-white'
                  : 'text-zinc-400 hover:text-zinc-200'
              "
              title="按照片真实长宽比排布，完整展示横版宽景大片"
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
              title="统一 3:4 海报比例整齐排列"
              @click="uiSyncStore.setGalleryLayout('grid')"
            >
              <LayoutGrid class="h-3.5 w-3.5" />
              <span>3:4</span>
            </button>
          </div>

          <button
            type="button"
            class="inline-flex items-center gap-1.5 rounded-xl border px-3 py-1.5 text-xs font-medium transition"
            :class="
              infiniteRandomEnabled
                ? 'border-amber-400/50 bg-amber-400/15 text-amber-300'
                : 'border-canvas-border bg-canvas-card text-zinc-300 hover:border-zinc-600'
            "
            title="开启后向下滚动到底部将源源不断自动加载新神图"
            @click="infiniteRandomEnabled = !infiniteRandomEnabled"
          >
            <Sparkles class="h-3.5 w-3.5" />
            <span>{{ infiniteRandomEnabled ? '触底无限流：开' : '无限流' }}</span>
          </button>

          <button
            type="button"
            :disabled="loadingRandomFeed"
            class="inline-flex items-center gap-1.5 rounded-xl border border-canvas-border bg-canvas-card px-3 py-1.5 text-xs font-medium text-zinc-200 transition hover:border-zinc-600 disabled:opacity-50"
            @click="refreshRandomFeed"
          >
            <RefreshCw class="h-3.5 w-3.5" :class="{ 'animate-spin': loadingRandomFeed }" />
            重新洗牌
          </button>
        </div>
      </div>

      <!-- 布局模式 A：原比例无裁切多列瀑布流 -->
      <div
        v-if="uiSyncStore.galleryLayout === 'masonry'"
        class="flex items-start gap-3 sm:gap-4"
      >
        <div
          v-for="(col, colIdx) in randomMasonryCols"
          :key="`rand-col-${colIdx}`"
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
              @click="openRandomLightbox(entry.index)"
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
                class="absolute right-2 top-2 z-10 rounded-lg p-1.5 backdrop-blur-sm transition"
                :class="
                  entry.item.isFavorite
                    ? 'bg-rose-500 text-white opacity-100'
                    : 'bg-black/55 text-zinc-200 opacity-75 hover:bg-rose-500 hover:text-white'
                "
                title="收入单张精选墙"
                @click.stop="handleToggleRandomItemFav(entry.item)"
              >
                <Heart class="h-3.5 w-3.5" :class="{ 'fill-current': entry.item.isFavorite }" />
              </button>
            </div>

            <RouterLink
              :to="`/albums/${entry.item.albumId}`"
              class="truncate px-3 py-2 text-[11px] text-zinc-400 hover:text-accent"
              :title="`${entry.item.coserName} · ${entry.item.albumTitle}`"
            >
              <span class="font-medium text-zinc-200">{{ entry.item.coserName }}</span>
              <span class="mx-1 text-zinc-600">·</span>
              <span>{{ entry.item.albumTitle }}</span>
            </RouterLink>
          </div>
        </div>
      </div>

      <!-- 布局模式 B：整齐 3:4 海报网格 -->
      <div
        v-else
        class="grid grid-cols-2 gap-3 sm:grid-cols-3 md:grid-cols-4 lg:grid-cols-6 sm:gap-4"
      >
        <div
          v-for="(item, idx) in randomFeed"
          :key="item.id"
          class="group relative flex flex-col overflow-hidden rounded-2xl border border-canvas-border bg-canvas-card transition hover:-translate-y-0.5 hover:border-zinc-700"
        >
          <div
            class="relative aspect-[3/4] w-full cursor-pointer overflow-hidden"
            :style="{ backgroundColor: item.dominantColor || '#18181d' }"
            @click="openRandomLightbox(idx)"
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
              class="absolute right-2 top-2 z-10 rounded-lg p-1.5 backdrop-blur-sm transition"
              :class="
                item.isFavorite
                  ? 'bg-rose-500 text-white opacity-100'
                  : 'bg-black/55 text-zinc-200 opacity-75 hover:bg-rose-500 hover:text-white'
              "
              title="收入单张精选墙"
              @click.stop="handleToggleRandomItemFav(item)"
            >
              <Heart class="h-3.5 w-3.5" :class="{ 'fill-current': item.isFavorite }" />
            </button>
          </div>

          <RouterLink
            :to="`/albums/${item.albumId}`"
            class="truncate px-3 py-2 text-[11px] text-zinc-400 hover:text-accent"
            :title="`${item.coserName} · ${item.albumTitle}`"
          >
            <span class="font-medium text-zinc-200">{{ item.coserName }}</span>
            <span class="mx-1 text-zinc-600">·</span>
            <span>{{ item.albumTitle }}</span>
          </RouterLink>
        </div>
      </div>

      <!-- 续杯加载控制区（灯箱内向右划到底也会自动静默续杯） -->
      <div ref="randomSentinelRef" class="mt-5 flex flex-wrap items-center justify-center gap-3">
        <button
          type="button"
          :disabled="appendingRandomFeed"
          class="inline-flex items-center gap-1.5 rounded-xl border border-canvas-border bg-canvas-card px-5 py-2 text-xs font-medium text-zinc-200 transition hover:border-accent hover:text-accent disabled:opacity-50"
          @click="appendMoreRandomFeed(18)"
        >
          <RefreshCw v-if="appendingRandomFeed" class="h-3.5 w-3.5 animate-spin" />
          <Plus v-else class="h-3.5 w-3.5" />
          <span>{{ appendingRandomFeed ? '正在抽取新神图...' : '继续加载 18 张不重复神图' }}</span>
        </button>

        <button
          v-if="!infiniteRandomEnabled"
          type="button"
          class="text-xs text-zinc-400 underline-offset-4 hover:text-amber-300 hover:underline"
          @click="infiniteRandomEnabled = true"
        >
          开启触底自动无限刷图 →
        </button>
      </div>
    </section>

    <!-- 最近新增入库作品 -->
    <section v-if="overview && overview.recentAlbums.length > 0" class="mt-10">
      <div class="mb-4 flex items-center justify-between">
        <h2 class="text-lg font-semibold text-white">最近新增入库</h2>
        <RouterLink
          :to="{ path: '/albums', query: { sort: 'recent' } }"
          class="inline-flex items-center gap-1 text-xs font-medium text-zinc-400 hover:text-accent"
        >
          查看全部作品
          <ArrowRight class="h-3.5 w-3.5" />
        </RouterLink>
      </div>

      <div class="grid grid-cols-2 gap-3 sm:grid-cols-3 md:grid-cols-4 lg:grid-cols-6 sm:gap-4">
        <AlbumCard v-for="alb in overview.recentAlbums" :key="alb.id" :album="alb" />
      </div>
    </section>

    <LightboxViewer
      v-if="randomLightboxOpen"
      :items="randomFeed"
      :start-index="randomLightboxIdx"
      album-title="随机神图探索"
      :allow-switch-webtoon="false"
      @close="randomLightboxOpen = false"
      @page-change="handleRandomLightboxPageChange"
    />
  </div>
</template>
