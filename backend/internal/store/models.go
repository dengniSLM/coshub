package store

import "time"

// ThumbStatus 标识媒体缩略图生成状态
const (
	ThumbStatusPending int16 = 0
	ThumbStatusReady   int16 = 1
	ThumbStatusFailed  int16 = 2
)

// Coser 表示一位 Coser 或摄影机构实体
type Coser struct {
	ID               int64      `json:"id"`
	DirName          string     `json:"dirName"`
	CodePrefix       string     `json:"codePrefix"`
	Name             string     `json:"name"`
	Aliases          []string   `json:"aliases"`
	Description      string     `json:"description"`
	AvatarMediaID    *int64     `json:"avatarMediaId"`
	IsFavorite       bool       `json:"isFavorite"`
	FavoriteAt       *time.Time `json:"favoriteAt,omitempty"`
	AlbumCount       int        `json:"albumCount"`
	ImageCount       int        `json:"imageCount"`
	VideoCount       int        `json:"videoCount"`
	ArchiveCount     int        `json:"archiveCount"`
	TotalSizeBytes   int64      `json:"totalSizeBytes"`
	IsManualOverride bool       `json:"isManualOverride"`
	CreatedAt        time.Time  `json:"createdAt"`
	UpdatedAt        time.Time  `json:"updatedAt"`
}

// Collection 表示 Coser 下的二级分类夹（如年份、子模特、合集包）
type Collection struct {
	ID        int64     `json:"id"`
	CoserID   int64     `json:"coserId"`
	Name      string    `json:"name"`
	RelPath   string    `json:"relPath"`
	SortOrder int       `json:"sortOrder"`
	CreatedAt time.Time `json:"createdAt"`
}

// CoserDetail 聚合 Coser 详情与下属二级分类列表
type CoserDetail struct {
	Coser
	Collections []Collection `json:"collections"`
}

// Album 表示一套作品写真/视频集
type Album struct {
	ID               int64      `json:"id"`
	CoserID          int64      `json:"coserId"`
	CoserName        string     `json:"coserName,omitempty"`
	CollectionID     *int64     `json:"collectionId"`
	CollectionName   string     `json:"collectionName,omitempty"`
	RelPath          string     `json:"relPath"`
	RawDirName       string     `json:"rawDirName"`
	IssueCode        string     `json:"issueCode"`
	ThemeTitle       string     `json:"themeTitle"`
	DeclaredSpec     string     `json:"declaredSpec"`
	CoverMediaID     *int64     `json:"coverMediaId"`
	ImageCount       int        `json:"imageCount"`
	VideoCount       int        `json:"videoCount"`
	TotalSizeBytes   int64      `json:"totalSizeBytes"`
	HasVideo         bool       `json:"hasVideo"`
	IsFavorite       bool       `json:"isFavorite"`
	FavoriteAt       *time.Time `json:"favoriteAt,omitempty"`
	ReadStatus       int16      `json:"readStatus"`
	LastReadMediaID  *int64     `json:"lastReadMediaId"`
	LastReadIndex    int        `json:"lastReadIndex"`
	LastReadAt       *time.Time `json:"lastReadAt,omitempty"`
	DirMtime         *time.Time `json:"dirMtime,omitempty"`
	IsManualOverride bool       `json:"isManualOverride"`
	PreviewMediaIDs  []int64    `json:"previewMediaIds,omitempty"`
	CreatedAt        time.Time  `json:"createdAt"`
	UpdatedAt        time.Time  `json:"updatedAt"`
}

// AlbumSection 表示套图内部子分组（如 正片、自拍、SP）
type AlbumSection struct {
	ID         int64  `json:"id"`
	AlbumID    int64  `json:"albumId"`
	Name       string `json:"name"`
	RelPath    string `json:"relPath"`
	SortOrder  int    `json:"sortOrder"`
	MediaCount int    `json:"mediaCount"`
}

