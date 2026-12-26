<script setup lang="ts">
import { computed, onActivated, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { Search, X, Film, Heart } from '@lucide/vue'
import { fetchAlbums, type Album, type ThemeChip } from '@/api/client'
import AlbumCard from '@/components/AlbumCard.vue'
import MobileFloatingNav from '@/components/MobileFloatingNav.vue'
import { useUiSyncStore } from '@/stores/uiSync'

defineOptions({
  name: 'AlbumsView',
})

const route = useRoute()
const router = useRouter()
const uiSyncStore = useUiSyncStore()

const query = ref(typeof route.query.q === 'string' ? route.query.q : '')
const videoFilter = ref<'all' | 'video' | 'image'>(
  route.query.hasVideo === 'true' ? 'video' : route.query.hasVideo === 'false' ? 'image' : 'all',
)
const readStatusFilter = ref<string>(
  typeof route.query.readStatus === 'string' ? route.query.readStatus : 'all',
)
const favoriteOnly = ref(route.query.favoriteOnly === 'true')
const sortBy = ref(typeof route.query.sort === 'string' ? route.query.sort : 'recent')

const albums = ref<Album[]>([])
const total = ref(0)
const loading = ref(false)
const PAGE_SIZE = 48

const hotThemeChips = computed<ThemeChip[]>(() => {
  const cache = uiSyncStore.themesCache
  if (!cache) return []
  return [...cache.customTags, ...cache.autoThemes].slice(0, 28)
})

function isChipSelected(name: string): boolean {
  return query.value.trim().toLowerCase() === name.trim().toLowerCase()
}

function toggleThemeChip(name: string) {
  if (isChipSelected(name)) {
    query.value = ''
  } else {
    query.value = name
  }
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

function syncUrlQuery() {
  const nextQuery: Record<string, string> = {}
  if (query.value.trim()) nextQuery.q = query.value.trim()
  if (videoFilter.value === 'video') nextQuery.hasVideo = 'true'
  if (videoFilter.value === 'image') nextQuery.hasVideo = 'false'
  if (readStatusFilter.value !== 'all') nextQuery.readStatus = readStatusFilter.value
  if (favoriteOnly.value) nextQuery.favoriteOnly = 'true'
  if (sortBy.value !== 'recent') nextQuery.sort = sortBy.value
  router.replace({ query: nextQuery })
}

watch([videoFilter, readStatusFilter, favoriteOnly, sortBy], () => {
  if (suppressFilterWatch) return
  syncUrlQuery()
  loadList(true)
})

watch(query, () => {
  if (suppressFilterWatch) return
  if (debounceTimer) clearTimeout(debounceTimer)
  debounceTimer = setTimeout(() => {
    syncUrlQuery()
    loadList(true)
  }, 220)
})

// 当从其他页面携带新的 URL query（如点击标签 #蕾姆 或首页「全部阅读中」）激活缓存的 AlbumsView 时自动同步过滤条件；
// 若是从套图详情页后退返回（query 未变化），则保持现有分页与滚动位置零重载！
function syncFromExternalRouteQueryIfChanged() {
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

  const hasDiff =
    nextQ !== query.value ||
    nextVideo !== videoFilter.value ||
    nextRead !== readStatusFilter.value ||
    nextFav !== favoriteOnly.value ||
    nextSort !== sortBy.value

  if (!hasDiff) return

  suppressFilterWatch = true
  query.value = nextQ
  videoFilter.value = nextVideo
  readStatusFilter.value = nextRead
  favoriteOnly.value = nextFav
  sortBy.value = nextSort
  suppressFilterWatch = false
  loadList(true)
}

onMounted(() => {
  loadList(true)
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
        <h1 class="text-2xl font-bold tracking-tight text-white sm:text-3xl">作品库 · 主题检索</h1>
        <p class="mt-1 text-xs text-zinc-400 sm:text-sm">
          共匹配到 <span class="font-semibold text-zinc-200">{{ total.toLocaleString() }}</span> 套作品
        </p>
      </div>

      <div class="flex flex-col gap-2.5 sm:flex-row sm:flex-wrap sm:items-center">
        <div class="relative w-full sm:w-72">
          <Search class="pointer-events-none absolute left-3 top-1/2 h-4 w-4 -translate-y-1/2 text-zinc-400" />
          <input
            v-model="query"
            type="search"
            placeholder="搜主题、角色名、标签或 Coser..."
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
      </div>
    </div>

    <!-- 热门标签与高频角色/穿搭主题快筛胶囊轨 -->
    <div
      v-if="hotThemeChips.length > 0"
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
              : 'border-canvas-border bg-canvas-card text-zinc-300 hover:border-zinc-600 hover:text-white'
        "
        @click="toggleThemeChip(chip.name)"
      >
        <span>{{ chip.kind === 'tag' ? `#${chip.name}` : chip.name }}</span>
        <span class="font-mono text-[10px] opacity-70">{{ chip.albumCount }}</span>
      </button>
    </div>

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

    <MobileFloatingNav :show-back="false" :has-bottom-tab="true" :threshold="480" />
  </div>
</template>
