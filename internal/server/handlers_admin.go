package server

import (
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"download_center/internal/auth"
	"download_center/internal/store"
)

func (s *Server) handleAuthMe(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	c, err := r.Cookie(auth.SessionCookie)
	if err == nil {
		if sess, ok := s.sessions.Get(c.Value); ok {
			writeJSON(w, http.StatusOK, map[string]any{
				"authenticated": true,
				"username":      sess.Username,
			})
			return
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"authenticated": false,
		"username":      "",
	})
}

func (s *Server) handleAuthLogin(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	ip := s.clientIP(r)
	if !s.limiter.Allow(ip) {
		writeJSON(w, http.StatusTooManyRequests, map[string]string{"error": "登录尝试过多，请 10 分钟后再试"})
		return
	}

	var req struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "请求格式错误"})
		return
	}

	if !s.store.VerifyAdmin(strings.TrimSpace(req.Username), req.Password) {
		s.limiter.RecordFailure(ip)
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "账号或密码错误"})
		return
	}

	s.limiter.Reset(ip)
	sid, exp, err := s.sessions.Create(strings.TrimSpace(req.Username))
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "创建会话失败"})
		return
	}

	http.SetCookie(w, &http.Cookie{
		Name:     auth.SessionCookie,
		Value:    sid,
		Path:     "/",
		Expires:  exp,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   s.isHTTPS(r),
	})

	writeJSON(w, http.StatusOK, map[string]any{
		"authenticated": true,
		"username":      strings.TrimSpace(req.Username),
	})
}

