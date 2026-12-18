package httpapi

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/lyimoexiao/shorturl/internal/cache"
	"github.com/lyimoexiao/shorturl/internal/config"
	"github.com/lyimoexiao/shorturl/internal/model"
	"github.com/lyimoexiao/shorturl/internal/store"
	"gorm.io/gorm"
)

type paginatedLogResponse[T any] struct {
	Items    []T   `json:"items"`
	Total    int64 `json:"total"`
	Page     int   `json:"page"`
	PageSize int   `json:"page_size"`
}

type auditLogTestItem struct {
	ID         uint   `json:"id"`
	UserID     *uint  `json:"user_id"`
	Username   string `json:"username"`
	ResourceID string `json:"resource_id"`
}

type statsTestResponse struct {
	TotalVisits    int64 `json:"total_visits"`
	UniqueVisitors int64 `json:"unique_visitors"`
	TopLinks       []struct {
		Code  string `json:"code"`
		Count int64  `json:"count"`
	} `json:"top_links"`
}

type clearLogsTestResponse struct {
	Status  string `json:"status"`
	Deleted int64  `json:"deleted"`
}

func TestParsePagination(t *testing.T) {
	defaults, err := parsePagination(httptest.NewRequest(http.MethodGet, "/api/access-logs", nil))
	if err != nil || defaults.Page != defaultPage || defaults.PageSize != defaultPageSize {
		t.Fatalf("unexpected default pagination: %+v, err=%v", defaults, err)
	}

	custom, err := parsePagination(httptest.NewRequest(http.MethodGet, "/api/access-logs?page=3&page_size=50", nil))
	if err != nil || custom.Page != 3 || custom.PageSize != 50 {
		t.Fatalf("unexpected custom pagination: %+v, err=%v", custom, err)
	}

	for _, testCase := range []struct {
		name   string
		target string
	}{
		{name: "zero page", target: "/api/access-logs?page=0"},
		{name: "non numeric page", target: "/api/access-logs?page=abc"},
		{name: "empty page", target: "/api/access-logs?page="},
		{name: "duplicate page", target: "/api/access-logs?page=1&page=2"},
		{name: "zero page size", target: "/api/access-logs?page_size=0"},
		{name: "oversized page size", target: "/api/access-logs?page_size=101"},
		{name: "fractional page size", target: "/api/access-logs?page_size=1.5"},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			request := httptest.NewRequest(http.MethodGet, testCase.target, nil)
			if _, err := parsePagination(request); err == nil {
				t.Fatalf("expected %q to be rejected", testCase.target)
			}
		})
	}
}

func TestLogHandlersReturnEmptyPaginatedArrays(t *testing.T) {
	server := newTestServer(t)
	admin := model.User{ID: 1, Username: "admin", Role: "admin", Active: true}
	for _, testCase := range []struct {
		name    string
		handler http.HandlerFunc
		path    string
	}{
		{name: "access logs", handler: server.accessLogs, path: "/api/access-logs"},
		{name: "audit logs", handler: server.auditLogs, path: "/api/audit-logs"},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			recorder := serveHandler(t, testCase.handler, authorizedRequest(admin, testCase.path+"?page=99&page_size=10"))
			if recorder.Code != http.StatusOK {
				t.Fatalf("unexpected status %d: %s", recorder.Code, recorder.Body.String())
			}
			response := decodeResponse[paginatedLogResponse[map[string]any]](t, recorder)
			if response.Items == nil || len(response.Items) != 0 {
				t.Fatalf("expected empty JSON array, got %#v", response.Items)
			}
			if response.Total != 0 || response.Page != 1 || response.PageSize != 10 {
				t.Fatalf("unexpected pagination metadata: %+v", response)
			}
		})
	}
}

