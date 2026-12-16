package server

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"download_center/internal/store"
)

type publicRelease struct {
	ID        string    `json:"id"`
	Version   string    `json:"version"`
	Filename  string    `json:"filename"`
	Size      int64     `json:"size"`
	SHA256    string    `json:"sha256"`
	Notes     string    `json:"notes"`
	CreatedAt time.Time `json:"created_at"`
}

type publicSoftware struct {
	ID          string          `json:"id"`
	Name        string          `json:"name"`
	Category    string          `json:"category"`
	Description string          `json:"description"`
	UpdatedAt   time.Time       `json:"updated_at"`
	Versions    []publicRelease `json:"versions"`
}

func (s *Server) handlePublicConfig(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{
		"domain":     s.cfg.Domain,
		"site_title": s.cfg.SiteTitle,
	})
}

func (s *Server) handlePublicCatalog(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	all := s.store.ListSoftware()
	out := make([]publicSoftware, 0, len(all))
	for _, sw := range all {
		if len(sw.Versions) == 0 {
			continue
		}
		vers := make([]publicRelease, 0, len(sw.Versions))
		for _, v := range sw.Versions {
			vers = append(vers, publicRelease{
				ID:        v.ID,
				Version:   v.Version,
				Filename:  v.Filename,
				Size:      v.Size,
				SHA256:    v.SHA256,
				Notes:     v.Notes,
				CreatedAt: v.CreatedAt,
			})
		}
		out = append(out, publicSoftware{
			ID:          sw.ID,
			Name:        sw.Name,
			Category:    sw.Category,
			Description: sw.Description,
			UpdatedAt:   sw.UpdatedAt,
			Versions:    vers,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"software": out})
}

func (s *Server) handleDownloadLatest(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
		return
	}
	softID := strings.TrimPrefix(r.URL.Path, "/dl/latest/")
	softID = strings.Trim(softID, "/")
	if softID == "" || strings.Contains(softID, "/") {
		http.NotFound(w, r)
		return
	}
	_, rel, err := s.store.FindLatestBySoftwareID(softID)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	http.Redirect(w, r, "/dl/"+url.PathEscape(rel.Filename), http.StatusFound)
}

type countingResponseWriter struct {
	http.ResponseWriter
	status       int
	bytesWritten int64
}

func (c *countingResponseWriter) WriteHeader(code int) {
	if c.status == 0 {
		c.status = code
	}
	c.ResponseWriter.WriteHeader(code)
}

func (c *countingResponseWriter) Write(p []byte) (int, error) {
	if c.status == 0 {
		c.status = http.StatusOK
	}
	n, err := c.ResponseWriter.Write(p)
	c.bytesWritten += int64(n)
	return n, err
}

func (c *countingResponseWriter) Flush() {
	if f, ok := c.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

func (s *Server) handleDownloadFile(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
		return
	}

	filename := strings.TrimPrefix(r.URL.Path, "/dl/")
	if filename == "" || strings.Contains(filename, "/") || strings.Contains(filename, "\\") {
		http.NotFound(w, r)
		return
	}

	sw, rel, err := s.store.FindReleaseByFilename(filename)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			http.NotFound(w, r)
			return
		}
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}

	fullPath := filepath.Join(s.cfg.FilesDir, filepath.Base(rel.StoredName))
	f, err := os.Open(fullPath)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer f.Close()

	stat, err := f.Stat()
	if err != nil || stat.IsDir() {
		http.NotFound(w, r)
		return
	}

	// RFC 5987 safe attachment header + strong ETag for Range / If-Range verification
	encodedName := url.PathEscape(rel.Filename)
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"; filename*=UTF-8''%s`, rel.Filename, encodedName))
	w.Header().Set("Accept-Ranges", "bytes")
	w.Header().Set("ETag", `"`+rel.SHA256+`"`)
	w.Header().Set("Cache-Control", "public, max-age=3600")

	cw := &countingResponseWriter{ResponseWriter: w}
	// http.ServeContent natively handles HTTP Range (206 Partial Content), If-Range, If-Modified-Since, and HEAD.
	http.ServeContent(cw, r, rel.Filename, stat.ModTime(), f)

	if r.Method == http.MethodGet && cw.bytesWritten > 0 {
		status := cw.status
		if status == 0 {
			status = http.StatusOK
		}
		completed := (status == http.StatusOK && cw.bytesWritten >= stat.Size()) || status == http.StatusPartialContent
		ua := strings.TrimSpace(r.UserAgent())
		if len(ua) > 200 {
			ua = ua[:200]
		}
		s.store.AppendTraffic(store.TrafficLog{
			Time:       time.Now(),
			IP:         s.clientIP(r),
			SoftwareID: sw.ID,
			Version:    rel.Version,
			Filename:   rel.Filename,
			BytesSent:  cw.bytesWritten,
			Status:     status,
			Completed:  completed,
			UserAgent:  ua,
		})
	}
}