// MediaItem 表示单张图片或单个视频
type MediaItem struct {
	ID              int64      `json:"id"`
	AlbumID         int64      `json:"albumId"`
	SectionID       *int64     `json:"sectionId"`
	RelPath         string     `json:"relPath"`
	FileName        string     `json:"fileName"`
	Ext             string     `json:"ext"`
	MediaType       string     `json:"mediaType"` // "image" | "video"
	SortKey         string     `json:"sortKey"`
	FileSizeBytes   int64      `json:"fileSizeBytes"`
	FileMtime       *time.Time `json:"fileMtime,omitempty"`
	Width           int        `json:"width"`
	Height          int        `json:"height"`
	DominantColor   string     `json:"dominantColor"`
	DurationSec     float64    `json:"durationSec"`
	VideoCodec      string     `json:"videoCodec,omitempty"`
	AudioCodec      string     `json:"audioCodec,omitempty"`
	NeedsTranscode  bool       `json:"needsTranscode"`
	LastPositionSec float64    `json:"lastPositionSec"`
	ThumbStatus     int16      `json:"thumbStatus"`
	ThumbRelPath    string     `json:"thumbRelPath,omitempty"`
	IsFavorite      bool       `json:"isFavorite"`
	FavoriteAt      *time.Time `json:"favoriteAt,omitempty"`
	CreatedAt       time.Time  `json:"createdAt"`
}

// AdjacentAlbumSummary 表示同 Coser 下相邻（上一套 / 下一套）作品的轻量导航摘要
type AdjacentAlbumSummary struct {
	ID           int64  `json:"id"`
	IssueCode    string `json:"issueCode"`
	ThemeTitle   string `json:"themeTitle"`
	CoverMediaID *int64 `json:"coverMediaId"`
	ImageCount   int    `json:"imageCount"`
	VideoCount   int    `json:"videoCount"`
	ReadStatus   int16  `json:"readStatus"`
}

// AlbumTagBadge 表示套图上的单个标签及其来源（手工策展 vs 离线 AI 视觉识别）
type AlbumTagBadge struct {
	Name       string  `json:"name"`
	Category   string  `json:"category"`
	Source     string  `json:"source"` // "manual" | "ai"
	Confidence float32 `json:"confidence"`
}

// AlbumDetail 聚合套图完整详情、自定义标签、AI 视觉标签、子分组、相邻作品导航及自然排序后的全部媒体文件
type AlbumDetail struct {
	Album
	Tags       []string              `json:"tags"`
	AITags     []AlbumTagBadge       `json:"aiTags"`
	Sections   []AlbumSection        `json:"sections"`
	MediaItems []MediaItem           `json:"mediaItems"`
	PrevAlbum  *AdjacentAlbumSummary `json:"prevAlbum,omitempty"`
	NextAlbum  *AdjacentAlbumSummary `json:"nextAlbum,omitempty"`
}

// MediaWithContext 在单张媒体基础上附带所属套图与 Coser 溯源信息（用于精选墙与随机神图流）
type MediaWithContext struct {
	MediaItem
	AlbumTitle string `json:"albumTitle"`
	IssueCode  string `json:"issueCode"`
	CoserID    int64  `json:"coserId"`
	CoserName  string `json:"coserName"`
}

// ArchivePackage 表示未解压的归档压缩包记录
type ArchivePackage struct {
	ID               int64      `json:"id"`
	CoserID          *int64     `json:"coserId"`
	CoserName        string     `json:"coserName,omitempty"`
	BatchLabel       string     `json:"batchLabel"`
	RelPath          string     `json:"relPath"`
	FileName         string     `json:"fileName"`
	VolumePaths      []string   `json:"volumePaths"`
	DetectedFormat   string     `json:"detectedFormat"`
	TotalSizeBytes   int64      `json:"totalSizeBytes"`
	Status           string     `json:"status"`
	ErrorMessage     string     `json:"errorMessage,omitempty"`
	ExtractedAlbumID *int64     `json:"extractedAlbumId,omitempty"`
	FileMtime        *time.Time `json:"fileMtime,omitempty"`
	CreatedAt        time.Time  `json:"createdAt"`
	UpdatedAt        time.Time  `json:"updatedAt"`
}

// JunkFile 表示扫描隔离出的推广广告冗余文件
type JunkFile struct {
	ID            int64     `json:"id"`
	RelPath       string    `json:"relPath"`
	FileName      string    `json:"fileName"`
	FileSizeBytes int64     `json:"fileSizeBytes"`
	MatchedRule   string    `json:"matchedRule"`
	DiscoveredAt  time.Time `json:"discoveredAt"`
}

// ThemeChip 表示一个自定义标签或自动聚类出的高频角色/服饰主题词胶囊
type ThemeChip struct {
	Name       string `json:"name"`
	Kind       string `json:"kind"` // "tag" | "theme"
	Category   string `json:"category,omitempty"`
	AlbumCount int    `json:"albumCount"`
}

// ExploreThemesResponse 聚合全库自定义标签、离线 AI 视觉标签与标题自动高频主题词
type ExploreThemesResponse struct {
	CustomTags []ThemeChip `json:"customTags"`
	AITags     []ThemeChip `json:"aiTags"`
	AutoThemes []ThemeChip `json:"autoThemes"`
}

