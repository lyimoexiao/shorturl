package httpapi

import (
	"net/http/httptest"
	"testing"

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
	link := model.Link{RulesJSON: marshalString([]model.Rule{
		{Type: "ua", Mode: "allow", Pattern: "GoodBrowser", Priority: 10},
		{Type: "ref", Mode: "allow", Pattern: "trusted.example", Priority: 10},
		{Type: "geo", CountryCode: "US", TargetURL: "https://us.example.com", Priority: 20},
		{Type: "geo", CountryCode: "US", TargetURL: "https://lower.example.com", Priority: 5},
	})}
	request := httptest.NewRequest("GET", "/demo", nil)
	request.Header.Set("User-Agent", "GoodBrowser/1.0")
	request.Header.Set("Referer", "https://trusted.example/page")
	override, allowed := evaluateRules(link, request, "US")
	if !allowed || override != "https://us.example.com" {
		t.Fatalf("unexpected rule result: allowed=%v override=%q", allowed, override)
	}

	request.Header.Set("User-Agent", "OtherBrowser")
	if _, allowed := evaluateRules(link, request, "US"); allowed {
		t.Fatal("expected UA allow list to reject unmatched agent")
	}
}
