<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue'
import { RouterLink } from 'vue-router'
import {
  Search,
  X,
  FolderTree,
  LayoutList,
  ChevronsDownUp,
  ChevronsUpDown,
  Play,
  RefreshCw,
  KeyRound,
  Check,
  Archive,
  Eye,
  Folder,
  Film,
  Image as ImageIcon,
  FileWarning,
  Lock,
} from '@lucide/vue'
import {
  inspectArchiveContents,
  type ActiveArchiveJob,
  type ArchiveInspectResult,
  type ArchivePackage,
  type ArchiveQueueStatus,
} from '@/api/client'
import ArchiveTreeNode from '@/components/ArchiveTreeNode.vue'
import {
  buildArchiveTree,
  collectAllFolderKeys,
  type ArchiveTreeFolder,
} from '@/utils/archiveTree'
import { formatBytes } from '@/utils/format'

const props = withDefaults(
  defineProps<{
    archives: ArchivePackage[]
    queueStatus: ArchiveQueueStatus | null
    deleteSource: boolean
    submitting?: boolean
    stripTopCoserSegment?: boolean
    showCoserLink?: boolean
    emptyText?: string
  }>(),
  {
    submitting: false,
    stripTopCoserSegment: false,
    showCoserLink: true,
    emptyText: '所有归档压缩包均已解压完毕！',
  },
)

const emit = defineEmits<{
  'update:deleteSource': [val: boolean]
  extractIds: [ids: number[], label: string]
  extractAll: []
  promptPassword: [arch: ArchivePackage]
}>()

const viewMode = ref<'tree' | 'flat'>('tree')
const searchQuery = ref('')
const statusFilter = ref<'all' | 'running' | 'issue'>('all')
const flatSortBy = ref<'path' | 'size_desc' | 'size_asc'>('path')
const flatVisibleLimit = ref(80)

const expandedKeys = reactive(new Set<string>())
const selectedIds = reactive(new Set<number>())
const initializedDefaultExpand = ref(false)

// 大目录节点一键批量解压轻量确认弹窗
const confirmNodeTarget = ref<ArchiveTreeFolder | null>(null)

// 免解压 1 秒嗅探压缩包内目录清单弹窗状态
const inspectTarget = ref<ArchivePackage | null>(null)
const inspectLoading = ref(false)
const inspectError = ref('')
const inspectData = ref<ArchiveInspectResult | null>(null)
const inspectTempPwd = ref('')

async function openInspectModal(arch: ArchivePackage, overridePwd?: string) {
  inspectTarget.value = arch
  inspectLoading.value = true
  inspectError.value = ''
  if (!overridePwd) {
    inspectData.value = null
    inspectTempPwd.value = ''
  }
  try {
    inspectData.value = await inspectArchiveContents(arch.id, overridePwd)
  } catch (err) {
    inspectError.value = err instanceof Error ? err.message : '读取压缩包目录失败'
  } finally {
    inspectLoading.value = false
  }
}

function closeInspectModal() {
  inspectTarget.value = null
  inspectData.value = null
  inspectError.value = ''
}

const activeJobMap = computed(() => {
  const m = new Map<number, ActiveArchiveJob>()
  if (props.queueStatus?.activeJobs) {
    for (const j of props.queueStatus.activeJobs) {
      m.set(j.archiveId, j)
    }
  } else if (props.queueStatus?.currentJob) {
    m.set(props.queueStatus.currentJob.archiveId, props.queueStatus.currentJob)
  }
  return m
})

const queuedIdSet = computed(() => new Set<number>(props.queueStatus?.queuedArchiveIds || []))

function isPkgRunningOrQueued(arch: ArchivePackage): boolean {
  return (
    activeJobMap.value.has(arch.id) ||
    queuedIdSet.value.has(arch.id) ||
    arch.status === 'QUEUED' ||
    arch.status === 'EXTRACTING'
  )
}

function isPkgIssue(arch: ArchivePackage): boolean {
  return arch.status === 'NEED_PASSWORD' || arch.status === 'FAILED'
}

const runningTotalCount = computed(
  () => props.archives.filter((a) => isPkgRunningOrQueued(a)).length,
)
const issueTotalCount = computed(() => props.archives.filter((a) => isPkgIssue(a)).length)

const filteredArchives = computed(() => {
  const q = searchQuery.value.trim().toLowerCase()
  return props.archives.filter((a) => {
    if (statusFilter.value === 'running' && !isPkgRunningOrQueued(a)) return false
    if (statusFilter.value === 'issue' && !isPkgIssue(a)) return false
    if (!q) return true
    return (
      a.fileName.toLowerCase().includes(q) ||
      a.batchLabel.toLowerCase().includes(q) ||
      a.relPath.toLowerCase().includes(q) ||
      Boolean(a.coserName && a.coserName.toLowerCase().includes(q))
    )
  })
})

