package server

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"download_center/internal/auth"
	"download_center/internal/config"
	"download_center/internal/store"
)

var safeSlugRe = regexp.MustCompile(`[^a-zA-Z0-9._-]+`)

type Server struct {
	cfg            *config.Config
	store          *store.Store
	sessions       *auth.SessionManager
	limiter        *auth.LoginLimiter
	staticFS       fs.FS
	trustedProxies map[string]struct{}
}

func New(cfg *config.Config, st *store.Store, staticFS fs.FS) *Server {
	tp := make(map[string]struct{}, len(cfg.TrustedProxies))
	for _, p := range cfg.TrustedProxies {
		tp[p] = struct{}{}
	}
	return &Server{
		cfg:            cfg,
		store:          st,
		sessions:       auth.NewSessionManager(),
		limiter:        auth.NewLoginLimiter(),
		staticFS:       staticFS,
		trustedProxies: tp,
	}
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()

	// Public APIs
	mux.HandleFunc("/api/public/config", s.handlePublicConfig)
	mux.HandleFunc("/api/public/catalog", s.handlePublicCatalog)

	// Auth APIs
	mux.HandleFunc("/api/auth/me", s.handleAuthMe)
	mux.HandleFunc("/api/auth/login", s.handleAuthLogin)
	mux.HandleFunc("/api/auth/logout", s.handleAuthLogout)

	// Admin APIs (session protected)
	mux.HandleFunc("/api/admin/password", s.requireAdmin(s.handleAdminChangePassword))
	mux.HandleFunc("/api/admin/software", s.requireAdmin(s.handleAdminSoftwareList))
	mux.HandleFunc("/api/admin/software/", s.requireAdmin(s.handleAdminSoftwareItem))
	mux.HandleFunc("/api/admin/upload", s.requireAdmin(s.handleAdminUpload))
	mux.HandleFunc("/api/admin/traffic", s.requireAdmin(s.handleAdminTraffic))
	mux.HandleFunc("/api/admin/traffic/export", s.requireAdmin(s.handleAdminTrafficExport))
	mux.HandleFunc("/api/admin/ci", s.requireAdmin(s.handleAdminCI))
	mux.HandleFunc("/api/admin/ci/rotate", s.requireAdmin(s.handleAdminCIRotate))

	// GitHub Actions / CI API (Bearer token protected)
	mux.HandleFunc("/api/ci/upload", s.handleCIUpload)

	// Public Download Endpoints
	mux.HandleFunc("/dl/latest/", s.handleDownloadLatest)
	mux.HandleFunc("/dl/", s.handleDownloadFile)

	// Health check (for local monitoring / systemd)
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	})

	// Static embedded SPA
	fileServer := http.FileServer(http.FS(s.staticFS))
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" || r.URL.Path == "/index.html" {
			s.serveIndex(w, r)
			return
		}
		// Serve known static assets (style.css, app.js, etc.), fallback to index.html for SPA paths
		cleanPath := strings.TrimPrefix(filepath.Clean(r.URL.Path), "/")
		cleanPath = strings.TrimPrefix(cleanPath, "\\")
		if f, err := s.staticFS.Open(cleanPath); err == nil {
			_ = f.Close()
			fileServer.ServeHTTP(w, r)
			return
		}
		if strings.HasPrefix(r.URL.Path, "/api/") || strings.HasPrefix(r.URL.Path, "/dl/") {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "not found"})
			return
		}
		s.serveIndex(w, r)
	})

	return s.securityHeaders(mux)
}

func (s *Server) serveIndex(w http.ResponseWriter, r *http.Request) {
	data, err := fs.ReadFile(s.staticFS, "index.html")
	if err != nil {
		http.Error(w, "index not found", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

func (s *Server) securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "SAMEORIGIN")
		w.Header().Set("Referrer-Policy", "strict-origin-when-cross-origin")
		next.ServeHTTP(w, r)
	})
}

func (s *Server) requireAdmin(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		c, err := r.Cookie(auth.SessionCookie)
		if err != nil {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "请先登录管理员账号"})
			return
		}
		if _, ok := s.sessions.Get(c.Value); !ok {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "登录已过期，请重新登录"})
			return
		}
		next(w, r)
	}
}

func (s *Server) isTrustedProxy(remoteAddr string) bool {
	host, _, err := net.SplitHostPort(remoteAddr)
	if err != nil {
		host = remoteAddr
	}
	_, ok := s.trustedProxies[host]
	return ok
}

func (s *Server) clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	if s.isTrustedProxy(r.RemoteAddr) {
		if xff := strings.TrimSpace(r.Header.Get("X-Forwarded-For")); xff != "" {
			parts := strings.Split(xff, ",")
			if first := strings.TrimSpace(parts[0]); first != "" && net.ParseIP(first) != nil {
				return first
			}
		}
		if xri := strings.TrimSpace(r.Header.Get("X-Real-IP")); xri != "" && net.ParseIP(xri) != nil {
			return xri
		}
	}
	return host
}

