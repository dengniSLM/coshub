<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, reactive, ref } from 'vue'
import { RouterLink, useRoute } from 'vue-router'
import {
  RefreshCw,
  Archive,
  FileWarning,
  CheckCircle2,
  AlertCircle,
  Trash2,
  KeyRound,
  Square,
  Eye,
  EyeOff,
  Plus,
  ExternalLink,
  History,
  HardDrive,
  ShieldCheck,
  Shield,
  Lock,
  Download,
  Upload,
  Clock,
  RotateCcw,
  Copy,
  Sparkles,
  WandSparkles,
  Cpu,
  X,
} from '@lucide/vue'
import {
  backfillDHash,
  buildMetadataExportUrl,
  buildSnapshotDownloadUrl,
  cancelArchiveExtraction,
  controlAIIndex,
  createBackupSnapshot,
  deleteArchivePassword,
  deleteBackupSnapshot,
  deleteJunkFiles,
  enqueueArchiveExtraction,
  fetchAIStatus,
  fetchArchiveExtractJobs,
  fetchArchivePasswords,
  fetchArchives,
  fetchBackupSnapshots,
  fetchCacheUsage,
  fetchDuplicatesReport,
  fetchIntegrityReport,
  fetchJunkFiles,
  fetchLibraryStatus,
  fetchSystemSettings,
  importMetadataJSON,
  lockVisitorPin,
  patchArchivePassword,
  patchSystemSettings,
  pruneCache,
  restoreBackupSnapshot,
  triggerLibraryScan,
  updateVisitorPin,
  upsertArchivePassword,
  type AIStatusSnapshot,
  type ArchiveExtractionLog,
  type ArchivePackage,
  type ArchivePassword,
  type ArchiveQueueStatus,
  type BackupFileEntry,
  type CacheUsageStats,
  type DuplicatesReportResponse,
  type IntegrityReportResponse,
  type JunkFile,
  type LibraryStatusResponse,
  type SystemSettingsStatus,
} from '@/api/client'
import ArchiveTreeExplorer from '@/components/ArchiveTreeExplorer.vue'
import { useUiSyncStore } from '@/stores/uiSync'
import { formatBytes, mediaThumbUrl } from '@/utils/format'

type GovernancePanel =
  | 'archives'
  | 'logs'
  | 'passwords'
  | 'ai'
  | 'cache'
  | 'integrity'
  | 'duplicates'
  | 'automation'
  | 'junks'

const route = useRoute()
const uiSyncStore = useUiSyncStore()

const statusResp = ref<LibraryStatusResponse | null>(null)
const archives = ref<ArchivePackage[]>([])
const extractLogs = ref<ArchiveExtractionLog[]>([])
const passwords = ref<ArchivePassword[]>([])
const junkFiles = ref<JunkFile[]>([])

const activePanel = ref<GovernancePanel>('archives')
const triggering = ref(false)
const actionBanner = ref('')
const errorBanner = ref('')

// 归档批量解压选项与实时队列
const deleteSourceAfterExtract = ref(true)
const queueStatus = ref<ArchiveQueueStatus | null>(null)
const submittingExtract = ref(false)
const showConfirmExtractAllModal = ref(false)

// 补充未知密码重试弹窗
const showPasswordPromptModal = ref(false)
const promptTargetArchive = ref<ArchivePackage | null>(null)
const promptPasswordText = ref('')
const promptSaveToBook = ref(true)

// 密码本管理与失败密码包一键批量重入队
const newPwdText = ref('')
const newPwdNote = ref('')
const savingPwd = ref(false)
const batchRetryPwdText = ref('')
const retryingNeedPwd = ref(false)
const revealedPwdIds = reactive(new Set<number>())

// P4-5: 缓存卷治理状态
const cacheUsage = ref<CacheUsageStats | null>(null)
const loadingCache = ref(false)
const pruningCache = ref(false)

// P4-5: 完整性体检状态
const integrityReport = ref<IntegrityReportResponse | null>(null)
const loadingIntegrity = ref(false)
const integrityFilter = ref<'all' | 'missing_images' | 'missing_videos' | 'empty'>('all')

// P4-5: 双层重复资源查重与 dHash 回填状态
const duplicatesReport = ref<DuplicatesReportResponse | null>(null)
const loadingDuplicates = ref(false)
const dupSubTab = ref<'albums' | 'visual'>('albums')
const backfillingDHash = ref(false)
const backfillStopRequested = ref(false)
const backfillProgressText = ref('')

// P4-6: 定时静默增量巡检、心血元数据备份恢复与 4 位访客 PIN 门禁状态
const systemSettings = ref<SystemSettingsStatus | null>(null)
const backupSnapshots = ref<BackupFileEntry[]>([])
const loadingAutomation = ref(false)
const savingSettings = ref(false)
const creatingSnapshot = ref(false)
const importingBackup = ref(false)
const restoringSnapshotName = ref('')
const importFileInputRef = ref<HTMLInputElement | null>(null)
const newPinInput = ref('')
const savingPin = ref(false)

// P5-3: 离线多模态 AI 视觉引擎状态
const aiStatus = ref<AIStatusSnapshot | null>(null)
const loadingAI = ref(false)
const controllingAI = ref(false)

const aiAlbumCoverPct = computed(() => {
  const p = aiStatus.value?.progress
  if (!p || p.totalAlbums <= 0) return 0
  return Math.min(100, Math.round((p.coveredAlbums / p.totalAlbums) * 100))
})

const aiMediaCoverPct = computed(() => {
  const p = aiStatus.value?.progress
  if (!p || p.totalReadyMedia <= 0) return 0
  return Math.min(100, Math.round((p.indexedMedia / p.totalReadyMedia) * 100))
})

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

const needPasswordArchivesCount = computed(
  () => archives.value.filter((a) => a.status === 'NEED_PASSWORD').length,
)

const totalJunkBytes = computed(() =>
  junkFiles.value.reduce((acc, item) => acc + item.fileSizeBytes, 0),
)

const cacheThumbSharePct = computed(() => {
  if (!cacheUsage.value || cacheUsage.value.totalBytes <= 0) return 0
  return Math.round((cacheUsage.value.thumbBytes / cacheUsage.value.totalBytes) * 100)
})

const cachePreviewSharePct = computed(() => {
  if (!cacheUsage.value || cacheUsage.value.totalBytes <= 0) return 0
  return Math.round((cacheUsage.value.previewBytes / cacheUsage.value.totalBytes) * 100)
})

const cacheVideoSharePct = computed(() => {
  if (!cacheUsage.value || cacheUsage.value.totalBytes <= 0) return 0
  return Math.max(0, 100 - cacheThumbSharePct.value - cachePreviewSharePct.value)
})

const filteredIntegrityItems = computed(() => {
  const items = integrityReport.value?.items ?? []
  if (integrityFilter.value === 'all') return items
  if (integrityFilter.value === 'empty') {
    return items.filter((it) => it.issueType === 'empty')
  }
  if (integrityFilter.value === 'missing_images') {
    return items.filter(
      (it) => it.issueType === 'missing_images' || it.issueType === 'missing_both',
    )
  }
  return items.filter(
    (it) => it.issueType === 'missing_videos' || it.issueType === 'missing_both',
  )
})

const dhashCoveragePct = computed(() => {
  if (!duplicatesReport.value || duplicatesReport.value.totalImages <= 0) return 100
  return Math.min(
    100,
    Math.round((duplicatesReport.value.hashedImages / duplicatesReport.value.totalImages) * 100),
  )
})

function showBanner(msg: string) {
  errorBanner.value = ''
  actionBanner.value = msg
}

function showError(err: unknown) {
  actionBanner.value = ''
  errorBanner.value = err instanceof Error ? err.message : '操作失败'
}

async function switchPanel(panel: GovernancePanel) {
  activePanel.value = panel
  if (panel === 'ai' && !aiStatus.value && !loadingAI.value) {
    await loadAIStatus()
  } else if (panel === 'cache' && !cacheUsage.value && !loadingCache.value) {
    await loadCacheUsage()
  } else if (panel === 'integrity' && !integrityReport.value && !loadingIntegrity.value) {
    await loadIntegrityReport()
  } else if (panel === 'duplicates' && !duplicatesReport.value && !loadingDuplicates.value) {
    await loadDuplicatesReport()
  } else if (panel === 'automation' && !systemSettings.value && !loadingAutomation.value) {
    await loadAutomationPanel()
  }
}

async function loadAIStatus() {
  loadingAI.value = true
  try {
    aiStatus.value = await fetchAIStatus()
  } catch (err) {
    showError(err)
  } finally {
    loadingAI.value = false
  }
}

async function handleControlAI(
  action: 'start_representatives' | 'start_all' | 'pause' | 'reclassify_tags',
) {
  controllingAI.value = true
  try {
    const res = await controlAIIndex(action)
    aiStatus.value = res.status
    uiSyncStore.invalidateThemesCache()
    if (action === 'reclassify_tags') {
      showBanner('已在后台启动存量向量免推理重算 AI 视觉标签任务')
    } else if (action === 'pause') {
      showBanner('已暂停后台离线 AI 向量提取（内存语义检索与即时相似推荐仍正常可用）')
    } else if (action === 'start_representatives') {
      showBanner('已切换至 Stage 1 代表帧优先模式（极速点亮全库套图 AI 标签与语义搜索）')
    } else {
      showBanner('已启动全量单图深度向量化模式（Stage 1 完成后自动衔接全库单图静默巡航）')
    }
  } catch (err) {
    showError(err)
  } finally {
    controllingAI.value = false
  }
}

function formatETASeconds(sec: number): string {
  if (!sec || sec <= 0) return '-'
  if (sec < 60) return `${sec} 秒`
  const mins = Math.floor(sec / 60)
  if (mins < 60) return `约 ${mins} 分钟`
  const hrs = Math.floor(mins / 60)
  const remMins = mins % 60
  return `约 ${hrs} 小时 ${remMins} 分`
}

