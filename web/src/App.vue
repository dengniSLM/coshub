<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { RouterLink, RouterView, useRoute } from 'vue-router'
import { Compass, Users, Images, Heart, HardDrive, Activity } from '@lucide/vue'
import { fetchHealth, type HealthStatus } from '@/api/client'

const route = useRoute()
const health = ref<HealthStatus | null>(null)
const healthError = ref(false)

const navItems = [
  { name: '探索', to: '/', matchPrefix: '/', exact: true, icon: Compass },
  { name: 'Coser 馆', to: '/cosers', matchPrefix: '/cosers', exact: false, icon: Users },
  { name: '作品库', to: '/albums', matchPrefix: '/albums', exact: false, icon: Images },
  { name: '精选收藏', to: '/favorites', matchPrefix: '/favorites', exact: false, icon: Heart },
  { name: '维护中心', to: '/library', matchPrefix: '/library', exact: false, icon: HardDrive },
]

function isNavActive(item: (typeof navItems)[number]): boolean {
  if (item.exact) return route.path === item.to
  return route.path === item.matchPrefix || route.path.startsWith(`${item.matchPrefix}/`)
}

onMounted(async () => {
  try {
    health.value = await fetchHealth()
  } catch {
    healthError.value = true
  }
})
</script>

<template>
  <div class="flex min-h-screen flex-col bg-canvas text-zinc-100 md:flex-row">
    <!-- 桌面端左侧导航栏 -->
    <aside
      class="hidden md:flex md:w-60 md:shrink-0 md:flex-col md:border-r md:border-canvas-border md:bg-canvas-elevated"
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

      <div class="border-t border-canvas-border p-4 text-xs text-zinc-500">
        <div class="flex items-center gap-2">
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

    <!-- 移动端顶部栏 -->
    <header
      class="sticky top-0 z-30 flex h-13 items-center justify-between border-b border-canvas-border bg-canvas/85 px-4 py-3 backdrop-blur-md md:hidden"
    >
      <div class="flex items-center gap-2.5">
        <div class="flex h-7 w-7 items-center justify-center rounded-lg bg-accent text-sm font-bold text-white">
          C
        </div>
        <span class="text-sm font-semibold text-white">CosHub</span>
      </div>
      <span
        class="inline-flex items-center gap-1.5 rounded-full border border-canvas-border bg-canvas-card px-2.5 py-0.5 text-[11px] text-zinc-400"
      >
        <span
          class="h-1.5 w-1.5 rounded-full"
          :class="health ? 'bg-emerald-400' : healthError ? 'bg-rose-400' : 'bg-zinc-500'"
        />
        {{ health ? `v${health.version}` : '连接中' }}
      </span>
    </header>

    <!-- 主视图区域 -->
    <main class="flex-1 pb-20 md:pb-0">
      <RouterView />
    </main>

    <!-- 移动端底部毛玻璃 Tab 栏 -->
    <nav
      class="pb-safe fixed inset-x-0 bottom-0 z-30 border-t border-canvas-border bg-canvas-elevated/90 backdrop-blur-lg md:hidden"
    >
      <div class="grid grid-cols-5">
        <RouterLink
          v-for="item in navItems"
          :key="item.to"
          :to="item.to"
          class="flex flex-col items-center justify-center gap-1 py-2 text-[11px] font-medium transition-colors"
          :class="isNavActive(item) ? 'text-accent' : 'text-zinc-400'"
        >
          <component :is="item.icon" class="h-5 w-5" />
          <span>{{ item.name }}</span>
        </RouterLink>
      </div>
    </nav>
  </div>
</template>
