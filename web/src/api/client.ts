export interface HealthStatus {
  status: string
  service: string
  version: string
  env: string
  uptimeSec: number
  dbConnected?: boolean
  mediaRoot: string
  mediaRootExists: boolean
  cacheRoot: string
  cacheRootExists: boolean
}

export interface Coser {
  id: number
  dirName: string
  codePrefix: string
  name: string
  aliases: string[]
  description: string
  avatarMediaId: number | null
  isFavorite: boolean
  albumCount: number
  imageCount: number
  videoCount: number
  archiveCount: number
  totalSizeBytes: number
  isManualOverride: boolean
  createdAt: string
  updatedAt: string
}

export interface Collection {
  id: number
  coserId: number
  name: string
  relPath: string
  sortOrder: number
  createdAt: string
}

export interface CoserDetail extends Coser {
  collections: Collection[]
}

export interface Album {
  id: number
  coserId: number
  coserName?: string
  collectionId: number | null
  collectionName?: string
  relPath: string
  rawDirName: string
  issueCode: string
  themeTitle: string
  declaredSpec: string
  coverMediaId: number | null
  imageCount: number
  videoCount: number
  totalSizeBytes: number
  hasVideo: boolean
  isFavorite: boolean
  readStatus: number // 0:未读, 1:阅读中, 2:已看完
  lastReadMediaId: number | null
  lastReadIndex: number
  lastReadAt?: string
  isManualOverride: boolean
  previewMediaIds?: number[]
  createdAt: string
  updatedAt: string
}

export interface AlbumSection {
  id: number
  albumId: number
  name: string
  relPath: string
  sortOrder: number
  mediaCount: number
}

export interface MediaItem {
  id: number
  albumId: number
  sectionId: number | null
  relPath: string
  fileName: string
  ext: string
  mediaType: 'image' | 'video'
  sortKey: string
  fileSizeBytes: number
  width: number
  height: number
  dominantColor: string
  durationSec: number
  videoCodec?: string
  audioCodec?: string
  needsTranscode: boolean
  lastPositionSec: number
  thumbStatus: number
  isFavorite: boolean
  // 跨套图溯源字段（在精选墙与随机神图流中存在）
  albumTitle?: string
  issueCode?: string
  coserId?: number
  coserName?: string
}

export interface MediaWithContext extends MediaItem {
  albumTitle: string
  issueCode: string
  coserId: number
  coserName: string
}

export interface AdjacentAlbumSummary {
  id: number
  issueCode: string
  themeTitle: string
  coverMediaId: number | null
  imageCount: number
  videoCount: number
  readStatus: number
}

export interface AlbumTagBadge {
  name: string
  category: string
  source: 'manual' | 'ai' | string
  confidence: number
}

export interface AlbumDetail extends Album {
  tags: string[]
  aiTags?: AlbumTagBadge[]
  sections: AlbumSection[]
  mediaItems: MediaItem[]
  prevAlbum?: AdjacentAlbumSummary | null
  nextAlbum?: AdjacentAlbumSummary | null
}

export interface ArchivePackage {
  id: number
  coserId: number | null
  coserName?: string
  batchLabel: string
  relPath: string
  fileName: string
  volumePaths: string[]
  detectedFormat: string
  totalSizeBytes: number
  status: string
  errorMessage?: string
  createdAt: string
}

export interface JunkFile {
  id: number
  relPath: string
  fileName: string
  fileSizeBytes: number
  matchedRule: string
  discoveredAt: string
}

export interface LibraryOverview {
  coserCount: number
  albumCount: number
  imageCount: number
  videoCount: number
  archiveCount: number
  junkCount: number
  totalSizeBytes: number
  thumbReadyCount: number
  thumbPendingCount: number
  favoriteCoserCount: number
  favoriteAlbumCount: number
  favoriteMediaCount: number
  continueAlbums: Album[]
  recentAlbums: Album[]
}

export interface ScanStatus {
  running: boolean
  mode: string
  startedAt?: string
  finishedAt?: string
  durationMs: number
  lastError?: string
  scannedDirs: number
  cosersFound: number
  albumsSynced: number
  albumsSkippedIncremental: number
  mediaSynced: number
  archivesFound: number
  junkFound: number
}

export interface ArchivePassword {
  id: number
  password: string
  note: string
  enabled: boolean
  hitCount: number
  lastHitAt?: string
  createdAt: string
  updatedAt: string
}

