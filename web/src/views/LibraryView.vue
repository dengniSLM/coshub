<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, reactive, ref } from 'vue'
import { RouterLink } from 'vue-router'
import {
  RefreshCw,
  Archive,
  FileWarning,
  CheckCircle2,
  AlertCircle,
  Trash2,
  KeyRound,
  Play,
  Square,
  Eye,
  EyeOff,
  Plus,
  ExternalLink,
  History,
  Search,
  X,
} from '@lucide/vue'
import {
  cancelArchiveExtraction,
  deleteArchivePassword,
  deleteJunkFiles,
  enqueueArchiveExtraction,
  fetchArchiveExtractJobs,
  fetchArchivePasswords,
  fetchArchives,
  fetchJunkFiles,
  fetchLibraryStatus,
  patchArchivePassword,
  triggerLibraryScan,
  upsertArchivePassword,
  type ActiveArchiveJob,
  type ArchiveExtractionLog,
  type ArchivePackage,
  type ArchivePassword,
  type ArchiveQueueStatus,
  type JunkFile,
  type LibraryStatusResponse,
} from '@/api/client'
import { formatBytes } from '@/utils/format'

const statusResp = ref<LibraryStatusResponse | null>(null)
const archives = ref<ArchivePackage[]>([])
const extractLogs = ref<ArchiveExtractionLog[]>([])
const passwords = ref<ArchivePassword[]>([])
const junkFiles = ref<JunkFile[]>([])

const activePanel = ref<'archives' | 'logs' | 'passwords' | 'junks'>('archives')
const triggering = ref(false)
const actionBanner = ref('')
const errorBanner = ref('')

// 归档筛选、批量解压选项与实时队列
const archiveFilterText = ref('')
const selectedArchiveIds = ref<number[]>([])
const deleteSourceAfterExtract = ref(true)
const queueStatus = ref<ArchiveQueueStatus | null>(null)
const submittingExtract = ref(false)
const showConfirmExtractAllModal = ref(false)

// 补充未知密码重试弹窗
const showPasswordPromptModal = ref(false)
const promptTargetArchive = ref<ArchivePackage | null>(null)
const promptPasswordText = ref('')
const promptSaveToBook = ref(true)

// 密码本管理状态
const newPwdText = ref('')
const newPwdNote = ref('')
const savingPwd = ref(false)
const revealedPwdIds = reactive(new Set<number>())

// 推广垃圾文件清理状态
const selectedJunkIds = ref<number[]>([])
const showConfirmCleanModal = ref(false)
const cleanAllMode = ref(false)
const cleaning = ref(false)

let pollTimer: ReturnType<typeof setInterval> | null = null

const thumbProgressPct = computed(() => {
  if (!statusResp.value) return 100
  const ready = statusResp.value.thumbReadyCount
  const pending = statusResp.value.thumbPendingCount
  const total = ready + pending
  if (total === 0) return 100
  return Math.round((ready / total) * 100)
})

const enabledPasswordCount = computed(() => passwords.value.filter((p) => p.enabled).length)

const queuedIdSet = computed(() => new Set(queueStatus.value?.queuedArchiveIds || []))

const filteredArchives = computed(() => {
  const q = archiveFilterText.value.trim().toLowerCase()
  if (!q) return archives.value
  return archives.value.filter(
    (a) =>
      a.fileName.toLowerCase().includes(q) ||
      a.batchLabel.toLowerCase().includes(q) ||
      (a.coserName && a.coserName.toLowerCase().includes(q)),
  )
})

const totalArchiveBytes = computed(() =>
  archives.value.reduce((acc, item) => acc + item.totalSizeBytes, 0),
)

const totalJunkBytes = computed(() =>
  junkFiles.value.reduce((acc, item) => acc + item.fileSizeBytes, 0),
)

function showBanner(msg: string) {
  errorBanner.value = ''
  actionBanner.value = msg
}

function showError(err: unknown) {
  actionBanner.value = ''
  errorBanner.value = err instanceof Error ? err.message : '操作失败'
}

async function refreshStatusAndJobs() {
  const [stRes, jobRes] = await Promise.all([fetchLibraryStatus(), fetchArchiveExtractJobs(40)])
  const wasScanRunning = statusResp.value?.scan.running
  const prevCompleted = queueStatus.value?.completedCount ?? 0
  const wasQueueRunning = queueStatus.value?.running ?? false

  statusResp.value = stRes
  queueStatus.value = jobRes.queue
  extractLogs.value = jobRes.logs

  if (
    (wasScanRunning && !stRes.scan.running) ||
    jobRes.queue.completedCount > prevCompleted ||
    (wasQueueRunning && !jobRes.queue.running)
  ) {
    await Promise.all([loadArchives(), loadPasswords(), loadJunks()])
  }
}

async function loadArchives() {
  const res = await fetchArchives()
  archives.value = res.items
  const validSet = new Set(res.items.map((a) => a.id))
  selectedArchiveIds.value = selectedArchiveIds.value.filter((id) => validSet.has(id))
}

async function loadPasswords() {
  const res = await fetchArchivePasswords()
  passwords.value = res.items
}

async function loadJunks() {
  const res = await fetchJunkFiles()
  junkFiles.value = res.items
  selectedJunkIds.value = []
}

async function startScan(mode: 'incremental' | 'full') {
  triggering.value = true
  try {
    await triggerLibraryScan(mode)
    await refreshStatusAndJobs()
  } finally {
    triggering.value = false
  }
}

function getActiveJob(archId: number): ActiveArchiveJob | undefined {
  return queueStatus.value?.activeJobs?.find((j) => j.archiveId === archId)
}

function isArchiveActive(archId: number): boolean {
  return Boolean(getActiveJob(archId)) || queueStatus.value?.currentJob?.archiveId === archId
}

function isArchiveQueued(archId: number): boolean {
  return queuedIdSet.value.has(archId)
}

function toggleSelectAllArchives(checked: boolean) {
  selectedArchiveIds.value = checked ? filteredArchives.value.map((a) => a.id) : []
}

