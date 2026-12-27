package admin

import (
	"encoding/json"
	"io/fs"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"lunaspire/src/admin/ui"
	"lunaspire/src/common/response"

	"github.com/go-chi/chi/v5"
)

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data:; style-src 'self' 'unsafe-inline'; script-src 'self'")
		next.ServeHTTP(w, r)
	})
}

func parsePagination(q url.Values) (page, limit int) {
	page, _ = strconv.Atoi(q.Get("page"))
	if page < 1 {
		page = 1
	}
	limit, _ = strconv.Atoi(q.Get("limit"))
	if limit < 1 || limit > 100 {
		limit = 25
	}
	return page, limit
}

func parsePathID(w http.ResponseWriter, r *http.Request) (uint, bool) {
	id64, err := strconv.ParseUint(chi.URLParam(r, "id"), 10, 64)
	if err != nil || id64 == 0 {
		response.Error(w, http.StatusBadRequest, "Invalid file ID")
		return 0, false
	}
	return uint(id64), true
}

func writeResult(w http.ResponseWriter, data any, err error) {
	if err != nil {
		response.Error(w, http.StatusInternalServerError, err.Error())
		return
	}
	response.JSON(w, http.StatusOK, data)
}

func resolveSubpath(baseDir, targetPath string) (string, bool) {
	realBase, err := filepath.EvalSymlinks(baseDir)
	if err != nil {
		return "", false
	}
	realTarget, err := filepath.EvalSymlinks(targetPath)
	if err != nil {
		return "", false
	}
	rel, err := filepath.Rel(realBase, realTarget)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return "", false
	}
	return realTarget, true
}

