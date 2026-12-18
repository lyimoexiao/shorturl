package httpapi

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/lyimoexiao/shorturl/internal/model"
)

type auditLogFilterTestItem struct {
	ID           uint   `json:"id"`
	UserID       *uint  `json:"user_id"`
	Username     string `json:"username"`
	Action       string `json:"action"`
	ResourceType string `json:"resource_type"`
	ResourceID   string `json:"resource_id"`
	IP           string `json:"ip"`
}

func TestAuditLogsFilters(t *testing.T) {
	server := newTestServer(t)
	db := server.store.DB
	admin := createTestUser(t, db, "admin", "admin")
	alice := createTestUser(t, db, "alice", "member")
	bob := createTestUser(t, db, "bob", "member")
	const deletedUserID uint = 9999

	base := time.Now().Add(-48 * time.Hour).Truncate(time.Second)
	logs := []model.AuditLog{
		{UserID: uintPointer(admin.ID), Action: "create", ResourceType: "link", ResourceID: "alpha", IP: "203.0.113.10", CreatedAt: base},
		{UserID: uintPointer(alice.ID), Action: "update", ResourceType: "link", ResourceID: "42", IP: "203.0.113.11", CreatedAt: base.Add(time.Minute)},
		{UserID: uintPointer(alice.ID), Action: "delete", ResourceType: "api_key", ResourceID: "7", IP: "198.51.100.20", CreatedAt: base.Add(2 * time.Minute)},
		{UserID: uintPointer(bob.ID), Action: "update", ResourceType: "user", ResourceID: "alice", IP: "203.0.113.10", CreatedAt: base.Add(3 * time.Minute)},
		{UserID: uintPointer(deletedUserID), Action: "login", ResourceType: "session", ResourceID: "session-abc", IP: "192.0.2.5", CreatedAt: base.Add(4 * time.Minute)},
	}
	if err := db.Create(&logs).Error; err != nil {
		t.Fatalf("create audit logs: %v", err)
	}

	testCases := []struct {
		name      string
		params    url.Values
		wantTotal int64
	}{
		{name: "user id", params: url.Values{"user_id": {fmt.Sprint(alice.ID)}}, wantTotal: 2},
		{name: "deleted user id", params: url.Values{"user_id": {fmt.Sprint(deletedUserID)}}, wantTotal: 1},
		{name: "action", params: url.Values{"action": {"update"}}, wantTotal: 2},
		{name: "action is exact", params: url.Values{"action": {"UPDATE"}}, wantTotal: 0},
		{name: "resource type", params: url.Values{"resource_type": {"api_key"}}, wantTotal: 1},
		{name: "resource id substring", params: url.Values{"resource_id": {"lic"}}, wantTotal: 1},
		{name: "ip substring", params: url.Values{"ip": {"203.0.113"}}, wantTotal: 3},
		{
			name:      "inclusive time range",
			params:    url.Values{"start_time": {base.Add(time.Minute).UTC().Format(time.RFC3339)}, "end_time": {base.Add(3 * time.Minute).UTC().Format(time.RFC3339)}},
			wantTotal: 3,
		},
		{
			name:      "start time only",
			params:    url.Values{"start_time": {base.Add(3 * time.Minute).UTC().Format(time.RFC3339)}},
			wantTotal: 2,
		},
		{
			name:      "end time only",
			params:    url.Values{"end_time": {base.Add(90 * time.Second).UTC().Format(time.RFC3339)}},
			wantTotal: 2,
		},
		{
			name: "combined filters",
			params: url.Values{
				"user_id":       {fmt.Sprint(alice.ID)},
				"action":        {"update"},
				"resource_type": {"link"},
				"resource_id":   {"4"},
				"ip":            {"203.0.113.11"},
				"start_time":    {base.UTC().Format(time.RFC3339)},
				"end_time":      {base.Add(90 * time.Second).UTC().Format(time.RFC3339)},
			},
			wantTotal: 1,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			response := fetchAuditLogs(t, server, admin, testCase.params)
			if response.Total != testCase.wantTotal || int64(len(response.Items)) != testCase.wantTotal {
				t.Fatalf("expected %d logs, got total=%d items=%d", testCase.wantTotal, response.Total, len(response.Items))
			}
			for index := 1; index < len(response.Items); index++ {
				if response.Items[index-1].ID <= response.Items[index].ID {
					t.Fatalf("filtered audit logs are not ordered by id descending: %+v", response.Items)
				}
			}
		})
	}

	combined := fetchAuditLogs(t, server, admin, testCases[len(testCases)-1].params)
	if len(combined.Items) != 1 || combined.Items[0].ID != logs[1].ID || combined.Items[0].Username != alice.Username {
		t.Fatalf("unexpected combined audit filter result: %+v", combined.Items)
	}
	deleted := fetchAuditLogs(t, server, admin, url.Values{"user_id": {fmt.Sprint(deletedUserID)}})
	if len(deleted.Items) != 1 || deleted.Items[0].Username != "" {
		t.Fatalf("expected deleted user username to stay empty: %+v", deleted.Items)
	}
}

