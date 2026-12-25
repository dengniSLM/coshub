<script setup lang="ts">
import { onActivated, onBeforeUnmount, onDeactivated, onMounted, ref } from 'vue'
import { useRouter } from 'vue-router'
import { ArrowLeft, ArrowUp } from '@lucide/vue'
import { smartBack } from '@/stores/uiSync'

const props = withDefaults(
  defineProps<{
    /** 是否显示「← 返回」主按钮（二级详情页开启，一级列表页仅展示回顶） */
    showBack?: boolean
    /** 当前页面在移动端是否显示全局底部 Tab 栏（用于计算避让高度） */
    hasBottomTab?: boolean
    /** 向下滚动超过多少像素后浮现 */
    threshold?: number
    /** 无历史记录直达时的安全兜底返回路径 */
    fallbackPath?: string
  }>(),
  {
    showBack: false,
    hasBottomTab: false,
    threshold: 220,
    fallbackPath: '/',
  },
)

const router = useRouter()
const visible = ref(false)
let listening = false

function updateVisibility() {
  visible.value = window.scrollY > props.threshold
}

function attachListener() {
  if (listening || typeof window === 'undefined') return
  window.addEventListener('scroll', updateVisibility, { passive: true })
  listening = true
  updateVisibility()
}

function detachListener() {
  if (!listening || typeof window === 'undefined') return
  window.removeEventListener('scroll', updateVisibility)
  listening = false
}

function handleBack() {
  smartBack(router, props.fallbackPath)
}

function scrollToTop() {
  window.scrollTo({ top: 0, behavior: 'smooth' })
}

onMounted(() => {
  attachListener()
})

onActivated(() => {
  attachListener()
})

onDeactivated(() => {
  detachListener()
})

onBeforeUnmount(() => {
  detachListener()
})
</script>

<template>
  <Transition
    enter-active-class="transition duration-200 ease-out"
    enter-from-class="translate-y-3 opacity-0"
    enter-to-class="translate-y-0 opacity-100"
    leave-active-class="transition duration-150 ease-in"
    leave-from-class="translate-y-0 opacity-100"
    leave-to-class="translate-y-3 opacity-0"
  >
    <div
      v-if="visible"
      class="fixed right-3.5 z-30 flex items-center overflow-hidden rounded-full border border-white/15 bg-zinc-900/90 shadow-xl shadow-black/50 backdrop-blur-md sm:right-5"
      :class="hasBottomTab ? 'float-pill-bottom-tab' : 'float-pill-bottom-detail'"
    >
      <button
        v-if="showBack"
        type="button"
        class="inline-flex items-center gap-1.5 px-3.5 py-2.5 text-xs font-semibold text-zinc-100 transition hover:bg-white/10 hover:text-white active:bg-white/15 md:hidden"
        title="返回上一页"
        @click="handleBack"
      >
        <ArrowLeft class="h-4 w-4 text-accent" />
        <span>返回</span>
      </button>

      <div v-if="showBack" class="h-4 w-px bg-white/15 md:hidden" />

      <button
        type="button"
        class="inline-flex items-center justify-center gap-1 px-3 py-2.5 text-xs font-medium text-zinc-300 transition hover:bg-white/10 hover:text-white active:bg-white/15"
        title="回到页面顶部"
        @click="scrollToTop"
      >
        <ArrowUp class="h-4 w-4" />
        <span v-if="!showBack" class="hidden sm:inline">顶部</span>
      </button>
    </div>
  </Transition>
</template>
