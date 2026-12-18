package httpapi

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"shorturl/internal/model"
)

func TestAccessLogsFilters(t *testing.T) {
	server := newTestServer(t)
	db := server.store.DB
	admin := createTestUser(t, db, "admin", "admin")
	owner := createTestUser(t, db, "owner", "member")
	other := createTestUser(t, db, "other", "member")
	ownerLink := createTestLink(t, db, "alpha", owner.ID)
	otherLink := createTestLink(t, db, "beta", other.ID)

	base := time.Now().Add(-48 * time.Hour).Truncate(time.Second)
	logs := []model.AccessLog{
		{
			LinkID:      ownerLink.ID,
			Code:        ownerLink.Code,
			Status:      http.StatusFound,
			IP:          "203.0.113.10",
			CountryCode: "JP",
			UserAgent:   "Mozilla/5.0 Chrome_Test",
			Referer:     "https://example.com/100%real",
			CreatedAt:   base,
		},
		{
			LinkID:      ownerLink.ID,
			Code:        ownerLink.Code,
			Status:      http.StatusForbidden,
			IP:          "203.0.113.11",
			CountryCode: "US",
			UserAgent:   "curl/8.0",
			Referer:     "https://denied.example/",
			CreatedAt:   base.Add(time.Minute),
		},
		{
			LinkID:      ownerLink.ID,
			Code:        ownerLink.Code,
			Status:      http.StatusServiceUnavailable,
			IP:          "198.51.100.20",
			CountryCode: "JP",
			UserAgent:   "OpenList Client",
			Referer:     "https://app.example/path",
			CreatedAt:   base.Add(2 * time.Minute),
		},
		{
			LinkID:      otherLink.ID,
			Code:        otherLink.Code,
			Status:      http.StatusFound,
			IP:          "203.0.113.10",
			CountryCode: "JP",
			UserAgent:   "Mozilla/5.0 Chrome_Test",
			Referer:     "https://example.com/100%real",
			CreatedAt:   base.Add(3 * time.Minute),
		},
		{
			LinkID:      otherLink.ID,
			Code:        otherLink.Code,
			Status:      http.StatusForbidden,
			IP:          "192.0.2.5",
			CountryCode: "DE",
			UserAgent:   "curl/8.0",
			Referer:     "https://denied.example/",
			CreatedAt:   base.Add(4 * time.Minute),
		},
	}
	if err := db.Create(&logs).Error; err != nil {
		t.Fatalf("create access logs: %v", err)
	}

	testCases := []struct {
		name      string
		user      model.User
		params    url.Values
		wantTotal int64
	}{
		{name: "admin filters by code", user: admin, params: url.Values{"code": {"alpha"}}, wantTotal: 3},
		{name: "owner filters by code", user: owner, params: url.Values{"code": {"alpha"}}, wantTotal: 3},
		{name: "member scope excludes other code", user: owner, params: url.Values{"code": {"beta"}}, wantTotal: 0},
		{name: "admin filters other code", user: admin, params: url.Values{"code": {"beta"}}, wantTotal: 2},
		{name: "code filter is case sensitive", user: admin, params: url.Values{"code": {"ALPHA"}}, wantTotal: 0},
		{name: "status filter", user: admin, params: url.Values{"status": {"403"}}, wantTotal: 2},
		{name: "member status filter", user: owner, params: url.Values{"status": {"403"}}, wantTotal: 1},
		{name: "ip substring filter", user: admin, params: url.Values{"ip": {"203.0.113"}}, wantTotal: 3},
		{name: "member ip substring filter", user: owner, params: url.Values{"ip": {"203.0.113"}}, wantTotal: 2},
		{name: "country code is normalized", user: admin, params: url.Values{"country_code": {"jp"}}, wantTotal: 3},
		{name: "member country code filter", user: owner, params: url.Values{"country_code": {"jp"}}, wantTotal: 2},
		{name: "user agent substring is case insensitive", user: admin, params: url.Values{"user_agent": {"chrome_test"}}, wantTotal: 2},
		{name: "member user agent filter", user: owner, params: url.Values{"user_agent": {"chrome_test"}}, wantTotal: 1},
		{name: "referer filter", user: admin, params: url.Values{"referer": {"100%real"}}, wantTotal: 2},
		{
			name:      "inclusive time range",
			user:      admin,
			params:    url.Values{"start_time": {base.Add(time.Minute).UTC().Format(time.RFC3339)}, "end_time": {base.Add(3 * time.Minute).UTC().Format(time.RFC3339)}},
			wantTotal: 3,
		},
		{
			name:      "member time range",
			user:      owner,
			params:    url.Values{"start_time": {base.Add(time.Minute).UTC().Format(time.RFC3339)}, "end_time": {base.Add(3 * time.Minute).UTC().Format(time.RFC3339)}},
			wantTotal: 2,
		},
		{
			name:      "start time only",
			user:      admin,
			params:    url.Values{"start_time": {base.Add(3 * time.Minute).UTC().Format(time.RFC3339)}},
			wantTotal: 2,
		},
		{
			name:      "end time only",
			user:      admin,
			params:    url.Values{"end_time": {base.Add(90 * time.Second).UTC().Format(time.RFC3339)}},
			wantTotal: 2,
		},
		{
			name: "combined filters",
			user: owner,
			params: url.Values{
				"code":         {"alpha"},
				"status":       {"302"},
				"ip":           {"203.0.113.10"},
				"country_code": {"jp"},
				"user_agent":   {"mozilla"},
				"referer":      {"example.com"},
				"start_time":   {base.UTC().Format(time.RFC3339)},
				"end_time":     {base.Add(30 * time.Second).UTC().Format(time.RFC3339)},
			},
			wantTotal: 1,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			response := fetchAccessLogs(t, server, testCase.user, testCase.params)
			if response.Total != testCase.wantTotal || int64(len(response.Items)) != testCase.wantTotal {
				t.Fatalf("expected %d logs, got total=%d items=%d", testCase.wantTotal, response.Total, len(response.Items))
			}
			for index := 1; index < len(response.Items); index++ {
				if response.Items[index-1].ID <= response.Items[index].ID {
					t.Fatalf("filtered access logs are not ordered by id descending: %+v", response.Items)
				}
			}
		})
	}

	combined := fetchAccessLogs(t, server, owner, testCases[len(testCases)-1].params)
	if len(combined.Items) != 1 || combined.Items[0].ID != logs[0].ID {
		t.Fatalf("unexpected combined filter result: %+v", combined.Items)
	}
}

