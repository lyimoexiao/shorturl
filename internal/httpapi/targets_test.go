package httpapi

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/lyimoexiao/shorturl/internal/geo"
	"github.com/lyimoexiao/shorturl/internal/model"
)

func TestPrepareProbeStatusCodes(t *testing.T) {
	codes, message := prepareProbeStatusCodes([]int{302, 200, 302, 404})
	if message != "" {
		t.Fatalf("unexpected validation error: %s", message)
	}
	if len(codes) != 3 || codes[0] != 200 || codes[1] != 302 || codes[2] != 404 {
		t.Fatalf("unexpected normalized codes: %#v", codes)
	}
	if _, message := prepareProbeStatusCodes([]int{99}); message == "" {
		t.Fatal("expected invalid probe status code to be rejected")
	}
}

func TestEvaluateRulesPriorityAndAllowLists(t *testing.T) {
	server := newTestServer(t)
	link := model.Link{RulesJSON: marshalString([]model.Rule{
		{Type: "ua", Mode: "allow", Pattern: "GoodBrowser", Priority: 10},
		{Type: "ref", Mode: "allow", Pattern: "trusted.example", Priority: 10},
		{Type: "geo", CountryCode: "US", TargetURL: "https://us.example.com", Priority: 20},
		{Type: "geo", CountryCode: "US", TargetURL: "https://lower.example.com", Priority: 5},
	})}
	request := httptest.NewRequest("GET", "/demo", nil)
	request.Header.Set("User-Agent", "GoodBrowser/1.0")
	request.Header.Set("Referer", "https://trusted.example/page")
	location := geo.Location{CountryCode: "US"}
	result, err := server.evaluateRules(context.Background(), link, request, location, "203.0.113.10")
	if err != nil || !result.Allowed || result.TargetURL != "https://us.example.com" {
		t.Fatalf("unexpected rule result: err=%v result=%+v", err, result)
	}

	request.Header.Set("User-Agent", "OtherBrowser")
	result, err = server.evaluateRules(context.Background(), link, request, location, "203.0.113.10")
	if err != nil {
		t.Fatalf("evaluate rules: %v", err)
	}
	if result.Allowed {
		t.Fatal("expected UA allow list to reject unmatched agent")
	}
}

func TestPrepareLinkRules(t *testing.T) {
	server := newTestServer(t)
	rules, message := server.prepareLinkRules([]model.Rule{
		{Type: "GEO", CountryCode: "cn", Mode: "deny", Pattern: "ignored", PluginID: "ignored", Priority: 5, TargetURL: "https://example.com/us"},
		{Type: "ua", Mode: "allow", Pattern: "GoodBrowser", Priority: 20},
		{Type: "ref", Mode: "deny", Pattern: "bad.example", Priority: 10},
	}, true)
	if message != "" {
		t.Fatalf("unexpected validation error: %s", message)
	}
	if len(rules) != 3 || rules[0].CountryCode != "CN" || rules[0].Mode != "" || rules[0].Pattern != "" || rules[0].PluginID != "" || rules[0].Config != nil {
		t.Fatalf("unexpected normalized rules: %#v", rules)
	}

	invalid := [][]model.Rule{
		{{Type: "geo", CountryCode: "CN", Priority: -1}},
		{{Type: "geo", CountryCode: "CN", Priority: 10000}},
		{{Type: "unknown", Priority: 1}},
		{{Type: "geo", Priority: 1}},
		{{Type: "ua", Pattern: "Chrome", Priority: 1}},
		{{Type: "ua", Mode: "block", Pattern: "Chrome", Priority: 1}},
		{{Type: "ua", Mode: "deny", Priority: 1}},
		{{Type: "ref", Mode: "deny", Pattern: " ", Priority: 1}},
		{{Type: "geo", CountryCode: "CN", TargetURL: "javascript:alert(1)"}},
	}
	for index, input := range invalid {
		if _, message := server.prepareLinkRules(input, true); message == "" {
			t.Fatalf("expected invalid rule case %d to be rejected", index)
		}
	}
	tooMany := make([]model.Rule, maxLinkRules+1)
	for index := range tooMany {
		tooMany[index] = model.Rule{Type: "geo", CountryCode: "CN"}
	}
	if _, message := server.prepareLinkRules(tooMany, true); message == "" {
		t.Fatal("expected too many rules to be rejected")
	}
	if _, message := server.prepareLinkRules([]model.Rule{{Type: "plugin", PluginID: "official.challenge"}}, true); message != "plugin service is unavailable" {
		t.Fatalf("expected unavailable plugin service error, got %q", message)
	}
}

func TestEvaluateRulesRejectsPluginWithoutService(t *testing.T) {
	server := newTestServer(t)
	link := model.Link{RulesJSON: marshalString([]model.Rule{{Type: "plugin", PluginID: "official.challenge", Priority: 10}})}
	request := httptest.NewRequest("GET", "/demo", nil)
	_, err := server.evaluateRules(context.Background(), link, request, geo.Location{}, "203.0.113.10")
	if err == nil || !strings.Contains(err.Error(), "plugin service") {
		t.Fatalf("expected plugin service error, got %v", err)
	}
}
