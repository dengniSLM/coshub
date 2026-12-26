<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { RouterLink, RouterView, useRoute, useRouter } from 'vue-router'
import {
  ArrowLeft,
  Compass,
  Users,
  Images,
  Film,
  Heart,
  HardDrive,
  Activity,
  Search,
  Shield,
} from '@lucide/vue'
import { fetchAuthStatus, fetchHealth, type HealthStatus } from '@/api/client'
import CommandPalette from '@/components/CommandPalette.vue'
import PrivacyShieldOverlay from '@/components/PrivacyShieldOverlay.vue'
import { smartBack, useUiSyncStore } from '@/stores/uiSync'

const route = useRoute()
const router = useRouter()
const uiSyncStore = useUiSyncStore()

const health = ref<HealthStatus | null>(null)
const healthError = ref(false)
const authEpoch = ref(0)

const KEEP_ALIVE_VIEWS = [
  'ExploreView',
  'CosersView',
  'CoserDetailView',
  'AlbumsView',
  'VideosView',
  'FavoritesView',
]

const navItems = [
  { name: '探索', mobileName: '探索', to: '/', matchPrefix: '/', exact: true, icon: Compass },
  { name: 'Coser 馆', mobileName: 'Coser', to: '/cosers', matchPrefix: '/cosers', exact: false, icon: Users },
  { name: '作品库', mobileName: '作品', to: '/albums', matchPrefix: '/albums', exact: false, icon: Images },
  { name: '视频馆', mobileName: '视频', to: '/videos', matchPrefix: '/videos', exact: false, icon: Film },
  { name: '精选收藏', mobileName: '收藏', to: '/favorites', matchPrefix: '/favorites', exact: false, icon: Heart },
  { name: '维护中心', mobileName: '维护', to: '/library', matchPrefix: '/library', exact: false, icon: HardDrive },
]

// 二级详情页（图集详情与 Coser 个人主页）：移动端隐藏底部全局 Tab 栏，顶栏切换为常驻返回栏
const isDetailRoute = computed(
  () => route.name === 'album-detail' || route.name === 'coser-detail',
)

const isPrivacyMasked = computed(
  () => uiSyncStore.pinLocked || uiSyncStore.bossShieldActive,
)

function isNavActive(item: (typeof navItems)[number]): boolean {
  if (item.exact) return route.path === item.to
  return route.path === item.matchPrefix || route.path.startsWith(`${item.matchPrefix}/`)
}

function handleMobileHeaderBack() {
  const defaultFallback = route.name === 'coser-detail' ? '/cosers' : '/albums'
  smartBack(router, uiSyncStore.detailFallbackPath || defaultFallback)
}

function scrollPageTop() {
  window.scrollTo({ top: 0, behavior: 'smooth' })
}

function handleBottomTabClick(item: (typeof navItems)[number]) {
  if (route.path === item.to) {
    scrollPageTop()
  }
}

function handlePinLockedEvent() {
  uiSyncStore.setPinStatus(true, false)
}

function handlePinUnlocked() {
  // 解锁成功后递增 authEpoch，使当前视图干净重新挂载拉取数据
  authEpoch.value++
}

onMounted(async () => {
  window.addEventListener('coshub:pin-locked', handlePinLockedEvent)
  try {
    const [h, auth] = await Promise.all([
      fetchHealth(),
      fetchAuthStatus().catch(() => ({ pinEnabled: false, unlocked: true })),
    ])
    health.value = h
    uiSyncStore.setPinStatus(auth.pinEnabled, auth.unlocked)
  } catch {
    healthError.value = true
  }
})

onBeforeUnmount(() => {
  window.removeEventListener('coshub:pin-locked', handlePinLockedEvent)
})
</script>