func TestAuditLogsEscapesLikeWildcards(t *testing.T) {
	server := newTestServer(t)
	db := server.store.DB
	admin := createTestUser(t, db, "admin", "admin")
	logs := []model.AuditLog{
		{UserID: uintPointer(admin.ID), Action: "update", ResourceType: "link", ResourceID: `percent%literal`},
		{UserID: uintPointer(admin.ID), Action: "update", ResourceType: "link", ResourceID: `percentXliteral`},
		{UserID: uintPointer(admin.ID), Action: "update", ResourceType: "link", ResourceID: `under_score`},
		{UserID: uintPointer(admin.ID), Action: "update", ResourceType: "link", ResourceID: `underXscore`},
		{UserID: uintPointer(admin.ID), Action: "update", ResourceType: "link", ResourceID: `back\slash`},
		{UserID: uintPointer(admin.ID), Action: "update", ResourceType: "link", ResourceID: `backslash`},
	}
	if err := db.Create(&logs).Error; err != nil {
		t.Fatalf("create audit logs: %v", err)
	}

	for _, testCase := range []struct {
		name   string
		value  string
		wantID uint
	}{
		{name: "percent", value: "%literal", wantID: logs[0].ID},
		{name: "underscore", value: "under_score", wantID: logs[2].ID},
		{name: "backslash", value: `back\slash`, wantID: logs[4].ID},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			response := fetchAuditLogs(t, server, admin, url.Values{"resource_id": {testCase.value}})
			if response.Total != 1 || len(response.Items) != 1 || response.Items[0].ID != testCase.wantID {
				t.Fatalf("expected only log %d, got %+v", testCase.wantID, response.Items)
			}
		})
	}
}