func NewRouter(cfg Config, provider Provider) http.Handler {
	if cfg.PublicDir == "" {
		cfg.PublicDir = "public"
	}
	if cfg.AppEnv == "" {
		cfg.AppEnv = "production"
	}
	if cfg.APIPort == "" {
		cfg.APIPort = "8080"
	}
	isDev := cfg.AppEnv == "development"
	guard := newAuthGuard(cfg.Token)

	r := chi.NewRouter()
	r.Use(securityHeaders)
	r.Use(guard.loopbackMiddleware)

	// Embedded UI static assets
	assetsSub, err := fs.Sub(ui.FS, "assets")
	if err == nil {
		assetServer := http.StripPrefix("/assets/", http.FileServer(http.FS(assetsSub)))
		r.Get("/assets/*", func(w http.ResponseWriter, req *http.Request) {
			if ext := strings.ToLower(filepath.Ext(req.URL.Path)); ext != "" {
				if ct := mime.TypeByExtension(ext); ct != "" {
					w.Header().Set("Content-Type", ct)
				}
			}
			w.Header().Set("Cache-Control", "no-cache")
			assetServer.ServeHTTP(w, req)
		})
	}

	r.Get("/", func(w http.ResponseWriter, req *http.Request) {
		data, readErr := ui.FS.ReadFile("index.html")
		if readErr != nil {
			response.Error(w, http.StatusInternalServerError, "UI bundle unavailable")
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(data)
	})

	// Auth status / login / logout
	r.Get("/api/auth/status", func(w http.ResponseWriter, req *http.Request) {
		response.JSON(w, http.StatusOK, map[string]any{
			"auth_required": guard.authRequired(),
			"authenticated": guard.isAuthenticated(req),
			"env":           cfg.AppEnv,
			"api_port":      cfg.APIPort,
		})
	})

	r.Post("/api/auth/login", func(w http.ResponseWriter, req *http.Request) {
		if !guard.authRequired() {
			response.JSON(w, http.StatusOK, map[string]any{"authenticated": true})
			return
		}
		req.Body = http.MaxBytesReader(w, req.Body, 4096)
		defer req.Body.Close()

		var body struct {
			Token string `json:"token"`
		}
		if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
			response.Error(w, http.StatusBadRequest, "Invalid request body")
			return
		}
		if !guard.verifyToken(body.Token) {
			response.Error(w, http.StatusUnauthorized, "Invalid admin token")
			return
		}
		guard.setSessionCookie(w)
		response.JSON(w, http.StatusOK, map[string]any{"authenticated": true})
	})

	r.Post("/api/auth/logout", func(w http.ResponseWriter, req *http.Request) {
		guard.clearSessionCookie(w)
		response.JSON(w, http.StatusOK, map[string]any{"authenticated": false})
	})

	// Protected API endpoints
	r.Group(func(api chi.Router) {
		api.Use(guard.requireAuth)

		api.Get("/api/overview", func(w http.ResponseWriter, req *http.Request) {
			data, err := provider.Overview(req.Context())
			writeResult(w, data, err)
		})

		api.Get("/api/traffic", func(w http.ResponseWriter, req *http.Request) {
			data, err := provider.Traffic(req.Context())
			writeResult(w, data, err)
		})

		api.Get("/api/cdn/stats", func(w http.ResponseWriter, req *http.Request) {
			data, err := provider.CDNStats(req.Context())
			writeResult(w, data, err)
		})

		api.Get("/api/cdn/files", func(w http.ResponseWriter, req *http.Request) {
			q := req.URL.Query()
			page, limit := parsePagination(q)
			data, err := provider.CDNFiles(req.Context(), CDNQuery{
				Search:     q.Get("search"),
				Visibility: q.Get("visibility"),
				Status:     q.Get("status"),
				Sort:       q.Get("sort"),
				Page:       page,
				Limit:      limit,
			})
			writeResult(w, data, err)
		})

		api.Get("/api/cdn/files/{id}", func(w http.ResponseWriter, req *http.Request) {
			id, ok := parsePathID(w, req)
			if !ok {
				return
			}
			data, err := provider.CDNFileDetail(req.Context(), id)
			if err != nil {
				response.Error(w, http.StatusNotFound, "File not found")
				return
			}
			response.JSON(w, http.StatusOK, data)
		})

		api.Get("/api/cdn/preview/{id}", func(w http.ResponseWriter, req *http.Request) {
			id, ok := parsePathID(w, req)
			if !ok {
				return
			}
			storagePath, mimetype, err := provider.CDNPreviewPath(req.Context(), id)
			if err != nil || storagePath == "" {
				response.Error(w, http.StatusNotFound, "Preview unavailable")
				return
			}
			if !strings.HasPrefix(strings.ToLower(mimetype), "image/") {
				response.Error(w, http.StatusNotFound, "Preview only available for images")
				return
			}
			resolved, ok := resolveSubpath(cfg.PublicDir, storagePath)
			if !ok {
				response.Error(w, http.StatusNotFound, "Preview unavailable")
				return
			}
			info, err := os.Stat(resolved)
			if err != nil || info.IsDir() {
				response.Error(w, http.StatusNotFound, "Physical file not found")
				return
			}
			w.Header().Set("Content-Type", mimetype)
			w.Header().Set("X-Content-Type-Options", "nosniff")
			w.Header().Set("Cache-Control", "private, max-age=60")
			http.ServeFile(w, req, resolved)
		})

		api.With(requireUIHeader).Post("/api/cache/clear", func(w http.ResponseWriter, req *http.Request) {
			res, err := provider.ClearImageCache(req.Context())
			writeResult(w, res, err)
		})

		api.Get("/api/notifications/stats", func(w http.ResponseWriter, req *http.Request) {
			data, err := provider.NotificationsStats(req.Context())
			writeResult(w, data, err)
		})

		api.Get("/api/notifications/list", func(w http.ResponseWriter, req *http.Request) {
			q := req.URL.Query()
			page, limit := parsePagination(q)
			var userIDPtr *int64
			if rawUID := strings.TrimSpace(q.Get("user_id")); rawUID != "" {
				uid, err := strconv.ParseInt(rawUID, 10, 64)
				if err != nil {
					response.Error(w, http.StatusBadRequest, "Invalid user_id")
					return
				}
				userIDPtr = &uid
			}
			data, err := provider.NotificationsList(req.Context(), NotificationQuery{
				UserID: userIDPtr,
				Status: q.Get("status"),
				Search: q.Get("search"),
				Page:   page,
				Limit:  limit,
			})
			writeResult(w, data, err)
		})

		api.Get("/api/system", func(w http.ResponseWriter, req *http.Request) {
			data, err := provider.SystemInfo(req.Context())
			writeResult(w, data, err)
		})

		if isDev {
			api.With(requireUIHeader).Post("/api/dev/jwt/sign", func(w http.ResponseWriter, req *http.Request) {
				req.Body = http.MaxBytesReader(w, req.Body, 1<<20)
				defer req.Body.Close()
				var claims map[string]any
				if err := json.NewDecoder(req.Body).Decode(&claims); err != nil {
					response.Error(w, http.StatusBadRequest, "Invalid JSON claims")
					return
				}
				token, err := provider.SignDevJWT(req.Context(), claims)
				if err != nil {
					response.Error(w, http.StatusInternalServerError, err.Error())
					return
				}
				response.JSON(w, http.StatusOK, map[string]any{"token": token})
			})

			api.With(requireUIHeader).Post("/api/dev/jwt/inspect", func(w http.ResponseWriter, req *http.Request) {
				req.Body = http.MaxBytesReader(w, req.Body, 1<<20)
				defer req.Body.Close()
				var body struct {
					Token string `json:"token"`
				}
				if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
					response.Error(w, http.StatusBadRequest, "Invalid JSON body")
					return
				}
				if strings.TrimSpace(body.Token) == "" {
					response.Error(w, http.StatusBadRequest, "Token is required")
					return
				}
				res, err := provider.InspectDevJWT(req.Context(), body.Token)
				if err != nil {
					response.Error(w, http.StatusBadRequest, err.Error())
					return
				}
				response.JSON(w, http.StatusOK, res)
			})
		}
	})

	r.NotFound(func(w http.ResponseWriter, req *http.Request) {
		response.Error(w, http.StatusNotFound, "Not found")
	})

	return r
}
