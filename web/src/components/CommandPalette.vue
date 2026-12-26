<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import {
  Search,
  X,
  Dices,
  Sparkles,
  Heart,
  HardDrive,
  ArrowRight,
  Clock,
  Film,
  Image as ImageIcon,
  Shield,
} from '@lucide/vue'
import {
  fetchGlobalSearch,
  fetchRandomAlbum,
  type GlobalSearchResponse,
  type ThemeChip,
} from '@/api/client'
import { mediaThumbUrl } from '@/utils/format'
import { useUiSyncStore } from '@/stores/uiSync'

const RECENT_SEARCH_KEY = 'coshub:recentSearches'
const MAX_RECENT_SEARCHES = 8

const router = useRouter()
const uiSyncStore = useUiSyncStore()

const inputRef = ref<HTMLInputElement | null>(null)
const listContainerRef = ref<HTMLElement | null>(null)

const query = ref('')
const searching = ref(false)
const searchResult = ref<GlobalSearchResponse | null>(null)
const activeIdx = ref(0)
const rollingBlindBox = ref(false)
const recentSearches = ref<string[]>(loadRecentSearches())

let debounceTimer: ReturnType<typeof setTimeout> | null = null

function loadRecentSearches(): string[] {
  if (typeof window === 'undefined') return []
  try {
    const raw = window.localStorage.getItem(RECENT_SEARCH_KEY)
    if (!raw) return []
    const parsed = JSON.parse(raw)
    if (Array.isArray(parsed)) {
      return parsed.filter((x): x is string => typeof x === 'string' && x.trim().length > 0)
    }
  } catch {
    // ignore invalid json
  }
  return []
}

function saveRecentSearch(term: string) {
  const trimmed = term.trim()
  if (!trimmed) return
  const next = [trimmed, ...recentSearches.value.filter((x) => x !== trimmed)].slice(
    0,
    MAX_RECENT_SEARCHES,
  )
  recentSearches.value = next
  if (typeof window !== 'undefined') {
    try {
      window.localStorage.setItem(RECENT_SEARCH_KEY, JSON.stringify(next))
    } catch {
      // ignore storage error
    }
  }
}

function removeRecentSearch(term: string) {
  recentSearches.value = recentSearches.value.filter((x) => x !== term)
  if (typeof window !== 'undefined') {
    try {
      window.localStorage.setItem(RECENT_SEARCH_KEY, JSON.stringify(recentSearches.value))
    } catch {
      // ignore storage error
    }
  }
}

function clearAllRecentSearches() {
  recentSearches.value = []
  if (typeof window !== 'undefined') {
    try {
      window.localStorage.removeItem(RECENT_SEARCH_KEY)
    } catch {
      // ignore storage error
    }
  }
}

const recommendedChips = computed<ThemeChip[]>(() => {
  const cache = uiSyncStore.themesCache
  if (!cache) return []
  return [...cache.customTags.slice(0, 8), ...cache.autoThemes.slice(0, 12)].slice(0, 16)
})

interface NavigableAction {
  key: string
  run: () => void
}

const quickActions = [
  {
    key: 'quick-random-unread',
    label: '随机抽一套未看作品',
    hint: '盲盒推荐',
    icon: Dices,
    accentClass: 'text-accent',
    run: () => triggerRandomJump(true),
  },
  {
    key: 'quick-random-all',
    label: '全库随机盲盒抽一套',
    hint: '手气不错',
    icon: Sparkles,
    accentClass: 'text-amber-400',
    run: () => triggerRandomJump(false),
  },
  {
    key: 'quick-ai-search',
    label: '开启离线 AI 自然语言以文搜图',
    hint: 'Chinese-CLIP',
    icon: Sparkles,
    accentClass: 'text-purple-400',
    run: () => navigateTo('/albums?mode=ai'),
  },
  {
    key: 'quick-videos',
    label: '前往全库视频馆',
    hint: '连续刷片',
    icon: Film,
    accentClass: 'text-emerald-400',
    run: () => navigateTo('/videos'),
  },
  {
    key: 'quick-favorites',
    label: '前往单张精选神图墙',
    hint: '专题画册',
    icon: Heart,
    accentClass: 'text-rose-400',
    run: () => navigateTo('/favorites'),
  },
  {
    key: 'quick-library',
    label: '前往归档解压与维护中心',
    hint: '队列/治理',
    icon: HardDrive,
    accentClass: 'text-sky-400',
    run: () => navigateTo('/library'),
  },
  {
    key: 'quick-boss-shield',
    label: '开启老板键毛玻璃隐私护盾',
    hint: '快捷键 `',
    icon: Shield,
    accentClass: 'text-emerald-400',
    run: () => {
      uiSyncStore.closeCommandPalette()
      uiSyncStore.activateBossShield()
    },
  },
]

