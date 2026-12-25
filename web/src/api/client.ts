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
  readStatus: number
  lastReadMediaId: number | null
  lastReadIndex: number
  isManualOverride: boolean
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
}

export interface AlbumDetail extends Album {
  sections: AlbumSection[]
  mediaItems: MediaItem[]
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

export interface LibraryStatusResponse {
  scan: ScanStatus
  thumbReadyCount: number
  thumbPendingCount: number
}

export interface GlobalSearchResponse {
  cosers: Coser[]
  albums: Album[]
  totalAlbums: number
}

export interface AlbumListResponse {
  items: Album[]
  total: number
}

async function requestJSON<T>(url: string, init?: RequestInit): Promise<T> {
  const res = await fetch(url, init)
  if (!res.ok) {
    let msg = `请求失败 (HTTP ${res.status})`
    try {
      const errBody = (await res.json()) as { error?: string }
      if (errBody.error) msg = errBody.error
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

export function fetchGlobalSearch(query: string): Promise<GlobalSearchResponse> {
  const sp = new URLSearchParams({ q: query })
  return requestJSON<GlobalSearchResponse>(`/api/v1/explore/search?${sp.toString()}`)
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

export function fetchAlbums(params?: {
  q?: string
  coserId?: number
  collectionId?: number
  hasVideo?: boolean | null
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

export function fetchJunkFiles(): Promise<{ items: JunkFile[]; total: number }> {
  return requestJSON<{ items: JunkFile[]; total: number }>('/api/v1/library/junk-files')
}