const totalArchiveBytes = computed(() =>
  props.archives.reduce((acc, item) => acc + item.totalSizeBytes, 0),
)

const treeData = computed(() =>
  buildArchiveTree(filteredArchives.value, props.queueStatus, {
    stripTopSegment: props.stripTopCoserSegment,
  }),
)

// 平铺列表排序结果
const sortedFlatArchives = computed(() => {
  const list = [...filteredArchives.value]
  if (flatSortBy.value === 'size_desc') {
    list.sort((a, b) => b.totalSizeBytes - a.totalSizeBytes)
  } else if (flatSortBy.value === 'size_asc') {
    list.sort((a, b) => a.totalSizeBytes - b.totalSizeBytes)
  }
  return list
})

const displayedFlatArchives = computed(() =>
  sortedFlatArchives.value.slice(0, flatVisibleLimit.value),
)

// 已选归档包汇总信息
const selectedSummary = computed(() => {
  let count = 0
  let bytes = 0
  const ids: number[] = []
  for (const arch of props.archives) {
    if (selectedIds.has(arch.id)) {
      count++
      bytes += arch.totalSizeBytes
      ids.push(arch.id)
    }
  }
  return { count, bytes, ids }
})

// 当源数据变化时清理已失效的选中 ID，并在首次加载时执行最舒适的智能默认展开
watch(
  () => props.archives,
  (list) => {
    const valid = new Set(list.map((a) => a.id))
    for (const id of Array.from(selectedIds)) {
      if (!valid.has(id)) selectedIds.delete(id)
    }
    if (!initializedDefaultExpand.value && list.length > 0) {
      initializedDefaultExpand.value = true
      applySmartDefaultExpand()
    }
  },
  { immediate: true },
)

// 搜索或筛选状态改变时，若输入了过滤词则自动展开所有匹配分支以便一眼看到命中结果
watch([searchQuery, statusFilter], ([q, sf]) => {
  flatVisibleLimit.value = 80
  if (q.trim() || sf !== 'all') {
    expandAllFolders()
  }
})

function applySmartDefaultExpand() {
  expandedKeys.clear()
  const roots = treeData.value.rootFolders
  if (!props.stripTopCoserSegment) {
    // 全局视图：默认展开顶层 Coser 节点以露出所有二级批次目录；若全库包数较少(<=24)则全展开
    if (props.archives.length <= 24) {
      expandAllFolders()
    } else {
      for (const r of roots) {
        expandedKeys.add(r.key)
      }
    }
  } else {
    // 单 Coser 视图：若总包数 <= 24 全展开，否则默认展开第 1 个批次节点作为预览示范
    if (props.archives.length <= 24) {
      expandAllFolders()
    } else if (roots.length > 0) {
      expandedKeys.add(roots[0].key)
    }
  }
}

function expandAllFolders() {
  for (const key of collectAllFolderKeys(treeData.value.rootFolders)) {
    expandedKeys.add(key)
  }
}

function collapseToTopLevel() {
  expandedKeys.clear()
  if (!props.stripTopCoserSegment && treeData.value.rootFolders.length <= 3) {
    for (const r of treeData.value.rootFolders) {
      expandedKeys.add(r.key)
    }
  }
}

function handleToggleExpand(key: string) {
  if (expandedKeys.has(key)) {
    expandedKeys.delete(key)
  } else {
    expandedKeys.add(key)
  }
}

function handleToggleFolderSelect(node: ArchiveTreeFolder) {
  const ids = node.allArchiveIds
  const allSelected = ids.length > 0 && ids.every((id) => selectedIds.has(id))
  if (allSelected) {
    for (const id of ids) selectedIds.delete(id)
  } else {
    for (const id of ids) selectedIds.add(id)
  }
}

function handleToggleArchiveSelect(id: number) {
  if (selectedIds.has(id)) {
    selectedIds.delete(id)
  } else {
    selectedIds.add(id)
  }
}

function toggleSelectAllFiltered(checked: boolean) {
  if (checked) {
    for (const a of filteredArchives.value) selectedIds.add(a.id)
  } else {
    for (const a of filteredArchives.value) selectedIds.delete(a.id)
  }
}

