package db

import (
	"context"
	"math"
	"strings"
	"time"

	"lunaspire/src/common/types"
)

type CDNListFilter struct {
	Search     string
	Visibility string
	Status     string
	Sort       string
	Page       int
	Limit      int
}

type NotificationListFilter struct {
	UserID *int64
	Status string
	Search string
	Page   int
	Limit  int
}

func normalizePagination(page, limit int) (int, int) {
	if page < 1 {
		page = 1
	}
	if limit < 1 || limit > 100 {
		limit = 25
	}
	return page, limit
}

func GetHealth(ctx context.Context) types.DBHealth {
	out := types.DBHealth{}
	if DB == nil {
		out.Error = "database not initialized"
		return out
	}
	sqlDB, err := DB.DB()
	if err != nil {
		out.Error = err.Error()
		return out
	}

	start := time.Now()
	if err := sqlDB.PingContext(ctx); err != nil {
		out.Error = err.Error()
		return out
	}
	out.Connected = true
	out.LatencyMs = math.Round(float64(time.Since(start))/float64(time.Millisecond)*100) / 100

	stats := sqlDB.Stats()
	out.OpenConnections = stats.OpenConnections
	out.InUse = stats.InUse
	out.Idle = stats.Idle
	out.WaitCount = stats.WaitCount
	out.MaxOpenConnections = stats.MaxOpenConnections

	var dbSize int64
	if err := DB.WithContext(ctx).Raw("SELECT pg_database_size(current_database())").Scan(&dbSize).Error; err == nil {
		out.DatabaseSizeBytes = dbSize
	}
	return out
}

func GetCDNOverviewCounts(ctx context.Context) (types.CDNOverviewCounts, error) {
	var counts types.CDNOverviewCounts
	if DB == nil {
		return counts, nil
	}

	var agg struct {
		TotalActive        int64
		TotalDeleted       int64
		PublicActive       int64
		PrivateActive      int64
		LogicalActiveBytes int64
		TotalDownloads     int64
	}
	err := DB.WithContext(ctx).Raw(`
		SELECT
			COUNT(*) FILTER (WHERE deleted_at IS NULL) AS total_active,
			COUNT(*) FILTER (WHERE deleted_at IS NOT NULL) AS total_deleted,
			COUNT(*) FILTER (WHERE deleted_at IS NULL AND visibility = 'public') AS public_active,
			COUNT(*) FILTER (WHERE deleted_at IS NULL AND visibility = 'private') AS private_active,
			COALESCE(SUM(size) FILTER (WHERE deleted_at IS NULL), 0) AS logical_active_bytes,
			COALESCE(SUM(dn_count), 0) AS total_downloads
		FROM lunaspire_cdn
	`).Scan(&agg).Error
	if err != nil {
		return counts, err
	}

	counts.TotalActive = agg.TotalActive
	counts.TotalDeleted = agg.TotalDeleted
	counts.PublicActive = agg.PublicActive
	counts.PrivateActive = agg.PrivateActive
	counts.LogicalActiveBytes = agg.LogicalActiveBytes
	counts.TotalDownloads = agg.TotalDownloads

	var dedup struct {
		UniqueBytes int64
		UniqueBlobs int64
	}
	err = DB.WithContext(ctx).Raw(`
		SELECT COALESCE(SUM(size), 0) AS unique_bytes, COUNT(*) AS unique_blobs
		FROM (
			SELECT DISTINCT ON (storage_path) size
			FROM lunaspire_cdn
			WHERE deleted_at IS NULL
			ORDER BY storage_path, id
		) t
	`).Scan(&dedup).Error
	if err != nil {
		return counts, err
	}
	counts.UniqueActiveBytes = dedup.UniqueBytes
	counts.UniqueActiveBlobs = dedup.UniqueBlobs
	if counts.LogicalActiveBytes > counts.UniqueActiveBytes {
		counts.DedupSavedBytes = counts.LogicalActiveBytes - counts.UniqueActiveBytes
		counts.DedupRatio = math.Round(float64(counts.DedupSavedBytes)/float64(counts.LogicalActiveBytes)*1000) / 10
	}

	return counts, nil
}

func GetCDNStats(ctx context.Context) (types.CDNStats, error) {
	stats := types.CDNStats{
		TopMimetypes: []types.MimeStat{},
		DailyUploads: []types.DailyCount{},
	}
	if DB == nil {
		return stats, nil
	}

	counts, err := GetCDNOverviewCounts(ctx)
	if err != nil {
		return stats, err
	}
	stats.CDNOverviewCounts = counts

	var mimes []types.MimeStat
	if err := DB.WithContext(ctx).Raw(`
		SELECT COALESCE(NULLIF(mimetype, ''), 'unknown') AS mimetype,
		       COUNT(*) AS count,
		       COALESCE(SUM(size), 0) AS size
		FROM lunaspire_cdn
		WHERE deleted_at IS NULL
		GROUP BY mimetype
		ORDER BY count DESC, size DESC
		LIMIT 10
	`).Scan(&mimes).Error; err == nil && mimes != nil {
		stats.TopMimetypes = mimes
	}

	var daily []types.DailyCount
	if err := DB.WithContext(ctx).Raw(`
		SELECT to_char(d.day, 'YYYY-MM-DD') AS date,
		       COUNT(c.id) AS count,
		       COALESCE(SUM(c.size), 0) AS bytes
		FROM generate_series(CURRENT_DATE - INTERVAL '13 days', CURRENT_DATE, INTERVAL '1 day') AS d(day)
		LEFT JOIN lunaspire_cdn c
		  ON c.created_at::date = d.day::date
		GROUP BY d.day
		ORDER BY d.day ASC
	`).Scan(&daily).Error; err == nil && daily != nil {
		stats.DailyUploads = daily
	}

	return stats, nil
}

