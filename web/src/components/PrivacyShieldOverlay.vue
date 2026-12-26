<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { Shield, Lock, Delete, CheckCircle2, Cpu, HardDrive, Activity } from '@lucide/vue'
import { lockVisitorPin, unlockVisitorPin } from '@/api/client'
import { useUiSyncStore } from '@/stores/uiSync'

const emit = defineEmits<{
  (e: 'unlocked'): void
}>()

const uiSyncStore = useUiSyncStore()

const pinDigits = ref('')
const verifying = ref(false)
const pinError = ref('')

let lastEscapeTime = 0

function isEditableElement(target: EventTarget | null): boolean {
  if (!(target instanceof HTMLElement)) return false
  const tag = target.tagName
  return (
    tag === 'INPUT' ||
    tag === 'TEXTAREA' ||
    tag === 'SELECT' ||
    target.isContentEditable
  )
}

function handleGlobalKeydown(e: KeyboardEvent) {
  // 1. 当处于 4 位访客 PIN 锁屏门禁时，接管数字键与退格键
  if (uiSyncStore.pinLocked) {
    if (e.key >= '0' && e.key <= '9' && !e.metaKey && !e.ctrlKey && !e.altKey) {
      e.preventDefault()
      appendDigit(e.key)
      return
    }
    if (e.key === 'Backspace') {
      e.preventDefault()
      removeLastDigit()
      return
    }
    if (e.key === 'Escape') {
      e.preventDefault()
      pinDigits.value = ''
      pinError.value = ''
      return
    }
    return
  }

  // 2. 双击 Esc（350ms 内连按两次 Escape）：任意视图/灯箱中均可瞬间激活老板键毛玻璃隐私护盾
  if (e.key === 'Escape' && !e.repeat) {
    const now = Date.now()
    if (now - lastEscapeTime <= 350) {
      e.preventDefault()
      lastEscapeTime = 0
      uiSyncStore.activateBossShield()
      return
    }
    lastEscapeTime = now
  }

  // 3. 反引号键 `（Backquote）：非输入框焦点下一键切换老板键毛玻璃遮罩
  if (
    e.code === 'Backquote' &&
    !e.shiftKey &&
    !e.metaKey &&
    !e.ctrlKey &&
    !e.altKey &&
    !isEditableElement(e.target)
  ) {
    e.preventDefault()
    uiSyncStore.toggleBossShield()
  }
}

function appendDigit(digit: string) {
  if (verifying.value || pinDigits.value.length >= 4) return
  pinError.value = ''
  pinDigits.value += digit
  if (pinDigits.value.length === 4) {
    void submitPin()
  }
}

function removeLastDigit() {
  if (verifying.value || pinDigits.value.length === 0) return
  pinError.value = ''
  pinDigits.value = pinDigits.value.slice(0, -1)
}

async function submitPin() {
  if (pinDigits.value.length !== 4 || verifying.value) return
  verifying.value = true
  pinError.value = ''
  try {
    const res = await unlockVisitorPin(pinDigits.value)
    pinDigits.value = ''
    uiSyncStore.deactivateBossShield()
    uiSyncStore.setPinStatus(res.pinEnabled, res.unlocked)
    emit('unlocked')
  } catch (err) {
    pinDigits.value = ''
    pinError.value = err instanceof Error ? err.message : 'PIN 码验证失败'
  } finally {
    verifying.value = false
  }
}

async function handleLockPinSessionFromShield() {
  try {
    const res = await lockVisitorPin()
    uiSyncStore.deactivateBossShield()
    uiSyncStore.setPinStatus(res.pinEnabled, res.unlocked)
  } catch {
    // ignore
  }
}

watch(
  () => uiSyncStore.pinLocked,
  (locked) => {
    if (locked) {
      pinDigits.value = ''
      pinError.value = ''
    }
  },
)

onMounted(() => {
  window.addEventListener('keydown', handleGlobalKeydown, true)
})

onBeforeUnmount(() => {
  window.removeEventListener('keydown', handleGlobalKeydown, true)
})
</script>