export interface ActiveArchiveJob {
  archiveId: number
  workerId?: number
  coserName?: string
  batchLabel: string
  fileName: string
  relPath: string
  totalSizeBytes: number
  currentLayer: number
  layerDetail: string
  startedAt: string
}

export interface ArchiveQueueStatus {
  running: boolean
  maxConcurrency?: number
  activeCount?: number
  activeJobs?: ActiveArchiveJob[]
  currentJob?: ActiveArchiveJob
  queuedCount: number
  queuedArchiveIds: number[]
  completedCount: number
  needPasswordCount: number
  failedCount: number
  stoppedByLowDisk?: boolean
  stopReason?: string
  diskTotalBytes?: number
  diskAvailBytes?: number
  diskFreePercent?: number
  minFreePercent?: number
}

export interface ArchiveExtractionLog {
  id: number
  archiveId?: number
  coserId?: number
  coserName?: string
  batchLabel: string
  relPath: string
  fileName: string
  status: 'COMPLETED' | 'NEED_PASSWORD' | 'FAILED' | string
  layersExtracted: number
  mediaExtracted: number
  junkRemoved: number
  junkFreedBytes: number
  sourceDeleted: boolean
  sourceFreedBytes: number
  extractedPaths: string[]
  extractedAlbumIds: number[]
  errorMessage?: string
  durationMs: number
  createdAt: string
}

export interface LibraryStatusResponse {
  scan: ScanStatus
  thumbReadyCount: number
  thumbPendingCount: number
  archiveQueue?: ArchiveQueueStatus
}

export interface ThemeChip {
  name: string
  kind: 'tag' | 'ai_tag' | 'theme' | string
  category?: string
  albumCount: number
}

export interface ExploreThemesResponse {
  customTags: ThemeChip[]
  aiTags?: ThemeChip[]
  autoThemes: ThemeChip[]
}

export interface GlobalSearchResponse {
  cosers: Coser[]
  albums: Album[]
  themes?: ThemeChip[]
  totalAlbums: number
}

export interface AlbumListResponse {
  items: Album[]
  total: number
}

export interface FavoriteMediaListResponse {
  items: MediaWithContext[]
  total: number
}

export interface VideoListResponse {
  items: MediaWithContext[]
  total: number
}

export interface PhotoExif {
  hasExif: boolean
  cameraMake?: string
  cameraModel?: string
  lensModel?: string
  software?: string
  focalLength?: string
  focalLength35mm?: string
  aperture?: string
  shutterSpeed?: string
  iso?: number
  exposureBias?: string
  dateTimeOriginal?: string
  colorSpace?: string
  flash?: string
}

export interface MediaExifResponse {
  mediaId: number
  fileName: string
  relPath: string
  ext: string
  mediaType: 'image' | 'video' | string
  fileSizeBytes: number
  width: number
  height: number
  megapixels?: string
  durationSec?: number
  videoCodec?: string
  audioCodec?: string
  exif: PhotoExif
}

export interface Playlist {
  id: number
  name: string
  description: string
  coverMediaId: number | null
  previewMediaIds?: number[]
  itemCount: number
  imageCount: number
  videoCount: number
  totalSizeBytes: number
  createdAt: string
  updatedAt: string
}

export interface PlaylistDetail extends Playlist {
  items: MediaWithContext[]
  total: number
}

export interface PromoteCollectionResult {
  targetCoser: CoserDetail
  movedAlbumCount: number
  sourceCoserId: number
}

export interface JunkCleanupResponse {
  deletedCount: number
  freedBytes: number
  skippedErrors: string[] | null
}

export interface CacheUsageStats {
  cacheRoot: string
  thumbFiles: number
  thumbBytes: number
  previewFiles: number
  previewBytes: number
  videoFiles: number
  videoBytes: number
  totalFiles: number
  totalBytes: number
}

export interface CompatVideoStatus {
  status: 'ready' | 'processing' | 'failed'
  strategy: 'cached' | 'remux' | 'vaapi_transcode' | 'cpu_transcode' | string
  progressPct: number
  error?: string
}

export interface CacheCleanupResult {
  deletedFiles: number
  freedBytes: number
  usageAfter: CacheUsageStats
}

export interface IntegrityIssueItem {
  albumId: number
  coserId: number
  coserName: string
  issueCode: string
  themeTitle: string
  relPath: string
  declaredSpec: string
  declaredImages: number
  declaredVideos: number
  actualImages: number
  actualVideos: number
  coverMediaId: number | null
  issueType: 'empty' | 'missing_images' | 'missing_videos' | 'missing_both' | string
  summary: string
}

