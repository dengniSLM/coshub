<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { RouterLink } from 'vue-router'
import { Check, Film, Heart, Image as ImageIcon } from '@lucide/vue'
import type { Album } from '@/api/client'
import { formatBytes, mediaThumbUrl } from '@/utils/format'
import { useUiSyncStore } from '@/stores/uiSync'

const props = withDefaults(
  defineProps<{
    album: Album
    showCoser?: boolean
  }>(),
  {
    showCoser: true,
  },
)

const uiSyncStore = useUiSyncStore()

// 合并详情页产生的增量变更（阅读进度、收藏红心、标题期号、新封面），确保 KeepAlive 返回零闪烁同步
const viewAlbum = computed<Album>(() => {
  const patch = uiSyncStore.albumPatches[props.album.id]
  return patch ? { ...props.album, ...patch } : props.album
})

const imgLoaded = ref(false)
const imgFailed = ref(false)

watch(
  () => viewAlbum.value.coverMediaId,
  () => {
    imgLoaded.value = false
    imgFailed.value = false
  },
)

const totalMediaCount = computed(() =>
  Math.max(1, viewAlbum.value.imageCount + viewAlbum.value.videoCount),
)
const readProgressPct = computed(() => {
  if (viewAlbum.value.readStatus === 2) return 100
  if (viewAlbum.value.readStatus === 1) {
    return Math.min(
      98,
      Math.max(
        5,
        Math.round(((viewAlbum.value.lastReadIndex + 1) / totalMediaCount.value) * 100),
      ),
    )
  }
  return 0
})
</script>

<template>
  <RouterLink
    :to="`/albums/${viewAlbum.id}`"
    class="group flex flex-col overflow-hidden rounded-2xl border border-canvas-border bg-canvas-card transition-all duration-300 hover:-translate-y-0.5 hover:border-zinc-700 hover:shadow-xl hover:shadow-black/40"
  >
    <div class="relative aspect-[3/4] w-full overflow-hidden bg-zinc-900">
      <img
        v-if="viewAlbum.coverMediaId && !imgFailed"
        :src="mediaThumbUrl(viewAlbum.coverMediaId)"
        :alt="viewAlbum.themeTitle"
        loading="lazy"
        class="h-full w-full object-cover transition-all duration-500 group-hover:scale-105"
        :class="imgLoaded ? 'opacity-100' : 'opacity-0'"
        @load="imgLoaded = true"
        @error="imgFailed = true"
      />
      <div
        v-if="!viewAlbum.coverMediaId || imgFailed || !imgLoaded"
        class="absolute inset-0 flex flex-col items-center justify-center gap-2 bg-gradient-to-br from-zinc-800/80 to-zinc-950 p-4 text-center text-zinc-600"
      >
        <ImageIcon class="h-8 w-8 opacity-60" />
      </div>

      <!-- 顶部期号、收藏红心与媒体数量角标 -->
      <div class="absolute inset-x-2.5 top-2.5 flex items-start justify-between gap-1.5">
        <div class="flex min-w-0 items-center gap-1">
          <span
            v-if="viewAlbum.isFavorite"
            class="inline-flex h-5 w-5 shrink-0 items-center justify-center rounded-md bg-rose-500/90 text-white shadow-sm backdrop-blur-md"
            title="已收藏套图"
          >
            <Heart class="h-3 w-3 fill-current" />
          </span>
          <span
            v-if="viewAlbum.issueCode"
            class="truncate rounded-md bg-black/70 px-2 py-0.5 font-mono text-[11px] font-medium text-zinc-200 backdrop-blur-md"
          >
            {{ viewAlbum.issueCode }}
          </span>
        </div>

        <div class="flex shrink-0 items-center gap-1">
          <span
            v-if="viewAlbum.imageCount > 0"
            class="rounded-md bg-black/70 px-1.5 py-0.5 text-[11px] font-medium text-zinc-200 backdrop-blur-md"
          >
            {{ viewAlbum.imageCount }}P
          </span>
          <span
            v-if="viewAlbum.videoCount > 0"
            class="inline-flex items-center gap-0.5 rounded-md bg-accent/90 px-1.5 py-0.5 text-[11px] font-semibold text-white backdrop-blur-md"
          >
            <Film class="h-3 w-3" />
            {{ viewAlbum.videoCount }}V
          </span>
        </div>
      </div>

      <!-- 底部二级分类与阅读状态角标 -->
      <div class="absolute inset-x-2.5 bottom-2.5 flex items-center justify-between gap-1.5">
        <span
          v-if="viewAlbum.collectionName"
          class="truncate rounded-md bg-black/65 px-2 py-0.5 text-[10px] text-zinc-300 backdrop-blur-md"
        >
          {{ viewAlbum.collectionName }}
        </span>
        <span v-else />

        <span
          v-if="viewAlbum.readStatus === 2"
          class="inline-flex shrink-0 items-center gap-0.5 rounded-md bg-emerald-500/85 px-1.5 py-0.5 text-[10px] font-semibold text-zinc-950 backdrop-blur-md"
        >
          <Check class="h-2.5 w-2.5" />
          已读
        </span>
        <span
          v-else-if="viewAlbum.readStatus === 1"
          class="shrink-0 rounded-md bg-black/75 px-1.5 py-0.5 font-mono text-[10px] text-accent backdrop-blur-md"
        >
          {{ viewAlbum.lastReadIndex + 1 }}/{{ totalMediaCount }}
        </span>
      </div>

      <!-- 阅读中底部细进度条 -->
      <div v-if="viewAlbum.readStatus === 1" class="absolute inset-x-0 bottom-0 h-1 bg-black/60">
        <div class="h-full bg-accent transition-all" :style="{ width: `${readProgressPct}%` }" />
      </div>
    </div>

    <div class="flex flex-1 flex-col justify-between p-3.5">
      <div>
        <h3
          class="line-clamp-2 text-sm font-medium leading-snug text-zinc-100 transition-colors group-hover:text-accent"
          :title="viewAlbum.rawDirName"
        >
          {{ viewAlbum.themeTitle }}
        </h3>
      </div>

      <div class="mt-2.5 flex items-center justify-between gap-2 text-xs text-zinc-400">
        <span v-if="showCoser && viewAlbum.coserName" class="truncate font-medium text-zinc-300">
          {{ viewAlbum.coserName }}
        </span>
        <span v-else class="truncate text-[11px] text-zinc-500">
          {{ viewAlbum.declaredSpec || '' }}
        </span>
        <span class="shrink-0 text-[11px] text-zinc-500">
          {{ formatBytes(viewAlbum.totalSizeBytes) }}
        </span>
      </div>
    </div>
  </RouterLink>
</template>
