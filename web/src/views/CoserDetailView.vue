<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ArrowLeft, Search, Archive, Film, Images, FolderKanban } from '@lucide/vue'
import {
  fetchAlbums,
  fetchArchives,
  fetchCoserDetail,
  type Album,
  type ArchivePackage,
  type CoserDetail,
} from '@/api/client'
import AlbumCard from '@/components/AlbumCard.vue'
import { formatBytes, mediaThumbUrl } from '@/utils/format'

const route = useRoute()
const router = useRouter()

const coserId = computed(() => Number(route.params.id))
const coser = ref<CoserDetail | null>(null)
const activeTab = ref<'albums' | 'archives'>('albums')

const selectedCollectionId = ref<number | null>(null)
const themeQuery = ref('')
const onlyVideo = ref(false)
const sortBy = ref('issue')

const albums = ref<Album[]>([])
const totalAlbums = ref(0)
const loadingAlbums = ref(false)
const PAGE_SIZE = 48

const archives = ref<ArchivePackage[]>([])
const loadingArchives = ref(false)

let debounceTimer: ReturnType<typeof setTimeout> | null = null

async function loadHeader() {
  if (!coserId.value) return
  coser.value = await fetchCoserDetail(coserId.value)
  if (coser.value.albumCount === 0 && coser.value.archiveCount > 0) {
    activeTab.value = 'archives'
  }
}

async function loadAlbums(reset = true) {
  if (!coserId.value) return
  loadingAlbums.value = true
  try {
    const offset = reset ? 0 : albums.value.length
    const res = await fetchAlbums({
      coserId: coserId.value,
      collectionId: selectedCollectionId.value ?? undefined,
      q: themeQuery.value.trim() || undefined,
      hasVideo: onlyVideo.value ? true : null,
      sort: sortBy.value,
      limit: PAGE_SIZE,
      offset,
    })
    albums.value = reset ? res.items : [...albums.value, ...res.items]
    totalAlbums.value = res.total
  } finally {
    loadingAlbums.value = false
  }
}

async function loadArchives() {
  if (!coserId.value) return
  loadingArchives.value = true
  try {
    const res = await fetchArchives(coserId.value)
    archives.value = res.items
  } finally {
    loadingArchives.value = false
  }
}

watch([selectedCollectionId, onlyVideo, sortBy], () => {
  loadAlbums(true)
})

watch(themeQuery, () => {
  if (debounceTimer) clearTimeout(debounceTimer)
  debounceTimer = setTimeout(() => {
    loadAlbums(true)
  }, 220)
})

watch(activeTab, (tab) => {
  if (tab === 'archives' && archives.value.length === 0) {
    loadArchives()
  }
})

watch(coserId, async () => {
  selectedCollectionId.value = null
  themeQuery.value = ''
  albums.value = []
  archives.value = []
  await loadHeader()
  await Promise.all([loadAlbums(true), loadArchives()])
})

onMounted(async () => {
  await loadHeader()
  await Promise.all([loadAlbums(true), loadArchives()])
})

onBeforeUnmount(() => {
  if (debounceTimer) clearTimeout(debounceTimer)
})
</script>

