package live

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strings"
	"time"

	"lunaspire/src/admin"
	"lunaspire/src/common/cas"
	"lunaspire/src/common/db"
	"lunaspire/src/common/env"
	"lunaspire/src/common/jwt"
	"lunaspire/src/common/metrics"
	"lunaspire/src/common/ratelimit"
	"lunaspire/src/common/rdb"
	"lunaspire/src/common/types"
	"lunaspire/src/services/images"

	baseJWT "github.com/golang-jwt/jwt/v5"
)

type LiveProvider struct {
	appEnv string
	disk   *admin.DiskScanner
	routes []admin.RegisteredRoute
}

func NewLiveProvider(routes []types.RouteOptions) *LiveProvider {
	reg := make([]admin.RegisteredRoute, 0, len(routes))
	for _, rt := range routes {
		reg = append(reg, admin.RegisteredRoute{
			Method:          rt.Method,
			Path:            rt.Path,
			CustomRateLimit: rt.RateLimit != nil,
		})
	}
	return &LiveProvider{
		appEnv: env.Get("APP_ENV", "production"),
		disk:   admin.NewDiskScanner("public", "storage", "public/cache"),
		routes: reg,
	}
}

func convertCDNFile(f db.LunaspireCDN) admin.CDNFileItem {
	var delAt *time.Time
	if f.DeletedAt.Valid {
		t := f.DeletedAt.Time
		delAt = &t
	}
	return admin.CDNFileItem{
		ID:           f.ID,
		Downloads:    f.DnCount,
		ObjectID:     f.ObjectID,
		UserID:       f.UserID,
		Mimetype:     f.Mimetype,
		Size:         f.Size,
		OriginalName: f.OriginalName,
		Visibility:   f.Visibility,
		CreatedAt:    f.CreatedAt,
		DeletedAt:    delAt,
		DeleteReason: f.DeleteReason,
		StoragePath:  f.StoragePath,
		Filehash:     f.Filehash,
	}
}

func (p *LiveProvider) Overview(ctx context.Context) (admin.OverviewPayload, error) {
	var errs []string
	cdnCounts, err := db.GetCDNOverviewCounts(ctx)
	if err != nil {
		errs = append(errs, "cdn: "+err.Error())
	}
	notifCounts, err := db.GetNotificationOverviewCounts(ctx)
	if err != nil {
		errs = append(errs, "notifications: "+err.Error())
	}

	return admin.OverviewPayload{
		AppEnv:         p.appEnv,
		Metrics:        metrics.OverviewSnapshot(),
		DB:             db.GetHealth(ctx),
		Redis:          rdb.GetStats(ctx, false),
		RateLimit:      ratelimit.Stats(),
		Resizer:        images.Stats(),
		Disk:           p.disk.Stats(),
		CDN:            cdnCounts,
		Notifications:  notifCounts,
		RuntimeCurrent: metrics.RuntimeCurrent(),
		Errors:         errs,
	}, nil
}

func (p *LiveProvider) Traffic(ctx context.Context) (admin.TrafficPayload, error) {
	return admin.TrafficPayload{
		Traffic:   metrics.TrafficSnapshot(),
		RateLimit: ratelimit.Stats(),
	}, nil
}

func (p *LiveProvider) CDNStats(ctx context.Context) (admin.CDNStatsPayload, error) {
	stats, err := db.GetCDNStats(ctx)
	payload := admin.CDNStatsPayload{
		Stats:   stats,
		Disk:    p.disk.Stats(),
		Resizer: images.Stats(),
	}
	if err != nil {
		payload.Error = err.Error()
	}
	return payload, nil
}

func (p *LiveProvider) CDNFiles(ctx context.Context, q admin.CDNQuery) (admin.CDNFilesPayload, error) {
	rows, total, err := db.ListCDNFiles(ctx, db.CDNListFilter{
		Search:     q.Search,
		Visibility: q.Visibility,
		Status:     q.Status,
		Sort:       q.Sort,
		Page:       q.Page,
		Limit:      q.Limit,
	})
	if err != nil {
		return admin.CDNFilesPayload{}, err
	}
	items := make([]admin.CDNFileItem, 0, len(rows))
	for _, r := range rows {
		items = append(items, convertCDNFile(r))
	}
	return admin.CDNFilesPayload{
		Items: items,
		Total: total,
		Page:  q.Page,
		Limit: q.Limit,
	}, nil
}