async function handleExtractSingle(arch: ArchivePackage) {
  if (arch.status === 'NEED_PASSWORD') {
    openPasswordPrompt(arch)
    return
  }
  submittingExtract.value = true
  try {
    const res = await enqueueArchiveExtraction({
      ids: [arch.id],
      deleteSource: deleteSourceAfterExtract.value,
    })
    queueStatus.value = res.queue
    await loadArchives()
  } catch (err) {
    showError(err)
    await refreshStatusAndJobs()
  } finally {
    submittingExtract.value = false
  }
}

async function handleExtractSelected() {
  if (selectedArchiveIds.value.length === 0) return
  submittingExtract.value = true
  try {
    const count = selectedArchiveIds.value.length
    const res = await enqueueArchiveExtraction({
      ids: selectedArchiveIds.value,
      deleteSource: deleteSourceAfterExtract.value,
    })
    queueStatus.value = res.queue
    selectedArchiveIds.value = []
    showBanner(
      `已将 ${res.enqueuedCount || count} 个归档包推入后台队列（最大 ${res.queue.maxConcurrency ?? 3} 路并行解压）`,
    )
    await loadArchives()
  } catch (err) {
    showError(err)
    await refreshStatusAndJobs()
  } finally {
    submittingExtract.value = false
  }
}

async function confirmExtractAll() {
  submittingExtract.value = true
  try {
    const res = await enqueueArchiveExtraction({
      all: true,
      deleteSource: deleteSourceAfterExtract.value,
    })
    queueStatus.value = res.queue
    showConfirmExtractAllModal.value = false
    showBanner(
      `已将全库 ${res.enqueuedCount} 个归档包推入后台队列（最大 ${res.queue.maxConcurrency ?? 3} 路并行解压，空间低于 10% 自动安全停机）`,
    )
    await loadArchives()
  } catch (err) {
    showConfirmExtractAllModal.value = false
    showError(err)
    await refreshStatusAndJobs()
  } finally {
    submittingExtract.value = false
  }
}

async function handleCancelQueue() {
  const res = await cancelArchiveExtraction()
  queueStatus.value = res.queue
  showBanner(`已取消队列中等待的 ${res.canceledCount} 个任务（当前正在落盘的归档将安全收尾）`)
  await loadArchives()
}

function openPasswordPrompt(arch: ArchivePackage) {
  promptTargetArchive.value = arch
  promptPasswordText.value = ''
  promptSaveToBook.value = true
  showPasswordPromptModal.value = true
}

async function submitPasswordPrompt() {
  if (!promptTargetArchive.value || !promptPasswordText.value.trim()) return
  submittingExtract.value = true
  try {
    const res = await enqueueArchiveExtraction({
      ids: [promptTargetArchive.value.id],
      password: promptPasswordText.value.trim(),
      savePassword: promptSaveToBook.value,
      deleteSource: deleteSourceAfterExtract.value,
    })
    queueStatus.value = res.queue
    showPasswordPromptModal.value = false
    await Promise.all([loadArchives(), loadPasswords()])
  } finally {
    submittingExtract.value = false
  }
}

// 密码本管理操作
function toggleRevealPwd(id: number) {
  if (revealedPwdIds.has(id)) {
    revealedPwdIds.delete(id)
  } else {
    revealedPwdIds.add(id)
  }
}

async function handleAddPassword() {
  const pwd = newPwdText.value.trim()
  if (!pwd) return
  savingPwd.value = true
  try {
    await upsertArchivePassword({
      password: pwd,
      note: newPwdNote.value.trim(),
    })
    newPwdText.value = ''
    newPwdNote.value = ''
    await loadPasswords()
    showBanner('常用解压密码已保存并启用')
  } finally {
    savingPwd.value = false
  }
}

async function handleTogglePasswordEnabled(item: ArchivePassword) {
  const updated = await patchArchivePassword(item.id, { enabled: !item.enabled })
  item.enabled = updated.enabled
}

async function handleRemovePassword(item: ArchivePassword) {
  await deleteArchivePassword(item.id)
  passwords.value = passwords.value.filter((p) => p.id !== item.id)
}

// 推广垃圾文件清理操作
function toggleSelectAllJunks(checked: boolean) {
  selectedJunkIds.value = checked ? junkFiles.value.map((j) => j.id) : []
}

function askCleanJunks(all: boolean) {
  cleanAllMode.value = all
  showConfirmCleanModal.value = true
}

async function executeJunkClean() {
  cleaning.value = true
  try {
    const res = cleanAllMode.value
      ? await deleteJunkFiles({ all: true })
      : await deleteJunkFiles({ ids: selectedJunkIds.value })
    showBanner(
      `成功物理清理 ${res.deletedCount} 个推广广告文件，释放空间 ${formatBytes(res.freedBytes)}`,
    )
    showConfirmCleanModal.value = false
    await loadJunks()
  } finally {
    cleaning.value = false
  }
}

onMounted(async () => {
  await Promise.all([refreshStatusAndJobs(), loadArchives(), loadPasswords(), loadJunks()])
  pollTimer = setInterval(() => {
    if (
      statusResp.value?.scan.running ||
      queueStatus.value?.running ||
      (statusResp.value && statusResp.value.thumbPendingCount > 0)
    ) {
      refreshStatusAndJobs()
    }
  }, 1500)
})

onBeforeUnmount(() => {
  if (pollTimer) clearInterval(pollTimer)
})
</script>