func TestAccessLogsEscapesLikeWildcards(t *testing.T) {
	server := newTestServer(t)
	db := server.store.DB
	admin := createTestUser(t, db, "admin", "admin")
	link := createTestLink(t, db, "wild", admin.ID)
	logs := []model.AccessLog{
		{LinkID: link.ID, Code: link.Code, Status: http.StatusFound, Referer: `https://example.com/percent%literal`},
		{LinkID: link.ID, Code: link.Code, Status: http.StatusFound, Referer: `https://example.com/percentXliteral`},
		{LinkID: link.ID, Code: link.Code, Status: http.StatusFound, Referer: `https://example.com/under_score`},
		{LinkID: link.ID, Code: link.Code, Status: http.StatusFound, Referer: `https://example.com/underXscore`},
		{LinkID: link.ID, Code: link.Code, Status: http.StatusFound, Referer: `https://example.com/back\slash`},
		{LinkID: link.ID, Code: link.Code, Status: http.StatusFound, Referer: `https://example.com/backslash`},
	}
	if err := db.Create(&logs).Error; err != nil {
		t.Fatalf("create access logs: %v", err)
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
			response := fetchAccessLogs(t, server, admin, url.Values{"referer": {testCase.value}})
			if response.Total != 1 || len(response.Items) != 1 || response.Items[0].ID != testCase.wantID {
				t.Fatalf("expected only log %d, got %+v", testCase.wantID, response.Items)
			}
		})
	}
}