func (s *Server) handleAuthLogout(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	if c, err := r.Cookie(auth.SessionCookie); err == nil {
		s.sessions.Delete(c.Value)
	}
	http.SetCookie(w, &http.Cookie{
		Name:     auth.SessionCookie,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   s.isHTTPS(r),
	})
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleAdminChangePassword(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	var req struct {
		OldPassword string `json:"old_password"`
		NewPassword string `json:"new_password"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "请求格式错误"})
		return
	}
	if len(req.NewPassword) < 6 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "新密码长度不能少于 6 位"})
		return
	}
	if err := s.store.ChangePassword(req.OldPassword, req.NewPassword); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	// Keep current user logged in with a fresh session, revoke all older sessions
	s.sessions.RevokeAll()
	sid, exp, err := s.sessions.Create(s.cfg.AdminUser)
	if err == nil {
		http.SetCookie(w, &http.Cookie{
			Name:     auth.SessionCookie,
			Value:    sid,
			Path:     "/",
			Expires:  exp,
			HttpOnly: true,
			SameSite: http.SameSiteLaxMode,
			Secure:   s.isHTTPS(r),
		})
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

type adminRelease struct {
	store.Release
	DownloadCount int64 `json:"download_count"`
	DownloadBytes int64 `json:"download_bytes"`
}

type adminSoftware struct {
	ID                 string         `json:"id"`
	Name               string         `json:"name"`
	Category           string         `json:"category"`
	Description        string         `json:"description"`
	CreatedAt          time.Time      `json:"created_at"`
	UpdatedAt          time.Time      `json:"updated_at"`
	DownloadCount      int64          `json:"download_count"`
	DownloadBytes      int64          `json:"download_bytes"`
	TotalDownloadCount int64          `json:"total_download_count"`
	TotalDownloadBytes int64          `json:"total_download_bytes"`
	Versions           []adminRelease `json:"versions"`
}

func (s *Server) handleAdminSoftwareList(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	all := s.store.ListSoftware()
	stats := s.store.GetDownloadStats()
	out := make([]adminSoftware, 0, len(all))
	for _, sw := range all {
		vers := make([]adminRelease, 0, len(sw.Versions))
		var activeCount, activeBytes int64
		for _, v := range sw.Versions {
			vs := stats.Version(sw.ID, v.Version)
			activeCount += vs.Count
			activeBytes += vs.Bytes
			vers = append(vers, adminRelease{
				Release:       v,
				DownloadCount: vs.Count,
				DownloadBytes: vs.Bytes,
			})
		}
		ss := stats.BySoftware[sw.ID]
		totalCount := ss.Count
		totalBytes := ss.Bytes
		if totalCount < activeCount {
			totalCount = activeCount
		}
		if totalBytes < activeBytes {
			totalBytes = activeBytes
		}
		out = append(out, adminSoftware{
			ID:                 sw.ID,
			Name:               sw.Name,
			Category:           sw.Category,
			Description:        sw.Description,
			CreatedAt:          sw.CreatedAt,
			UpdatedAt:          sw.UpdatedAt,
			DownloadCount:      activeCount,
			DownloadBytes:      activeBytes,
			TotalDownloadCount: totalCount,
			TotalDownloadBytes: totalBytes,
			Versions:           vers,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"software": out,
	})
}

func (s *Server) handleAdminSoftwareItem(w http.ResponseWriter, r *http.Request) {
	rest := strings.TrimPrefix(r.URL.Path, "/api/admin/software/")
	parts := strings.Split(strings.Trim(rest, "/"), "/")
	if len(parts) == 0 || parts[0] == "" {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "invalid software id"})
		return
	}
	softID := parts[0]

	// PUT /api/admin/software/{id}
	if len(parts) == 1 && r.Method == http.MethodPut {
		var req struct {
			Name        string `json:"name"`
			Category    string `json:"category"`
			Description string `json:"description"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16384)).Decode(&req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "请求格式错误"})
			return
		}
		if err := s.store.UpdateSoftwareMeta(softID, req.Name, req.Category, req.Description); err != nil {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "未找到该软件"})
			return
		}
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
		return
	}

	// DELETE /api/admin/software/{id}
	if len(parts) == 1 && r.Method == http.MethodDelete {
		storedFiles, err := s.store.DeleteSoftware(softID)
		if err != nil {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "未找到该软件"})
			return
		}
		for _, stored := range storedFiles {
			_ = os.Remove(filepath.Join(s.cfg.FilesDir, filepath.Base(stored)))
		}
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
		return
	}

	// POST /api/admin/software/{id}/latest
	if len(parts) == 2 && parts[1] == "latest" && r.Method == http.MethodPost {
		var req struct {
			ReleaseID string `json:"release_id"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); err != nil || req.ReleaseID == "" {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "缺少 release_id"})
			return
		}
		if err := s.store.SetLatestVersion(softID, req.ReleaseID); err != nil {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "未找到对应版本"})
			return
		}
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
		return
	}

	// PUT /api/admin/software/{id}/versions/{releaseID} (supports multipart with optional file replacement or JSON)
	if len(parts) == 3 && parts[1] == "versions" && (r.Method == http.MethodPut || r.Method == http.MethodPost) {
		s.handleAdminUpdateVersion(w, r, softID, parts[2])
		return
	}

	// DELETE /api/admin/software/{id}/versions/{releaseID}
	if len(parts) == 3 && parts[1] == "versions" && r.Method == http.MethodDelete {
		releaseID := parts[2]
		stored, err := s.store.DeleteVersion(softID, releaseID)
		if err != nil {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "未找到对应版本"})
			return
		}
		if stored != "" {
			_ = os.Remove(filepath.Join(s.cfg.FilesDir, filepath.Base(stored)))
		}
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
		return
	}

	writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "不支持的操作"})
}

func (s *Server) handleAdminUpdateVersion(w http.ResponseWriter, r *http.Request, softID, releaseID string) {
	var in store.UpdateVersionInput
	in.SoftwareID = softID
	in.ReleaseID = releaseID

	var committedStored string
	ct := strings.ToLower(r.Header.Get("Content-Type"))

	if strings.HasPrefix(ct, "multipart/form-data") {
		up, err := s.streamMultipartForm(r, false)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		cleanupTemp := true
		defer func() {
			if cleanupTemp && up.TempPath != "" {
				_ = os.Remove(up.TempPath)
			}
		}()

		in.Version = strings.TrimSpace(up.Fields["version"])
		in.Filename = sanitizeFilename(up.Fields["filename"])
		in.Notes = normalizeNotes(up.Fields["notes"])

		if up.TempPath != "" {
			publicName := in.Filename
			if publicName == "" {
				publicName = up.OrigFilename
			}
			if publicName == "" {
				publicName = fmt.Sprintf("%s-%s.bin", softID, sanitizeSlug(in.Version))
			}
			in.Filename = publicName

			storedName, err := s.commitUploadedFile(up.TempPath, publicName)
			if err != nil {
				writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "保存替换文件失败: " + err.Error()})
				return
			}
			cleanupTemp = false
			committedStored = storedName

			in.ReplaceFile = true
			in.StoredName = storedName
			in.Size = up.Size
			in.SHA256 = up.SHA256
		}
	} else {
		var req struct {
			Version  string `json:"version"`
			Filename string `json:"filename"`
			Notes    string `json:"notes"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 256*1024)).Decode(&req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "请求格式错误"})
			return
		}
		in.Version = strings.TrimSpace(req.Version)
		in.Filename = sanitizeFilename(req.Filename)
		in.Notes = normalizeNotes(req.Notes)
	}

	if in.Version == "" {
		if committedStored != "" {
			_ = os.Remove(filepath.Join(s.cfg.FilesDir, committedStored))
		}
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "版本号不能为空"})
		return
	}
	if in.Filename == "" {
		if committedStored != "" {
			_ = os.Remove(filepath.Join(s.cfg.FilesDir, committedStored))
		}
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "下载文件名不能为空或包含非法字符"})
		return
	}

	updated, replacedStored, err := s.store.UpdateVersion(in)
	if err != nil {
		if committedStored != "" {
			_ = os.Remove(filepath.Join(s.cfg.FilesDir, committedStored))
		}
		switch {
		case errors.Is(err, store.ErrNotFound):
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "未找到对应软件或版本"})
		case errors.Is(err, store.ErrVersionConflict):
			writeJSON(w, http.StatusConflict, map[string]string{"error": fmt.Sprintf("版本号 %s 已存在于该软件中", in.Version)})
		case errors.Is(err, store.ErrFilenameConflict):
			writeJSON(w, http.StatusConflict, map[string]string{"error": fmt.Sprintf("文件名 %s 已被其他版本占用", in.Filename)})
		default:
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "保存修改失败: " + err.Error()})
		}
		return
	}

	if replacedStored != "" && replacedStored != committedStored {
		_ = os.Remove(filepath.Join(s.cfg.FilesDir, filepath.Base(replacedStored)))
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"ok":       true,
		"version":  updated.Version,
		"filename": updated.Filename,
		"size":     updated.Size,
		"sha256":   updated.SHA256,
		"replaced": in.ReplaceFile,
	})
}