// 从树上点击某个目录节点，一键解压该节点下的所有子压缩包
function handleRequestExtractNode(node: ArchiveTreeFolder) {
  if (node.extractableIds.length === 0) return
  if (node.extractableIds.length > 12) {
    confirmNodeTarget.value = node
    return
  }
  emit('extractIds', node.extractableIds, `目录「${node.name}」`)
}

function confirmExtractLargeNode() {
  const node = confirmNodeTarget.value
  if (!node) return
  confirmNodeTarget.value = null
  emit('extractIds', node.extractableIds, `目录「${node.name}」`)
}

function handleExtractSingle(arch: ArchivePackage) {
  if (arch.status === 'NEED_PASSWORD') {
    emit('promptPassword', arch)
    return
  }
  emit('extractIds', [arch.id], arch.fileName)
}

function handleExtractSelectedBatch() {
  if (selectedSummary.value.ids.length === 0) return
  const ids = [...selectedSummary.value.ids]
  selectedIds.clear()
  emit('extractIds', ids, `已勾选的 ${ids.length} 个归档包`)
}
</script>

<template>
  <div>
    <!-- 空状态 -->
    <div
      v-if="archives.length === 0"
      class="rounded-2xl border border-canvas-border bg-canvas-card/50 py-14 text-center"
    >
      <Archive class="mx-auto h-9 w-9 text-zinc-600" />
      <p class="mt-3 text-sm font-medium text-zinc-300">{{ emptyText }}</p>
    </div>

    <template v-else>
      <!-- 顶部一体化控制栏：搜索 + 状态快筛 + 树形/平铺切换 + 展开折叠 + 批量动作 -->
      <div class="mb-4 rounded-2xl border border-canvas-border bg-canvas-card p-3.5 sm:p-4">
        <div class="flex flex-col gap-3 lg:flex-row lg:items-center lg:justify-between">
          <!-- 左区：搜索框 + 状态筛选胶囊 -->
          <div class="flex flex-wrap items-center gap-2.5">
            <div class="relative w-full sm:w-64">
              <Search
                class="pointer-events-none absolute left-3 top-1/2 h-3.5 w-3.5 -translate-y-1/2 text-zinc-400"
              />
              <input
                v-model="searchQuery"
                type="search"
                placeholder="搜目录节点、批次或文件名..."
                class="w-full rounded-xl border border-canvas-border bg-canvas-elevated py-1.5 pl-8 pr-7 text-xs text-white placeholder-zinc-500 outline-none transition focus:border-accent"
              />
              <button
                v-if="searchQuery"
                type="button"
                class="absolute right-2 top-1/2 -translate-y-1/2 rounded p-0.5 text-zinc-400 hover:text-white"
                @click="searchQuery = ''"
              >
                <X class="h-3.5 w-3.5" />
              </button>
            </div>

            <!-- 状态快筛胶囊 -->
            <div class="flex items-center gap-1 rounded-xl border border-canvas-border bg-canvas-elevated p-1 text-xs">
              <button
                type="button"
                class="rounded-lg px-2.5 py-1 font-medium transition"
                :class="
                  statusFilter === 'all'
                    ? 'bg-zinc-700 text-white'
                    : 'text-zinc-400 hover:text-zinc-200'
                "
                @click="statusFilter = 'all'"
              >
                全部 ({{ archives.length }})
              </button>
              <button
                v-if="runningTotalCount > 0 || statusFilter === 'running'"
                type="button"
                class="rounded-lg px-2.5 py-1 font-medium transition"
                :class="
                  statusFilter === 'running'
                    ? 'bg-amber-500/25 text-amber-200'
                    : 'text-amber-300/80 hover:text-amber-200'
                "
                @click="statusFilter = 'running'"
              >
                队列中 ({{ runningTotalCount }})
              </button>
              <button
                v-if="issueTotalCount > 0 || statusFilter === 'issue'"
                type="button"
                class="rounded-lg px-2.5 py-1 font-medium transition"
                :class="
                  statusFilter === 'issue'
                    ? 'bg-rose-500/25 text-rose-200'
                    : 'text-rose-300/80 hover:text-rose-200'
                "
                @click="statusFilter = 'issue'"
              >
                需补密/异常 ({{ issueTotalCount }})
              </button>
            </div>

            <span class="text-xs text-zinc-400">
              总计 <strong class="font-mono text-white">{{ formatBytes(totalArchiveBytes) }}</strong>
            </span>
          </div>

          <!-- 右区：视图模式切换 + 树展开/折叠 -->
          <div class="flex flex-wrap items-center justify-between gap-2 sm:justify-end">
            <div
              v-if="viewMode === 'tree'"
              class="flex items-center gap-1 rounded-xl border border-canvas-border bg-canvas-elevated p-1 text-xs"
            >
              <button
                type="button"
                class="inline-flex items-center gap-1 rounded-lg px-2.5 py-1 text-zinc-300 transition hover:bg-white/5 hover:text-white"
                title="展开全部目录层级"
                @click="expandAllFolders"
              >
                <ChevronsUpDown class="h-3.5 w-3.5" />
                全展开
              </button>
              <button
                type="button"
                class="inline-flex items-center gap-1 rounded-lg px-2.5 py-1 text-zinc-300 transition hover:bg-white/5 hover:text-white"
                title="收起子批次目录"
                @click="collapseToTopLevel"
              >
                <ChevronsDownUp class="h-3.5 w-3.5" />
                折叠批次
              </button>
            </div>

            <select
              v-else
              v-model="flatSortBy"
              class="rounded-xl border border-canvas-border bg-canvas-elevated px-2.5 py-1.5 text-xs text-zinc-200 outline-none focus:border-accent"
            >
              <option value="path">按目录与期号排序</option>
              <option value="size_desc">按体积从大到小</option>
              <option value="size_asc">按体积从小到大</option>
            </select>

            <!-- 树形视图 / 平铺视图切换器 -->
            <div class="flex items-center gap-1 rounded-xl border border-canvas-border bg-canvas-elevated p-1 text-xs">
              <button
                type="button"
                class="inline-flex items-center gap-1.5 rounded-lg px-2.5 py-1 font-medium transition"
                :class="
                  viewMode === 'tree'
                    ? 'bg-accent text-white shadow'
                    : 'text-zinc-400 hover:text-zinc-200'
                "
                @click="viewMode = 'tree'"
              >
                <FolderTree class="h-3.5 w-3.5" />
                树形目录
              </button>
              <button
                type="button"
                class="inline-flex items-center gap-1.5 rounded-lg px-2.5 py-1 font-medium transition"
                :class="
                  viewMode === 'flat'
                    ? 'bg-accent text-white shadow'
                    : 'text-zinc-400 hover:text-zinc-200'
                "
                @click="viewMode = 'flat'"
              >
                <LayoutList class="h-3.5 w-3.5" />
                平铺明细
              </button>
            </div>
          </div>
        </div>

        <!-- 第二行：删源包选项、跨节点已选汇总栏与全局批量解压按钮 -->
        <div
          class="mt-3 flex flex-wrap items-center justify-between gap-3 border-t border-canvas-border/80 pt-3"
        >
          <label class="inline-flex cursor-pointer items-center gap-2 text-xs text-zinc-300">
            <input
              :checked="deleteSource"
              type="checkbox"
              class="rounded border-zinc-600 bg-zinc-800 text-accent focus:ring-0"
              @change="emit('update:deleteSource', ($event.target as HTMLInputElement).checked)"
            />
            <span>解压校验成功后自动删两层源压缩包 & 剔除推广垃圾</span>
          </label>

          <div class="flex flex-wrap items-center gap-2">
            <template v-if="selectedSummary.count > 0">
              <span class="text-xs text-zinc-300">
                已选 <strong class="text-accent">{{ selectedSummary.count }}</strong> 个包（{{
                  formatBytes(selectedSummary.bytes)
                }}）
              </span>
              <button
                type="button"
                class="rounded-lg px-2 py-1 text-xs text-zinc-400 hover:bg-white/5 hover:text-white"
                @click="selectedIds.clear()"
              >
                清空选择
              </button>
              <button
                type="button"
                :disabled="submitting"
                class="inline-flex items-center gap-1.5 rounded-xl bg-accent px-3.5 py-1.5 text-xs font-semibold text-white shadow-lg shadow-accent/25 transition hover:bg-accent-hover disabled:opacity-50"
                @click="handleExtractSelectedBatch"
              >
                <Play class="h-3.5 w-3.5 fill-current" />
                解压已选 ({{ selectedSummary.count }})
              </button>
            </template>

            <button
              type="button"
              :disabled="submitting"
              class="inline-flex items-center gap-1.5 rounded-xl border border-amber-500/40 bg-amber-500/15 px-3.5 py-1.5 text-xs font-semibold text-amber-300 transition hover:bg-amber-500 hover:text-zinc-950 disabled:opacity-50"
              @click="emit('extractAll')"
            >
              <Play class="h-3.5 w-3.5" />
              全部入队解压 ({{ archives.length }})
            </button>
          </div>
        </div>
      </div>

      <!-- 筛选后无匹配提示 -->
      <div
        v-if="filteredArchives.length === 0"
        class="rounded-2xl border border-canvas-border bg-canvas-card/50 py-12 text-center text-sm text-zinc-500"
      >
        未找到符合筛选条件的归档目录或压缩包
      </div>

      <!-- 模式 A：多级树形目录结构预览（支持点击任意节点解压其全部子孙压缩包） -->
      <div v-else-if="viewMode === 'tree'" class="space-y-2.5">
        <ArchiveTreeNode
          v-for="folder in treeData.rootFolders"
          :key="folder.key"
          :node="folder"
          :expanded-keys="expandedKeys"
          :selected-ids="selectedIds"
          :active-job-map="activeJobMap"
          :queued-id-set="queuedIdSet"
          :submitting="submitting"
          :show-coser-link="showCoserLink"
          @toggle-expand="handleToggleExpand"
          @toggle-folder-select="handleToggleFolderSelect"
          @toggle-archive-select="handleToggleArchiveSelect"
          @extract-node="handleRequestExtractNode"
          @extract-single="handleExtractSingle"
          @prompt-password="emit('promptPassword', $event)"
          @inspect-archive="openInspectModal"
        />

        <!-- 顶层直属无子文件夹包裹的散落归档包（如有） -->
        <div
          v-if="treeData.rootDirectArchives.length > 0"
          class="rounded-2xl border border-canvas-border bg-canvas-card p-3.5"
        >
          <div class="mb-2.5 text-xs font-semibold text-zinc-300">
            直属归档文件 ({{ treeData.rootDirectArchives.length }})
          </div>
          <div class="grid grid-cols-1 gap-2 md:grid-cols-2 xl:grid-cols-3">
            <div
              v-for="arch in treeData.rootDirectArchives"
              :key="arch.id"
              class="flex items-center justify-between gap-2.5 rounded-xl border border-canvas-border bg-canvas-elevated px-3 py-2.5"
            >
              <div class="flex min-w-0 flex-1 items-center gap-2.5">
                <button
                  type="button"
                  class="flex h-4 w-4 shrink-0 items-center justify-center rounded border"
                  :class="
                    selectedIds.has(arch.id)
                      ? 'border-accent bg-accent text-white'
                      : 'border-zinc-600 bg-zinc-900 text-transparent'
                  "
                  @click="handleToggleArchiveSelect(arch.id)"
                >
                  <Check class="h-2.5 w-2.5 stroke-[3]" />
                </button>
                <div class="min-w-0 flex-1">
                  <div class="truncate font-mono text-xs font-semibold text-white">
                    {{ arch.fileName }}
                  </div>
                  <div class="font-mono text-[11px] text-zinc-400">
                    {{ arch.detectedFormat.toUpperCase() }} · {{ formatBytes(arch.totalSizeBytes) }}
                  </div>
                </div>
              </div>
              <button
                type="button"
                :disabled="isPkgRunningOrQueued(arch) || submitting"
                class="rounded-lg border border-canvas-border bg-canvas-card px-2.5 py-1 text-[11px] text-zinc-200 hover:border-accent hover:bg-accent hover:text-white disabled:opacity-40"
                @click="handleExtractSingle(arch)"
              >
                解压
              </button>
            </div>
          </div>
        </div>
      </div>

      <!-- 模式 B：精致化平铺可排序视图（带渐进加载） -->
      <div v-else class="overflow-hidden rounded-2xl border border-canvas-border bg-canvas-card">
        <div class="overflow-x-auto">
          <table class="min-w-full divide-y divide-canvas-border text-left text-xs">
            <thead class="bg-canvas-elevated text-zinc-400">
              <tr>
                <th class="w-10 px-4 py-3">
                  <input
                    type="checkbox"
                    :checked="
                      filteredArchives.length > 0 &&
                      filteredArchives.every((a) => selectedIds.has(a.id))
                    "
                    class="rounded border-zinc-600 bg-zinc-800 text-accent focus:ring-0"
                    @change="toggleSelectAllFiltered(($event.target as HTMLInputElement).checked)"
                  />
                </th>
                <th v-if="!stripTopCoserSegment" class="px-4 py-3 font-medium">所属 Coser</th>
                <th class="px-4 py-3 font-medium">目录路径</th>
                <th class="px-4 py-3 font-medium">归档文件名</th>
                <th class="px-4 py-3 font-medium">格式</th>
                <th class="px-4 py-3 font-medium">体积</th>
                <th class="px-4 py-3 font-medium">状态</th>
                <th class="px-4 py-3 text-right font-medium">操作</th>
              </tr>
            </thead>
            <tbody class="divide-y divide-canvas-border/70 text-zinc-200">
              <tr v-for="arch in displayedFlatArchives" :key="arch.id" class="hover:bg-white/[0.02]">
                <td class="px-4 py-3">
                  <input
                    type="checkbox"
                    :checked="selectedIds.has(arch.id)"
                    class="rounded border-zinc-600 bg-zinc-800 text-accent focus:ring-0"
                    @change="handleToggleArchiveSelect(arch.id)"
                  />
                </td>
                <td v-if="!stripTopCoserSegment" class="px-4 py-3">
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
                <td class="px-4 py-3 font-mono font-medium text-white">{{ arch.fileName }}</td>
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
                    v-if="activeJobMap.has(arch.id)"
                    class="inline-flex items-center gap-1 rounded-full bg-amber-500/20 px-2.5 py-0.5 text-[11px] font-medium text-amber-300"
                  >
                    <RefreshCw class="h-3 w-3 animate-spin" />
                    第 {{ activeJobMap.get(arch.id)?.currentLayer ?? 1 }} 层解压中
                  </span>
                  <span
                    v-else-if="queuedIdSet.has(arch.id) || arch.status === 'QUEUED'"
                    class="rounded-full bg-sky-500/15 px-2.5 py-0.5 text-[11px] text-sky-300"
                  >
                    排队中
                  </span>
                  <span
                    v-else-if="arch.status === 'NEED_PASSWORD'"
                    class="rounded-full bg-rose-500/20 px-2.5 py-0.5 text-[11px] font-medium text-rose-300"
                  >
                    密码未命中
                  </span>
                  <span
                    v-else-if="arch.status === 'FAILED'"
                    class="rounded-full bg-rose-500/20 px-2.5 py-0.5 text-[11px] text-rose-300"
                  >
                    解压异常
                  </span>
                  <span v-else class="rounded-full bg-zinc-800 px-2.5 py-0.5 text-[11px] text-zinc-400">
                    待解压
                  </span>
                </td>
                <td class="px-4 py-3 text-right">
                  <div class="inline-flex items-center justify-end gap-1.5">
                    <button
                      type="button"
                      class="rounded-lg border border-canvas-border bg-canvas-elevated p-1.5 text-zinc-400 transition hover:border-zinc-600 hover:text-white"
                      title="免解压预览包内清单"
                      @click="openInspectModal(arch)"
                    >
                      <Eye class="h-3.5 w-3.5" />
                    </button>

                    <button
                      v-if="arch.status === 'NEED_PASSWORD'"
                      type="button"
                      class="inline-flex items-center gap-1 rounded-lg bg-amber-500/20 px-2.5 py-1 text-[11px] font-semibold text-amber-300 hover:bg-amber-500 hover:text-zinc-950"
                      @click="emit('promptPassword', arch)"
                    >
                      <KeyRound class="h-3 w-3" />
                      输密重试
                    </button>
                    <button
                      v-else
                      type="button"
                      :disabled="isPkgRunningOrQueued(arch) || submitting"
                      class="inline-flex items-center gap-1 rounded-lg border border-canvas-border bg-canvas-elevated px-2.5 py-1 text-[11px] font-medium text-zinc-200 hover:border-accent hover:bg-accent hover:text-white disabled:opacity-40"
                      @click="handleExtractSingle(arch)"
                    >
                      <Play class="h-3 w-3" />
                      解压
                    </button>
                  </div>
                </td>
              </tr>
            </tbody>
          </table>
        </div>

        <div
          v-if="flatVisibleLimit < sortedFlatArchives.length"
          class="border-t border-canvas-border bg-canvas-elevated/50 py-3 text-center"
        >
          <button
            type="button"
            class="rounded-xl border border-canvas-border bg-canvas-card px-4 py-1.5 text-xs font-medium text-zinc-300 hover:border-zinc-600 hover:text-white"
            @click="flatVisibleLimit += 100"
          >
            加载更多 ({{ displayedFlatArchives.length }} / {{ sortedFlatArchives.length }})
          </button>
        </div>
      </div>

      <!-- 大目录节点一键批量解压确认弹窗 -->
      <div
        v-if="confirmNodeTarget"
        class="fixed inset-0 z-50 flex items-center justify-center bg-black/75 p-4 backdrop-blur-sm"
        @click.self="confirmNodeTarget = null"
      >
        <div class="w-full max-w-md rounded-2xl border border-canvas-border bg-canvas-card p-6 shadow-2xl">
          <h3 class="text-base font-semibold text-white">
            解压目录节点「{{ confirmNodeTarget.name }}」？
          </h3>
          <p class="mt-2.5 text-xs leading-relaxed text-zinc-400">
            即将把该目录节点下的全部
            <strong class="text-white">{{ confirmNodeTarget.extractableIds.length }}</strong>
            个待解压子压缩包（总体积
            <strong class="text-zinc-200">{{ formatBytes(confirmNodeTarget.totalBytes) }}</strong>
            ）推入后台解压池。
          </p>
          <p class="mt-2 text-xs text-zinc-500">
            后台同时最多进行 <strong class="text-zinc-300">3</strong> 个解压任务；若 NAS 剩余空间低于
            <strong class="text-zinc-300">10%</strong>，将在正在进行的任务完成后自动停止队列。
          </p>

          <div class="mt-6 flex justify-end gap-2.5">
            <button
              type="button"
              class="rounded-xl border border-canvas-border px-4 py-2 text-xs text-zinc-300 hover:border-zinc-600"
              @click="confirmNodeTarget = null"
            >
              取消
            </button>
            <button
              type="button"
              class="rounded-xl bg-accent px-4 py-2 text-xs font-semibold text-white hover:bg-accent-hover"
              @click="confirmExtractLargeNode"
            >
              确认解压此节点 ({{ confirmNodeTarget.extractableIds.length }})
            </button>
          </div>
        </div>
      </div>

      <!-- 免解压 1 秒嗅探压缩包内目录清单弹窗 -->
      <div
        v-if="inspectTarget"
        class="fixed inset-0 z-50 flex items-center justify-center bg-black/75 p-4 backdrop-blur-sm"
        @click.self="closeInspectModal"
      >
        <div
          class="flex max-h-[82vh] w-full max-w-2xl flex-col overflow-hidden rounded-2xl border border-canvas-border bg-canvas-card shadow-2xl"
        >
          <div class="flex items-start justify-between gap-3 border-b border-canvas-border px-5 py-4">
            <div class="min-w-0 flex-1">
              <div class="flex items-center gap-2">
                <span class="rounded bg-amber-500/15 px-2 py-0.5 font-mono text-[11px] font-bold uppercase text-amber-300">
                  {{ inspectTarget.detectedFormat }}
                </span>
                <h3 class="truncate font-mono text-sm font-semibold text-white sm:text-base">
                  {{ inspectTarget.fileName }}
                </h3>
              </div>
              <p class="mt-1 truncate font-mono text-xs text-zinc-400">
                {{ inspectTarget.relPath }} ({{ formatBytes(inspectTarget.totalSizeBytes) }})
              </p>
            </div>

            <button
              type="button"
              class="rounded-lg p-1.5 text-zinc-400 hover:bg-white/10 hover:text-white"
              @click="closeInspectModal"
            >
              <X class="h-4 w-4" />
            </button>
          </div>

          <div class="flex-1 overflow-y-auto p-5 text-xs">
            <div v-if="inspectLoading" class="py-12 text-center text-zinc-400">
              <RefreshCw class="mx-auto mb-2 h-5 w-5 animate-spin text-accent" />
              正在免解压读取归档目录头...
            </div>

            <div
              v-else-if="inspectError"
              class="rounded-xl border border-rose-500/35 bg-rose-500/10 p-4 text-rose-300"
            >
              {{ inspectError }}
            </div>

            <template v-else-if="inspectData">
              <!-- 文件名头已加密且密码本尚未命中：直接弹窗内输入密码重试预览 -->
              <div
                v-if="inspectData.unlockRequired"
                class="rounded-xl border border-amber-500/35 bg-amber-500/10 p-4"
              >
                <div class="flex items-center gap-2 font-semibold text-amber-200">
                  <Lock class="h-4 w-4 text-amber-300" />
                  <span>该归档开启了文件名头加密，当前密码本未命中</span>
                </div>
                <p class="mt-1 text-zinc-300">
                  输入密码即可立即解密查看包内真实目录清单：
                </p>
                <div class="mt-3 flex gap-2">
                  <input
                    v-model="inspectTempPwd"
                    type="text"
                    placeholder="输入密码试探..."
                    class="flex-1 rounded-xl border border-canvas-border bg-canvas-elevated px-3 py-2 text-xs text-white outline-none focus:border-accent"
                    @keydown.enter="openInspectModal(inspectTarget, inspectTempPwd)"
                  />
                  <button
                    type="button"
                    :disabled="!inspectTempPwd.trim()"
                    class="rounded-xl bg-accent px-4 py-2 font-semibold text-white disabled:opacity-50"
                    @click="openInspectModal(inspectTarget, inspectTempPwd)"
                  >
                    解密预览
                  </button>
                </div>
              </div>

              <template v-else>
                <!-- 包内结构诊断摘要 -->
                <div class="mb-4 flex flex-wrap items-center gap-2">
                  <span class="rounded-lg bg-canvas-elevated px-2.5 py-1 text-zinc-200">
                    共 <strong class="text-white">{{ inspectData.totalFiles }}</strong> 个文件 · 解压后
                    <strong class="font-mono text-white">{{ formatBytes(inspectData.unpackedBytes) }}</strong>
                  </span>
                  <span
                    v-if="inspectData.mediaCount > 0"
                    class="rounded-lg bg-emerald-500/15 px-2.5 py-1 font-medium text-emerald-300"
                  >
                    直属媒体 {{ inspectData.mediaCount }} 项
                  </span>
                  <span
                    v-if="inspectData.nestedArchiveCount > 0"
                    class="rounded-lg bg-amber-500/20 px-2.5 py-1 font-medium text-amber-300"
                  >
                    内含 {{ inspectData.nestedArchiveCount }} 个第 2 层嵌套压缩包（自动双层剥壳）
                  </span>
                  <span
                    v-if="inspectData.junkCount > 0"
                    class="rounded-lg bg-rose-500/15 px-2.5 py-1 text-rose-300"
                  >
                    含 {{ inspectData.junkCount }} 个广告垃圾（解压时自动剔除）
                  </span>
                  <span
                    v-if="inspectData.contentEncrypted"
                    class="inline-flex items-center gap-1 rounded-lg bg-zinc-800 px-2.5 py-1 text-zinc-300"
                  >
                    <Lock class="h-3 w-3 text-amber-300" />
                    加密归档
                  </span>
                </div>

                <!-- 文件清单表格 -->
                <div class="overflow-hidden rounded-xl border border-canvas-border bg-canvas-elevated">
                  <div class="divide-y divide-canvas-border/60">
                    <div
                      v-for="(ent, eIdx) in inspectData.entries"
                      :key="`${eIdx}-${ent.path}`"
                      class="flex items-center justify-between gap-3 px-3.5 py-2"
                    >
                      <div class="flex min-w-0 flex-1 items-center gap-2">
                        <Folder v-if="ent.category === 'folder'" class="h-3.5 w-3.5 shrink-0 text-amber-400" />
                        <ImageIcon v-else-if="ent.category === 'image'" class="h-3.5 w-3.5 shrink-0 text-sky-400" />
                        <Film v-else-if="ent.category === 'video'" class="h-3.5 w-3.5 shrink-0 text-emerald-400" />
                        <Archive v-else-if="ent.category === 'archive'" class="h-3.5 w-3.5 shrink-0 text-amber-300" />
                        <FileWarning v-else-if="ent.category === 'junk'" class="h-3.5 w-3.5 shrink-0 text-rose-400" />
                        <span
                          class="truncate font-mono"
                          :class="
                            ent.category === 'junk'
                              ? 'text-rose-300/80 line-through'
                              : ent.category === 'archive'
                                ? 'font-semibold text-amber-200'
                                : 'text-zinc-200'
                          "
                          :title="ent.path"
                        >
                          {{ ent.path }}
                        </span>
                      </div>
                      <span v-if="!ent.isDir" class="shrink-0 font-mono text-[11px] text-zinc-400">
                        {{ formatBytes(ent.sizeBytes) }}
                      </span>
                    </div>
                  </div>
                </div>

                <p v-if="inspectData.entriesTruncated" class="mt-2 text-center text-[11px] text-zinc-500">
                  仅展示前 {{ inspectData.entries.length }} 条目录项（共 {{ inspectData.totalFiles }} 个文件）
                </p>
              </template>
            </template>
          </div>

          <div class="flex items-center justify-end gap-2.5 border-t border-canvas-border px-5 py-3.5">
            <button
              type="button"
              class="rounded-xl border border-canvas-border px-4 py-2 text-xs text-zinc-300 hover:border-zinc-600"
              @click="closeInspectModal"
            >
              关闭
            </button>
            <button
              type="button"
              :disabled="isPkgRunningOrQueued(inspectTarget) || submitting"
              class="inline-flex items-center gap-1.5 rounded-xl bg-accent px-4 py-2 text-xs font-semibold text-white hover:bg-accent-hover disabled:opacity-45"
              @click="
                handleExtractSingle(inspectTarget);
                closeInspectModal()
              "
            >
              <Play class="h-3.5 w-3.5" />
              <span>立即入队解压</span>
            </button>
          </div>
        </div>
      </div>
    </template>
  </div>
</template>
