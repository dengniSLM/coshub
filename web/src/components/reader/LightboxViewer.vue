<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import { RouterLink, useRouter } from 'vue-router'
import {
  ArrowLeft,
  ArrowRight,
  BookOpen,
  ChevronLeft,
  ChevronRight,
  ZoomIn,
  ZoomOut,
  RotateCcw,
  Download,
  ScrollText,
  Play,
  Pause,
  Sparkles,
  WandSparkles,
  RefreshCw,
  Heart,
  ImagePlus,
  UserCheck,
  Users,
  ExternalLink,
  Dices,
  FolderKanban,
  Info,
  Film,
  X,
} from '@lucide/vue'
import {
  fetchMediaExif,
  fetchSimilarMedia,
  patchAlbum,
  patchCoser,
  prepareMediaStream,
  toggleMediaFavorite,
  updateMediaProgress,
  type AdjacentAlbumSummary,
  type MediaExifResponse,
  type MediaItem,
  type ScoredMediaWithContext,
} from '@/api/client'
import PlaylistPickerModal from '@/components/PlaylistPickerModal.vue'
import {
  formatBytes,
  formatDuration,
  mediaOriginalUrl,
  mediaPreviewUrl,
  mediaStreamUrl,
  mediaThumbUrl,
} from '@/utils/format'
import { useUiSyncStore } from '@/stores/uiSync'

const props = withDefaults(
  defineProps<{
    items: MediaItem[]
    startIndex: number
    albumTitle: string
    albumId?: number
    coserId?: number
    coserName?: string
    prevAlbum?: AdjacentAlbumSummary | null
    nextAlbum?: AdjacentAlbumSummary | null
    allowSwitchWebtoon?: boolean
  }>(),
  {
    allowSwitchWebtoon: true,
    prevAlbum: null,
    nextAlbum: null,
  },
)

const emit = defineEmits<{
  close: []
  switchToWebtoon: [index: number]
  pageChange: [index: number, item: MediaItem]
  coverUpdated: [mediaId: number]
  avatarUpdated: [mediaId: number]
  navigateAlbum: [albumId: number]
  randomNextAlbum: []
}>()

// 画轨帧间距（px），模仿原生相册翻页时的黑色呼吸间隙
const SLIDE_GAP = 20
const SWIPE_ANIM_MS = 260
const SLIDESHOW_INTERVAL_KEY = 'coshub:slideshowSec'
const DUAL_PAGE_STORAGE_KEY = 'coshub:dualPageSpread'

function loadInitialSlideshowSec(): 3 | 5 | 8 {
  if (typeof window === 'undefined') return 5
  const raw = Number(window.localStorage.getItem(SLIDESHOW_INTERVAL_KEY))
  if (raw === 3 || raw === 5 || raw === 8) return raw
  return 5
}

function loadInitialDualPage(): boolean {
  if (typeof window === 'undefined') return false
  return window.localStorage.getItem(DUAL_PAGE_STORAGE_KEY) === '1'
}

const currentIndex = ref(props.startIndex)
const useOriginal = ref(false)
const dualPageMode = ref(loadInitialDualPage())
const slideshowSec = ref<3 | 5 | 8>(loadInitialSlideshowSec())
const loadedKeys = reactive(new Set<string>())

// 当前激活图片的缩放与漫游状态
const scale = ref(1)
const translateX = ref(0)
const translateY = ref(0)
const isZoomTransition = ref(false)

// 三槽位横向虚拟画轨与下拉关闭跟手状态
const stageRef = ref<HTMLElement | null>(null)
const stageWidth = ref(typeof window !== 'undefined' ? window.innerWidth : 1200)
const trackOffsetX = ref(0)
const isTrackAnimating = ref(false)
const pullDownY = ref(0)
const isPullAnimating = ref(false)

let pendingTargetIndex: number | null = null
let trackAnimTimer: ReturnType<typeof setTimeout> | null = null
let stageResizeObserver: ResizeObserver | null = null

const showControls = ref(true)
const showFilmstrip = ref(true)
const slideshowPlaying = ref(false)
const showPlaylistPicker = ref(false)
const toastMessage = ref('')
let toastTimer: ReturnType<typeof setTimeout> | null = null

// 视频播放三级自愈兼容引擎（direct -> compat 无损重封装/核显硬编 -> h264 强制重编）、AB 循环、选集与倍速手势状态
type VideoStreamTier = 'direct' | 'compat' | 'h264'
const PLAYBACK_RATE_OPTIONS = [0.75, 1, 1.25, 1.5, 2] as const
const forceStreamTier = ref<VideoStreamTier | null>(null)
const compatReady = ref(true)
const compatStrategy = ref<string>('remux')
const compatProgressPct = ref(0)
const compatErrorMsg = ref('')
let compatPollTimer: ReturnType<typeof setTimeout> | null = null
let compatReqSeq = 0
let pendingResumeSec: number | null = null

const autoPlayNextVideo = ref(true)
const playbackRate = ref(1)
const videoEl = ref<HTMLVideoElement | null>(null)
const videoRelativeTime = ref(0)
const showEpisodeDrawer = ref(false)
const abLoopA = ref<number | null>(null)
const abLoopB = ref<number | null>(null)
const tempSpeedBoost = ref(false)
let lastSavedVideoSec = 0
let videoHoldTimer: ReturnType<typeof setTimeout> | null = null
let videoSingleTapTimer: ReturnType<typeof setTimeout> | null = null
let videoHoldTriggered = false
let videoTouchMoved = false
let videoTouchStartX = 0
let videoTouchStartY = 0
let lastVideoTapAt = 0
let lastVideoTapX = 0

const boostTargetRate = computed(() => (playbackRate.value >= 2 ? 3.0 : 2.0))
const effectivePlaybackRate = computed(() =>
  tempSpeedBoost.value ? boostTargetRate.value : playbackRate.value,
)

function formatRateLabel(rate: number): string {
  return Number.isInteger(rate) ? `${rate.toFixed(1)}x` : `${rate}x`
}

// 绑定当前活跃槽位 (offset === 0) 的真实 HTMLVideoElement，避免 v-for 静态 ref 被编译为数组导致倍速与进度失效
function getActiveVideoEl(): HTMLVideoElement | null {
  const raw = videoEl.value as unknown
  if (raw instanceof HTMLVideoElement) return raw
  if (Array.isArray(raw)) {
    const found = raw.find((item): item is HTMLVideoElement => item instanceof HTMLVideoElement)
    return found ?? null
  }
  return null
}

function syncVideoPlaybackRate(target?: HTMLVideoElement | null) {
  const el = target ?? getActiveVideoEl()
  if (!el) return
  const rate = effectivePlaybackRate.value
  try {
    if (el.defaultPlaybackRate !== rate) {
      el.defaultPlaybackRate = rate
    }
    if (el.playbackRate !== rate) {
      el.playbackRate = rate
    }
  } catch {
    // 忽略极端流状态下浏览器拒绝变速的异常
  }
}

function bindActiveVideoEl(el: unknown, isActiveSlide: boolean) {
  if (!isActiveSlide) return
  if (el instanceof HTMLVideoElement) {
    videoEl.value = el
    syncVideoPlaybackRate(el)
  } else if (el === null) {
    videoEl.value = null
  }
}

// 原片 EXIF 拍摄参数与物理规格面板状态
const showExifPanel = ref(false)
const exifLoading = ref(false)
const exifCache = reactive<Record<number, MediaExifResponse>>({})

// Phase 5: 相似构图神图推荐面板状态 (快捷键 V)
const router = useRouter()
const showSimilarPanel = ref(false)
const similarCrossAlbumOnly = ref(true)
const similarLoading = ref(false)
const similarError = ref('')
const similarCache = reactive<Record<string, ScoredMediaWithContext[]>>({})

// 手势追踪（统一支持单指触屏与桌面鼠标拖拽）
type GestureAxis = 'none' | 'undetermined' | 'x' | 'y' | 'pan' | 'pinch'
let gestureAxis: GestureAxis = 'none'
let pointerActive = false
let pointerStartX = 0
let pointerStartY = 0
let startTransX = 0
let startTransY = 0
let movedDistance = 0

// 速度采样队列（取最近 90ms 窗口计算轻拨初速度 px/ms）
interface VelocitySample {
  x: number
  y: number
  t: number
}
let velocitySamples: VelocitySample[] = []

let initialPinchDist = 0
let initialPinchScale = 1
let lastTapAt = 0

// Mac 触控板双指横向滚动累积与防抖
let wheelAccumX = 0
let wheelResetTimer: ReturnType<typeof setTimeout> | null = null
let wheelCooldownUntil = 0

let slideshowTimer: ReturnType<typeof setInterval> | null = null
const filmstripRef = ref<HTMLElement | null>(null)
const uiSyncStore = useUiSyncStore()
let lockedBodyScrollY = 0

const currentItem = computed(() => props.items[currentIndex.value] ?? null)
const slideStride = computed(() => Math.max(320, stageWidth.value) + SLIDE_GAP)
const isCrossAlbumGallery = computed(() => !props.allowSwitchWebtoon)

// 判断某张媒体是否为可参与双页画册并排的竖版/方版图片（横幅宽景大片或视频自动独占单屏）
function isSpreadEligibleImage(item: MediaItem | undefined): boolean {
  if (!item || item.mediaType !== 'image') return false
  if (item.width > 0 && item.height > 0 && item.width > item.height * 1.08) {
    return false
  }
  return true
}

const isDualPageEffective = computed(
  () => dualPageMode.value && stageWidth.value >= 768 && scale.value <= 1,
)

function canPairSpreadAt(idx: number): boolean {
  if (!isDualPageEffective.value) return false
  if (idx < 0 || idx + 1 >= props.items.length) return false
  return isSpreadEligibleImage(props.items[idx]) && isSpreadEligibleImage(props.items[idx + 1])
}

const prevStepIndex = computed<number | null>(() => {
  const cur = currentIndex.value
  if (cur <= 0) return null
  if (cur >= 2 && canPairSpreadAt(cur - 2)) {
    return cur - 2
  }
  return cur - 1
})

const nextStepIndex = computed<number | null>(() => {
  const cur = currentIndex.value
  const step = canPairSpreadAt(cur) ? 2 : 1
  const target = cur + step
  return target < props.items.length ? target : null
})

const isAtLastScreen = computed(() => nextStepIndex.value === null && props.items.length > 0)

const pageIndicatorText = computed(() => {
  const cur = currentIndex.value
  if (canPairSpreadAt(cur)) {
    return `${cur + 1}-${cur + 2} / ${props.items.length}`
  }
  return `${cur + 1} / ${props.items.length}`
})

// 同时驻留 prev / current / next 三个槽位，双页模式下单槽位可承载左/右并排双页
interface VirtualSlide {
  index: number
  offset: -1 | 0 | 1
  item: MediaItem
  secondaryIndex: number | null
  secondaryItem: MediaItem | null
}

function buildSlideFor(idx: number, offset: -1 | 0 | 1, maxExclusive?: number): VirtualSlide | null {
  if (idx < 0 || idx >= props.items.length) return null
  const primary = props.items[idx]
  let secIdx: number | null = null
  let secItem: MediaItem | null = null
  if (canPairSpreadAt(idx) && (maxExclusive === undefined || idx + 1 < maxExclusive)) {
    secIdx = idx + 1
    secItem = props.items[idx + 1]
  }
  return {
    index: idx,
    offset,
    item: primary,
    secondaryIndex: secIdx,
    secondaryItem: secItem,
  }
}

const virtualSlides = computed<VirtualSlide[]>(() => {
  const out: VirtualSlide[] = []
  const cur = currentIndex.value
  const pIdx = prevStepIndex.value
  if (pIdx !== null) {
    const pSlide = buildSlideFor(pIdx, -1, cur)
    if (pSlide) out.push(pSlide)
  }
  const cSlide = buildSlideFor(cur, 0)
  if (cSlide) out.push(cSlide)
  const nIdx = nextStepIndex.value
  if (nIdx !== null) {
    const nSlide = buildSlideFor(nIdx, 1)
    if (nSlide) out.push(nSlide)
  }
  return out
})

const effectiveAlbumId = computed(() => props.albumId || currentItem.value?.albumId || 0)
const effectiveCoserId = computed(() => props.coserId || currentItem.value?.coserId || 0)
const effectiveCoserName = computed(() => props.coserName || currentItem.value?.coserName || '')

const backdropOpacity = computed(() => {
  if (pullDownY.value <= 0) return 0.96
  return Math.max(0.35, 0.96 - pullDownY.value / 420)
})

const pullDownScale = computed(() => {
  if (pullDownY.value <= 0) return 1
  return Math.max(0.82, 1 - pullDownY.value / 1100)
})

