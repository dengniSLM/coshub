<script setup lang="ts">
import { computed } from 'vue'
import { RouterLink } from 'vue-router'
import {
  ChevronRight,
  Folder,
  FolderOpen,
  Check,
  Minus,
  Play,
  RefreshCw,
  KeyRound,
  ExternalLink,
  AlertCircle,
  Clock,
  Eye,
} from '@lucide/vue'
import type { ActiveArchiveJob, ArchivePackage } from '@/api/client'
import type { ArchiveTreeFolder } from '@/utils/archiveTree'
import { formatBytes } from '@/utils/format'

const props = defineProps<{
  node: ArchiveTreeFolder
  expandedKeys: Set<string>
  selectedIds: Set<number>
  activeJobMap: Map<number, ActiveArchiveJob>
  queuedIdSet: Set<number>
  submitting: boolean
  showCoserLink?: boolean
}>()

const emit = defineEmits<{
  toggleExpand: [key: string]
  toggleFolderSelect: [node: ArchiveTreeFolder]
  toggleArchiveSelect: [id: number]
  extractNode: [node: ArchiveTreeFolder]
  extractSingle: [arch: ArchivePackage]
  promptPassword: [arch: ArchivePackage]
  inspectArchive: [arch: ArchivePackage]
}>()

const isExpanded = computed(() => props.expandedKeys.has(props.node.key))

const selectionState = computed<'none' | 'partial' | 'all'>(() => {
  const ids = props.node.allArchiveIds
  if (ids.length === 0) return 'none'
  let hit = 0
  for (const id of ids) {
    if (props.selectedIds.has(id)) hit++
  }
  if (hit === 0) return 'none'
  if (hit === ids.length) return 'all'
  return 'partial'
})

function isPkgActive(id: number): boolean {
  return props.activeJobMap.has(id)
}

function getPkgLayer(id: number): number {
  return props.activeJobMap.get(id)?.currentLayer ?? 1
}

function getPkgWorker(id: number): number | undefined {
  return props.activeJobMap.get(id)?.workerId
}

function isPkgQueued(arch: ArchivePackage): boolean {
  return !isPkgActive(arch.id) && (props.queuedIdSet.has(arch.id) || arch.status === 'QUEUED')
}
</script>

