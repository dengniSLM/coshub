package archive

import (
	"fmt"
	"math"
	"syscall"
)

// DiskSpaceStats 描述媒体源存储卷的总容量、非特权可用容量与剩余空间百分比
type DiskSpaceStats struct {
	TotalBytes  uint64  `json:"totalBytes"`
	AvailBytes  uint64  `json:"availBytes"`
	FreePercent float64 `json:"freePercent"`
}

// DiskSpaceProbe 定义磁盘空间探测函数签名（默认调用 syscall.Statfs，测试可注入模拟探针）
type DiskSpaceProbe func(path string) (DiskSpaceStats, error)

// StatfsDiskSpace 查询指定目录所在文件系统的真实剩余可用空间百分比（与 df 可用比例一致）
func StatfsDiskSpace(path string) (DiskSpaceStats, error) {
	var st syscall.Statfs_t
	if err := syscall.Statfs(path, &st); err != nil {
		return DiskSpaceStats{}, fmt.Errorf("查询存储卷空间状态失败 (%s): %w", path, err)
	}
	bsize := uint64(st.Bsize)
	total := st.Blocks * bsize
	avail := st.Bavail * bsize

	freePct := 100.0
	if total > 0 {
		rawPct := (float64(avail) * 100.0) / float64(total)
		freePct = math.Round(rawPct*100) / 100
	}
	return DiskSpaceStats{
		TotalBytes:  total,
		AvailBytes:  avail,
		FreePercent: freePct,
	}, nil
}