func TestAccessLogsFilterPagination(t *testing.T) {
	server := newTestServer(t)
	db := server.store.DB
	admin := createTestUser(t, db, "admin", "admin")
	owner := createTestUser(t, db, "owner", "member")
	other := createTestUser(t, db, "other", "member")
	ownerLink := createTestLink(t, db, "ownerlink", owner.ID)
	otherLink := createTestLink(t, db, "otherlink", other.ID)

	logs := make([]model.AccessLog, 0, 25)
	for index := 0; index < 12; index++ {
		logs = append(logs, model.AccessLog{LinkID: ownerLink.ID, Code: ownerLink.Code, Status: http.StatusFound, IP: fmt.Sprintf("10.0.0.%d", index+1)})
	}
	for index := 0; index < 8; index++ {
		logs = append(logs, model.AccessLog{LinkID: ownerLink.ID, Code: ownerLink.Code, Status: http.StatusForbidden, IP: fmt.Sprintf("10.0.1.%d", index+1)})
	}
	for index := 0; index < 5; index++ {
		logs = append(logs, model.AccessLog{LinkID: otherLink.ID, Code: otherLink.Code, Status: http.StatusFound, IP: fmt.Sprintf("10.0.2.%d", index+1)})
	}
	if err := db.Create(&logs).Error; err != nil {
		t.Fatalf("create access logs: %v", err)
	}

	secondPage := fetchAccessLogs(t, server, owner, url.Values{"status": {"302"}, "page": {"2"}, "page_size": {"5"}})
	if secondPage.Total != 12 || secondPage.Page != 2 || secondPage.PageSize != 5 || len(secondPage.Items) != 5 {
		t.Fatalf("unexpected filtered pagination metadata: %+v", secondPage)
	}
	for index, item := range secondPage.Items {
		if item.Code != ownerLink.Code || item.Status != http.StatusFound {
			t.Fatalf("unexpected filtered page item: %+v", item)
		}
		if index > 0 && secondPage.Items[index-1].ID <= item.ID {
			t.Fatalf("filtered logs are not ordered by id descending: %+v", secondPage.Items)
		}
	}

	lastPage := fetchAccessLogs(t, server, owner, url.Values{"status": {"302"}, "page": {"99"}, "page_size": {"5"}})
	if lastPage.Page != 3 || lastPage.Total != 12 || len(lastPage.Items) != 2 {
		t.Fatalf("expected filtered out-of-range page to clamp to last page: %+v", lastPage)
	}

	adminPage := fetchAccessLogs(t, server, admin, url.Values{"status": {"302"}, "page_size": {"100"}})
	if adminPage.Total != 17 || len(adminPage.Items) != 17 {
		t.Fatalf("unexpected admin filtered total: %+v", adminPage)
	}
}

func TestAccessLogsRejectsInvalidFilters(t *testing.T) {
	server := newTestServer(t)
	admin := createTestUser(t, server.store.DB, "admin", "admin")
	start := time.Now().Add(-time.Hour).UTC().Format(time.RFC3339)
	end := time.Now().UTC().Format(time.RFC3339)

	for _, testCase := range []struct {
		name   string
		params url.Values
	}{
		{name: "short code", params: url.Values{"code": {"a"}}},
		{name: "invalid code characters", params: url.Values{"code": {"bad code"}}},
		{name: "empty code", params: url.Values{"code": {""}}},
		{name: "blank code", params: url.Values{"code": {"   "}}},
		{name: "duplicate code", params: url.Values{"code": {"alpha", "beta"}}},
		{name: "non numeric status", params: url.Values{"status": {"abc"}}},
		{name: "status below range", params: url.Values{"status": {"99"}}},
		{name: "status above range", params: url.Values{"status": {"600"}}},
		{name: "empty status", params: url.Values{"status": {""}}},
		{name: "duplicate status", params: url.Values{"status": {"302", "403"}}},
		{name: "long ip", params: url.Values{"ip": {strings.Repeat("1", maxAccessLogIPFilterLength+1)}}},
		{name: "empty ip", params: url.Values{"ip": {""}}},
		{name: "long country code", params: url.Values{"country_code": {"CHN"}}},
		{name: "non letter country code", params: url.Values{"country_code": {"C1"}}},
		{name: "empty country code", params: url.Values{"country_code": {""}}},
		{name: "long user agent", params: url.Values{"user_agent": {strings.Repeat("a", maxAccessLogUserAgentFilterLength+1)}}},
		{name: "long referer", params: url.Values{"referer": {strings.Repeat("a", maxAccessLogRefererFilterLength+1)}}},
		{name: "invalid start time", params: url.Values{"start_time": {"yesterday"}}},
		{name: "invalid end time", params: url.Values{"end_time": {"2026-13-01T00:00:00Z"}}},
		{name: "empty start time", params: url.Values{"start_time": {""}}},
		{name: "start after end", params: url.Values{"start_time": {end}, "end_time": {start}}},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			recorder := serveHandler(t, server.accessLogs, authorizedRequest(admin, accessLogsTarget(testCase.params)))
			if recorder.Code != http.StatusBadRequest {
				t.Fatalf("expected 400, got %d: %s", recorder.Code, recorder.Body.String())
			}
		})
	}
}

func fetchAccessLogs(t *testing.T, server *Server, user model.User, params url.Values) paginatedLogResponse[model.AccessLog] {
	t.Helper()
	recorder := serveHandler(t, server.accessLogs, authorizedRequest(user, accessLogsTarget(params)))
	if recorder.Code != http.StatusOK {
		t.Fatalf("unexpected status %d: %s", recorder.Code, recorder.Body.String())
	}
	return decodeResponse[paginatedLogResponse[model.AccessLog]](t, recorder)
}

func accessLogsTarget(params url.Values) string {
	if len(params) == 0 {
		return "/api/access-logs"
	}
	return "/api/access-logs?" + params.Encode()
}