function formatDateTime(iso?: string): string {
  if (!iso) return '-'
  const d = new Date(iso)
  if (Number.isNaN(d.getTime())) return iso
  return d.toLocaleString('zh-CN', { hour12: false })
}

async function loadAutomationPanel() {
  loadingAutomation.value = true
  try {
    const [settingsRes, backupsRes] = await Promise.all([
      fetchSystemSettings(),
      fetchBackupSnapshots(),
    ])
    systemSettings.value = settingsRes
    backupSnapshots.value = backupsRes.items
    uiSyncStore.pinEnabled = settingsRes.pinEnabled
  } catch (err) {
    showError(err)
  } finally {
    loadingAutomation.value = false
  }
}

async function handlePatchSystemSettings(body: {
  autoScanIntervalMin?: number
  autoBackupEnabled?: boolean
  autoBackupIntervalHours?: number
  autoBackupKeepCount?: number
}) {
  savingSettings.value = true
  try {
    const updated = await patchSystemSettings(body)
    systemSettings.value = updated
    const backupsRes = await fetchBackupSnapshots()
    backupSnapshots.value = backupsRes.items
    showBanner('系统自动化巡检与快照策略已保存生效')
  } catch (err) {
    showError(err)
  } finally {
    savingSettings.value = false
  }
}

async function handleCreateManualSnapshot() {
  creatingSnapshot.value = true
  try {
    const entry = await createBackupSnapshot()
    await loadAutomationPanel()
    showBanner(`已在本地缓存备份目录创建快照：${entry.fileName}（${formatBytes(entry.sizeBytes)}）`)
  } catch (err) {
    showError(err)
  } finally {
    creatingSnapshot.value = false
  }
}

function triggerImportFilePicker() {
  importFileInputRef.value?.click()
}

async function handleImportFileSelected(e: Event) {
  const input = e.target as HTMLInputElement
  const file = input.files?.[0]
  input.value = ''
  if (!file) return

  importingBackup.value = true
  try {
    const rawText = await file.text()
    const res = await importMetadataJSON(rawText)
    await Promise.all([loadAutomationPanel(), loadPasswords()])
    showBanner(
      `心血元数据幂等恢复成功：Coser ${res.cosersRestored} 个、套图 ${res.albumsRestored} 套、单媒体 ${res.mediaRestored} 项、精选画册 ${res.playlistsRestored} 个、密码 ${res.passwordsRestored} 条（已自动生成导入前安全快照）`,
    )
  } catch (err) {
    showError(err)
  } finally {
    importingBackup.value = false
  }
}

async function handleRestoreSnapshot(fileName: string) {
  restoringSnapshotName.value = fileName
  try {
    const res = await restoreBackupSnapshot(fileName)
    await Promise.all([loadAutomationPanel(), loadPasswords()])
    showBanner(
      `已从快照 ${fileName} 幂等恢复：Coser ${res.cosersRestored} 个、套图 ${res.albumsRestored} 套、单媒体 ${res.mediaRestored} 项、画册 ${res.playlistsRestored} 个`,
    )
  } catch (err) {
    showError(err)
  } finally {
    restoringSnapshotName.value = ''
  }
}

async function handleDeleteSnapshot(fileName: string) {
  try {
    await deleteBackupSnapshot(fileName)
    backupSnapshots.value = backupSnapshots.value.filter((x) => x.fileName !== fileName)
    showBanner(`已删除本地快照文件：${fileName}`)
  } catch (err) {
    showError(err)
  }
}

async function handleSaveVisitorPin(enable: boolean) {
  const pin = newPinInput.value.trim()
  if (enable && !/^\d{4}$/.test(pin)) {
    showError(new Error('请输入 4 位纯数字访客 PIN 码（例如 8095）'))
    return
  }
  savingPin.value = true
  try {
    const res = await updateVisitorPin({ enabled: enable, pin: enable ? pin : '' })
    systemSettings.value = res.settings
    uiSyncStore.setPinStatus(res.settings.pinEnabled, true)
    newPinInput.value = ''
    showBanner(
      enable
        ? '已开启/更新 4 位访客 PIN 门禁（本机已自动长效授权，局域网其他访客设备访问需输入 PIN 解锁）'
        : '已关闭访客 PIN 门禁，恢复家庭局域网免密直连',
    )
  } catch (err) {
    showError(err)
  } finally {
    savingPin.value = false
  }
}