<template>
  <div class="mx-auto max-w-7xl px-4 py-6 sm:px-6 lg:px-8">
    <div class="flex flex-col gap-4 sm:flex-row sm:items-center sm:justify-between">
      <div>
        <h1 class="text-2xl font-bold tracking-tight text-white sm:text-3xl">归档与维护中心</h1>
        <p class="mt-1 text-xs text-zinc-400 sm:text-sm">
          双层加密归档自动解压队列、密码本管理、目录扫描引擎与推广广告治理
        </p>
      </div>

      <div class="flex flex-wrap items-center gap-2.5">
        <button
          type="button"
          :disabled="triggering || statusResp?.scan.running"
          class="inline-flex items-center gap-2 rounded-xl bg-accent px-4 py-2.5 text-xs font-semibold text-white shadow-lg shadow-accent/20 transition hover:bg-accent-hover disabled:opacity-50"
          @click="startScan('incremental')"
        >
          <RefreshCw class="h-3.5 w-3.5" :class="{ 'animate-spin': statusResp?.scan.running }" />
          增量快速扫描
        </button>

        <button
          type="button"
          :disabled="triggering || statusResp?.scan.running"
          class="inline-flex items-center gap-2 rounded-xl border border-canvas-border bg-canvas-card px-4 py-2.5 text-xs font-medium text-zinc-200 transition hover:border-zinc-600 disabled:opacity-50"
          @click="startScan('full')"
        >
          全量深度重扫
        </button>
      </div>
    </div>

    <!-- 低磁盘空间保护熔断告警横幅 -->
    <div
      v-if="queueStatus?.stoppedByLowDisk && queueStatus.stopReason"
      class="mt-4 flex items-center gap-2.5 rounded-xl border border-rose-500/40 bg-rose-500/15 px-4 py-3 text-xs text-rose-200"
    >
      <AlertCircle class="h-4 w-4 shrink-0 text-rose-400" />
      <span>{{ queueStatus.stopReason }}</span>
    </div>

    <div
      v-if="errorBanner"
      class="mt-4 flex items-center justify-between rounded-xl border border-rose-500/35 bg-rose-500/10 px-4 py-3 text-xs text-rose-300"
    >
      <span>{{ errorBanner }}</span>
      <button type="button" class="text-rose-400 hover:underline" @click="errorBanner = ''">
        关闭
      </button>
    </div>

    <!-- 全局操作结果横幅 -->
    <div
      v-if="actionBanner"
      class="mt-4 flex items-center justify-between rounded-xl border border-emerald-500/30 bg-emerald-500/10 px-4 py-3 text-xs text-emerald-300"
    >
      <span>{{ actionBanner }}</span>
      <button type="button" class="text-emerald-400 hover:underline" @click="actionBanner = ''">
        关闭
      </button>
    </div>

    <!-- 顶部三大引擎实时状态监控卡 -->
    <section v-if="statusResp" class="mt-6 grid grid-cols-1 gap-4 lg:grid-cols-3">
      <!-- 1. 目录扫描引擎 -->
      <div class="rounded-2xl border border-canvas-border bg-canvas-card p-5">
        <div class="flex items-center justify-between">
          <span class="text-sm font-semibold text-white">目录扫描引擎</span>
          <span
            v-if="statusResp.scan.running"
            class="inline-flex items-center gap-1.5 rounded-full bg-accent/15 px-2.5 py-0.5 text-xs font-medium text-accent"
          >
            <RefreshCw class="h-3 w-3 animate-spin" />
            扫描中 ({{ statusResp.scan.mode === 'full' ? '全量' : '增量' }})
          </span>
          <span
            v-else-if="statusResp.scan.lastError"
            class="inline-flex items-center gap-1 text-xs text-rose-400"
          >
            <AlertCircle class="h-3.5 w-3.5" />
            异常
          </span>
          <span v-else class="inline-flex items-center gap-1 text-xs text-emerald-400">
            <CheckCircle2 class="h-3.5 w-3.5" />
            空闲就绪
          </span>
        </div>

        <p v-if="statusResp.scan.lastError" class="mt-2 text-xs text-rose-400">
          {{ statusResp.scan.lastError }}
        </p>

        <div class="mt-4 grid grid-cols-3 gap-2.5 text-center">
          <div class="rounded-xl bg-canvas-elevated p-2.5">
            <div class="text-base font-bold text-white">{{ statusResp.scan.cosersFound }}</div>
            <div class="text-[11px] text-zinc-400">Coser</div>
          </div>
          <div class="rounded-xl bg-canvas-elevated p-2.5">
            <div class="text-base font-bold text-white">
              {{ statusResp.scan.albumsSynced + statusResp.scan.albumsSkippedIncremental }}
            </div>
            <div class="text-[11px] text-zinc-400">扫描套图</div>
          </div>
          <div class="rounded-xl bg-canvas-elevated p-2.5">
            <div class="text-base font-bold text-white">
              {{ statusResp.scan.mediaSynced.toLocaleString() }}
            </div>
            <div class="text-[11px] text-zinc-400">同步媒体</div>
          </div>
        </div>
      </div>

      <!-- 2. WebP 缩略图队列 -->
      <div class="rounded-2xl border border-canvas-border bg-canvas-card p-5">
        <div class="flex items-center justify-between">
          <span class="text-sm font-semibold text-white">WebP 缩略图队列</span>
          <span class="font-mono text-xs text-zinc-300">{{ thumbProgressPct }}%</span>
        </div>

        <div class="mt-3 h-2.5 w-full overflow-hidden rounded-full bg-zinc-800">
          <div
            class="h-full rounded-full bg-gradient-to-r from-accent to-amber-400 transition-all duration-500"
            :style="{ width: `${thumbProgressPct}%` }"
          />
        </div>

        <div class="mt-4 flex items-center justify-between text-xs text-zinc-400">
          <span>
            已就绪:
            <strong class="text-white">{{ statusResp.thumbReadyCount.toLocaleString() }}</strong>
          </span>
          <span>
            待生成:
            <strong class="text-amber-400">{{ statusResp.thumbPendingCount.toLocaleString() }}</strong>
          </span>
        </div>
        <p class="mt-2 text-[11px] text-zinc-500">
          封面优先生成；解压入库的新套图会自动唤醒封面缩略图秒生。
        </p>
      </div>

      <!-- 3. 双层归档自动解压队列（最大 3 路并发 + 10% 空间保护） -->
      <div class="rounded-2xl border border-canvas-border bg-canvas-card p-5">
        <div class="flex items-center justify-between gap-2">
          <span class="text-sm font-semibold text-white">
            双层自动解压池 ({{ queueStatus?.activeCount ?? 0 }}/{{ queueStatus?.maxConcurrency ?? 3 }})
          </span>
          <div class="flex items-center gap-2">
            <button
              v-if="queueStatus && queueStatus.queuedCount > 0"
              type="button"
              class="inline-flex items-center gap-1 rounded-lg border border-rose-500/40 bg-rose-500/15 px-2 py-0.5 text-[11px] text-rose-300 hover:bg-rose-500 hover:text-white"
              @click="handleCancelQueue"
            >
              <Square class="h-2.5 w-2.5 fill-current" />
              取消排队 ({{ queueStatus.queuedCount }})
            </button>
            <span
              v-if="queueStatus?.running"
              class="inline-flex items-center gap-1.5 rounded-full bg-amber-500/15 px-2.5 py-0.5 text-xs font-medium text-amber-300"
            >
              <RefreshCw class="h-3 w-3 animate-spin" />
              {{ queueStatus.activeCount ?? 1 }} 路运行中
            </span>
            <span
              v-else-if="queueStatus?.stoppedByLowDisk"
              class="inline-flex items-center gap-1 text-xs font-medium text-rose-400"
            >
              <AlertCircle class="h-3.5 w-3.5" />
              低空间保护已停机
            </span>
            <span v-else class="inline-flex items-center gap-1 text-xs text-emerald-400">
              <CheckCircle2 class="h-3.5 w-3.5" />
              待命 ({{ enabledPasswordCount }} 个密码启用)
            </span>
          </div>
        </div>

        <!-- NAS 存储卷实时剩余空间与 10% 熔断保护线 -->
        <div
          v-if="queueStatus && (queueStatus.diskTotalBytes ?? 0) > 0"
          class="mt-2.5 flex items-center justify-between text-[11px]"
        >
          <span class="text-zinc-400">
            NAS 剩余空间:
            <strong
              :class="
                (queueStatus.diskFreePercent ?? 100) < (queueStatus.minFreePercent ?? 10)
                  ? 'text-rose-400'
                  : (queueStatus.diskFreePercent ?? 100) < 15
                    ? 'text-amber-300'
                    : 'text-emerald-400'
              "
            >
              {{ (queueStatus.diskFreePercent ?? 0).toFixed(1) }}%
            </strong>
            ({{ formatBytes(queueStatus.diskAvailBytes ?? 0) }})
          </span>
          <span class="text-zinc-500">
            低于 {{ queueStatus.minFreePercent ?? 10 }}% 收尾即停
          </span>
        </div>

        <!-- 并行运行中的最多 3 个活跃解压任务列表 -->
        <div
          v-if="queueStatus?.activeJobs && queueStatus.activeJobs.length > 0"
          class="mt-2.5 space-y-1.5"
        >
          <div
            v-for="job in queueStatus.activeJobs"
            :key="job.archiveId"
            class="rounded-xl border border-amber-500/25 bg-amber-500/10 px-3 py-1.5 text-xs"
          >
            <div class="flex items-center justify-between font-medium text-amber-200">
              <span class="truncate">
                [通道 #{{ job.workerId || 1 }}] 第 {{ job.currentLayer }} 层：{{ job.fileName }}
              </span>
              <span class="ml-2 shrink-0 font-mono text-[11px]">
                {{ formatBytes(job.totalSizeBytes) }}
              </span>
            </div>
            <div class="truncate text-[11px] text-amber-300/80">
              {{ job.coserName }} · {{ job.batchLabel }}
            </div>
          </div>
        </div>

        <div class="mt-3 grid grid-cols-3 gap-2.5 text-center">
          <div class="rounded-xl bg-canvas-elevated p-2">
            <div class="text-base font-bold text-amber-300">
              {{ queueStatus?.queuedCount ?? 0 }}
            </div>
            <div class="text-[11px] text-zinc-400">排队等待</div>
          </div>
          <div class="rounded-xl bg-canvas-elevated p-2">
            <div class="text-base font-bold text-emerald-400">
              {{ queueStatus?.completedCount ?? 0 }}
            </div>
            <div class="text-[11px] text-zinc-400">本次已入库</div>
          </div>
          <div class="rounded-xl bg-canvas-elevated p-2">
            <div
              class="text-base font-bold"
              :class="
                (queueStatus?.needPasswordCount ?? 0) + (queueStatus?.failedCount ?? 0) > 0
                  ? 'text-rose-400'
                  : 'text-white'
              "
            >
              {{ (queueStatus?.needPasswordCount ?? 0) + (queueStatus?.failedCount ?? 0) }}
            </div>
            <div class="text-[11px] text-zinc-400">需补密/异常</div>
          </div>
        </div>
      </div>
    </section>

    <!-- 底部四大管理面板切换 Tab -->
    <div class="smooth-x-scroll mt-8 flex items-center gap-2 overflow-x-auto border-b border-canvas-border">
      <button
        type="button"
        class="inline-flex shrink-0 items-center gap-2 border-b-2 px-4 py-3 text-sm font-medium transition"
        :class="
          activePanel === 'archives'
            ? 'border-amber-400 text-amber-400'
            : 'border-transparent text-zinc-400 hover:text-zinc-200'
        "
        @click="activePanel = 'archives'"
      >
        <Archive class="h-4 w-4" />
        未解压归档 ({{ archives.length }})
      </button>

      <button
        type="button"
        class="inline-flex shrink-0 items-center gap-2 border-b-2 px-4 py-3 text-sm font-medium transition"
        :class="
          activePanel === 'logs'
            ? 'border-emerald-400 text-emerald-400'
            : 'border-transparent text-zinc-400 hover:text-zinc-200'
        "
        @click="activePanel = 'logs'"
      >
        <History class="h-4 w-4" />
        最近解压战报 ({{ extractLogs.length }})
      </button>

      <button
        type="button"
        class="inline-flex shrink-0 items-center gap-2 border-b-2 px-4 py-3 text-sm font-medium transition"
        :class="
          activePanel === 'passwords'
            ? 'border-accent text-accent'
            : 'border-transparent text-zinc-400 hover:text-zinc-200'
        "
        @click="activePanel = 'passwords'"
      >
        <KeyRound class="h-4 w-4" />
        解压密码本 ({{ passwords.length }})
      </button>

      <button
        type="button"
        class="inline-flex shrink-0 items-center gap-2 border-b-2 px-4 py-3 text-sm font-medium transition"
        :class="
          activePanel === 'junks'
            ? 'border-rose-400 text-rose-400'
            : 'border-transparent text-zinc-400 hover:text-zinc-200'
        "
        @click="activePanel = 'junks'"
      >
        <FileWarning class="h-4 w-4" />
        隔离的推广广告 ({{ junkFiles.length }})
      </button>
    </div>

    <!-- 面板 1：未解压归档列表与双层一键解压 -->
    <section v-if="activePanel === 'archives'" class="mt-4">
      <div v-if="archives.length > 0" class="mb-4 flex flex-col gap-3 lg:flex-row lg:items-center lg:justify-between">
        <div class="flex flex-wrap items-center gap-3">
          <div class="relative w-full sm:w-64">
            <Search class="pointer-events-none absolute left-3 top-1/2 h-3.5 w-3.5 -translate-y-1/2 text-zinc-400" />
            <input
              v-model="archiveFilterText"
              type="search"
              placeholder="筛选批次、期号或 Coser..."
              class="w-full rounded-xl border border-canvas-border bg-canvas-card py-1.5 pl-8 pr-3 text-xs text-white placeholder-zinc-500 outline-none focus:border-accent"
            />
          </div>

          <span class="text-xs text-zinc-400">
            合计 <strong class="text-white">{{ archives.length }}</strong> 个包（{{
              formatBytes(totalArchiveBytes)
            }}）
          </span>
        </div>

        <div class="flex flex-wrap items-center gap-3">
          <label class="inline-flex cursor-pointer items-center gap-1.5 text-xs text-zinc-300">
            <input
              v-model="deleteSourceAfterExtract"
              type="checkbox"
              class="rounded border-zinc-600 bg-zinc-800 text-accent focus:ring-0"
            />
            解压校验成功后删两层源包 & 剔除垃圾
          </label>

          <button
            v-if="selectedArchiveIds.length > 0"
            type="button"
            :disabled="submittingExtract"
            class="inline-flex items-center gap-1.5 rounded-xl bg-accent px-3.5 py-1.5 text-xs font-semibold text-white shadow-lg shadow-accent/20 transition hover:bg-accent-hover disabled:opacity-50"
            @click="handleExtractSelected"
          >
            <Play class="h-3.5 w-3.5" />
            解压已选 ({{ selectedArchiveIds.length }})
          </button>

          <button
            type="button"
            :disabled="submittingExtract"
            class="inline-flex items-center gap-1.5 rounded-xl border border-amber-500/40 bg-amber-500/15 px-3.5 py-1.5 text-xs font-semibold text-amber-300 transition hover:bg-amber-500 hover:text-zinc-950 disabled:opacity-50"
            @click="showConfirmExtractAllModal = true"
          >
            <Play class="h-3.5 w-3.5" />
            全部入队自动解压
          </button>
        </div>
      </div>

      <div
        v-if="filteredArchives.length === 0"
        class="rounded-2xl border border-canvas-border bg-canvas-card/50 py-12 text-center text-sm text-zinc-500"
      >
        {{ archives.length === 0 ? '所有归档压缩包均已解压完毕！' : '未找到匹配的归档包' }}
      </div>
      <div v-else class="overflow-hidden rounded-2xl border border-canvas-border bg-canvas-card">
        <div class="overflow-x-auto">
          <table class="min-w-full divide-y divide-canvas-border text-left text-xs">
            <thead class="bg-canvas-elevated text-zinc-400">
              <tr>
                <th class="w-10 px-4 py-3">
                  <input
                    type="checkbox"
                    :checked="
                      selectedArchiveIds.length === filteredArchives.length &&
                      filteredArchives.length > 0
                    "
                    class="rounded border-zinc-600 bg-zinc-800 text-accent focus:ring-0"
                    @change="toggleSelectAllArchives(($event.target as HTMLInputElement).checked)"
                  />
                </th>
                <th class="px-4 py-3 font-medium">所属 Coser</th>
                <th class="px-4 py-3 font-medium">批次目录</th>
                <th class="px-4 py-3 font-medium">文件名</th>
                <th class="px-4 py-3 font-medium">格式</th>
                <th class="px-4 py-3 font-medium">大小</th>
                <th class="px-4 py-3 font-medium">状态</th>
                <th class="px-4 py-3 text-right font-medium">操作</th>
              </tr>
            </thead>
            <tbody class="divide-y divide-canvas-border/70 text-zinc-200">
              <tr v-for="arch in filteredArchives" :key="arch.id" class="hover:bg-white/[0.02]">
                <td class="px-4 py-3">
                  <input
                    v-model="selectedArchiveIds"
                    :value="arch.id"
                    type="checkbox"
                    class="rounded border-zinc-600 bg-zinc-800 text-accent focus:ring-0"
                  />
                </td>
                <td class="px-4 py-3">
                  <RouterLink
                    v-if="arch.coserId"
                    :to="`/cosers/${arch.coserId}`"
                    class="font-medium text-white hover:text-accent"
                  >
                    {{ arch.coserName || `#${arch.coserId}` }}
                  </RouterLink>
                  <span v-else class="text-zinc-500">根目录</span>
                </td>
                <td class="px-4 py-3 text-zinc-400">{{ arch.batchLabel || '-' }}</td>
                <td class="px-4 py-3 font-mono text-white">{{ arch.fileName }}</td>
                <td class="px-4 py-3">
                  <span
                    class="rounded bg-amber-500/15 px-2 py-0.5 font-mono text-[11px] font-semibold uppercase text-amber-300"
                  >
                    {{ arch.detectedFormat }}
                  </span>
                </td>
                <td class="px-4 py-3 font-mono text-zinc-300">
                  {{ formatBytes(arch.totalSizeBytes) }}
                </td>
                <td class="px-4 py-3">
                  <span
                    v-if="isArchiveActive(arch.id)"
                    class="inline-flex items-center gap-1 rounded-full bg-amber-500/20 px-2.5 py-0.5 text-[11px] font-medium text-amber-300"
                  >
                    <RefreshCw class="h-3 w-3 animate-spin" />
                    第 {{ getActiveJob(arch.id)?.currentLayer ?? 1 }} 层解压中
                  </span>
                  <span
                    v-else-if="isArchiveQueued(arch.id) || arch.status === 'QUEUED'"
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
                  <span
                    v-else
                    class="rounded-full bg-zinc-800 px-2.5 py-0.5 text-[11px] text-zinc-400"
                  >
                    待解压
                  </span>
                </td>
                <td class="px-4 py-3 text-right">
                  <button
                    v-if="arch.status === 'NEED_PASSWORD'"
                    type="button"
                    class="inline-flex items-center gap-1 rounded-lg bg-amber-500/20 px-2.5 py-1 text-[11px] font-semibold text-amber-300 transition hover:bg-amber-500 hover:text-zinc-950"
                    @click="openPasswordPrompt(arch)"
                  >
                    <KeyRound class="h-3 w-3" />
                    输密重试
                  </button>
                  <button
                    v-else
                    type="button"
                    :disabled="isArchiveActive(arch.id) || isArchiveQueued(arch.id) || submittingExtract"
                    class="inline-flex items-center gap-1 rounded-lg border border-canvas-border bg-canvas-elevated px-2.5 py-1 text-[11px] font-medium text-zinc-200 transition hover:border-accent hover:bg-accent hover:text-white disabled:opacity-40"
                    @click="handleExtractSingle(arch)"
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

    <!-- 面板 2：最近解压历史战报（源包删除后仍可溯源并一键进新套图看图） -->
    <section v-if="activePanel === 'logs'" class="mt-4">
      <div
        v-if="extractLogs.length === 0"
        class="rounded-2xl border border-canvas-border bg-canvas-card/50 py-12 text-center text-sm text-zinc-500"
      >
        暂无归档解压记录，点击「未解压归档」中的解压按钮即可自动剥离双层压缩包并入库
      </div>
      <div v-else class="overflow-hidden rounded-2xl border border-canvas-border bg-canvas-card">
        <div class="overflow-x-auto">
          <table class="min-w-full divide-y divide-canvas-border text-left text-xs">
            <thead class="bg-canvas-elevated text-zinc-400">
              <tr>
                <th class="px-4 py-3 font-medium">归档名称</th>
                <th class="px-4 py-3 font-medium">剥壳层数</th>
                <th class="px-4 py-3 font-medium">提取媒体</th>
                <th class="px-4 py-3 font-medium">自动清理成果</th>
                <th class="px-4 py-3 font-medium">耗时</th>
                <th class="px-4 py-3 text-right font-medium">新入库作品</th>
              </tr>
            </thead>
            <tbody class="divide-y divide-canvas-border/70 text-zinc-200">
              <tr v-for="log in extractLogs" :key="log.id" class="hover:bg-white/[0.02]">
                <td class="px-4 py-3">
                  <div class="font-medium text-white">
                    <span v-if="log.coserName" class="text-zinc-300">{{ log.coserName }} · </span>
                    <span class="font-mono">{{ log.fileName }}</span>
                  </div>
                  <div class="mt-0.5 text-[11px] text-zinc-500">{{ log.relPath }}</div>
                </td>
                <td class="px-4 py-3">
                  <span
                    v-if="log.status === 'COMPLETED'"
                    class="rounded bg-emerald-500/15 px-2 py-0.5 font-mono text-[11px] text-emerald-300"
                  >
                    {{ log.layersExtracted }} 层剥离
                  </span>
                  <span
                    v-else
                    class="rounded bg-rose-500/15 px-2 py-0.5 text-[11px] text-rose-300"
                    :title="log.errorMessage"
                  >
                    {{ log.status === 'NEED_PASSWORD' ? '需密码' : '失败' }}
                  </span>
                </td>
                <td class="px-4 py-3 font-mono text-white">
                  {{ log.status === 'COMPLETED' ? `${log.mediaExtracted} 项` : '-' }}
                </td>
                <td class="px-4 py-3 text-zinc-300">
                  <template v-if="log.status === 'COMPLETED'">
                    <span v-if="log.junkRemoved > 0" class="mr-2 text-emerald-300">
                      剔除 {{ log.junkRemoved }} 个广告
                    </span>
                    <span v-if="log.sourceDeleted" class="text-zinc-400">
                      · 已删源包 ({{ formatBytes(log.sourceFreedBytes) }})
                    </span>
                  </template>
                  <span v-else class="text-rose-300">{{ log.errorMessage }}</span>
                </td>
                <td class="px-4 py-3 font-mono text-zinc-400">
                  {{ (log.durationMs / 1000).toFixed(1) }}s
                </td>
                <td class="px-4 py-3 text-right">
                  <div
                    v-if="log.extractedAlbumIds && log.extractedAlbumIds.length > 0"
                    class="inline-flex flex-wrap justify-end gap-1.5"
                  >
                    <RouterLink
                      v-for="(aid, idx) in log.extractedAlbumIds"
                      :key="aid"
                      :to="`/albums/${aid}`"
                      class="inline-flex items-center gap-1 rounded-lg bg-accent/20 px-2.5 py-1 text-[11px] font-semibold text-accent transition hover:bg-accent hover:text-white"
                    >
                      立即看图{{ log.extractedAlbumIds.length > 1 ? ` #${idx + 1}` : '' }}
                      <ExternalLink class="h-3 w-3" />
                    </RouterLink>
                  </div>
                  <span v-else class="text-zinc-500">-</span>
                </td>
              </tr>
            </tbody>
          </table>
        </div>
      </div>
    </section>

    <!-- 面板 3：解压密码本管理 -->
    <section v-if="activePanel === 'passwords'" class="mt-4 space-y-4">
      <div class="rounded-2xl border border-canvas-border bg-canvas-card p-5">
        <h2 class="text-sm font-semibold text-white">新增常用解压密码</h2>
        <p class="mt-1 text-xs text-zinc-400">
          双层自动解压引擎会按「命中热度」从高到低自动尝试所有已启用密码（支持外层与内层密码相同或不同）。
        </p>

        <form class="mt-4 flex flex-col gap-2.5 sm:flex-row" @submit.prevent="handleAddPassword">
          <input
            v-model="newPwdText"
            type="text"
            placeholder="输入解压密码..."
            class="flex-1 rounded-xl border border-canvas-border bg-canvas-elevated px-3.5 py-2 text-xs text-white placeholder-zinc-500 outline-none focus:border-accent"
          />
          <input
            v-model="newPwdNote"
            type="text"
            placeholder="备注来源（可选，如：主力站通用密码）"
            class="flex-1 rounded-xl border border-canvas-border bg-canvas-elevated px-3.5 py-2 text-xs text-white placeholder-zinc-500 outline-none focus:border-accent"
          />
          <button
            type="submit"
            :disabled="savingPwd || !newPwdText.trim()"
            class="inline-flex shrink-0 items-center justify-center gap-1.5 rounded-xl bg-accent px-4 py-2 text-xs font-semibold text-white transition hover:bg-accent-hover disabled:opacity-50"
          >
            <Plus class="h-3.5 w-3.5" />
            保存至密码本
          </button>
        </form>
      </div>

      <div
        v-if="passwords.length === 0"
        class="rounded-2xl border border-canvas-border bg-canvas-card/50 py-10 text-center text-sm text-zinc-500"
      >
        密码本尚无记录，可在上方添加常用解压密码
      </div>
      <div v-else class="overflow-hidden rounded-2xl border border-canvas-border bg-canvas-card">
        <div class="overflow-x-auto">
          <table class="min-w-full divide-y divide-canvas-border text-left text-xs">
            <thead class="bg-canvas-elevated text-zinc-400">
              <tr>
                <th class="px-4 py-3 font-medium">解压密码</th>
                <th class="px-4 py-3 font-medium">备注</th>
                <th class="px-4 py-3 font-medium">命中热度</th>
                <th class="px-4 py-3 font-medium">状态</th>
                <th class="px-4 py-3 text-right font-medium">操作</th>
              </tr>
            </thead>
            <tbody class="divide-y divide-canvas-border/70 text-zinc-200">
              <tr v-for="pw in passwords" :key="pw.id" class="hover:bg-white/[0.02]">
                <td class="px-4 py-3">
                  <div class="inline-flex items-center gap-2 font-mono">
                    <span class="text-white">
                      {{ revealedPwdIds.has(pw.id) ? pw.password : '••••••••••' }}
                    </span>
                    <button
                      type="button"
                      class="rounded p-1 text-zinc-400 hover:bg-white/10 hover:text-white"
                      :title="revealedPwdIds.has(pw.id) ? '隐藏密码' : '显示明文'"
                      @click="toggleRevealPwd(pw.id)"
                    >
                      <EyeOff v-if="revealedPwdIds.has(pw.id)" class="h-3.5 w-3.5" />
                      <Eye v-else class="h-3.5 w-3.5" />
                    </button>
                  </div>
                </td>
                <td class="px-4 py-3 text-zinc-400">{{ pw.note || '-' }}</td>
                <td class="px-4 py-3">
                  <span class="rounded-full bg-accent/15 px-2.5 py-0.5 font-mono text-[11px] text-accent">
                    命中 {{ pw.hitCount }} 次
                  </span>
                </td>
                <td class="px-4 py-3">
                  <button
                    type="button"
                    class="rounded-full px-2.5 py-0.5 text-[11px] font-medium transition"
                    :class="
                      pw.enabled
                        ? 'bg-emerald-500/15 text-emerald-300 hover:bg-emerald-500/25'
                        : 'bg-zinc-800 text-zinc-400 hover:bg-zinc-700'
                    "
                    @click="handleTogglePasswordEnabled(pw)"
                  >
                    {{ pw.enabled ? '已启用' : '已停用' }}
                  </button>
                </td>
                <td class="px-4 py-3 text-right">
                  <button
                    type="button"
                    class="rounded-lg p-1.5 text-zinc-400 transition hover:bg-rose-500/20 hover:text-rose-300"
                    title="从密码本移除"
                    @click="handleRemovePassword(pw)"
                  >
                    <Trash2 class="h-3.5 w-3.5" />
                  </button>
                </td>
              </tr>
            </tbody>
          </table>
        </div>
      </div>
    </section>

    <!-- 面板 4：隔离的推广垃圾文件表格与一键安全清理 -->
    <section v-if="activePanel === 'junks'" class="mt-4">
      <div v-if="junkFiles.length > 0" class="mb-3 flex flex-wrap items-center justify-between gap-2">
        <span class="text-xs text-zinc-400">
          共隔离 <strong class="text-white">{{ junkFiles.length }}</strong> 个推广广告文件（合计
          {{ formatBytes(totalJunkBytes) }}）
        </span>

        <div class="flex items-center gap-2">
          <button
            v-if="selectedJunkIds.length > 0"
            type="button"
            class="inline-flex items-center gap-1.5 rounded-xl border border-rose-500/40 bg-rose-500/15 px-3 py-1.5 text-xs font-medium text-rose-300 transition hover:bg-rose-500 hover:text-white"
            @click="askCleanJunks(false)"
          >
            <Trash2 class="h-3.5 w-3.5" />
            清理已选 ({{ selectedJunkIds.length }})
          </button>

          <button
            type="button"
            class="inline-flex items-center gap-1.5 rounded-xl bg-rose-600 px-3.5 py-1.5 text-xs font-semibold text-white transition hover:bg-rose-500"
            @click="askCleanJunks(true)"
          >
            <Trash2 class="h-3.5 w-3.5" />
            一键清理全部广告文件
          </button>
        </div>
      </div>

      <div
        v-if="junkFiles.length === 0"
        class="rounded-2xl border border-canvas-border bg-canvas-card/50 py-12 text-center text-sm text-zinc-500"
      >
        当前媒体库非常干净，未检测到推广广告文件
      </div>
      <div v-else class="overflow-hidden rounded-2xl border border-canvas-border bg-canvas-card">
        <div class="overflow-x-auto">
          <table class="min-w-full divide-y divide-canvas-border text-left text-xs">
            <thead class="bg-canvas-elevated text-zinc-400">
              <tr>
                <th class="w-10 px-4 py-3">
                  <input
                    type="checkbox"
                    :checked="selectedJunkIds.length === junkFiles.length && junkFiles.length > 0"
                    class="rounded border-zinc-600 bg-zinc-800 text-accent focus:ring-0"
                    @change="toggleSelectAllJunks(($event.target as HTMLInputElement).checked)"
                  />
                </th>
                <th class="px-4 py-3 font-medium">文件名</th>
                <th class="px-4 py-3 font-medium">相对路径</th>
                <th class="px-4 py-3 font-medium">命中规则</th>
                <th class="px-4 py-3 font-medium">大小</th>
              </tr>
            </thead>
            <tbody class="divide-y divide-canvas-border/70 text-zinc-300">
              <tr v-for="jf in junkFiles" :key="jf.id" class="hover:bg-white/[0.02]">
                <td class="px-4 py-3">
                  <input
                    v-model="selectedJunkIds"
                    :value="jf.id"
                    type="checkbox"
                    class="rounded border-zinc-600 bg-zinc-800 text-accent focus:ring-0"
                  />
                </td>
                <td class="px-4 py-3 font-medium text-white">{{ jf.fileName }}</td>
                <td class="max-w-md truncate px-4 py-3 font-mono text-zinc-400" :title="jf.relPath">
                  {{ jf.relPath }}
                </td>
                <td class="px-4 py-3">
                  <span class="rounded bg-rose-500/15 px-2 py-0.5 font-mono text-[11px] text-rose-300">
                    {{ jf.matchedRule }}
                  </span>
                </td>
                <td class="px-4 py-3 font-mono text-zinc-400">{{ formatBytes(jf.fileSizeBytes) }}</td>
              </tr>
            </tbody>
          </table>
        </div>
      </div>
    </section>

    <!-- 一键全部入队解压二次确认弹窗 -->
    <div
      v-if="showConfirmExtractAllModal"
      class="fixed inset-0 z-50 flex items-center justify-center bg-black/75 p-4 backdrop-blur-sm"
      @click.self="showConfirmExtractAllModal = false"
    >
      <div class="w-full max-w-md rounded-2xl border border-canvas-border bg-canvas-card p-6 shadow-2xl">
        <h3 class="text-base font-semibold text-white">确认将全库归档包推入自动解压队列？</h3>
        <p class="mt-2.5 text-xs leading-relaxed text-zinc-400">
          即将按顺序串行自动解压全部
          <strong class="text-white">{{ archives.length }}</strong>
          个双层/单层归档包（当前已启用
          <strong class="text-accent">{{ enabledPasswordCount }}</strong>
          个密码本条目，自动隔离内外层同名冲突、直接剔除包内推广广告文件，并在每套解压入库后立即可浏览）。
        </p>
        <p v-if="deleteSourceAfterExtract" class="mt-2 text-xs text-amber-300/90">
          当前已开启「解压校验成功后自动物理删除两层源压缩包」（若密码错误或未检出有效媒体，绝不触碰源包）。
        </p>

        <div class="mt-6 flex justify-end gap-2.5">
          <button
            type="button"
            class="rounded-xl border border-canvas-border px-4 py-2 text-xs text-zinc-300 hover:border-zinc-600"
            @click="showConfirmExtractAllModal = false"
          >
            取消
          </button>
          <button
            type="button"
            :disabled="submittingExtract"
            class="rounded-xl bg-accent px-4 py-2 text-xs font-semibold text-white hover:bg-accent-hover disabled:opacity-50"
            @click="confirmExtractAll"
          >
            {{ submittingExtract ? '正在入队...' : '确认开始批量解压' }}
          </button>
        </div>
      </div>
    </div>

    <!-- 未知密码补密重试弹窗 -->
    <div
      v-if="showPasswordPromptModal && promptTargetArchive"
      class="fixed inset-0 z-50 flex items-center justify-center bg-black/75 p-4 backdrop-blur-sm"
      @click.self="showPasswordPromptModal = false"
    >
      <div class="w-full max-w-md rounded-2xl border border-canvas-border bg-canvas-card p-6 shadow-2xl">
        <div class="flex items-center justify-between">
          <h3 class="text-base font-semibold text-white">补充解压密码</h3>
          <button
            type="button"
            class="rounded-lg p-1 text-zinc-400 hover:bg-white/10 hover:text-white"
            @click="showPasswordPromptModal = false"
          >
            <X class="h-4 w-4" />
          </button>
        </div>

        <p class="mt-2 truncate font-mono text-xs text-zinc-400">
          {{ promptTargetArchive.relPath }}
        </p>

        <div class="mt-4 space-y-3 text-xs">
          <input
            v-model="promptPasswordText"
            type="text"
            placeholder="输入该压缩包的解压密码..."
            class="w-full rounded-xl border border-canvas-border bg-canvas-elevated px-3.5 py-2.5 text-sm text-white outline-none focus:border-accent"
            @keydown.enter="submitPasswordPrompt"
          />
          <label class="inline-flex cursor-pointer items-center gap-2 text-zinc-300">
            <input
              v-model="promptSaveToBook"
              type="checkbox"
              class="rounded border-zinc-600 bg-zinc-800 text-accent focus:ring-0"
            />
            同时保存到密码本（后续同批次归档自动复用）
          </label>
        </div>

        <div class="mt-6 flex justify-end gap-2.5">
          <button
            type="button"
            class="rounded-xl border border-canvas-border px-4 py-2 text-xs text-zinc-300 hover:border-zinc-600"
            @click="showPasswordPromptModal = false"
          >
            取消
          </button>
          <button
            type="button"
            :disabled="submittingExtract || !promptPasswordText.trim()"
            class="rounded-xl bg-accent px-4 py-2 text-xs font-semibold text-white hover:bg-accent-hover disabled:opacity-50"
            @click="submitPasswordPrompt"
          >
            立即重试解压
          </button>
        </div>
      </div>
    </div>

    <!-- 清理推广垃圾文件二次确认弹窗 -->
    <div
      v-if="showConfirmCleanModal"
      class="fixed inset-0 z-50 flex items-center justify-center bg-black/75 p-4 backdrop-blur-sm"
      @click.self="showConfirmCleanModal = false"
    >
      <div class="w-full max-w-md rounded-2xl border border-canvas-border bg-canvas-card p-6 shadow-2xl">
        <h3 class="text-base font-semibold text-white">确认物理清理推广广告文件？</h3>
        <p class="mt-2.5 text-xs leading-relaxed text-zinc-400">
          即将从源目录中永久删除
          <strong class="text-white">
            {{ cleanAllMode ? `全部 ${junkFiles.length}` : selectedJunkIds.length }}
          </strong>
          个推广快捷方式 / 广告文本文件（仅限白名单非媒体后缀，受路径护栏保护，绝不触碰任何图片、视频或压缩包）。
        </p>

        <div class="mt-6 flex justify-end gap-2.5">
          <button
            type="button"
            class="rounded-xl border border-canvas-border px-4 py-2 text-xs text-zinc-300 hover:border-zinc-600"
            @click="showConfirmCleanModal = false"
          >
            取消
          </button>
          <button
            type="button"
            :disabled="cleaning"
            class="rounded-xl bg-rose-600 px-4 py-2 text-xs font-semibold text-white hover:bg-rose-500 disabled:opacity-50"
            @click="executeJunkClean"
          >
            {{ cleaning ? '正在清理...' : '确认永久清理' }}
          </button>
        </div>
      </div>
    </div>
  </div>
</template>