func TestAuditLogsFilterPagination(t *testing.T) {
	server := newTestServer(t)
	db := server.store.DB
	admin := createTestUser(t, db, "admin", "admin")
	logs := make([]model.AuditLog, 0, 20)
	for index := 0; index < 12; index++ {
		logs = append(logs, model.AuditLog{
			UserID:       uintPointer(admin.ID),
			Action:       "update",
			ResourceType: "link",
			ResourceID:   fmt.Sprintf("link-%d", index+1),
			IP:           fmt.Sprintf("10.0.0.%d", index+1),
		})
	}
	for index := 0; index < 8; index++ {
		logs = append(logs, model.AuditLog{
			UserID:       uintPointer(admin.ID),
			Action:       "delete",
			ResourceType: "link",
			ResourceID:   fmt.Sprintf("deleted-%d", index+1),
			IP:           fmt.Sprintf("10.0.1.%d", index+1),
		})
	}
	if err := db.Create(&logs).Error; err != nil {
		t.Fatalf("create audit logs: %v", err)
	}

	secondPage := fetchAuditLogs(t, server, admin, url.Values{"action": {"update"}, "page": {"2"}, "page_size": {"5"}})
	if secondPage.Total != 12 || secondPage.Page != 2 || secondPage.PageSize != 5 || len(secondPage.Items) != 5 {
		t.Fatalf("unexpected filtered audit pagination metadata: %+v", secondPage)
	}
	for index, item := range secondPage.Items {
		if item.Action != "update" {
			t.Fatalf("unexpected filtered audit item: %+v", item)
		}
		if index > 0 && secondPage.Items[index-1].ID <= item.ID {
			t.Fatalf("filtered audit logs are not ordered by id descending: %+v", secondPage.Items)
		}
	}

	lastPage := fetchAuditLogs(t, server, admin, url.Values{"action": {"update"}, "page": {"99"}, "page_size": {"5"}})
	if lastPage.Page != 3 || lastPage.Total != 12 || len(lastPage.Items) != 2 {
		t.Fatalf("expected filtered audit out-of-range page to clamp to last page: %+v", lastPage)
	}
}

func TestAuditLogsRejectsInvalidFilters(t *testing.T) {
	server := newTestServer(t)
	admin := createTestUser(t, server.store.DB, "admin", "admin")
	start := time.Now().Add(-time.Hour).UTC().Format(time.RFC3339)
	end := time.Now().UTC().Format(time.RFC3339)

	for _, testCase := range []struct {
		name   string
		params url.Values
	}{
		{name: "zero user id", params: url.Values{"user_id": {"0"}}},
		{name: "negative user id", params: url.Values{"user_id": {"-1"}}},
		{name: "non numeric user id", params: url.Values{"user_id": {"alice"}}},
		{name: "overflow user id", params: url.Values{"user_id": {"9223372036854775808"}}},
		{name: "empty user id", params: url.Values{"user_id": {""}}},
		{name: "duplicate user id", params: url.Values{"user_id": {"1", "2"}}},
		{name: "empty action", params: url.Values{"action": {""}}},
		{name: "long action", params: url.Values{"action": {strings.Repeat("a", maxAuditLogActionFilterLength+1)}}},
		{name: "empty resource type", params: url.Values{"resource_type": {""}}},
		{name: "long resource type", params: url.Values{"resource_type": {strings.Repeat("a", maxAuditLogResourceTypeFilterLength+1)}}},
		{name: "long resource id", params: url.Values{"resource_id": {strings.Repeat("a", maxAuditLogResourceIDFilterLength+1)}}},
		{name: "long ip", params: url.Values{"ip": {strings.Repeat("1", maxLogIPFilterLength+1)}}},
		{name: "invalid start time", params: url.Values{"start_time": {"yesterday"}}},
		{name: "invalid end time", params: url.Values{"end_time": {"2026-13-01T00:00:00Z"}}},
		{name: "start after end", params: url.Values{"start_time": {end}, "end_time": {start}}},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			recorder := serveHandler(t, server.auditLogs, authorizedRequest(admin, auditLogsTarget(testCase.params)))
			if recorder.Code != http.StatusBadRequest {
				t.Fatalf("expected 400, got %d: %s", recorder.Code, recorder.Body.String())
			}
		})
	}
}

func fetchAuditLogs(t *testing.T, server *Server, user model.User, params url.Values) paginatedLogResponse[auditLogFilterTestItem] {
	t.Helper()
	recorder := serveHandler(t, server.auditLogs, authorizedRequest(user, auditLogsTarget(params)))
	if recorder.Code != http.StatusOK {
		t.Fatalf("unexpected status %d: %s", recorder.Code, recorder.Body.String())
	}
	return decodeResponse[paginatedLogResponse[auditLogFilterTestItem]](t, recorder)
}

func auditLogsTarget(params url.Values) string {
	if len(params) == 0 {
		return "/api/audit-logs"
	}
	return "/api/audit-logs?" + params.Encode()
}