const activeStreamTier = computed<VideoStreamTier>(() => {
  const item = currentItem.value
  if (!item || item.mediaType !== 'video') return 'direct'
  if (forceStreamTier.value !== null) return forceStreamTier.value
  return item.needsTranscode ? 'compat' : 'direct'
})

const isTranscodingStream = computed(() => activeStreamTier.value !== 'direct')

const streamTierBadgeLabel = computed(() => {
  if (activeStreamTier.value === 'direct') return '原码直出'
  if (activeStreamTier.value === 'h264') return 'H.264 转码'
  if (compatStrategy.value === 'remux') return '无损重封装'
  if (compatStrategy.value === 'vaapi_transcode') return '核显转码'
  return '兼容流'
})

const compatPreparingLabel = computed(() => {
  if (compatStrategy.value === 'remux') {
    return '正在无损重封装音视频轨道'
  }
  if (compatStrategy.value === 'vaapi_transcode') {
    return '正在通过 Intel 核显硬件转码兼容流'
  }
  return '正在构建跨平台兼容 MP4 视频流'
})

const knownVideoDuration = computed(() => {
  const item = currentItem.value
  if (!item || item.mediaType !== 'video') return 0
  return Math.max(0, item.durationSec || 0)
})

const effectiveVideoTime = computed(() => Math.max(0, videoRelativeTime.value))

const currentVideoSrc = computed(() => {
  const item = currentItem.value
  if (!item || item.mediaType !== 'video') return ''
  return mediaStreamUrl(item.id, activeStreamTier.value)
})

const videoEpisodes = computed(() =>
  props.items
    .map((item, idx) => ({ item, idx }))
    .filter((entry) => entry.item.mediaType === 'video'),
)

const currentVideoEpisodeOrder = computed(() => {
  const found = videoEpisodes.value.findIndex((entry) => entry.idx === currentIndex.value)
  return found >= 0 ? found + 1 : 0
})

const abLoopLabel = computed(() => {
  if (abLoopA.value !== null && abLoopB.value !== null) {
    return `AB ${formatDuration(abLoopA.value)}-${formatDuration(abLoopB.value)}`
  }
  if (abLoopA.value !== null) {
    return `A: ${formatDuration(abLoopA.value)} (设B)`
  }
  return 'AB 循环'
})

const currentExifData = computed<MediaExifResponse | null>(() => {
  const item = currentItem.value
  if (!item) return null
  return exifCache[item.id] ?? null
})

async function loadExifForCurrent() {
  const item = currentItem.value
  if (!item || exifCache[item.id]) return
  exifLoading.value = true
  try {
    exifCache[item.id] = await fetchMediaExif(item.id)
  } catch {
    // ignore exif fetch failure
  } finally {
    exifLoading.value = false
  }
}

function toggleExifPanel() {
  showExifPanel.value = !showExifPanel.value
  if (showExifPanel.value) {
    showSimilarPanel.value = false
    loadExifForCurrent()
  }
}

const currentSimilarKey = computed(() => {
  const item = currentItem.value
  if (!item) return ''
  return `${item.id}:${similarCrossAlbumOnly.value ? 'cross' : 'all'}`
})

const currentSimilarItems = computed<ScoredMediaWithContext[]>(() => {
  const k = currentSimilarKey.value
  return k ? (similarCache[k] ?? []) : []
})

async function loadSimilarForCurrent(force = false) {
  const item = currentItem.value
  const key = currentSimilarKey.value
  if (!item || !key) return
  if (!force && similarCache[key]) return

  similarLoading.value = true
  similarError.value = ''
  try {
    const res = await fetchSimilarMedia(item.id, {
      limit: 24,
      crossAlbumOnly: similarCrossAlbumOnly.value,
    })
    similarCache[key] = res.items
  } catch (err) {
    similarError.value = err instanceof Error ? err.message : '离线 AI 相似推荐暂不可用'
  } finally {
    similarLoading.value = false
  }
}

function toggleSimilarPanel() {
  showSimilarPanel.value = !showSimilarPanel.value
  if (showSimilarPanel.value) {
    showExifPanel.value = false
    void loadSimilarForCurrent()
  }
}

async function handleToggleSimilarItemFav(sim: ScoredMediaWithContext) {
  const res = await toggleMediaFavorite(sim.id)
  sim.isFavorite = res.isFavorite
}

function handleSelectSimilarItem(sim: ScoredMediaWithContext) {
  const localIdx = props.items.findIndex((it) => it.id === sim.id)
  if (localIdx >= 0) {
    goTo(localIdx)
    return
  }
  emit('close')
  router.push(`/albums/${sim.albumId}`)
}

watch([currentItem, similarCrossAlbumOnly], () => {
  if (showSimilarPanel.value) {
    void loadSimilarForCurrent()
  }
})

function clearCompatPollTimer() {
  if (compatPollTimer) {
    clearTimeout(compatPollTimer)
    compatPollTimer = null
  }
}

async function ensureCurrentVideoPrepared(isFallback = false) {
  clearCompatPollTimer()
  compatErrorMsg.value = ''

  const item = currentItem.value
  const tier = activeStreamTier.value
  if (!item || item.mediaType !== 'video' || tier === 'direct') {
    compatReady.value = true
    compatProgressPct.value = 100
    return
  }

  compatReady.value = false
  compatProgressPct.value = Math.max(2, compatProgressPct.value)
  const seq = ++compatReqSeq
  const mode: 'compat' | 'h264' = tier === 'h264' ? 'h264' : 'compat'

  const pollOnce = async (firstCall: boolean) => {
    try {
      const res = await prepareMediaStream(item.id, mode, firstCall && isFallback)
      if (seq !== compatReqSeq) return
      if (res.strategy && res.strategy !== 'cached') {
        compatStrategy.value = res.strategy
      }
      if (res.status === 'ready') {
        if (firstCall && isFallback) {
          item.needsTranscode = true
        }
        compatProgressPct.value = 100
        compatReady.value = true
        return
      }
      if (res.status === 'failed') {
        compatErrorMsg.value = res.error || '构建兼容视频流失败'
        return
      }
      compatProgressPct.value = Math.max(3, Math.min(98, res.progressPct || 5))
      compatPollTimer = setTimeout(() => {
        void pollOnce(false)
      }, 450)
    } catch (err) {
      if (seq !== compatReqSeq) return
      compatErrorMsg.value = err instanceof Error ? err.message : '准备兼容视频流失败'
    }
  }

  await pollOnce(true)
}

function prepareVideoSessionForCurrent() {
  videoRelativeTime.value = 0
  abLoopA.value = null
  abLoopB.value = null
  pendingResumeSec = null
  compatProgressPct.value = 0
  compatStrategy.value = 'remux'
  compatErrorMsg.value = ''
  clearVideoHoldSpeed()
  void ensureCurrentVideoPrepared(false)
}

function mediaImageSrc(item: MediaItem, isActiveSlide: boolean): string {
  if (item.mediaType !== 'image') return mediaThumbUrl(item.id)
  if (isActiveSlide && useOriginal.value) {
    return mediaOriginalUrl(item.id)
  }
  return mediaPreviewUrl(item.id)
}

function mediaLoadKey(item: MediaItem, isActiveSlide: boolean): string {
  const origFlag = isActiveSlide && useOriginal.value ? 'orig' : 'prev'
  return `${item.id}-${origFlag}`
}

function markMediaLoaded(item: MediaItem, isActiveSlide: boolean) {
  loadedKeys.add(mediaLoadKey(item, isActiveSlide))
}

function isMediaLoaded(item: MediaItem, isActiveSlide: boolean): boolean {
  return loadedKeys.has(mediaLoadKey(item, isActiveSlide))
}

function isFilmstripActive(idx: number): boolean {
  if (idx === currentIndex.value) return true
  return canPairSpreadAt(currentIndex.value) && idx === currentIndex.value + 1
}

function showToast(msg: string) {
  toastMessage.value = msg
  if (toastTimer) clearTimeout(toastTimer)
  toastTimer = setTimeout(() => {
    toastMessage.value = ''
  }, 2200)
}

function toggleDualPageMode() {
  dualPageMode.value = !dualPageMode.value
  if (typeof window !== 'undefined') {
    try {
      window.localStorage.setItem(DUAL_PAGE_STORAGE_KEY, dualPageMode.value ? '1' : '0')
    } catch {
      // ignore storage error
    }
  }
  if (dualPageMode.value && scale.value > 1) {
    resetTransform(false)
  }
  showToast(
    dualPageMode.value
      ? '已开启双页画册模式（相邻竖图自动并排，横图独占单屏）'
      : '已切换为单页画廊模式',
  )
}

function cycleSlideshowSpeed() {
  const nextVal: 3 | 5 | 8 = slideshowSec.value === 3 ? 5 : slideshowSec.value === 5 ? 8 : 3
  slideshowSec.value = nextVal
  if (typeof window !== 'undefined') {
    try {
      window.localStorage.setItem(SLIDESHOW_INTERVAL_KEY, String(nextVal))
    } catch {
      // ignore storage error
    }
  }
  if (slideshowPlaying.value) {
    stopSlideshow()
    startSlideshow()
  }
  showToast(`幻灯片轮播间隔：${nextVal} 秒`)
}

function resetTransform(animated = false) {
  isZoomTransition.value = animated
  scale.value = 1
  translateX.value = 0
  translateY.value = 0
  if (animated) {
    setTimeout(() => {
      isZoomTransition.value = false
    }, 200)
  }
}

// 若上一段滑页过渡尚未结束，立即无损结算到位（保障连续快划或连按方向键丝滑不丢帧）
function settlePendingTrackAnimation() {
  if (trackAnimTimer) {
    clearTimeout(trackAnimTimer)
    trackAnimTimer = null
  }
  isTrackAnimating.value = false
  if (pendingTargetIndex !== null) {
    const target = pendingTargetIndex
    pendingTargetIndex = null
    flushCurrentVideoProgress()
    trackOffsetX.value = 0
    currentIndex.value = target
  }
}

// 带 GPU 阻尼滑轨动画翻到相邻上一屏(-1)或下一屏(+1)
function animateStep(dir: -1 | 1, startFromCurrentOffset = false) {
  settlePendingTrackAnimation()
  const targetIdx = dir === -1 ? prevStepIndex.value : nextStepIndex.value
  if (targetIdx === null || targetIdx < 0 || targetIdx >= props.items.length) {
    if (dir === 1 && slideshowPlaying.value) {
      stopSlideshow()
    }
    if (dir === 1 && props.allowSwitchWebtoon) {
      showControls.value = true
      if (props.nextAlbum) {
        showToast(`已至末页，可点击右下角连看下一期《${props.nextAlbum.themeTitle}》`)
      }
    }
    snapBackTrack()
    return
  }

  if (scale.value > 1) {
    resetTransform(false)
  }
  if (!startFromCurrentOffset) {
    trackOffsetX.value = 0
  }

  pendingTargetIndex = targetIdx
  requestAnimationFrame(() => {
    isTrackAnimating.value = true
    trackOffsetX.value = -dir * slideStride.value
    trackAnimTimer = setTimeout(() => {
      settlePendingTrackAnimation()
    }, SWIPE_ANIM_MS)
  })
}

function snapBackTrack() {
  if (trackAnimTimer) {
    clearTimeout(trackAnimTimer)
    trackAnimTimer = null
  }
  pendingTargetIndex = null
  isTrackAnimating.value = true
  trackOffsetX.value = 0
  trackAnimTimer = setTimeout(() => {
    isTrackAnimating.value = false
  }, 220)
}

function goTo(idx: number) {
  if (props.items.length === 0) return
  settlePendingTrackAnimation()
  const clamped = Math.max(0, Math.min(props.items.length - 1, idx))
  if (clamped === currentIndex.value) return
  if (clamped === nextStepIndex.value) {
    animateStep(1)
    return
  }
  if (clamped === prevStepIndex.value) {
    animateStep(-1)
    return
  }
  flushCurrentVideoProgress()
  trackOffsetX.value = 0
  currentIndex.value = clamped
}

function prev() {
  if (prevStepIndex.value !== null) {
    animateStep(-1)
  }
}

function next() {
  if (nextStepIndex.value !== null) {
    animateStep(1)
  } else {
    if (slideshowPlaying.value) {
      stopSlideshow()
    }
    if (props.allowSwitchWebtoon) {
      showControls.value = true
    }
  }
}

function preloadNeighbors(idx: number) {
  for (const offset of [-3, -2, -1, 1, 2, 3, 4]) {
    const target = props.items[idx + offset]
    if (target && target.mediaType === 'image') {
      const preImg = new Image()
      preImg.decoding = 'async'
      preImg.src = mediaPreviewUrl(target.id)
      preImg.onload = () => {
        loadedKeys.add(`${target.id}-prev`)
      }
    }
  }
}

