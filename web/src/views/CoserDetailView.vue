<script setup lang="ts">
import {
  computed,
  onActivated,
  onBeforeUnmount,
  onDeactivated,
  onMounted,
  ref,
  watch,
} from 'vue'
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
  Users,
  X,
  RefreshCw,
} from '@lucide/vue'
import {
  enqueueArchiveExtraction,
  fetchAlbums,
  fetchArchiveExtractJobs,
  fetchArchives,
  fetchCoserDetail,
  fetchCosers,
  patchCoser,
  promoteCollection,
  toggleCoserFavorite,
  type Album,
  type ArchivePackage,
  type ArchiveQueueStatus,
  type Collection,
  type Coser,
  type CoserDetail,
} from '@/api/client'
import AlbumCard from '@/components/AlbumCard.vue'
import ArchiveTreeExplorer from '@/components/ArchiveTreeExplorer.vue'
import MobileFloatingNav from '@/components/MobileFloatingNav.vue'
import { formatBytes, mediaThumbUrl } from '@/utils/format'
import { smartBack, useUiSyncStore } from '@/stores/uiSync'

defineOptions({
  name: 'CoserDetailView',
})

const route = useRoute()
const router = useRouter()
const uiSyncStore = useUiSyncStore()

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
const coserExtractBanner = ref('')
const coserExtractError = ref('')
const showPwdModal = ref(false)
const showConfirmAllCoserModal = ref(false)
const pwdTargetArchive = ref<ArchivePackage | null>(null)
const pwdInput = ref('')

// 编辑资料弹窗状态
const showEditModal = ref(false)
const editName = ref('')
const editAliasesText = ref('')
const editDesc = ref('')
const savingEdit = ref(false)

// 二级合集（子模特）一键独立拆分 / 划转合并状态
const showPromoteModal = ref(false)
const promoteMode = ref<'new' | 'merge'>('new')
const promoteNewName = ref('')
const promoteTargetCoserId = ref<number>(0)
const allOtherCosers = ref<Coser[]>([])
const promoting = ref(false)
const promoteError = ref('')

const activeSelectedCollection = computed<Collection | null>(() => {
  if (!coser.value || selectedCollectionId.value === null) return null
  return coser.value.collections.find((c) => c.id === selectedCollectionId.value) ?? null
})

async function openPromoteCollectionModal() {
  const col = activeSelectedCollection.value
  if (!col || !coser.value) return
  promoteMode.value = 'new'
  promoteNewName.value = col.name
  promoteTargetCoserId.value = 0
  promoteError.value = ''
  showPromoteModal.value = true

  try {
    const res = await fetchCosers({ sort: 'name' })
    allOtherCosers.value = res.items.filter((x) => x.id !== coser.value?.id)
    if (allOtherCosers.value.length > 0) {
      promoteTargetCoserId.value = allOtherCosers.value[0].id
    }
  } catch {
    // ignore load failure
  }
}

async function submitPromoteCollection() {
  const col = activeSelectedCollection.value
  if (!col || promoting.value) return
  promoting.value = true
  promoteError.value = ''
  try {
    const res = await promoteCollection(
      col.id,
      promoteMode.value === 'merge'
        ? { targetCoserId: promoteTargetCoserId.value }
        : { newCoserName: promoteNewName.value.trim() || col.name },
    )
    showPromoteModal.value = false
    selectedCollectionId.value = null
    router.push(`/cosers/${res.targetCoser.id}`)
  } catch (err) {
    promoteError.value = err instanceof Error ? err.message : '拆分合集失败'
  } finally {
    promoting.value = false
  }
}

let debounceTimer: ReturnType<typeof setTimeout> | null = null
let queuePollTimer: ReturnType<typeof setInterval> | null = null

function syncMobileHeader() {
  if (!coser.value) {
    uiSyncStore.setDetailHeader({
      title: 'Coser 主页',
      subtitle: '',
      fallbackPath: '/cosers',
    })
    return
  }
  uiSyncStore.setDetailHeader({
    title: coser.value.name,
    subtitle: `${coser.value.albumCount} 套作品 · ${coser.value.imageCount.toLocaleString()}P`,
    fallbackPath: '/cosers',
  })
}