export interface IntegrityReportResponse {
  checkedAlbums: number
  emptyCount: number
  missingImagesCount: number
  missingVideosCount: number
  items: IntegrityIssueItem[]
}

export interface DuplicateAlbumCandidate {
  id: number
  coserId: number
  coserName: string
  issueCode: string
  themeTitle: string
  relPath: string
  coverMediaId: number | null
  imageCount: number
  videoCount: number
  totalSizeBytes: number
}

export interface AlbumDuplicateGroup {
  reason: string
  matchKey: string
  albums: DuplicateAlbumCandidate[]
}

export interface MediaDuplicateGroup {
  dhashHex: string
  items: MediaWithContext[]
}

export interface DuplicatesReportResponse {
  totalImages: number
  hashedImages: number
  albumGroups: AlbumDuplicateGroup[]
  visualMediaGroups: MediaDuplicateGroup[]
}

export interface ArchiveInspectEntry {
  path: string
  sizeBytes: number
  isDir: boolean
  encrypted: boolean
  category: 'image' | 'video' | 'archive' | 'junk' | 'folder' | 'other' | string
}

export interface ArchiveInspectResult {
  archiveId: number
  fileName: string
  relPath: string
  detectedFormat: string
  headerEncrypted: boolean
  unlockRequired: boolean
  contentEncrypted: boolean
  totalFiles: number
  totalFolders: number
  unpackedBytes: number
  mediaCount: number
  nestedArchiveCount: number
  junkCount: number
  entriesTruncated: boolean
  entries: ArchiveInspectEntry[]
}

export interface AuthStatusResponse {
  pinEnabled: boolean
  unlocked: boolean
  ok?: boolean
}

export interface SystemSettingsStatus {
  autoScanIntervalMin: number
  lastAutoScanAt?: string
  nextAutoScanAt?: string
  autoScanRunCount: number
  autoBackupEnabled: boolean
  autoBackupIntervalHours: number
  autoBackupKeepCount: number
  lastAutoBackupAt?: string
  lastAutoBackupFile?: string
  backupDir: string
  pinEnabled: boolean
}

export interface BackupSummaryCounts {
  cosers: number
  albums: number
  mediaItems: number
  playlists: number
  archivePasswords: number
}

export interface BackupFileEntry {
  fileName: string
  sizeBytes: number
  createdAt: string
  isAuto: boolean
  summary?: BackupSummaryCounts
}

export interface BackupRestoreResult {
  cosersRestored: number
  albumsRestored: number
  albumsSkipped: number
  mediaRestored: number
  mediaSkipped: number
  playlistsRestored: number
  passwordsRestored: number
}

async function requestJSON<T>(url: string, init?: RequestInit): Promise<T> {
  const res = await fetch(url, init)
  if (!res.ok) {
    let msg = `请求失败 (HTTP ${res.status})`
    try {
      const errBody = (await res.json()) as { error?: string; pinLocked?: boolean }
      if (errBody.error) msg = errBody.error
      if (res.status === 401 && errBody.pinLocked && typeof window !== 'undefined') {
        window.dispatchEvent(new CustomEvent('coshub:pin-locked'))
      }
    } catch {
      // ignore json parse failure
    }
    throw new Error(msg)
  }
  return res.json() as Promise<T>
}

export function fetchHealth(): Promise<HealthStatus> {
  return requestJSON<HealthStatus>('/api/v1/health')
}

export function fetchExploreOverview(): Promise<LibraryOverview> {
  return requestJSON<LibraryOverview>('/api/v1/explore/overview')
}

export function fetchExploreThemes(limit = 36): Promise<ExploreThemesResponse> {
  return requestJSON<ExploreThemesResponse>(`/api/v1/explore/themes?limit=${limit}`)
}

export function fetchGlobalSearch(query: string): Promise<GlobalSearchResponse> {
  const sp = new URLSearchParams({ q: query })
  return requestJSON<GlobalSearchResponse>(`/api/v1/explore/search?${sp.toString()}`)
}

export function fetchRandomAlbum(params?: {
  unreadOnly?: boolean
  hasVideo?: boolean | null
  coserId?: number
}): Promise<Album> {
  const sp = new URLSearchParams()
  if (params?.unreadOnly) sp.set('unreadOnly', 'true')
  if (params?.hasVideo !== undefined && params?.hasVideo !== null) {
    sp.set('hasVideo', params.hasVideo ? 'true' : 'false')
  }
  if (params?.coserId) sp.set('coserId', String(params.coserId))
  const qs = sp.toString()
  return requestJSON<Album>(`/api/v1/explore/random-album${qs ? `?${qs}` : ''}`)
}