function scrollFilmstripToActive() {
  nextTick(() => {
    const container = filmstripRef.value
    if (!container) return
    const activeBtn = container.querySelector<HTMLElement>(`[data-idx="${currentIndex.value}"]`)
    if (!activeBtn) return
    const targetLeft =
      activeBtn.offsetLeft - container.clientWidth / 2 + activeBtn.clientWidth / 2
    container.scrollTo({ left: Math.max(0, targetLeft), behavior: 'smooth' })
  })
}

function emitEffectivePageProgress(idx: number) {
  // 双页并排时，若右页已是整套最后一张，以右页上报阅读进度确保整套正确标记为已读完
  const reportIdx = canPairSpreadAt(idx) ? idx + 1 : idx
  const item = props.items[reportIdx] ?? props.items[idx]
  if (item) {
    emit('pageChange', reportIdx, item)
  }
}

watch(currentIndex, (idx) => {
  resetTransform(false)
  useOriginal.value = false
  forceStreamTier.value = null
  lastSavedVideoSec = 0
  prepareVideoSessionForCurrent()
  if (showExifPanel.value) {
    loadExifForCurrent()
  }
  preloadNeighbors(idx)
  scrollFilmstripToActive()
  emitEffectivePageProgress(idx)
})

async function handleToggleFavorite(target?: MediaItem) {
  const item = target ?? currentItem.value
  if (!item) return
  const res = await toggleMediaFavorite(item.id)
  item.isFavorite = res.isFavorite
  showToast(res.isFavorite ? '已加入单张精选墙' : '已从精选墙移除')
}

async function handleSetAlbumCover() {
  const item = currentItem.value
  const aid = effectiveAlbumId.value
  if (!item || !aid) return
  await patchAlbum(aid, { coverMediaId: item.id })
  uiSyncStore.patchAlbumCache(aid, { coverMediaId: item.id })
  emit('coverUpdated', item.id)
  showToast('已设为当前套图封面')
}

async function handleSetCoserAvatar() {
  const item = currentItem.value
  const cid = effectiveCoserId.value
  if (!item || !cid) return
  await patchCoser(cid, { avatarMediaId: item.id })
  uiSyncStore.patchCoserCache(cid, { avatarMediaId: item.id })
  emit('avatarUpdated', item.id)
  showToast('已设为 Coser 头像')
}

function zoomBy(delta: number) {
  isZoomTransition.value = true
  const nextScale = Math.min(5, Math.max(1, Number((scale.value + delta).toFixed(2))))
  scale.value = nextScale
  if (nextScale === 1) {
    translateX.value = 0
    translateY.value = 0
  }
  setTimeout(() => {
    isZoomTransition.value = false
  }, 160)
}

function toggleDoubleZoom() {
  if (currentItem.value?.mediaType !== 'image') return
  if (scale.value > 1) {
    resetTransform(true)
  } else {
    isZoomTransition.value = true
    scale.value = 2.5
    setTimeout(() => {
      isZoomTransition.value = false
    }, 200)
  }
}

// 兼容鼠标滚轮缩放、Mac 触控板双指捏合缩放与双指横向翻页
function onWheel(e: WheelEvent) {
  // 1. Mac 触控板双指捏合缩放（ctrlKey = true）
  if (e.ctrlKey) {
    if (currentItem.value?.mediaType === 'image') {
      e.preventDefault()
      isZoomTransition.value = false
      const nextScale = Math.min(5, Math.max(1, scale.value - e.deltaY * 0.015))
      scale.value = Number(nextScale.toFixed(3))
      if (scale.value === 1) {
        translateX.value = 0
        translateY.value = 0
      }
    }
    return
  }

  // 2. 未放大状态下，Mac 触控板双指横向滑动翻页
  if (scale.value <= 1 && Math.abs(e.deltaX) > Math.abs(e.deltaY) * 1.25) {
    e.preventDefault()
    const now = performance.now()
    if (now < wheelCooldownUntil) return

    wheelAccumX += e.deltaX
    if (wheelResetTimer) clearTimeout(wheelResetTimer)
    wheelResetTimer = setTimeout(() => {
      wheelAccumX = 0
    }, 160)

    if (wheelAccumX > 52) {
      wheelAccumX = 0
      wheelCooldownUntil = now + 300
      next()
    } else if (wheelAccumX < -52) {
      wheelAccumX = 0
      wheelCooldownUntil = now + 300
      prev()
    }
    return
  }

  // 3. 常规鼠标纵向滚轮缩放图片
  if (currentItem.value?.mediaType === 'image' && Math.abs(e.deltaY) > 4) {
    e.preventDefault()
    zoomBy(e.deltaY < 0 ? 0.25 : -0.25)
  }
}

function onFilmstripWheel(e: WheelEvent) {
  const el = filmstripRef.value
  if (!el) return
  if (Math.abs(e.deltaY) > Math.abs(e.deltaX)) {
    el.scrollLeft += e.deltaY
  } else {
    el.scrollLeft += e.deltaX
  }
}

function isInteractiveMediaControlTarget(target: EventTarget | null): boolean {
  if (!(target instanceof HTMLElement)) return false
  return Boolean(target.closest('button, a, select, input, label, video'))
}

function recordVelocitySample(x: number, y: number) {
  const now = performance.now()
  velocitySamples.push({ x, y, t: now })
  const cutoff = now - 100
  while (velocitySamples.length > 2 && velocitySamples[0].t < cutoff) {
    velocitySamples.shift()
  }
}

function computeReleaseVelocity(): { vx: number; vy: number } {
  if (velocitySamples.length < 2) return { vx: 0, vy: 0 }
  const first = velocitySamples[0]
  const last = velocitySamples[velocitySamples.length - 1]
  const dt = last.t - first.t
  if (dt <= 4) return { vx: 0, vy: 0 }
  return {
    vx: (last.x - first.x) / dt,
    vy: (last.y - first.y) / dt,
  }
}

function applyRubberBandOffset(dx: number): number {
  const atFirst = prevStepIndex.value === null && dx > 0
  const atLast = nextStepIndex.value === null && dx < 0
  if (atFirst || atLast) {
    return dx * 0.28
  }
  return dx
}

function beginSinglePointer(x: number, y: number) {
  settlePendingTrackAnimation()
  isPullAnimating.value = false
  isZoomTransition.value = false
  pointerActive = true
  pointerStartX = x
  pointerStartY = y
  startTransX = translateX.value
  startTransY = translateY.value
  movedDistance = 0
  velocitySamples = []
  recordVelocitySample(x, y)

  if (scale.value > 1) {
    gestureAxis = 'pan'
  } else {
    gestureAxis = 'undetermined'
  }
}

function moveSinglePointer(x: number, y: number, preventDefault?: () => void) {
  if (!pointerActive) return
  const dx = x - pointerStartX
  const dy = y - pointerStartY
  movedDistance = Math.hypot(dx, dy)
  recordVelocitySample(x, y)

  if (gestureAxis === 'pan') {
    preventDefault?.()
    translateX.value = startTransX + dx
    translateY.value = startTransY + dy
    return
  }

  if (gestureAxis === 'undetermined') {
    if (movedDistance < 8) return
    if (Math.abs(dx) >= Math.abs(dy) * 0.85) {
      gestureAxis = 'x'
    } else if (dy > 0 && Math.abs(dy) > Math.abs(dx) * 1.2) {
      gestureAxis = 'y'
    } else {
      return
    }
  }

  if (gestureAxis === 'x') {
    preventDefault?.()
    isTrackAnimating.value = false
    trackOffsetX.value = applyRubberBandOffset(dx)
  } else if (gestureAxis === 'y') {
    preventDefault?.()
    pullDownY.value = Math.max(0, dy * 0.85)
  }
}

function endSinglePointer(endX: number, endY: number) {
  if (!pointerActive) return
  pointerActive = false
  recordVelocitySample(endX, endY)

  const dx = endX - pointerStartX
  const { vx, vy } = computeReleaseVelocity()
  const axis = gestureAxis
  gestureAxis = 'none'

  if (axis === 'x') {
    const threshold = Math.min(160, Math.max(52, stageWidth.value * 0.17))
    const wantNext = dx < -threshold || (dx < -22 && vx < -0.32)
    const wantPrev = dx > threshold || (dx > 22 && vx > 0.32)

    if (wantNext && nextStepIndex.value !== null) {
      animateStep(1, true)
    } else if (wantPrev && prevStepIndex.value !== null) {
      animateStep(-1, true)
    } else {
      if (wantNext && nextStepIndex.value === null && props.allowSwitchWebtoon) {
        showControls.value = true
      }
      snapBackTrack()
    }
    return
  }

  if (axis === 'y') {
    if (pullDownY.value > 115 || (pullDownY.value > 45 && vy > 0.55)) {
      emit('close')
    } else {
      isPullAnimating.value = true
      pullDownY.value = 0
      setTimeout(() => {
        isPullAnimating.value = false
      }, 220)
    }
  }
}

// 桌面鼠标拖拽（放大态漫游 + 未放大态左右拖拽翻页）
function onMouseDown(e: MouseEvent) {
  if (e.button !== 0 || isInteractiveMediaControlTarget(e.target)) return
  e.preventDefault()
  beginSinglePointer(e.clientX, e.clientY)
}

function onMouseMove(e: MouseEvent) {
  if (!pointerActive) return
  moveSinglePointer(e.clientX, e.clientY, () => e.preventDefault())
}

function onMouseUp(e: MouseEvent) {
  if (!pointerActive) return
  endSinglePointer(e.clientX, e.clientY)
}

function onStageClick(e: MouseEvent) {
  if (movedDistance > 6) return
  if (isInteractiveMediaControlTarget(e.target)) return
  showControls.value = !showControls.value
}

function getTouchDist(t1: Touch, t2: Touch): number {
  return Math.hypot(t1.clientX - t2.clientX, t1.clientY - t2.clientY)
}

function onTouchStart(e: TouchEvent) {
  if (e.touches.length === 2) {
    pointerActive = false
    gestureAxis = 'pinch'
    isZoomTransition.value = false
    if (trackOffsetX.value !== 0) {
      snapBackTrack()
    }
    pullDownY.value = 0
    initialPinchDist = getTouchDist(e.touches[0], e.touches[1])
    initialPinchScale = scale.value
    return
  }

  if (e.touches.length === 1) {
    if (
      currentItem.value?.mediaType === 'video' &&
      e.target instanceof HTMLElement &&
      e.target.closest('video')
    ) {
      const rect = e.target.getBoundingClientRect()
      if (e.touches[0].clientY > rect.bottom - 56) {
        return
      }
    }

    const t = e.touches[0]
    const now = Date.now()
    if (
      currentItem.value?.mediaType === 'image' &&
      now - lastTapAt < 250 &&
      Math.hypot(t.clientX - pointerStartX, t.clientY - pointerStartY) < 28
    ) {
      toggleDoubleZoom()
      lastTapAt = 0
      pointerActive = false
      gestureAxis = 'none'
      return
    }
    lastTapAt = now
    beginSinglePointer(t.clientX, t.clientY)
  }
}

function onTouchMove(e: TouchEvent) {
  if (e.touches.length === 2 && initialPinchDist > 0 && currentItem.value?.mediaType === 'image') {
    e.preventDefault()
    const dist = getTouchDist(e.touches[0], e.touches[1])
    const nextScale = Math.min(4.5, Math.max(1, (dist / initialPinchDist) * initialPinchScale))
    scale.value = nextScale
    if (nextScale === 1) {
      translateX.value = 0
      translateY.value = 0
    }
    return
  }

  if (e.touches.length === 1 && pointerActive) {
    const t = e.touches[0]
    moveSinglePointer(t.clientX, t.clientY, () => {
      if (e.cancelable) e.preventDefault()
    })
  }
}

function onTouchEnd(e: TouchEvent) {
  if (e.touches.length < 2) {
    initialPinchDist = 0
  }
  if (gestureAxis === 'pinch') {
    if (e.touches.length === 0) {
      gestureAxis = 'none'
    }
    return
  }
  if (pointerActive && e.changedTouches.length >= 1) {
    const t = e.changedTouches[0]
    endSinglePointer(t.clientX, t.clientY)
  }
}

function startSlideshow() {
  slideshowPlaying.value = true
  slideshowTimer = setInterval(() => {
    next()
  }, slideshowSec.value * 1000)
}

function toggleSlideshow() {
  if (slideshowPlaying.value) {
    stopSlideshow()
  } else {
    startSlideshow()
  }
}

function stopSlideshow() {
  slideshowPlaying.value = false
  if (slideshowTimer) {
    clearInterval(slideshowTimer)
    slideshowTimer = null
  }
}