async function loadHeader() {
  if (!coserId.value) return
  coser.value = await fetchCoserDetail(coserId.value)
  uiSyncStore.clearFreshCoserPatches([coser.value])
  if (coser.value.albumCount === 0 && coser.value.archiveCount > 0) {
    activeTab.value = 'archives'
  }
  syncMobileHeader()
}

async function handleToggleFav() {
  if (!coser.value) return
  const res = await toggleCoserFavorite(coser.value.id)
  coser.value.isFavorite = res.isFavorite
  uiSyncStore.patchCoserCache(coser.value.id, { isFavorite: res.isFavorite })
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
    uiSyncStore.patchCoserCache(coser.value.id, {
      name: coser.value.name,
      aliases: coser.value.aliases,
      description: coser.value.description,
      isManualOverride: coser.value.isManualOverride,
    })
    syncMobileHeader()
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
    uiSyncStore.clearFreshAlbumPatches(res.items)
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

async function handleExtractCoserIds(ids: number[], label: string) {
  if (ids.length === 0) return
  coserExtractError.value = ''
  coserExtractBanner.value = ''
  extractingCoserArchives.value = true
  try {
    const res = await enqueueArchiveExtraction({
      ids,
      deleteSource: deleteSourceOnCoserExtract.value,
    })
    archiveQueue.value = res.queue
    if (ids.length > 1) {
      coserExtractBanner.value = `已将${label}共 ${res.enqueuedCount || ids.length} 个归档包推入后台队列（最大 3 路并行）`
    }
    await loadArchives()
  } catch (err) {
    coserExtractError.value = err instanceof Error ? err.message : '入队解压失败'
    await loadArchives()
  } finally {
    extractingCoserArchives.value = false
  }
}

function openCoserPwdModal(arch: ArchivePackage) {
  pwdTargetArchive.value = arch
  pwdInput.value = ''
  showPwdModal.value = true
}

async function handleExtractAllCoserArchives() {
  if (!coserId.value || archives.value.length === 0) return
  coserExtractError.value = ''
  coserExtractBanner.value = ''
  extractingCoserArchives.value = true
  try {
    const res = await enqueueArchiveExtraction({
      coserId: coserId.value,
      deleteSource: deleteSourceOnCoserExtract.value,
    })
    archiveQueue.value = res.queue
    showConfirmAllCoserModal.value = false
    coserExtractBanner.value = `已将该 Coser 下 ${res.enqueuedCount} 个归档包推入后台队列`
    await loadArchives()
  } catch (err) {
    showConfirmAllCoserModal.value = false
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

function startQueuePolling() {
  stopQueuePolling()
  queuePollTimer = setInterval(async () => {
    if (!archiveQueue.value?.running) return
    const prevDone = archiveQueue.value.completedCount
    const jobRes = await fetchArchiveExtractJobs(10)
    archiveQueue.value = jobRes.queue
    if (jobRes.queue.completedCount > prevDone || !jobRes.queue.running) {
      await Promise.all([loadHeader(), loadArchives(), loadAlbums(true)])
    }
  }, 1500)
}

function stopQueuePolling() {
  if (queuePollTimer) {
    clearInterval(queuePollTimer)
    queuePollTimer = null
  }
}

onMounted(async () => {
  syncMobileHeader()
  await loadHeader()
  await Promise.all([loadAlbums(true), loadArchives()])
  startQueuePolling()
})

onActivated(() => {
  if (coser.value && uiSyncStore.coserPatches[coser.value.id]) {
    Object.assign(coser.value, uiSyncStore.coserPatches[coser.value.id])
  }
  syncMobileHeader()
  startQueuePolling()
})

onDeactivated(() => {
  stopQueuePolling()
})

onBeforeUnmount(() => {
  if (debounceTimer) clearTimeout(debounceTimer)
  stopQueuePolling()
})
</script>

<template>
  <div class="mx-auto max-w-7xl px-4 py-4 sm:px-6 sm:py-6 lg:px-8">
    <button
      type="button"
      class="hidden items-center gap-1.5 text-xs font-medium text-zinc-400 transition hover:text-white md:inline-flex"
      @click="smartBack(router, '/cosers')"
    >
      <ArrowLeft class="h-4 w-4" />
      返回上一页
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
        class="mb-4 flex flex-wrap items-center justify-between gap-2"
      >
        <div class="smooth-x-scroll flex items-center gap-2 overflow-x-auto pb-1">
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

        <button
          v-if="activeSelectedCollection"
          type="button"
          class="inline-flex shrink-0 items-center gap-1.5 rounded-xl border border-amber-400/40 bg-amber-400/10 px-3 py-1.5 text-xs font-medium text-amber-300 transition hover:bg-amber-400/20"
          title="将该二级合集（子模特）一键提拔拆分为独立 Coser 或划转合并至其他 Coser"
          @click="openPromoteCollectionModal"
        >
          <Users class="h-3.5 w-3.5" />
          <span>独立 / 划转「{{ activeSelectedCollection.name }}」</span>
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

    <!-- Tab 2: 待解压归档树形目录预览与节点批量解压 -->
    <section v-if="activeTab === 'archives'" class="mt-5">
      <div
        v-if="(archiveQueue?.stoppedByLowDisk && archiveQueue.stopReason) || coserExtractError"
        class="mb-4 rounded-xl border border-rose-500/40 bg-rose-500/15 px-4 py-2.5 text-xs text-rose-200"
      >
        {{ coserExtractError || archiveQueue?.stopReason }}
      </div>

      <div
        v-if="coserExtractBanner"
        class="mb-4 flex items-center justify-between rounded-xl border border-emerald-500/30 bg-emerald-500/10 px-4 py-2.5 text-xs text-emerald-300"
      >
        <span>{{ coserExtractBanner }}</span>
        <button type="button" class="text-emerald-400 hover:underline" @click="coserExtractBanner = ''">
          关闭
        </button>
      </div>

      <div
        v-if="archiveQueue?.running"
        class="mb-4 flex flex-wrap items-center justify-between gap-2 rounded-xl border border-amber-500/30 bg-amber-500/10 px-4 py-2.5 text-xs text-amber-200"
      >
        <span class="inline-flex items-center gap-2 font-medium">
          <RefreshCw class="h-3.5 w-3.5 animate-spin text-amber-300" />
          后台 {{ archiveQueue.activeCount ?? 1 }}/{{ archiveQueue.maxConcurrency ?? 3 }} 路并行剥壳中（队列等待 {{ archiveQueue.queuedCount }}）
        </span>
        <span class="font-mono text-[11px] text-amber-300/90">
          NAS 剩余空间 {{ (archiveQueue.diskFreePercent ?? 0).toFixed(1) }}%（低于 {{ archiveQueue.minFreePercent ?? 10 }}% 收尾即停）
        </span>
      </div>

      <ArchiveTreeExplorer
        v-model:delete-source="deleteSourceOnCoserExtract"
        :archives="archives"
        :queue-status="archiveQueue"
        :submitting="extractingCoserArchives"
        :strip-top-coser-segment="true"
        :show-coser-link="false"
        empty-text="该 Coser 目录下没有未解压归档包"
        @extract-ids="handleExtractCoserIds"
        @extract-all="
          archives.length > 12 ? (showConfirmAllCoserModal = true) : handleExtractAllCoserArchives()
        "
        @prompt-password="openCoserPwdModal"
      />
    </section>

    <!-- 一键解压该 Coser 全部归档确认弹窗 -->
    <div
      v-if="showConfirmAllCoserModal && coser"
      class="fixed inset-0 z-50 flex items-center justify-center bg-black/75 p-4 backdrop-blur-sm"
      @click.self="showConfirmAllCoserModal = false"
    >
      <div class="w-full max-w-md rounded-2xl border border-canvas-border bg-canvas-card p-6 shadow-2xl">
        <h3 class="text-base font-semibold text-white">
          解压「{{ coser.name }}」下的全部归档包？
        </h3>
        <p class="mt-2.5 text-xs leading-relaxed text-zinc-400">
          即将把该 Coser 下的全部
          <strong class="text-white">{{ archives.length }}</strong>
          个归档包推入后台队列（最大 3 路并行解压，NAS 剩余空间低于 10% 时自动收尾停机）。
        </p>
        <div class="mt-6 flex justify-end gap-2.5">
          <button
            type="button"
            class="rounded-xl border border-canvas-border px-4 py-2 text-xs text-zinc-300"
            @click="showConfirmAllCoserModal = false"
          >
            取消
          </button>
          <button
            type="button"
            :disabled="extractingCoserArchives"
            class="rounded-xl bg-accent px-4 py-2 text-xs font-semibold text-white disabled:opacity-50"
            @click="handleExtractAllCoserArchives"
          >
            确认全部入队
          </button>
        </div>
      </div>
    </div>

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

    <!-- 二级子模特合集一键独立拆分 / 划转合并模态框 -->
    <div
      v-if="showPromoteModal && activeSelectedCollection"
      class="fixed inset-0 z-50 flex items-center justify-center bg-black/75 p-4 backdrop-blur-sm"
      @click.self="showPromoteModal = false"
    >
      <div class="w-full max-w-md rounded-2xl border border-canvas-border bg-canvas-card p-6 shadow-2xl">
        <div class="flex items-center justify-between">
          <h3 class="text-base font-semibold text-white">
            拆分或划转合集「{{ activeSelectedCollection.name }}」
          </h3>
          <button
            type="button"
            class="rounded-lg p-1 text-zinc-400 hover:bg-white/10 hover:text-white"
            @click="showPromoteModal = false"
          >
            <X class="h-4 w-4" />
          </button>
        </div>

        <p class="mt-2 text-xs leading-relaxed text-zinc-400">
          不移动物理磁盘目录（<span class="font-mono text-zinc-300">{{ activeSelectedCollection.relPath }}</span>），直接将该分类下的全部作品提拔为独立 Coser 或合并至已有 Coser，自动开启重扫保护。
        </p>

        <div
          v-if="promoteError"
          class="mt-3 rounded-xl border border-rose-500/40 bg-rose-500/10 px-3 py-2 text-xs text-rose-300"
        >
          {{ promoteError }}
        </div>

        <div class="mt-4 space-y-4 text-xs">
          <div class="grid grid-cols-2 gap-2 rounded-xl border border-canvas-border bg-canvas-elevated p-1">
            <button
              type="button"
              class="rounded-lg py-2 font-medium transition"
              :class="promoteMode === 'new' ? 'bg-accent text-white' : 'text-zinc-400 hover:text-white'"
              @click="promoteMode = 'new'"
            >
              独立为新 Coser
            </button>
            <button
              type="button"
              :disabled="allOtherCosers.length === 0"
              class="rounded-lg py-2 font-medium transition disabled:opacity-40"
              :class="promoteMode === 'merge' ? 'bg-accent text-white' : 'text-zinc-400 hover:text-white'"
              @click="promoteMode = 'merge'"
            >
              合并至已有 Coser
            </button>
          </div>

          <div v-if="promoteMode === 'new'">
            <label class="mb-1.5 block font-medium text-zinc-300">独立 Coser 显示名称</label>
            <input
              v-model="promoteNewName"
              type="text"
              class="w-full rounded-xl border border-canvas-border bg-canvas-elevated px-3 py-2 text-sm text-white outline-none focus:border-accent"
            />
          </div>

          <div v-else>
            <label class="mb-1.5 block font-medium text-zinc-300">选择目标 Coser</label>
            <select
              v-model.number="promoteTargetCoserId"
              class="w-full rounded-xl border border-canvas-border bg-canvas-elevated px-3 py-2 text-sm text-white outline-none focus:border-accent"
            >
              <option v-for="c in allOtherCosers" :key="c.id" :value="c.id">
                {{ c.codePrefix ? `#${c.codePrefix} ` : '' }}{{ c.name }} ({{ c.albumCount }} 套)
              </option>
            </select>
          </div>
        </div>

        <div class="mt-6 flex justify-end gap-2.5">
          <button
            type="button"
            class="rounded-xl border border-canvas-border px-4 py-2 text-xs text-zinc-300"
            @click="showPromoteModal = false"
          >
            取消
          </button>
          <button
            type="button"
            :disabled="
              promoting ||
              (promoteMode === 'new' && !promoteNewName.trim()) ||
              (promoteMode === 'merge' && !promoteTargetCoserId)
            "
            class="rounded-xl bg-accent px-4 py-2 text-xs font-semibold text-white disabled:opacity-50"
            @click="submitPromoteCollection"
          >
            {{ promoting ? '正在迁移...' : '确认并跳转' }}
          </button>
        </div>
      </div>
    </div>

    <!-- 移动端右下角单手拇指悬浮快捷胶囊（返回上一页 / 回到顶部） -->
    <MobileFloatingNav
      :show-back="true"
      :has-bottom-tab="false"
      :threshold="200"
      fallback-path="/cosers"
    />
  </div>
</template>
