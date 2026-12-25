import { ref } from 'vue'
import type { Router } from 'vue-router'
import { defineStore } from 'pinia'
import type { Album, Coser } from '@/api/client'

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

export const useUiSyncStore = defineStore('uiSync', () => {
  // 移动端详情页顶部常驻栏的上下文信息
  const detailTitle = ref('')
  const detailSubtitle = ref('')
  const detailFallbackPath = ref('/')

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
    albumPatches,
    coserPatches,
    setDetailHeader,
    clearDetailHeader,
    patchAlbumCache,
    clearFreshAlbumPatches,
    patchCoserCache,
    clearFreshCoserPatches,
  }
})