<template>
  <div class="select-none">
    <!-- 树节点文件夹头部卡片行 -->
    <div
      class="group flex flex-wrap items-center justify-between gap-2.5 rounded-xl border px-3 py-2.5 transition sm:flex-nowrap sm:px-3.5"
      :class="[
        node.activeCount > 0
          ? 'border-amber-500/40 bg-amber-500/[0.06]'
          : selectionState !== 'none'
            ? 'border-accent/45 bg-accent/[0.06]'
            : isExpanded
              ? 'border-canvas-border bg-canvas-card hover:border-zinc-700'
              : 'border-canvas-border/80 bg-canvas-card/70 hover:border-zinc-700 hover:bg-canvas-card',
      ]"
      @click="emit('toggleExpand', node.key)"
    >
      <!-- 左侧：三态复选框 + 展开箭头 + 文件夹图标 + 名称与聚合统计 -->
      <div class="flex min-w-0 flex-1 cursor-pointer items-center gap-2.5">
        <!-- 三态级联勾选框 -->
        <button
          type="button"
          class="flex h-4.5 w-4.5 shrink-0 items-center justify-center rounded border transition"
          :class="
            selectionState === 'all'
              ? 'border-accent bg-accent text-white'
              : selectionState === 'partial'
                ? 'border-accent bg-accent/25 text-accent'
                : 'border-zinc-600 bg-zinc-900/80 text-transparent hover:border-zinc-400'
          "
          :title="selectionState === 'all' ? '取消全选此目录' : '全选此目录下所有压缩包'"
          @click.stop="emit('toggleFolderSelect', node)"
        >
          <Check v-if="selectionState === 'all'" class="h-3 w-3 stroke-[3]" />
          <Minus v-else-if="selectionState === 'partial'" class="h-3 w-3 stroke-[3]" />
        </button>

        <!-- 展开旋转指示箭头 -->
        <ChevronRight
          class="h-4 w-4 shrink-0 text-zinc-400 transition-transform duration-200 group-hover:text-zinc-200"
          :class="{ 'rotate-90 text-zinc-200': isExpanded }"
        />

        <!-- 文件夹图标 -->
        <div
          class="flex h-8 w-8 shrink-0 items-center justify-center rounded-lg border"
          :class="
            node.activeCount > 0
              ? 'border-amber-500/30 bg-amber-500/15 text-amber-300'
              : isExpanded
                ? 'border-accent/30 bg-accent/15 text-accent'
                : 'border-zinc-700/80 bg-zinc-800/80 text-amber-400/90'
          "
        >
          <FolderOpen v-if="isExpanded" class="h-4 w-4" />
          <Folder v-else class="h-4 w-4" />
        </div>

        <!-- 节点名称、子目录数与子树容量统计 -->
        <div class="min-w-0 flex-1">
          <div class="flex flex-wrap items-center gap-2">
            <span class="truncate text-xs font-semibold text-white sm:text-sm">
              {{ node.name }}
            </span>
            <span
              v-if="node.subLabel"
              class="hidden truncate font-mono text-[11px] text-zinc-500 sm:inline"
            >
              ({{ node.subLabel }})
            </span>

            <RouterLink
              v-if="showCoserLink && node.coserId && node.depth === 0"
              :to="`/cosers/${node.coserId}`"
              class="inline-flex items-center gap-0.5 rounded-md bg-white/5 px-1.5 py-0.5 text-[10px] text-zinc-400 transition hover:bg-accent/20 hover:text-accent"
              title="前往该 Coser 主页"
              @click.stop
            >
              主页
              <ExternalLink class="h-2.5 w-2.5" />
            </RouterLink>

            <!-- 动态子任务进度聚合徽章（折叠时也可直观看见内部进度） -->
            <span
              v-if="node.activeCount > 0"
              class="inline-flex items-center gap-1 rounded-full bg-amber-500/20 px-2 py-0.5 text-[11px] font-medium text-amber-300"
            >
              <RefreshCw class="h-2.5 w-2.5 animate-spin" />
              解压中 {{ node.activeCount }}
            </span>
            <span
              v-if="node.queuedCount > 0"
              class="inline-flex items-center gap-1 rounded-full bg-sky-500/15 px-2 py-0.5 text-[11px] text-sky-300"
            >
              <Clock class="h-2.5 w-2.5" />
              排队 {{ node.queuedCount }}
            </span>
            <span
              v-if="node.issueCount > 0"
              class="inline-flex items-center gap-1 rounded-full bg-rose-500/20 px-2 py-0.5 text-[11px] font-medium text-rose-300"
            >
              <AlertCircle class="h-2.5 w-2.5" />
              异常/需密 {{ node.issueCount }}
            </span>
          </div>

          <div class="mt-0.5 flex flex-wrap items-center gap-x-2.5 gap-y-0.5 text-[11px] text-zinc-400">
            <span v-if="node.subFolders.length > 0">
              {{ node.subFolders.length }} 个子目录
            </span>
            <span>
              <strong class="font-mono text-zinc-200">{{ node.totalCount }}</strong> 个压缩包
            </span>
            <span class="font-mono text-zinc-500">
              · {{ formatBytes(node.totalBytes) }}
            </span>
          </div>
        </div>
      </div>

      <!-- 右侧：一键解压当前树节点下全部子压缩包 -->
      <div class="flex shrink-0 items-center gap-2" @click.stop>
        <button
          type="button"
          :disabled="node.extractableIds.length === 0 || submitting"
          class="inline-flex items-center gap-1.5 rounded-xl border px-3 py-1.5 text-xs font-semibold transition disabled:cursor-not-allowed disabled:opacity-45"
          :class="
            node.extractableIds.length === 0
              ? 'border-zinc-700/70 bg-zinc-800/60 text-zinc-400'
              : 'border-accent/40 bg-accent/15 text-accent hover:border-accent hover:bg-accent hover:text-white'
          "
          :title="`将『${node.name}』节点下的全部子压缩包推入后台解压队列`"
          @click="emit('extractNode', node)"
        >
          <Play class="h-3 w-3 fill-current" />
          <span v-if="node.extractableIds.length === 0">已在队列</span>
          <span v-else-if="node.extractableIds.length < node.totalCount">
            解压剩余 ({{ node.extractableIds.length }})
          </span>
          <span v-else>解压此目录 ({{ node.totalCount }})</span>
        </button>
      </div>
    </div>

    <!-- 展开后的子树内容（带树状层级竖线引导） -->
    <div
      v-if="isExpanded"
      class="ml-3.5 mt-2 space-y-2 border-l border-zinc-800 pl-3 sm:ml-5 sm:pl-4"
    >
      <!-- 1. 递归渲染下级子文件夹节点 -->
      <ArchiveTreeNode
        v-for="child in node.subFolders"
        :key="child.key"
        :node="child"
        :expanded-keys="expandedKeys"
        :selected-ids="selectedIds"
        :active-job-map="activeJobMap"
        :queued-id-set="queuedIdSet"
        :submitting="submitting"
        :show-coser-link="showCoserLink"
        @toggle-expand="emit('toggleExpand', $event)"
        @toggle-folder-select="emit('toggleFolderSelect', $event)"
        @toggle-archive-select="emit('toggleArchiveSelect', $event)"
        @extract-node="emit('extractNode', $event)"
        @extract-single="emit('extractSingle', $event)"
        @prompt-password="emit('promptPassword', $event)"
        @inspect-archive="emit('inspectArchive', $event)"
      />

      <!-- 2. 当前目录直属压缩包：现代紧凑多列卡片网格 -->
      <div
        v-if="node.directArchives.length > 0"
        class="grid grid-cols-1 gap-2 py-0.5 md:grid-cols-2 xl:grid-cols-3"
      >
        <div
          v-for="arch in node.directArchives"
          :key="arch.id"
          class="group/card flex items-center justify-between gap-2.5 rounded-xl border px-3 py-2.5 transition"
          :class="[
            isPkgActive(arch.id)
              ? 'border-amber-500/45 bg-amber-500/[0.08]'
              : selectedIds.has(arch.id)
                ? 'border-accent/55 bg-accent/[0.08]'
                : arch.status === 'NEED_PASSWORD' || arch.status === 'FAILED'
                  ? 'border-rose-500/35 bg-rose-500/[0.05]'
                  : 'border-canvas-border/90 bg-canvas-elevated/75 hover:border-zinc-700 hover:bg-canvas-elevated',
          ]"
          @click="emit('toggleArchiveSelect', arch.id)"
        >
          <div class="flex min-w-0 flex-1 cursor-pointer items-center gap-2.5">
            <!-- 单包复选框 -->
            <button
              type="button"
              class="flex h-4 w-4 shrink-0 items-center justify-center rounded border transition"
              :class="
                selectedIds.has(arch.id)
                  ? 'border-accent bg-accent text-white'
                  : 'border-zinc-600 bg-zinc-900 text-transparent group-hover/card:border-zinc-400'
              "
              @click.stop="emit('toggleArchiveSelect', arch.id)"
            >
              <Check class="h-2.5 w-2.5 stroke-[3]" />
            </button>

            <!-- 压缩包格式几何角标块 -->
            <div
              class="relative flex h-9 w-9 shrink-0 flex-col items-center justify-center rounded-lg border font-mono text-[10px] font-bold uppercase"
              :class="
                isPkgActive(arch.id)
                  ? 'border-amber-500/40 bg-amber-500/20 text-amber-200'
                  : 'border-amber-500/20 bg-amber-500/10 text-amber-300'
              "
            >
              <span>{{ arch.detectedFormat }}</span>
              <span
                v-if="arch.volumePaths && arch.volumePaths.length > 1"
                class="text-[8px] font-normal text-amber-400/90"
              >
                {{ arch.volumePaths.length }}卷
              </span>
            </div>

            <!-- 归档文件名、体积与实时状态 -->
            <div class="min-w-0 flex-1">
              <div class="truncate font-mono text-xs font-semibold text-white" :title="arch.relPath">
                {{ arch.fileName }}
              </div>
              <div class="mt-0.5 flex flex-wrap items-center gap-1.5 text-[11px]">
                <span class="font-mono text-zinc-400">{{ formatBytes(arch.totalSizeBytes) }}</span>

                <span
                  v-if="isPkgActive(arch.id)"
                  class="inline-flex items-center gap-1 font-medium text-amber-300"
                >
                  ·
                  <RefreshCw class="h-2.5 w-2.5 animate-spin" />
                  <template v-if="getPkgWorker(arch.id)">#{{ getPkgWorker(arch.id) }} </template>
                  第 {{ getPkgLayer(arch.id) }} 层剥壳中
                </span>
                <span v-else-if="isPkgQueued(arch)" class="text-sky-300">· 排队等待中</span>
                <span
                  v-else-if="arch.status === 'NEED_PASSWORD'"
                  class="font-medium text-rose-300"
                  :title="arch.errorMessage"
                >
                  · 需补充密码
                </span>
                <span
                  v-else-if="arch.status === 'FAILED'"
                  class="text-rose-300"
                  :title="arch.errorMessage"
                >
                  · 解压异常
                </span>
              </div>
            </div>
          </div>

          <!-- 单包操作按钮（免解压预览 + 解压/输密） -->
          <div class="flex shrink-0 items-center gap-1.5" @click.stop>
            <button
              type="button"
              class="rounded-lg border border-canvas-border bg-canvas-card p-1.5 text-zinc-400 transition hover:border-zinc-600 hover:text-white"
              title="免解压 1 秒预览压缩包内文件清单"
              @click="emit('inspectArchive', arch)"
            >
              <Eye class="h-3.5 w-3.5" />
            </button>

            <button
              v-if="arch.status === 'NEED_PASSWORD'"
              type="button"
              class="inline-flex items-center gap-1 rounded-lg bg-amber-500/20 px-2.5 py-1.5 text-[11px] font-semibold text-amber-300 transition hover:bg-amber-500 hover:text-zinc-950"
              @click="emit('promptPassword', arch)"
            >
              <KeyRound class="h-3 w-3" />
              输密
            </button>
            <button
              v-else
              type="button"
              :disabled="isPkgActive(arch.id) || isPkgQueued(arch) || submitting"
              class="inline-flex items-center gap-1 rounded-lg border border-canvas-border bg-canvas-card px-2.5 py-1.5 text-[11px] font-medium text-zinc-200 transition hover:border-accent hover:bg-accent hover:text-white disabled:cursor-not-allowed disabled:opacity-35"
              @click="emit('extractSingle', arch)"
            >
              <Play class="h-3 w-3" />
              解压
            </button>
          </div>
        </div>
      </div>
    </div>
  </div>
</template>

<style scoped>
.h-4\.5 {
  height: 1.125rem;
}
.w-4\.5 {
  width: 1.125rem;
}
</style>
