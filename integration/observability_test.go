package integration

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"account_service/observability"
	_ "account_service/routers"
	beego "github.com/beego/beego/v2/server/web"
)

func TestLegacyQueryErrorUnchanged(t *testing.T) {
	observability.Configure()
	beego.InsertFilter("/*", beego.BeforeRouter, observability.BeforeRouter)
	beego.BeeApp.Handlers.Init()
	for _, path := range []string{"/v1/customer-accounts?query=invalid", "/v1/customer-account-anomalies?query=invalid"} {
		var logs bytes.Buffer
		observability.ConfigureOutput(&logs)
		r := httptest.NewRequest(http.MethodGet, path, nil)
		r.Header.Set("X-Request-Id", "request_123")
		w := httptest.NewRecorder()
		observability.Middleware(beego.BeeApp.Handlers).ServeHTTP(w, r)
		// The legacy endpoint serializes errors.New(...) as an empty JSON object.
		if w.Code != 200 || w.Body.String() != "{}" {
			t.Fatalf("%s: status=%d body=%q", path, w.Code, w.Body.String())
		}
		if w.Header().Get("X-Request-Id") != "request_123" || w.Header().Get("X-Trace-Id") != "request_123" {
			t.Fatal(w.Header())
		}
		var line map[string]any
		if err := json.Unmarshal(bytes.TrimSpace(logs.Bytes()), &line); err != nil {
			t.Fatal(err, logs.String())
		}
		if line["msg"] != "http_request" || line["outcome"] != "error" || strings.Contains(logs.String(), "invalid") {
			t.Fatal(logs.String())
		}
	}
}