func (p *LiveProvider) CDNFileDetail(ctx context.Context, id uint) (admin.CDNFileDetailPayload, error) {
	f, refs, err := db.GetCDNFileDetail(ctx, id)
	if err != nil {
		return admin.CDNFileDetailPayload{}, err
	}
	return admin.CDNFileDetailPayload{
		File:          convertCDNFile(*f),
		LiveRefs:      refs,
		CacheVariants: admin.ListCacheVariants("public/cache", f.Filehash),
	}, nil
}

func (p *LiveProvider) CDNPreviewPath(ctx context.Context, id uint) (string, string, error) {
	f, _, err := db.GetCDNFileDetail(ctx, id)
	if err != nil {
		return "", "", err
	}
	if f.DeletedAt.Valid || f.Visibility != cas.VisibilityPublic {
		return "", "", errors.New("preview unavailable")
	}
	return f.StoragePath, f.Mimetype, nil
}

func (p *LiveProvider) ClearImageCache(ctx context.Context) (admin.CacheClearResult, error) {
	removed, freed, err := images.ClearAllCache()
	p.disk.Invalidate()
	return admin.CacheClearResult{
		RemovedFiles: removed,
		FreedBytes:   freed,
	}, err
}

func (p *LiveProvider) NotificationsStats(ctx context.Context) (admin.NotificationsStatsPayload, error) {
	stats, err := db.GetNotificationStats(ctx)
	payload := admin.NotificationsStatsPayload{
		Stats:         stats,
		Redis:         rdb.GetStats(ctx, true),
		ActiveStreams: metrics.ActiveStreams(),
	}
	if err != nil {
		payload.Error = err.Error()
	}
	return payload, nil
}

func (p *LiveProvider) NotificationsList(ctx context.Context, q admin.NotificationQuery) (admin.NotificationsListPayload, error) {
	rows, total, err := db.ListNotifications(ctx, db.NotificationListFilter{
		UserID: q.UserID,
		Status: q.Status,
		Search: q.Search,
		Page:   q.Page,
		Limit:  q.Limit,
	})
	if err != nil {
		return admin.NotificationsListPayload{}, err
	}
	items := make([]admin.NotificationItem, 0, len(rows))
	for _, r := range rows {
		var meta any
		if len(r.Meta) > 0 {
			_ = json.Unmarshal(r.Meta, &meta)
		}
		items = append(items, admin.NotificationItem{
			ID:        r.ID,
			Title:     r.Title,
			Content:   r.Content,
			Meta:      meta,
			UserID:    r.UserId,
			ViewedAt:  r.ViewedAt,
			CreatedAt: r.CreatedAt,
			UpdatedAt: r.UpdatedAt,
		})
	}
	return admin.NotificationsListPayload{
		Items: items,
		Total: total,
		Page:  q.Page,
		Limit: q.Limit,
	}, nil
}

func secretStatus(key string) string {
	if strings.TrimSpace(env.Get(key, "")) != "" {
		return "Configured"
	}
	return "Not set"
}

func (p *LiveProvider) SystemInfo(ctx context.Context) (admin.SystemPayload, error) {
	cfg := []admin.ConfigEntry{
		{Key: "APP_ENV", Value: env.Get("APP_ENV", "production")},
		{Key: "PORT", Value: env.Get("PORT", "8080")},
		{Key: "ADMIN_ADDR", Value: env.Get("ADMIN_ADDR", "127.0.0.1:8081")},
		{Key: "ADMIN_TOKEN", Value: secretStatus("ADMIN_TOKEN"), Secret: true},
		{Key: "RATE_LIMIT", Value: env.Get("RATE_LIMIT", "30")},
		{Key: "RATE_LIMIT_MAX_CLIENTS", Value: env.Get("RATE_LIMIT_MAX_CLIENTS", "10000")},
		{Key: "NOTIFICATION_SERVICE_RATE_LIMIT", Value: env.Get("NOTIFICATION_SERVICE_RATE_LIMIT", "30")},
		{Key: "REAL_IP_HEADER", Value: env.Get("REAL_IP_HEADER", "CF-Connecting-IP")},
		{Key: "TRUSTED_PROXY_CIDRS", Value: env.Get("TRUSTED_PROXY_CIDRS", "")},
		{Key: "CORS_ALLOWED_ORIGINS", Value: env.Get("CORS_ALLOWED_ORIGINS", "*")},
		{Key: "FILESIZE_LIMIT", Value: env.Get("FILESIZE_LIMIT", "100") + " MB"},
		{Key: "IMAGE_CACHE_MAX_VARIANTS", Value: env.Get("IMAGE_CACHE_MAX_VARIANTS", "32")},
		{Key: "DB_HOST", Value: env.Get("DB_HOST", "127.0.0.1") + ":" + env.Get("DB_PORT", "5432")},
		{Key: "DB_NAME", Value: env.Get("DB_NAME", "lunaspire")},
		{Key: "DB_SSL", Value: env.Get("DB_SSL", "disable")},
		{Key: "DB_PASS", Value: secretStatus("DB_PASS"), Secret: true},
		{Key: "REDIS_ADDR", Value: env.Get("REDIS_ADDR", "127.0.0.1:6379")},
		{Key: "REDIS_DB", Value: env.Get("REDIS_DB", "0")},
		{Key: "REDIS_PASS", Value: secretStatus("REDIS_PASS"), Secret: true},
		{Key: "JWT_SECRET", Value: secretStatus("JWT_SECRET"), Secret: true},
		{Key: "JWT_ISSUER", Value: env.Get("JWT_ISSUER", "")},
		{Key: "JWT_AUDIENCE", Value: env.Get("JWT_AUDIENCE", "")},
		{Key: "DEV_JWT_SECRET", Value: secretStatus("DEV_JWT_SECRET"), Secret: true},
	}

	return admin.SystemPayload{
		AppEnv:  p.appEnv,
		Runtime: metrics.RuntimeSnapshotData(),
		DB:      db.GetHealth(ctx),
		Redis:   rdb.GetStats(ctx, false),
		Routes:  p.routes,
		Config:  cfg,
	}, nil
}

