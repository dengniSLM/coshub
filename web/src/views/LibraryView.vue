<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { RouterLink } from 'vue-router'
import { RefreshCw, Archive, FileWarning, CheckCircle2, AlertCircle } from '@lucide/vue'
import {
  fetchArchives,
  fetchJunkFiles,
  fetchLibraryStatus,
  triggerLibraryScan,
  type ArchivePackage,
  type JunkFile,
  type LibraryStatusResponse,
} from '@/api/client'
import { formatBytes } from '@/utils/format'

const statusResp = ref<LibraryStatusResponse | null>(null)
const archives = ref<ArchivePackage[]>([])
const junkFiles = ref<JunkFile[]>([])
const activePanel = ref<'archives' | 'junks'>('archives')
const triggering = ref(false)

let pollTimer: ReturnType<typeof setInterval> | null = null

const thumbProgressPct = computed(() => {
  if (!statusResp.value) return 100
  const ready = statusResp.value.thumbReadyCount
  const pending = statusResp.value.thumbPendingCount
  const total = ready + pending
  if (total === 0) return 100
  return Math.round((ready / total) * 100)
})

async function refreshStatus() {
  const res = await fetchLibraryStatus()
  const wasRunning = statusResp.value?.scan.running
  statusResp.value = res
  // 扫描刚完成时自动刷新下方归档与垃圾列表
  if (wasRunning && !res.scan.running) {
    await Promise.all([loadArchives(), loadJunks()])
  }
}

async function loadArchives() {
  const res = await fetchArchives()
  archives.value = res.items
}

async function loadJunks() {
  const res = await fetchJunkFiles()
  junkFiles.value = res.items
}

async function startScan(mode: 'incremental' | 'full') {
  triggering.value = true
  try {
    await triggerLibraryScan(mode)
    await refreshStatus()
  } finally {
    triggering.value = false
  }
}