export function fetchRandomMedia(params?: {
  limit?: number
  mediaType?: 'image' | 'video' | ''
  excludeIds?: number[]
}): Promise<{ items: MediaWithContext[]; total: number }> {
  const sp = new URLSearchParams()
  if (params?.limit) sp.set('limit', String(params.limit))
  if (params?.mediaType) sp.set('mediaType', params.mediaType)
  if (params?.excludeIds && params.excludeIds.length > 0) {
    sp.set('excludeIds', params.excludeIds.slice(-450).join(','))
  }
  const qs = sp.toString()
  return requestJSON<{ items: MediaWithContext[]; total: number }>(
    `/api/v1/explore/random-media${qs ? `?${qs}` : ''}`,
  )
}

export function fetchCosers(params?: {
  q?: string
  sort?: string
  favoriteOnly?: boolean
}): Promise<{ items: Coser[]; total: number }> {
  const sp = new URLSearchParams()
  if (params?.q) sp.set('q', params.q)
  if (params?.sort) sp.set('sort', params.sort)
  if (params?.favoriteOnly) sp.set('favoriteOnly', 'true')
  const qs = sp.toString()
  return requestJSON<{ items: Coser[]; total: number }>(`/api/v1/cosers${qs ? `?${qs}` : ''}`)
}

export function fetchCoserDetail(id: number): Promise<CoserDetail> {
  return requestJSON<CoserDetail>(`/api/v1/cosers/${id}`)
}

export function toggleCoserFavorite(
  id: number,
  favorite?: boolean,
): Promise<{ id: number; isFavorite: boolean }> {
  return requestJSON<{ id: number; isFavorite: boolean }>(`/api/v1/cosers/${id}/favorite`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: favorite !== undefined ? JSON.stringify({ favorite }) : undefined,
  })
}

export function patchCoser(
  id: number,
  body: {
    name?: string
    aliases?: string[]
    description?: string
    avatarMediaId?: number
  },
): Promise<CoserDetail> {
  return requestJSON<CoserDetail>(`/api/v1/cosers/${id}`, {
    method: 'PATCH',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(body),
  })
}

export function fetchAlbums(params?: {
  q?: string
  coserId?: number
  collectionId?: number
  hasVideo?: boolean | null
  readStatus?: number | null
  favoriteOnly?: boolean
  sort?: string
  limit?: number
  offset?: number
}): Promise<AlbumListResponse> {
  const sp = new URLSearchParams()
  if (params?.q) sp.set('q', params.q)
  if (params?.coserId) sp.set('coserId', String(params.coserId))
  if (params?.collectionId) sp.set('collectionId', String(params.collectionId))
  if (params?.hasVideo !== undefined && params?.hasVideo !== null) {
    sp.set('hasVideo', params.hasVideo ? 'true' : 'false')
  }
  if (params?.readStatus !== undefined && params?.readStatus !== null) {
    sp.set('readStatus', String(params.readStatus))
  }
  if (params?.favoriteOnly) sp.set('favoriteOnly', 'true')
  if (params?.sort) sp.set('sort', params.sort)
  if (params?.limit) sp.set('limit', String(params.limit))
  if (params?.offset) sp.set('offset', String(params.offset))
  const qs = sp.toString()
  return requestJSON<AlbumListResponse>(`/api/v1/albums${qs ? `?${qs}` : ''}`)
}

export function fetchAlbumDetail(id: number): Promise<AlbumDetail> {
  return requestJSON<AlbumDetail>(`/api/v1/albums/${id}`)
}

export function fetchVideos(params?: {
  q?: string
  coserId?: number
  favoriteOnly?: boolean
  duration?: '' | 'short' | 'medium' | 'long'
  sort?: string
  limit?: number
  offset?: number
}): Promise<VideoListResponse> {
  const sp = new URLSearchParams()
  if (params?.q) sp.set('q', params.q)
  if (params?.coserId) sp.set('coserId', String(params.coserId))
  if (params?.favoriteOnly) sp.set('favoriteOnly', 'true')
  if (params?.duration) sp.set('duration', params.duration)
  if (params?.sort) sp.set('sort', params.sort)
  if (params?.limit) sp.set('limit', String(params.limit))
  if (params?.offset) sp.set('offset', String(params.offset))
  const qs = sp.toString()
  return requestJSON<VideoListResponse>(`/api/v1/videos${qs ? `?${qs}` : ''}`)
}