func (s *Server) isHTTPS(r *http.Request) bool {
	if r.TLS != nil {
		return true
	}
	if s.isTrustedProxy(r.RemoteAddr) {
		return strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")
	}
	return false
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

type parsedUpload struct {
	Fields       map[string]string
	OrigFilename string
	TempPath     string
	Size         int64
	SHA256       string
}

// streamMultipartUpload reads a multipart/form-data request streaming the "file"
// part directly to disk while computing SHA-256, keeping memory usage minimal even for multi-GB files.
func (s *Server) streamMultipartUpload(r *http.Request) (*parsedUpload, error) {
	return s.streamMultipartForm(r, true)
}

func (s *Server) streamMultipartForm(r *http.Request, requireFile bool) (*parsedUpload, error) {
	mr, err := r.MultipartReader()
	if err != nil {
		return nil, fmt.Errorf("无效的表单上传格式: %w", err)
	}

	res := &parsedUpload{
		Fields: make(map[string]string),
	}
	cleanup := func() {
		if res.TempPath != "" {
			_ = os.Remove(res.TempPath)
		}
	}

	tmpDir := filepath.Join(s.cfg.DataDir, "tmp")
	for {
		part, err := mr.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			cleanup()
			return nil, fmt.Errorf("读取上传流失败: %w", err)
		}

		formName := part.FormName()
		if formName == "file" {
			origName := sanitizeFilename(part.FileName())
			if !requireFile && origName == "" {
				// Empty file input submitted in an edit form — skip cleanly.
				_, _ = io.Copy(io.Discard, io.LimitReader(part, 1024))
				_ = part.Close()
				continue
			}
			if res.TempPath != "" {
				_ = part.Close()
				cleanup()
				return nil, errors.New("单次仅支持上传一个文件")
			}
			res.OrigFilename = origName

			tmpFile, err := os.CreateTemp(tmpDir, "upload-*")
			if err != nil {
				_ = part.Close()
				cleanup()
				return nil, fmt.Errorf("创建临时文件失败: %w", err)
			}
			res.TempPath = tmpFile.Name()

			hasher := sha256.New()
			limited := io.LimitReader(part, s.cfg.MaxUploadBytes+1)
			n, copyErr := io.Copy(io.MultiWriter(tmpFile, hasher), limited)
			closeErr := tmpFile.Close()
			_ = part.Close()

			if copyErr != nil {
				cleanup()
				return nil, fmt.Errorf("写入文件失败: %w", copyErr)
			}
			if closeErr != nil {
				cleanup()
				return nil, fmt.Errorf("关闭临时文件失败: %w", closeErr)
			}
			if n > s.cfg.MaxUploadBytes {
				cleanup()
				return nil, fmt.Errorf("文件超出大小限制 (%d MB)", s.cfg.MaxUploadBytes/(1024*1024))
			}
			if n == 0 {
				cleanup()
				return nil, errors.New("上传文件为空")
			}

			res.Size = n
			res.SHA256 = hex.EncodeToString(hasher.Sum(nil))
		} else {
			// Read text field (cap at 256 KB to allow rich release notes safely)
			valBytes, readErr := io.ReadAll(io.LimitReader(part, 256*1024))
			_ = part.Close()
			if readErr != nil {
				cleanup()
				return nil, fmt.Errorf("读取表单字段 %s 失败: %w", formName, readErr)
			}
			res.Fields[formName] = string(valBytes)
		}
	}

	if requireFile && res.TempPath == "" {
		return nil, errors.New("缺少上传文件字段 (file)")
	}
	return res, nil
}

func (s *Server) commitUploadedFile(tempPath, safePublicName string) (string, error) {
	randHex, err := auth.GenerateToken("", 6)
	if err != nil {
		return "", err
	}
	storedName := fmt.Sprintf("%d_%s_%s", time.Now().Unix(), randHex, safePublicName)
	dstPath := filepath.Join(s.cfg.FilesDir, storedName)

	if err := os.Rename(tempPath, dstPath); err == nil {
		_ = os.Chmod(dstPath, 0644)
		return storedName, nil
	}

	// Fallback if tmp and files are on different mount points
	src, err := os.Open(tempPath)
	if err != nil {
		return "", err
	}
	defer src.Close()

	dst, err := os.OpenFile(dstPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0644)
	if err != nil {
		return "", err
	}
	if _, err := io.Copy(dst, src); err != nil {
		dst.Close()
		os.Remove(dstPath)
		return "", err
	}
	if err := dst.Close(); err != nil {
		os.Remove(dstPath)
		return "", err
	}
	_ = os.Remove(tempPath)
	return storedName, nil
}

func sanitizeFilename(name string) string {
	name = strings.TrimSpace(name)
	name = strings.ReplaceAll(name, "\\", "/")
	name = filepath.Base(name)
	name = strings.Map(func(r rune) rune {
		if r < 32 || r == 127 || r == '/' || r == '\\' || r == '"' || r == '\'' {
			return -1
		}
		return r
	}, name)
	if name == "" || name == "." || name == ".." {
		return ""
	}
	return name
}

func sanitizeSlug(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	s = safeSlugRe.ReplaceAllString(s, "-")
	s = strings.Trim(s, "-._")
	if s == "" {
		return fmt.Sprintf("app-%d", time.Now().Unix())
	}
	return s
}

func normalizeNotes(raw string) string {
	s := strings.ReplaceAll(raw, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	// If client sent escaped literal \n without real newlines, unescape it for convenience
	if !strings.Contains(s, "\n") && strings.Contains(s, `\n`) {
		s = strings.ReplaceAll(s, `\n`, "\n")
	}
	return strings.TrimSpace(s)
}
