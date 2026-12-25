<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { RouterLink } from 'vue-router'
import { Archive, Film, Heart, Image as ImageIcon } from '@lucide/vue'
import type { Coser } from '@/api/client'
import { formatBytes, mediaThumbUrl } from '@/utils/format'
import { useUiSyncStore } from '@/stores/uiSync'

const props = defineProps<{
  coser: Coser
}>()

const uiSyncStore = useUiSyncStore()

const viewCoser = computed<Coser>(() => {
  const patch = uiSyncStore.coserPatches[props.coser.id]
  return patch ? { ...props.coser, ...patch } : props.coser
})

const imgLoaded = ref(false)
const imgFailed = ref(false)

watch(
  () => viewCoser.value.avatarMediaId,
  () => {
    imgLoaded.value = false
    imgFailed.value = false
  },
)
</script>

<template>
  <RouterLink
    :to="`/cosers/${viewCoser.id}`"
    class="group relative flex flex-col overflow-hidden rounded-2xl border border-canvas-border bg-canvas-card transition-all duration-300 hover:-translate-y-0.5 hover:border-zinc-700 hover:shadow-xl hover:shadow-black/40"
  >
    <div class="relative aspect-[3/4] w-full overflow-hidden bg-zinc-900">
      <img
        v-if="viewCoser.avatarMediaId && !imgFailed"
        :src="mediaThumbUrl(viewCoser.avatarMediaId)"
        :alt="viewCoser.name"
        loading="lazy"
        class="h-full w-full object-cover transition-all duration-500 group-hover:scale-105"
        :class="imgLoaded ? 'opacity-100' : 'opacity-0'"
        @load="imgLoaded = true"
        @error="imgFailed = true"
      />
      <div
        v-if="!viewCoser.avatarMediaId || imgFailed || !imgLoaded"
        class="absolute inset-0 flex items-center justify-center bg-gradient-to-br from-zinc-800 via-zinc-900 to-black text-4xl font-bold text-zinc-600"
      >
        {{ viewCoser.name.slice(0, 1) }}
      </div>

      <!-- 顶部徽标层 -->
      <div class="absolute inset-x-2.5 top-2.5 flex items-start justify-between gap-1.5">
        <div class="flex items-center gap-1">
          <span
            v-if="viewCoser.isFavorite"
            class="inline-flex h-5 w-5 items-center justify-center rounded-md bg-rose-500/90 text-white shadow-sm backdrop-blur-md"
            title="已收藏 Coser"
          >
            <Heart class="h-3 w-3 fill-current" />
          </span>
          <span
            v-if="viewCoser.codePrefix"
            class="rounded-md bg-black/65 px-2 py-0.5 font-mono text-[11px] font-medium text-zinc-200 backdrop-blur-md"
          >
            #{{ viewCoser.codePrefix }}
          </span>
        </div>

        <span
          v-if="viewCoser.archiveCount > 0"
          class="inline-flex items-center gap-1 rounded-md bg-amber-500/85 px-2 py-0.5 text-[11px] font-medium text-zinc-950 backdrop-blur-md"
          title="存在待解压归档压缩包"
        >
          <Archive class="h-3 w-3" />
          {{ viewCoser.archiveCount }}
        </span>
      </div>

      <!-- 底部渐变遮罩与姓名信息 -->
      <div
        class="absolute inset-x-0 bottom-0 bg-gradient-to-t from-black/95 via-black/70 to-transparent p-3.5 pt-12"
      >
        <h3 class="truncate text-base font-semibold text-white group-hover:text-accent">
          {{ viewCoser.name }}
        </h3>
        <p v-if="viewCoser.aliases.length > 0" class="mt-0.5 truncate text-xs text-zinc-400">
          {{ viewCoser.aliases.join(' / ') }}
        </p>

        <div class="mt-2 flex flex-wrap items-center gap-x-2.5 gap-y-1 text-[11px] text-zinc-300">
          <span class="font-medium text-white">{{ viewCoser.albumCount }} 套</span>
          <span class="inline-flex items-center gap-1 text-zinc-400">
            <ImageIcon class="h-3 w-3" />
            {{ viewCoser.imageCount.toLocaleString() }}
          </span>
          <span v-if="viewCoser.videoCount > 0" class="inline-flex items-center gap-1 text-emerald-400">
            <Film class="h-3 w-3" />
            {{ viewCoser.videoCount }}
          </span>
          <span class="ml-auto text-[10px] text-zinc-500">
            {{ formatBytes(viewCoser.totalSizeBytes) }}
          </span>
        </div>
      </div>
    </div>
  </RouterLink>
</template>
