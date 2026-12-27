package admin

import (
	"context"
	"time"

	"lunaspire/src/common/metrics"
	"lunaspire/src/common/types"
)

type Config struct {
	Addr       string
	APIPort    string
	Token      string
	AppEnv     string
	PublicDir  string
	StorageDir string
	CacheDir   string
}

type DiskStats struct {
	PublicCASBytes  int64     `json:"public_cas_bytes"`
	PublicCASFiles  int64     `json:"public_cas_files"`
	PrivateCASBytes int64     `json:"private_cas_bytes"`
	PrivateCASFiles int64     `json:"private_cas_files"`
	CacheBytes      int64     `json:"cache_bytes"`
	CacheFiles      int64     `json:"cache_files"`
	ScannedAt       time.Time `json:"scanned_at"`
}

type CacheVariant struct {
	Filename string    `json:"filename"`
	Size     int64     `json:"size"`
	ModTime  time.Time `json:"mod_time"`
}

type CDNFileItem struct {
	ID           uint       `json:"id"`
	Downloads    int        `json:"downloads"`
	ObjectID     string     `json:"object_id"`
	UserID       string     `json:"user_id"`
	Mimetype     string     `json:"mimetype"`
	Size         int64      `json:"size"`
	OriginalName string     `json:"original_name"`
	Visibility   string     `json:"visibility"`
	CreatedAt    time.Time  `json:"created_at"`
	DeletedAt    *time.Time `json:"deleted_at,omitempty"`
	DeleteReason string     `json:"delete_reason,omitempty"`
	StoragePath  string     `json:"storage_path"`
	Filehash     string     `json:"filehash"`
}

type CDNQuery struct {
	Search     string
	Visibility string
	Status     string
	Sort       string
	Page       int
	Limit      int
}

type CDNFilesPayload struct {
	Items []CDNFileItem `json:"items"`
	Total int64         `json:"total"`
	Page  int           `json:"page"`
	Limit int           `json:"limit"`
}

type CDNFileDetailPayload struct {
	File          CDNFileItem    `json:"file"`
	LiveRefs      int64          `json:"live_refs"`
	CacheVariants []CacheVariant `json:"cache_variants"`
}

type CDNStatsPayload struct {
	Stats   types.CDNStats     `json:"stats"`
	Disk    DiskStats          `json:"disk"`
	Resizer types.ResizerStats `json:"resizer"`
	Error   string             `json:"error,omitempty"`
}

type CacheClearResult struct {
	RemovedFiles int   `json:"removed_files"`
	FreedBytes   int64 `json:"freed_bytes"`
}

type NotificationItem struct {
	ID        uint   `json:"id"`
	Title     string `json:"title"`
	Content   string `json:"content"`
	Meta      any    `json:"meta"`
	UserID    int64  `json:"user_id"`
	ViewedAt  *int64 `json:"viewed_at,omitempty"`
	CreatedAt int64  `json:"created_at"`
	UpdatedAt int64  `json:"updated_at"`
}

type NotificationQuery struct {
	UserID *int64
	Status string
	Search string
	Page   int
	Limit  int
}

type NotificationsStatsPayload struct {
	Stats         types.NotificationStats `json:"stats"`
	Redis         types.RedisStats        `json:"redis"`
	ActiveStreams int64                   `json:"active_streams"`
	Error         string                  `json:"error,omitempty"`
}

type NotificationsListPayload struct {
	Items []NotificationItem `json:"items"`
	Total int64              `json:"total"`
	Page  int                `json:"page"`
	Limit int                `json:"limit"`
}

type RegisteredRoute struct {
	Method          string `json:"method"`
	Path            string `json:"path"`
	CustomRateLimit bool   `json:"custom_rate_limit"`
}

type ConfigEntry struct {
	Key    string `json:"key"`
	Value  string `json:"value"`
	Secret bool   `json:"secret,omitempty"`
}

type OverviewPayload struct {
	AppEnv         string                           `json:"app_env"`
	Metrics        metrics.OverviewMetrics          `json:"metrics"`
	DB             types.DBHealth                   `json:"db"`
	Redis          types.RedisStats                 `json:"redis"`
	RateLimit      types.RateLimitStats             `json:"rate_limit"`
	Resizer        types.ResizerStats               `json:"resizer"`
	Disk           DiskStats                        `json:"disk"`
	CDN            types.CDNOverviewCounts          `json:"cdn"`
	Notifications  types.NotificationOverviewCounts `json:"notifications"`
	RuntimeCurrent metrics.RuntimeSample            `json:"runtime_current"`
	Errors         []string                         `json:"errors,omitempty"`
}

type TrafficPayload struct {
	Traffic   metrics.TrafficMetrics `json:"traffic"`
	RateLimit types.RateLimitStats   `json:"rate_limit"`
}

type SystemPayload struct {
	AppEnv  string                  `json:"app_env"`
	Runtime metrics.RuntimeSnapshot `json:"runtime"`
	DB      types.DBHealth          `json:"db"`
	Redis   types.RedisStats        `json:"redis"`
	Routes  []RegisteredRoute       `json:"routes"`
	Config  []ConfigEntry           `json:"config"`
}

type JWTInspectResult struct {
	Valid   bool           `json:"valid"`
	Expired bool           `json:"expired"`
	Error   string         `json:"error,omitempty"`
	Header  map[string]any `json:"header,omitempty"`
	Claims  map[string]any `json:"claims,omitempty"`
}

type Provider interface {
	Overview(ctx context.Context) (OverviewPayload, error)
	Traffic(ctx context.Context) (TrafficPayload, error)
	CDNStats(ctx context.Context) (CDNStatsPayload, error)
	CDNFiles(ctx context.Context, q CDNQuery) (CDNFilesPayload, error)
	CDNFileDetail(ctx context.Context, id uint) (CDNFileDetailPayload, error)
	CDNPreviewPath(ctx context.Context, id uint) (storagePath string, mimetype string, err error)
	ClearImageCache(ctx context.Context) (CacheClearResult, error)
	NotificationsStats(ctx context.Context) (NotificationsStatsPayload, error)
	NotificationsList(ctx context.Context, q NotificationQuery) (NotificationsListPayload, error)
	SystemInfo(ctx context.Context) (SystemPayload, error)
	SignDevJWT(ctx context.Context, claims map[string]any) (string, error)
	InspectDevJWT(ctx context.Context, token string) (JWTInspectResult, error)
}