function onVideoLoadedMetadata() {
  const item = currentItem.value
  const el = getActiveVideoEl()
  syncVideoPlaybackRate(el)
  if (!item || !el) return

  const resumeTarget =
    pendingResumeSec !== null && pendingResumeSec > 1
      ? pendingResumeSec
      : item.lastPositionSec > 2
        ? item.lastPositionSec
        : 0
  const isSwitchResume = pendingResumeSec !== null
  pendingResumeSec = null

  if (resumeTarget > 1 && (!el.duration || resumeTarget < el.duration - 2.5)) {
    try {
      el.currentTime = resumeTarget
      videoRelativeTime.value = resumeTarget
      if (!isSwitchResume) {
        showToast(`已从上次进度 ${formatDuration(resumeTarget)} 继续播放`)
      }
    } catch {
      // ignore initial seek error
    }
  }
  el.play()
    .then(() => {
      syncVideoPlaybackRate(el)
    })
    .catch(() => {})
}

function onVideoRateChange() {
  const el = getActiveVideoEl() as
    | (HTMLVideoElement & { webkitDisplayingFullscreen?: boolean })
    | null
  if (!el) return
  // 若用户在 iOS 原生全屏播放器菜单中主动切换了倍速，反向同步回界面状态
  if (el.webkitDisplayingFullscreen && !tempSpeedBoost.value && el.playbackRate > 0) {
    playbackRate.value = Number(el.playbackRate.toFixed(2))
    return
  }
  // 内联播放时若 WebKit 因加载或寻址将倍速重置回 1.0，自动恢复当前设定倍速
  if (el.readyState >= 1 && Math.abs(el.playbackRate - effectivePlaybackRate.value) > 0.01) {
    syncVideoPlaybackRate(el)
  }
}

function toggleVideoPlayPause() {
  const el = getActiveVideoEl()
  if (!el) return
  if (el.paused) {
    el.play()
      .then(() => {
        syncVideoPlaybackRate(el)
      })
      .catch(() => {})
  } else {
    el.pause()
    showControls.value = true
  }
}

function seekVideoTo(targetAbsSec: number) {
  const item = currentItem.value
  if (!item || item.mediaType !== 'video') return
  const el = getActiveVideoEl()
  const maxDur = el?.duration || knownVideoDuration.value || 0
  let clamped = Math.max(0, targetAbsSec)
  if (maxDur > 1) {
    clamped = Math.min(maxDur - 0.4, clamped)
  }

  if (el) {
    el.currentTime = clamped
    videoRelativeTime.value = clamped
    syncVideoPlaybackRate(el)
  }
}

function seekVideoBy(deltaSec: number) {
  seekVideoTo(effectiveVideoTime.value + deltaSec)
}

function toggleManualTranscode() {
  const curTier = activeStreamTier.value
  const resumeAt = effectiveVideoTime.value
  if (resumeAt > 1) {
    pendingResumeSec = Number(resumeAt.toFixed(2))
  }

  if (curTier === 'direct') {
    forceStreamTier.value = 'compat'
    showToast('已切换至兼容视频流（无损重封装 / 核显硬件加速）')
  } else if (curTier === 'compat') {
    forceStreamTier.value = 'h264'
    showToast('已切换至强制 H.264 兼容转码流')
  } else {
    forceStreamTier.value = currentItem.value?.needsTranscode ? 'compat' : 'direct'
    showToast(
      forceStreamTier.value === 'direct' ? '已切换回原码直出' : '已切换回默认兼容视频流',
    )
  }
  videoRelativeTime.value = 0
  void ensureCurrentVideoPrepared(false)
}

function cycleAbLoop() {
  const cur = effectiveVideoTime.value
  if (abLoopA.value === null) {
    abLoopA.value = cur
    showToast(`已设循环起点 A：${formatDuration(cur)}（再点一次设终点 B）`)
  } else if (abLoopB.value === null) {
    if (cur <= abLoopA.value + 0.5) {
      abLoopA.value = null
      showToast('终点需晚于起点，已重置 AB 循环')
      return
    }
    abLoopB.value = cur
    showToast(`已开启 AB 区间循环：${formatDuration(abLoopA.value)} ~ ${formatDuration(cur)}`)
  } else {
    abLoopA.value = null
    abLoopB.value = null
    showToast('已关闭 AB 区间循环')
  }
}

function clearVideoSingleTapTimer() {
  if (videoSingleTapTimer) {
    clearTimeout(videoSingleTapTimer)
    videoSingleTapTimer = null
  }
}

function clearVideoHoldSpeed() {
  if (videoHoldTimer) {
    clearTimeout(videoHoldTimer)
    videoHoldTimer = null
  }
  if (tempSpeedBoost.value) {
    tempSpeedBoost.value = false
    syncVideoPlaybackRate()
  }
}

// iPhone / iPad 视频上半屏透明手势层：
// 在 touchstart 同步调用 preventDefault() 彻底阻断 iOS Safari 长按系统放大镜与实况文本识字，
// 同时完整支持长按临时倍速 (2.0x/3.0x)、双击左右快退/快进 10 秒、单击播放/暂停及左右滑翻页/下拉关闭。
function onVideoOverlayTouchStart(e: TouchEvent) {
  if (e.cancelable) {
    e.preventDefault()
  }
  e.stopPropagation()

  if (e.touches.length !== 1) {
    clearVideoHoldSpeed()
    clearVideoSingleTapTimer()
    pointerActive = false
    gestureAxis = 'none'
    return
  }

  const t = e.touches[0]
  videoTouchStartX = t.clientX
  videoTouchStartY = t.clientY
  videoTouchMoved = false
  videoHoldTriggered = false
  beginSinglePointer(t.clientX, t.clientY)

  if (videoHoldTimer) clearTimeout(videoHoldTimer)
  videoHoldTimer = setTimeout(() => {
    videoHoldTimer = null
    if (videoTouchMoved) return
    videoHoldTriggered = true
    pointerActive = false
    gestureAxis = 'none'
    const el = getActiveVideoEl()
    if (el && !el.paused) {
      clearVideoSingleTapTimer()
      tempSpeedBoost.value = true
      syncVideoPlaybackRate(el)
    }
  }, 260)
}

function onVideoOverlayTouchMove(e: TouchEvent) {
  if (e.cancelable) {
    e.preventDefault()
  }
  e.stopPropagation()

  if (e.touches.length !== 1) {
    clearVideoHoldSpeed()
    return
  }

  const t = e.touches[0]
  const dist = Math.hypot(t.clientX - videoTouchStartX, t.clientY - videoTouchStartY)

  // 已进入长按倍速快进态时，容忍手指微幅晃动，持续保持倍速直至松手
  if (tempSpeedBoost.value || videoHoldTriggered) {
    return
  }

  if (dist > 12) {
    videoTouchMoved = true
    if (videoHoldTimer) {
      clearTimeout(videoHoldTimer)
      videoHoldTimer = null
    }
    clearVideoSingleTapTimer()
  }

  if (pointerActive) {
    moveSinglePointer(t.clientX, t.clientY)
  }
}

function onVideoOverlayTouchEnd(e: TouchEvent) {
  if (e.cancelable) {
    e.preventDefault()
  }
  e.stopPropagation()

  if (videoHoldTimer) {
    clearTimeout(videoHoldTimer)
    videoHoldTimer = null
  }

  // 1. 若刚结束长按倍速手势，松手立即恢复原设定倍速，不触发单击暂停
  if (tempSpeedBoost.value || videoHoldTriggered) {
    videoHoldTriggered = false
    clearVideoHoldSpeed()
    pointerActive = false
    gestureAxis = 'none'
    return
  }

  const changed = e.changedTouches[0]
  const endX = changed ? changed.clientX : videoTouchStartX
  const endY = changed ? changed.clientY : videoTouchStartY

  // 2. 若已发生滑动切页或下拉关闭手势，交给滑轨状态机结算
  if (videoTouchMoved || (pointerActive && (gestureAxis === 'x' || gestureAxis === 'y'))) {
    endSinglePointer(endX, endY)
    return
  }

  pointerActive = false
  gestureAxis = 'none'

  // 3. 轻点手势：识别左右区域双击快退/快进 10 秒与单击播放/暂停
  const target = e.currentTarget as HTMLElement | null
  const rect = target?.getBoundingClientRect()
  const now = Date.now()

  if (rect && now - lastVideoTapAt < 260 && Math.abs(endX - lastVideoTapX) < 56) {
    clearVideoSingleTapTimer()
    lastVideoTapAt = 0
    const relX = (endX - rect.left) / Math.max(1, rect.width)
    if (relX < 0.36) {
      seekVideoBy(-10)
      showToast('⏪ 快退 10 秒')
      return
    }
    if (relX > 0.64) {
      seekVideoBy(10)
      showToast('⏩ 快进 10 秒')
      return
    }
    toggleVideoPlayPause()
    return
  }

  lastVideoTapAt = now
  lastVideoTapX = endX

  const el = getActiveVideoEl()
  if (!el) return

  // 暂停态下在 touchend 用户手势栈内同步调用 play()，确保 100% 满足 iOS Safari 音频解锁规范
  if (el.paused) {
    el.play()
      .then(() => {
        syncVideoPlaybackRate(el)
      })
      .catch(() => {})
    return
  }

  // 播放态下延迟 210ms 确认非双击后再暂停，保证双击快进全程连贯不卡顿
  clearVideoSingleTapTimer()
  videoSingleTapTimer = setTimeout(() => {
    videoSingleTapTimer = null
    const activeEl = getActiveVideoEl()
    if (activeEl && !activeEl.paused) {
      activeEl.pause()
      showControls.value = true
    }
  }, 210)
}

function onVideoOverlayTouchCancel(e: TouchEvent) {
  e.stopPropagation()
  videoHoldTriggered = false
  clearVideoHoldSpeed()
  clearVideoSingleTapTimer()
  if (pointerActive) {
    pointerActive = false
    gestureAxis = 'none'
    snapBackTrack()
    pullDownY.value = 0
  }
}

function onVideoTimeUpdate() {
  const item = currentItem.value
  const el = getActiveVideoEl()
  if (!item || !el) return
  videoRelativeTime.value = el.currentTime
  const absSec = el.currentTime

  if (abLoopA.value !== null && abLoopB.value !== null && absSec >= abLoopB.value) {
    seekVideoTo(abLoopA.value)
    return
  }

  if (Math.abs(absSec - lastSavedVideoSec) >= 5) {
    lastSavedVideoSec = absSec
    item.lastPositionSec = absSec
    updateMediaProgress(item.id, absSec).catch(() => {})
  }
}

function flushCurrentVideoProgress() {
  const item = currentItem.value
  const el = getActiveVideoEl()
  if (!item || item.mediaType !== 'video' || !el) return
  const absSec = el.currentTime
  if (absSec > 1) {
    item.lastPositionSec = absSec
    updateMediaProgress(item.id, absSec).catch(() => {})
  }
}

function handleVideoError() {
  const item = currentItem.value
  if (!item || item.mediaType !== 'video') return

  const resumeAt = effectiveVideoTime.value || item.lastPositionSec || 0
  if (resumeAt > 1 && (!item.durationSec || resumeAt < item.durationSec - 2.5)) {
    pendingResumeSec = Number(resumeAt.toFixed(2))
  }

  if (activeStreamTier.value === 'direct') {
    forceStreamTier.value = 'compat'
    void ensureCurrentVideoPrepared(true)
    return
  }
  if (activeStreamTier.value === 'compat') {
    forceStreamTier.value = 'h264'
    void ensureCurrentVideoPrepared(true)
    return
  }
  compatErrorMsg.value = '当前视频编码无法在此浏览器解码，建议下载原文件使用本地播放器观看'
}

function handleVideoEnded() {
  const item = currentItem.value
  if (item) {
    item.lastPositionSec = 0
    updateMediaProgress(item.id, 0).catch(() => {})
  }
  if (!autoPlayNextVideo.value) return
  for (let i = currentIndex.value + 1; i < props.items.length; i++) {
    if (props.items[i].mediaType === 'video') {
      goTo(i)
      return
    }
  }
}

function applyPlaybackRate(rate: number, silent = false) {
  if (!Number.isFinite(rate) || rate <= 0) return
  playbackRate.value = rate
  syncVideoPlaybackRate()
  if (!silent) {
    showToast(`播放倍速：${formatRateLabel(rate)}`)
  }
}

function cyclePlaybackRate() {
  const idx = PLAYBACK_RATE_OPTIONS.findIndex((r) => Math.abs(r - playbackRate.value) < 0.01)
  const nextRate = PLAYBACK_RATE_OPTIONS[(idx + 1) % PLAYBACK_RATE_OPTIONS.length]
  applyPlaybackRate(nextRate)
}

