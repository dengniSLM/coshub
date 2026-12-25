<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { Search, X, Heart } from '@lucide/vue'
import { fetchCosers, type Coser } from '@/api/client'
import CoserCard from '@/components/CoserCard.vue'
import MobileFloatingNav from '@/components/MobileFloatingNav.vue'
import { useUiSyncStore } from '@/stores/uiSync'

defineOptions({
  name: 'CosersView',
})

const uiSyncStore = useUiSyncStore()

const cosers = ref<Coser[]>([])
const loading = ref(true)
const query = ref('')
const sortBy = ref('code')
const favoriteOnly = ref(false)

const sortOptions = [
  { label: '编号顺序', value: 'code' },
  { label: '作品最多', value: 'albums' },
  { label: '图片最多', value: 'images' },
  { label: '容量最大', value: 'size' },
  { label: '名称排序', value: 'name' },
]

let debounceTimer: ReturnType<typeof setTimeout> | null = null

async function loadCosers() {
  loading.value = true
  try {
    const res = await fetchCosers({
      q: query.value.trim() || undefined,
      sort: sortBy.value,
      favoriteOnly: favoriteOnly.value,
    })
    cosers.value = res.items
    uiSyncStore.clearFreshCoserPatches(res.items)
  } finally {
    loading.value = false
  }
}

watch([sortBy, favoriteOnly], () => {
  loadCosers()
})

watch(query, () => {
  if (debounceTimer) clearTimeout(debounceTimer)
  debounceTimer = setTimeout(() => {
    loadCosers()
  }, 200)
})

onMounted(() => {
  loadCosers()
})

onBeforeUnmount(() => {
  if (debounceTimer) clearTimeout(debounceTimer)
})
</script>

<template>
  <div class="mx-auto max-w-7xl px-4 py-6 sm:px-6 lg:px-8">
    <div class="flex flex-col gap-4 md:flex-row md:items-end md:justify-between">
      <div>
        <h1 class="text-2xl font-bold tracking-tight text-white sm:text-3xl">Coser 馆</h1>
        <p class="mt-1 text-xs text-zinc-400 sm:text-sm">
          共展示 <span class="font-semibold text-zinc-200">{{ cosers.length }}</span> 位 Coser / 摄影厂牌
        </p>
      </div>

      <div class="flex flex-col gap-3 sm:flex-row sm:flex-wrap sm:items-center">
        <div class="relative w-full sm:w-60">
          <Search class="pointer-events-none absolute left-3 top-1/2 h-4 w-4 -translate-y-1/2 text-zinc-400" />
          <input
            v-model="query"
            type="search"
            placeholder="搜姓名、括号别名或编号..."
            class="w-full rounded-xl border border-canvas-border bg-canvas-card py-2 pl-9 pr-8 text-sm text-white placeholder-zinc-500 outline-none transition focus:border-accent"
          />
          <button
            v-if="query"
            type="button"
            class="absolute right-2 top-1/2 -translate-y-1/2 p-1 text-zinc-400 hover:text-white"
            @click="query = ''"
          >
            <X class="h-3.5 w-3.5" />
          </button>
        </div>

        <button
          type="button"
          class="inline-flex items-center justify-center gap-1.5 rounded-xl border px-3 py-2 text-xs font-medium transition"
          :class="
            favoriteOnly
              ? 'border-rose-500/50 bg-rose-500/15 text-rose-400'
              : 'border-canvas-border bg-canvas-card text-zinc-300 hover:border-zinc-600'
          "
          @click="favoriteOnly = !favoriteOnly"
        >
          <Heart class="h-3.5 w-3.5" :class="{ 'fill-current': favoriteOnly }" />
          仅看收藏
        </button>

        <div class="flex items-center gap-1 overflow-x-auto rounded-xl border border-canvas-border bg-canvas-card p-1">
          <button
            v-for="opt in sortOptions"
            :key="opt.value"
            type="button"
            class="shrink-0 rounded-lg px-2.5 py-1.5 text-xs font-medium transition"
            :class="
              sortBy === opt.value
                ? 'bg-accent text-white'
                : 'text-zinc-400 hover:text-zinc-200'
            "
            @click="sortBy = opt.value"
          >
            {{ opt.label }}
          </button>
        </div>
      </div>
    </div>

    <div v-if="loading" class="py-16 text-center text-sm text-zinc-500">正在加载 Coser 列表...</div>

    <div
      v-else-if="cosers.length === 0"
      class="mt-10 rounded-2xl border border-canvas-border bg-canvas-card/50 py-16 text-center text-sm text-zinc-500"
    >
      暂无匹配的 Coser 记录
    </div>

    <div
      v-else
      class="mt-6 grid grid-cols-2 gap-3 sm:grid-cols-3 md:grid-cols-4 lg:grid-cols-5 xl:grid-cols-6 sm:gap-4"
    >
      <CoserCard v-for="item in cosers" :key="item.id" :coser="item" />
    </div>

    <MobileFloatingNav :show-back="false" :has-bottom-tab="true" :threshold="480" />
  </div>
</template>