export function fetchMediaExif(mediaId: number): Promise<MediaExifResponse> {
  return requestJSON<MediaExifResponse>(`/api/v1/media/${mediaId}/exif`)
}

export function toggleAlbumFavorite(
  id: number,
  favorite?: boolean,
): Promise<{ id: number; isFavorite: boolean }> {
  return requestJSON<{ id: number; isFavorite: boolean }>(`/api/v1/albums/${id}/favorite`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: favorite !== undefined ? JSON.stringify({ favorite }) : undefined,
  })
}

export function patchAlbum(
  id: number,
  body: {
    themeTitle?: string
    issueCode?: string
    coserId?: number
    coverMediaId?: number
    tags?: string[]
  },
): Promise<AlbumDetail> {
  return requestJSON<AlbumDetail>(`/api/v1/albums/${id}`, {
    method: 'PATCH',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(body),
  })
}

export function updateAlbumProgress(
  id: number,
  body: {
    lastReadMediaId?: number | null
    lastReadIndex: number
    readStatus: number
  },
): Promise<{ ok: boolean }> {
  return requestJSON<{ ok: boolean }>(`/api/v1/albums/${id}/progress`, {
    method: 'PUT',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(body),
  })
}

export function toggleMediaFavorite(
  id: number,
  favorite?: boolean,
): Promise<{ id: number; isFavorite: boolean }> {
  return requestJSON<{ id: number; isFavorite: boolean }>(`/api/v1/media/${id}/favorite`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: favorite !== undefined ? JSON.stringify({ favorite }) : undefined,
  })
}

export function updateMediaProgress(
  id: number,
  lastPositionSec: number,
): Promise<{ ok: boolean }> {
  return requestJSON<{ ok: boolean }>(`/api/v1/media/${id}/progress`, {
    method: 'PUT',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ lastPositionSec }),
  })
}

export function fetchFavoriteMedia(params?: {
  coserId?: number
  mediaType?: 'image' | 'video' | ''
  sort?: 'recent' | 'random'
  limit?: number
  offset?: number
}): Promise<FavoriteMediaListResponse> {
  const sp = new URLSearchParams()
  if (params?.coserId) sp.set('coserId', String(params.coserId))
  if (params?.mediaType) sp.set('mediaType', params.mediaType)
  if (params?.sort) sp.set('sort', params.sort)
  if (params?.limit) sp.set('limit', String(params.limit))
  if (params?.offset) sp.set('offset', String(params.offset))
  const qs = sp.toString()
  return requestJSON<FavoriteMediaListResponse>(`/api/v1/favorites/media${qs ? `?${qs}` : ''}`)
}

export function batchSetMediaFavorite(
  mediaIds: number[],
  favorite = true,
): Promise<{ updatedCount: number; isFavorite: boolean }> {
  return requestJSON<{ updatedCount: number; isFavorite: boolean }>(
    '/api/v1/favorites/media/batch',
    {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ mediaIds, favorite }),
    },
  )
}

export function fetchPlaylists(): Promise<{ items: Playlist[]; total: number }> {
  return requestJSON<{ items: Playlist[]; total: number }>('/api/v1/playlists')
}

export function createPlaylist(body: {
  name: string
  description?: string
}): Promise<Playlist> {
  return requestJSON<Playlist>('/api/v1/playlists', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(body),
  })
}

export function fetchPlaylistDetail(
  id: number,
  params?: {
    mediaType?: 'image' | 'video' | ''
    sort?: 'recent' | 'random'
    limit?: number
    offset?: number
  },
): Promise<PlaylistDetail> {
  const sp = new URLSearchParams()
  if (params?.mediaType) sp.set('mediaType', params.mediaType)
  if (params?.sort) sp.set('sort', params.sort)
  if (params?.limit) sp.set('limit', String(params.limit))
  if (params?.offset) sp.set('offset', String(params.offset))
  const qs = sp.toString()
  return requestJSON<PlaylistDetail>(`/api/v1/playlists/${id}${qs ? `?${qs}` : ''}`)
}

export function patchPlaylist(
  id: number,
  body: {
    name?: string
    description?: string
    coverMediaId?: number
  },
): Promise<Playlist> {
  return requestJSON<Playlist>(`/api/v1/playlists/${id}`, {
    method: 'PATCH',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(body),
  })
}

export function deletePlaylist(id: number): Promise<{ deletedId: number }> {
  return requestJSON<{ deletedId: number }>(`/api/v1/playlists/${id}`, {
    method: 'DELETE',
  })
}

