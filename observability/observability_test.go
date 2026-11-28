package observability

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/beego/beego/v2/core/logs"
	beego "github.com/beego/beego/v2/server/web"
	beecontext "github.com/beego/beego/v2/server/web/context"
	trace "github.com/msys/go-common/trace"
)

func TestPinnedModule(t *testing.T) {
	files := map[string]string{
		"go.mod":              "e10300ac64833c11c7ae4a8c82af65d44f3c5dfd2cf36d9e430b4c15de4d5908",
		"trace/trace.go":      "f0b64d94455e6987b27c5128c297faa3d348881738c156b4d3668e417c19035b",
		"trace/trace_test.go": "240d88110b538ee6ab755b580c8dad18a96086bfb6ba4977c21d58a2cfeb2433",
	}
	for name, want := range files {
		b, err := os.ReadFile(filepath.Join("..", "go-common", name))
		if err != nil {
			t.Fatal(err)
		}
		got := sha256.Sum256(b)
		if hex.EncodeToString(got[:]) != want {
			t.Errorf("pinned file changed: %s", name)
		}
	}
}

func capture(t *testing.T, handler http.Handler, r *http.Request) (*httptest.ResponseRecorder, []map[string]any, string) {
	t.Helper()
	var out bytes.Buffer
	ConfigureOutput(&out)
	w := httptest.NewRecorder()
	Middleware(handler).ServeHTTP(w, r)
	var lines []map[string]any
	for _, line := range bytes.Split(bytes.TrimSpace(out.Bytes()), []byte("\n")) {
		var obj map[string]any
		if err := json.Unmarshal(line, &obj); err != nil {
			t.Fatalf("non JSON log: %v", err)
		}
		lines = append(lines, obj)
	}
	count := 0
	for _, line := range lines {
		if line["msg"] == "http_request" {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("access count=%d log=%s", count, out.String())
	}
	return w, lines, out.String()
}
func request(method, path string) *http.Request { return httptest.NewRequest(method, path, nil) }
func TestHeaderValidationAndResponses(t *testing.T) {
	tests := []struct {
		name, req, tr, session string
		valid                  bool
	}{
		{"valid", "request_123", "trace_123", "session_123", true},
		{"missing", "", "", "", false},
		{"too short", "bad", "short", "tiny", false},
		{"too long", strings.Repeat("a", 65), strings.Repeat("b", 65), strings.Repeat("c", 65), false},
		{"injection", "bad\r\nInjected: token", "trace spaces", "bad/session", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := request("GET", "/private?password=secret")
			r.Header.Set(trace.HeaderRequestID, tt.req)
			r.Header.Set(trace.HeaderTraceID, tt.tr)
			r.Header.Set(trace.HeaderSessionID, tt.session)
			var observed trace.IDs
			w, _, logs := capture(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				observed = trace.FromContext(r.Context())
				w.WriteHeader(204)
			}), r)
			if !trace.IsValidID(observed.RequestID) || !trace.IsValidID(observed.TraceID) {
				t.Fatal("invalid resolved IDs")
			}
			if tt.valid && (observed.RequestID != tt.req || observed.TraceID != tt.tr || observed.SessionID != tt.session) {
				t.Fatal(observed)
			}
			if !tt.valid && (observed.TraceID != observed.RequestID || observed.SessionID != "") {
				t.Fatal(observed)
			}
			if w.Header().Get(trace.HeaderRequestID) != observed.RequestID || w.Header().Get(trace.HeaderTraceID) != observed.TraceID {
				t.Fatal("response headers")
			}
			if strings.Contains(logs, "secret") || strings.Contains(logs, "Injected") || strings.Contains(logs, "/private") {
				t.Fatal("sensitive request data logged")
			}
		})
	}
	r := request("GET", "/")
	r.Header.Add(trace.HeaderRequestID, "request_123")
	r.Header.Add(trace.HeaderRequestID, "request_456")
	w, _, _ := capture(t, http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}), r)
	if w.Header().Get(trace.HeaderRequestID) == "request_123" {
		t.Fatal("accepted ambiguous header")
	}
}
func TestPanicAndLegacyBody(t *testing.T) {
	for _, mode := range []string{"dev", "prod"} {
		t.Run(mode, func(t *testing.T) {
			r := request("GET", "/?token=private")
			r.Header.Set(trace.HeaderRequestID, "request_123")
			w, lines, raw := capture(t, http.HandlerFunc(func(http.ResponseWriter, *http.Request) { panic("password secret") }), r)
			if w.Code != 500 || w.Header().Get(trace.HeaderRequestID) != "request_123" || w.Header().Get(trace.HeaderTraceID) != "request_123" {
				t.Fatal(w.Code, w.Header())
			}
			var body trace.ErrorBody
			if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil || body.Error.Code != "internal_error" || body.Error.RequestID != "request_123" {
				t.Fatal(w.Body.String())
			}
			if strings.Contains(w.Body.String(), "stack") || strings.Contains(raw, "password secret") || len(lines) != 2 {
				t.Fatal(w.Body.String(), raw)
			}
		})
	}
	w, _, _ := capture(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		SetBusinessResult(r.Context(), "400", "error")
		w.WriteHeader(200)
		fmt.Fprint(w, `{"statusCode":"400","statusMessage":"legacy"}`)
	}), request("GET", "/"))
	if w.Body.String() != `{"statusCode":"400","statusMessage":"legacy"}` {
		t.Fatal(w.Body.String())
	}
	w, _, raw := capture(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(202)
		fmt.Fprint(w, "started")
		panic("private panic")
	}), request("GET", "/"))
	if w.Code != 202 || w.Body.String() != "started" || !strings.Contains(raw, `"outcome":"panic"`) {
		t.Fatal(w.Code, w.Body.String(), raw)
	}
}
func TestForwardAndContexts(t *testing.T) {
	ids := trace.IDs{RequestID: "request_123", TraceID: "trace_123", SessionID: "session_123"}
	ctx := trace.WithIDs(context.Background(), ids)
	t.Setenv("INTERNAL_TRACE_HOSTS", "internal.example")
	for _, tt := range []struct {
		host    string
		allowed bool
	}{{"internal.example", true}, {"other.example", false}, {"internal.example.evil", false}} {
		req := request("GET", "https://"+tt.host+"/path")
		req.Header.Set(trace.HeaderRequestID, "spoofed_id")
		ForwardHeaders(req, ctx)
		if tt.allowed && (req.Header.Get(trace.HeaderRequestID) != ids.RequestID || req.Header.Get(trace.HeaderTraceID) != ids.TraceID || req.Header.Get(trace.HeaderSessionID) != ids.SessionID) {
			t.Fatal(req.Header)
		}
		if !tt.allowed && len(req.Header) != 0 {
			t.Fatal(req.Header)
		}
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	read, done := ReadContext(cancelled)
	defer done()
	if read.Err() == nil {
		t.Fatal("read did not inherit cancellation")
	}
	write, done2 := WriteContext(cancelled)
	defer done2()
	if write.Err() != nil || trace.FromContext(write) != ids {
		t.Fatal("write must detach and retain IDs")
	}
	if deadline, ok := write.Deadline(); !ok || time.Until(deadline) > DBTimeout {
		t.Fatal("missing bounded write timeout")
	}
}
func TestBeegoLifecycle(t *testing.T) {
	Configure()
	beego.InsertFilter("/*", beego.BeforeRouter, BeforeRouter)
	beego.InsertFilter("/early", beego.BeforeRouter, func(c *beecontext.Context) { c.Output.SetStatus(403); _ = c.Output.Body([]byte("early")) })
	beego.Handler("/panic", http.HandlerFunc(func(http.ResponseWriter, *http.Request) { panic("secret") }))
	beego.Handler("/stop", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204); panic(beego.ErrAbort) }))
	beego.Handler("/safe/:id", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte("ok")) }))
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "asset.txt"), []byte("static"), 0600); err != nil {
		t.Fatal(err)
	}
	beego.BConfig.WebConfig.StaticDir["/asset"] = dir
	beego.BeeApp.Handlers.Init()
	old := beego.BConfig.RunMode
	defer func() { beego.BConfig.RunMode = old }()
	for _, mode := range []string{"dev", "prod"} {
		beego.BConfig.RunMode = mode
		for _, tt := range []struct {
			method, path string
			status       int
			route        string
		}{{"GET", "/not-found?token=hidden", 404, "unmatched"}, {"OPTIONS", "/nothing", 404, "unmatched"}, {"GET", "/asset/asset.txt", 200, "unmatched"}, {"GET", "/early", 403, "unmatched"}, {"GET", "/panic", 500, "/panic"}, {"GET", "/stop", 204, "/stop"}, {"GET", "/safe/private-account?x=secret", 200, "/safe/:id"}} {
			t.Run(mode+tt.method+tt.path, func(t *testing.T) {
				w, lines, raw := capture(t, beego.BeeApp.Handlers, request(tt.method, tt.path))
				if w.Code != tt.status {
					t.Fatalf("status got %d want %d body=%s", w.Code, tt.status, w.Body.String())
				}
				if w.Header().Get(trace.HeaderRequestID) == "" || w.Header().Get(trace.HeaderTraceID) == "" {
					t.Fatal("missing IDs")
				}
				a := lines[len(lines)-1]
				if a["route"] != tt.route {
					t.Fatalf("route=%v want=%s", a["route"], tt.route)
				}
				if strings.Contains(raw, "private-account") || strings.Contains(raw, "secret") || strings.Contains(raw, "hidden") {
					t.Fatal(raw)
				}
				if tt.path == "/panic" && (strings.Contains(w.Body.String(), "stack") || strings.Contains(w.Body.String(), "secret")) {
					t.Fatal(w.Body.String())
				}
			})
		}
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestTransportChecksEveryHop(t *testing.T) {
	t.Setenv("INTERNAL_TRACE_HOSTS", "internal.example")
	ids := trace.IDs{RequestID: "request_123", TraceID: "trace_123", SessionID: "session_123"}
	var calls int
	client := http.Client{Transport: TraceTransport{Base: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		calls++
		if calls == 1 {
			if r.Header.Get(trace.HeaderRequestID) != ids.RequestID {
				t.Fatal("missing internal ID")
			}
			return &http.Response{StatusCode: 302, Header: http.Header{"Location": []string{"https://external.example/"}}, Body: http.NoBody, Request: r}, nil
		}
		if r.Header.Get(trace.HeaderRequestID) != "" || r.Header.Get(trace.HeaderTraceID) != "" || r.Header.Get(trace.HeaderSessionID) != "" {
			t.Fatal("IDs sent to external redirect")
		}
		return &http.Response{StatusCode: 200, Header: make(http.Header), Body: http.NoBody, Request: r}, nil
	})}}
	req := request("GET", "https://internal.example/").WithContext(trace.WithIDs(context.Background(), ids))
	req.RequestURI = ""
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if calls != 2 {
		t.Fatal(calls)
	}
}