<template>
  <div class="flex min-h-screen flex-col bg-canvas text-zinc-100 md:flex-row">
    <!-- 桌面端左侧常驻导航栏 -->
    <aside
      class="hidden md:sticky md:top-0 md:flex md:h-screen md:w-60 md:shrink-0 md:flex-col md:border-r md:border-canvas-border md:bg-canvas-elevated"
      :class="{ 'pointer-events-none select-none blur-2xl': isPrivacyMasked }"
    >
      <div class="flex h-16 items-center gap-3 border-b border-canvas-border px-6">
        <div class="flex h-8 w-8 items-center justify-center rounded-lg bg-accent font-bold text-white">
          C
        </div>
        <div>
          <div class="text-base font-semibold tracking-wide text-white">CosHub</div>
          <div class="text-[11px] text-zinc-500">NAS 私有写真画廊</div>
        </div>
      </div>

      <div class="px-3 pt-3">
        <button
          type="button"
          class="flex w-full items-center justify-between rounded-xl border border-canvas-border bg-canvas-card px-3 py-2 text-xs text-zinc-400 transition hover:border-accent/60 hover:text-zinc-100"
          title="打开全局快搜命令面板 (Cmd/Ctrl + K)"
          @click="uiSyncStore.openCommandPalette()"
        >
          <span class="inline-flex items-center gap-2">
            <Search class="h-3.5 w-3.5 text-accent" />
            <span>全局快搜...</span>
          </span>
          <kbd class="rounded border border-zinc-700 bg-zinc-800/90 px-1.5 py-0.5 font-mono text-[10px] text-zinc-400">
            ⌘K
          </kbd>
        </button>
      </div>

      <nav class="flex-1 space-y-1 p-3">
        <RouterLink
          v-for="item in navItems"
          :key="item.to"
          :to="item.to"
          class="flex items-center gap-3 rounded-xl px-3.5 py-2.5 text-sm font-medium transition-colors"
          :class="
            isNavActive(item)
              ? 'bg-accent/15 text-accent'
              : 'text-zinc-400 hover:bg-white/5 hover:text-zinc-100'
          "
        >
          <component :is="item.icon" class="h-4 w-4 shrink-0" />
          <span>{{ item.name }}</span>
        </RouterLink>
      </nav>

      <div class="space-y-2.5 border-t border-canvas-border p-3.5 text-xs text-zinc-500">
        <button
          type="button"
          class="flex w-full items-center justify-between rounded-xl border border-canvas-border bg-canvas-card px-3 py-2 text-xs text-zinc-400 transition hover:border-zinc-600 hover:text-zinc-100"
          title="瞬间呼出老板键毛玻璃隐私护盾（快捷键 ` 或双击 Esc）"
          @click="uiSyncStore.activateBossShield()"
        >
          <span class="inline-flex items-center gap-2">
            <Shield class="h-3.5 w-3.5 text-emerald-400" />
            <span>隐私护盾</span>
          </span>
          <kbd class="rounded border border-zinc-700 bg-zinc-800/90 px-1.5 py-0.5 font-mono text-[10px] text-zinc-400">
            `
          </kbd>
        </button>

        <div class="flex items-center gap-2 px-1">
          <Activity
            class="h-3.5 w-3.5"
            :class="health ? 'text-emerald-400' : healthError ? 'text-rose-400' : 'text-zinc-500'"
          />
          <span v-if="health">后端在线 · v{{ health.version }}</span>
          <span v-else-if="healthError">后端连接异常</span>
          <span v-else>正在连接后端...</span>
        </div>
      </div>
    </aside>

    <!-- 移动端顶部常驻栏（适配刘海/灵动岛安全区；二级详情页自动变为随时可点的返回导航栏） -->
    <header
      class="pt-safe-header sticky top-0 z-30 border-b border-canvas-border bg-canvas/90 px-3 pb-2.5 backdrop-blur-md md:hidden"
      :class="{ 'pointer-events-none select-none blur-2xl': isPrivacyMasked }"
    >
      <!-- 二级详情页形态：左侧大热区返回 + 中部动态作品/Coser标题（点标题回顶） + 右侧回探索首页 -->
      <div v-if="isDetailRoute" class="flex min-h-[2.25rem] items-center justify-between gap-2">
        <button
          type="button"
          class="inline-flex shrink-0 items-center gap-1 rounded-xl border border-canvas-border bg-canvas-card px-3 py-1.5 text-xs font-semibold text-zinc-100 transition active:scale-95 active:bg-zinc-800"
          @click="handleMobileHeaderBack"
        >
          <ArrowLeft class="h-4 w-4 text-accent" />
          <span>返回</span>
        </button>

        <button
          type="button"
          class="flex min-w-0 flex-1 flex-col items-center justify-center px-1 text-center"
          title="点击回到顶部"
          @click="scrollPageTop"
        >
          <span class="w-full truncate text-xs font-semibold text-white">
            {{
              uiSyncStore.detailTitle ||
              (route.name === 'album-detail' ? '套图详情' : 'Coser 主页')
            }}
          </span>
          <span
            v-if="uiSyncStore.detailSubtitle"
            class="w-full truncate text-[10px] text-zinc-400"
          >
            {{ uiSyncStore.detailSubtitle }}
          </span>
        </button>

        <div class="flex shrink-0 items-center gap-1.5">
          <button
            type="button"
            class="inline-flex h-8 w-8 items-center justify-center rounded-xl border border-canvas-border bg-canvas-card text-zinc-300 transition hover:text-white active:scale-95"
            title="隐私护盾"
            @click="uiSyncStore.activateBossShield()"
          >
            <Shield class="h-4 w-4 text-emerald-400" />
          </button>

          <button
            type="button"
            class="inline-flex h-8 w-8 items-center justify-center rounded-xl border border-canvas-border bg-canvas-card text-zinc-300 transition hover:text-white active:scale-95"
            title="全局快搜"
            @click="uiSyncStore.openCommandPalette()"
          >
            <Search class="h-4 w-4" />
          </button>

          <RouterLink
            to="/"
            class="inline-flex h-8 w-8 items-center justify-center rounded-xl border border-canvas-border bg-canvas-card text-zinc-300 transition hover:text-white active:scale-95"
            title="回到探索首页"
          >
            <Compass class="h-4 w-4" />
          </RouterLink>
        </div>
      </div>

      <!-- 一级主视图形态：品牌标识 + 快搜按钮 + 隐私护盾 + 后端在线状态 -->
      <div v-else class="flex min-h-[2.25rem] items-center justify-between px-1">
        <div class="flex items-center gap-2.5">
          <div class="flex h-7 w-7 items-center justify-center rounded-lg bg-accent text-sm font-bold text-white">
            C
          </div>
          <span class="text-sm font-semibold text-white">CosHub</span>
        </div>
        <div class="flex items-center gap-1.5">
          <button
            type="button"
            class="inline-flex h-7 w-7 items-center justify-center rounded-full border border-canvas-border bg-canvas-card text-emerald-400 active:scale-95"
            title="隐私护盾"
            @click="uiSyncStore.activateBossShield()"
          >
            <Shield class="h-3.5 w-3.5" />
          </button>
          <button
            type="button"
            class="inline-flex items-center gap-1.5 rounded-full border border-canvas-border bg-canvas-card px-2.5 py-1 text-[11px] text-zinc-300 active:scale-95"
            @click="uiSyncStore.openCommandPalette()"
          >
            <Search class="h-3.5 w-3.5 text-accent" />
            <span>快搜</span>
          </button>
          <span
            class="inline-flex items-center gap-1.5 rounded-full border border-canvas-border bg-canvas-card px-2.5 py-0.5 text-[11px] text-zinc-400"
          >
            <span
              class="h-1.5 w-1.5 rounded-full"
              :class="health ? 'bg-emerald-400' : healthError ? 'bg-rose-400' : 'bg-zinc-500'"
            />
            {{ health ? `v${health.version}` : '连接中' }}
          </span>
        </div>
      </div>
    </header>

    <!-- 主视图区域：未解锁 PIN 前暂不挂载业务视图避免无效 401 请求，解锁后自动挂载 -->
    <main
      class="min-w-0 flex-1 md:pb-0"
      :class="[
        isDetailRoute ? 'main-pb-detail' : 'main-pb-with-tab',
        isPrivacyMasked ? 'pointer-events-none select-none blur-2xl' : '',
      ]"
    >
      <RouterView v-if="!uiSyncStore.pinLocked" v-slot="{ Component, route: viewRoute }">
        <KeepAlive :include="KEEP_ALIVE_VIEWS" :max="10">
          <component :is="Component" :key="`${authEpoch}:${viewRoute.path}`" />
        </KeepAlive>
      </RouterView>
    </main>

    <!-- 移动端底部毛玻璃一级 Tab 栏 -->
    <nav
      v-if="!isDetailRoute"
      class="pb-safe-nav fixed inset-x-0 bottom-0 z-30 border-t border-canvas-border bg-canvas-elevated/92 backdrop-blur-lg md:hidden"
      :class="{ 'pointer-events-none select-none blur-2xl': isPrivacyMasked }"
    >
      <div class="grid grid-cols-6">
        <RouterLink
          v-for="item in navItems"
          :key="item.to"
          :to="item.to"
          class="flex flex-col items-center justify-center gap-0.5 py-2 text-[10px] font-medium transition-colors"
          :class="isNavActive(item) ? 'text-accent' : 'text-zinc-400'"
          @click="handleBottomTabClick(item)"
        >
          <component :is="item.icon" class="h-4 w-4 sm:h-5 sm:w-5" />
          <span>{{ item.mobileName }}</span>
        </RouterLink>
      </div>
    </nav>

    <!-- 全局 Cmd/Ctrl + K 快搜与快捷动作面板 -->
    <CommandPalette />

    <!-- 全局老板键毛玻璃隐私护盾 & 4 位数字访客 PIN 门禁 -->
    <PrivacyShieldOverlay @unlocked="handlePinUnlocked" />
  </div>
</template>