export function addPlaylistItems(
  playlistId: number,
  body: { mediaIds?: number[]; albumId?: number },
): Promise<{ addedCount: number; playlist: Playlist }> {
  return requestJSON<{ addedCount: number; playlist: Playlist }>(
    `/api/v1/playlists/${playlistId}/items`,
    {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(body),
    },
  )
}

export function removePlaylistItems(
  playlistId: number,
  mediaIds: number[],
): Promise<{ removedCount: number; playlist: Playlist }> {
  return requestJSON<{ removedCount: number; playlist: Playlist }>(
    `/api/v1/playlists/${playlistId}/items`,
    {
      method: 'DELETE',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ mediaIds }),
    },
  )
}

export function promoteCollection(
  collectionId: number,
  body: { targetCoserId?: number; newCoserName?: string },
): Promise<PromoteCollectionResult> {
  return requestJSON<PromoteCollectionResult>(
    `/api/v1/collections/${collectionId}/promote`,
    {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(body),
    },
  )
}

export function buildExportZipUrl(params: {
  albumId?: number
  playlistId?: number
  mediaIds?: number[]
  favoritesOnly?: boolean
}): string {
  const sp = new URLSearchParams()
  if (params.albumId) sp.set('albumId', String(params.albumId))
  if (params.playlistId) sp.set('playlistId', String(params.playlistId))
  if (params.favoritesOnly) sp.set('favoritesOnly', 'true')
  if (params.mediaIds && params.mediaIds.length > 0) {
    sp.set('mediaIds', params.mediaIds.slice(0, 800).join(','))
  }
  return `/api/v1/export/zip?${sp.toString()}`
}

export function triggerLibraryScan(
  mode: 'incremental' | 'full' = 'incremental',
): Promise<{ started: boolean; scan: ScanStatus }> {
  return requestJSON<{ started: boolean; scan: ScanStatus }>('/api/v1/library/scan', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ mode }),
  })
}

export function fetchLibraryStatus(): Promise<LibraryStatusResponse> {
  return requestJSON<LibraryStatusResponse>('/api/v1/library/status')
}

export function fetchArchives(
  coserId?: number,
): Promise<{ items: ArchivePackage[]; total: number }> {
  const qs = coserId ? `?coserId=${coserId}` : ''
  return requestJSON<{ items: ArchivePackage[]; total: number }>(`/api/v1/library/archives${qs}`)
}

export function inspectArchiveContents(
  archiveId: number,
  password?: string,
): Promise<ArchiveInspectResult> {
  const sp = new URLSearchParams()
  if (password && password.trim()) sp.set('password', password.trim())
  const qs = sp.toString()
  return requestJSON<ArchiveInspectResult>(
    `/api/v1/library/archives/${archiveId}/inspect${qs ? `?${qs}` : ''}`,
  )
}

export function fetchCacheUsage(): Promise<CacheUsageStats> {
  return requestJSON<CacheUsageStats>('/api/v1/library/cache')
}

export function pruneCache(body: {
  mode: 'orphans' | 'previews_lru' | 'videos_lru'
  maxKeepBytes?: number
}): Promise<CacheCleanupResult> {
  return requestJSON<CacheCleanupResult>('/api/v1/library/cache/prune', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(body),
  })
}

export function prepareMediaStream(
  mediaId: number,
  mode: 'compat' | 'h264' = 'compat',
  fallback = false,
): Promise<CompatVideoStatus> {
  const sp = new URLSearchParams()
  sp.set('mode', mode)
  if (fallback) sp.set('fallback', '1')
  return requestJSON<CompatVideoStatus>(`/api/v1/media/${mediaId}/stream/prepare?${sp.toString()}`, {
    method: 'POST',
  })
}

export function fetchIntegrityReport(): Promise<IntegrityReportResponse> {
  return requestJSON<IntegrityReportResponse>('/api/v1/library/integrity')
}

export function fetchDuplicatesReport(): Promise<DuplicatesReportResponse> {
  return requestJSON<DuplicatesReportResponse>('/api/v1/library/duplicates')
}

export function backfillDHash(limit = 800): Promise<{
  processedCount: number
  computedCount: number
  hasMore: boolean
}> {
  return requestJSON<{ processedCount: number; computedCount: number; hasMore: boolean }>(
    `/api/v1/library/dhash/backfill?limit=${limit}`,
    { method: 'POST' },
  )
}

