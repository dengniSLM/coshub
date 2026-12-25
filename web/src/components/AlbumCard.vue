<script setup lang="ts">
import { ref } from 'vue'
import { RouterLink } from 'vue-router'
import { Film, Image as ImageIcon } from '@lucide/vue'
import type { Album } from '@/api/client'
import { formatBytes, mediaThumbUrl } from '@/utils/format'

withDefaults(
  defineProps<{
    album: Album
    showCoser?: boolean
  }>(),
  {
    showCoser: true,
  },
)

const imgLoaded = ref(false)
const imgFailed = ref(false)
</script>

<template>
  <RouterLink
    :to="`/albums/${album.id}`"
    class="group flex flex-col overflow-hidden rounded-2xl border border-canvas-border bg-canvas-card transition-all duration-300 hover:-translate-y-0.5 hover:border-zinc-700 hover:shadow-xl hover:shadow-black/40"
  >
    <div class="relative aspect-[3/4] w-full overflow-hidden bg-zinc-900">
      <img
        v-if="album.coverMediaId && !imgFailed"
        :src="mediaThumbUrl(album.coverMediaId)"
        :alt="album.themeTitle"
        loading="lazy"
        class="h-full w-full object-cover transition-all duration-500 group-hover:scale-105"
        :class="imgLoaded ? 'opacity-100' : 'opacity-0'"
        @load="imgLoaded = true"
        @error="imgFailed = true"
      />
      <div
        v-if="!album.coverMediaId || imgFailed || !imgLoaded"
        class="absolute inset-0 flex flex-col items-center justify-center gap-2 bg-gradient-to-br from-zinc-800/80 to-zinc-950 p-4 text-center text-zinc-600"
      >
        <ImageIcon class="h-8 w-8 opacity-60" />
      </div>

      <!-- 顶部期号与媒体数量角标 -->
      <div class="absolute inset-x-2.5 top-2.5 flex items-start justify-between gap-1.5">
        <span
          v-if="album.issueCode"
          class="max-w-[55%] truncate rounded-md bg-black/70 px-2 py-0.5 font-mono text-[11px] font-medium text-zinc-200 backdrop-blur-md"
        >
          {{ album.issueCode }}
        </span>
        <span v-else />

        <div class="flex items-center gap-1">
          <span
            v-if="album.imageCount > 0"
            class="rounded-md bg-black/70 px-1.5 py-0.5 text-[11px] font-medium text-zinc-200 backdrop-blur-md"
          >
            {{ album.imageCount }}P
          </span>
          <span
            v-if="album.videoCount > 0"
            class="inline-flex items-center gap-0.5 rounded-md bg-accent/90 px-1.5 py-0.5 text-[11px] font-semibold text-white backdrop-blur-md"
          >
            <Film class="h-3 w-3" />
            {{ album.videoCount }}V
          </span>
        </div>
      </div>

      <!-- 二级合集胶囊（若有） -->
      <div v-if="album.collectionName" class="absolute bottom-2 left-2.5">
        <span
          class="rounded-md bg-black/65 px-2 py-0.5 text-[10px] text-zinc-300 backdrop-blur-md"
        >
          {{ album.collectionName }}
        </span>
      </div>
    </div>

    <div class="flex flex-1 flex-col justify-between p-3.5">
      <div>
        <h3
          class="line-clamp-2 text-sm font-medium leading-snug text-zinc-100 transition-colors group-hover:text-accent"
          :title="album.rawDirName"
        >
          {{ album.themeTitle }}
        </h3>
      </div>

      <div class="mt-2.5 flex items-center justify-between gap-2 text-xs text-zinc-400">
        <span v-if="showCoser && album.coserName" class="truncate font-medium text-zinc-300">
          {{ album.coserName }}
        </span>
        <span v-else class="truncate text-[11px] text-zinc-500">
          {{ album.declaredSpec || '' }}
        </span>
        <span class="shrink-0 text-[11px] text-zinc-500">
          {{ formatBytes(album.totalSizeBytes) }}
        </span>
      </div>
    </div>
  </RouterLink>
</template>