func TestClearLogsHandlers(t *testing.T) {
	server := newTestServer(t)
	db := server.store.DB
	admin := createTestUser(t, db, "admin", "admin")
	member := createTestUser(t, db, "member", "member")
	link := createTestLink(t, db, "alpha", member.ID)

	accessLogs := []model.AccessLog{
		{LinkID: link.ID, Code: link.Code, Status: http.StatusFound},
		{LinkID: link.ID, Code: link.Code, Status: http.StatusForbidden},
	}
	if err := db.Create(&accessLogs).Error; err != nil {
		t.Fatalf("create access logs: %v", err)
	}
	auditLogs := []model.AuditLog{
		{UserID: uintPointer(admin.ID), Action: "create", ResourceType: "link", ResourceID: link.Code},
		{UserID: uintPointer(admin.ID), Action: "update", ResourceType: "link", ResourceID: link.Code},
	}
	if err := db.Create(&auditLogs).Error; err != nil {
		t.Fatalf("create audit logs: %v", err)
	}

	memberAccessRequest := authorizedRequest(member, "/api/access-logs")
	memberAccessRequest.Method = http.MethodDelete
	memberAccessRecorder := serveHandler(t, server.clearAccessLogs, memberAccessRequest)
	if memberAccessRecorder.Code != http.StatusForbidden {
		t.Fatalf("expected member access-log clear to be forbidden, got %d", memberAccessRecorder.Code)
	}
	var accessCount int64
	if err := db.Model(&model.AccessLog{}).Count(&accessCount).Error; err != nil {
		t.Fatalf("count access logs: %v", err)
	}
	if accessCount != 2 {
		t.Fatalf("forbidden clear changed access log count: %d", accessCount)
	}

	adminAccessRequest := authorizedRequest(admin, "/api/access-logs")
	adminAccessRequest.Method = http.MethodDelete
	adminAccessRecorder := serveHandler(t, server.clearAccessLogs, adminAccessRequest)
	if adminAccessRecorder.Code != http.StatusOK {
		t.Fatalf("unexpected access-log clear status %d: %s", adminAccessRecorder.Code, adminAccessRecorder.Body.String())
	}
	accessResult := decodeResponse[clearLogsTestResponse](t, adminAccessRecorder)
	if accessResult.Status != "ok" || accessResult.Deleted != 2 {
		t.Fatalf("unexpected access-log clear response: %+v", accessResult)
	}
	if err := db.Model(&model.AccessLog{}).Count(&accessCount).Error; err != nil {
		t.Fatalf("count access logs: %v", err)
	}
	if accessCount != 0 {
		t.Fatalf("expected access logs to be cleared, got %d", accessCount)
	}
	var accessAudit model.AuditLog
	if err := db.Where("action = ? AND resource_type = ?", "clear", "access_log").First(&accessAudit).Error; err != nil {
		t.Fatalf("load access-log clear audit: %v", err)
	}
	if accessAudit.UserID == nil || *accessAudit.UserID != admin.ID || !strings.Contains(accessAudit.DetailJSON, `"deleted":2`) {
		t.Fatalf("unexpected access-log clear audit: %+v", accessAudit)
	}

	memberAuditRequest := authorizedRequest(member, "/api/audit-logs")
	memberAuditRequest.Method = http.MethodDelete
	memberAuditRecorder := serveHandler(t, server.clearAuditLogs, memberAuditRequest)
	if memberAuditRecorder.Code != http.StatusForbidden {
		t.Fatalf("expected member audit-log clear to be forbidden, got %d", memberAuditRecorder.Code)
	}
	var auditCount int64
	if err := db.Model(&model.AuditLog{}).Count(&auditCount).Error; err != nil {
		t.Fatalf("count audit logs: %v", err)
	}
	if auditCount != 3 {
		t.Fatalf("forbidden clear changed audit log count: %d", auditCount)
	}

	adminAuditRequest := authorizedRequest(admin, "/api/audit-logs")
	adminAuditRequest.Method = http.MethodDelete
	adminAuditRecorder := serveHandler(t, server.clearAuditLogs, adminAuditRequest)
	if adminAuditRecorder.Code != http.StatusOK {
		t.Fatalf("unexpected audit-log clear status %d: %s", adminAuditRecorder.Code, adminAuditRecorder.Body.String())
	}
	auditResult := decodeResponse[clearLogsTestResponse](t, adminAuditRecorder)
	if auditResult.Status != "ok" || auditResult.Deleted != 3 {
		t.Fatalf("unexpected audit-log clear response: %+v", auditResult)
	}
	var remainingAudits []model.AuditLog
	if err := db.Order("id ASC").Find(&remainingAudits).Error; err != nil {
		t.Fatalf("load remaining audit logs: %v", err)
	}
	if len(remainingAudits) != 1 {
		t.Fatalf("expected one audit entry for the clear action, got %d", len(remainingAudits))
	}
	clearAudit := remainingAudits[0]
	if clearAudit.UserID == nil || *clearAudit.UserID != admin.ID || clearAudit.Action != "clear" || clearAudit.ResourceType != "audit_log" || !strings.Contains(clearAudit.DetailJSON, `"deleted":3`) {
		t.Fatalf("unexpected audit-log clear audit: %+v", clearAudit)
	}
}