// 构建当前面板中所有可通过键盘上下键选中的扁平动作序列
const navigableList = computed<NavigableAction[]>(() => {
  const trimmed = query.value.trim()
  const out: NavigableAction[] = []

  if (!trimmed) {
    for (const qa of quickActions) {
      out.push({ key: qa.key, run: qa.run })
    }
    for (const term of recentSearches.value) {
      out.push({
        key: `recent-${term}`,
        run: () => jumpToThemeSearch(term),
      })
    }
    return out
  }

  const res = searchResult.value
  if (res) {
    if (res.themes && res.themes.length > 0) {
      for (const chip of res.themes.slice(0, 8)) {
        out.push({
          key: `theme-${chip.kind}-${chip.name}`,
          run: () => jumpToThemeSearch(chip.name),
        })
      }
    }
    for (const c of res.cosers.slice(0, 6)) {
      out.push({
        key: `coser-${c.id}`,
        run: () => {
          saveRecentSearch(trimmed)
          navigateTo(`/cosers/${c.id}`)
        },
      })
    }
    for (const alb of res.albums.slice(0, 8)) {
      out.push({
        key: `album-${alb.id}`,
        run: () => {
          saveRecentSearch(trimmed)
          navigateTo(`/albums/${alb.id}`)
        },
      })
    }
  }

  out.push({
    key: 'ai-semantic-search',
    run: () => jumpToAISemanticSearch(trimmed),
  })

  out.push({
    key: 'search-all-albums',
    run: () => jumpToThemeSearch(trimmed),
  })

  return out
})

function optionIndexOf(key: string): number {
  return navigableList.value.findIndex((item) => item.key === key)
}

function isKeyActive(key: string): boolean {
  const idx = optionIndexOf(key)
  return idx >= 0 && idx === activeIdx.value
}

function closePalette() {
  uiSyncStore.closeCommandPalette()
}

function navigateTo(path: string) {
  closePalette()
  router.push(path)
}

function jumpToThemeSearch(term: string) {
  const trimmed = term.trim()
  if (!trimmed) return
  saveRecentSearch(trimmed)
  closePalette()
  router.push({ path: '/albums', query: { q: trimmed } })
}

function jumpToAISemanticSearch(term: string) {
  const trimmed = term.trim()
  if (!trimmed) return
  saveRecentSearch(trimmed)
  closePalette()
  router.push({ path: '/albums', query: { mode: 'ai', q: trimmed } })
}

async function triggerRandomJump(unreadOnly: boolean) {
  if (rollingBlindBox.value) return
  rollingBlindBox.value = true
  try {
    let alb
    try {
      alb = await fetchRandomAlbum({ unreadOnly })
    } catch {
      alb = await fetchRandomAlbum({ unreadOnly: false })
    }
    if (alb && alb.id) {
      navigateTo(`/albums/${alb.id}`)
    }
  } finally {
    rollingBlindBox.value = false
  }
}

function scrollActiveIntoView() {
  nextTick(() => {
    const container = listContainerRef.value
    if (!container) return
    const activeEl = container.querySelector<HTMLElement>('[data-cmd-active="true"]')
    activeEl?.scrollIntoView({ block: 'nearest' })
  })
}

function handlePanelKeyDown(e: KeyboardEvent) {
  const total = navigableList.value.length
  if (e.key === 'Escape') {
    e.preventDefault()
    closePalette()
    return
  }
  if (e.key === 'ArrowDown') {
    if (total === 0) return
    e.preventDefault()
    activeIdx.value = (activeIdx.value + 1) % total
    scrollActiveIntoView()
    return
  }
  if (e.key === 'ArrowUp') {
    if (total === 0) return
    e.preventDefault()
    activeIdx.value = (activeIdx.value - 1 + total) % total
    scrollActiveIntoView()
    return
  }
  if (e.key === 'Enter') {
    e.preventDefault()
    const target = navigableList.value[activeIdx.value]
    if (target) {
      target.run()
    } else if (query.value.trim()) {
      jumpToThemeSearch(query.value.trim())
    }
  }
}

