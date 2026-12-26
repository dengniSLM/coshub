import { nextTick } from 'vue'
import { createRouter, createWebHistory } from 'vue-router'
import ExploreView from '@/views/ExploreView.vue'

const CosersView = () => import('@/views/CosersView.vue')
const CoserDetailView = () => import('@/views/CoserDetailView.vue')
const AlbumsView = () => import('@/views/AlbumsView.vue')
const AlbumDetailView = () => import('@/views/AlbumDetailView.vue')
const VideosView = () => import('@/views/VideosView.vue')
const FavoritesView = () => import('@/views/FavoritesView.vue')
const LibraryView = () => import('@/views/LibraryView.vue')

// 接管浏览器默认过早的滚动恢复，交由 Vue Router 在 KeepAlive DOM 重新激活后精确恢复
if (typeof window !== 'undefined' && 'scrollRestoration' in window.history) {
  window.history.scrollRestoration = 'manual'
}

// 一级底部 Tab 路径集合（跨 Tab 切换时同样记忆各自浏览位置）
const PRIMARY_TAB_PATHS = new Set(['/', '/cosers', '/albums', '/videos', '/favorites'])

// 按浏览器历史记录唯一 key 记录的精确 scrollY（完美支持多层详情嵌套后逐级返回）
const historyScrollMap = new Map<string, number>()
// 按一级 Tab path 记录的最新 scrollY
const tabPathScrollMap = new Map<string, number>()

let activeHistoryKey = ''
let activeRoutePath = ''
let isRouteTransitioning = false

function getCurrentHistoryKey(fallbackFullPath = ''): string {
  if (typeof window === 'undefined') return fallbackFullPath
  const raw = window.history.state?.key
  return typeof raw === 'string' && raw.length > 0 ? raw : fallbackFullPath
}

if (typeof window !== 'undefined') {
  window.addEventListener(
    'scroll',
    () => {
      // 路由切换过渡期间或全屏阅读器锁死 body 期间跳过覆盖写入
      if (isRouteTransitioning || document.body.style.overflow === 'hidden') return
      const y = window.scrollY
      if (activeHistoryKey) {
        historyScrollMap.set(activeHistoryKey, y)
      }
      if (activeRoutePath && PRIMARY_TAB_PATHS.has(activeRoutePath)) {
        tabPathScrollMap.set(activeRoutePath, y)
      }
    },
    { passive: true },
  )
}

const router = createRouter({
  history: createWebHistory(),
  scrollBehavior(to, from, savedPosition) {
    let targetTop = 0

    if (savedPosition) {
      // 1. 浏览器后退/前进（点击返回按钮或 iPhone 左边缘侧滑返回）
      const destKey = getCurrentHistoryKey(to.fullPath)
      targetTop = historyScrollMap.get(destKey) ?? savedPosition.top
    } else if (
      PRIMARY_TAB_PATHS.has(to.path) &&
      to.path !== from.path &&
      Object.keys(to.query).length === 0
    ) {
      // 2. 通过底部/左侧一级导航切回此前浏览过的保活列表页（不带新筛选 query 时）
      targetTop = tabPathScrollMap.get(to.path) ?? 0
    }

    return new Promise((resolve) => {
      // 等待 KeepAlive 缓存组件重新挂载回真实 DOM 并撑开完整高度后再瞬间滚回原位
      nextTick(() => {
        requestAnimationFrame(() => {
          resolve({ left: 0, top: targetTop })
          if (typeof window !== 'undefined' && Math.abs(window.scrollY - targetTop) > 2) {
            window.scrollTo(0, targetTop)
          }
        })
      })
    })
  },
  routes: [
    {
      path: '/',
      name: 'explore',
      component: ExploreView,
    },
    {
      path: '/cosers',
      name: 'cosers',
      component: CosersView,
    },
    {
      path: '/cosers/:id',
      name: 'coser-detail',
      component: CoserDetailView,
    },
    {
      path: '/albums',
      name: 'albums',
      component: AlbumsView,
    },
    {
      path: '/albums/:id',
      name: 'album-detail',
      component: AlbumDetailView,
    },
    {
      path: '/videos',
      name: 'videos',
      component: VideosView,
    },
    {
      path: '/favorites',
      name: 'favorites',
      component: FavoritesView,
    },
    {
      path: '/library',
      name: 'library',
      component: LibraryView,
    },
  ],
})

router.beforeEach((_to, from) => {
  // 若非 popstate（history.state.key 仍等于离开前页面），在离开前最后锁定一次精确 scrollY
  // 若是 popstate（history.state.key 已变为目标历史页），绝不能用当前页 scrollY 覆盖目标页记录！
  if (
    typeof window !== 'undefined' &&
    !isRouteTransitioning &&
    activeHistoryKey &&
    getCurrentHistoryKey('') === activeHistoryKey
  ) {
    const y = window.scrollY
    historyScrollMap.set(activeHistoryKey, y)
    if (PRIMARY_TAB_PATHS.has(from.path)) {
      tabPathScrollMap.set(from.path, y)
    }
  }
  isRouteTransitioning = true
})

router.afterEach((to) => {
  activeHistoryKey = getCurrentHistoryKey(to.fullPath)
  activeRoutePath = to.path
  nextTick(() => {
    requestAnimationFrame(() => {
      isRouteTransitioning = false
    })
  })
})

export default router