func TestAuditLogsPaginationAndUsernames(t *testing.T) {
	server := newTestServer(t)
	db := server.store.DB
	admin := createTestUser(t, db, "admin", "admin")
	member := createTestUser(t, db, "alice", "member")

	const deletedUserID uint = 9999
	for index := 0; index < 25; index++ {
		userID := admin.ID
		switch {
		case index == 24:
			userID = deletedUserID
		case index%2 == 1:
			userID = member.ID
		}
		entry := model.AuditLog{
			UserID:       uintPointer(userID),
			Action:       "update",
			ResourceType: "link",
			ResourceID:   strconv.Itoa(index + 1),
			CreatedAt:    time.Now().Add(time.Duration(index) * time.Second),
		}
		if err := db.Create(&entry).Error; err != nil {
			t.Fatalf("create audit log: %v", err)
		}
	}

	firstRecorder := serveHandler(t, server.auditLogs, authorizedRequest(admin, "/api/audit-logs?page=1&page_size=10"))
	if firstRecorder.Code != http.StatusOK {
		t.Fatalf("unexpected status %d: %s", firstRecorder.Code, firstRecorder.Body.String())
	}
	firstPage := decodeResponse[paginatedLogResponse[auditLogTestItem]](t, firstRecorder)
	if firstPage.Total != 25 || firstPage.Page != 1 || firstPage.PageSize != 10 || len(firstPage.Items) != 10 {
		t.Fatalf("unexpected first page metadata: %+v", firstPage)
	}
	if firstPage.Items[0].UserID == nil || *firstPage.Items[0].UserID != deletedUserID || firstPage.Items[0].Username != "" {
		t.Fatalf("expected deleted user to omit username: %+v", firstPage.Items[0])
	}

	secondRecorder := serveHandler(t, server.auditLogs, authorizedRequest(admin, "/api/audit-logs?page=2&page_size=10"))
	if secondRecorder.Code != http.StatusOK {
		t.Fatalf("unexpected status %d: %s", secondRecorder.Code, secondRecorder.Body.String())
	}
	secondPage := decodeResponse[paginatedLogResponse[auditLogTestItem]](t, secondRecorder)
	if secondPage.Total != 25 || secondPage.Page != 2 || len(secondPage.Items) != 10 {
		t.Fatalf("unexpected second page metadata: %+v", secondPage)
	}
	for index, item := range secondPage.Items {
		if index > 0 && secondPage.Items[index-1].ID <= item.ID {
			t.Fatalf("audit logs are not ordered by id descending: %+v", secondPage.Items)
		}
		if item.UserID == nil {
			t.Fatalf("expected user id on audit log: %+v", item)
		}
		switch *item.UserID {
		case admin.ID:
			if item.Username != admin.Username {
				t.Fatalf("unexpected admin username: %+v", item)
			}
		case member.ID:
			if item.Username != member.Username {
				t.Fatalf("unexpected member username: %+v", item)
			}
		default:
			t.Fatalf("unexpected user id: %+v", item)
		}
	}

	lastRecorder := serveHandler(t, server.auditLogs, authorizedRequest(admin, "/api/audit-logs?page=99&page_size=10"))
	lastPage := decodeResponse[paginatedLogResponse[auditLogTestItem]](t, lastRecorder)
	if lastPage.Page != 3 || len(lastPage.Items) != 5 {
		t.Fatalf("expected out-of-range page to clamp to last page: %+v", lastPage)
	}

	forbiddenRecorder := serveHandler(t, server.auditLogs, authorizedRequest(member, "/api/audit-logs"))
	if forbiddenRecorder.Code != http.StatusForbidden {
		t.Fatalf("expected member audit access to be forbidden, got %d", forbiddenRecorder.Code)
	}
}