export function enqueueArchiveExtraction(body: {
  ids?: number[]
  coserId?: number
  all?: boolean
  needPasswordOnly?: boolean
  password?: string
  savePassword?: boolean
  deleteSource?: boolean
}): Promise<{ enqueuedCount: number; queue: ArchiveQueueStatus }> {
  return requestJSON<{ enqueuedCount: number; queue: ArchiveQueueStatus }>(
    '/api/v1/library/archives/extract',
    {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(body),
    },
  )
}

export function cancelArchiveExtraction(): Promise<{
  canceledCount: number
  queue: ArchiveQueueStatus
}> {
  return requestJSON<{ canceledCount: number; queue: ArchiveQueueStatus }>(
    '/api/v1/library/archives/cancel',
    {
      method: 'POST',
    },
  )
}

export function fetchArchiveExtractJobs(
  limit = 30,
): Promise<{ queue: ArchiveQueueStatus; logs: ArchiveExtractionLog[] }> {
  return requestJSON<{ queue: ArchiveQueueStatus; logs: ArchiveExtractionLog[] }>(
    `/api/v1/library/archives/jobs?limit=${limit}`,
  )
}

export function fetchArchivePasswords(): Promise<{
  items: ArchivePassword[]
  total: number
}> {
  return requestJSON<{ items: ArchivePassword[]; total: number }>('/api/v1/library/passwords')
}

export function upsertArchivePassword(body: {
  password: string
  note?: string
}): Promise<ArchivePassword> {
  return requestJSON<ArchivePassword>('/api/v1/library/passwords', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(body),
  })
}

export function patchArchivePassword(
  id: number,
  body: { note?: string; enabled?: boolean },
): Promise<ArchivePassword> {
  return requestJSON<ArchivePassword>(`/api/v1/library/passwords/${id}`, {
    method: 'PATCH',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(body),
  })
}

export function deleteArchivePassword(id: number): Promise<{ deletedId: number }> {
  return requestJSON<{ deletedId: number }>(`/api/v1/library/passwords/${id}`, {
    method: 'DELETE',
  })
}

export function fetchJunkFiles(): Promise<{ items: JunkFile[]; total: number }> {
  return requestJSON<{ items: JunkFile[]; total: number }>('/api/v1/library/junk-files')
}

export function deleteJunkFiles(body: {
  ids?: number[]
  all?: boolean
}): Promise<JunkCleanupResponse> {
  return requestJSON<JunkCleanupResponse>('/api/v1/library/junk-files', {
    method: 'DELETE',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(body),
  })
}

export function fetchAuthStatus(): Promise<AuthStatusResponse> {
  return requestJSON<AuthStatusResponse>('/api/v1/auth/status')
}

export function unlockVisitorPin(pin: string): Promise<AuthStatusResponse> {
  return requestJSON<AuthStatusResponse>('/api/v1/auth/unlock', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ pin }),
  })
}

export function lockVisitorPin(): Promise<AuthStatusResponse> {
  return requestJSON<AuthStatusResponse>('/api/v1/auth/lock', {
    method: 'POST',
  })
}

export function fetchSystemSettings(): Promise<SystemSettingsStatus> {
  return requestJSON<SystemSettingsStatus>('/api/v1/system/settings')
}

export function patchSystemSettings(body: {
  autoScanIntervalMin?: number
  autoBackupEnabled?: boolean
  autoBackupIntervalHours?: number
  autoBackupKeepCount?: number
}): Promise<SystemSettingsStatus> {
  return requestJSON<SystemSettingsStatus>('/api/v1/system/settings', {
    method: 'PATCH',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(body),
  })
}

export function updateVisitorPin(body: {
  enabled: boolean
  pin?: string
}): Promise<{ ok: boolean; settings: SystemSettingsStatus }> {
  return requestJSON<{ ok: boolean; settings: SystemSettingsStatus }>('/api/v1/system/pin', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(body),
  })
}

export function fetchBackupSnapshots(): Promise<{
  items: BackupFileEntry[]
  total: number
}> {
  return requestJSON<{ items: BackupFileEntry[]; total: number }>('/api/v1/system/backups')
}

export function createBackupSnapshot(): Promise<BackupFileEntry> {
  return requestJSON<BackupFileEntry>('/api/v1/system/backups', {
    method: 'POST',
  })
}

export function buildMetadataExportUrl(): string {
  return '/api/v1/system/backups/export'
}

export function buildSnapshotDownloadUrl(fileName: string): string {
  return `/api/v1/system/backups/${encodeURIComponent(fileName)}/download`
}

export function importMetadataJSON(rawJSON: string): Promise<BackupRestoreResult> {
  return requestJSON<BackupRestoreResult>('/api/v1/system/backups/import', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: rawJSON,
  })
}

