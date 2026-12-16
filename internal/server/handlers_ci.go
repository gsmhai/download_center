package server

import (
	"net/http"
	"strings"
)

func (s *Server) handleCIUpload(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}

	authz := strings.TrimSpace(r.Header.Get("Authorization"))
	const prefix = "Bearer "
	if !strings.HasPrefix(authz, prefix) {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "缺少 Bearer Token 鉴权头"})
		return
	}
	token := strings.TrimSpace(strings.TrimPrefix(authz, prefix))
	if !s.store.VerifyCIToken(token) {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "无效的 Deploy API Token"})
		return
	}

	s.handleUploadCore(w, r, "GitHub Actions", true)
}
