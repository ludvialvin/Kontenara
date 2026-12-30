package httpapi

import (
	"crypto/rand"
	"encoding/hex"
	"net/http"
	"strconv"
	"strings"

	"kontenara/internal/auth"
	"kontenara/internal/database"
	"kontenara/internal/general"
)

// databaseAuditFilter adalah alias agar extras.go tidak mengimpor database dua kali.
type databaseAuditFilter = database.AuditFilter

// requireAdminPage memeriksa peran admin untuk halaman.
func requireAdminPage(s *Server, w http.ResponseWriter, r *http.Request) bool {
	u := currentUser(r)
	if u == nil || u.Role != general.RoleAdmin {
		s.renderErrorPage(w, r, http.StatusForbidden, "Akses ditolak: hanya admin.")
		return false
	}
	return true
}

func parsePositive(s string) (int, error) {
	n, err := strconv.Atoi(s)
	if err != nil || n < 0 {
		return 0, nil
	}
	return n, nil
}

func randomToken(nBytes int) string {
	b := make([]byte, nBytes)
	if _, err := rand.Read(b); err != nil {
		return auth.NewToken()[:nBytes*2]
	}
	return hex.EncodeToString(b)
}

// validRefPath memastikan path gambar referensi relatif dan aman.
func validRefPath(p string) bool {
	if !strings.HasPrefix(p, "refs/") {
		return false
	}
	if strings.Contains(p, "..") || strings.ContainsAny(p, "\\ ") || len(p) > 200 {
		return false
	}
	return true
}