export function restoreBackupSnapshot(fileName: string): Promise<BackupRestoreResult> {
  return requestJSON<BackupRestoreResult>(
    `/api/v1/system/backups/${encodeURIComponent(fileName)}/restore`,
    { method: 'POST' },
  )
}

export function deleteBackupSnapshot(fileName: string): Promise<{ deleted: string }> {
  return requestJSON<{ deleted: string }>(
    `/api/v1/system/backups/${encodeURIComponent(fileName)}`,
    { method: 'DELETE' },
  )
}

// ==================== Phase 5: 离线多模态 AI 视觉增强接口 ====================

export type AIIndexMode = 'paused' | 'representatives' | 'all'

export interface AIIndexProgress {
  totalReadyMedia: number
  indexedMedia: number
  totalAlbums: number
  coveredAlbums: number
  aiTaggedAlbums: number
}

export interface AIStatusSnapshot {
  workerUrl: string
  workerOnline: boolean
  workerReady: boolean
  workerMessage: string
  modelName: string
  taxonomySize: number
  mode: AIIndexMode
  activeStage:
    | 'idle'
    | 'waiting_busy'
    | 'stage1_representatives'
    | 'stage2_full'
    | 'reclassifying'
    | string
  running: boolean
  inMemoryVectors: number
  inMemoryBytes: number
  progress: AIIndexProgress
  speedPerSec: number
  etaSeconds: number
  sessionProcessed: number
  lastError?: string
}

export interface ScoredMediaWithContext extends MediaWithContext {
  score: number
}

export interface ScoredAlbumCard extends Album {
  score: number
  bestMediaId: number
  hitFrames: number
}

export interface AISemanticSearchResponse {
  query: string
  indexedMedia: number
  durationMs: number
  albums: ScoredAlbumCard[]
  mediaItems: ScoredMediaWithContext[]
}

export interface AISimilarMediaResponse {
  anchorMediaId: number
  anchorAlbumId: number
  crossAlbumOnly: boolean
  indexedMedia: number
  durationMs: number
  items: ScoredMediaWithContext[]
}

export function fetchAIStatus(): Promise<AIStatusSnapshot> {
  return requestJSON<AIStatusSnapshot>('/api/v1/ai/status')
}

export function controlAIIndex(
  action: 'start_representatives' | 'start_all' | 'pause' | 'reclassify_tags',
): Promise<{ ok?: boolean; started?: boolean; status: AIStatusSnapshot }> {
  return requestJSON<{ ok?: boolean; started?: boolean; status: AIStatusSnapshot }>(
    '/api/v1/ai/index/control',
    {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ action }),
    },
  )
}

export function fetchAISemanticSearch(params: {
  q: string
  target?: 'both' | 'media' | 'albums'
  coserId?: number
  limit?: number
  albumLimit?: number
  minScore?: number
}): Promise<AISemanticSearchResponse> {
  const sp = new URLSearchParams({ q: params.q })
  if (params.target) sp.set('target', params.target)
  if (params.coserId && params.coserId > 0) sp.set('coserId', String(params.coserId))
  if (params.limit) sp.set('limit', String(params.limit))
  if (params.albumLimit) sp.set('albumLimit', String(params.albumLimit))
  if (params.minScore !== undefined) sp.set('minScore', String(params.minScore))
  return requestJSON<AISemanticSearchResponse>(`/api/v1/ai/search?${sp.toString()}`)
}

export function fetchSimilarMedia(
  mediaId: number,
  params?: {
    limit?: number
    crossAlbumOnly?: boolean
    minScore?: number
  },
): Promise<AISimilarMediaResponse> {
  const sp = new URLSearchParams()
  if (params?.limit) sp.set('limit', String(params.limit))
  if (params?.crossAlbumOnly !== undefined) {
    sp.set('crossAlbumOnly', params.crossAlbumOnly ? 'true' : 'false')
  }
  if (params?.minScore !== undefined) sp.set('minScore', String(params.minScore))
  const qs = sp.toString()
  return requestJSON<AISimilarMediaResponse>(
    `/api/v1/media/${mediaId}/similar${qs ? `?${qs}` : ''}`,
  )
}

export function submitAlbumAITagFeedback(
  albumId: number,
  body: { tag: string; action: 'promote' | 'reject' },
): Promise<AlbumDetail> {
  return requestJSON<AlbumDetail>(`/api/v1/albums/${albumId}/ai-tags`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(body),
  })
}
