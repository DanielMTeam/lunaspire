package admin

import (
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

const diskCacheTTL = 15 * time.Second

type DiskScanner struct {
	publicDir  string
	storageDir string
	cacheDir   string

	mu     sync.Mutex
	scanMu sync.Mutex
	cached DiskStats
	valid  bool
}

func NewDiskScanner(publicDir, storageDir, cacheDir string) *DiskScanner {
	if publicDir == "" {
		publicDir = "public"
	}
	if storageDir == "" {
		storageDir = "storage"
	}
	if cacheDir == "" {
		cacheDir = filepath.Join(publicDir, "cache")
	}
	return &DiskScanner{
		publicDir:  publicDir,
		storageDir: storageDir,
		cacheDir:   cacheDir,
	}
}

func (s *DiskScanner) Invalidate() {
	s.mu.Lock()
	s.valid = false
	s.mu.Unlock()
}

func (s *DiskScanner) Stats() DiskStats {
	s.mu.Lock()
	if s.valid && time.Since(s.cached.ScannedAt) < diskCacheTTL {
		out := s.cached
		s.mu.Unlock()
		return out
	}
	s.mu.Unlock()

	// Serialize concurrent refreshes to avoid thundering-herd disk walks.
	s.scanMu.Lock()
	defer s.scanMu.Unlock()

	s.mu.Lock()
	if s.valid && time.Since(s.cached.ScannedAt) < diskCacheTTL {
		out := s.cached
		s.mu.Unlock()
		return out
	}
	s.mu.Unlock()

	stats := DiskStats{ScannedAt: time.Now()}
	stats.PublicCASFiles, stats.PublicCASBytes = scanPublicCAS(s.publicDir, s.cacheDir)
	stats.PrivateCASFiles, stats.PrivateCASBytes = walkDirStats(s.storageDir, nil)
	stats.CacheFiles, stats.CacheBytes = walkDirStats(s.cacheDir, nil)

	s.mu.Lock()
	s.cached = stats
	s.valid = true
	s.mu.Unlock()
	return stats
}

var reservedPublicFiles = map[string]bool{
	"index.html":         true,
	"lunaspire.png":      true,
	"lunaspire-icon.png": true,
}

func scanPublicCAS(publicDir, cacheDir string) (int64, int64) {
	absPublic, err := filepath.Abs(publicDir)
	if err != nil {
		return 0, 0
	}
	absCache, _ := filepath.Abs(cacheDir)

	return walkDirStats(absPublic, func(path string, d fs.DirEntry) bool {
		if d.IsDir() {
			return absCache != "" && strings.EqualFold(path, absCache)
		}
		rel, relErr := filepath.Rel(absPublic, path)
		if relErr == nil && !strings.ContainsRune(rel, filepath.Separator) {
			return reservedPublicFiles[strings.ToLower(rel)]
		}
		return false
	})
}

func walkDirStats(root string, skip func(path string, d fs.DirEntry) bool) (files, bytes int64) {
	if _, err := os.Stat(root); err != nil {
		return 0, 0
	}
	_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return nil
		}
		if d.Type()&os.ModeSymlink != 0 {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if skip != nil && skip(path, d) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			return nil
		}
		if info, infoErr := d.Info(); infoErr == nil {
			files++
			bytes += info.Size()
		}
		return nil
	})
	return files, bytes
}

func ListCacheVariants(cacheDir, hash string) []CacheVariant {
	out := []CacheVariant{}
	hash = strings.ToLower(strings.TrimSpace(hash))
	if len(hash) != 64 {
		return out
	}
	for _, ch := range hash {
		if !((ch >= '0' && ch <= '9') || (ch >= 'a' && ch <= 'f')) {
			return out
		}
	}
	if cacheDir == "" {
		cacheDir = filepath.Join("public", "cache")
	}
	shardDir := filepath.Join(cacheDir, hash[:2], hash[2:4])
	matches, err := filepath.Glob(filepath.Join(shardDir, hash+"_*"))
	if err != nil {
		return out
	}
	for _, m := range matches {
		info, statErr := os.Stat(m)
		if statErr != nil || info.IsDir() {
			continue
		}
		out = append(out, CacheVariant{
			Filename: filepath.Base(m),
			Size:     info.Size(),
			ModTime:  info.ModTime(),
		})
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].Filename < out[j].Filename
	})
	return out
}