// LibraryOverview 聚合全库统计概览、继续浏览与最近新增作品
type LibraryOverview struct {
	CoserCount         int     `json:"coserCount"`
	AlbumCount         int     `json:"albumCount"`
	ImageCount         int     `json:"imageCount"`
	VideoCount         int     `json:"videoCount"`
	ArchiveCount       int     `json:"archiveCount"`
	JunkCount          int     `json:"junkCount"`
	TotalSizeBytes     int64   `json:"totalSizeBytes"`
	ThumbReadyCount    int     `json:"thumbReadyCount"`
	ThumbPendingCount  int     `json:"thumbPendingCount"`
	FavoriteCoserCount int     `json:"favoriteCoserCount"`
	FavoriteAlbumCount int     `json:"favoriteAlbumCount"`
	FavoriteMediaCount int     `json:"favoriteMediaCount"`
	ContinueAlbums     []Album `json:"continueAlbums"`
	RecentAlbums       []Album `json:"recentAlbums"`
}

// Upsert 输入参数结构体

type UpsertCoserInput struct {
	DirName    string
	CodePrefix string
	Name       string
	Aliases    []string
}

type UpsertCollectionInput struct {
	CoserID   int64
	Name      string
	RelPath   string
	SortOrder int
}

type UpsertAlbumInput struct {
	CoserID      int64
	CollectionID *int64
	RelPath      string
	RawDirName   string
	IssueCode    string
	ThemeTitle   string
	DeclaredSpec string
	DirMtime     time.Time
}

type UpsertSectionInput struct {
	AlbumID   int64
	Name      string
	RelPath   string
	SortOrder int
}

type UpsertMediaInput struct {
	AlbumID       int64
	SectionID     *int64
	RelPath       string
	FileName      string
	Ext           string
	MediaType     string
	SortKey       string
	FileSizeBytes int64
	FileMtime     time.Time
}

type UpsertArchiveInput struct {
	CoserID        *int64
	BatchLabel     string
	RelPath        string
	FileName       string
	VolumePaths    []string
	DetectedFormat string
	TotalSizeBytes int64
	FileMtime      time.Time
}

type UpsertJunkInput struct {
	RelPath       string
	FileName      string
	FileSizeBytes int64
	MatchedRule   string
}

type MediaThumbUpdate struct {
	MediaID        int64
	Width          int
	Height         int
	DominantColor  string
	DHash          int64
	DurationSec    float64
	VideoCodec     string
	AudioCodec     string
	NeedsTranscode bool
	ThumbRelPath   string
	ThumbStatus    int16
}

// 查询筛选结构体

type CoserFilter struct {
	Query        string
	FavoriteOnly bool
	SortBy       string // "code" | "name" | "albums" | "images" | "size"
}

type AlbumFilter struct {
	Query        string
	CoserID      *int64
	CollectionID *int64
	HasVideo     *bool
	ReadStatus   *int16
	FavoriteOnly bool
	SortBy       string // "issue" | "issue_desc" | "recent" | "images" | "size" | "last_read" | "random"
	Limit        int
	Offset       int
}

type AlbumListResult struct {
	Items []Album `json:"items"`
	Total int     `json:"total"`
}

type FavoriteMediaFilter struct {
	CoserID   *int64
	MediaType string // "" | "image" | "video"
	SortBy    string // "recent" | "random"
	Limit     int
	Offset    int
}

type FavoriteMediaListResult struct {
	Items []MediaWithContext `json:"items"`
	Total int                `json:"total"`
}

// VideoFilter 定义全库独立「视频馆」的多维筛选与排序参数
type VideoFilter struct {
	Query          string
	CoserID        *int64
	FavoriteOnly   bool
	DurationBucket string // "" | "short" (<60s) | "medium" (60~300s) | "long" (>300s)
	SortBy         string // "recent" | "duration" | "size" | "last_played" | "random"
	Limit          int
	Offset         int
}

type VideoListResult struct {
	Items []MediaWithContext `json:"items"`
	Total int                `json:"total"`
}

// Playlist 表示用户创建的自定义主题画册或视频播单
type Playlist struct {
	ID              int64     `json:"id"`
	Name            string    `json:"name"`
	Description     string    `json:"description"`
	CoverMediaID    *int64    `json:"coverMediaId"`
	PreviewMediaIDs []int64   `json:"previewMediaIds,omitempty"`
	ItemCount       int       `json:"itemCount"`
	ImageCount      int       `json:"imageCount"`
	VideoCount      int       `json:"videoCount"`
	TotalSizeBytes  int64     `json:"totalSizeBytes"`
	CreatedAt       time.Time `json:"createdAt"`
	UpdatedAt       time.Time `json:"updatedAt"`
}