func (s *Server) handleAdminUpload(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	s.handleUploadCore(w, r, "手动上传", false)
}

func (s *Server) handleUploadCore(w http.ResponseWriter, r *http.Request, source string, isCI bool) {
	up, err := s.streamMultipartUpload(r)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	cleanupTemp := true
	defer func() {
		if cleanupTemp && up.TempPath != "" {
			_ = os.Remove(up.TempPath)
		}
	}()

	version := strings.TrimSpace(up.Fields["version"])
	if version == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "缺少版本号 (version)"})
		return
	}

	softIDRaw := strings.TrimSpace(up.Fields["software_id"])
	softName := strings.TrimSpace(up.Fields["software_name"])
	if softIDRaw == "" && softName == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "缺少软件标识 (software_id 或 software_name)"})
		return
	}
	if softIDRaw == "" {
		softIDRaw = softName
	}
	softID := sanitizeSlug(softIDRaw)
	if softName == "" {
		softName = softID
	}

	publicName := sanitizeFilename(up.Fields["filename"])
	if publicName == "" {
		publicName = up.OrigFilename
	}
	if publicName == "" {
		publicName = fmt.Sprintf("%s-%s.bin", softID, sanitizeSlug(version))
	}

	storedName, err := s.commitUploadedFile(up.TempPath, publicName)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "保存文件失败: " + err.Error()})
		return
	}
	cleanupTemp = false

	relID, err := auth.GenerateToken("rel_", 8)
	if err != nil {
		_ = os.Remove(filepath.Join(s.cfg.FilesDir, storedName))
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "生成版本 ID 失败"})
		return
	}

	rel := store.Release{
		ID:         relID,
		Version:    version,
		Filename:   publicName,
		StoredName: storedName,
		Size:       up.Size,
		SHA256:     up.SHA256,
		Notes:      normalizeNotes(up.Fields["notes"]),
		Source:     source,
		Repo:       strings.TrimSpace(up.Fields["repo"]),
		CreatedAt:  time.Now(),
	}

	replacedStored, err := s.store.UpsertRelease(store.UpsertReleaseInput{
		SoftwareID:  softID,
		Name:        softName,
		Category:    strings.TrimSpace(up.Fields["category"]),
		Description: strings.TrimSpace(up.Fields["description"]),
		Release:     rel,
		LogCI:       isCI,
	})
	if err != nil {
		_ = os.Remove(filepath.Join(s.cfg.FilesDir, storedName))
		if errors.Is(err, store.ErrFilenameConflict) {
			writeJSON(w, http.StatusConflict, map[string]string{
				"error": fmt.Sprintf("文件名 %s 已被其他版本占用，请在文件名中包含版本号（如 %s-%s.zip）", publicName, softID, version),
			})
			return
		}
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "写入元数据失败: " + err.Error()})
		return
	}

	if replacedStored != "" && replacedStored != storedName {
		_ = os.Remove(filepath.Join(s.cfg.FilesDir, filepath.Base(replacedStored)))
	}

	scheme := "https"
	if !s.isHTTPS(r) && strings.HasPrefix(s.cfg.Domain, "localhost") {
		scheme = "http"
	}
	baseURL := fmt.Sprintf("%s://%s", scheme, s.cfg.Domain)

	writeJSON(w, http.StatusOK, map[string]any{
		"ok":           true,
		"software_id":  softID,
		"version":      rel.Version,
		"filename":     rel.Filename,
		"size":         rel.Size,
		"sha256":       rel.SHA256,
		"download_url": baseURL + "/dl/" + rel.Filename,
		"latest_url":   baseURL + "/dl/latest/" + softID,
	})
}

