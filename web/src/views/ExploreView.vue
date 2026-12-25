<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { RouterLink, useRouter } from 'vue-router'
import {
  Search,
  X,
  Users,
  Images,
  Film,
  Archive,
  RefreshCw,
  ArrowRight,
  Sparkles,
} from '@lucide/vue'
import {
  fetchExploreOverview,
  fetchGlobalSearch,
  triggerLibraryScan,
  type GlobalSearchResponse,
  type LibraryOverview,
} from '@/api/client'
import AlbumCard from '@/components/AlbumCard.vue'
import { formatBytes, mediaThumbUrl } from '@/utils/format'

const router = useRouter()
const overview = ref<LibraryOverview | null>(null)
const loading = ref(true)
const scanStarting = ref(false)

const searchQuery = ref('')
const searching = ref(false)
const searchResult = ref<GlobalSearchResponse | null>(null)
let debounceTimer: ReturnType<typeof setTimeout> | null = null

async function loadOverview() {
  loading.value = true
  try {
    overview.value = await fetchExploreOverview()
  } finally {
    loading.value = false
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

onMounted(() => {
  loadOverview()
})

onBeforeUnmount(() => {
  if (debounceTimer) clearTimeout(debounceTimer)
})
</script>

<template>
  <div class="mx-auto max-w-7xl px-4 py-6 sm:px-6 lg:px-8">
    <!-- 顶部标题与全局主题/Coser 搜索框 -->
    <div class="flex flex-col gap-4 md:flex-row md:items-center md:justify-between">
      <div>
        <h1 class="text-2xl font-bold tracking-tight text-white sm:text-3xl">探索馆藏</h1>
        <p class="mt-1 text-xs text-zinc-400 sm:text-sm">
          按主题、角色名、期号或 Coser 别名即时检索私有写真与视频
        </p>
      </div>

      <div class="relative w-full md:max-w-md">
        <Search class="pointer-events-none absolute left-3.5 top-1/2 h-4 w-4 -translate-y-1/2 text-zinc-400" />
        <input
          v-model="searchQuery"
          type="search"
          placeholder="搜主题 / 角色 / Coser / 期号（如：蕾姆、修女、NO.001）"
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
        <!-- 匹配的 Coser 芯片条 -->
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

        <!-- 匹配的作品套图 -->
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
        <div class="mt-1 text-[11px] text-zinc-500">自动识别编号与括号别名</div>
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
        :to="{ path: '/albums', query: { hasVideo: 'true' } }"
        class="rounded-2xl border border-canvas-border bg-canvas-card p-4 transition hover:border-zinc-700"
      >
        <div class="flex items-center justify-between text-xs text-zinc-400">
          <span>收录视频</span>
          <Film class="h-4 w-4 text-emerald-400" />
        </div>
        <div class="mt-2 text-2xl font-bold text-white">
          {{ overview.videoCount.toLocaleString() }}
        </div>
        <div class="mt-1 text-[11px] text-zinc-500">支持 HTTP Range 秒播与转码</div>
      </RouterLink>

      <RouterLink
        to="/library"
        class="rounded-2xl border border-canvas-border bg-canvas-card p-4 transition hover:border-zinc-700"
      >
        <div class="flex items-center justify-between text-xs text-zinc-400">
          <span>总容量 & 待解压</span>
          <Archive class="h-4 w-4 text-amber-400" />
        </div>
        <div class="mt-2 text-2xl font-bold text-white">
          {{ formatBytes(overview.totalSizeBytes) }}
        </div>
        <div class="mt-1 text-[11px] text-zinc-500">
          {{ overview.archiveCount }} 个未解压归档包
        </div>
      </RouterLink>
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

    <!-- 最近新增入库作品 -->
    <section v-if="overview && overview.recentAlbums.length > 0" class="mt-8">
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
  </div>
</template>
