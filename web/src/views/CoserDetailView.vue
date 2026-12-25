<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import {
  ArrowLeft,
  Search,
  Archive,
  Film,
  Images,
  FolderKanban,
  Heart,
  Pencil,
  X,
  Play,
  RefreshCw,
  KeyRound,
} from '@lucide/vue'
import {
  enqueueArchiveExtraction,
  fetchAlbums,
  fetchArchiveExtractJobs,
  fetchArchives,
  fetchCoserDetail,
  patchCoser,
  toggleCoserFavorite,
  type ActiveArchiveJob,
  type Album,
  type ArchivePackage,
  type ArchiveQueueStatus,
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
const archiveQueue = ref<ArchiveQueueStatus | null>(null)
const extractingCoserArchives = ref(false)
const deleteSourceOnCoserExtract = ref(true)
const coserExtractError = ref('')
const showPwdModal = ref(false)
const pwdTargetArchive = ref<ArchivePackage | null>(null)
const pwdInput = ref('')

// 编辑资料弹窗状态
const showEditModal = ref(false)
const editName = ref('')
const editAliasesText = ref('')
const editDesc = ref('')
const savingEdit = ref(false)

let debounceTimer: ReturnType<typeof setTimeout> | null = null
let queuePollTimer: ReturnType<typeof setInterval> | null = null

async function loadHeader() {
  if (!coserId.value) return
  coser.value = await fetchCoserDetail(coserId.value)
  if (coser.value.albumCount === 0 && coser.value.archiveCount > 0) {
    activeTab.value = 'archives'
  }
}

async function handleToggleFav() {
  if (!coser.value) return
  const res = await toggleCoserFavorite(coser.value.id)
  coser.value.isFavorite = res.isFavorite
}

function openEditModal() {
  if (!coser.value) return
  editName.value = coser.value.name
  editAliasesText.value = coser.value.aliases.join(', ')
  editDesc.value = coser.value.description || ''
  showEditModal.value = true
}

async function submitEdit() {
  if (!coser.value || !editName.value.trim()) return
  savingEdit.value = true
  try {
    const aliases = editAliasesText.value
      .split(/[,，/、]+/)
      .map((s) => s.trim())
      .filter(Boolean)
    coser.value = await patchCoser(coser.value.id, {
      name: editName.value.trim(),
      aliases,
      description: editDesc.value.trim(),
    })
    showEditModal.value = false
  } finally {
    savingEdit.value = false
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
    const [archRes, jobRes] = await Promise.all([
      fetchArchives(coserId.value),
      fetchArchiveExtractJobs(10),
    ])
    archives.value = archRes.items
    archiveQueue.value = jobRes.queue
  } finally {
    loadingArchives.value = false
  }
}

function getPkgActiveJob(id: number): ActiveArchiveJob | undefined {
  return archiveQueue.value?.activeJobs?.find((j) => j.archiveId === id)
}

function isPkgActive(id: number): boolean {
  return Boolean(getPkgActiveJob(id)) || archiveQueue.value?.currentJob?.archiveId === id
}

function isPkgQueued(id: number): boolean {
  return Boolean(archiveQueue.value?.queuedArchiveIds?.includes(id))
}

async function handleExtractPkg(arch: ArchivePackage) {
  if (arch.status === 'NEED_PASSWORD') {
    pwdTargetArchive.value = arch
    pwdInput.value = ''
    showPwdModal.value = true
    return
  }
  coserExtractError.value = ''
  extractingCoserArchives.value = true
  try {
    const res = await enqueueArchiveExtraction({
      ids: [arch.id],
      deleteSource: deleteSourceOnCoserExtract.value,
    })
    archiveQueue.value = res.queue
    await loadArchives()
  } catch (err) {
    coserExtractError.value = err instanceof Error ? err.message : '入队解压失败'
    await loadArchives()
  } finally {
    extractingCoserArchives.value = false
  }
}

async function handleExtractAllCoserArchives() {
  if (!coserId.value || archives.value.length === 0) return
  coserExtractError.value = ''
  extractingCoserArchives.value = true
  try {
    const res = await enqueueArchiveExtraction({
      coserId: coserId.value,
      deleteSource: deleteSourceOnCoserExtract.value,
    })
    archiveQueue.value = res.queue
    await loadArchives()
  } catch (err) {
    coserExtractError.value = err instanceof Error ? err.message : '批量入队解压失败'
    await loadArchives()
  } finally {
    extractingCoserArchives.value = false
  }
}

async function submitPwdRetry() {
  if (!pwdTargetArchive.value || !pwdInput.value.trim()) return
  extractingCoserArchives.value = true
  try {
    const res = await enqueueArchiveExtraction({
      ids: [pwdTargetArchive.value.id],
      password: pwdInput.value.trim(),
      savePassword: true,
      deleteSource: deleteSourceOnCoserExtract.value,
    })
    archiveQueue.value = res.queue
    showPwdModal.value = false
    await loadArchives()
  } finally {
    extractingCoserArchives.value = false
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
  queuePollTimer = setInterval(async () => {
    if (!archiveQueue.value?.running) return
    const prevDone = archiveQueue.value.completedCount
    const jobRes = await fetchArchiveExtractJobs(10)
    archiveQueue.value = jobRes.queue
    if (jobRes.queue.completedCount > prevDone || !jobRes.queue.running) {
      await Promise.all([loadHeader(), loadArchives(), loadAlbums(true)])
    }
  }, 1500)
})

onBeforeUnmount(() => {
  if (debounceTimer) clearTimeout(debounceTimer)
  if (queuePollTimer) clearInterval(queuePollTimer)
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
        <div class="flex flex-wrap items-center justify-between gap-3">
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

          <div class="flex items-center gap-2">
            <button
              type="button"
              class="inline-flex items-center gap-1.5 rounded-xl border px-3 py-1.5 text-xs font-medium transition"
              :class="
                coser.isFavorite
                  ? 'border-rose-500/50 bg-rose-500/15 text-rose-400'
                  : 'border-canvas-border bg-canvas-elevated text-zinc-300 hover:border-zinc-600'
              "
              @click="handleToggleFav"
            >
              <Heart class="h-3.5 w-3.5" :class="{ 'fill-current': coser.isFavorite }" />
              {{ coser.isFavorite ? '已收藏' : '收藏 Coser' }}
            </button>

            <button
              type="button"
              class="inline-flex items-center gap-1.5 rounded-xl border border-canvas-border bg-canvas-elevated px-3 py-1.5 text-xs font-medium text-zinc-300 transition hover:border-zinc-600 hover:text-white"
              @click="openEditModal"
            >
              <Pencil class="h-3.5 w-3.5" />
              编辑资料
            </button>
          </div>
        </div>

        <p v-if="coser.description" class="mt-2 text-xs leading-relaxed text-zinc-300">
          {{ coser.description }}
        </p>

        <p class="mt-1 truncate font-mono text-xs text-zinc-500">
          目录: {{ coser.dirName }}
          <span v-if="coser.isManualOverride" class="ml-2 text-amber-400/90">· 已开启重扫保护</span>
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
      <div
        v-if="coser.collections.length > 0"
        class="smooth-x-scroll mb-4 flex items-center gap-2 overflow-x-auto pb-1"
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
            <option value="last_read">最近阅读优先</option>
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
        v-if="(archiveQueue?.stoppedByLowDisk && archiveQueue.stopReason) || coserExtractError"
        class="mb-4 rounded-xl border border-rose-500/40 bg-rose-500/15 px-4 py-2.5 text-xs text-rose-200"
      >
        {{ coserExtractError || archiveQueue?.stopReason }}
      </div>

      <div
        v-if="archives.length > 0"
        class="mb-4 flex flex-wrap items-center justify-between gap-3"
      >
        <div class="text-xs text-zinc-400">
          <span v-if="archiveQueue?.running" class="inline-flex items-center gap-1.5 text-amber-300">
            <RefreshCw class="h-3.5 w-3.5 animate-spin" />
            后台 {{ archiveQueue.activeCount ?? 1 }}/{{ archiveQueue.maxConcurrency ?? 3 }} 路并行解压中（队列剩余 {{ archiveQueue.queuedCount }}，NAS 剩余空间 {{ (archiveQueue.diskFreePercent ?? 0).toFixed(1) }}%）
          </span>
          <span v-else>
            共 <strong class="text-white">{{ archives.length }}</strong> 个待解压归档包（最大 3 路并行解压，空间低于 10% 自动收尾停止）
          </span>
        </div>

        <div class="flex flex-wrap items-center gap-3">
          <label class="inline-flex cursor-pointer items-center gap-1.5 text-xs text-zinc-300">
            <input
              v-model="deleteSourceOnCoserExtract"
              type="checkbox"
              class="rounded border-zinc-600 bg-zinc-800 text-accent focus:ring-0"
            />
            解压后删两层源包 & 除广告
          </label>

          <button
            type="button"
            :disabled="extractingCoserArchives"
            class="inline-flex items-center gap-1.5 rounded-xl bg-accent px-3.5 py-2 text-xs font-semibold text-white shadow-lg shadow-accent/20 transition hover:bg-accent-hover disabled:opacity-50"
            @click="handleExtractAllCoserArchives"
          >
            <Play class="h-3.5 w-3.5" />
            一键解压该 Coser 全部 ({{ archives.length }})
          </button>
        </div>
      </div>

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
                <th class="px-4 py-3 text-right font-medium">操作</th>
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
                  <span
                    v-if="isPkgActive(arch.id)"
                    class="inline-flex items-center gap-1 rounded-full bg-amber-500/20 px-2.5 py-0.5 text-[11px] font-medium text-amber-300"
                  >
                    <RefreshCw class="h-3 w-3 animate-spin" />
                    第 {{ getPkgActiveJob(arch.id)?.currentLayer ?? 1 }} 层解压中
                  </span>
                  <span
                    v-else-if="isPkgQueued(arch.id) || arch.status === 'QUEUED'"
                    class="rounded-full bg-sky-500/15 px-2.5 py-0.5 text-[11px] text-sky-300"
                  >
                    排队中
                  </span>
                  <span
                    v-else-if="arch.status === 'NEED_PASSWORD'"
                    class="rounded-full bg-rose-500/20 px-2.5 py-0.5 text-[11px] font-medium text-rose-300"
                    :title="arch.errorMessage"
                  >
                    密码未命中
                  </span>
                  <span
                    v-else-if="arch.status === 'FAILED'"
                    class="rounded-full bg-rose-500/20 px-2.5 py-0.5 text-[11px] text-rose-300"
                    :title="arch.errorMessage"
                  >
                    解压异常
                  </span>
                  <span v-else class="rounded-full bg-zinc-800 px-2.5 py-0.5 text-[11px] text-zinc-400">
                    待解压
                  </span>
                </td>
                <td class="px-4 py-3 text-right">
                  <button
                    v-if="arch.status === 'NEED_PASSWORD'"
                    type="button"
                    class="inline-flex items-center gap-1 rounded-lg bg-amber-500/20 px-2.5 py-1 text-[11px] font-semibold text-amber-300 hover:bg-amber-500 hover:text-zinc-950"
                    @click="handleExtractPkg(arch)"
                  >
                    <KeyRound class="h-3 w-3" />
                    输密重试
                  </button>
                  <button
                    v-else
                    type="button"
                    :disabled="isPkgActive(arch.id) || isPkgQueued(arch.id) || extractingCoserArchives"
                    class="inline-flex items-center gap-1 rounded-lg border border-canvas-border bg-canvas-elevated px-2.5 py-1 text-[11px] font-medium text-zinc-200 transition hover:border-accent hover:bg-accent hover:text-white disabled:opacity-40"
                    @click="handleExtractPkg(arch)"
                  >
                    <Play class="h-3 w-3" />
                    解压
                  </button>
                </td>
              </tr>
            </tbody>
          </table>
        </div>
      </div>
    </section>

    <!-- 补充解压密码模态框 -->
    <div
      v-if="showPwdModal && pwdTargetArchive"
      class="fixed inset-0 z-50 flex items-center justify-center bg-black/75 p-4 backdrop-blur-sm"
      @click.self="showPwdModal = false"
    >
      <div class="w-full max-w-md rounded-2xl border border-canvas-border bg-canvas-card p-6 shadow-2xl">
        <h3 class="text-base font-semibold text-white">输入解压密码（自动存入密码本）</h3>
        <p class="mt-1.5 truncate font-mono text-xs text-zinc-400">
          {{ pwdTargetArchive.relPath }}
        </p>
        <input
          v-model="pwdInput"
          type="text"
          placeholder="输入压缩包密码..."
          class="mt-4 w-full rounded-xl border border-canvas-border bg-canvas-elevated px-3.5 py-2 text-sm text-white outline-none focus:border-accent"
          @keydown.enter="submitPwdRetry"
        />
        <div class="mt-5 flex justify-end gap-2.5">
          <button
            type="button"
            class="rounded-xl border border-canvas-border px-4 py-2 text-xs text-zinc-300"
            @click="showPwdModal = false"
          >
            取消
          </button>
          <button
            type="button"
            :disabled="!pwdInput.trim() || extractingCoserArchives"
            class="rounded-xl bg-accent px-4 py-2 text-xs font-semibold text-white disabled:opacity-50"
            @click="submitPwdRetry"
          >
            保存并解压
          </button>
        </div>
      </div>
    </div>

    <!-- 编辑 Coser 资料模态框 -->
    <div
      v-if="showEditModal"
      class="fixed inset-0 z-50 flex items-center justify-center bg-black/75 p-4 backdrop-blur-sm"
      @click.self="showEditModal = false"
    >
      <div class="w-full max-w-md rounded-2xl border border-canvas-border bg-canvas-card p-6 shadow-2xl">
        <div class="flex items-center justify-between">
          <h3 class="text-base font-semibold text-white">编辑 Coser 资料</h3>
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
            <label class="mb-1.5 block font-medium text-zinc-300">主显示名称</label>
            <input
              v-model="editName"
              type="text"
              class="w-full rounded-xl border border-canvas-border bg-canvas-elevated px-3 py-2 text-sm text-white outline-none focus:border-accent"
            />
          </div>

          <div>
            <label class="mb-1.5 block font-medium text-zinc-300">别名列表（多个用逗号分隔）</label>
            <input
              v-model="editAliasesText"
              type="text"
              placeholder="如：Yiko湿润兔, 兔娘"
              class="w-full rounded-xl border border-canvas-border bg-canvas-elevated px-3 py-2 text-sm text-white outline-none focus:border-accent"
            />
          </div>

          <div>
            <label class="mb-1.5 block font-medium text-zinc-300">备注说明</label>
            <textarea
              v-model="editDesc"
              rows="3"
              placeholder="可选填写风格备注或社媒信息..."
              class="w-full rounded-xl border border-canvas-border bg-canvas-elevated px-3 py-2 text-sm text-white outline-none focus:border-accent"
            />
          </div>

          <p class="text-[11px] text-zinc-500">
            保存后不会修改物理磁盘文件夹名，且后续重扫媒体库不会覆盖手工编辑内容（可在看图灯箱中一键更换头像）。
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
            :disabled="savingEdit || !editName.trim()"
            class="rounded-xl bg-accent px-4 py-2 text-xs font-semibold text-white hover:bg-accent-hover disabled:opacity-50"
            @click="submitEdit"
          >
            {{ savingEdit ? '保存中...' : '保存修改' }}
          </button>
        </div>
      </div>
    </div>
  </div>
</template>