func (s *Server) handleAdminTraffic(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	q := r.URL.Query().Get("q")
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	summary := s.store.QueryTraffic(q, limit)
	writeJSON(w, http.StatusOK, summary)
}

func (s *Server) handleAdminTrafficExport(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
		return
	}
	logs := s.store.AllTrafficLogs()
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="traffic-%s.csv"`, time.Now().Format("20060102-150405")))
	// UTF-8 BOM for Excel on Windows
	_, _ = w.Write([]byte{0xEF, 0xBB, 0xBF})

	cw := csv.NewWriter(w)
	_ = cw.Write([]string{"时间", "客户端IP", "软件ID", "版本", "文件名", "实际流量(字节)", "HTTP状态", "客户端UA"})
	for _, l := range logs {
		_ = cw.Write([]string{
			l.Time.Format("2006-01-02 15:04:05"),
			l.IP,
			l.SoftwareID,
			l.Version,
			l.Filename,
			strconv.FormatInt(l.BytesSent, 10),
			strconv.Itoa(l.Status),
			l.UserAgent,
		})
	}
	cw.Flush()
}

func (s *Server) handleAdminCI(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	token, logs := s.store.GetCIInfo()
	writeJSON(w, http.StatusOK, map[string]any{
		"endpoint": fmt.Sprintf("https://%s/api/ci/upload", s.cfg.Domain),
		"token":    token,
		"history":  logs,
		"domain":   s.cfg.Domain,
	})
}

func (s *Server) handleAdminCIRotate(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	tok, err := s.store.RotateCIToken()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "重置 Token 失败"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"token": tok})
}