onMounted(async () => {
  await Promise.all([refreshStatus(), loadArchives(), loadJunks()])
  pollTimer = setInterval(() => {
    if (
      statusResp.value?.scan.running ||
      (statusResp.value && statusResp.value.thumbPendingCount > 0)
    ) {
      refreshStatus()
    }
  }, 2000)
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
          目录扫描控制台、后台 WebP 缩略图队列监控及未解压双层压缩包清单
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

    <!-- 扫描引擎与缩略图队列实时状态卡 -->
    <section
      v-if="statusResp"
      class="mt-6 grid grid-cols-1 gap-4 lg:grid-cols-2"
    >
      <!-- 左卡：目录扫描状态 -->
      <div class="rounded-2xl border border-canvas-border bg-canvas-card p-5">
        <div class="flex items-center justify-between">
          <span class="text-sm font-semibold text-white">目录扫描引擎</span>
          <span
            v-if="statusResp.scan.running"
            class="inline-flex items-center gap-1.5 rounded-full bg-accent/15 px-2.5 py-0.5 text-xs font-medium text-accent"
          >
            <RefreshCw class="h-3 w-3 animate-spin" />
            正在执行 ({{ statusResp.scan.mode === 'full' ? '全量' : '增量' }})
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

        <div class="mt-4 grid grid-cols-3 gap-3 text-center">
          <div class="rounded-xl bg-canvas-elevated p-2.5">
            <div class="text-lg font-bold text-white">{{ statusResp.scan.cosersFound }}</div>
            <div class="text-[11px] text-zinc-400">发现 Coser</div>
          </div>
          <div class="rounded-xl bg-canvas-elevated p-2.5">
            <div class="text-lg font-bold text-white">
              {{ statusResp.scan.albumsSynced + statusResp.scan.albumsSkippedIncremental }}
            </div>
            <div class="text-[11px] text-zinc-400">
              扫描套图 (跳过 {{ statusResp.scan.albumsSkippedIncremental }})
            </div>
          </div>
          <div class="rounded-xl bg-canvas-elevated p-2.5">
            <div class="text-lg font-bold text-white">
              {{ statusResp.scan.mediaSynced.toLocaleString() }}
            </div>
            <div class="text-[11px] text-zinc-400">本次同步媒体</div>
          </div>
        </div>
      </div>

      <!-- 右卡：libvips 缩略图后台生成队列 -->
      <div class="rounded-2xl border border-canvas-border bg-canvas-card p-5">
        <div class="flex items-center justify-between">
          <span class="text-sm font-semibold text-white">WebP 缩略图生成队列</span>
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
            排队待生成:
            <strong class="text-amber-400">{{ statusResp.thumbPendingCount.toLocaleString() }}</strong>
          </span>
        </div>
        <p class="mt-2 text-[11px] text-zinc-500">
          套图封面优先处理；浏览尚未排到的套图时将自动按需插队秒生缩略图。
        </p>
      </div>
    </section>

    <!-- 底部清单切换 Tab -->
    <div class="mt-8 flex items-center gap-2 border-b border-canvas-border">
      <button
        type="button"
        class="inline-flex items-center gap-2 border-b-2 px-4 py-3 text-sm font-medium transition"
        :class="
          activePanel === 'archives'
            ? 'border-amber-400 text-amber-400'
            : 'border-transparent text-zinc-400 hover:text-zinc-200'
        "
        @click="activePanel = 'archives'"
      >
        <Archive class="h-4 w-4" />
        全库未解压归档 ({{ archives.length }})
      </button>

      <button
        type="button"
        class="inline-flex items-center gap-2 border-b-2 px-4 py-3 text-sm font-medium transition"
        :class="
          activePanel === 'junks'
            ? 'border-rose-400 text-rose-400'
            : 'border-transparent text-zinc-400 hover:text-zinc-200'
        "
        @click="activePanel = 'junks'"
      >
        <FileWarning class="h-4 w-4" />
        隔离的推广广告文件 ({{ junkFiles.length }})
      </button>
    </div>

    <!-- 未解压归档表格 -->
    <section v-if="activePanel === 'archives'" class="mt-4">
      <div
        v-if="archives.length === 0"
        class="rounded-2xl border border-canvas-border bg-canvas-card/50 py-12 text-center text-sm text-zinc-500"
      >
        暂无识别到的未解压归档包
      </div>
      <div v-else class="overflow-hidden rounded-2xl border border-canvas-border bg-canvas-card">
        <div class="overflow-x-auto">
          <table class="min-w-full divide-y divide-canvas-border text-left text-xs">
            <thead class="bg-canvas-elevated text-zinc-400">
              <tr>
                <th class="px-4 py-3 font-medium">所属 Coser</th>
                <th class="px-4 py-3 font-medium">批次目录</th>
                <th class="px-4 py-3 font-medium">文件名</th>
                <th class="px-4 py-3 font-medium">格式</th>
                <th class="px-4 py-3 font-medium">大小</th>
              </tr>
            </thead>
            <tbody class="divide-y divide-canvas-border/70 text-zinc-200">
              <tr v-for="arch in archives" :key="arch.id" class="hover:bg-white/[0.02]">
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
              </tr>
            </tbody>
          </table>
        </div>
      </div>
    </section>

    <!-- 隔离的推广垃圾文件表格 -->
    <section v-if="activePanel === 'junks'" class="mt-4">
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
                <th class="px-4 py-3 font-medium">文件名</th>
                <th class="px-4 py-3 font-medium">相对路径</th>
                <th class="px-4 py-3 font-medium">命中规则</th>
                <th class="px-4 py-3 font-medium">大小</th>
              </tr>
            </thead>
            <tbody class="divide-y divide-canvas-border/70 text-zinc-300">
              <tr v-for="jf in junkFiles" :key="jf.id" class="hover:bg-white/[0.02]">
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
  </div>
</template>
