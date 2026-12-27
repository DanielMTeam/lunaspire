package types

type DBHealth struct {
	Connected          bool    `json:"connected"`
	LatencyMs          float64 `json:"latency_ms"`
	DatabaseSizeBytes  int64   `json:"database_size_bytes"`
	OpenConnections    int     `json:"open_connections"`
	InUse              int     `json:"in_use"`
	Idle               int     `json:"idle"`
	WaitCount          int64   `json:"wait_count"`
	MaxOpenConnections int     `json:"max_open_connections"`
	Error              string  `json:"error,omitempty"`
}

type RedisQueueInfo struct {
	Key        string `json:"key"`
	UserID     string `json:"user_id"`
	Length     int64  `json:"length"`
	TTLSeconds int64  `json:"ttl_seconds"`
}

type RedisStats struct {
	Connected           bool             `json:"connected"`
	LatencyMs           float64          `json:"latency_ms"`
	Version             string           `json:"version"`
	UptimeSeconds       int64            `json:"uptime_seconds"`
	UsedMemoryBytes     int64            `json:"used_memory_bytes"`
	UsedMemoryHuman     string           `json:"used_memory_human"`
	ConnectedClients    int64            `json:"connected_clients"`
	TotalCommands       int64            `json:"total_commands"`
	OpsPerSec           int64            `json:"ops_per_sec"`
	ActiveNotifyQueues  int              `json:"active_notify_queues"`
	TotalQueuedMessages int64            `json:"total_queued_messages"`
	QueuesTruncated     bool             `json:"queues_truncated"`
	Queues              []RedisQueueInfo `json:"queues"`
	Error               string           `json:"error,omitempty"`
}

type RateLimitStats struct {
	TrackedClients    int    `json:"tracked_clients"`
	MaxClients        int    `json:"max_clients"`
	DefaultLimitRPM   int    `json:"default_limit_rpm"`
	DefaultDisabled   bool   `json:"default_disabled"`
	ServiceLimitRPM   int    `json:"service_limit_rpm"`
	ServiceDisabled   bool   `json:"service_disabled"`
	TotalRejected     int64  `json:"total_rejected"`
	TrustedProxyCount int    `json:"trusted_proxy_count"`
	RealIPHeader      string `json:"real_ip_header"`
}

type ResizerStats struct {
	MaxConcurrency     int   `json:"max_concurrency"`
	MaxVariantsPerHash int   `json:"max_variants_per_hash"`
	ActiveWorkers      int64 `json:"active_workers"`
	CacheHits          int64 `json:"cache_hits"`
	CacheMisses        int64 `json:"cache_misses"`
	ResizeErrors       int64 `json:"resize_errors"`
}

type MimeStat struct {
	Mimetype string `json:"mimetype"`
	Count    int64  `json:"count"`
	Size     int64  `json:"size"`
}

type DailyCount struct {
	Date  string `json:"date"`
	Count int64  `json:"count"`
	Bytes int64  `json:"bytes"`
}

type CDNOverviewCounts struct {
	TotalActive        int64   `json:"total_active"`
	TotalDeleted       int64   `json:"total_deleted"`
	PublicActive       int64   `json:"public_active"`
	PrivateActive      int64   `json:"private_active"`
	LogicalActiveBytes int64   `json:"logical_active_bytes"`
	UniqueActiveBytes  int64   `json:"unique_active_bytes"`
	UniqueActiveBlobs  int64   `json:"unique_active_blobs"`
	DedupSavedBytes    int64   `json:"dedup_saved_bytes"`
	DedupRatio         float64 `json:"dedup_ratio"`
	TotalDownloads     int64   `json:"total_downloads"`
}

type CDNStats struct {
	CDNOverviewCounts
	TopMimetypes []MimeStat   `json:"top_mimetypes"`
	DailyUploads []DailyCount `json:"daily_uploads"`
}

type NotificationOverviewCounts struct {
	Total       int64 `json:"total"`
	Unread      int64 `json:"unread"`
	Read        int64 `json:"read"`
	UniqueUsers int64 `json:"unique_users"`
}

type NotificationStats struct {
	NotificationOverviewCounts
	DailyVolume []DailyCount `json:"daily_volume"`
}
