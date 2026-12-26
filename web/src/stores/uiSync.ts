import { ref } from 'vue'
import type { Router } from 'vue-router'
import { defineStore } from 'pinia'
import {
  fetchExploreThemes,
  type Album,
  type Coser,
  type ExploreThemesResponse,
} from '@/api/client'

/**
 * 智能返回上一页：
 * - 若浏览器存在当前应用内的后退历史（Vue Router history.state.back），优先调用 router.back()
 *   以触发 popstate 原位恢复上一页列表的 KeepAlive 实例与滚动位置；
 * - 若用户通过书签或链接直达当前详情页（无应用内后退历史），则安全跳转到 fallbackPath。
 */
export function smartBack(router: Router, fallbackPath = '/') {
  if (typeof window !== 'undefined' && window.history.state?.back) {
    router.back()
  } else {
    router.push(fallbackPath)
  }
}

export type GalleryLayoutMode = 'masonry' | 'grid'

const GALLERY_LAYOUT_STORAGE_KEY = 'coshub:galleryLayoutMode'

function loadInitialGalleryLayout(): GalleryLayoutMode {
  if (typeof window === 'undefined') return 'masonry'
  try {
    const saved = window.localStorage.getItem(GALLERY_LAYOUT_STORAGE_KEY)
    if (saved === 'grid' || saved === 'masonry') return saved
  } catch {
    // ignore storage access error
  }
  return 'masonry'
}

export const useUiSyncStore = defineStore('uiSync', () => {
  // 移动端详情页顶部常驻栏的上下文信息
  const detailTitle = ref('')
  const detailSubtitle = ref('')
  const detailFallbackPath = ref('/')

  // 全局画廊排布模式偏好（masonry: 原比例无裁切瀑布流, grid: 整齐 3:4 海报网格）
  const galleryLayout = ref<GalleryLayoutMode>(loadInitialGalleryLayout())

  // 全局 Cmd/Ctrl + K 快搜面板开关状态与热门主题共享缓存
  const commandPaletteOpen = ref(false)
  const themesCache = ref<ExploreThemesResponse | null>(null)
  let themesInflight: Promise<ExploreThemesResponse> | null = null

  function openCommandPalette() {
    commandPaletteOpen.value = true
  }

  function closeCommandPalette() {
    commandPaletteOpen.value = false
  }

  async function ensureThemesLoaded(force = false): Promise<ExploreThemesResponse> {
    if (!force && themesCache.value) {
      return themesCache.value
    }
    if (!force && themesInflight) {
      return themesInflight
    }
    themesInflight = fetchExploreThemes(40)
      .then((res) => {
        themesCache.value = res
        return res
      })
      .finally(() => {
        themesInflight = null
      })
    return themesInflight
  }

  function invalidateThemesCache() {
    themesCache.value = null
  }

  function setGalleryLayout(mode: GalleryLayoutMode) {
    galleryLayout.value = mode
    if (typeof window !== 'undefined') {
      try {
        window.localStorage.setItem(GALLERY_LAYOUT_STORAGE_KEY, mode)
      } catch {
        // ignore storage write error
      }
    }
  }

  function toggleGalleryLayout() {
    setGalleryLayout(galleryLayout.value === 'masonry' ? 'grid' : 'masonry')
  }

  // KeepAlive 列表页卡片的无刷新增量状态补丁（用于在详情页产生阅读进度/收藏/封面修改后实时回显）
  const albumPatches = ref<Record<number, Partial<Album>>>({})
  const coserPatches = ref<Record<number, Partial<Coser>>>({})

  function setDetailHeader(payload: {
    title: string
    subtitle?: string
    fallbackPath?: string
  }) {
    detailTitle.value = payload.title
    detailSubtitle.value = payload.subtitle ?? ''
    detailFallbackPath.value = payload.fallbackPath ?? '/'
  }

  function clearDetailHeader() {
    detailTitle.value = ''
    detailSubtitle.value = ''
    detailFallbackPath.value = '/'
  }

  function patchAlbumCache(albumId: number, patch: Partial<Album>) {
    if (!albumId) return
    albumPatches.value = {
      ...albumPatches.value,
      [albumId]: {
        ...(albumPatches.value[albumId] ?? {}),
        ...patch,
      },
    }
  }

  function clearFreshAlbumPatches(freshItems: Album[]) {
    if (!freshItems.length) return
    const next = { ...albumPatches.value }
    let changed = false
    for (const item of freshItems) {
      if (item.id in next) {
        delete next[item.id]
        changed = true
      }
    }
    if (changed) {
      albumPatches.value = next
    }
  }

  function patchCoserCache(coserId: number, patch: Partial<Coser>) {
    if (!coserId) return
    coserPatches.value = {
      ...coserPatches.value,
      [coserId]: {
        ...(coserPatches.value[coserId] ?? {}),
        ...patch,
      },
    }
  }

  function clearFreshCoserPatches(freshItems: Coser[]) {
    if (!freshItems.length) return
    const next = { ...coserPatches.value }
    let changed = false
    for (const item of freshItems) {
      if (item.id in next) {
        delete next[item.id]
        changed = true
      }
    }
    if (changed) {
      coserPatches.value = next
    }
  }

  return {
    detailTitle,
    detailSubtitle,
    detailFallbackPath,
    galleryLayout,
    commandPaletteOpen,
    themesCache,
    albumPatches,
    coserPatches,
    setDetailHeader,
    clearDetailHeader,
    setGalleryLayout,
    toggleGalleryLayout,
    openCommandPalette,
    closeCommandPalette,
    ensureThemesLoaded,
    invalidateThemesCache,
    patchAlbumCache,
    clearFreshAlbumPatches,
    patchCoserCache,
    clearFreshCoserPatches,
  }
})