function isEditableElement(el: EventTarget | null): boolean {
  if (!(el instanceof HTMLElement)) return false
  const tag = el.tagName
  if (tag === 'INPUT' || tag === 'TEXTAREA' || tag === 'SELECT') return true
  return el.isContentEditable
}

function onGlobalKeyDown(e: KeyboardEvent) {
  // Cmd/Ctrl + K 全站任意时刻打开或收起命令面板
  if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 'k') {
    e.preventDefault()
    if (uiSyncStore.commandPaletteOpen) {
      closePalette()
    } else {
      uiSyncStore.openCommandPalette()
    }
    return
  }

  // 非输入态且未处于全屏灯箱/条漫阅读器时，按 '/' 快速唤起搜索面板
  if (
    !uiSyncStore.commandPaletteOpen &&
    e.key === '/' &&
    !e.metaKey &&
    !e.ctrlKey &&
    !e.altKey &&
    !isEditableElement(e.target) &&
    document.body.style.overflow !== 'hidden'
  ) {
    e.preventDefault()
    uiSyncStore.openCommandPalette()
  }
}

watch(
  () => uiSyncStore.commandPaletteOpen,
  (open) => {
    if (open) {
      activeIdx.value = 0
      uiSyncStore.ensureThemesLoaded().catch(() => {})
      nextTick(() => {
        inputRef.value?.focus()
        inputRef.value?.select()
      })
    }
  },
)

watch(query, (q) => {
  activeIdx.value = 0
  if (debounceTimer) clearTimeout(debounceTimer)
  const trimmed = q.trim()
  if (!trimmed) {
    searchResult.value = null
    searching.value = false
    return
  }
  searching.value = true
  debounceTimer = setTimeout(async () => {
    try {
      searchResult.value = await fetchGlobalSearch(trimmed)
      activeIdx.value = 0
    } finally {
      searching.value = false
    }
  }, 160)
})

onMounted(() => {
  window.addEventListener('keydown', onGlobalKeyDown)
})

onBeforeUnmount(() => {
  window.removeEventListener('keydown', onGlobalKeyDown)
  if (debounceTimer) clearTimeout(debounceTimer)
})
</script>