// PlaylistDetail 聚合画册统计信息与分页媒体条目（含原套图/Coser 溯源上下文）
type PlaylistDetail struct {
	Playlist
	Items []MediaWithContext `json:"items"`
	Total int                `json:"total"`
}

type PatchPlaylistInput struct {
	Name         *string
	Description  *string
	CoverMediaID *int64
}

// PromoteCollectionInput 定义将二级子模特合集拆分为独立 Coser 或划转合并至已有 Coser 的参数
type PromoteCollectionInput struct {
	TargetCoserID *int64
	NewCoserName  string
}

// PromoteCollectionResult 返回二级合集拆分/划转后的目标 Coser 与迁移套图数
type PromoteCollectionResult struct {
	TargetCoser     CoserDetail `json:"targetCoser"`
	MovedAlbumCount int         `json:"movedAlbumCount"`
	SourceCoserID   int64       `json:"sourceCoserId"`
}

// ExportMediaEntry 描述流式 ZIP 打包所需的单个源文件记录及导出归档内子目录上下文
type ExportMediaEntry struct {
	MediaID    int64
	RelPath    string
	FileName   string
	AlbumTitle string
	IssueCode  string
	CoserName  string
	Section    string
}

type PatchCoserInput struct {
	Name          *string
	Aliases       *[]string
	Description   *string
	AvatarMediaID *int64
}

type PatchAlbumInput struct {
	ThemeTitle   *string
	IssueCode    *string
	CoserID      *int64
	CoverMediaID *int64
	Tags         *[]string
}

type AlbumProgressInput struct {
	LastReadMediaID *int64
	LastReadIndex   int
	ReadStatus      int16 // 0:未读, 1:阅读中, 2:已看完
}

type RandomAlbumFilter struct {
	UnreadOnly bool
	HasVideo   *bool
	CoserID    *int64
}

// ArchivePassword 表示密码本中的单条常用解压密码记录
type ArchivePassword struct {
	ID        int64      `json:"id"`
	Password  string     `json:"password"`
	Note      string     `json:"note"`
	Enabled   bool       `json:"enabled"`
	HitCount  int        `json:"hitCount"`
	LastHitAt *time.Time `json:"lastHitAt,omitempty"`
	CreatedAt time.Time  `json:"createdAt"`
	UpdatedAt time.Time  `json:"updatedAt"`
}

type PatchArchivePasswordInput struct {
	Note    *string
	Enabled *bool
}

// ArchiveExtractionLog 记录单次归档包解压历史战报与产出的套图信息
type ArchiveExtractionLog struct {
	ID                int64     `json:"id"`
	ArchiveID         *int64    `json:"archiveId,omitempty"`
	CoserID           *int64    `json:"coserId,omitempty"`
	CoserName         string    `json:"coserName,omitempty"`
	BatchLabel        string    `json:"batchLabel"`
	RelPath           string    `json:"relPath"`
	FileName          string    `json:"fileName"`
	Status            string    `json:"status"`
	LayersExtracted   int       `json:"layersExtracted"`
	MediaExtracted    int       `json:"mediaExtracted"`
	JunkRemoved       int       `json:"junkRemoved"`
	JunkFreedBytes    int64     `json:"junkFreedBytes"`
	SourceDeleted     bool      `json:"sourceDeleted"`
	SourceFreedBytes  int64     `json:"sourceFreedBytes"`
	ExtractedPaths    []string  `json:"extractedPaths"`
	ExtractedAlbumIDs []int64   `json:"extractedAlbumIds"`
	ErrorMessage      string    `json:"errorMessage,omitempty"`
	DurationMs        int64     `json:"durationMs"`
	CreatedAt         time.Time `json:"createdAt"`
}

type CreateExtractionLogInput struct {
	ArchiveID         *int64
	CoserID           *int64
	CoserName         string
	BatchLabel        string
	RelPath           string
	FileName          string
	Status            string
	LayersExtracted   int
	MediaExtracted    int
	JunkRemoved       int
	JunkFreedBytes    int64
	SourceDeleted     bool
	SourceFreedBytes  int64
	ExtractedPaths    []string
	ExtractedAlbumIDs []int64
	ErrorMessage      string
	DurationMs        int64
}