function onKeyDown(e: KeyboardEvent) {
  switch (e.key) {
    case 'Escape':
      emit('close')
      break
    case 'ArrowLeft':
      if (currentItem.value?.mediaType === 'image') {
        prev()
      } else if (currentItem.value?.mediaType === 'video') {
        e.preventDefault()
        seekVideoBy(-5)
      }
      break
    case 'a':
    case 'A':
      if (currentItem.value?.mediaType === 'image') prev()
      break
    case 'ArrowRight':
      if (currentItem.value?.mediaType === 'image') {
        next()
      } else if (currentItem.value?.mediaType === 'video') {
        e.preventDefault()
        seekVideoBy(5)
      }
      break
    case 'd':
    case 'D':
      if (currentItem.value?.mediaType === 'image') next()
      break
    case 'i':
    case 'I':
      toggleExifPanel()
      break
    case 'v':
    case 'V':
      toggleSimilarPanel()
      break
    case 's':
    case 'S':
    case 'f':
    case 'F':
      handleToggleFavorite()
      break
    case 'l':
    case 'L':
      if (currentItem.value) {
        showPlaylistPicker.value = true
      }
      break
    case 'o':
    case 'O':
      if (currentItem.value?.mediaType === 'image') {
        useOriginal.value = !useOriginal.value
      }
      break
    case 'p':
    case 'P':
      if (stageWidth.value >= 768 && currentItem.value?.mediaType === 'image') {
        toggleDualPageMode()
      }
      break
    case 'm':
    case 'M':
      if (props.allowSwitchWebtoon) {
        emit('switchToWebtoon', currentIndex.value)
      }
      break
    case ' ':
      if (currentItem.value?.mediaType === 'image') {
        e.preventDefault()
        toggleSlideshow()
      } else if (currentItem.value?.mediaType === 'video') {
        e.preventDefault()
        toggleVideoPlayPause()
      }
      break
  }
}

onMounted(() => {
  lockedBodyScrollY = window.scrollY
  document.body.style.overflow = 'hidden'
  window.addEventListener('keydown', onKeyDown)
  window.addEventListener('mousemove', onMouseMove)
  window.addEventListener('mouseup', onMouseUp)

  if (stageRef.value) {
    stageWidth.value = stageRef.value.clientWidth || window.innerWidth
    stageResizeObserver = new ResizeObserver((entries) => {
      const w = entries[0]?.contentRect.width
      if (w && w > 0) {
        stageWidth.value = w
      }
    })
    stageResizeObserver.observe(stageRef.value)
  }

  prepareVideoSessionForCurrent()
  preloadNeighbors(currentIndex.value)
  scrollFilmstripToActive()
  emitEffectivePageProgress(currentIndex.value)
})

onBeforeUnmount(() => {
  clearCompatPollTimer()
  clearVideoHoldSpeed()
  clearVideoSingleTapTimer()
  if (trackAnimTimer) clearTimeout(trackAnimTimer)
  if (wheelResetTimer) clearTimeout(wheelResetTimer)
  stageResizeObserver?.disconnect()
  flushCurrentVideoProgress()
  document.body.style.overflow = ''
  if (Math.abs(window.scrollY - lockedBodyScrollY) > 2) {
    window.scrollTo(0, lockedBodyScrollY)
  }
  window.removeEventListener('keydown', onKeyDown)
  window.removeEventListener('mousemove', onMouseMove)
  window.removeEventListener('mouseup', onMouseUp)
  stopSlideshow()
  if (toastTimer) clearTimeout(toastTimer)
})
</script>

