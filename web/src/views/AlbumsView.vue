<script setup lang="ts">
import { computed, onActivated, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { RouterLink, useRoute, useRouter } from 'vue-router'
import {
  Search,
  X,
  Film,
  Heart,
  Sparkles,
  Columns2,
  LayoutGrid,
  HardDrive,
} from '@lucide/vue'
import {
  fetchAISemanticSearch,
  fetchAlbums,
  fetchCosers,
  toggleMediaFavorite,
  type AISemanticSearchResponse,
  type Album,
  type Coser,
  type ScoredMediaWithContext,
  type ThemeChip,
} from '@/api/client'
import AlbumCard from '@/components/AlbumCard.vue'
import MobileFloatingNav from '@/components/MobileFloatingNav.vue'
import LightboxViewer from '@/components/reader/LightboxViewer.vue'
import { masonryMediaBoxStyle, useMasonryColumns } from '@/composables/useMasonryColumns'
import { mediaThumbUrl } from '@/utils/format'
import { useUiSyncStore } from '@/stores/uiSync'

defineOptions({
  name: 'AlbumsView',
})

const AI_PROMPT_EXAMPLES = [
  '海边 逆光 白裙',
  '黑丝 女仆 室内',
  '水手服 教室 阳光',
  '古风 汉服 油纸伞',
  '兔女郎 渔网袜',
  '夜景 赛博 霓虹',
  '泳装 泳池 夏日',
  '修女 暗调 哥特',
]

const route = useRoute()
const router = useRouter()
const uiSyncStore = useUiSyncStore()

const searchMode = ref<'keyword' | 'ai'>(route.query.mode === 'ai' ? 'ai' : 'keyword')
const query = ref(typeof route.query.q === 'string' ? route.query.q : '')
const videoFilter = ref<'all' | 'video' | 'image'>(
  route.query.hasVideo === 'true' ? 'video' : route.query.hasVideo === 'false' ? 'image' : 'all',
)
const readStatusFilter = ref<string>(
  typeof route.query.readStatus === 'string' ? route.query.readStatus : 'all',
)
const favoriteOnly = ref(route.query.favoriteOnly === 'true')
const sortBy = ref(typeof route.query.sort === 'string' ? route.query.sort : 'recent')

// 关键词模式状态
const albums = ref<Album[]>([])
const total = ref(0)
const loading = ref(false)
const PAGE_SIZE = 48

// AI 自然语言以文搜图状态
const cosers = ref<Coser[]>([])
const aiCoserId = ref<number>(
  typeof route.query.coserId === 'string' ? Number(route.query.coserId) || 0 : 0,
)
const aiTargetView = ref<'both' | 'media' | 'albums'>('both')
const aiSearching = ref(false)
const aiError = ref('')
const aiResult = ref<AISemanticSearchResponse | null>(null)
const aiLightboxOpen = ref(false)
const aiLightboxIdx = ref(0)

const aiMediaList = computed<ScoredMediaWithContext[]>(() => aiResult.value?.mediaItems ?? [])
const { columns: aiMasonryCols } = useMasonryColumns(aiMediaList, {
  hasCaptionFooter: true,
})

const hotThemeChips = computed<ThemeChip[]>(() => {
  const cache = uiSyncStore.themesCache
  if (!cache) return []
  return [...cache.customTags, ...(cache.aiTags ?? []), ...cache.autoThemes].slice(0, 32)
})

function isChipSelected(name: string): boolean {
  return searchMode.value === 'keyword' && query.value.trim().toLowerCase() === name.trim().toLowerCase()
}

function toggleThemeChip(name: string) {
  searchMode.value = 'keyword'
  if (isChipSelected(name)) {
    query.value = ''
  } else {
    query.value = name
  }
}

function applyAIPromptExample(prompt: string) {
  searchMode.value = 'ai'
  query.value = prompt
  syncUrlQuery()
  void runAISearch()
}

let debounceTimer: ReturnType<typeof setTimeout> | null = null
let suppressFilterWatch = false

async function loadList(reset = true) {
  loading.value = true
  try {
    const offset = reset ? 0 : albums.value.length
    const hasVideo =
      videoFilter.value === 'video' ? true : videoFilter.value === 'image' ? false : null
    const readStatus =
      readStatusFilter.value === 'all' ? null : Number(readStatusFilter.value)
    const res = await fetchAlbums({
      q: query.value.trim() || undefined,
      hasVideo,
      readStatus,
      favoriteOnly: favoriteOnly.value,
      sort: sortBy.value,
      limit: PAGE_SIZE,
      offset,
    })
    albums.value = reset ? res.items : [...albums.value, ...res.items]
    total.value = res.total
    uiSyncStore.clearFreshAlbumPatches(res.items)
  } finally {
    loading.value = false
  }
}

async function runAISearch() {
  const q = query.value.trim()
  if (!q) {
    aiResult.value = null
    aiError.value = ''
    return
  }
  aiSearching.value = true
  aiError.value = ''
  try {
    const res = await fetchAISemanticSearch({
      q,
      target: 'both',
      coserId: aiCoserId.value > 0 ? aiCoserId.value : undefined,
      limit: 60,
      albumLimit: 18,
    })
    aiResult.value = res
    if (res.albums.length > 0) {
      uiSyncStore.clearFreshAlbumPatches(res.albums)
    }
  } catch (err) {
    aiError.value = err instanceof Error ? err.message : '离线 AI 语义检索暂时不可用'
  } finally {
    aiSearching.value = false
  }
}

function switchSearchMode(next: 'keyword' | 'ai') {
  if (searchMode.value === next) return
  searchMode.value = next
  syncUrlQuery()
  if (next === 'ai') {
    if (cosers.value.length === 0) {
      fetchCosers().then((r) => (cosers.value = r.items)).catch(() => {})
    }
    if (query.value.trim()) {
      void runAISearch()
    }
  } else {
    void loadList(true)
  }
}

function syncUrlQuery() {
  const nextQuery: Record<string, string> = {}
  if (searchMode.value === 'ai') {
    nextQuery.mode = 'ai'
    if (query.value.trim()) nextQuery.q = query.value.trim()
    if (aiCoserId.value > 0) nextQuery.coserId = String(aiCoserId.value)
  } else {
    if (query.value.trim()) nextQuery.q = query.value.trim()
    if (videoFilter.value === 'video') nextQuery.hasVideo = 'true'
    if (videoFilter.value === 'image') nextQuery.hasVideo = 'false'
    if (readStatusFilter.value !== 'all') nextQuery.readStatus = readStatusFilter.value
    if (favoriteOnly.value) nextQuery.favoriteOnly = 'true'
    if (sortBy.value !== 'recent') nextQuery.sort = sortBy.value
  }
  router.replace({ query: nextQuery })
}

watch([videoFilter, readStatusFilter, favoriteOnly, sortBy], () => {
  if (suppressFilterWatch || searchMode.value !== 'keyword') return
  syncUrlQuery()
  loadList(true)
})

watch(aiCoserId, () => {
  if (suppressFilterWatch || searchMode.value !== 'ai') return
  syncUrlQuery()
  if (query.value.trim()) {
    void runAISearch()
  }
})

watch(query, () => {
  if (suppressFilterWatch) return
  if (debounceTimer) clearTimeout(debounceTimer)
  debounceTimer = setTimeout(() => {
    syncUrlQuery()
    if (searchMode.value === 'ai') {
      void runAISearch()
    } else {
      void loadList(true)
    }
  }, searchMode.value === 'ai' ? 320 : 220)
})

async function handleToggleAIMediaFav(item: ScoredMediaWithContext) {
  const res = await toggleMediaFavorite(item.id)
  item.isFavorite = res.isFavorite
}

function openAILightbox(idx: number) {
  aiLightboxIdx.value = idx
  aiLightboxOpen.value = true
}

function formatScorePct(score: number): string {
  return `${(score * 100).toFixed(1)}%`
}

function syncFromExternalRouteQueryIfChanged() {
  const nextMode: 'keyword' | 'ai' = route.query.mode === 'ai' ? 'ai' : 'keyword'
  const nextQ = typeof route.query.q === 'string' ? route.query.q : ''
  const nextVideo: 'all' | 'video' | 'image' =
    route.query.hasVideo === 'true'
      ? 'video'
      : route.query.hasVideo === 'false'
        ? 'image'
        : 'all'
  const nextRead = typeof route.query.readStatus === 'string' ? route.query.readStatus : 'all'
  const nextFav = route.query.favoriteOnly === 'true'
  const nextSort = typeof route.query.sort === 'string' ? route.query.sort : 'recent'
  const nextCoser =
    typeof route.query.coserId === 'string' ? Number(route.query.coserId) || 0 : 0

  const hasDiff =
    nextMode !== searchMode.value ||
    nextQ !== query.value ||
    nextVideo !== videoFilter.value ||
    nextRead !== readStatusFilter.value ||
    nextFav !== favoriteOnly.value ||
    nextSort !== sortBy.value ||
    nextCoser !== aiCoserId.value

  if (!hasDiff) return

  suppressFilterWatch = true
  searchMode.value = nextMode
  query.value = nextQ
  videoFilter.value = nextVideo
  readStatusFilter.value = nextRead
  favoriteOnly.value = nextFav
  sortBy.value = nextSort
  aiCoserId.value = nextCoser
  suppressFilterWatch = false

  if (nextMode === 'ai') {
    if (cosers.value.length === 0) {
      fetchCosers().then((r) => (cosers.value = r.items)).catch(() => {})
    }
    void runAISearch()
  } else {
    void loadList(true)
  }
}

onMounted(() => {
  if (searchMode.value === 'ai') {
    fetchCosers().then((r) => (cosers.value = r.items)).catch(() => {})
    if (query.value.trim()) {
      void runAISearch()
    }
  } else {
    void loadList(true)
  }
  uiSyncStore.ensureThemesLoaded().catch(() => {})
})

onActivated(() => {
  syncFromExternalRouteQueryIfChanged()
  uiSyncStore.ensureThemesLoaded().catch(() => {})
})

onBeforeUnmount(() => {
  if (debounceTimer) clearTimeout(debounceTimer)
})
</script>

<template>
  <div class="mx-auto max-w-7xl px-4 py-6 sm:px-6 lg:px-8">
    <div class="flex flex-col gap-4 xl:flex-row xl:items-end xl:justify-between">
      <div>
        <div class="flex flex-wrap items-center gap-2.5">
          <h1 class="text-2xl font-bold tracking-tight text-white sm:text-3xl">
            {{ searchMode === 'ai' ? 'AI 视觉语义搜图' : '作品库 · 主题检索' }}
          </h1>
          <!-- 关键词 vs AI 语义搜图双引擎切换器 -->
          <div class="inline-flex items-center gap-1 rounded-xl border border-canvas-border bg-canvas-card p-1">
            <button
              type="button"
              class="rounded-lg px-2.5 py-1 text-xs font-medium transition"
              :class="
                searchMode === 'keyword'
                  ? 'bg-accent text-white'
                  : 'text-zinc-400 hover:text-zinc-200'
              "
              @click="switchSearchMode('keyword')"
            >
              关键词
            </button>
            <button
              type="button"
              class="inline-flex items-center gap-1 rounded-lg px-2.5 py-1 text-xs font-semibold transition"
              :class="
                searchMode === 'ai'
                  ? 'bg-purple-600 text-white shadow-sm shadow-purple-500/30'
                  : 'text-purple-300 hover:bg-purple-500/15'
              "
              @click="switchSearchMode('ai')"
            >
              <Sparkles class="h-3.5 w-3.5" />
              AI 语义搜图
            </button>
          </div>
        </div>

        <p v-if="searchMode === 'keyword'" class="mt-1 text-xs text-zinc-400 sm:text-sm">
          共匹配到 <span class="font-semibold text-zinc-200">{{ total.toLocaleString() }}</span> 套作品
        </p>
        <p v-else class="mt-1 text-xs text-zinc-400 sm:text-sm">
          离线 Chinese-CLIP 多模态检索（纯内网推理，支持按服饰、发色、构图、场景与光影自由描述画面）
        </p>
      </div>

      <div class="flex flex-col gap-2.5 sm:flex-row sm:flex-wrap sm:items-center">
        <div class="relative w-full sm:w-80">
          <Sparkles
            v-if="searchMode === 'ai'"
            class="pointer-events-none absolute left-3 top-1/2 h-4 w-4 -translate-y-1/2 text-purple-400"
          />
          <Search
            v-else
            class="pointer-events-none absolute left-3 top-1/2 h-4 w-4 -translate-y-1/2 text-zinc-400"
          />
          <input
            v-model="query"
            type="search"
            :placeholder="
              searchMode === 'ai'
                ? '描述画面内容，如：海边 逆光 白裙...'
                : '搜主题、角色名、标签或 Coser...'
            "
            class="w-full rounded-xl border bg-canvas-card py-2 pl-9 pr-8 text-sm text-white placeholder-zinc-500 outline-none transition"
            :class="
              searchMode === 'ai'
                ? 'border-purple-500/45 focus:border-purple-400'
                : 'border-canvas-border focus:border-accent'
            "
            @keydown.enter="searchMode === 'ai' && runAISearch()"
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

        <!-- 关键词模式专属过滤栏 -->
        <template v-if="searchMode === 'keyword'">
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
            仅看收藏
          </button>

          <div class="flex items-center gap-1 rounded-xl border border-canvas-border bg-canvas-card p-1">
            <button
              type="button"
              class="rounded-lg px-2.5 py-1.5 text-xs font-medium transition"
              :class="videoFilter === 'all' ? 'bg-accent text-white' : 'text-zinc-400 hover:text-zinc-200'"
              @click="videoFilter = 'all'"
            >
              全部
            </button>
            <button
              type="button"
              class="inline-flex items-center gap-1 rounded-lg px-2.5 py-1.5 text-xs font-medium transition"
              :class="videoFilter === 'video' ? 'bg-accent text-white' : 'text-zinc-400 hover:text-zinc-200'"
              @click="videoFilter = 'video'"
            >
              <Film class="h-3.5 w-3.5" />
              含视频
            </button>
            <button
              type="button"
              class="rounded-lg px-2.5 py-1.5 text-xs font-medium transition"
              :class="videoFilter === 'image' ? 'bg-accent text-white' : 'text-zinc-400 hover:text-zinc-200'"
              @click="videoFilter = 'image'"
            >
              纯图片
            </button>
          </div>

          <select
            v-model="readStatusFilter"
            class="rounded-xl border border-canvas-border bg-canvas-card px-3 py-2 text-xs text-zinc-200 outline-none focus:border-accent"
          >
            <option value="all">全部阅读状态</option>
            <option value="0">未看</option>
            <option value="1">阅读中</option>
            <option value="2">已看完</option>
          </select>

          <select
            v-model="sortBy"
            class="rounded-xl border border-canvas-border bg-canvas-card px-3 py-2 text-xs text-zinc-200 outline-none focus:border-accent"
          >
            <option value="recent">最新入库</option>
            <option value="last_read">最近阅读</option>
            <option value="issue">期号正序</option>
            <option value="issue_desc">期号倒序</option>
            <option value="images">图片最多</option>
            <option value="size">体积最大</option>
            <option value="random">随机打乱</option>
          </select>
        </template>

        <!-- AI 语义模式专属过滤栏 -->
        <template v-else>
          <select
            v-model.number="aiCoserId"
            class="rounded-xl border border-canvas-border bg-canvas-card px-3 py-2 text-xs text-zinc-200 outline-none focus:border-purple-400"
          >
            <option :value="0">全部 Coser 范围</option>
            <option v-for="c in cosers" :key="c.id" :value="c.id">
              {{ c.name }} ({{ c.albumCount }})
            </option>
          </select>

          <div class="flex items-center gap-1 rounded-xl border border-canvas-border bg-canvas-card p-1">
            <button
              type="button"
              class="rounded-lg px-2.5 py-1.5 text-xs font-medium transition"
              :class="aiTargetView === 'both' ? 'bg-purple-600 text-white' : 'text-zinc-400 hover:text-zinc-200'"
              @click="aiTargetView = 'both'"
            >
              套图+单图
            </button>
            <button
              type="button"
              class="rounded-lg px-2.5 py-1.5 text-xs font-medium transition"
              :class="aiTargetView === 'media' ? 'bg-purple-600 text-white' : 'text-zinc-400 hover:text-zinc-200'"
              @click="aiTargetView = 'media'"
            >
              仅单图
            </button>
            <button
              type="button"
              class="rounded-lg px-2.5 py-1.5 text-xs font-medium transition"
              :class="aiTargetView === 'albums' ? 'bg-purple-600 text-white' : 'text-zinc-400 hover:text-zinc-200'"
              @click="aiTargetView = 'albums'"
            >
              仅套图
            </button>
          </div>

          <div class="flex items-center gap-1 rounded-xl border border-canvas-border bg-canvas-card p-1">
            <button
              type="button"
              class="inline-flex items-center gap-1 rounded-lg px-2 py-1 text-xs font-medium transition"
              :class="
                uiSyncStore.galleryLayout === 'masonry'
                  ? 'bg-accent text-white'
                  : 'text-zinc-400 hover:text-zinc-200'
              "
              @click="uiSyncStore.setGalleryLayout('masonry')"
            >
              <Columns2 class="h-3.5 w-3.5" />
            </button>
            <button
              type="button"
              class="inline-flex items-center gap-1 rounded-lg px-2 py-1 text-xs font-medium transition"
              :class="
                uiSyncStore.galleryLayout === 'grid'
                  ? 'bg-accent text-white'
                  : 'text-zinc-400 hover:text-zinc-200'
              "
              @click="uiSyncStore.setGalleryLayout('grid')"
            >
              <LayoutGrid class="h-3.5 w-3.5" />
            </button>
          </div>
        </template>
      </div>
    </div>

    <!-- AI 模式：自然语言灵感示例词条轨 -->
    <div
      v-if="searchMode === 'ai'"
      class="smooth-x-scroll mt-4 flex items-center gap-2 overflow-x-auto pb-1"
    >
      <span class="shrink-0 text-[11px] font-medium text-purple-300">灵感描述：</span>
      <button
        v-for="ex in AI_PROMPT_EXAMPLES"
        :key="ex"
        type="button"
        class="inline-flex shrink-0 items-center gap-1 rounded-full border px-3 py-1 text-xs transition"
        :class="
          query.trim() === ex
            ? 'border-purple-400 bg-purple-600 font-medium text-white'
            : 'border-purple-500/30 bg-purple-500/10 text-purple-200 hover:border-purple-400 hover:bg-purple-500/20'
        "
        @click="applyAIPromptExample(ex)"
      >
        <Sparkles class="h-3 w-3" />
        <span>{{ ex }}</span>
      </button>
    </div>

    <!-- 关键词模式：热门标签（含 AI 视觉标签）与高频主题快筛胶囊轨 -->
    <div
      v-else-if="hotThemeChips.length > 0"
      class="smooth-x-scroll mt-4 flex items-center gap-1.5 overflow-x-auto pb-1"
    >
      <span class="mr-1 shrink-0 text-[11px] font-medium text-zinc-500">热门专题：</span>
      <button
        v-for="chip in hotThemeChips"
        :key="`${chip.kind}-${chip.name}`"
        type="button"
        class="inline-flex shrink-0 items-center gap-1 rounded-full border px-2.5 py-1 text-xs transition"
        :class="
          isChipSelected(chip.name)
            ? 'border-accent bg-accent font-medium text-white shadow-sm'
            : chip.kind === 'tag'
              ? 'border-accent/35 bg-accent/10 text-accent hover:bg-accent/20'
              : chip.kind === 'ai_tag'
                ? 'border-purple-500/35 bg-purple-500/10 text-purple-300 hover:bg-purple-500/20'
                : 'border-canvas-border bg-canvas-card text-zinc-300 hover:border-zinc-600 hover:text-white'
        "
        @click="toggleThemeChip(chip.name)"
      >
        <Sparkles v-if="chip.kind === 'ai_tag'" class="h-3 w-3" />
        <span>{{ chip.kind === 'tag' ? `#${chip.name}` : chip.name }}</span>
        <span class="font-mono text-[10px] opacity-70">{{ chip.albumCount }}</span>
      </button>
    </div>

    <!-- ==================== 视图 A：离线 AI 视觉语义检索结果 ==================== -->
    <template v-if="searchMode === 'ai'">
      <div
        v-if="!query.trim()"
        class="mt-8 rounded-2xl border border-dashed border-purple-500/30 bg-purple-500/5 py-16 text-center"
      >
        <Sparkles class="mx-auto h-9 w-9 text-purple-400" />
        <h2 class="mt-3 text-base font-semibold text-white">输入自然语言画面描述开启多模态寻图</h2>
        <p class="mx-auto mt-1.5 max-w-md text-xs text-zinc-400">
          无需目录名或标签包含对应字眼，直接描述你想寻找的服饰、丝袜颜色、发型、场景或光影氛围，也可以点击上方灵感词一键体验。
        </p>
      </div>

      <div
        v-else-if="aiSearching"
        class="mt-8 rounded-2xl border border-canvas-border bg-canvas-card/50 py-16 text-center text-sm text-purple-300"
      >
        正在通过离线 Chinese-CLIP 编码语义并扫描内存向量库...
      </div>

      <div
        v-else-if="aiError"
        class="mt-8 rounded-2xl border border-rose-500/35 bg-rose-500/10 p-6 text-center"
      >
        <p class="text-sm text-rose-300">{{ aiError }}</p>
        <RouterLink
          to="/library?tab=ai"
          class="mt-3 inline-flex items-center gap-1.5 rounded-xl bg-canvas-card px-4 py-2 text-xs font-medium text-zinc-200 hover:text-white"
        >
          <HardDrive class="h-3.5 w-3.5 text-purple-400" />
          前往维护中心查看离线 AI 视觉引擎状态
        </RouterLink>
      </div>

      <div v-else-if="aiResult" class="mt-5 space-y-8">
        <div class="flex flex-wrap items-center justify-between gap-2 text-xs text-zinc-400">
          <span>
            已在
            <strong class="text-white">{{ aiResult.indexedMedia.toLocaleString() }}</strong>
            张已向量化媒体中完成精确余弦匹配（耗时
            <strong class="font-mono text-purple-300">{{ aiResult.durationMs }} ms</strong>）
          </span>
          <RouterLink
            v-if="aiResult.indexedMedia === 0"
            to="/library?tab=ai"
            class="text-purple-300 hover:underline"
          >
            向量索引尚为空，前往维护中心查看 AI 索引进度 →
          </RouterLink>
        </div>

        <!-- 1. 高匹配主题套图 -->
        <section
          v-if="(aiTargetView === 'both' || aiTargetView === 'albums') && aiResult.albums.length > 0"
        >
          <h2 class="mb-3.5 flex items-center gap-2 text-sm font-semibold text-white">
            <Sparkles class="h-4 w-4 text-purple-400" />
            高匹配作品套图 ({{ aiResult.albums.length }})
          </h2>
          <div class="grid grid-cols-2 gap-3 sm:grid-cols-3 md:grid-cols-4 lg:grid-cols-6 sm:gap-4">
            <div v-for="alb in aiResult.albums" :key="alb.id" class="relative">
              <div
                class="pointer-events-none absolute left-2 top-2 z-20 rounded-lg bg-purple-600/90 px-2 py-0.5 font-mono text-[10px] font-semibold text-white shadow backdrop-blur-sm"
              >
                ✨ {{ formatScorePct(alb.score) }}
              </div>
              <AlbumCard :album="alb" />
            </div>
          </div>
        </section>

        <!-- 2. 最契合画面单图瀑布流 -->
        <section
          v-if="(aiTargetView === 'both' || aiTargetView === 'media') && aiResult.mediaItems.length > 0"
        >
          <h2 class="mb-3.5 flex items-center gap-2 text-sm font-semibold text-white">
            <Sparkles class="h-4 w-4 text-amber-400" />
            最契合画面单图 ({{ aiResult.mediaItems.length }}P)
          </h2>

          <div
            v-if="uiSyncStore.galleryLayout === 'masonry'"
            class="flex items-start gap-3 sm:gap-4"
          >
            <div
              v-for="(col, colIdx) in aiMasonryCols"
              :key="`ai-col-${colIdx}`"
              class="flex min-w-0 flex-1 flex-col gap-3 sm:gap-4"
            >
              <div
                v-for="entry in col"
                :key="entry.item.id"
                class="group relative flex flex-col overflow-hidden rounded-2xl border border-canvas-border bg-canvas-card transition hover:-translate-y-0.5 hover:border-purple-500/50"
              >
                <div
                  class="relative w-full cursor-pointer overflow-hidden"
                  :style="masonryMediaBoxStyle(entry.item)"
                  @click="openAILightbox(entry.index)"
                >
                  <img
                    :src="mediaThumbUrl(entry.item.id)"
                    :alt="entry.item.fileName"
                    loading="lazy"
                    decoding="async"
                    class="h-full w-full object-cover transition duration-500 group-hover:scale-105"
                  />
                  <span
                    class="pointer-events-none absolute left-2 top-2 rounded-lg bg-black/65 px-2 py-0.5 font-mono text-[10px] font-medium text-purple-300 backdrop-blur-sm"
                  >
                    {{ formatScorePct(entry.item.score) }}
                  </span>
                  <button
                    type="button"
                    class="absolute right-2 top-2 z-10 rounded-lg p-1.5 backdrop-blur-sm transition"
                    :class="
                      entry.item.isFavorite
                        ? 'bg-rose-500 text-white'
                        : 'bg-black/55 text-zinc-200 opacity-75 hover:bg-rose-500 hover:text-white'
                    "
                    @click.stop="handleToggleAIMediaFav(entry.item)"
                  >
                    <Heart class="h-3.5 w-3.5" :class="{ 'fill-current': entry.item.isFavorite }" />
                  </button>
                </div>

                <RouterLink
                  :to="`/albums/${entry.item.albumId}`"
                  class="truncate px-3 py-2 text-[11px] text-zinc-400 hover:text-accent"
                >
                  <span class="font-medium text-zinc-200">{{ entry.item.coserName }}</span>
                  <span class="mx-1 text-zinc-600">·</span>
                  <span>{{ entry.item.albumTitle }}</span>
                </RouterLink>
              </div>
            </div>
          </div>

          <div
            v-else
            class="grid grid-cols-2 gap-3 sm:grid-cols-3 md:grid-cols-4 lg:grid-cols-6 sm:gap-4"
          >
            <div
              v-for="(item, idx) in aiResult.mediaItems"
              :key="item.id"
              class="group relative flex flex-col overflow-hidden rounded-2xl border border-canvas-border bg-canvas-card transition hover:-translate-y-0.5 hover:border-purple-500/50"
            >
              <div
                class="relative aspect-[3/4] w-full cursor-pointer overflow-hidden"
                :style="{ backgroundColor: item.dominantColor || '#18181d' }"
                @click="openAILightbox(idx)"
              >
                <img
                  :src="mediaThumbUrl(item.id)"
                  :alt="item.fileName"
                  loading="lazy"
                  decoding="async"
                  class="h-full w-full object-cover transition duration-500 group-hover:scale-105"
                />
                <span
                  class="pointer-events-none absolute left-2 top-2 rounded-lg bg-black/65 px-2 py-0.5 font-mono text-[10px] font-medium text-purple-300 backdrop-blur-sm"
                >
                  {{ formatScorePct(item.score) }}
                </span>
                <button
                  type="button"
                  class="absolute right-2 top-2 z-10 rounded-lg p-1.5 backdrop-blur-sm transition"
                  :class="
                    item.isFavorite
                      ? 'bg-rose-500 text-white'
                      : 'bg-black/55 text-zinc-200 opacity-75 hover:bg-rose-500 hover:text-white'
                  "
                  @click.stop="handleToggleAIMediaFav(item)"
                >
                  <Heart class="h-3.5 w-3.5" :class="{ 'fill-current': item.isFavorite }" />
                </button>
              </div>

              <RouterLink
                :to="`/albums/${item.albumId}`"
                class="truncate px-3 py-2 text-[11px] text-zinc-400 hover:text-accent"
              >
                <span class="font-medium text-zinc-200">{{ item.coserName }}</span>
                <span class="mx-1 text-zinc-600">·</span>
                <span>{{ item.albumTitle }}</span>
              </RouterLink>
            </div>
          </div>
        </section>

        <div
          v-if="aiResult.albums.length === 0 && aiResult.mediaItems.length === 0"
          class="rounded-2xl border border-canvas-border bg-canvas-card/50 py-14 text-center text-sm text-zinc-500"
        >
          {{
            aiResult.indexedMedia === 0
              ? '离线 AI 正在后台提取代表帧向量，稍候即可支持自然语言搜图'
              : '未找到高语义相似度的画面，请尝试更换描述词'
          }}
        </div>
      </div>

      <LightboxViewer
        v-if="aiLightboxOpen && aiResult"
        :items="aiResult.mediaItems"
        :start-index="aiLightboxIdx"
        :album-title="`AI 语义搜图：${aiResult.query}`"
        :allow-switch-webtoon="false"
        @close="aiLightboxOpen = false"
        @page-change="(idx) => (aiLightboxIdx = idx)"
      />
    </template>

    <!-- ==================== 视图 B：传统关键词与多维条件列表 ==================== -->
    <template v-else>
      <div
        v-if="albums.length === 0 && !loading"
        class="mt-10 rounded-2xl border border-canvas-border bg-canvas-card/50 py-16 text-center text-sm text-zinc-500"
      >
        未找到匹配该主题条件的作品
      </div>

      <div
        v-else
        class="mt-6 grid grid-cols-2 gap-3 sm:grid-cols-3 md:grid-cols-4 lg:grid-cols-5 xl:grid-cols-6 sm:gap-4"
      >
        <AlbumCard v-for="alb in albums" :key="alb.id" :album="alb" />
      </div>

      <div v-if="albums.length < total && sortBy !== 'random'" class="mt-8 text-center">
        <button
          type="button"
          :disabled="loading"
          class="rounded-xl border border-canvas-border bg-canvas-card px-6 py-2.5 text-xs font-medium text-zinc-200 transition hover:border-zinc-600 disabled:opacity-50"
          @click="loadList(false)"
        >
          {{ loading ? '正在加载...' : `加载更多 (${albums.length} / ${total})` }}
        </button>
      </div>
    </template>

    <MobileFloatingNav :show-back="false" :has-bottom-tab="true" :threshold="480" />
  </div>
</template>
