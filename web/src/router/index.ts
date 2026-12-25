import { createRouter, createWebHistory } from 'vue-router'
import PlaceholderView from '@/views/PlaceholderView.vue'

const router = createRouter({
  history: createWebHistory(),
  routes: [
    {
      path: '/',
      name: 'explore',
      component: PlaceholderView,
      props: {
        title: '探索首页',
        subtitle: '全局主题搜索、继续上次浏览、随机抽一套作品与最近新增入库将在后续迭代接入。',
      },
    },
    {
      path: '/cosers',
      name: 'cosers',
      component: PlaceholderView,
      props: {
        title: 'Coser 馆',
        subtitle: '按一级目录智能提取 Coser 与括号别名，展示肖像墙、二级分类胶囊与待解压归档清单。',
      },
    },
    {
      path: '/albums',
      name: 'albums',
      component: PlaceholderView,
      props: {
        title: '作品库 · 主题检索',
        subtitle: '基于 pg_trgm 三元组模糊索引，按套图主题、角色名、期号与含视频维度毫秒级检索。',
      },
    },
    {
      path: '/favorites',
      name: 'favorites',
      component: PlaceholderView,
      props: {
        title: '精选与收藏',
        subtitle: '汇聚收藏的 Coser、整套作品，以及单张神图与精选视频瀑布流画廊。',
      },
    },
    {
      path: '/library',
      name: 'library',
      component: PlaceholderView,
      props: {
        title: '归档与维护中心',
        subtitle: '触发目录增量/全量扫描、监控 WebP 缩略图队列、查看未解压压缩包并一键清理推广垃圾文件。',
      },
    },
  ],
})

export default router