<template>
  <div
    class="no-ios-callout h-dvh-full fixed inset-x-0 top-0 z-50 flex select-none flex-col backdrop-blur-sm transition-colors duration-150"
    :style="{ backgroundColor: `rgba(0, 0, 0, ${backdropOpacity})` }"
  >
    <!-- 顶部浮动反馈 Toast -->
    <div
      v-if="toastMessage"
      class="pointer-events-none fixed left-1/2 top-20 z-50 -translate-x-1/2 rounded-full border border-white/15 bg-zinc-900/95 px-4 py-1.5 text-xs font-medium text-white shadow-xl backdrop-blur-md"
    >
      {{ toastMessage }}
    </div>

    <!-- 顶部悬浮控制栏（适配 iPhone 顶部安全区，单行紧凑防换行） -->
    <header
      v-show="showControls"
      class="pt-safe-header z-20 flex items-center justify-between gap-2 border-b border-white/10 bg-black/80 px-3 pb-2.5 backdrop-blur-md sm:px-5"
    >
      <div class="flex min-w-0 flex-1 items-center gap-2.5">
        <button
          type="button"
          class="inline-flex shrink-0 items-center gap-1 rounded-xl bg-white/10 px-2.5 py-2 text-xs font-medium text-zinc-100 transition hover:bg-white/20 hover:text-white active:scale-95"
          title="返回 (Esc / 单指下滑)"
          @click="emit('close')"
        >
          <ArrowLeft class="h-4 w-4" />
          <span class="hidden sm:inline">返回</span>
        </button>

        <div class="min-w-0 flex-1">
          <div class="flex items-center gap-1.5 sm:gap-2">
            <span class="truncate text-xs font-medium text-zinc-200 sm:text-sm">
              {{ currentItem?.albumTitle || albumTitle }}
            </span>

            <!-- 跨套图混排画廊模式（随机神图流 / 单张精选墙）：顶栏一键穿越进原套图或 Coser 主页 -->
            <RouterLink
              v-if="isCrossAlbumGallery && currentItem?.albumId"
              :to="`/albums/${currentItem.albumId}`"
              class="inline-flex shrink-0 items-center gap-1 rounded-md bg-accent/25 px-2 py-0.5 text-[11px] font-medium text-accent transition hover:bg-accent hover:text-white"
              @click="emit('close')"
            >
              <span>进原套图</span>
              <ExternalLink class="h-3 w-3" />
            </RouterLink>

            <RouterLink
              v-if="isCrossAlbumGallery && effectiveCoserId && effectiveCoserName"
              :to="`/cosers/${effectiveCoserId}`"
              class="hidden shrink-0 items-center gap-1 rounded-md border border-white/15 bg-white/10 px-2 py-0.5 text-[11px] text-zinc-200 transition hover:border-accent hover:text-accent sm:inline-flex"
              @click="emit('close')"
            >
              <Users class="h-3 w-3" />
              <span>{{ effectiveCoserName }}</span>
            </RouterLink>
          </div>

          <div v-if="currentItem" class="flex items-center gap-1.5 text-[11px] text-zinc-400">
            <span class="shrink-0 font-mono text-white">
              {{ pageIndicatorText }}
            </span>
            <span v-if="effectiveCoserName" class="truncate text-zinc-300">
              · {{ effectiveCoserName }}
            </span>
            <span class="hidden truncate sm:inline">· {{ currentItem.fileName }}</span>
            <span v-if="currentItem.width && currentItem.height" class="hidden md:inline">
              · {{ currentItem.width }}×{{ currentItem.height }}
            </span>
          </div>
        </div>
      </div>

      <!-- 右侧工具按钮组 -->
      <div v-if="currentItem" class="flex shrink-0 items-center gap-1.5 sm:gap-2">
        <button
          type="button"
          class="inline-flex items-center gap-1 rounded-xl border px-2.5 py-1.5 text-xs font-medium transition"
          :class="
            currentItem.isFavorite
              ? 'border-rose-500 bg-rose-500/20 text-rose-300'
              : 'border-white/15 bg-white/10 text-zinc-200 hover:bg-white/20'
          "
          title="收藏/取消收藏当前单图或视频 (S / F)"
          @click="handleToggleFavorite()"
        >
          <Heart class="h-3.5 w-3.5" :class="{ 'fill-current text-rose-400': currentItem.isFavorite }" />
          <span class="hidden sm:inline">{{ currentItem.isFavorite ? '已精选' : '精选' }}</span>
        </button>

        <button
          type="button"
          class="inline-flex items-center gap-1 rounded-xl border border-white/15 bg-white/10 px-2.5 py-1.5 text-xs font-medium text-zinc-200 transition hover:border-accent hover:bg-accent/20 hover:text-white"
          title="将当前画面收入自定义主题画册 (快捷键 L)"
          @click="showPlaylistPicker = true"
        >
          <FolderKanban class="h-3.5 w-3.5" />
          <span class="hidden sm:inline">入册</span>
        </button>

        <button
          v-if="effectiveAlbumId"
          type="button"
          class="hidden items-center gap-1 rounded-xl border border-white/15 bg-white/5 px-2.5 py-1.5 text-xs text-zinc-300 transition hover:bg-white/15 hover:text-white lg:inline-flex"
          title="将当前画面设为套图封面"
          @click="handleSetAlbumCover"
        >
          <ImagePlus class="h-3.5 w-3.5" />
          <span>设封面</span>
        </button>

        <button
          v-if="effectiveCoserId"
          type="button"
          class="hidden items-center gap-1 rounded-xl border border-white/15 bg-white/5 px-2.5 py-1.5 text-xs text-zinc-300 transition hover:bg-white/15 hover:text-white xl:inline-flex"
          title="将当前画面设为 Coser 头像"
          @click="handleSetCoserAvatar"
        >
          <UserCheck class="h-3.5 w-3.5" />
          <span>设头像</span>
        </button>

        <button
          v-if="allowSwitchWebtoon"
          type="button"
          class="inline-flex items-center gap-1.5 rounded-xl border border-white/15 bg-white/10 px-2.5 py-1.5 text-xs font-medium text-zinc-100 transition hover:border-accent hover:bg-accent"
          title="切换至条漫连续下拉模式 (M)"
          @click="emit('switchToWebtoon', currentIndex)"
        >
          <ScrollText class="h-3.5 w-3.5" />
          <span class="hidden sm:inline">条漫</span>
        </button>

        <!-- 图片专属工具 -->
        <template v-if="currentItem.mediaType === 'image'">
          <!-- 桌面宽屏双页画册并排开关 (P) -->
          <button
            type="button"
            class="hidden items-center gap-1 rounded-xl border px-2.5 py-1.5 text-xs font-medium transition md:inline-flex"
            :class="
              dualPageMode
                ? 'border-accent bg-accent/20 text-accent'
                : 'border-white/15 bg-white/5 text-zinc-300 hover:bg-white/15'
            "
            title="切换双页画册并排模式 (快捷键 P：相邻竖图并排，横图独占单屏)"
            @click="toggleDualPageMode"
          >
            <BookOpen class="h-3.5 w-3.5" />
            <span>{{ dualPageMode ? '双页' : '单页' }}</span>
          </button>

          <button
            type="button"
            class="inline-flex items-center gap-1 rounded-xl border px-2.5 py-1.5 text-xs font-medium transition"
            :class="
              useOriginal
                ? 'border-amber-400 bg-amber-400/20 text-amber-300'
                : 'border-white/15 bg-white/5 text-zinc-300 hover:bg-white/15'
            "
            title="切换 4K 原始大图 (O)"
            @click="useOriginal = !useOriginal"
          >
            <Sparkles class="h-3.5 w-3.5" />
            <span>{{ useOriginal ? `原图 (${formatBytes(currentItem.fileSizeBytes)})` : 'HD' }}</span>
          </button>

          <button
            type="button"
            class="hidden rounded-xl bg-white/10 p-2 text-zinc-300 hover:bg-white/20 hover:text-white sm:inline-flex"
            title="缩小"
            @click="zoomBy(-0.25)"
          >
            <ZoomOut class="h-4 w-4" />
          </button>
          <button
            type="button"
            class="hidden rounded-xl bg-white/10 p-2 text-zinc-300 hover:bg-white/20 hover:text-white sm:inline-flex"
            title="放大"
            @click="zoomBy(0.25)"
          >
            <ZoomIn class="h-4 w-4" />
          </button>
          <button
            v-if="scale > 1"
            type="button"
            class="rounded-xl bg-white/10 p-2 text-zinc-300 hover:bg-white/20 hover:text-white"
            title="复位缩放"
            @click="resetTransform(true)"
          >
            <RotateCcw class="h-4 w-4" />
          </button>

          <div class="inline-flex items-center overflow-hidden rounded-xl border border-white/15 bg-white/10">
            <button
              type="button"
              class="p-2 transition"
              :class="
                slideshowPlaying
                  ? 'bg-accent text-white'
                  : 'text-zinc-300 hover:bg-white/15 hover:text-white'
              "
              title="幻灯片自动播放 (Space)"
              @click="toggleSlideshow"
            >
              <Pause v-if="slideshowPlaying" class="h-4 w-4" />
              <Play v-else class="h-4 w-4" />
            </button>
            <button
              type="button"
              class="hidden border-l border-white/10 px-2 py-1.5 font-mono text-[11px] text-zinc-300 transition hover:bg-white/15 hover:text-white sm:inline-block"
              title="点击切换幻灯片播放间隔 (3s / 5s / 8s)"
              @click="cycleSlideshowSpeed"
            >
              {{ slideshowSec }}s
            </button>
          </div>
        </template>

        <!-- 视频专属工具 -->
        <template v-else>
          <button
            v-if="videoEpisodes.length > 1"
            type="button"
            class="inline-flex items-center gap-1 rounded-xl border px-2.5 py-1.5 text-xs font-medium transition"
            :class="
              showEpisodeDrawer
                ? 'border-accent bg-accent/20 text-accent'
                : 'border-white/15 bg-white/10 text-zinc-200 hover:bg-white/20'
            "
            title="同套/当前列表视频选集切换"
            @click="showEpisodeDrawer = !showEpisodeDrawer"
          >
            <Film class="h-3.5 w-3.5" />
            <span>选集 {{ currentVideoEpisodeOrder }}/{{ videoEpisodes.length }}</span>
          </button>

          <button
            type="button"
            class="hidden rounded-xl border px-2.5 py-1.5 text-xs font-medium transition sm:inline-flex"
            :class="
              abLoopA !== null
                ? 'border-amber-400 bg-amber-400/20 text-amber-300'
                : 'border-white/15 bg-white/5 text-zinc-300 hover:bg-white/15'
            "
            title="设置 AB 区间循环播放"
            @click="cycleAbLoop"
          >
            {{ abLoopLabel }}
          </button>

          <!-- 手机端紧凑一键切换倍速按钮；桌面端保留下拉框 -->
          <button
            type="button"
            class="rounded-xl border px-2 py-1.5 font-mono text-xs font-medium transition sm:hidden"
            :class="
              playbackRate !== 1
                ? 'border-amber-400 bg-amber-400/20 text-amber-300'
                : 'border-white/15 bg-white/10 text-zinc-200'
            "
            title="点击循环切换播放倍速"
            @click="cyclePlaybackRate"
          >
            {{ formatRateLabel(playbackRate) }}
          </button>

          <select
            :value="playbackRate"
            class="hidden rounded-xl border px-2 py-1.5 text-xs outline-none transition sm:inline-block"
            :class="
              playbackRate !== 1
                ? 'border-amber-400 bg-zinc-900 text-amber-300'
                : 'border-white/15 bg-zinc-900 text-zinc-200'
            "
            @change="applyPlaybackRate(Number(($event.target as HTMLSelectElement).value))"
          >
            <option v-for="rateOpt in PLAYBACK_RATE_OPTIONS" :key="rateOpt" :value="rateOpt">
              {{ formatRateLabel(rateOpt) }}
            </option>
          </select>

          <button
            type="button"
            class="hidden rounded-xl border px-2.5 py-1.5 text-xs font-medium transition sm:inline-flex"
            :class="
              isTranscodingStream
                ? 'border-emerald-400 bg-emerald-400/20 text-emerald-300'
                : 'border-white/15 bg-white/5 text-zinc-300 hover:bg-white/15'
            "
            title="点击切换播放源档位（原码直出 / 无损重封装兼容流 / 强制 H.264 转码）"
            @click="toggleManualTranscode"
          >
            {{ streamTierBadgeLabel }}
          </button>
        </template>

        <button
          type="button"
          class="inline-flex items-center gap-1 rounded-xl border px-2.5 py-1.5 text-xs font-medium transition"
          :class="
            showSimilarPanel
              ? 'border-purple-400 bg-purple-500/25 text-purple-200'
              : 'border-white/15 bg-white/10 text-zinc-200 hover:border-purple-400/60 hover:text-purple-200'
          "
          title="查找跨库相似构图与色调神图 (快捷键 V)"
          @click="toggleSimilarPanel"
        >
          <WandSparkles class="h-3.5 w-3.5 text-purple-300" />
          <span class="hidden sm:inline">相似</span>
        </button>

        <button
          type="button"
          class="rounded-xl border p-2 transition"
          :class="
            showExifPanel
              ? 'border-accent bg-accent/20 text-accent'
              : 'border-transparent bg-white/10 text-zinc-300 hover:bg-white/20 hover:text-white'
          "
          title="查看相机 EXIF 拍摄参数与文件详情 (快捷键 I)"
          @click="toggleExifPanel"
        >
          <Info class="h-4 w-4" />
        </button>

        <a
          :href="mediaOriginalUrl(currentItem.id, true)"
          download
          class="rounded-xl bg-white/10 p-2 text-zinc-300 transition hover:bg-white/20 hover:text-white"
          title="下载原文件"
        >
          <Download class="h-4 w-4" />
        </a>
      </div>
    </header>

    <!-- 中央画布舞台区：GPU 硬件加速三槽位跟手虚拟画轨 -->
    <div
      ref="stageRef"
      class="relative flex flex-1 touch-none items-center justify-center overflow-hidden"
      @wheel="onWheel"
      @mousedown="onMouseDown"
      @click="onStageClick"
      @touchstart="onTouchStart"
      @touchmove="onTouchMove"
      @touchend="onTouchEnd"
      @touchcancel="onTouchEnd"
    >
      <button
        v-if="prevStepIndex !== null"
        type="button"
        class="absolute left-3 z-20 hidden rounded-full bg-black/60 p-3 text-zinc-200 ring-1 ring-white/15 backdrop-blur-md transition hover:bg-accent hover:text-white md:inline-flex"
        @click.stop="prev"
      >
        <ChevronLeft class="h-6 w-6" />
      </button>

      <button
        v-if="nextStepIndex !== null"
        type="button"
        class="absolute right-3 z-20 hidden rounded-full bg-black/60 p-3 text-zinc-200 ring-1 ring-white/15 backdrop-blur-md transition hover:bg-accent hover:text-white md:inline-flex"
        @click.stop="next"
      >
        <ChevronRight class="h-6 w-6" />
      </button>

      <!-- 三联轨道容器：承载横向跟手位移与下拉关闭手势 -->
      <div
        class="relative h-full w-full will-change-transform"
        :style="{
          transform: `translate3d(${trackOffsetX}px, ${pullDownY}px, 0) scale(${pullDownScale})`,
          transition: isTrackAnimating
            ? `transform ${SWIPE_ANIM_MS}ms cubic-bezier(0.22, 1, 0.36, 1)`
            : isPullAnimating
              ? 'transform 220ms cubic-bezier(0.22, 1, 0.36, 1)'
              : 'none',
        }"
      >
        <div
          v-for="slide in virtualSlides"
          :key="`slide-${slide.index}-${slide.item.id}-${slide.secondaryItem?.id ?? 'single'}`"
          class="absolute inset-0 flex items-center justify-center overflow-hidden"
          :style="{
            transform: `translate3d(${slide.offset * slideStride}px, 0, 0)`,
          }"
        >
          <!-- 模式 A：双页画册并排跨页（左页贴右中缝 + 右页贴左中缝） -->
          <template v-if="slide.item.mediaType === 'image' && slide.secondaryItem">
            <div class="flex h-full w-full items-center justify-center gap-2 px-4">
              <!-- 左页 -->
              <div class="relative flex h-full min-w-0 flex-1 items-center justify-end">
                <div
                  v-if="!isMediaLoaded(slide.item, slide.offset === 0)"
                  class="pointer-events-none absolute inset-0 flex items-center justify-center"
                >
                  <RefreshCw class="h-6 w-6 animate-spin text-zinc-500" />
                </div>
                <img
                  :src="mediaImageSrc(slide.item, slide.offset === 0)"
                  :alt="slide.item.fileName"
                  decoding="async"
                  draggable="false"
                  class="max-h-full max-w-full rounded-l-sm object-contain transition-opacity duration-150"
                  :class="isMediaLoaded(slide.item, slide.offset === 0) ? 'opacity-100' : 'opacity-45'"
                  @load="markMediaLoaded(slide.item, slide.offset === 0)"
                />
              </div>

              <!-- 右页 -->
              <div class="relative flex h-full min-w-0 flex-1 items-center justify-start">
                <div
                  v-if="!isMediaLoaded(slide.secondaryItem, slide.offset === 0)"
                  class="pointer-events-none absolute inset-0 flex items-center justify-center"
                >
                  <RefreshCw class="h-6 w-6 animate-spin text-zinc-500" />
                </div>
                <img
                  :src="mediaImageSrc(slide.secondaryItem, slide.offset === 0)"
                  :alt="slide.secondaryItem.fileName"
                  decoding="async"
                  draggable="false"
                  class="max-h-full max-w-full rounded-r-sm object-contain transition-opacity duration-150"
                  :class="
                    isMediaLoaded(slide.secondaryItem, slide.offset === 0)
                      ? 'opacity-100'
                      : 'opacity-45'
                  "
                  @load="markMediaLoaded(slide.secondaryItem, slide.offset === 0)"
                />
                <button
                  v-if="slide.offset === 0 && showControls"
                  type="button"
                  class="absolute bottom-3 left-3 rounded-lg p-1.5 backdrop-blur-md transition"
                  :class="
                    slide.secondaryItem.isFavorite
                      ? 'bg-rose-500 text-white'
                      : 'bg-black/60 text-zinc-200 hover:bg-rose-500 hover:text-white'
                  "
                  title="精选右页图片"
                  @click.stop="handleToggleFavorite(slide.secondaryItem)"
                >
                  <Heart
                    class="h-3.5 w-3.5"
                    :class="{ 'fill-current': slide.secondaryItem.isFavorite }"
                  />
                </button>
              </div>
            </div>
          </template>

          <!-- 模式 B：常规单张图片槽位（含前后预解码驻留面板） -->
          <template v-else-if="slide.item.mediaType === 'image'">
            <div
              v-if="!isMediaLoaded(slide.item, slide.offset === 0)"
              class="pointer-events-none absolute inset-0 flex items-center justify-center"
            >
              <RefreshCw class="h-7 w-7 animate-spin text-zinc-400" />
            </div>

            <img
              :src="mediaImageSrc(slide.item, slide.offset === 0)"
              :alt="slide.item.fileName"
              decoding="async"
              draggable="false"
              class="max-h-full max-w-full object-contain will-change-transform"
              :class="[
                isMediaLoaded(slide.item, slide.offset === 0) ? 'opacity-100' : 'opacity-45',
                'cursor-grab active:cursor-grabbing',
              ]"
              :style="
                slide.offset === 0
                  ? {
                      transform: `translate3d(${translateX}px, ${translateY}px, 0) scale(${scale})`,
                      transition: isZoomTransition
                        ? 'transform 180ms cubic-bezier(0.22, 1, 0.36, 1), opacity 120ms ease'
                        : 'opacity 120ms ease',
                    }
                  : {
                      transition: 'opacity 120ms ease',
                    }
              "
              @load="markMediaLoaded(slide.item, slide.offset === 0)"
              @dblclick.stop="slide.offset === 0 && toggleDoubleZoom()"
            />
          </template>

          <!-- 模式 C：视频槽位（支持转码时间轴精准拖拽寻址、选集抽屉、AB 循环与触屏无放大镜长按倍速/双击快进） -->
          <template v-else-if="slide.item.mediaType === 'video'">
            <div
              v-if="slide.offset === 0"
              class="no-ios-callout relative flex h-full w-full max-w-5xl flex-col items-center justify-center px-2 py-3"
              @contextmenu.prevent
            >
              <!-- 长按临时倍速动效浮标 -->
              <div
                v-if="tempSpeedBoost"
                class="pointer-events-none absolute top-6 z-30 inline-flex items-center gap-1.5 rounded-full border border-amber-400/40 bg-black/80 px-3.5 py-1 text-xs font-semibold text-amber-300 shadow-lg backdrop-blur-md"
              >
                <Play class="h-3.5 w-3.5 fill-current" />
                <span>{{ formatRateLabel(effectivePlaybackRate) }} 倍速快进中</span>
              </div>

              <!-- 视频画面与触屏上半屏透明手势层包裹盒 -->
              <div
                class="no-ios-callout relative flex w-full items-center justify-center"
                @contextmenu.prevent
              >
                <!-- 兼容视频流构建进度海报遮罩（无损重封装 ~2s 或 Intel 核显硬件转码实时百分比，彻底避免 iOS Safari 连接超时） -->
                <div
                  v-if="!compatReady || compatErrorMsg"
                  class="relative flex max-h-[66vh] min-h-[15rem] w-full items-center justify-center overflow-hidden rounded-xl border border-white/10 bg-zinc-950 shadow-2xl"
                >
                  <img
                    :src="mediaThumbUrl(slide.item.id)"
                    :alt="slide.item.fileName"
                    draggable="false"
                    class="max-h-[66vh] w-full object-contain opacity-35 blur-[2px]"
                  />

                  <div
                    class="absolute inset-0 flex flex-col items-center justify-center bg-black/55 px-6 text-center backdrop-blur-sm"
                  >
                    <template v-if="compatErrorMsg">
                      <p class="max-w-md text-xs font-medium text-rose-300">
                        {{ compatErrorMsg }}
                      </p>
                      <div class="mt-3 flex items-center gap-2.5">
                        <button
                          type="button"
                          class="rounded-xl bg-white/15 px-3.5 py-1.5 text-xs font-medium text-white transition hover:bg-white/25"
                          @click.stop="ensureCurrentVideoPrepared(false)"
                        >
                          重试构建
                        </button>
                        <a
                          :href="mediaOriginalUrl(slide.item.id, true)"
                          download
                          class="rounded-xl bg-accent px-3.5 py-1.5 text-xs font-medium text-white transition hover:opacity-90"
                          @click.stop
                        >
                          下载原视频
                        </a>
                      </div>
                    </template>

                    <template v-else>
                      <RefreshCw class="h-7 w-7 animate-spin text-emerald-400" />
                      <div class="mt-3 text-xs font-semibold text-white sm:text-sm">
                        {{ compatPreparingLabel }}
                      </div>
                      <div class="mt-1 text-[11px] text-zinc-400">
                        完成后即支持原生拖拽进度条与任意倍速播放，二次打开零等待秒播
                      </div>
                      <div class="mt-3.5 h-1.5 w-56 max-w-full overflow-hidden rounded-full bg-white/15">
                        <div
                          class="h-full rounded-full bg-emerald-400 transition-all duration-300"
                          :style="{ width: `${Math.max(6, compatProgressPct)}%` }"
                        />
                      </div>
                      <div class="mt-1.5 font-mono text-[11px] text-emerald-300">
                        {{ compatProgressPct }}%
                      </div>
                    </template>
                  </div>
                </div>

                <template v-else>
                  <video
                    :ref="(el) => bindActiveVideoEl(el, slide.offset === 0)"
                    :key="`${slide.item.id}-${activeStreamTier}`"
                    :src="currentVideoSrc"
                    :poster="mediaThumbUrl(slide.item.id)"
                    controls
                    autoplay
                    playsinline
                    webkit-playsinline
                    class="no-ios-callout max-h-[66vh] w-full rounded-xl bg-black shadow-2xl"
                    @contextmenu.prevent
                    @loadedmetadata="onVideoLoadedMetadata"
                    @loadeddata="syncVideoPlaybackRate()"
                    @canplay="syncVideoPlaybackRate()"
                    @play="syncVideoPlaybackRate()"
                    @playing="syncVideoPlaybackRate()"
                    @seeked="syncVideoPlaybackRate()"
                    @ratechange="onVideoRateChange"
                    @timeupdate="onVideoTimeUpdate"
                    @pause="flushCurrentVideoProgress"
                    @error="handleVideoError"
                    @ended="handleVideoEnded"
                  />

                  <!-- 触屏端上半屏透明手势触控层（留出底部 56px 原生控制栏直通，阻断 iOS Safari 长按放大镜） -->
                  <div
                    class="touch-video-gesture-layer no-ios-callout absolute inset-x-0 bottom-14 top-0 z-10 touch-none"
                    @contextmenu.prevent
                    @touchstart="onVideoOverlayTouchStart"
                    @touchmove="onVideoOverlayTouchMove"
                    @touchend="onVideoOverlayTouchEnd"
                    @touchcancel="onVideoOverlayTouchCancel"
                  />
                </template>
              </div>

              <!-- 同套 / 当前播放队列多视频选集抽屉 -->
              <div
                v-if="showEpisodeDrawer && videoEpisodes.length > 1"
                class="smooth-x-scroll mt-2 flex w-full items-center gap-2 overflow-x-auto rounded-xl border border-white/10 bg-zinc-950/90 p-2 backdrop-blur-md"
                @mousedown.stop
                @touchstart.stop
                @touchmove.stop
              >
                <button
                  v-for="(ep, epIdx) in videoEpisodes"
                  :key="ep.item.id"
                  type="button"
                  class="flex w-44 shrink-0 items-center gap-2 rounded-lg border p-1.5 text-left transition"
                  :class="
                    ep.idx === currentIndex
                      ? 'border-accent bg-accent/20 text-white'
                      : 'border-white/10 bg-white/5 text-zinc-300 hover:bg-white/10'
                  "
                  @click="goTo(ep.idx)"
                >
                  <img
                    :src="mediaThumbUrl(ep.item.id)"
                    :alt="ep.item.fileName"
                    loading="lazy"
                    class="h-10 w-14 shrink-0 rounded object-cover"
                  />
                  <div class="min-w-0 flex-1">
                    <div class="truncate text-[11px] font-medium">
                      P{{ epIdx + 1 }} · {{ ep.item.fileName }}
                    </div>
                    <div class="mt-0.5 font-mono text-[10px] text-emerald-300">
                      {{ ep.item.durationSec ? formatDuration(ep.item.durationSec) : 'VIDEO' }}
                    </div>
                  </div>
                </button>
              </div>

              <!-- 视频下方单手拇指快捷倍速分段栏与辅助开关（iPhone 竖屏零伸手一触即达） -->
              <div
                class="mt-2.5 flex flex-wrap items-center justify-center gap-2 text-xs"
                @click.stop
                @mousedown.stop
                @touchstart.stop
                @touchmove.stop
                @touchend.stop
              >
                <div class="inline-flex items-center rounded-xl border border-white/15 bg-zinc-900/90 p-0.5 backdrop-blur-md">
                  <button
                    v-for="rateOpt in PLAYBACK_RATE_OPTIONS"
                    :key="`pill-${rateOpt}`"
                    type="button"
                    class="rounded-lg px-2 py-1 font-mono text-[11px] font-medium transition"
                    :class="
                      Math.abs(playbackRate - rateOpt) < 0.01
                        ? rateOpt === 1
                          ? 'bg-white/20 text-white shadow-sm'
                          : 'bg-amber-400/25 text-amber-300 shadow-sm'
                        : 'text-zinc-400 hover:text-zinc-200'
                    "
                    @click="applyPlaybackRate(rateOpt)"
                  >
                    {{ formatRateLabel(rateOpt) }}
                  </button>
                </div>

                <button
                  type="button"
                  class="rounded-xl border px-2.5 py-1 text-[11px] font-medium transition sm:hidden"
                  :class="
                    abLoopA !== null
                      ? 'border-amber-400 bg-amber-400/20 text-amber-300'
                      : 'border-white/15 bg-zinc-900/90 text-zinc-300'
                  "
                  @click="cycleAbLoop"
                >
                  {{ abLoopLabel }}
                </button>

                <button
                  type="button"
                  class="rounded-xl border px-2.5 py-1 text-[11px] font-medium transition sm:hidden"
                  :class="
                    isTranscodingStream
                      ? 'border-emerald-400 bg-emerald-400/20 text-emerald-300'
                      : 'border-white/15 bg-zinc-900/90 text-zinc-300'
                  "
                  @click="toggleManualTranscode"
                >
                  {{ streamTierBadgeLabel }}
                </button>
              </div>

              <div
                class="mt-1.5 flex flex-wrap items-center justify-center gap-3 text-xs text-zinc-400"
                @click.stop
                @mousedown.stop
                @touchstart.stop
              >
                <span class="max-w-[14rem] truncate sm:max-w-xs">{{ slide.item.fileName }}</span>
                <span>{{ formatBytes(slide.item.fileSizeBytes) }}</span>
                <label class="inline-flex cursor-pointer items-center gap-1.5 text-zinc-300">
                  <input
                    v-model="autoPlayNextVideo"
                    type="checkbox"
                    class="rounded border-zinc-600 bg-zinc-800 text-accent focus:ring-0"
                  />
                  自动连播下一个视频
                </label>
              </div>
            </div>

            <div
              v-else
              class="relative flex h-full w-full items-center justify-center"
            >
              <img
                :src="mediaThumbUrl(slide.item.id)"
                :alt="slide.item.fileName"
                draggable="false"
                class="max-h-[76vh] max-w-full rounded-xl object-contain opacity-90"
              />
              <div class="pointer-events-none absolute flex h-14 w-14 items-center justify-center rounded-full bg-accent/90 text-white shadow-xl">
                <Play class="ml-0.5 h-6 w-6" />
              </div>
            </div>
          </template>
        </div>
      </div>

      <!-- 原片相机 EXIF 拍摄参数与物理规格浮层（快捷键 I） -->
      <aside
        v-if="showExifPanel && currentItem"
        class="absolute inset-x-3 bottom-16 z-30 max-h-[62vh] overflow-y-auto rounded-2xl border border-white/15 bg-zinc-950/92 p-4 text-xs shadow-2xl backdrop-blur-md sm:bottom-auto sm:left-auto sm:right-4 sm:top-4 sm:w-80"
        @click.stop
        @mousedown.stop
        @touchstart.stop
        @wheel.stop
      >
        <div class="flex items-center justify-between border-b border-white/10 pb-2.5">
          <span class="font-semibold text-white">拍摄参数与文件规格</span>
          <button
            type="button"
            class="rounded-lg p-1 text-zinc-400 hover:bg-white/10 hover:text-white"
            @click="showExifPanel = false"
          >
            <X class="h-4 w-4" />
          </button>
        </div>

        <div v-if="exifLoading && !currentExifData" class="py-6 text-center text-zinc-500">
          正在读取原片头部信息...
        </div>

        <div v-else class="mt-3 space-y-3.5">
          <!-- 相机与镜头信息 -->
          <div v-if="currentExifData?.exif.hasExif" class="space-y-2.5">
            <div v-if="currentExifData.exif.cameraMake || currentExifData.exif.cameraModel">
              <div class="text-[11px] text-zinc-500">相机机身</div>
              <div class="mt-0.5 font-medium text-white">
                {{
                  [currentExifData.exif.cameraMake, currentExifData.exif.cameraModel]
                    .filter(Boolean)
                    .join(' ')
                }}
              </div>
            </div>

            <div v-if="currentExifData.exif.lensModel">
              <div class="text-[11px] text-zinc-500">镜头型号</div>
              <div class="mt-0.5 font-medium text-zinc-100">{{ currentExifData.exif.lensModel }}</div>
            </div>

            <!-- 曝光四要素宫格 -->
            <div
              v-if="
                currentExifData.exif.focalLength ||
                currentExifData.exif.aperture ||
                currentExifData.exif.shutterSpeed ||
                currentExifData.exif.iso
              "
              class="grid grid-cols-2 gap-2 rounded-xl border border-white/10 bg-white/5 p-2.5 font-mono"
            >
              <div v-if="currentExifData.exif.focalLength">
                <div class="font-sans text-[10px] text-zinc-500">焦距</div>
                <div class="text-white">
                  {{ currentExifData.exif.focalLength }}
                  <span v-if="currentExifData.exif.focalLength35mm" class="text-[10px] text-zinc-400">
                    ({{ currentExifData.exif.focalLength35mm }})
                  </span>
                </div>
              </div>
              <div v-if="currentExifData.exif.aperture">
                <div class="font-sans text-[10px] text-zinc-500">光圈</div>
                <div class="text-amber-300">{{ currentExifData.exif.aperture }}</div>
              </div>
              <div v-if="currentExifData.exif.shutterSpeed">
                <div class="font-sans text-[10px] text-zinc-500">快门</div>
                <div class="text-sky-300">{{ currentExifData.exif.shutterSpeed }}</div>
              </div>
              <div v-if="currentExifData.exif.iso">
                <div class="font-sans text-[10px] text-zinc-500">感光度</div>
                <div class="text-emerald-300">ISO {{ currentExifData.exif.iso }}</div>
              </div>
            </div>

            <div class="space-y-1 text-[11px] text-zinc-400">
              <div v-if="currentExifData.exif.exposureBias" class="flex justify-between">
                <span>曝光补偿</span>
                <span class="font-mono text-zinc-200">{{ currentExifData.exif.exposureBias }}</span>
              </div>
              <div v-if="currentExifData.exif.colorSpace" class="flex justify-between">
                <span>色彩空间</span>
                <span class="text-zinc-200">{{ currentExifData.exif.colorSpace }}</span>
              </div>
              <div v-if="currentExifData.exif.flash" class="flex justify-between">
                <span>闪光灯</span>
                <span class="text-zinc-200">{{ currentExifData.exif.flash }}</span>
              </div>
              <div v-if="currentExifData.exif.software" class="flex justify-between gap-2">
                <span class="shrink-0">后期软件</span>
                <span class="truncate text-zinc-200">{{ currentExifData.exif.software }}</span>
              </div>
              <div v-if="currentExifData.exif.dateTimeOriginal" class="flex justify-between">
                <span>拍摄时间</span>
                <span class="font-mono text-zinc-200">{{ currentExifData.exif.dateTimeOriginal }}</span>
              </div>
            </div>
          </div>

          <div
            v-else-if="currentItem.mediaType === 'image' && currentExifData"
            class="rounded-xl border border-white/10 bg-white/5 px-3 py-2 text-[11px] text-zinc-400"
          >
            该图片已剥离或未包含相机 EXIF 拍摄参数
          </div>

          <!-- 物理文件与编码规格 -->
          <div class="space-y-1.5 border-t border-white/10 pt-2.5 text-[11px] text-zinc-400">
            <div class="flex justify-between">
              <span>分辨率</span>
              <span class="font-mono text-zinc-200">
                {{ currentItem.width && currentItem.height ? `${currentItem.width} × ${currentItem.height}` : '未知' }}
                <template v-if="currentExifData?.megapixels">
                  · {{ currentExifData.megapixels }}
                </template>
              </span>
            </div>
            <div class="flex justify-between">
              <span>文件大小</span>
              <span class="font-mono text-zinc-200">
                {{ formatBytes(currentItem.fileSizeBytes) }} ({{ currentItem.ext.toUpperCase() }})
              </span>
            </div>
            <div v-if="currentItem.mediaType === 'video'" class="flex justify-between">
              <span>音视频编码</span>
              <span class="font-mono uppercase text-emerald-300">
                {{ [currentItem.videoCodec, currentItem.audioCodec].filter(Boolean).join(' / ') || '未知' }}
              </span>
            </div>
            <div>
              <div class="text-zinc-500">源相对路径</div>
              <div class="mt-0.5 break-all rounded-lg bg-black/50 p-2 font-mono text-[10px] text-zinc-300">
                {{ currentItem.relPath }}
              </div>
            </div>
          </div>
        </div>
      </aside>

      <!-- Phase 5: 离线 AI 相似构图神图推荐抽屉 (快捷键 V) -->
      <aside
        v-if="showSimilarPanel && currentItem"
        class="absolute right-3 top-3 z-30 max-h-[calc(100%-1.5rem)] w-80 max-w-[calc(100vw-1.5rem)] overflow-y-auto rounded-2xl border border-purple-500/35 bg-zinc-950/92 p-4 text-xs text-zinc-200 shadow-2xl backdrop-blur-xl sm:right-4 sm:top-4 sm:w-96"
        @click.stop
        @mousedown.stop
        @touchstart.stop
        @wheel.stop
      >
        <div class="flex items-center justify-between border-b border-white/10 pb-2.5">
          <span class="inline-flex items-center gap-1.5 font-semibold text-white">
            <WandSparkles class="h-4 w-4 text-purple-400" />
            相似构图与穿搭神图
          </span>
          <button
            type="button"
            class="rounded-lg p-1 text-zinc-400 hover:bg-white/10 hover:text-white"
            @click="showSimilarPanel = false"
          >
            <X class="h-4 w-4" />
          </button>
        </div>

        <div class="mt-2.5 flex items-center justify-between gap-2">
          <div class="inline-flex items-center gap-1 rounded-xl border border-white/10 bg-white/5 p-0.5">
            <button
              type="button"
              class="rounded-lg px-2.5 py-1 text-[11px] font-medium transition"
              :class="
                similarCrossAlbumOnly
                  ? 'bg-purple-600 text-white'
                  : 'text-zinc-400 hover:text-zinc-200'
              "
              @click="similarCrossAlbumOnly = true"
            >
              跨套图挖宝
            </button>
            <button
              type="button"
              class="rounded-lg px-2.5 py-1 text-[11px] font-medium transition"
              :class="
                !similarCrossAlbumOnly
                  ? 'bg-purple-600 text-white'
                  : 'text-zinc-400 hover:text-zinc-200'
              "
              @click="similarCrossAlbumOnly = false"
            >
              含本套作品
            </button>
          </div>

          <button
            type="button"
            :disabled="similarLoading"
            class="rounded-lg p-1.5 text-zinc-400 transition hover:bg-white/10 hover:text-white disabled:opacity-50"
            title="刷新推荐"
            @click="loadSimilarForCurrent(true)"
          >
            <RefreshCw class="h-3.5 w-3.5" :class="{ 'animate-spin': similarLoading }" />
          </button>
        </div>

        <div v-if="similarLoading && currentSimilarItems.length === 0" class="py-10 text-center text-purple-300">
          正在实时比对 512 维多模态视觉特征...
        </div>
        <div
          v-else-if="similarError"
          class="mt-3 rounded-xl border border-rose-500/35 bg-rose-500/10 p-3 text-center text-rose-300"
        >
          {{ similarError }}
        </div>
        <div
          v-else-if="currentSimilarItems.length === 0"
          class="py-10 text-center text-zinc-500"
        >
          暂无其他高相似度视觉画面，待后台索引更多套图后将更丰富
        </div>
        <div v-else class="mt-3 grid grid-cols-2 gap-2.5">
          <div
            v-for="sim in currentSimilarItems"
            :key="sim.id"
            class="group relative flex flex-col overflow-hidden rounded-xl border border-white/10 bg-white/[0.04] transition hover:border-purple-400/60"
          >
            <div
              class="relative aspect-[3/4] w-full cursor-pointer overflow-hidden bg-zinc-900"
              @click="handleSelectSimilarItem(sim)"
            >
              <img
                :src="mediaThumbUrl(sim.id)"
                :alt="sim.fileName"
                loading="lazy"
                class="h-full w-full object-cover transition duration-300 group-hover:scale-105"
              />
              <span
                class="pointer-events-none absolute left-1.5 top-1.5 rounded bg-black/70 px-1.5 py-0.5 font-mono text-[10px] text-purple-300 backdrop-blur-sm"
              >
                {{ (sim.score * 100).toFixed(0) }}%
              </span>
              <button
                type="button"
                class="absolute right-1.5 top-1.5 rounded-md p-1 backdrop-blur-sm transition"
                :class="
                  sim.isFavorite
                    ? 'bg-rose-500 text-white'
                    : 'bg-black/60 text-zinc-200 opacity-80 hover:bg-rose-500 hover:text-white'
                "
                title="加入单张精选墙"
                @click.stop="handleToggleSimilarItemFav(sim)"
              >
                <Heart class="h-3 w-3" :class="{ 'fill-current': sim.isFavorite }" />
              </button>
            </div>
            <button
              type="button"
              class="truncate px-2 py-1.5 text-left text-[11px] text-zinc-300 hover:text-purple-300"
              :title="`${sim.coserName} · ${sim.albumTitle}`"
              @click="handleSelectSimilarItem(sim)"
            >
              <div class="truncate font-medium text-white">{{ sim.coserName }}</div>
              <div class="truncate text-[10px] text-zinc-400">{{ sim.albumTitle }}</div>
            </button>
          </div>
        </div>
      </aside>

      <!-- 末页无缝衔接浮层胶囊：翻到最后一张时自动浮现，一键连看下一期或随机下一套 -->
      <div
        v-if="allowSwitchWebtoon && isAtLastScreen && showControls"
        class=" absolute bottom-3 right-3 z-30 flex max-w-[calc(100vw-1.5rem)] flex-wrap items-center gap-2 rounded-2xl border border-white/15 bg-zinc-950/90 p-2.5 shadow-2xl backdrop-blur-md sm:bottom-4 sm:right-5"
        @click.stop
        @mousedown.stop
        @touchstart.stop
      >
        <span class="px-1 text-[11px] text-zinc-400">本套已至末页</span>

        <button
          v-if="nextAlbum"
          type="button"
          class="inline-flex max-w-[15rem] items-center gap-1.5 rounded-xl bg-accent px-3 py-1.5 text-xs font-semibold text-white shadow-lg shadow-accent/25 transition hover:bg-accent-hover sm:max-w-xs"
          @click="emit('navigateAlbum', nextAlbum.id)"
        >
          <span class="truncate">
            连看下一期：{{ nextAlbum.issueCode ? `${nextAlbum.issueCode} ` : '' }}{{ nextAlbum.themeTitle }}
          </span>
          <ArrowRight class="h-3.5 w-3.5 shrink-0" />
        </button>

        <button
          type="button"
          class="inline-flex items-center gap-1 rounded-xl border border-white/15 bg-white/10 px-2.5 py-1.5 text-xs font-medium text-zinc-200 transition hover:border-amber-400/60 hover:text-amber-300"
          title="随机抽取一套未读作品继续灯箱欣赏"
          @click="emit('randomNextAlbum')"
        >
          <Dices class="h-3.5 w-3.5 text-amber-400" />
          <span>随机下一套</span>
        </button>
      </div>
    </div>

    <!-- 底部控制与缩略图胶片容器：统一包裹 pb-safe-reader 避开 iPhone 底部导航条与手势热区 -->
    <footer
      v-show="
        showControls &&
        ((showFilmstrip && items.length > 1) ||
          (currentItem && (effectiveAlbumId || effectiveCoserId)))
      "
      class="pb-safe-reader z-20 border-t border-white/10 bg-black/85 backdrop-blur-md"
      @touchstart.stop
      @touchmove.stop
      @touchend.stop
    >
      <!-- 移动端快捷操作条（小屏专属：跨套图模式下提供进套图/进Coser；套图模式下提供设封面/设头像） -->
      <div
        v-if="currentItem"
        class="flex items-center justify-between gap-2 border-b border-white/5 px-3 py-1.5 text-[11px] text-zinc-300 md:hidden"
      >
        <button
          type="button"
          class="inline-flex shrink-0 items-center gap-1 rounded-lg bg-white/10 px-2.5 py-1 font-medium text-zinc-100 active:bg-white/20"
          @click="emit('close')"
        >
          <ArrowLeft class="h-3 w-3" />
          退出大图
        </button>

        <div v-if="isCrossAlbumGallery" class="flex min-w-0 items-center gap-1.5">
          <RouterLink
            v-if="effectiveCoserId && effectiveCoserName"
            :to="`/cosers/${effectiveCoserId}`"
            class="inline-flex max-w-[8.5rem] items-center gap-1 truncate rounded-lg bg-white/10 px-2.5 py-1 text-zinc-200 active:bg-white/20"
            @click="emit('close')"
          >
            <Users class="h-3 w-3 shrink-0" />
            <span class="truncate">{{ effectiveCoserName }}</span>
          </RouterLink>

          <RouterLink
            v-if="currentItem.albumId"
            :to="`/albums/${currentItem.albumId}`"
            class="inline-flex shrink-0 items-center gap-1 rounded-lg bg-accent/25 px-2.5 py-1 font-medium text-accent active:bg-accent active:text-white"
            @click="emit('close')"
          >
            <span>查看全套</span>
            <ExternalLink class="h-3 w-3" />
          </RouterLink>
        </div>

        <div v-else class="flex items-center gap-2">
          <button
            v-if="effectiveAlbumId"
            type="button"
            class="inline-flex items-center gap-1 rounded-lg bg-white/10 px-2.5 py-1 active:bg-white/20"
            @click="handleSetAlbumCover"
          >
            <ImagePlus class="h-3 w-3" />
            设套图封面
          </button>
          <button
            v-if="effectiveCoserId"
            type="button"
            class="inline-flex items-center gap-1 rounded-lg bg-white/10 px-2.5 py-1 active:bg-white/20"
            @click="handleSetCoserAvatar"
          >
            <UserCheck class="h-3 w-3" />
            设头像
          </button>
        </div>
      </div>

      <!-- 缩略图胶片条 -->
      <div
        v-if="showFilmstrip && items.length > 1"
        ref="filmstripRef"
        class="smooth-x-scroll flex items-center gap-2 overflow-x-auto px-3 pt-2"
        @wheel.prevent="onFilmstripWheel"
      >
        <button
          v-for="(item, idx) in items"
          :key="item.id"
          :data-idx="idx"
          type="button"
          class="relative h-14 w-11 shrink-0 overflow-hidden rounded-lg border-2 transition"
          :class="
            isFilmstripActive(idx)
              ? 'border-accent ring-2 ring-accent/40'
              : 'border-transparent opacity-55 hover:opacity-90'
          "
          @click="goTo(idx)"
        >
          <img
            :src="mediaThumbUrl(item.id)"
            :alt="item.fileName"
            loading="lazy"
            class="h-full w-full object-cover"
          />
          <Heart
            v-if="item.isFavorite"
            class="absolute right-0.5 top-0.5 h-3 w-3 fill-rose-500 text-rose-500"
          />
          <span
            v-if="item.mediaType === 'video'"
            class="absolute inset-x-0 bottom-0 bg-accent/90 text-center text-[9px] font-bold text-white"
          >
            {{ item.durationSec ? formatDuration(item.durationSec) : 'VID' }}
          </span>
        </button>
      </div>
    </footer>

    <!-- 灯箱内一键收入主题画册弹窗 -->
    <PlaylistPickerModal
      v-if="currentItem"
      :open="showPlaylistPicker"
      :media-ids="[currentItem.id]"
      :summary-label="`将「${currentItem.fileName}」收入主题画册`"
      @close="showPlaylistPicker = false"
      @added="(name) => showToast(`已收入主题画册「${name}」`)"
    />
  </div>
</template>
