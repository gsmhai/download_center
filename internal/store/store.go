package store

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"download_center/internal/auth"
)

var (
	ErrNotFound         = errors.New("not found")
	ErrFilenameConflict = errors.New("filename already exists in another release")
	ErrVersionConflict  = errors.New("version already exists in this software")
)

type Release struct {
	ID         string    `json:"id"`
	Version    string    `json:"version"`
	Filename   string    `json:"filename"`
	StoredName string    `json:"stored_name"`
	Size       int64     `json:"size"`
	SHA256     string    `json:"sha256"`
	Notes      string    `json:"notes"`
	Source     string    `json:"source"` // "手动上传" or "GitHub Actions"
	Repo       string    `json:"repo,omitempty"`
	CreatedAt  time.Time `json:"created_at"`
}

type Software struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	Category    string    `json:"category"`
	Description string    `json:"description"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
	Versions    []Release `json:"versions"`
}

type CIPushLog struct {
	Time       time.Time `json:"time"`
	Repo       string    `json:"repo"`
	SoftwareID string    `json:"software_id"`
	Version    string    `json:"version"`
	Filename   string    `json:"filename"`
	Size       int64     `json:"size"`
	Status     string    `json:"status"`
}

type TrafficLog struct {
	Time       time.Time `json:"time"`
	IP         string    `json:"ip"`
	SoftwareID string    `json:"software_id"`
	Version    string    `json:"version"`
	Filename   string    `json:"filename"`
	BytesSent  int64     `json:"bytes_sent"`
	Status     int       `json:"status"`
	Completed  bool      `json:"completed"`
	UserAgent  string    `json:"user_agent"`
}

type DayTraffic struct {
	Date  string `json:"date"`  // YYYY-MM-DD
	Label string `json:"label"` // MM-DD
	Bytes int64  `json:"bytes"`
	Count int    `json:"count"`
}

type TrafficSummary struct {
	TodayBytes      int64        `json:"today_bytes"`
	TodayRequests   int          `json:"today_requests"`
	SevenDayBytes   int64        `json:"seven_day_bytes"`
	TodayUniqueIPs  int          `json:"today_unique_ips"`
	TotalUniqueIPs  int          `json:"total_unique_ips"`
	Daily           []DayTraffic `json:"daily"`
	Logs            []TrafficLog `json:"logs"`
	TotalLogEntries int          `json:"total_log_entries"`
}

type persistedData struct {
	AdminUser    string      `json:"admin_user"`
	PasswordHash string      `json:"password_hash"`
	CIToken      string      `json:"ci_token"`
	Software     []Software  `json:"software"`
	CIPushLogs   []CIPushLog `json:"ci_push_logs"`
}

type VersionStats struct {
	Count int64 `json:"count"`
	Bytes int64 `json:"bytes"`
}

type DownloadStatsSnapshot struct {
	ByVersion  map[string]VersionStats // key: softwareID + "\x00" + version
	BySoftware map[string]VersionStats // key: softwareID
}

func versionStatsKey(softwareID, version string) string {
	return softwareID + "\x00" + version
}

type Store struct {
	mu            sync.RWMutex
	dataDir       string
	filesDir      string
	storePath     string
	trafficPath   string
	maxLogs       int
	data          persistedData
	trafficLogs   []TrafficLog
	versionStats  map[string]VersionStats
	softwareStats map[string]VersionStats
	InitPassword  string // non-empty only on first bootstrap when generated automatically
}

func New(dataDir, filesDir, defaultUser, defaultPass string, maxLogs int) (*Store, error) {
	if err := os.MkdirAll(dataDir, 0750); err != nil {
		return nil, fmt.Errorf("create data dir: %w", err)
	}
	if err := os.MkdirAll(filesDir, 0755); err != nil {
		return nil, fmt.Errorf("create files dir: %w", err)
	}
	if err := os.MkdirAll(filepath.Join(dataDir, "tmp"), 0750); err != nil {
		return nil, fmt.Errorf("create tmp dir: %w", err)
	}

	s := &Store{
		dataDir:       dataDir,
		filesDir:      filesDir,
		storePath:     filepath.Join(dataDir, "store.json"),
		trafficPath:   filepath.Join(dataDir, "traffic.jsonl"),
		maxLogs:       maxLogs,
		versionStats:  make(map[string]VersionStats),
		softwareStats: make(map[string]VersionStats),
	}

	if err := s.loadOrInit(defaultUser, defaultPass); err != nil {
		return nil, err
	}
	if err := s.loadTrafficLogs(); err != nil {
		return nil, err
	}
	return s, nil
}

func (s *Store) loadOrInit(defaultUser, defaultPass string) error {
	raw, err := os.ReadFile(s.storePath)
	if err == nil {
		if err := json.Unmarshal(raw, &s.data); err != nil {
			return fmt.Errorf("parse store.json: %w", err)
		}
		if s.data.Software == nil {
			s.data.Software = []Software{}
		}
		if s.data.CIPushLogs == nil {
			s.data.CIPushLogs = []CIPushLog{}
		}
		return nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("read store.json: %w", err)
	}

	pass := defaultPass
	if pass == "" {
		gen, err := auth.GenerateToken("", 12)
		if err != nil {
			return err
		}
		pass = gen
		s.InitPassword = pass
	}
	hash, err := auth.HashPassword(pass)
	if err != nil {
		return err
	}
	ciToken, err := auth.GenerateToken("dc_ci_", 24)
	if err != nil {
		return err
	}
	if defaultUser == "" {
		defaultUser = "admin"
	}

	s.data = persistedData{
		AdminUser:    defaultUser,
		PasswordHash: hash,
		CIToken:      ciToken,
		Software:     []Software{},
		CIPushLogs:   []CIPushLog{},
	}
	return s.saveLocked()
}

func (s *Store) saveLocked() error {
	b, err := json.MarshalIndent(s.data, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.storePath + ".tmp"
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0600)
	if err != nil {
		return err
	}
	if _, err := f.Write(b); err != nil {
		f.Close()
		os.Remove(tmp)
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		os.Remove(tmp)
		return err
	}
	if err := f.Close(); err != nil {
		os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, s.storePath)
}

func (s *Store) loadTrafficLogs() error {
	f, err := os.Open(s.trafficPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			s.trafficLogs = []TrafficLog{}
			return nil
		}
		return err
	}
	defer f.Close()

	var logs []TrafficLog
	verStats := make(map[string]VersionStats)
	swStats := make(map[string]VersionStats)
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var item TrafficLog
		if err := json.Unmarshal([]byte(line), &item); err == nil {
			vk := versionStatsKey(item.SoftwareID, item.Version)
			vs := verStats[vk]
			vs.Count++
			vs.Bytes += item.BytesSent
			verStats[vk] = vs

			ss := swStats[item.SoftwareID]
			ss.Count++
			ss.Bytes += item.BytesSent
			swStats[item.SoftwareID] = ss

			logs = append(logs, item)
		}
	}
	if len(logs) > s.maxLogs {
		logs = logs[len(logs)-s.maxLogs:]
	}
	s.trafficLogs = logs
	s.versionStats = verStats
	s.softwareStats = swStats
	return scanner.Err()
}

// VerifyAdmin validates admin credentials.
func (s *Store) VerifyAdmin(username, password string) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if username != s.data.AdminUser {
		return false
	}
	return auth.VerifyPassword(password, s.data.PasswordHash)
}

// ChangePassword updates the admin password after verifying the current one.
func (s *Store) ChangePassword(oldPass, newPass string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !auth.VerifyPassword(oldPass, s.data.PasswordHash) {
		return errors.New("当前密码不正确")
	}
	hash, err := auth.HashPassword(newPass)
	if err != nil {
		return err
	}
	s.data.PasswordHash = hash
	return s.saveLocked()
}

// VerifyCIToken validates a GitHub Actions Bearer token.
func (s *Store) VerifyCIToken(token string) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return auth.ConstantTimeEqual(token, s.data.CIToken)
}

// GetCIToken returns the current CI token and push history.
func (s *Store) GetCIInfo() (string, []CIPushLog) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	logs := make([]CIPushLog, len(s.data.CIPushLogs))
	copy(logs, s.data.CIPushLogs)
	return s.data.CIToken, logs
}

// RotateCIToken generates and persists a new CI deploy token.
func (s *Store) RotateCIToken() (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	tok, err := auth.GenerateToken("dc_ci_", 24)
	if err != nil {
		return "", err
	}
	s.data.CIToken = tok
	if err := s.saveLocked(); err != nil {
		return "", err
	}
	return tok, nil
}

// ListSoftware returns a deep copy of all software entries.
func (s *Store) ListSoftware() []Software {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]Software, len(s.data.Software))
	for i, sw := range s.data.Software {
		cp := sw
		cp.Versions = make([]Release, len(sw.Versions))
		copy(cp.Versions, sw.Versions)
		out[i] = cp
	}
	return out
}

// FindReleaseByFilename locates a release matching the public download filename.
func (s *Store) FindReleaseByFilename(filename string) (*Software, *Release, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for i := range s.data.Software {
		sw := s.data.Software[i]
		for j := range sw.Versions {
			if sw.Versions[j].Filename == filename {
				swCopy := sw
				relCopy := sw.Versions[j]
				return &swCopy, &relCopy, nil
			}
		}
	}
	return nil, nil, ErrNotFound
}

// FindLatestBySoftwareID locates the newest release for a given software ID.
func (s *Store) FindLatestBySoftwareID(softwareID string) (*Software, *Release, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for i := range s.data.Software {
		if s.data.Software[i].ID == softwareID && len(s.data.Software[i].Versions) > 0 {
			swCopy := s.data.Software[i]
			relCopy := swCopy.Versions[0]
			return &swCopy, &relCopy, nil
		}
	}
	return nil, nil, ErrNotFound
}

type UpsertReleaseInput struct {
	SoftwareID  string
	Name        string
	Category    string
	Description string
	Release     Release
	LogCI       bool
}

// UpsertRelease adds or updates a software release atomically.
// If an old stored file is replaced, its filename is returned so the caller can remove it.
func (s *Store) UpsertRelease(in UpsertReleaseInput) (replacedStoredName string, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	now := time.Now()
	if in.Release.CreatedAt.IsZero() {
		in.Release.CreatedAt = now
	}

	// Ensure no other release (different software or different version) claims the same public filename.
	for _, sw := range s.data.Software {
		for _, v := range sw.Versions {
			if v.Filename == in.Release.Filename {
				if sw.ID != in.SoftwareID || v.Version != in.Release.Version {
					return "", ErrFilenameConflict
				}
			}
		}
	}

	swIdx := -1
	for i := range s.data.Software {
		if s.data.Software[i].ID == in.SoftwareID {
			swIdx = i
			break
		}
	}

	if swIdx == -1 {
		name := strings.TrimSpace(in.Name)
		if name == "" {
			name = in.SoftwareID
		}
		cat := strings.TrimSpace(in.Category)
		if cat == "" {
			cat = "工具软件"
		}
		desc := strings.TrimSpace(in.Description)
		if desc == "" {
			desc = name + " 安装包下载"
		}
		sw := Software{
			ID:          in.SoftwareID,
			Name:        name,
			Category:    cat,
			Description: desc,
			CreatedAt:   now,
			UpdatedAt:   now,
			Versions:    []Release{in.Release},
		}
		s.data.Software = append([]Software{sw}, s.data.Software...)
	} else {
		sw := &s.data.Software[swIdx]
		if strings.TrimSpace(in.Name) != "" {
			sw.Name = strings.TrimSpace(in.Name)
		}
		if strings.TrimSpace(in.Category) != "" {
			sw.Category = strings.TrimSpace(in.Category)
		}
		if strings.TrimSpace(in.Description) != "" {
			sw.Description = strings.TrimSpace(in.Description)
		}
		sw.UpdatedAt = now

		replacedIdx := -1
		for j := range sw.Versions {
			if sw.Versions[j].Version == in.Release.Version {
				replacedIdx = j
				break
			}
		}
		if replacedIdx >= 0 {
			replacedStoredName = sw.Versions[replacedIdx].StoredName
			// Remove old entry and put updated release at top
			sw.Versions = append(sw.Versions[:replacedIdx], sw.Versions[replacedIdx+1:]...)
		}
		sw.Versions = append([]Release{in.Release}, sw.Versions...)
	}

	if in.LogCI {
		entry := CIPushLog{
			Time:       now,
			Repo:       in.Release.Repo,
			SoftwareID: in.SoftwareID,
			Version:    in.Release.Version,
			Filename:   in.Release.Filename,
			Size:       in.Release.Size,
			Status:     "成功",
		}
		s.data.CIPushLogs = append([]CIPushLog{entry}, s.data.CIPushLogs...)
		if len(s.data.CIPushLogs) > 50 {
			s.data.CIPushLogs = s.data.CIPushLogs[:50]
		}
	}

	if err := s.saveLocked(); err != nil {
		return "", err
	}
	return replacedStoredName, nil
}

// UpdateSoftwareMeta edits software display fields.
func (s *Store) UpdateSoftwareMeta(softwareID, name, category, description string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.data.Software {
		if s.data.Software[i].ID == softwareID {
			if strings.TrimSpace(name) != "" {
				s.data.Software[i].Name = strings.TrimSpace(name)
			}
			if strings.TrimSpace(category) != "" {
				s.data.Software[i].Category = strings.TrimSpace(category)
			}
			s.data.Software[i].Description = strings.TrimSpace(description)
			s.data.Software[i].UpdatedAt = time.Now()
			return s.saveLocked()
		}
	}
	return ErrNotFound
}

// SetLatestVersion promotes an existing release to be the latest (index 0).
func (s *Store) SetLatestVersion(softwareID, releaseID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.data.Software {
		if s.data.Software[i].ID != softwareID {
			continue
		}
		vers := s.data.Software[i].Versions
		for j := range vers {
			if vers[j].ID == releaseID {
				target := vers[j]
				rest := append(vers[:j], vers[j+1:]...)
				s.data.Software[i].Versions = append([]Release{target}, rest...)
				s.data.Software[i].UpdatedAt = time.Now()
				return s.saveLocked()
			}
		}
		return ErrNotFound
	}
	return ErrNotFound
}

type UpdateVersionInput struct {
	SoftwareID  string
	ReleaseID   string
	Version     string
	Filename    string
	Notes       string
	ReplaceFile bool
	StoredName  string
	Size        int64
	SHA256      string
}

// UpdateVersion modifies a release's metadata and optionally replaces its stored file.
// If a file was replaced, the old stored filename is returned so the caller can remove it from disk.
func (s *Store) UpdateVersion(in UpdateVersionInput) (Release, string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	swIdx := -1
	relIdx := -1
	for i := range s.data.Software {
		if s.data.Software[i].ID == in.SoftwareID {
			swIdx = i
			for j := range s.data.Software[i].Versions {
				if s.data.Software[i].Versions[j].ID == in.ReleaseID {
					relIdx = j
					break
				}
			}
			break
		}
	}
	if swIdx == -1 || relIdx == -1 {
		return Release{}, "", ErrNotFound
	}

	sw := &s.data.Software[swIdx]
	rel := &sw.Versions[relIdx]

	newVersion := strings.TrimSpace(in.Version)
	if newVersion == "" {
		newVersion = rel.Version
	}
	newFilename := strings.TrimSpace(in.Filename)
	if newFilename == "" {
		newFilename = rel.Filename
	}

	// Ensure version uniqueness within the same software.
	for j := range sw.Versions {
		if j != relIdx && sw.Versions[j].Version == newVersion {
			return Release{}, "", ErrVersionConflict
		}
	}

	// Ensure public filename uniqueness across all other releases.
	for _, otherSw := range s.data.Software {
		for _, otherV := range otherSw.Versions {
			if otherSw.ID == in.SoftwareID && otherV.ID == in.ReleaseID {
				continue
			}
			if otherV.Filename == newFilename {
				return Release{}, "", ErrFilenameConflict
			}
		}
	}

	oldRel := *rel
	oldUpdatedAt := sw.UpdatedAt
	var replacedStored string

	rel.Version = newVersion
	rel.Filename = newFilename
	rel.Notes = in.Notes
	if in.ReplaceFile {
		replacedStored = rel.StoredName
		rel.StoredName = in.StoredName
		rel.Size = in.Size
		rel.SHA256 = in.SHA256
		rel.CreatedAt = time.Now()
	}
	sw.UpdatedAt = time.Now()

	if err := s.saveLocked(); err != nil {
		*rel = oldRel
		sw.UpdatedAt = oldUpdatedAt
		return Release{}, "", err
	}
	return *rel, replacedStored, nil
}

// DeleteSoftware removes an entire software entry and returns all stored filenames to delete from disk.
func (s *Store) DeleteSoftware(softwareID string) ([]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.data.Software {
		if s.data.Software[i].ID != softwareID {
			continue
		}
		removed := s.data.Software[i]
		stored := make([]string, 0, len(removed.Versions))
		for _, v := range removed.Versions {
			if v.StoredName != "" {
				stored = append(stored, v.StoredName)
			}
		}
		s.data.Software = append(s.data.Software[:i], s.data.Software[i+1:]...)
		if err := s.saveLocked(); err != nil {
			// Restore on disk write failure
			s.data.Software = append(s.data.Software[:i], append([]Software{removed}, s.data.Software[i:]...)...)
			return nil, err
		}
		return stored, nil
	}
	return nil, ErrNotFound
}

// DeleteVersion removes a release (and the software entry if it was the last version).
// Returns the stored filename on disk so caller can remove it.
func (s *Store) DeleteVersion(softwareID, releaseID string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.data.Software {
		if s.data.Software[i].ID != softwareID {
			continue
		}
		vers := s.data.Software[i].Versions
		for j := range vers {
			if vers[j].ID == releaseID {
				stored := vers[j].StoredName
				vers = append(vers[:j], vers[j+1:]...)
				if len(vers) == 0 {
					s.data.Software = append(s.data.Software[:i], s.data.Software[i+1:]...)
				} else {
					s.data.Software[i].Versions = vers
					s.data.Software[i].UpdatedAt = time.Now()
				}
				if err := s.saveLocked(); err != nil {
					return "", err
				}
				return stored, nil
			}
		}
		return "", ErrNotFound
	}
	return "", ErrNotFound
}

// AppendTraffic records a download event into memory and data/traffic.jsonl.
func (s *Store) AppendTraffic(entry TrafficLog) {
	if entry.Time.IsZero() {
		entry.Time = time.Now()
	}
	line, err := json.Marshal(entry)
	if err != nil {
		return
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	s.trafficLogs = append(s.trafficLogs, entry)
	if len(s.trafficLogs) > s.maxLogs {
		s.trafficLogs = s.trafficLogs[len(s.trafficLogs)-s.maxLogs:]
	}

	if s.versionStats == nil {
		s.versionStats = make(map[string]VersionStats)
	}
	if s.softwareStats == nil {
		s.softwareStats = make(map[string]VersionStats)
	}
	vk := versionStatsKey(entry.SoftwareID, entry.Version)
	vs := s.versionStats[vk]
	vs.Count++
	vs.Bytes += entry.BytesSent
	s.versionStats[vk] = vs

	ss := s.softwareStats[entry.SoftwareID]
	ss.Count++
	ss.Bytes += entry.BytesSent
	s.softwareStats[entry.SoftwareID] = ss

	f, err := os.OpenFile(s.trafficPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
	if err != nil {
		return
	}
	_, _ = f.Write(append(line, '\n'))
	_ = f.Close()
}

// QueryTraffic builds dashboard traffic stats and filtered IP logs (newest first).
func (s *Store) QueryTraffic(filter string, limit int) TrafficSummary {
	s.mu.RLock()
	defer s.mu.RUnlock()

	now := time.Now()
	todayStr := now.Format("2006-01-02")

	// Prepare 7-day buckets
	daily := make([]DayTraffic, 7)
	dayIndex := make(map[string]int, 7)
	for i := 0; i < 7; i++ {
		d := now.AddDate(0, 0, -(6 - i))
		ds := d.Format("2006-01-02")
		daily[i] = DayTraffic{
			Date:  ds,
			Label: d.Format("01-02"),
		}
		dayIndex[ds] = i
	}

	todayIPs := make(map[string]struct{})
	totalIPs := make(map[string]struct{})

	var todayBytes int64
	var todayReqs int
	var sevenDayBytes int64

	q := strings.ToLower(strings.TrimSpace(filter))
	if limit <= 0 || limit > 1000 {
		limit = 200
	}

	filtered := make([]TrafficLog, 0, minInt(limit, len(s.trafficLogs)))

	for i := len(s.trafficLogs) - 1; i >= 0; i-- {
		entry := s.trafficLogs[i]
		totalIPs[entry.IP] = struct{}{}

		dStr := entry.Time.In(now.Location()).Format("2006-01-02")
		if dStr == todayStr {
			todayBytes += entry.BytesSent
			todayReqs++
			todayIPs[entry.IP] = struct{}{}
		}
		if idx, ok := dayIndex[dStr]; ok {
			daily[idx].Bytes += entry.BytesSent
			daily[idx].Count++
			sevenDayBytes += entry.BytesSent
		}

		if len(filtered) < limit {
			if q == "" ||
				strings.Contains(strings.ToLower(entry.IP), q) ||
				strings.Contains(strings.ToLower(entry.Filename), q) ||
				strings.Contains(strings.ToLower(entry.SoftwareID), q) ||
				strings.Contains(strings.ToLower(entry.UserAgent), q) {
				filtered = append(filtered, entry)
			}
		}
	}

	return TrafficSummary{
		TodayBytes:      todayBytes,
		TodayRequests:   todayReqs,
		SevenDayBytes:   sevenDayBytes,
		TodayUniqueIPs:  len(todayIPs),
		TotalUniqueIPs:  len(totalIPs),
		Daily:           daily,
		Logs:            filtered,
		TotalLogEntries: len(s.trafficLogs),
	}
}

// GetDownloadStats returns a snapshot of cumulative download counts and bytes
// aggregated across the full traffic log history (including entries older than maxLogs).
func (s *Store) GetDownloadStats() DownloadStatsSnapshot {
	s.mu.RLock()
	defer s.mu.RUnlock()

	verCopy := make(map[string]VersionStats, len(s.versionStats))
	for k, v := range s.versionStats {
		verCopy[k] = v
	}
	swCopy := make(map[string]VersionStats, len(s.softwareStats))
	for k, v := range s.softwareStats {
		swCopy[k] = v
	}
	return DownloadStatsSnapshot{
		ByVersion:  verCopy,
		BySoftware: swCopy,
	}
}

// VersionDownloadStats looks up stats for a specific software version from a snapshot.
func (d DownloadStatsSnapshot) Version(softwareID, version string) VersionStats {
	return d.ByVersion[versionStatsKey(softwareID, version)]
}

// AllTrafficLogs returns a snapshot of all traffic logs (newest first) for CSV export.
func (s *Store) AllTrafficLogs() []TrafficLog {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]TrafficLog, len(s.trafficLogs))
	for i := range s.trafficLogs {
		out[i] = s.trafficLogs[len(s.trafficLogs)-1-i]
	}
	return out
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}