func (p *LiveProvider) SignDevJWT(ctx context.Context, claims map[string]any) (string, error) {
	if p.appEnv != "development" {
		return "", errors.New("dev JWT signing disabled in production")
	}
	mc := baseJWT.MapClaims{}
	for k, v := range claims {
		mc[k] = v
	}
	if _, ok := mc["iat"]; !ok {
		mc["iat"] = time.Now().Unix()
	}
	if _, ok := mc["exp"]; !ok {
		mc["exp"] = time.Now().Add(time.Hour).Unix()
	}
	if jwt.Issuer() != "" {
		if _, ok := mc["iss"]; !ok {
			mc["iss"] = jwt.Issuer()
		}
	}
	if jwt.Audience() != "" {
		if _, ok := mc["aud"]; !ok {
			mc["aud"] = jwt.Audience()
		}
	}
	return jwt.SignToken(mc)
}

func decodeJWTSegment(seg string) (map[string]any, error) {
	raw, err := base64.RawURLEncoding.DecodeString(seg)
	if err != nil {
		return nil, err
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	return out, nil
}

func (p *LiveProvider) InspectDevJWT(ctx context.Context, token string) (admin.JWTInspectResult, error) {
	token = strings.TrimSpace(token)
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return admin.JWTInspectResult{}, fmt.Errorf("invalid JWT format: expected 3 segments")
	}
	header, err := decodeJWTSegment(parts[0])
	if err != nil {
		return admin.JWTInspectResult{}, fmt.Errorf("invalid JWT header: %w", err)
	}
	claims, err := decodeJWTSegment(parts[1])
	if err != nil {
		return admin.JWTInspectResult{}, fmt.Errorf("invalid JWT payload: %w", err)
	}

	res := admin.JWTInspectResult{
		Header: header,
		Claims: claims,
	}
	if expVal, ok := claims["exp"].(float64); ok {
		res.Expired = time.Now().Unix() > int64(expVal)
	}

	parsed := baseJWT.MapClaims{}
	tok, parseErr := jwt.ParseToken(token, parsed)
	if parseErr != nil {
		res.Valid = false
		res.Error = parseErr.Error()
		return res, nil
	}
	res.Valid = tok.Valid
	return res, nil
}

func Start(routes []types.RouteOptions) {
	addr := strings.TrimSpace(env.Get("ADMIN_ADDR", "127.0.0.1:8081"))
	lower := strings.ToLower(addr)
	if addr == "" || lower == "off" || lower == "disabled" || lower == "false" {
		log.Println("Admin UI disabled (ADMIN_ADDR)")
		return
	}

	cfg := admin.Config{
		Addr:       addr,
		APIPort:    env.Get("PORT", "8080"),
		Token:      env.Get("ADMIN_TOKEN", ""),
		AppEnv:     env.Get("APP_ENV", "production"),
		PublicDir:  "public",
		StorageDir: "storage",
		CacheDir:   "public/cache",
	}

	handler := admin.NewRouter(cfg, NewLiveProvider(routes))
	srv := &http.Server{
		Addr:              addr,
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       120 * time.Second,
	}

	go func() {
		log.Printf("Admin UI started at http://%s", addr)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Printf("Admin UI server error (%s): %v", addr, err)
		}
	}()
}