func TestErrorAndSensitiveData(t *testing.T) {
	r := httptest.NewRequest("POST", "/fake-account-number?pin=query-secret", strings.NewReader("body-secret"))
	r.Header.Set("Authorization", "Bearer auth-secret")
	r.Header.Set("Cookie", "session=cookie-secret")
	w, _, raw := capture(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		RespondError(w, r.Context(), 400, "new_error", "safe message")
	}), r)
	if w.Code != 400 || w.Header().Get(trace.HeaderRequestID) == "" || w.Header().Get(trace.HeaderTraceID) == "" {
		t.Fatal(w.Code, w.Header())
	}
	var body trace.ErrorBody
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil || body.Error.RequestID != w.Header().Get(trace.HeaderRequestID) || body.Error.Code != "new_error" {
		t.Fatal(w.Body.String())
	}
	for _, sensitive := range []string{"query-secret", "body-secret", "auth-secret", "cookie-secret", "fake-account-number"} {
		if strings.Contains(raw, sensitive) {
			t.Fatalf("leaked %s", sensitive)
		}
	}
}

func TestAccessIgnoresApplicationLogLevel(t *testing.T) {
	var out bytes.Buffer
	ConfigureOutput(&out)
	slog.SetDefault(slog.New(slog.NewJSONHandler(&out, &slog.HandlerOptions{Level: slog.LevelError})))
	Middleware(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})).ServeHTTP(httptest.NewRecorder(), request("GET", "/"))
	var record map[string]any
	if err := json.Unmarshal(bytes.TrimSpace(out.Bytes()), &record); err != nil {
		t.Fatal(err)
	}
	if record["msg"] != "http_request" || record["level"] != "INFO" {
		t.Fatal(out.String())
	}
}

func TestBeegoAdapterDiscardsMessages(t *testing.T) {
	Configure()
	var out bytes.Buffer
	ConfigureOutput(&out)
	logs.Error("customer body password secret %s", "token-value")
	text := out.String()
	if strings.Contains(text, "secret") || strings.Contains(text, "token-value") {
		t.Fatal(text)
	}
	var line map[string]any
	if err := json.Unmarshal(bytes.TrimSpace(out.Bytes()), &line); err != nil {
		t.Fatal(err, text)
	}
	if line["msg"] != "beego_log" || line["service"] != Service || line["level"] != "ERROR" {
		t.Fatal(text)
	}
}
