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

export async function fetchHealth(): Promise<HealthStatus> {
  const res = await fetch('/api/v1/health')
  if (!res.ok) {
    throw new Error(`健康检查请求失败: HTTP ${res.status}`)
  }
  return res.json() as Promise<HealthStatus>
}
