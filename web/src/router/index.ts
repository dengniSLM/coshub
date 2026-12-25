import { createRouter, createWebHistory } from 'vue-router'
import ExploreView from '@/views/ExploreView.vue'
import CosersView from '@/views/CosersView.vue'
import CoserDetailView from '@/views/CoserDetailView.vue'
import AlbumsView from '@/views/AlbumsView.vue'
import AlbumDetailView from '@/views/AlbumDetailView.vue'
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
      component: AlbumDetailView,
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
