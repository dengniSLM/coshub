import { createRouter, createWebHistory } from 'vue-router'
import ExploreView from '@/views/ExploreView.vue'
import CosersView from '@/views/CosersView.vue'
import CoserDetailView from '@/views/CoserDetailView.vue'
import AlbumsView from '@/views/AlbumsView.vue'
import LibraryView from '@/views/LibraryView.vue'
import PlaceholderView from '@/views/PlaceholderView.vue'

const router = createRouter({
  history: createWebHistory(),
  scrollBehavior(_to, _from, savedPosition) {
    if (savedPosition) return savedPosition
    return { top: 0 }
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
      component: PlaceholderView,
      props: {
        title: '套图双模阅读器（P1-6 即将接入）',
        subtitle: '网格缩略图挑图、灯箱画廊缩放翻页、条漫连续纵向流与内置视频连播器将在下一步接入。',
      },
    },
    {
      path: '/favorites',
      name: 'favorites',
      component: PlaceholderView,
      props: {
        title: '精选与收藏',
        subtitle: '三级收藏体系（收藏的 Coser、整套作品与单张精选神图瀑布流）将在 Phase 2 开启。',
      },
    },
    {
      path: '/library',
      name: 'library',
      component: LibraryView,
    },
  ],
})

export default router
