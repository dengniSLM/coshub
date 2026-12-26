<script setup lang="ts">
import { ref, watch } from 'vue'
import { FolderKanban, Plus, Check, X, Image as ImageIcon } from '@lucide/vue'
import {
  addPlaylistItems,
  createPlaylist,
  fetchPlaylists,
  type Playlist,
} from '@/api/client'
import { mediaThumbUrl } from '@/utils/format'

const props = defineProps<{
  open: boolean
  mediaIds?: number[]
  albumId?: number
  summaryLabel?: string
}>()

const emit = defineEmits<{
  close: []
  added: [playlistName: string, addedCount: number]
}>()

const playlists = ref<Playlist[]>([])
const loading = ref(false)
const submittingId = ref<number | null>(null)

const newName = ref('')
const creating = ref(false)
const errorMsg = ref('')

async function loadList() {
  loading.value = true
  errorMsg.value = ''
  try {
    const res = await fetchPlaylists()
    playlists.value = res.items
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : '加载画册失败'
  } finally {
    loading.value = false
  }
}

async function handleSelectPlaylist(pl: Playlist) {
  if (submittingId.value !== null) return
  submittingId.value = pl.id
  errorMsg.value = ''
  try {
    const res = await addPlaylistItems(pl.id, {
      mediaIds: props.mediaIds && props.mediaIds.length > 0 ? props.mediaIds : undefined,
      albumId: props.albumId,
    })
    emit('added', pl.name, res.addedCount)
    emit('close')
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : '加入画册失败'
  } finally {
    submittingId.value = null
  }
}

async function handleCreateAndAdd() {
  const trimmed = newName.value.trim()
  if (!trimmed || creating.value) return
  creating.value = true
  errorMsg.value = ''
  try {
    const created = await createPlaylist({ name: trimmed })
    const res = await addPlaylistItems(created.id, {
      mediaIds: props.mediaIds && props.mediaIds.length > 0 ? props.mediaIds : undefined,
      albumId: props.albumId,
    })
    newName.value = ''
    emit('added', created.name, res.addedCount)
    emit('close')
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : '创建并加入画册失败'
  } finally {
    creating.value = false
  }
}

watch(
  () => props.open,
  (val) => {
    if (val) {
      newName.value = ''
      loadList()
    }
  },
  { immediate: true },
)
</script>

<template>
  <Teleport to="body">
    <div
      v-if="open"
      class="fixed inset-0 z-[70] flex items-center justify-center bg-black/75 p-4 backdrop-blur-sm"
      @click.self="emit('close')"
    >
      <div
        class="flex max-h-[82vh] w-full max-w-md flex-col overflow-hidden rounded-2xl border border-canvas-border bg-canvas-card shadow-2xl"
      >
        <div class="flex items-center justify-between border-b border-canvas-border px-5 py-4">
          <div>
            <h3 class="inline-flex items-center gap-2 text-base font-semibold text-white">
              <FolderKanban class="h-4 w-4 text-accent" />
              <span>收入主题画册 / 播单</span>
            </h3>
            <p v-if="summaryLabel" class="mt-0.5 text-xs text-zinc-400">
              {{ summaryLabel }}
            </p>
          </div>
          <button
            type="button"
            class="rounded-lg p-1.5 text-zinc-400 hover:bg-white/10 hover:text-white"
            @click="emit('close')"
          >
            <X class="h-4 w-4" />
          </button>
        </div>

        <div class="space-y-4 overflow-y-auto p-5">
          <div
            v-if="errorMsg"
            class="rounded-xl border border-rose-500/35 bg-rose-500/10 px-3 py-2 text-xs text-rose-300"
          >
            {{ errorMsg }}
          </div>

          <!-- 快速新建画册并直接收入 -->
          <div>
            <label class="mb-1.5 block text-xs font-medium text-zinc-400">
              快速新建画册并立即收入
            </label>
            <div class="flex gap-2">
              <input
                v-model="newName"
                type="text"
                placeholder="如：4K竖屏壁纸、舞蹈合集、原神专题..."
                class="min-w-0 flex-1 rounded-xl border border-canvas-border bg-canvas-elevated px-3 py-2 text-xs text-white placeholder-zinc-500 outline-none focus:border-accent"
                @keydown.enter="handleCreateAndAdd"
              />
              <button
                type="button"
                :disabled="!newName.trim() || creating"
                class="inline-flex shrink-0 items-center gap-1 rounded-xl bg-accent px-3.5 py-2 text-xs font-semibold text-white transition hover:bg-accent-hover disabled:opacity-50"
                @click="handleCreateAndAdd"
              >
                <Plus class="h-3.5 w-3.5" />
                <span>新建并加入</span>
              </button>
            </div>
          </div>

          <!-- 已有画册列表 -->
          <div>
            <div class="mb-2 text-xs font-medium text-zinc-400">选择已有主题画册</div>
            <div v-if="loading" class="py-8 text-center text-xs text-zinc-500">
              正在加载画册...
            </div>
            <div
              v-else-if="playlists.length === 0"
              class="rounded-xl border border-dashed border-zinc-700 py-8 text-center text-xs text-zinc-500"
            >
              上方输入名称即可创建你的第一个主题画册
            </div>
            <div v-else class="space-y-1.5">
              <button
                v-for="pl in playlists"
                :key="pl.id"
                type="button"
                :disabled="submittingId !== null"
                class="flex w-full items-center gap-3 rounded-xl border border-canvas-border bg-canvas-elevated px-3 py-2.5 text-left transition hover:border-accent/60 disabled:opacity-60"
                @click="handleSelectPlaylist(pl)"
              >
                <img
                  v-if="pl.coverMediaId"
                  :src="mediaThumbUrl(pl.coverMediaId)"
                  :alt="pl.name"
                  class="h-10 w-10 shrink-0 rounded-lg bg-zinc-900 object-cover"
                />
                <div
                  v-else
                  class="flex h-10 w-10 shrink-0 items-center justify-center rounded-lg bg-zinc-800 text-zinc-500"
                >
                  <ImageIcon class="h-4 w-4" />
                </div>

                <div class="min-w-0 flex-1">
                  <div class="truncate text-xs font-semibold text-white">{{ pl.name }}</div>
                  <div class="mt-0.5 text-[11px] text-zinc-400">
                    {{ pl.itemCount }} 项媒体
                    <template v-if="pl.videoCount > 0">
                      · 含 {{ pl.videoCount }}V
                    </template>
                  </div>
                </div>

                <span class="inline-flex items-center gap-1 rounded-lg bg-accent/15 px-2.5 py-1 text-[11px] font-medium text-accent">
                  <Check v-if="submittingId === pl.id" class="h-3 w-3" />
                  {{ submittingId === pl.id ? '加入中' : '收入' }}
                </span>
              </button>
            </div>
          </div>
        </div>
      </div>
    </div>
  </Teleport>
</template>