func ListCDNFiles(ctx context.Context, filter CDNListFilter) ([]LunaspireCDN, int64, error) {
	page, limit := normalizePagination(filter.Page, filter.Limit)

	q := DB.WithContext(ctx).Unscoped().Model(&LunaspireCDN{})
	switch strings.ToLower(strings.TrimSpace(filter.Status)) {
	case "deleted":
		q = q.Where("deleted_at IS NOT NULL")
	case "all":
	default:
		q = q.Where("deleted_at IS NULL")
	}

	switch strings.ToLower(strings.TrimSpace(filter.Visibility)) {
	case "public", "private":
		q = q.Where("visibility = ?", strings.ToLower(strings.TrimSpace(filter.Visibility)))
	}

	if s := strings.TrimSpace(filter.Search); s != "" {
		like := "%" + s + "%"
		q = q.Where(
			"original_name ILIKE ? OR filehash ILIKE ? OR object_id ILIKE ? OR user_id ILIKE ? OR mimetype ILIKE ?",
			like, like, like, like, like,
		)
	}

	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}

	orderBy := map[string]string{
		"newest":    "created_at DESC, id DESC",
		"oldest":    "created_at ASC, id ASC",
		"size":      "size DESC, id DESC",
		"downloads": "dn_count DESC, id DESC",
	}
	orderClause, ok := orderBy[strings.ToLower(strings.TrimSpace(filter.Sort))]
	if !ok {
		orderClause = orderBy["newest"]
	}

	var files []LunaspireCDN
	err := q.Order(orderClause).Limit(limit).Offset((page - 1) * limit).Find(&files).Error
	if files == nil {
		files = []LunaspireCDN{}
	}
	return files, total, err
}

func GetCDNFileDetail(ctx context.Context, id uint) (*LunaspireCDN, int64, error) {
	var file LunaspireCDN
	if err := DB.WithContext(ctx).Unscoped().First(&file, id).Error; err != nil {
		return nil, 0, err
	}
	var refs int64
	if file.StoragePath != "" {
		_ = DB.WithContext(ctx).Model(&LunaspireCDN{}).
			Where("storage_path = ?", file.StoragePath).
			Count(&refs).Error
	}
	return &file, refs, nil
}

func GetNotificationOverviewCounts(ctx context.Context) (types.NotificationOverviewCounts, error) {
	var counts types.NotificationOverviewCounts
	if DB == nil {
		return counts, nil
	}

	var agg struct {
		Total       int64
		Unread      int64
		UniqueUsers int64
	}
	err := DB.WithContext(ctx).Raw(`
		SELECT
			COUNT(*) AS total,
			COUNT(*) FILTER (WHERE viewed_at IS NULL) AS unread,
			COUNT(DISTINCT user_id) AS unique_users
		FROM notifications
	`).Scan(&agg).Error
	if err != nil {
		return counts, err
	}

	counts.Total = agg.Total
	counts.Unread = agg.Unread
	counts.Read = agg.Total - agg.Unread
	counts.UniqueUsers = agg.UniqueUsers
	return counts, nil
}

func GetNotificationStats(ctx context.Context) (types.NotificationStats, error) {
	stats := types.NotificationStats{
		DailyVolume: []types.DailyCount{},
	}
	if DB == nil {
		return stats, nil
	}

	counts, err := GetNotificationOverviewCounts(ctx)
	if err != nil {
		return stats, err
	}
	stats.NotificationOverviewCounts = counts

	var daily []types.DailyCount
	if err := DB.WithContext(ctx).Raw(`
		SELECT to_char(d.day, 'YYYY-MM-DD') AS date,
		       COUNT(n.id) AS count,
		       0 AS bytes
		FROM generate_series(CURRENT_DATE - INTERVAL '13 days', CURRENT_DATE, INTERVAL '1 day') AS d(day)
		LEFT JOIN notifications n
		  ON to_timestamp(n.created_at)::date = d.day::date
		GROUP BY d.day
		ORDER BY d.day ASC
	`).Scan(&daily).Error; err == nil && daily != nil {
		stats.DailyVolume = daily
	}

	return stats, nil
}

func ListNotifications(ctx context.Context, filter NotificationListFilter) ([]Notification, int64, error) {
	page, limit := normalizePagination(filter.Page, filter.Limit)

	q := DB.WithContext(ctx).Model(&Notification{})
	if filter.UserID != nil {
		q = q.Where("user_id = ?", *filter.UserID)
	}
	switch strings.ToLower(strings.TrimSpace(filter.Status)) {
	case "unread":
		q = q.Where("viewed_at IS NULL")
	case "read":
		q = q.Where("viewed_at IS NOT NULL")
	}
	if s := strings.TrimSpace(filter.Search); s != "" {
		like := "%" + s + "%"
		q = q.Where("title ILIKE ? OR content ILIKE ?", like, like)
	}

	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}

	var list []Notification
	err := q.Order("created_at DESC, id DESC").Limit(limit).Offset((page - 1) * limit).Find(&list).Error
	if list == nil {
		list = []Notification{}
	}
	return list, total, err
}
