export function formatBytes(bytes: number): string {
  if (!bytes || bytes <= 0) return '0 B'
  const units = ['B', 'KB', 'MB', 'GB', 'TB']
  let val = bytes
  let idx = 0
  while (val >= 1024 && idx < units.length - 1) {
    val /= 1024
    idx++
  }
  const digits = idx >= 3 ? 2 : idx >= 2 ? 1 : 0
  return `${val.toFixed(digits)} ${units[idx]}`
}

export function formatDuration(seconds: number): string {
  if (!seconds || seconds <= 0) return '00:00'
  const total = Math.floor(seconds)
  const hrs = Math.floor(total / 3600)
  const mins = Math.floor((total % 3600) / 60)
  const secs = total % 60
  const pad = (n: number) => String(n).padStart(2, '0')
  if (hrs > 0) {
    return `${hrs}:${pad(mins)}:${pad(secs)}`
  }
  return `${pad(mins)}:${pad(secs)}`
}

export function mediaThumbUrl(mediaId: number): string {
  return `/api/v1/media/${mediaId}/thumb`
}

export function mediaPreviewUrl(mediaId: number): string {
  return `/api/v1/media/${mediaId}/preview`
}

export function mediaOriginalUrl(mediaId: number, download = false): string {
  return download
    ? `/api/v1/media/${mediaId}/original?download=1`
    : `/api/v1/media/${mediaId}/original`
}

export function mediaStreamUrl(
  mediaId: number,
  tier: 'direct' | 'compat' | 'h264' | boolean = 'direct',
): string {
  if (!tier || tier === 'direct') {
    return `/api/v1/media/${mediaId}/stream`
  }
  if (tier === 'h264') {
    return `/api/v1/media/${mediaId}/stream?transcode=h264`
  }
  return `/api/v1/media/${mediaId}/stream?transcode=1`
}