<template>
  <Teleport to="body">
    <div
      v-if="uiSyncStore.commandPaletteOpen"
      class="fixed inset-0 z-[60] flex items-start justify-center bg-black/75 px-3 pt-[8vh] backdrop-blur-sm sm:px-4 sm:pt-[12vh]"
      @click.self="closePalette"
      @keydown="handlePanelKeyDown"
    >
      <div
        class="flex max-h-[78vh] w-full max-w-2xl flex-col overflow-hidden rounded-2xl border border-canvas-border bg-canvas-elevated shadow-2xl shadow-black/70"
      >
        <!-- 顶部即时搜索输入框 -->
        <div class="flex items-center gap-3 border-b border-canvas-border px-4 py-3">
          <Search class="h-4 w-4 shrink-0 text-accent" />
          <input
            ref="inputRef"
            v-model="query"
            type="text"
            placeholder="搜主题、角色、#标签、Coser 别名或期号..."
            class="min-w-0 flex-1 bg-transparent text-sm text-white placeholder-zinc-500 outline-none sm:text-base"
          />
          <button
            v-if="query"
            type="button"
            class="rounded-lg p-1 text-zinc-400 hover:bg-white/10 hover:text-white"
            title="清空输入"
            @click="query = ''"
          >
            <X class="h-4 w-4" />
          </button>
          <button
            type="button"
            class="rounded-lg border border-canvas-border bg-canvas-card px-2 py-1 text-[11px] font-medium text-zinc-400 hover:text-white"
            @click="closePalette"
          >
            ESC
          </button>
        </div>

        <!-- 主列表滚动区 -->
        <div ref="listContainerRef" class="flex-1 overflow-y-auto p-3 sm:p-4">
          <!-- 状态 A：未输入关键词时的快捷面板（快捷动作 + 最近搜索 + 热门主题胶囊） -->
          <template v-if="!query.trim()">
            <div>
              <div class="mb-2 px-1 text-[11px] font-semibold uppercase tracking-wider text-zinc-500">
                快捷动作
              </div>
              <div class="grid grid-cols-1 gap-1.5 sm:grid-cols-2">
                <button
                  v-for="qa in quickActions"
                  :key="qa.key"
                  type="button"
                  :data-cmd-active="isKeyActive(qa.key)"
                  class="flex items-center justify-between gap-2 rounded-xl border px-3 py-2.5 text-left text-xs transition"
                  :class="
                    isKeyActive(qa.key)
                      ? 'border-accent bg-accent/15 text-white'
                      : 'border-canvas-border bg-canvas-card text-zinc-200 hover:border-zinc-600'
                  "
                  @mouseenter="activeIdx = optionIndexOf(qa.key)"
                  @click="qa.run()"
                >
                  <span class="inline-flex items-center gap-2 font-medium">
                    <component :is="qa.icon" class="h-4 w-4 shrink-0" :class="qa.accentClass" />
                    <span>{{ qa.label }}</span>
                  </span>
                  <span class="text-[11px] text-zinc-500">{{ qa.hint }}</span>
                </button>
              </div>
            </div>

            <!-- 最近搜索历史 -->
            <div v-if="recentSearches.length > 0" class="mt-5">
              <div class="mb-2 flex items-center justify-between px-1">
                <span class="text-[11px] font-semibold uppercase tracking-wider text-zinc-500">
                  最近搜索
                </span>
                <button
                  type="button"
                  class="text-[11px] text-zinc-500 hover:text-zinc-300"
                  @click="clearAllRecentSearches"
                >
                  清空
                </button>
              </div>
              <div class="space-y-1">
                <div
                  v-for="term in recentSearches"
                  :key="term"
                  :data-cmd-active="isKeyActive(`recent-${term}`)"
                  class="flex items-center justify-between rounded-xl px-3 py-2 text-xs transition"
                  :class="
                    isKeyActive(`recent-${term}`)
                      ? 'bg-accent/15 text-white'
                      : 'text-zinc-300 hover:bg-white/5'
                  "
                  @mouseenter="activeIdx = optionIndexOf(`recent-${term}`)"
                >
                  <button
                    type="button"
                    class="flex min-w-0 flex-1 items-center gap-2.5 text-left"
                    @click="jumpToThemeSearch(term)"
                  >
                    <Clock class="h-3.5 w-3.5 shrink-0 text-zinc-500" />
                    <span class="truncate">{{ term }}</span>
                  </button>
                  <button
                    type="button"
                    class="ml-2 rounded p-1 text-zinc-500 hover:bg-white/10 hover:text-zinc-200"
                    title="移除此记录"
                    @click.stop="removeRecentSearch(term)"
                  >
                    <X class="h-3 w-3" />
                  </button>
                </div>
              </div>
            </div>

            <!-- 热门标签与高频主题直达 -->
            <div v-if="recommendedChips.length > 0" class="mt-5">
              <div class="mb-2 px-1 text-[11px] font-semibold uppercase tracking-wider text-zinc-500">
                热门标签与高频主题
              </div>
              <div class="flex flex-wrap gap-1.5">
                <button
                  v-for="chip in recommendedChips"
                  :key="`${chip.kind}-${chip.name}`"
                  type="button"
                  class="inline-flex items-center gap-1 rounded-full border px-2.5 py-1 text-xs transition"
                  :class="
                    chip.kind === 'tag'
                      ? 'border-accent/40 bg-accent/10 text-accent hover:bg-accent hover:text-white'
                      : 'border-canvas-border bg-canvas-card text-zinc-300 hover:border-accent/60 hover:text-white'
                  "
                  @click="jumpToThemeSearch(chip.name)"
                >
                  <span>{{ chip.kind === 'tag' ? `#${chip.name}` : chip.name }}</span>
                  <span class="font-mono text-[10px] opacity-70">{{ chip.albumCount }}</span>
                </button>
              </div>
            </div>
          </template>

          <!-- 状态 B：实时关键词检索结果 -->
          <template v-else>
            <div v-if="searching && !searchResult" class="py-10 text-center text-xs text-zinc-500">
              正在全库检索「{{ query.trim() }}」...
            </div>

            <div v-else-if="searchResult" class="space-y-5">
              <!-- 匹配的主题与标签胶囊 -->
              <div v-if="searchResult.themes && searchResult.themes.length > 0">
                <div class="mb-2 px-1 text-[11px] font-semibold text-zinc-500">
                  匹配的标签与专题
                </div>
                <div class="flex flex-wrap gap-1.5">
                  <button
                    v-for="chip in searchResult.themes.slice(0, 8)"
                    :key="`hit-${chip.kind}-${chip.name}`"
                    type="button"
                    :data-cmd-active="isKeyActive(`theme-${chip.kind}-${chip.name}`)"
                    class="inline-flex items-center gap-1.5 rounded-xl border px-3 py-1.5 text-xs font-medium transition"
                    :class="
                      isKeyActive(`theme-${chip.kind}-${chip.name}`)
                        ? 'border-accent bg-accent text-white'
                        : 'border-canvas-border bg-canvas-card text-zinc-200 hover:border-accent/60'
                    "
                    @mouseenter="activeIdx = optionIndexOf(`theme-${chip.kind}-${chip.name}`)"
                    @click="jumpToThemeSearch(chip.name)"
                  >
                    <span>{{ chip.kind === 'tag' ? `#${chip.name}` : chip.name }}</span>
                    <span class="rounded bg-black/30 px-1.5 py-0.5 font-mono text-[10px]">
                      {{ chip.albumCount }} 套
                    </span>
                  </button>
                </div>
              </div>

              <!-- 匹配的 Coser -->
              <div v-if="searchResult.cosers.length > 0">
                <div class="mb-2 px-1 text-[11px] font-semibold text-zinc-500">
                  匹配的 Coser ({{ searchResult.cosers.length }})
                </div>
                <div class="grid grid-cols-1 gap-1.5 sm:grid-cols-2">
                  <button
                    v-for="c in searchResult.cosers.slice(0, 6)"
                    :key="c.id"
                    type="button"
                    :data-cmd-active="isKeyActive(`coser-${c.id}`)"
                    class="flex items-center gap-2.5 rounded-xl border px-3 py-2 text-left transition"
                    :class="
                      isKeyActive(`coser-${c.id}`)
                        ? 'border-accent bg-accent/15 text-white'
                        : 'border-canvas-border bg-canvas-card text-zinc-200 hover:border-zinc-600'
                    "
                    @mouseenter="activeIdx = optionIndexOf(`coser-${c.id}`)"
                    @click="
                      saveRecentSearch(query.trim());
                      navigateTo(`/cosers/${c.id}`)
                    "
                  >
                    <img
                      v-if="c.avatarMediaId"
                      :src="mediaThumbUrl(c.avatarMediaId)"
                      :alt="c.name"
                      class="h-9 w-9 shrink-0 rounded-lg object-cover"
                    />
                    <div
                      v-else
                      class="flex h-9 w-9 shrink-0 items-center justify-center rounded-lg bg-zinc-800 text-xs font-bold text-zinc-400"
                    >
                      {{ c.name.slice(0, 1) }}
                    </div>
                    <div class="min-w-0 flex-1">
                      <div class="truncate text-xs font-semibold text-white">{{ c.name }}</div>
                      <div class="truncate text-[11px] text-zinc-400">
                        {{ c.albumCount }} 套 · {{ c.imageCount.toLocaleString() }}P
                      </div>
                    </div>
                  </button>
                </div>
              </div>

              <!-- 匹配的作品套图 -->
              <div v-if="searchResult.albums.length > 0">
                <div class="mb-2 px-1 text-[11px] font-semibold text-zinc-500">
                  匹配的作品套图（共 {{ searchResult.totalAlbums }} 套）
                </div>
                <div class="space-y-1">
                  <button
                    v-for="alb in searchResult.albums.slice(0, 8)"
                    :key="alb.id"
                    type="button"
                    :data-cmd-active="isKeyActive(`album-${alb.id}`)"
                    class="flex w-full items-center gap-3 rounded-xl px-2.5 py-2 text-left transition"
                    :class="
                      isKeyActive(`album-${alb.id}`)
                        ? 'bg-accent/20 text-white'
                        : 'text-zinc-200 hover:bg-white/5'
                    "
                    @mouseenter="activeIdx = optionIndexOf(`album-${alb.id}`)"
                    @click="
                      saveRecentSearch(query.trim());
                      navigateTo(`/albums/${alb.id}`)
                    "
                  >
                    <img
                      v-if="alb.coverMediaId"
                      :src="mediaThumbUrl(alb.coverMediaId)"
                      :alt="alb.themeTitle"
                      class="h-11 w-8 shrink-0 rounded-md bg-zinc-900 object-cover"
                    />
                    <div
                      v-else
                      class="flex h-11 w-8 shrink-0 items-center justify-center rounded-md bg-zinc-800 text-zinc-500"
                    >
                      <ImageIcon class="h-4 w-4" />
                    </div>

                    <div class="min-w-0 flex-1">
                      <div class="flex items-center gap-1.5">
                        <span
                          v-if="alb.issueCode"
                          class="shrink-0 rounded bg-zinc-800 px-1.5 py-0.5 font-mono text-[10px] text-zinc-300"
                        >
                          {{ alb.issueCode }}
                        </span>
                        <span class="truncate text-xs font-medium text-white">
                          {{ alb.themeTitle }}
                        </span>
                      </div>
                      <div class="mt-0.5 flex items-center gap-2 text-[11px] text-zinc-400">
                        <span class="truncate">{{ alb.coserName }}</span>
                        <span>· {{ alb.imageCount }}P</span>
                        <span v-if="alb.videoCount > 0" class="inline-flex items-center gap-0.5 text-emerald-400">
                          <Film class="h-3 w-3" />
                          {{ alb.videoCount }}V
                        </span>
                      </div>
                    </div>
                  </button>
                </div>
              </div>

              <!-- 底部 AI 视觉语义搜图 + 关键词检索双入口 -->
              <button
                type="button"
                :data-cmd-active="isKeyActive('ai-semantic-search')"
                class="flex w-full items-center justify-between rounded-xl border px-3.5 py-2.5 text-xs font-semibold transition"
                :class="
                  isKeyActive('ai-semantic-search')
                    ? 'border-purple-400 bg-purple-600 text-white'
                    : 'border-purple-500/35 bg-purple-500/10 text-purple-300 hover:border-purple-400'
                "
                @mouseenter="activeIdx = optionIndexOf('ai-semantic-search')"
                @click="jumpToAISemanticSearch(query.trim())"
              >
                <span class="inline-flex items-center gap-1.5">
                  <Sparkles class="h-3.5 w-3.5 shrink-0" />
                  <span>使用离线 AI 视觉语义搜图：「{{ query.trim() }}」</span>
                </span>
                <ArrowRight class="h-4 w-4 shrink-0" />
              </button>

              <button
                type="button"
                :data-cmd-active="isKeyActive('search-all-albums')"
                class="flex w-full items-center justify-between rounded-xl border px-3.5 py-2.5 text-xs font-medium transition"
                :class="
                  isKeyActive('search-all-albums')
                    ? 'border-accent bg-accent text-white'
                    : 'border-canvas-border bg-canvas-card text-accent hover:border-accent/60'
                "
                @mouseenter="activeIdx = optionIndexOf('search-all-albums')"
                @click="jumpToThemeSearch(query.trim())"
              >
                <span>
                  在作品库按关键词检索「{{ query.trim() }}」{{
                    searchResult.totalAlbums > 0 ? `全部 ${searchResult.totalAlbums} 套作品` : ''
                  }}
                </span>
                <ArrowRight class="h-4 w-4 shrink-0" />
              </button>
            </div>
          </template>
        </div>

        <!-- 底部快捷键提示条（仅桌面端展示） -->
        <div
          class="hidden items-center justify-between border-t border-canvas-border bg-canvas/60 px-4 py-2 text-[11px] text-zinc-500 sm:flex"
        >
          <div class="flex items-center gap-3">
            <span><kbd class="rounded bg-zinc-800 px-1.5 py-0.5 text-zinc-300">↑↓</kbd> 选择</span>
            <span><kbd class="rounded bg-zinc-800 px-1.5 py-0.5 text-zinc-300">Enter</kbd> 直达</span>
            <span><kbd class="rounded bg-zinc-800 px-1.5 py-0.5 text-zinc-300">Esc</kbd> 关闭</span>
          </div>
          <span>全站快捷键 <kbd class="rounded bg-zinc-800 px-1.5 py-0.5 text-zinc-300">⌘K</kbd> 或 <kbd class="rounded bg-zinc-800 px-1.5 py-0.5 text-zinc-300">/</kbd></span>
        </div>
      </div>
    </div>
  </Teleport>
</template>