<template>
  <div class="mx-auto max-w-7xl px-4 py-6 sm:px-6 lg:px-8">
    <button
      type="button"
      class="inline-flex items-center gap-1.5 text-xs font-medium text-zinc-400 transition hover:text-white"
      @click="router.push('/cosers')"
    >
      <ArrowLeft class="h-4 w-4" />
      返回 Coser 馆
    </button>

    <!-- Coser 个人横幅卡片 -->
    <section
      v-if="coser"
      class="mt-4 flex flex-col gap-5 rounded-2xl border border-canvas-border bg-canvas-card p-5 sm:flex-row sm:items-center sm:p-6"
    >
      <div class="h-24 w-24 shrink-0 overflow-hidden rounded-2xl bg-zinc-800 sm:h-28 sm:w-28">
        <img
          v-if="coser.avatarMediaId"
          :src="mediaThumbUrl(coser.avatarMediaId)"
          :alt="coser.name"
          class="h-full w-full object-cover"
        />
        <div
          v-else
          class="flex h-full w-full items-center justify-center text-3xl font-bold text-zinc-500"
        >
          {{ coser.name.slice(0, 1) }}
        </div>
      </div>

      <div class="min-w-0 flex-1">
        <div class="flex flex-wrap items-center gap-2">
          <span
            v-if="coser.codePrefix"
            class="rounded-md bg-zinc-800 px-2 py-0.5 font-mono text-xs text-zinc-300"
          >
            #{{ coser.codePrefix }}
          </span>
          <h1 class="text-2xl font-bold text-white">{{ coser.name }}</h1>
          <span
            v-for="al in coser.aliases"
            :key="al"
            class="rounded-full border border-zinc-700 bg-zinc-800/70 px-2.5 py-0.5 text-xs text-zinc-300"
          >
            {{ al }}
          </span>
        </div>

        <p class="mt-1 truncate font-mono text-xs text-zinc-500">
          目录: {{ coser.dirName }}
        </p>

        <div class="mt-3 flex flex-wrap items-center gap-x-5 gap-y-2 text-xs text-zinc-300">
          <span>
            <strong class="text-sm text-white">{{ coser.albumCount }}</strong> 套已解压作品
          </span>
          <span>
            <strong class="text-sm text-white">{{ coser.imageCount.toLocaleString() }}</strong> 张图片
          </span>
          <span>
            <strong class="text-sm text-emerald-400">{{ coser.videoCount }}</strong> 个视频
          </span>
          <span v-if="coser.archiveCount > 0">
            <strong class="text-sm text-amber-400">{{ coser.archiveCount }}</strong> 个待解压归档
          </span>
          <span class="text-zinc-400">总大小 {{ formatBytes(coser.totalSizeBytes) }}</span>
        </div>
      </div>
    </section>

    <!-- 一级 Tab：已解压作品 vs 待解压归档 -->
    <div v-if="coser" class="mt-6 flex items-center gap-2 border-b border-canvas-border">
      <button
        type="button"
        class="inline-flex items-center gap-2 border-b-2 px-4 py-3 text-sm font-medium transition"
        :class="
          activeTab === 'albums'
            ? 'border-accent text-accent'
            : 'border-transparent text-zinc-400 hover:text-zinc-200'
        "
        @click="activeTab = 'albums'"
      >
        <Images class="h-4 w-4" />
        已解压作品 ({{ coser.albumCount }})
      </button>

      <button
        type="button"
        class="inline-flex items-center gap-2 border-b-2 px-4 py-3 text-sm font-medium transition"
        :class="
          activeTab === 'archives'
            ? 'border-amber-400 text-amber-400'
            : 'border-transparent text-zinc-400 hover:text-zinc-200'
        "
        @click="activeTab = 'archives'"
      >
        <Archive class="h-4 w-4" />
        待解压归档 ({{ coser.archiveCount }})
      </button>
    </div>

    <!-- Tab 1: 已解压作品区 -->
    <section v-if="activeTab === 'albums' && coser" class="mt-5">
      <!-- 二级分类胶囊栏（当有年份/子模特/合集包时自动显示） -->
      <div
        v-if="coser.collections.length > 0"
        class="mb-4 flex items-center gap-2 overflow-x-auto pb-1"
      >
        <span class="inline-flex shrink-0 items-center gap-1 text-xs text-zinc-500">
          <FolderKanban class="h-3.5 w-3.5" />
          分类:
        </span>
        <button
          type="button"
          class="shrink-0 rounded-full px-3 py-1 text-xs font-medium transition"
          :class="
            selectedCollectionId === null
              ? 'bg-accent text-white'
              : 'border border-canvas-border bg-canvas-card text-zinc-300 hover:border-zinc-600'
          "
          @click="selectedCollectionId = null"
        >
          全部
        </button>
        <button
          v-for="col in coser.collections"
          :key="col.id"
          type="button"
          class="shrink-0 rounded-full px-3 py-1 text-xs font-medium transition"
          :class="
            selectedCollectionId === col.id
              ? 'bg-accent text-white'
              : 'border border-canvas-border bg-canvas-card text-zinc-300 hover:border-zinc-600'
          "
          @click="selectedCollectionId = col.id"
        >
          {{ col.name }}
        </button>
      </div>

      <!-- 套图内部过滤栏 -->
      <div class="mb-5 flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
        <div class="relative w-full sm:w-72">
          <Search class="pointer-events-none absolute left-3 top-1/2 h-4 w-4 -translate-y-1/2 text-zinc-400" />
          <input
            v-model="themeQuery"
            type="search"
            placeholder="在该 Coser 下搜主题或期号..."
            class="w-full rounded-xl border border-canvas-border bg-canvas-card py-2 pl-9 pr-3 text-sm text-white placeholder-zinc-500 outline-none focus:border-accent"
          />
        </div>

        <div class="flex flex-wrap items-center gap-2">
          <button
            type="button"
            class="inline-flex items-center gap-1.5 rounded-xl border px-3 py-2 text-xs font-medium transition"
            :class="
              onlyVideo
                ? 'border-accent bg-accent/15 text-accent'
                : 'border-canvas-border bg-canvas-card text-zinc-300 hover:border-zinc-700'
            "
            @click="onlyVideo = !onlyVideo"
          >
            <Film class="h-3.5 w-3.5" />
            仅看含视频
          </button>

          <select
            v-model="sortBy"
            class="rounded-xl border border-canvas-border bg-canvas-card px-3 py-2 text-xs text-zinc-200 outline-none focus:border-accent"
          >
            <option value="issue">按期号正序</option>
            <option value="issue_desc">按期号倒序</option>
            <option value="images">按图片数</option>
            <option value="size">按文件体积</option>
            <option value="recent">按入库时间</option>
          </select>
        </div>
      </div>

      <div
        v-if="albums.length === 0 && !loadingAlbums"
        class="rounded-2xl border border-canvas-border bg-canvas-card/50 py-14 text-center text-sm text-zinc-500"
      >
        没有找到符合条件的作品套图
      </div>

      <div
        v-else
        class="grid grid-cols-2 gap-3 sm:grid-cols-3 md:grid-cols-4 lg:grid-cols-5 xl:grid-cols-6 sm:gap-4"
      >
        <AlbumCard v-for="alb in albums" :key="alb.id" :album="alb" :show-coser="false" />
      </div>

      <div v-if="albums.length < totalAlbums" class="mt-8 text-center">
        <button
          type="button"
          :disabled="loadingAlbums"
          class="rounded-xl border border-canvas-border bg-canvas-card px-6 py-2.5 text-xs font-medium text-zinc-200 transition hover:border-zinc-600 disabled:opacity-50"
          @click="loadAlbums(false)"
        >
          {{ loadingAlbums ? '加载中...' : `加载更多 (${albums.length} / ${totalAlbums})` }}
        </button>
      </div>
    </section>

    <!-- Tab 2: 待解压归档清单 -->
    <section v-if="activeTab === 'archives'" class="mt-5">
      <div
        v-if="archives.length === 0 && !loadingArchives"
        class="rounded-2xl border border-canvas-border bg-canvas-card/50 py-14 text-center text-sm text-zinc-500"
      >
        该 Coser 目录下没有未解压归档包
      </div>

      <div v-else class="overflow-hidden rounded-2xl border border-canvas-border bg-canvas-card">
        <div class="overflow-x-auto">
          <table class="min-w-full divide-y divide-canvas-border text-left text-xs">
            <thead class="bg-canvas-elevated text-zinc-400">
              <tr>
                <th class="px-4 py-3 font-medium">批次 / 子目录</th>
                <th class="px-4 py-3 font-medium">归档文件名</th>
                <th class="px-4 py-3 font-medium">魔数识别格式</th>
                <th class="px-4 py-3 font-medium">分卷数</th>
                <th class="px-4 py-3 font-medium">总大小</th>
                <th class="px-4 py-3 font-medium">状态</th>
              </tr>
            </thead>
            <tbody class="divide-y divide-canvas-border/70 text-zinc-200">
              <tr v-for="arch in archives" :key="arch.id" class="hover:bg-white/[0.02]">
                <td class="px-4 py-3 text-zinc-400">{{ arch.batchLabel || '-' }}</td>
                <td class="px-4 py-3 font-mono font-medium text-white">{{ arch.fileName }}</td>
                <td class="px-4 py-3">
                  <span
                    class="rounded bg-amber-500/15 px-2 py-0.5 font-mono text-[11px] font-semibold uppercase text-amber-300"
                  >
                    {{ arch.detectedFormat }}
                  </span>
                </td>
                <td class="px-4 py-3 text-zinc-400">{{ arch.volumePaths.length }}</td>
                <td class="px-4 py-3 font-mono text-zinc-300">
                  {{ formatBytes(arch.totalSizeBytes) }}
                </td>
                <td class="px-4 py-3">
                  <span class="rounded-full bg-zinc-800 px-2.5 py-0.5 text-[11px] text-zinc-400">
                    待解压
                  </span>
                </td>
              </tr>
            </tbody>
          </table>
        </div>
      </div>
    </section>
  </div>
</template>
