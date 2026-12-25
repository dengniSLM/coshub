import type { ActiveArchiveJob, ArchivePackage, ArchiveQueueStatus } from '@/api/client'

export interface ArchiveTreeFolder {
  key: string
  name: string
  subLabel: string
  depth: number
  coserId: number | null
  subFolders: ArchiveTreeFolder[]
  directArchives: ArchivePackage[]
  allArchiveIds: number[]
  extractableIds: number[]
  totalCount: number
  totalBytes: number
  activeCount: number
  queuedCount: number
  issueCount: number
}

const naturalCollator = new Intl.Collator('zh-CN', {
  numeric: true,
  sensitivity: 'base',
})

interface MutableFolderNode {
  key: string
  name: string
  subLabel: string
  depth: number
  coserId: number | null
  childrenMap: Map<string, MutableFolderNode>
  directArchives: ArchivePackage[]
}

export function buildArchiveTree(
  archives: ArchivePackage[],
  queue: ArchiveQueueStatus | null | undefined,
  options?: { stripTopSegment?: boolean },
): {
  rootFolders: ArchiveTreeFolder[]
  rootDirectArchives: ArchivePackage[]
} {
  const stripTop = Boolean(options?.stripTopSegment)
  const activeMap = new Map<number, ActiveArchiveJob>()
  if (queue?.activeJobs) {
    for (const j of queue.activeJobs) {
      activeMap.set(j.archiveId, j)
    }
  } else if (queue?.currentJob) {
    activeMap.set(queue.currentJob.archiveId, queue.currentJob)
  }
  const queuedSet = new Set<number>(queue?.queuedArchiveIds || [])

  const topMap = new Map<string, MutableFolderNode>()
  const rootDirectArchives: ArchivePackage[] = []

  for (const arch of archives) {
    const cleanRel = (arch.relPath || arch.fileName).replace(/^\/+|\/+$/g, '')
    const parts = cleanRel.split('/').filter(Boolean)
    // 最后一段是归档文件名，前面的段是目录层级
    let dirSegments = parts.length > 1 ? parts.slice(0, -1) : []
    if (stripTop && dirSegments.length > 0) {
      dirSegments = dirSegments.slice(1)
    }

    if (dirSegments.length === 0) {
      rootDirectArchives.push(arch)
      continue
    }

    let currentMap = topMap
    let currentKeyPrefix = ''
    let currentNode: MutableFolderNode | undefined

    for (let d = 0; d < dirSegments.length; d++) {
      const seg = dirSegments[d]
      const nodeKey = currentKeyPrefix ? `${currentKeyPrefix}/${seg}` : seg
      currentKeyPrefix = nodeKey

      let node = currentMap.get(seg)
      if (!node) {
        let displayName = seg
        let subLabel = ''
        let coserId: number | null = null

        if (!stripTop && d === 0 && arch.coserName) {
          displayName = arch.coserName
          if (arch.coserName !== seg) {
            subLabel = seg
          }
          coserId = arch.coserId
        }

        node = {
          key: nodeKey,
          name: displayName,
          subLabel,
          depth: d,
          coserId,
          childrenMap: new Map(),
          directArchives: [],
        }
        currentMap.set(seg, node)
      }
      currentNode = node
      currentMap = node.childrenMap
    }

    currentNode?.directArchives.push(arch)
  }

  const finalizeNode = (mNode: MutableFolderNode): ArchiveTreeFolder => {
    const subFolders = Array.from(mNode.childrenMap.values())
      .map(finalizeNode)
      .sort((a, b) => naturalCollator.compare(a.name, b.name))

    const directArchives = [...mNode.directArchives].sort((a, b) =>
      naturalCollator.compare(a.fileName, b.fileName),
    )

    const allArchiveIds: number[] = []
    const extractableIds: number[] = []
    let totalBytes = 0
    let activeCount = 0
    let queuedCount = 0
    let issueCount = 0

    for (const sub of subFolders) {
      allArchiveIds.push(...sub.allArchiveIds)
      extractableIds.push(...sub.extractableIds)
      totalBytes += sub.totalBytes
      activeCount += sub.activeCount
      queuedCount += sub.queuedCount
      issueCount += sub.issueCount
    }

    for (const arch of directArchives) {
      allArchiveIds.push(arch.id)
      totalBytes += arch.totalSizeBytes
      const isAct = activeMap.has(arch.id)
      const isQue = !isAct && (queuedSet.has(arch.id) || arch.status === 'QUEUED')
      if (isAct) activeCount++
      if (isQue) queuedCount++
      if (!isAct && !isQue) {
        extractableIds.push(arch.id)
      }
      if (arch.status === 'NEED_PASSWORD' || arch.status === 'FAILED') {
        issueCount++
      }
    }

    return {
      key: mNode.key,
      name: mNode.name,
      subLabel: mNode.subLabel,
      depth: mNode.depth,
      coserId: mNode.coserId,
      subFolders,
      directArchives,
      allArchiveIds,
      extractableIds,
      totalCount: allArchiveIds.length,
      totalBytes,
      activeCount,
      queuedCount,
      issueCount,
    }
  }

  const rootFolders = Array.from(topMap.values())
    .map(finalizeNode)
    .sort((a, b) => naturalCollator.compare(a.name, b.name))

  rootDirectArchives.sort((a, b) => naturalCollator.compare(a.fileName, b.fileName))

  return { rootFolders, rootDirectArchives }
}

export function collectAllFolderKeys(folders: ArchiveTreeFolder[]): string[] {
  const keys: string[] = []
  const walk = (list: ArchiveTreeFolder[]) => {
    for (const f of list) {
      keys.push(f.key)
      if (f.subFolders.length > 0) {
        walk(f.subFolders)
      }
    }
  }
  walk(folders)
  return keys
}