<template>
  <!-- 模式 A：4 位数字访客 PIN 门禁全屏解锁界面 -->
  <div
    v-if="uiSyncStore.pinLocked"
    class="fixed inset-0 z-[130] flex items-center justify-center bg-zinc-950/95 p-4 backdrop-blur-3xl"
  >
    <div class="w-full max-w-xs rounded-3xl border border-zinc-800 bg-zinc-900/90 p-7 text-center shadow-2xl">
      <div class="mx-auto flex h-12 w-12 items-center justify-center rounded-2xl bg-accent/15 text-accent">
        <Lock class="h-6 w-6" />
      </div>
      <h2 class="mt-4 text-lg font-bold text-white">私有媒体节点访问验证</h2>
      <p class="mt-1 text-xs text-zinc-400">请输入 4 位数字访客 PIN 码解锁本机长效访问</p>

      <!-- 4 位圆点指示器 -->
      <div class="mt-6 flex items-center justify-center gap-4">
        <div
          v-for="idx in 4"
          :key="idx"
          class="h-3.5 w-3.5 rounded-full border transition-all duration-150"
          :class="
            pinDigits.length >= idx
              ? 'scale-110 border-accent bg-accent shadow-md shadow-accent/40'
              : 'border-zinc-600 bg-zinc-800/70'
          "
        />
      </div>

      <p v-if="pinError" class="mt-3 text-xs font-medium text-rose-400">
        {{ pinError }}
      </p>
      <p v-else class="mt-3 text-[11px] text-zinc-500">
        {{ verifying ? '正在验证...' : '支持直接敲击键盘数字键输入' }}
      </p>

      <!-- 触屏友好的 3x4 数字键盘 -->
      <div class="mt-5 grid grid-cols-3 gap-2.5">
        <button
          v-for="n in ['1', '2', '3', '4', '5', '6', '7', '8', '9']"
          :key="n"
          type="button"
          :disabled="verifying"
          class="flex h-13 items-center justify-center rounded-2xl border border-zinc-800 bg-zinc-800/50 py-3 text-lg font-semibold text-white transition hover:border-zinc-600 hover:bg-zinc-800 active:scale-95 disabled:opacity-50"
          @click="appendDigit(n)"
        >
          {{ n }}
        </button>

        <button
          type="button"
          :disabled="verifying || pinDigits.length === 0"
          class="flex items-center justify-center rounded-2xl border border-zinc-800/60 bg-zinc-900/60 py-3 text-xs text-zinc-400 transition hover:text-zinc-200 disabled:opacity-30"
          @click="pinDigits = ''"
        >
          清空
        </button>

        <button
          type="button"
          :disabled="verifying"
          class="flex items-center justify-center rounded-2xl border border-zinc-800 bg-zinc-800/50 py-3 text-lg font-semibold text-white transition hover:border-zinc-600 hover:bg-zinc-800 active:scale-95 disabled:opacity-50"
          @click="appendDigit('0')"
        >
          0
        </button>

        <button
          type="button"
          :disabled="verifying || pinDigits.length === 0"
          class="flex items-center justify-center rounded-2xl border border-zinc-800/60 bg-zinc-900/60 py-3 text-zinc-300 transition hover:text-white active:scale-95 disabled:opacity-30"
          title="退格"
          @click="removeLastDigit"
        >
          <Delete class="h-5 w-5" />
        </button>
      </div>
    </div>
  </div>

  <!-- 模式 B：老板键中性伪装毛玻璃隐私护盾（按 ` 或双击 Esc 瞬间切换） -->
  <div
    v-else-if="uiSyncStore.bossShieldActive"
    class="fixed inset-0 z-[125] flex flex-col justify-between bg-zinc-950/96 p-6 text-zinc-300 backdrop-blur-3xl sm:p-10"
  >
    <div class="mx-auto flex w-full max-w-4xl items-center justify-between border-b border-zinc-800/80 pb-4">
      <div class="flex items-center gap-2.5">
        <Activity class="h-4 w-4 text-emerald-400" />
        <span class="font-mono text-sm font-semibold text-zinc-100">
          DXP4800PLUS · Node Telemetry
        </span>
      </div>
      <span class="inline-flex items-center gap-1.5 rounded-full bg-emerald-500/10 px-3 py-1 font-mono text-xs text-emerald-400">
        <CheckCircle2 class="h-3.5 w-3.5" />
        HEALTHY
      </span>
    </div>

    <div class="mx-auto my-auto w-full max-w-4xl space-y-4">
      <div class="grid grid-cols-1 gap-4 sm:grid-cols-3">
        <div class="rounded-2xl border border-zinc-800/90 bg-zinc-900/70 p-5">
          <div class="flex items-center justify-between text-xs text-zinc-400">
            <span>CPU / VAAPI Render</span>
            <Cpu class="h-4 w-4 text-zinc-500" />
          </div>
          <div class="mt-2 font-mono text-xl font-bold text-zinc-100">Idle · 4.2%</div>
          <div class="mt-1 font-mono text-[11px] text-zinc-500">Intel Pentium Gold 8505 (x86_64)</div>
        </div>

        <div class="rounded-2xl border border-zinc-800/90 bg-zinc-900/70 p-5">
          <div class="flex items-center justify-between text-xs text-zinc-400">
            <span>Btrfs Storage Pool</span>
            <HardDrive class="h-4 w-4 text-zinc-500" />
          </div>
          <div class="mt-2 font-mono text-xl font-bold text-zinc-100">/volume1 · Online</div>
          <div class="mt-1 font-mono text-[11px] text-zinc-500">PostgreSQL 17.5 & WebP Cache Ready</div>
        </div>

        <div class="rounded-2xl border border-zinc-800/90 bg-zinc-900/70 p-5">
          <div class="flex items-center justify-between text-xs text-zinc-400">
            <span>Session Shield</span>
            <Shield class="h-4 w-4 text-emerald-400" />
          </div>
          <div class="mt-2 font-mono text-xl font-bold text-emerald-400">Standby</div>
          <div class="mt-1 font-mono text-[11px] text-zinc-500">Media playback paused & muted</div>
        </div>
      </div>
    </div>

    <div class="mx-auto flex w-full max-w-4xl flex-wrap items-center justify-between gap-3 border-t border-zinc-800/80 pt-4 text-xs text-zinc-500">
      <span>提示：按键盘左上角 <kbd class="rounded border border-zinc-700 bg-zinc-900 px-1.5 py-0.5 font-mono text-zinc-300">`</kbd> 键可立即恢复浏览</span>
      <div class="flex items-center gap-2.5">
        <button
          v-if="uiSyncStore.pinEnabled"
          type="button"
          class="inline-flex items-center gap-1.5 rounded-xl border border-zinc-700 bg-zinc-900 px-3.5 py-2 text-xs font-medium text-zinc-300 transition hover:border-zinc-500 hover:text-white"
          @click="handleLockPinSessionFromShield"
        >
          <Lock class="h-3.5 w-3.5" />
          锁定 PIN 门禁
        </button>
        <button
          type="button"
          class="inline-flex items-center gap-1.5 rounded-xl bg-zinc-800 px-4 py-2 text-xs font-semibold text-zinc-100 transition hover:bg-zinc-700"
          @click="uiSyncStore.deactivateBossShield()"
        >
          恢复会话
        </button>
      </div>
    </div>
  </div>
</template>