async function handleLockCurrentDevice() {
  try {
    const res = await lockVisitorPin()
    uiSyncStore.setPinStatus(res.pinEnabled, res.unlocked)
  } catch (err) {
    showError(err)
  }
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

async function loadCacheUsage() {
  loadingCache.value = true
  try {
    cacheUsage.value = await fetchCacheUsage()
  } catch (err) {
    showError(err)
  } finally {
    loadingCache.value = false
  }
}

async function handlePruneCache(
  mode: 'orphans' | 'previews_lru' | 'videos_lru',
  maxKeepBytes?: number,
) {
  pruningCache.value = true
  try {
    const res = await pruneCache({ mode, maxKeepBytes })
    cacheUsage.value = res.usageAfter
    if (mode === 'orphans') {
      showBanner(
        `孤儿缓存巡检完成：共清理 ${res.deletedFiles} 个失效衍生文件，释放 ${formatBytes(res.freedBytes)}`,
      )
    } else if (mode === 'videos_lru') {
      showBanner(
        `兼容视频缓存清理完成：共清理 ${res.deletedFiles} 个衍生 MP4 文件，释放 ${formatBytes(res.freedBytes)}`,
      )
    } else {
      showBanner(
        `L2 预览缓存 LRU 裁剪完成：共清理 ${res.deletedFiles} 个预览文件，释放 ${formatBytes(res.freedBytes)}（L1 缩略图完整保留）`,
      )
    }
  } catch (err) {
    showError(err)
  } finally {
    pruningCache.value = false
  }
}

async function loadIntegrityReport() {
  loadingIntegrity.value = true
  try {
    integrityReport.value = await fetchIntegrityReport()
  } catch (err) {
    showError(err)
  } finally {
    loadingIntegrity.value = false
  }
}

async function loadDuplicatesReport() {
  loadingDuplicates.value = true
  try {
    duplicatesReport.value = await fetchDuplicatesReport()
  } catch (err) {
    showError(err)
  } finally {
    loadingDuplicates.value = false
  }
}

async function handleRunDHashBackfill() {
  if (backfillingDHash.value) {
    backfillStopRequested.value = true
    return
  }
  backfillingDHash.value = true
  backfillStopRequested.value = false
  let totalComputed = 0
  try {
    while (!backfillStopRequested.value) {
      const res = await backfillDHash(800)
      totalComputed += res.computedCount
      if (duplicatesReport.value) {
        duplicatesReport.value.hashedImages = Math.min(
          duplicatesReport.value.totalImages,
          duplicatesReport.value.hashedImages + res.computedCount,
        )
      }
      backfillProgressText.value = `本次已从本地 L1 缩略图补算 ${totalComputed.toLocaleString()} 张图片指纹...`
      if (!res.hasMore || res.processedCount === 0) {
        break
      }
    }
    await loadDuplicatesReport()
    showBanner(`64-bit dHash 视觉指纹补算完成（共新增计算 ${totalComputed.toLocaleString()} 张），已刷新跨套图查重结果`)
  } catch (err) {
    showError(err)
  } finally {
    backfillingDHash.value = false
    backfillStopRequested.value = false
    backfillProgressText.value = ''
  }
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

async function handleExtractByIds(ids: number[], label: string) {
  if (ids.length === 0) return
  submittingExtract.value = true
  try {
    const res = await enqueueArchiveExtraction({
      ids,
      deleteSource: deleteSourceAfterExtract.value,
    })
    queueStatus.value = res.queue
    if (ids.length > 1) {
      showBanner(
        `已将${label}共 ${res.enqueuedCount || ids.length} 个压缩包推入后台队列（最大 ${res.queue.maxConcurrency ?? 3} 路并行解压）`,
      )
    }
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

async function handleBatchRetryNeedPassword() {
  retryingNeedPwd.value = true
  try {
    const pwd = batchRetryPwdText.value.trim()
    const res = await enqueueArchiveExtraction({
      needPasswordOnly: true,
      password: pwd || undefined,
      savePassword: Boolean(pwd),
      deleteSource: deleteSourceAfterExtract.value,
    })
    queueStatus.value = res.queue
    batchRetryPwdText.value = ''
    await Promise.all([loadArchives(), loadPasswords()])
    showBanner(
      `已将 ${res.enqueuedCount} 个待补密归档包重新推入解压队列${pwd ? '（新密码已自动存入密码本）' : '（将按最新密码本自动匹配）'}`,
    )
  } catch (err) {
    showError(err)
  } finally {
    retryingNeedPwd.value = false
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
  if (route.query.tab === 'ai') {
    await switchPanel('ai')
  }
  pollTimer = setInterval(() => {
    if (
      statusResp.value?.scan.running ||
      queueStatus.value?.running ||
      (statusResp.value && statusResp.value.thumbPendingCount > 0)
    ) {
      refreshStatusAndJobs()
    }
    if (activePanel.value === 'ai' && aiStatus.value?.running) {
      fetchAIStatus().then((s) => (aiStatus.value = s)).catch(() => {})
    }
  }, 1500)
})

onBeforeUnmount(() => {
  backfillStopRequested.value = true
  if (pollTimer) clearInterval(pollTimer)
})
</script>

<template>
  <div class="mx-auto max-w-7xl px-4 py-6 sm:px-6 lg:px-8">
    <div class="flex flex-col gap-4 sm:flex-row sm:items-center sm:justify-between">
      <div>
        <h1 class="text-2xl font-bold tracking-tight text-white sm:text-3xl">归档与治理中心</h1>
        <p class="mt-1 text-xs text-zinc-400 sm:text-sm">
          双层加密归档免解压预览与队列、缓存卷 LRU 治理、套图完整性体检与双层视觉查重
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
          封面优先生成；图片生成缩略图时同步计算 64-bit dHash 视觉指纹。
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

    <!-- 七大治理面板切换 Tab -->
    <div class="smooth-x-scroll mt-8 flex items-center gap-1.5 overflow-x-auto border-b border-canvas-border">
      <button
        type="button"
        class="inline-flex shrink-0 items-center gap-2 border-b-2 px-3.5 py-3 text-sm font-medium transition"
        :class="
          activePanel === 'archives'
            ? 'border-amber-400 text-amber-400'
            : 'border-transparent text-zinc-400 hover:text-zinc-200'
        "
        @click="switchPanel('archives')"
      >
        <Archive class="h-4 w-4" />
        未解压归档 ({{ archives.length }})
      </button>

      <button
        type="button"
        class="inline-flex shrink-0 items-center gap-2 border-b-2 px-3.5 py-3 text-sm font-medium transition"
        :class="
          activePanel === 'logs'
            ? 'border-emerald-400 text-emerald-400'
            : 'border-transparent text-zinc-400 hover:text-zinc-200'
        "
        @click="switchPanel('logs')"
      >
        <History class="h-4 w-4" />
        最近解压战报 ({{ extractLogs.length }})
      </button>

      <button
        type="button"
        class="inline-flex shrink-0 items-center gap-2 border-b-2 px-3.5 py-3 text-sm font-medium transition"
        :class="
          activePanel === 'passwords'
            ? 'border-accent text-accent'
            : 'border-transparent text-zinc-400 hover:text-zinc-200'
        "
        @click="switchPanel('passwords')"
      >
        <KeyRound class="h-4 w-4" />
        解压密码本 ({{ passwords.length }})
        <span
          v-if="needPasswordArchivesCount > 0"
          class="rounded-full bg-rose-500/20 px-1.5 py-0.2 font-mono text-[10px] text-rose-300"
        >
          {{ needPasswordArchivesCount }} 待补密
        </span>
      </button>

      <button
        type="button"
        class="inline-flex shrink-0 items-center gap-2 border-b-2 px-3.5 py-3 text-sm font-medium transition"
        :class="
          activePanel === 'ai'
            ? 'border-fuchsia-400 text-fuchsia-300'
            : 'border-transparent text-zinc-400 hover:text-zinc-200'
        "
        @click="switchPanel('ai')"
      >
        <WandSparkles class="h-4 w-4" />
        AI 视觉引擎
      </button>

      <button
        type="button"
        class="inline-flex shrink-0 items-center gap-2 border-b-2 px-3.5 py-3 text-sm font-medium transition"
        :class="
          activePanel === 'cache'
            ? 'border-sky-400 text-sky-400'
            : 'border-transparent text-zinc-400 hover:text-zinc-200'
        "
        @click="switchPanel('cache')"
      >
        <HardDrive class="h-4 w-4" />
        缓存空间治理
      </button>

      <button
        type="button"
        class="inline-flex shrink-0 items-center gap-2 border-b-2 px-3.5 py-3 text-sm font-medium transition"
        :class="
          activePanel === 'integrity'
            ? 'border-teal-400 text-teal-400'
            : 'border-transparent text-zinc-400 hover:text-zinc-200'
        "
        @click="switchPanel('integrity')"
      >
        <ShieldCheck class="h-4 w-4" />
        完整性体检
        <span
          v-if="integrityReport && integrityReport.items.length > 0"
          class="rounded-full bg-amber-500/20 px-1.5 py-0.2 font-mono text-[10px] text-amber-300"
        >
          {{ integrityReport.items.length }}
        </span>
      </button>

      <button
        type="button"
        class="inline-flex shrink-0 items-center gap-2 border-b-2 px-3.5 py-3 text-sm font-medium transition"
        :class="
          activePanel === 'duplicates'
            ? 'border-purple-400 text-purple-400'
            : 'border-transparent text-zinc-400 hover:text-zinc-200'
        "
        @click="switchPanel('duplicates')"
      >
        <Copy class="h-4 w-4" />
        重复资源查重
      </button>

      <button
        type="button"
        class="inline-flex shrink-0 items-center gap-2 border-b-2 px-3.5 py-3 text-sm font-medium transition"
        :class="
          activePanel === 'automation'
            ? 'border-indigo-400 text-indigo-400'
            : 'border-transparent text-zinc-400 hover:text-zinc-200'
        "
        @click="switchPanel('automation')"
      >
        <Shield class="h-4 w-4" />
        巡检、备份与隐私
      </button>

      <button
        type="button"
        class="inline-flex shrink-0 items-center gap-2 border-b-2 px-3.5 py-3 text-sm font-medium transition"
        :class="
          activePanel === 'junks'
            ? 'border-rose-400 text-rose-400'
            : 'border-transparent text-zinc-400 hover:text-zinc-200'
        "
        @click="switchPanel('junks')"
      >
        <FileWarning class="h-4 w-4" />
        隔离广告 ({{ junkFiles.length }})
      </button>
    </div>

    <!-- 面板 1：未解压归档树形浏览器与免解压内容透视 -->
    <section v-if="activePanel === 'archives'" class="mt-4">
      <ArchiveTreeExplorer
        v-model:delete-source="deleteSourceAfterExtract"
        :archives="archives"
        :queue-status="queueStatus"
        :submitting="submittingExtract"
        :strip-top-coser-segment="false"
        :show-coser-link="true"
        @extract-ids="handleExtractByIds"
        @extract-all="showConfirmExtractAllModal = true"
        @prompt-password="openPasswordPrompt"
      />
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

    <!-- 面板 3：解压密码本管理与待补密包批量重入队 -->
    <section v-if="activePanel === 'passwords'" class="mt-4 space-y-4">
      <!-- 失败密码包一键批量补密重入队卡片 -->
      <div
        v-if="needPasswordArchivesCount > 0"
        class="rounded-2xl border border-rose-500/35 bg-rose-500/10 p-5"
      >
        <div class="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
          <div>
            <h2 class="text-sm font-semibold text-rose-200">
              检测到 {{ needPasswordArchivesCount }} 个待补密归档包（NEED_PASSWORD）
            </h2>
            <p class="mt-1 text-xs text-rose-200/80">
              可输入新密码一键存入密码本并批量重入队，或留空直接使用当前密码本全部重试。
            </p>
          </div>
        </div>
        <form
          class="mt-3.5 flex flex-col gap-2.5 sm:flex-row"
          @submit.prevent="handleBatchRetryNeedPassword"
        >
          <input
            v-model="batchRetryPwdText"
            type="text"
            placeholder="输入新密码并存入密码本（可选，留空则用现有密码本批量重试）..."
            class="flex-1 rounded-xl border border-rose-500/35 bg-canvas-elevated px-3.5 py-2 text-xs text-white placeholder-zinc-500 outline-none focus:border-rose-400"
          />
          <button
            type="submit"
            :disabled="retryingNeedPwd"
            class="inline-flex shrink-0 items-center justify-center gap-1.5 rounded-xl bg-rose-600 px-4 py-2 text-xs font-semibold text-white transition hover:bg-rose-500 disabled:opacity-50"
          >
            <RefreshCw class="h-3.5 w-3.5" :class="{ 'animate-spin': retryingNeedPwd }" />
            一键重入队全部 {{ needPasswordArchivesCount }} 个待补密包
          </button>
        </form>
      </div>

      <div class="rounded-2xl border border-canvas-border bg-canvas-card p-5">
        <h2 class="text-sm font-semibold text-white">新增常用解压密码</h2>
        <p class="mt-1 text-xs text-zinc-400">
          双层自动解压引擎与免解压内容预览均会按「命中热度」从高到低自动尝试所有已启用密码。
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

    <!-- 面板 4：P4-5 缓存空间治理（L1 缩略图 / L2 预览图统计、孤儿清理与 LRU 定额裁剪） -->
    <section v-if="activePanel === 'cache'" class="mt-4 space-y-4">
      <div class="rounded-2xl border border-canvas-border bg-canvas-card p-5">
        <div class="flex flex-wrap items-center justify-between gap-3">
          <div>
            <h2 class="text-sm font-semibold text-white">衍生缓存卷占用概览（零源目录污染）</h2>
            <p class="mt-1 text-xs text-zinc-400">
              所有 WebP 衍生图均隔离存储于
              <code class="rounded bg-canvas-elevated px-1.5 py-0.5 font-mono text-zinc-200">
                {{ cacheUsage?.cacheRoot || 'CACHE_ROOT' }}
              </code>
              ，清理缓存绝不触碰源盘媒体文件。
            </p>
          </div>
          <button
            type="button"
            :disabled="loadingCache || pruningCache"
            class="inline-flex items-center gap-1.5 rounded-xl border border-canvas-border bg-canvas-elevated px-3.5 py-2 text-xs font-medium text-zinc-200 transition hover:border-zinc-600 disabled:opacity-50"
            @click="loadCacheUsage"
          >
            <RefreshCw class="h-3.5 w-3.5" :class="{ 'animate-spin': loadingCache }" />
            刷新统计
          </button>
        </div>

        <div v-if="loadingCache && !cacheUsage" class="py-10 text-center text-xs text-zinc-400">
          正在统计缓存卷占用...
        </div>

        <template v-else-if="cacheUsage">
          <div class="mt-5 grid grid-cols-1 gap-4 sm:grid-cols-2 lg:grid-cols-4">
            <div class="rounded-xl border border-canvas-border bg-canvas-elevated p-4">
              <div class="text-xs text-zinc-400">缓存总占用</div>
              <div class="mt-1.5 text-2xl font-bold text-white">
                {{ formatBytes(cacheUsage.totalBytes) }}
              </div>
              <div class="mt-1 text-xs text-zinc-500">
                共 {{ cacheUsage.totalFiles.toLocaleString() }} 个衍生缓存文件
              </div>
            </div>

            <div class="rounded-xl border border-sky-500/25 bg-sky-500/5 p-4">
              <div class="flex items-center justify-between text-xs">
                <span class="font-medium text-sky-300">L1 网格缩略图 (thumbs/)</span>
                <span class="font-mono text-sky-200">{{ cacheThumbSharePct }}%</span>
              </div>
              <div class="mt-1.5 text-2xl font-bold text-white">
                {{ formatBytes(cacheUsage.thumbBytes) }}
              </div>
              <div class="mt-1 text-xs text-zinc-400">
                {{ cacheUsage.thumbFiles.toLocaleString() }} 个 WebP · 保障瀑布流秒开
              </div>
            </div>

            <div class="rounded-xl border border-amber-500/25 bg-amber-500/5 p-4">
              <div class="flex items-center justify-between text-xs">
                <span class="font-medium text-amber-300">L2 灯箱高清预览 (previews/)</span>
                <span class="font-mono text-amber-200">{{ cachePreviewSharePct }}%</span>
              </div>
              <div class="mt-1.5 text-2xl font-bold text-white">
                {{ formatBytes(cacheUsage.previewBytes) }}
              </div>
              <div class="mt-1 text-xs text-zinc-400">
                {{ cacheUsage.previewFiles.toLocaleString() }} 个 WebP · 按需生成可随时裁剪
              </div>
            </div>

            <div class="rounded-xl border border-emerald-500/25 bg-emerald-500/5 p-4">
              <div class="flex items-center justify-between text-xs">
                <span class="font-medium text-emerald-300">兼容视频流缓存 (videos/)</span>
                <span class="font-mono text-emerald-200">{{ cacheVideoSharePct }}%</span>
              </div>
              <div class="mt-1.5 text-2xl font-bold text-white">
                {{ formatBytes(cacheUsage.videoBytes || 0) }}
              </div>
              <div class="mt-1 flex items-center justify-between gap-2 text-xs text-zinc-400">
                <span>{{ (cacheUsage.videoFiles || 0).toLocaleString() }} 个 MP4</span>
                <button
                  v-if="(cacheUsage.videoFiles || 0) > 0"
                  type="button"
                  :disabled="pruningCache"
                  class="text-[11px] font-medium text-emerald-300 underline hover:text-emerald-200 disabled:opacity-50"
                  @click="handlePruneCache('videos_lru', 0)"
                >
                  清空视频缓存
                </button>
              </div>
            </div>
          </div>

          <!-- 占比三色条 -->
          <div class="mt-4 h-2.5 w-full overflow-hidden rounded-full bg-zinc-800">
            <div class="flex h-full w-full">
              <div
                class="h-full bg-sky-400 transition-all duration-500"
                :style="{ width: `${cacheThumbSharePct}%` }"
              />
              <div
                class="h-full bg-amber-400 transition-all duration-500"
                :style="{ width: `${cachePreviewSharePct}%` }"
              />
              <div
                class="h-full bg-emerald-400 transition-all duration-500"
                :style="{ width: `${cacheVideoSharePct}%` }"
              />
            </div>
          </div>
        </template>
      </div>

      <!-- 治理动作卡片 -->
      <div class="grid grid-cols-1 gap-4 lg:grid-cols-2">
        <div class="rounded-2xl border border-canvas-border bg-canvas-card p-5">
          <h3 class="text-sm font-semibold text-white">孤儿缓存巡检与回收</h3>
          <p class="mt-1.5 text-xs leading-relaxed text-zinc-400">
            比对数据库现存全部媒体路径哈希，自动物理清理源媒体已被移动、合并或删除后遗留的无主 L1/L2 WebP 缓存文件。
          </p>
          <div class="mt-4">
            <button
              type="button"
              :disabled="pruningCache"
              class="inline-flex items-center gap-2 rounded-xl bg-sky-500/20 px-4 py-2 text-xs font-semibold text-sky-300 transition hover:bg-sky-500 hover:text-white disabled:opacity-50"
              @click="handlePruneCache('orphans')"
            >
              <Sparkles class="h-3.5 w-3.5" />
              {{ pruningCache ? '正在巡检清理...' : '立即扫描并清理孤儿缓存' }}
            </button>
          </div>
        </div>

        <div class="rounded-2xl border border-canvas-border bg-canvas-card p-5">
          <h3 class="text-sm font-semibold text-white">L2 高清预览缓存 LRU 定额裁剪</h3>
          <p class="mt-1.5 text-xs leading-relaxed text-zinc-400">
            按文件最近修改/生成时间保留最新鲜的 L2 1920px 预览图，超额冷数据自动释放；完整保留 L1 缩略图，下次打开旧图自动无感重建预览。
          </p>
          <div class="mt-4 flex flex-wrap gap-2">
            <button
              type="button"
              :disabled="pruningCache"
              class="rounded-xl border border-canvas-border bg-canvas-elevated px-3 py-2 text-xs font-medium text-zinc-200 transition hover:border-amber-400/60 hover:text-amber-300 disabled:opacity-50"
              @click="handlePruneCache('previews_lru', 50 * 1024 * 1024 * 1024)"
            >
              裁剪至 50 GB
            </button>
            <button
              type="button"
              :disabled="pruningCache"
              class="rounded-xl border border-canvas-border bg-canvas-elevated px-3 py-2 text-xs font-medium text-zinc-200 transition hover:border-amber-400/60 hover:text-amber-300 disabled:opacity-50"
              @click="handlePruneCache('previews_lru', 20 * 1024 * 1024 * 1024)"
            >
              裁剪至 20 GB
            </button>
            <button
              type="button"
              :disabled="pruningCache"
              class="rounded-xl border border-canvas-border bg-canvas-elevated px-3 py-2 text-xs font-medium text-zinc-200 transition hover:border-amber-400/60 hover:text-amber-300 disabled:opacity-50"
              @click="handlePruneCache('previews_lru', 5 * 1024 * 1024 * 1024)"
            >
              裁剪至 5 GB
            </button>
            <button
              type="button"
              :disabled="pruningCache"
              class="rounded-xl border border-rose-500/35 bg-rose-500/10 px-3 py-2 text-xs font-medium text-rose-300 transition hover:bg-rose-600 hover:text-white disabled:opacity-50"
              @click="handlePruneCache('previews_lru', 0)"
            >
              清空全部 L2 预览图
            </button>
          </div>
        </div>
      </div>
    </section>

    <!-- 面板 5：P4-5 套图完整性体检（对比目录声明规格 [85P3V] 与实际入库数量） -->
    <section v-if="activePanel === 'integrity'" class="mt-4 space-y-4">
      <div class="rounded-2xl border border-canvas-border bg-canvas-card p-5">
        <div class="flex flex-wrap items-center justify-between gap-3">
          <div>
            <h2 class="text-sm font-semibold text-white">套图规格完整性体检</h2>
            <p class="mt-1 text-xs text-zinc-400">
              自动对比目录命名声明的图文/视频规格（如 <code class="font-mono text-zinc-300">[85P3V]</code>、<code class="font-mono text-zinc-300">62P+2V</code>）与实际入库文件数，定位解压残缺或空目录套图。
            </p>
          </div>
          <button
            type="button"
            :disabled="loadingIntegrity"
            class="inline-flex items-center gap-1.5 rounded-xl border border-canvas-border bg-canvas-elevated px-3.5 py-2 text-xs font-medium text-zinc-200 transition hover:border-zinc-600 disabled:opacity-50"
            @click="loadIntegrityReport"
          >
            <RefreshCw class="h-3.5 w-3.5" :class="{ 'animate-spin': loadingIntegrity }" />
            重新巡检
          </button>
        </div>

        <div v-if="integrityReport" class="mt-4 grid grid-cols-2 gap-3 sm:grid-cols-4">
          <button
            type="button"
            class="rounded-xl border p-3 text-left transition"
            :class="
              integrityFilter === 'all'
                ? 'border-teal-400/60 bg-teal-500/10'
                : 'border-canvas-border bg-canvas-elevated hover:border-zinc-600'
            "
            @click="integrityFilter = 'all'"
          >
            <div class="text-xs text-zinc-400">已巡检套图 / 异常总数</div>
            <div class="mt-1 text-lg font-bold text-white">
              {{ integrityReport.items.length }}
              <span class="text-xs font-normal text-zinc-400">
                / {{ integrityReport.checkedAlbums.toLocaleString() }}
              </span>
            </div>
          </button>

          <button
            type="button"
            class="rounded-xl border p-3 text-left transition"
            :class="
              integrityFilter === 'missing_images'
                ? 'border-amber-400/60 bg-amber-500/10'
                : 'border-canvas-border bg-canvas-elevated hover:border-zinc-600'
            "
            @click="integrityFilter = 'missing_images'"
          >
            <div class="text-xs text-zinc-400">图片数量少于声明</div>
            <div class="mt-1 text-lg font-bold text-amber-300">
              {{ integrityReport.missingImagesCount }}
            </div>
          </button>

          <button
            type="button"
            class="rounded-xl border p-3 text-left transition"
            :class="
              integrityFilter === 'missing_videos'
                ? 'border-rose-400/60 bg-rose-500/10'
                : 'border-canvas-border bg-canvas-elevated hover:border-zinc-600'
            "
            @click="integrityFilter = 'missing_videos'"
          >
            <div class="text-xs text-zinc-400">视频数量少于声明</div>
            <div class="mt-1 text-lg font-bold text-rose-300">
              {{ integrityReport.missingVideosCount }}
            </div>
          </button>

          <button
            type="button"
            class="rounded-xl border p-3 text-left transition"
            :class="
              integrityFilter === 'empty'
                ? 'border-zinc-400/60 bg-zinc-500/10'
                : 'border-canvas-border bg-canvas-elevated hover:border-zinc-600'
            "
            @click="integrityFilter = 'empty'"
          >
            <div class="text-xs text-zinc-400">空目录套图 (0P 0V)</div>
            <div class="mt-1 text-lg font-bold text-zinc-200">
              {{ integrityReport.emptyCount }}
            </div>
          </button>
        </div>
      </div>

      <div
        v-if="loadingIntegrity && !integrityReport"
        class="rounded-2xl border border-canvas-border bg-canvas-card/50 py-12 text-center text-sm text-zinc-500"
      >
        正在执行全库套图规格完整性体检...
      </div>
      <div
        v-else-if="filteredIntegrityItems.length === 0"
        class="rounded-2xl border border-canvas-border bg-canvas-card/50 py-12 text-center text-sm text-emerald-400"
      >
        当前筛选条件下未发现任何残缺或空目录套图，媒体库完整性极佳！
      </div>
      <div v-else class="overflow-hidden rounded-2xl border border-canvas-border bg-canvas-card">
        <div class="overflow-x-auto">
          <table class="min-w-full divide-y divide-canvas-border text-left text-xs">
            <thead class="bg-canvas-elevated text-zinc-400">
              <tr>
                <th class="px-4 py-3 font-medium">套图信息</th>
                <th class="px-4 py-3 font-medium">声明规格</th>
                <th class="px-4 py-3 font-medium">实际入库</th>
                <th class="px-4 py-3 font-medium">体检诊断</th>
                <th class="px-4 py-3 text-right font-medium">核查</th>
              </tr>
            </thead>
            <tbody class="divide-y divide-canvas-border/70 text-zinc-200">
              <tr v-for="item in filteredIntegrityItems" :key="item.albumId" class="hover:bg-white/[0.02]">
                <td class="px-4 py-3">
                  <div class="flex items-center gap-3">
                    <img
                      v-if="item.coverMediaId"
                      :src="mediaThumbUrl(item.coverMediaId)"
                      alt=""
                      loading="lazy"
                      class="h-11 w-9 shrink-0 rounded-lg bg-zinc-800 object-cover"
                    />
                    <div
                      v-else
                      class="flex h-11 w-9 shrink-0 items-center justify-center rounded-lg bg-zinc-800 text-[10px] text-zinc-500"
                    >
                      无图
                    </div>
                    <div class="min-w-0">
                      <div class="font-medium text-white">
                        <span class="text-zinc-300">{{ item.coserName }}</span>
                        <span v-if="item.issueCode" class="ml-1.5 font-mono text-accent">
                          {{ item.issueCode }}
                        </span>
                        <span class="ml-1.5">{{ item.themeTitle }}</span>
                      </div>
                      <div class="mt-0.5 max-w-md truncate font-mono text-[11px] text-zinc-500" :title="item.relPath">
                        {{ item.relPath }}
                      </div>
                    </div>
                  </div>
                </td>
                <td class="px-4 py-3 font-mono text-zinc-300">
                  {{ item.declaredSpec || '-' }}
                </td>
                <td class="px-4 py-3 font-mono text-white">
                  {{ item.actualImages }}P
                  <span v-if="item.actualVideos > 0 || item.declaredVideos > 0">
                    + {{ item.actualVideos }}V
                  </span>
                </td>
                <td class="px-4 py-3">
                  <span
                    class="rounded-lg px-2.5 py-1 text-[11px] font-medium"
                    :class="
                      item.issueType === 'empty'
                        ? 'bg-rose-500/20 text-rose-300'
                        : 'bg-amber-500/15 text-amber-300'
                    "
                  >
                    {{ item.summary }}
                  </span>
                </td>
                <td class="px-4 py-3 text-right">
                  <RouterLink
                    :to="`/albums/${item.albumId}`"
                    class="inline-flex items-center gap-1 rounded-lg bg-canvas-elevated px-2.5 py-1.5 text-[11px] font-medium text-zinc-200 transition hover:bg-accent hover:text-white"
                  >
                    查看套图
                    <ExternalLink class="h-3 w-3" />
                  </RouterLink>
                </td>
              </tr>
            </tbody>
          </table>
        </div>
      </div>
    </section>

    <!-- 面板 6：P4-5 双层重复资源查重（套图级指纹/编号查重 + 64-bit dHash 跨套图视觉查重） -->
    <section v-if="activePanel === 'duplicates'" class="mt-4 space-y-4">
      <div class="rounded-2xl border border-canvas-border bg-canvas-card p-5">
        <div class="flex flex-col gap-4 lg:flex-row lg:items-center lg:justify-between">
          <div>
            <h2 class="text-sm font-semibold text-white">双层重复资源查重与 64-bit dHash 视觉指纹</h2>
            <p class="mt-1 text-xs text-zinc-400">
              仅展示疑似重复清单供人工核查对比，遵循「零自动删源目录」安全准则。指纹补算直接读取本地 30KB 缩略图，零 HDD 源盘唤醒开销。
            </p>
          </div>
          <div class="flex flex-wrap items-center gap-2">
            <button
              v-if="
                duplicatesReport &&
                (duplicatesReport.hashedImages < duplicatesReport.totalImages || backfillingDHash)
              "
              type="button"
              class="inline-flex items-center gap-1.5 rounded-xl px-3.5 py-2 text-xs font-semibold text-white transition"
              :class="
                backfillingDHash
                  ? 'bg-rose-600 hover:bg-rose-500'
                  : 'bg-purple-600 hover:bg-purple-500'
              "
              @click="handleRunDHashBackfill"
            >
              <Sparkles class="h-3.5 w-3.5" :class="{ 'animate-spin': backfillingDHash }" />
              {{ backfillingDHash ? '点击暂停补算' : '一键补算存量图片 dHash 指纹' }}
            </button>

            <button
              type="button"
              :disabled="loadingDuplicates || backfillingDHash"
              class="inline-flex items-center gap-1.5 rounded-xl border border-canvas-border bg-canvas-elevated px-3.5 py-2 text-xs font-medium text-zinc-200 transition hover:border-zinc-600 disabled:opacity-50"
              @click="loadDuplicatesReport"
            >
              <RefreshCw class="h-3.5 w-3.5" :class="{ 'animate-spin': loadingDuplicates }" />
              刷新查重
            </button>
          </div>
        </div>

        <div v-if="duplicatesReport" class="mt-4">
          <div class="flex items-center justify-between text-xs">
            <span class="text-zinc-400">
              图片视觉指纹覆盖率：
              <strong class="text-white">
                {{ duplicatesReport.hashedImages.toLocaleString() }}
              </strong>
              / {{ duplicatesReport.totalImages.toLocaleString() }} 张 ({{ dhashCoveragePct }}%)
            </span>
            <span v-if="backfillProgressText" class="text-purple-300">
              {{ backfillProgressText }}
            </span>
          </div>
          <div class="mt-2 h-2 w-full overflow-hidden rounded-full bg-zinc-800">
            <div
              class="h-full rounded-full bg-gradient-to-r from-purple-500 to-accent transition-all duration-300"
              :style="{ width: `${dhashCoveragePct}%` }"
            />
          </div>

          <div class="mt-4 flex flex-wrap items-center gap-2">
            <button
              type="button"
              class="rounded-xl px-3.5 py-1.5 text-xs font-semibold transition"
              :class="
                dupSubTab === 'albums'
                  ? 'bg-purple-500/20 text-purple-300 ring-1 ring-purple-400/50'
                  : 'bg-canvas-elevated text-zinc-400 hover:text-zinc-200'
              "
              @click="dupSubTab = 'albums'"
            >
              套图级疑似重复组 ({{ duplicatesReport.albumGroups.length }})
            </button>
            <button
              type="button"
              class="rounded-xl px-3.5 py-1.5 text-xs font-semibold transition"
              :class="
                dupSubTab === 'visual'
                  ? 'bg-purple-500/20 text-purple-300 ring-1 ring-purple-400/50'
                  : 'bg-canvas-elevated text-zinc-400 hover:text-zinc-200'
              "
              @click="dupSubTab = 'visual'"
            >
              跨套图同画面单图组 ({{ duplicatesReport.visualMediaGroups.length }})
            </button>
          </div>
        </div>
      </div>

      <div
        v-if="loadingDuplicates && !duplicatesReport"
        class="rounded-2xl border border-canvas-border bg-canvas-card/50 py-12 text-center text-sm text-zinc-500"
      >
        正在扫描比对全库套图与视觉指纹...
      </div>

      <!-- 子视图 A：套图级疑似重复组 -->
      <template v-else-if="duplicatesReport && dupSubTab === 'albums'">
        <div
          v-if="duplicatesReport.albumGroups.length === 0"
          class="rounded-2xl border border-canvas-border bg-canvas-card/50 py-12 text-center text-sm text-emerald-400"
        >
          未检测到同 Coser 同编号、同主题或完全同媒体指纹的重复套图
        </div>
        <div v-else class="space-y-3">
          <div
            v-for="(grp, gIdx) in duplicatesReport.albumGroups"
            :key="`${grp.matchKey}-${gIdx}`"
            class="rounded-2xl border border-canvas-border bg-canvas-card p-4"
          >
            <div class="flex flex-wrap items-center justify-between gap-2">
              <span class="rounded-lg bg-purple-500/15 px-2.5 py-1 text-xs font-semibold text-purple-300">
                {{ grp.reason }}
              </span>
              <span class="font-mono text-[11px] text-zinc-500">
                共 {{ grp.albums.length }} 套候选作品
              </span>
            </div>

            <div class="mt-3 grid grid-cols-1 gap-3 md:grid-cols-2">
              <div
                v-for="alb in grp.albums"
                :key="alb.id"
                class="flex items-center gap-3 rounded-xl border border-canvas-border bg-canvas-elevated p-3"
              >
                <img
                  v-if="alb.coverMediaId"
                  :src="mediaThumbUrl(alb.coverMediaId)"
                  alt=""
                  loading="lazy"
                  class="h-16 w-12 shrink-0 rounded-lg bg-zinc-800 object-cover"
                />
                <div
                  v-else
                  class="flex h-16 w-12 shrink-0 items-center justify-center rounded-lg bg-zinc-800 text-[10px] text-zinc-500"
                >
                  无封面
                </div>

                <div class="min-w-0 flex-1">
                  <div class="truncate text-xs font-semibold text-white">
                    <span class="text-zinc-300">{{ alb.coserName }}</span>
                    <span v-if="alb.issueCode" class="ml-1 font-mono text-accent">
                      {{ alb.issueCode }}
                    </span>
                    <span class="ml-1">{{ alb.themeTitle }}</span>
                  </div>
                  <div class="mt-1 truncate font-mono text-[11px] text-zinc-500" :title="alb.relPath">
                    {{ alb.relPath }}
                  </div>
                  <div class="mt-1.5 flex items-center justify-between text-[11px] text-zinc-400">
                    <span class="font-mono">
                      {{ alb.imageCount }}P{{ alb.videoCount > 0 ? ` + ${alb.videoCount}V` : '' }} ·
                      {{ formatBytes(alb.totalSizeBytes) }}
                    </span>
                    <RouterLink
                      :to="`/albums/${alb.id}`"
                      class="inline-flex items-center gap-1 text-accent hover:underline"
                    >
                      对比查看
                      <ExternalLink class="h-3 w-3" />
                    </RouterLink>
                  </div>
                </div>
              </div>
            </div>
          </div>
        </div>
      </template>

      <!-- 子视图 B：跨套图同画面单图组 -->
      <template v-else-if="duplicatesReport && dupSubTab === 'visual'">
        <div
          v-if="duplicatesReport.visualMediaGroups.length === 0"
          class="rounded-2xl border border-canvas-border bg-canvas-card/50 py-12 text-center text-sm text-zinc-400"
        >
          {{
            duplicatesReport.hashedImages === 0
              ? '尚未生成图片视觉指纹，请点击上方「一键补算存量图片 dHash 指纹」'
              : '未检测到跨套图完全相同视觉指纹的单图组'
          }}
        </div>
        <div v-else class="space-y-3">
          <div
            v-for="vGrp in duplicatesReport.visualMediaGroups"
            :key="vGrp.dhashHex"
            class="rounded-2xl border border-canvas-border bg-canvas-card p-4"
          >
            <div class="flex items-center justify-between text-xs">
              <span class="font-mono text-purple-300">dHash: 0x{{ vGrp.dhashHex }}</span>
              <span class="text-zinc-500">跨 {{ vGrp.items.length }} 处出现相同画面</span>
            </div>

            <div class="mt-3 grid grid-cols-1 gap-3 sm:grid-cols-2 lg:grid-cols-3">
              <div
                v-for="m in vGrp.items"
                :key="m.id"
                class="flex items-center gap-3 rounded-xl border border-canvas-border bg-canvas-elevated p-2.5"
              >
                <img
                  :src="mediaThumbUrl(m.id)"
                  alt=""
                  loading="lazy"
                  class="h-16 w-12 shrink-0 rounded-lg bg-zinc-800 object-cover"
                />
                <div class="min-w-0 flex-1 text-xs">
                  <div class="truncate font-medium text-white">{{ m.coserName }}</div>
                  <RouterLink
                    :to="`/albums/${m.albumId}`"
                    class="mt-0.5 block truncate text-[11px] text-accent hover:underline"
                    :title="m.albumTitle"
                  >
                    {{ m.issueCode ? `${m.issueCode} ` : '' }}{{ m.albumTitle }}
                  </RouterLink>
                  <div class="mt-1 font-mono text-[10px] text-zinc-400">
                    <span v-if="m.width && m.height">{{ m.width }}×{{ m.height }} · </span>
                    {{ formatBytes(m.fileSizeBytes) }}
                  </div>
                </div>
              </div>
            </div>
          </div>
        </div>
      </template>
    </section>

    <!-- 面板 7：P4-6 定时静默巡检、心血元数据备份恢复与轻量隐私护盾 -->
    <section v-if="activePanel === 'automation'" class="mt-4 space-y-4">
      <div
        v-if="loadingAutomation && !systemSettings"
        class="rounded-2xl border border-canvas-border bg-canvas-card/50 py-12 text-center text-sm text-zinc-500"
      >
        正在加载自动化巡检、本地快照与隐私门禁配置...
      </div>

      <template v-else-if="systemSettings">
        <!-- 1. 后台定时静默增量巡检 -->
        <div class="rounded-2xl border border-canvas-border bg-canvas-card p-5">
          <div class="flex flex-wrap items-start justify-between gap-3">
            <div>
              <h2 class="flex items-center gap-2 text-sm font-semibold text-white">
                <Clock class="h-4 w-4 text-indigo-400" />
                后台定时静默增量巡检
              </h2>
              <p class="mt-1 text-xs text-zinc-400">
                仅比对目录 <code class="font-mono text-zinc-200">mtime</code> 秒级发现外部新拷入套图与归档包，自动唤醒封面缩略图预热；若解压池正在运行则自动顺延不抢占磁盘 IO。
              </p>
            </div>
            <span
              class="rounded-full px-3 py-1 text-xs font-medium"
              :class="
                systemSettings.autoScanIntervalMin > 0
                  ? 'bg-emerald-500/15 text-emerald-300'
                  : 'bg-zinc-800 text-zinc-400'
              "
            >
              {{
                systemSettings.autoScanIntervalMin > 0
                  ? `已启用 · 每 ${systemSettings.autoScanIntervalMin} 分钟`
                  : '已关闭自动巡检'
              }}
            </span>
          </div>

          <div class="mt-4 flex flex-wrap gap-2">
            <button
              v-for="opt in [
                { label: '关闭自动巡检', min: 0 },
                { label: '每 15 分钟', min: 15 },
                { label: '每 30 分钟 (推荐)', min: 30 },
                { label: '每 1 小时', min: 60 },
                { label: '每 6 小时', min: 360 },
                { label: '每 12 小时', min: 720 },
              ]"
              :key="opt.min"
              type="button"
              :disabled="savingSettings"
              class="rounded-xl border px-3.5 py-2 text-xs font-medium transition disabled:opacity-50"
              :class="
                systemSettings.autoScanIntervalMin === opt.min
                  ? 'border-indigo-400 bg-indigo-500/20 text-indigo-200'
                  : 'border-canvas-border bg-canvas-elevated text-zinc-300 hover:border-zinc-600'
              "
              @click="handlePatchSystemSettings({ autoScanIntervalMin: opt.min })"
            >
              {{ opt.label }}
            </button>
          </div>

          <div class="mt-4 flex flex-wrap gap-6 text-xs text-zinc-400">
            <span>
              上次自动巡检：<strong class="text-zinc-200">{{ formatDateTime(systemSettings.lastAutoScanAt) }}</strong>
            </span>
            <span v-if="systemSettings.autoScanIntervalMin > 0">
              下次预计巡检：<strong class="text-indigo-300">{{ formatDateTime(systemSettings.nextAutoScanAt) }}</strong>
            </span>
            <span>
              本次启动已自动巡检：<strong class="text-zinc-200">{{ systemSettings.autoScanRunCount }} 次</strong>
            </span>
          </div>
        </div>

        <!-- 2. 心血元数据一键 JSON 导出/导入与自动滚动快照 -->
        <div class="rounded-2xl border border-canvas-border bg-canvas-card p-5">
          <div class="flex flex-col gap-3 lg:flex-row lg:items-center lg:justify-between">
            <div>
              <h2 class="text-sm font-semibold text-white">心血元数据 JSON 备份恢复与定时快照</h2>
              <p class="mt-1 text-xs text-zinc-400">
                以相对路径为锚点完整备份并幂等合并恢复：三级收藏、精选画册、手工改名/标签/封面/分拆 Coser、解压密码本与全套阅读播放进度。快照存放于
                <code class="rounded bg-canvas-elevated px-1.5 py-0.5 font-mono text-zinc-200">
                  {{ systemSettings.backupDir || 'CACHE_ROOT/backups' }}
                </code>
                。
              </p>
            </div>

            <div class="flex flex-wrap items-center gap-2">
              <a
                :href="buildMetadataExportUrl()"
                class="inline-flex items-center gap-1.5 rounded-xl bg-accent px-3.5 py-2 text-xs font-semibold text-white transition hover:bg-accent-hover"
              >
                <Download class="h-3.5 w-3.5" />
                导出下载 JSON
              </a>

              <input
                ref="importFileInputRef"
                type="file"
                accept=".json,application/json"
                class="hidden"
                @change="handleImportFileSelected"
              />
              <button
                type="button"
                :disabled="importingBackup"
                class="inline-flex items-center gap-1.5 rounded-xl border border-canvas-border bg-canvas-elevated px-3.5 py-2 text-xs font-medium text-zinc-200 transition hover:border-accent/60 disabled:opacity-50"
                @click="triggerImportFilePicker"
              >
                <Upload class="h-3.5 w-3.5" />
                {{ importingBackup ? '正在幂等恢复...' : '上传 JSON 恢复' }}
              </button>

              <button
                type="button"
                :disabled="creatingSnapshot"
                class="inline-flex items-center gap-1.5 rounded-xl border border-indigo-400/40 bg-indigo-500/15 px-3.5 py-2 text-xs font-semibold text-indigo-200 transition hover:bg-indigo-500 hover:text-white disabled:opacity-50"
                @click="handleCreateManualSnapshot"
              >
                <Plus class="h-3.5 w-3.5" />
                {{ creatingSnapshot ? '正在生成...' : '立即创建本地快照' }}
              </button>
            </div>
          </div>

          <!-- 自动快照策略配置行 -->
          <div class="mt-4 flex flex-wrap items-center gap-4 rounded-xl border border-canvas-border bg-canvas-elevated p-3.5 text-xs">
            <label class="inline-flex cursor-pointer items-center gap-2 font-medium text-zinc-200">
              <input
                type="checkbox"
                :checked="systemSettings.autoBackupEnabled"
                :disabled="savingSettings"
                class="rounded border-zinc-600 bg-zinc-800 text-accent focus:ring-0"
                @change="
                  handlePatchSystemSettings({
                    autoBackupEnabled: ($event.target as HTMLInputElement).checked,
                  })
                "
              />
              开启定期自动快照
            </label>

            <div class="flex items-center gap-1.5 text-zinc-400">
              <span>快照间隔：</span>
              <button
                v-for="hrs in [6, 12, 24, 72]"
                :key="hrs"
                type="button"
                :disabled="savingSettings || !systemSettings.autoBackupEnabled"
                class="rounded-lg px-2.5 py-1 font-mono transition disabled:opacity-40"
                :class="
                  systemSettings.autoBackupIntervalHours === hrs
                    ? 'bg-accent/20 text-accent font-semibold'
                    : 'bg-zinc-800/80 text-zinc-300 hover:bg-zinc-700'
                "
                @click="handlePatchSystemSettings({ autoBackupIntervalHours: hrs })"
              >
                {{ hrs }}h
              </button>
            </div>

            <div class="flex items-center gap-1.5 text-zinc-400">
              <span>保留最近自动快照：</span>
              <button
                v-for="cnt in [5, 10, 20]"
                :key="cnt"
                type="button"
                :disabled="savingSettings"
                class="rounded-lg px-2.5 py-1 font-mono transition disabled:opacity-40"
                :class="
                  systemSettings.autoBackupKeepCount === cnt
                    ? 'bg-accent/20 text-accent font-semibold'
                    : 'bg-zinc-800/80 text-zinc-300 hover:bg-zinc-700'
                "
                @click="handlePatchSystemSettings({ autoBackupKeepCount: cnt })"
              >
                {{ cnt }} 份
              </button>
            </div>
          </div>

          <!-- 本地快照历史表格 -->
          <div
            v-if="backupSnapshots.length === 0"
            class="mt-4 rounded-xl border border-canvas-border bg-canvas-elevated/50 py-8 text-center text-xs text-zinc-500"
          >
            本地快照目录尚无记录，点击右上角「立即创建本地快照」即可生成首份基线备份
          </div>
          <div v-else class="mt-4 overflow-hidden rounded-xl border border-canvas-border">
            <div class="overflow-x-auto">
              <table class="min-w-full divide-y divide-canvas-border text-left text-xs">
                <thead class="bg-canvas-elevated text-zinc-400">
                  <tr>
                    <th class="px-4 py-2.5 font-medium">快照文件名</th>
                    <th class="px-4 py-2.5 font-medium">类型</th>
                    <th class="px-4 py-2.5 font-medium">元数据覆盖摘要</th>
                    <th class="px-4 py-2.5 font-medium">大小 / 时间</th>
                    <th class="px-4 py-2.5 text-right font-medium">操作</th>
                  </tr>
                </thead>
                <tbody class="divide-y divide-canvas-border/70 text-zinc-200">
                  <tr v-for="snap in backupSnapshots" :key="snap.fileName" class="hover:bg-white/[0.02]">
                    <td class="px-4 py-2.5 font-mono text-white">{{ snap.fileName }}</td>
                    <td class="px-4 py-2.5">
                      <span
                        class="rounded px-2 py-0.5 text-[11px]"
                        :class="
                          snap.isAuto
                            ? 'bg-sky-500/15 text-sky-300'
                            : 'bg-indigo-500/15 text-indigo-300'
                        "
                      >
                        {{ snap.isAuto ? '自动滚动' : '手动/导入前' }}
                      </span>
                    </td>
                    <td class="px-4 py-2.5 text-zinc-400">
                      <span v-if="snap.summary">
                        Coser {{ snap.summary.cosers }} · 套图 {{ snap.summary.albums }} · 单媒体
                        {{ snap.summary.mediaItems }} · 画册 {{ snap.summary.playlists }} · 密码
                        {{ snap.summary.archivePasswords }}
                      </span>
                      <span v-else>-</span>
                    </td>
                    <td class="px-4 py-2.5 font-mono text-zinc-400">
                      {{ formatBytes(snap.sizeBytes) }} · {{ formatDateTime(snap.createdAt) }}
                    </td>
                    <td class="px-4 py-2.5 text-right">
                      <div class="inline-flex items-center gap-1.5">
                        <button
                          type="button"
                          :disabled="restoringSnapshotName === snap.fileName"
                          class="inline-flex items-center gap-1 rounded-lg bg-emerald-500/15 px-2.5 py-1 text-[11px] font-medium text-emerald-300 transition hover:bg-emerald-500 hover:text-white disabled:opacity-50"
                          @click="handleRestoreSnapshot(snap.fileName)"
                        >
                          <RotateCcw class="h-3 w-3" />
                          {{ restoringSnapshotName === snap.fileName ? '恢复中...' : '恢复' }}
                        </button>
                        <a
                          :href="buildSnapshotDownloadUrl(snap.fileName)"
                          class="inline-flex items-center gap-1 rounded-lg bg-canvas-elevated px-2.5 py-1 text-[11px] text-zinc-300 transition hover:bg-zinc-700 hover:text-white"
                        >
                          <Download class="h-3 w-3" />
                          下载
                        </a>
                        <button
                          type="button"
                          class="rounded-lg p-1 text-zinc-400 transition hover:bg-rose-500/20 hover:text-rose-300"
                          title="删除此快照"
                          @click="handleDeleteSnapshot(snap.fileName)"
                        >
                          <Trash2 class="h-3.5 w-3.5" />
                        </button>
                      </div>
                    </td>
                  </tr>
                </tbody>
              </table>
            </div>
          </div>
        </div>

        <!-- 3. 轻量隐私护盾（老板键遮罩 + 可选 4 位访客 PIN 门禁） -->
        <div class="grid grid-cols-1 gap-4 lg:grid-cols-2">
          <div class="rounded-2xl border border-canvas-border bg-canvas-card p-5">
            <h3 class="flex items-center gap-2 text-sm font-semibold text-white">
              <Shield class="h-4 w-4 text-emerald-400" />
              桌面/移动端老板键毛玻璃隐私护盾
            </h3>
            <p class="mt-1.5 text-xs leading-relaxed text-zinc-400">
              在任意页面或灯箱中，按键盘左上角
              <kbd class="rounded border border-zinc-700 bg-zinc-800 px-1.5 py-0.5 font-mono text-zinc-200">`</kbd>
              键、连续双击
              <kbd class="rounded border border-zinc-700 bg-zinc-800 px-1.5 py-0.5 font-mono text-zinc-200">Esc</kbd>
              或点击导航栏盾牌图标，可瞬间将画面切换为中性服务器监控面板、全屏毛玻璃防窥并自动暂停正在播放的视频。
            </p>
            <div class="mt-4">
              <button
                type="button"
                class="inline-flex items-center gap-2 rounded-xl bg-emerald-500/15 px-4 py-2 text-xs font-semibold text-emerald-300 transition hover:bg-emerald-500 hover:text-white"
                @click="uiSyncStore.activateBossShield()"
              >
                <Shield class="h-3.5 w-3.5" />
                立即体验老板键隐私护盾
              </button>
            </div>
          </div>

          <div class="rounded-2xl border border-canvas-border bg-canvas-card p-5">
            <div class="flex items-center justify-between">
              <h3 class="flex items-center gap-2 text-sm font-semibold text-white">
                <Lock class="h-4 w-4 text-amber-400" />
                可选 4 位数字访客 PIN 门禁
              </h3>
              <span
                class="rounded-full px-2.5 py-0.5 text-[11px] font-medium"
                :class="
                  systemSettings.pinEnabled
                    ? 'bg-amber-500/15 text-amber-300'
                    : 'bg-zinc-800 text-zinc-400'
                "
              >
                {{ systemSettings.pinEnabled ? '已启用门禁' : '未启用（免密直连）' }}
              </span>
            </div>

            <p class="mt-1.5 text-xs leading-relaxed text-zinc-400">
              防止家庭 Wi-Fi 访客误入内网端口。开启后新设备首次访问需输入 4 位数字 PIN 解锁，本机验证一次后通过安全 Cookie 长效免重输。
            </p>

            <form
              class="mt-4 flex flex-wrap items-center gap-2"
              @submit.prevent="handleSaveVisitorPin(true)"
            >
              <input
                v-model="newPinInput"
                type="password"
                inputmode="numeric"
                maxlength="4"
                placeholder="输入 4 位数字 PIN (如 8095)"
                class="w-52 rounded-xl border border-canvas-border bg-canvas-elevated px-3.5 py-2 font-mono text-xs text-white placeholder-zinc-500 outline-none focus:border-accent"
              />
              <button
                type="submit"
                :disabled="savingPin || newPinInput.trim().length !== 4"
                class="rounded-xl bg-accent px-3.5 py-2 text-xs font-semibold text-white transition hover:bg-accent-hover disabled:opacity-50"
              >
                {{ systemSettings.pinEnabled ? '更换 PIN 码' : '开启 PIN 门禁' }}
              </button>

              <button
                v-if="systemSettings.pinEnabled"
                type="button"
                :disabled="savingPin"
                class="rounded-xl border border-canvas-border bg-canvas-elevated px-3 py-2 text-xs text-zinc-300 transition hover:border-zinc-500 hover:text-white"
                @click="handleLockCurrentDevice"
              >
                锁定本机测试
              </button>

              <button
                v-if="systemSettings.pinEnabled"
                type="button"
                :disabled="savingPin"
                class="rounded-xl border border-rose-500/35 bg-rose-500/10 px-3 py-2 text-xs text-rose-300 transition hover:bg-rose-600 hover:text-white"
                @click="handleSaveVisitorPin(false)"
              >
                关闭门禁
              </button>
            </form>
          </div>
        </div>
      </template>
    </section>

    <!-- 面板 8：Phase 5 离线多模态 AI 视觉引擎监控与控制看板 -->
    <section v-if="activePanel === 'ai'" class="mt-4 space-y-4">
      <div
        v-if="loadingAI && !aiStatus"
        class="rounded-2xl border border-canvas-border bg-canvas-card/50 py-12 text-center text-sm text-zinc-500"
      >
        正在连接离线 AI 视觉引擎并读取向量索引进度...
      </div>

      <template v-else-if="aiStatus">
        <div class="rounded-2xl border border-canvas-border bg-canvas-card p-5">
          <div class="flex flex-wrap items-start justify-between gap-3">
            <div>
              <div class="flex flex-wrap items-center gap-2">
                <h2 class="flex items-center gap-2 text-sm font-semibold text-white">
                  <WandSparkles class="h-4 w-4 text-fuchsia-400" />
                  离线多模态 AI 视觉引擎（纯内网推理 · 零公网外传）
                </h2>
                <span
                  class="inline-flex items-center gap-1 rounded-full px-2.5 py-0.5 text-xs font-medium"
                  :class="
                    aiStatus.workerReady
                      ? 'bg-emerald-500/15 text-emerald-300'
                      : aiStatus.workerOnline
                        ? 'bg-amber-500/15 text-amber-300'
                        : 'bg-rose-500/15 text-rose-300'
                  "
                >
                  {{
                    aiStatus.workerReady
                      ? `引擎就绪 · ${aiStatus.modelName}`
                      : aiStatus.workerOnline
                        ? '模型待放置'
                        : 'Sidecar 未连接'
                  }}
                </span>
              </div>
              <p class="mt-1 text-xs text-zinc-400">
                基于本地 L1 缩略图执行 <code class="font-mono text-zinc-200">Chinese-CLIP INT8</code> 推理（零 HDD 源盘唤醒），同时支撑中文自然语言以文搜图、相似构图神图推荐与 {{ aiStatus.taxonomySize || 76 }} 项中文视觉自动打标。
              </p>
              <p v-if="!aiStatus.workerReady && aiStatus.workerMessage" class="mt-1.5 text-xs text-amber-300">
                {{ aiStatus.workerMessage }}
              </p>
              <p v-if="aiStatus.lastError" class="mt-1.5 text-xs text-rose-400">
                {{ aiStatus.lastError }}
              </p>
            </div>

            <div class="flex items-center gap-2">
              <RouterLink
                to="/albums?mode=ai"
                class="inline-flex items-center gap-1.5 rounded-xl bg-purple-600 px-3.5 py-2 text-xs font-semibold text-white transition hover:bg-purple-500"
              >
                <Sparkles class="h-3.5 w-3.5" />
                体验 AI 以文搜图
              </RouterLink>

              <button
                type="button"
                :disabled="loadingAI"
                class="inline-flex items-center gap-1.5 rounded-xl border border-canvas-border bg-canvas-elevated px-3 py-2 text-xs text-zinc-200 transition hover:border-zinc-600"
                @click="loadAIStatus"
              >
                <RefreshCw class="h-3.5 w-3.5" :class="{ 'animate-spin': loadingAI }" />
                刷新
              </button>
            </div>
          </div>

          <!-- 核心指标 4 宫格 -->
          <div class="mt-5 grid grid-cols-2 gap-3 lg:grid-cols-4">
            <div class="rounded-xl border border-canvas-border bg-canvas-elevated p-4">
              <div class="flex items-center justify-between text-xs text-zinc-400">
                <span>内存向量矩阵</span>
                <Cpu class="h-3.5 w-3.5 text-fuchsia-400" />
              </div>
              <div class="mt-1.5 text-xl font-bold text-white">
                {{ aiStatus.inMemoryVectors.toLocaleString() }}
              </div>
              <div class="mt-1 text-[11px] text-zinc-500">
                常驻 RAM {{ formatBytes(aiStatus.inMemoryBytes) }}
              </div>
            </div>

            <div class="rounded-xl border border-canvas-border bg-canvas-elevated p-4">
              <div class="text-xs text-zinc-400">Stage 1 套图语义覆盖</div>
              <div class="mt-1.5 text-xl font-bold text-fuchsia-300">
                {{ aiStatus.progress.coveredAlbums.toLocaleString() }}
                <span class="text-xs font-normal text-zinc-400">
                  / {{ aiStatus.progress.totalAlbums.toLocaleString() }} 套
                </span>
              </div>
              <div class="mt-1 text-[11px] text-zinc-500">
                已自动打标 {{ aiStatus.progress.aiTaggedAlbums.toLocaleString() }} 套作品
              </div>
            </div>

            <div class="rounded-xl border border-canvas-border bg-canvas-elevated p-4">
              <div class="text-xs text-zinc-400">Stage 2 全库单图向量</div>
              <div class="mt-1.5 text-xl font-bold text-sky-300">
                {{ aiStatus.progress.indexedMedia.toLocaleString() }}
                <span class="text-xs font-normal text-zinc-400">
                  / {{ aiStatus.progress.totalReadyMedia.toLocaleString() }}
                </span>
              </div>
              <div class="mt-1 text-[11px] text-zinc-500">
                本次运行处理 {{ aiStatus.sessionProcessed.toLocaleString() }} 张
              </div>
            </div>

            <div class="rounded-xl border border-canvas-border bg-canvas-elevated p-4">
              <div class="text-xs text-zinc-400">实时调度与吞吐速率</div>
              <div class="mt-1.5 text-xl font-bold text-emerald-300">
                {{ aiStatus.speedPerSec > 0 ? `${aiStatus.speedPerSec} 张/秒` : '待命' }}
              </div>
              <div class="mt-1 text-[11px] text-zinc-500">
                <template v-if="aiStatus.running && aiStatus.etaSeconds > 0">
                  预计剩余 {{ formatETASeconds(aiStatus.etaSeconds) }}
                </template>
                <template v-else-if="aiStatus.activeStage === 'waiting_busy'">
                  解压/扫描繁忙，自动让路中
                </template>
                <template v-else-if="aiStatus.activeStage === 'reclassifying'">
                  正在重算全库视觉标签...
                </template>
                <template v-else>
                  当前阶段：{{ aiStatus.mode === 'paused' ? '已暂停' : '空闲监听中' }}
                </template>
              </div>
            </div>
          </div>

          <!-- 双阶段可视化进度条 -->
          <div class="mt-5 space-y-3">
            <div>
              <div class="flex items-center justify-between text-xs">
                <span class="text-zinc-300">
                  <strong>Stage 1 · 代表帧优先通道</strong>（每套封面 + 5 帧均匀抽样，极速点亮全库套图搜索与 AI 标签）
                </span>
                <span class="font-mono text-fuchsia-300">{{ aiAlbumCoverPct }}%</span>
              </div>
              <div class="mt-1.5 h-2 w-full overflow-hidden rounded-full bg-zinc-800">
                <div
                  class="h-full rounded-full bg-gradient-to-r from-fuchsia-500 to-purple-400 transition-all duration-500"
                  :style="{ width: `${aiAlbumCoverPct}%` }"
                />
              </div>
            </div>

            <div>
              <div class="flex items-center justify-between text-xs">
                <span class="text-zinc-300">
                  <strong>Stage 2 · 全库单图深度向量化</strong>（覆盖每一张照片与视频封面，提升跨库细粒度搜图召回）
                </span>
                <span class="font-mono text-sky-300">{{ aiMediaCoverPct }}%</span>
              </div>
              <div class="mt-1.5 h-2 w-full overflow-hidden rounded-full bg-zinc-800">
                <div
                  class="h-full rounded-full bg-gradient-to-r from-sky-500 to-emerald-400 transition-all duration-500"
                  :style="{ width: `${aiMediaCoverPct}%` }"
                />
              </div>
            </div>
          </div>

          <!-- 索引运行模式与免推理重算控制栏 -->
          <div class="mt-5 flex flex-wrap items-center justify-between gap-3 border-t border-canvas-border pt-4">
            <div class="flex flex-wrap items-center gap-2">
              <button
                type="button"
                :disabled="controllingAI"
                class="rounded-xl border px-3.5 py-2 text-xs font-semibold transition disabled:opacity-50"
                :class="
                  aiStatus.mode === 'representatives'
                    ? 'border-fuchsia-400 bg-fuchsia-500/20 text-fuchsia-200'
                    : 'border-canvas-border bg-canvas-elevated text-zinc-300 hover:border-zinc-600'
                "
                @click="handleControlAI('start_representatives')"
              >
                代表帧优先模式 (推荐)
              </button>

              <button
                type="button"
                :disabled="controllingAI"
                class="rounded-xl border px-3.5 py-2 text-xs font-semibold transition disabled:opacity-50"
                :class="
                  aiStatus.mode === 'all'
                    ? 'border-sky-400 bg-sky-500/20 text-sky-200'
                    : 'border-canvas-border bg-canvas-elevated text-zinc-300 hover:border-zinc-600'
                "
                @click="handleControlAI('start_all')"
              >
                全量单图深度索引
              </button>

              <button
                type="button"
                :disabled="controllingAI"
                class="rounded-xl border px-3.5 py-2 text-xs font-medium transition disabled:opacity-50"
                :class="
                  aiStatus.mode === 'paused'
                    ? 'border-amber-400 bg-amber-500/20 text-amber-200'
                    : 'border-canvas-border bg-canvas-elevated text-zinc-400 hover:border-zinc-600 hover:text-zinc-200'
                "
                @click="handleControlAI('pause')"
              >
                暂停后台提取
              </button>
            </div>

            <button
              type="button"
              :disabled="controllingAI || !aiStatus.workerReady || aiStatus.inMemoryVectors === 0"
              class="inline-flex items-center gap-1.5 rounded-xl border border-purple-500/40 bg-purple-500/15 px-3.5 py-2 text-xs font-semibold text-purple-200 transition hover:bg-purple-600 hover:text-white disabled:opacity-40"
              title="无需重新运行图像神经网络，直接对已入库向量重新计算视觉标签并聚合到套图"
              @click="handleControlAI('reclassify_tags')"
            >
              <Sparkles class="h-3.5 w-3.5" />
              免推理重算全库 AI 标签
            </button>
          </div>
        </div>
      </template>
    </section>

    <!-- 面板 9：隔离的推广垃圾文件表格与一键安全清理 -->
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
          即将按顺序自动解压全部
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