func TestAccessLogsPaginationAndMemberScope(t *testing.T) {
	server := newTestServer(t)
	db := server.store.DB
	admin := createTestUser(t, db, "admin", "admin")
	member := createTestUser(t, db, "owner", "member")
	other := createTestUser(t, db, "other", "member")

	memberLink := createTestLink(t, db, "alpha", member.ID)
	otherLink := createTestLink(t, db, "beta", other.ID)
	logs := make([]model.AccessLog, 0, 30)
	for index := 0; index < 25; index++ {
		logs = append(logs, model.AccessLog{
			LinkID: memberLink.ID,
			Code:   memberLink.Code,
			Status: http.StatusFound,
			IP:     fmt.Sprintf("10.0.1.%d", index+1),
		})
	}
	for index := 0; index < 5; index++ {
		logs = append(logs, model.AccessLog{
			LinkID: otherLink.ID,
			Code:   otherLink.Code,
			Status: http.StatusFound,
			IP:     fmt.Sprintf("10.0.2.%d", index+1),
		})
	}
	if err := db.Create(&logs).Error; err != nil {
		t.Fatalf("create access logs: %v", err)
	}

	memberRecorder := serveHandler(t, server.accessLogs, authorizedRequest(member, "/api/access-logs?page=2&page_size=10"))
	if memberRecorder.Code != http.StatusOK {
		t.Fatalf("unexpected status %d: %s", memberRecorder.Code, memberRecorder.Body.String())
	}
	memberPage := decodeResponse[paginatedLogResponse[model.AccessLog]](t, memberRecorder)
	if memberPage.Total != 25 || memberPage.Page != 2 || memberPage.PageSize != 10 || len(memberPage.Items) != 10 {
		t.Fatalf("unexpected member page metadata: %+v", memberPage)
	}
	for index, item := range memberPage.Items {
		if item.LinkID != memberLink.ID || item.Code != memberLink.Code {
			t.Fatalf("member saw another owner's access log: %+v", item)
		}
		if index > 0 && memberPage.Items[index-1].ID <= item.ID {
			t.Fatalf("access logs are not ordered by id descending: %+v", memberPage.Items)
		}
	}

	adminRecorder := serveHandler(t, server.accessLogs, authorizedRequest(admin, "/api/access-logs?page=1&page_size=15"))
	adminPage := decodeResponse[paginatedLogResponse[model.AccessLog]](t, adminRecorder)
	if adminPage.Total != 30 || adminPage.Page != 1 || adminPage.PageSize != 15 || len(adminPage.Items) != 15 {
		t.Fatalf("unexpected admin page metadata: %+v", adminPage)
	}

	lastRecorder := serveHandler(t, server.accessLogs, authorizedRequest(member, "/api/access-logs?page=99&page_size=10"))
	lastPage := decodeResponse[paginatedLogResponse[model.AccessLog]](t, lastRecorder)
	if lastPage.Page != 3 || lastPage.Total != 25 || len(lastPage.Items) != 5 {
		t.Fatalf("expected out-of-range page to clamp to last page: %+v", lastPage)
	}

	invalidRecorder := serveHandler(t, server.accessLogs, authorizedRequest(member, "/api/access-logs?page_size=101"))
	if invalidRecorder.Code != http.StatusBadRequest {
		t.Fatalf("expected oversized page size to return 400, got %d", invalidRecorder.Code)
	}

	memberStatsRecorder := serveHandler(t, server.stats, authorizedRequest(member, "/api/stats"))
	memberStats := decodeResponse[statsTestResponse](t, memberStatsRecorder)
	if memberStats.TotalVisits != 25 || memberStats.UniqueVisitors != 25 {
		t.Fatalf("unexpected member statistics: %+v", memberStats)
	}
	if len(memberStats.TopLinks) != 1 || memberStats.TopLinks[0].Code != memberLink.Code || memberStats.TopLinks[0].Count != 25 {
		t.Fatalf("unexpected member top links: %+v", memberStats.TopLinks)
	}

	adminStatsRecorder := serveHandler(t, server.stats, authorizedRequest(admin, "/api/stats"))
	adminStats := decodeResponse[statsTestResponse](t, adminStatsRecorder)
	if adminStats.TotalVisits != 30 || adminStats.UniqueVisitors != 30 || len(adminStats.TopLinks) != 2 {
		t.Fatalf("unexpected admin statistics: %+v", adminStats)
	}
}

func newTestServer(t *testing.T) *Server {
	t.Helper()
	database, err := store.Open(filepath.Join(t.TempDir(), "shorturl.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	if err := database.Migrate(); err != nil {
		t.Fatalf("migrate store: %v", err)
	}
	sqlDB, err := database.DB.DB()
	if err != nil {
		t.Fatalf("get sql database: %v", err)
	}
	t.Cleanup(func() {
		_ = sqlDB.Close()
	})
	return NewServer(config.Config{}, database, cache.New(time.Minute))
}

func createTestUser(t *testing.T, db *gorm.DB, username, role string) model.User {
	t.Helper()
	user := model.User{Username: username, PasswordHash: "hash", Role: role, Active: true}
	if err := db.Create(&user).Error; err != nil {
		t.Fatalf("create user %s: %v", username, err)
	}
	return user
}

func createTestLink(t *testing.T, db *gorm.DB, code string, ownerID uint) model.Link {
	t.Helper()
	link := model.Link{
		Code:           code,
		DestinationURL: "https://example.com/" + code,
		OwnerID:        ownerID,
		Active:         true,
		RulesJSON:      "[]",
	}
	if err := db.Create(&link).Error; err != nil {
		t.Fatalf("create link %s: %v", code, err)
	}
	return link
}

func authorizedRequest(user model.User, target string) *http.Request {
	request := httptest.NewRequest(http.MethodGet, target, nil)
	return request.WithContext(contextWithUser(request, user))
}

func serveHandler(t *testing.T, handler http.HandlerFunc, request *http.Request) *httptest.ResponseRecorder {
	t.Helper()
	recorder := httptest.NewRecorder()
	handler(recorder, request)
	return recorder
}

func decodeResponse[T any](t *testing.T, recorder *httptest.ResponseRecorder) T {
	t.Helper()
	var result T
	if err := json.Unmarshal(recorder.Body.Bytes(), &result); err != nil {
		t.Fatalf("decode response %q: %v", recorder.Body.String(), err)
	}
	return result
}

func uintPointer(value uint) *uint {
	return &value
}
