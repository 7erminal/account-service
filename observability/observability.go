// Package observability integrates the pinned gateway trace primitives with Beego.
package observability

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/beego/beego/v2/core/logs"
	beego "github.com/beego/beego/v2/server/web"
	beecontext "github.com/beego/beego/v2/server/web/context"
	trace "github.com/msys/go-common/trace"
)

const Service = "account_service"
const DBTimeout = 10 * time.Second

type requestState struct{ route, businessCode, outcome string }
type stateKey struct{}

var registerAdapter sync.Once
var accessLogger = slog.New(slog.NewJSONHandler(os.Stdout, nil))

// Configure installs JSON-only stdout logging and a privacy-preserving Beego adapter.
func Configure() {
	trace.Configure(os.Getenv("LOG_LEVEL"), "json")
	accessLogger = slog.New(slog.NewJSONHandler(os.Stdout, nil))
	registerAdapter.Do(func() { logs.Register("safe_slog", func() logs.Logger { return &beegoAdapter{} }) })
	_ = logs.GetBeeLogger().DelLogger(logs.AdapterConsole)
	_ = logs.SetLogger("safe_slog")
	logs.EnableFuncCallDepth(true)
	// Beego emits an extra dev request line when AccessLogs is false. Enable its
	// gate but filter every built-in access record, including static requests.
	beego.BConfig.Log.AccessLogs = true
	beego.BConfig.Log.EnableStaticLogs = false
	beego.DefaultAccessLogFilter = suppressAccess{}
	beego.BConfig.RecoverFunc = recoverBeego
}

type suppressAccess struct{}

func (suppressAccess) Filter(*beecontext.Context) bool { return true }

type beegoAdapter struct{}

func (*beegoAdapter) Init(string) error              { return nil }
func (*beegoAdapter) Destroy()                       {}
func (*beegoAdapter) Flush()                         {}
func (*beegoAdapter) SetFormatter(logs.LogFormatter) {}
func (*beegoAdapter) WriteMsg(m *logs.LogMsg) error {
	level := slog.LevelInfo
	switch {
	case m.Level <= logs.LevelError:
		level = slog.LevelError
	case m.Level == logs.LevelWarn:
		level = slog.LevelWarn
	case m.Level == logs.LevelDebug:
		level = slog.LevelDebug
	}
	trace.Logger(context.Background(), Service).Log(context.Background(), level, "beego_log", "file", filepath.Base(m.FilePath), "line", m.LineNumber)
	return nil
}

// Recover Beego's StopRun sentinel exactly as Beego does; all other panics reach the outer wrapper.
func recoverBeego(_ *beecontext.Context, _ *beego.Config) {
	if v := recover(); v != nil {
		if v != beego.ErrAbort {
			panic(v)
		}
	}
}

func idsFromHeaders(h http.Header) trace.IDs {
	// Multiple values are ambiguous and are discarded rather than trusting one.
	get := func(name string) string {
		v := h.Values(name)
		if len(v) != 1 {
			return ""
		}
		return trace.SanitizeHeader(name, v[0])
	}
	ids := trace.IDs{RequestID: get(trace.HeaderRequestID), TraceID: get(trace.HeaderTraceID), SessionID: get(trace.HeaderSessionID)}
	if ids.RequestID == "" {
		ids.RequestID = trace.NewID()
	}
	if ids.TraceID == "" {
		ids.TraceID = ids.RequestID
	}
	return ids
}

// BeforeRouter associates Beego's matched route template with the existing request state.
func BeforeRouter(c *beecontext.Context) {
	if s, ok := c.Request.Context().Value(stateKey{}).(*requestState); ok {
		if route, found := beego.BeeApp.Handlers.FindRouter(c); found {
			s.route = route.GetPattern()
		}
	}
	ids := trace.FromContext(c.Request.Context())
	c.Output.Header(trace.HeaderRequestID, ids.RequestID)
	c.Output.Header(trace.HeaderTraceID, ids.TraceID)
}

// SetBusinessResult records an explicit code/outcome without inspecting response bodies.
func SetBusinessResult(ctx context.Context, code, outcome string) {
	if s, ok := ctx.Value(stateKey{}).(*requestState); ok {
		s.businessCode, s.outcome = code, outcome
	}
}

func ReadContext(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(ctx, DBTimeout)
}
func WriteContext(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.WithoutCancel(ctx), DBTimeout)
}

// ForwardHeaders removes any pre-existing trace headers and forwards validated IDs only to allowed hosts.
func ForwardHeaders(req *http.Request, ctx context.Context) {
	allowlist := os.Getenv("INTERNAL_TRACE_HOSTS")
	if req.Header == nil {
		req.Header = make(http.Header)
	}
	h := req.Header
	h.Del(trace.HeaderRequestID)
	h.Del(trace.HeaderTraceID)
	h.Del(trace.HeaderSessionID)
	host := strings.ToLower(req.URL.Hostname())
	if host == "" {
		return
	}
	for _, allowed := range strings.Split(allowlist, ",") {
		if host == strings.ToLower(strings.TrimSpace(allowed)) && strings.TrimSpace(allowed) != "" {
			trace.ApplyToHeader(h, trace.FromContext(ctx))
			return
		}
	}
}

// TraceTransport applies the allowlist on every round trip, including redirects.
// Use it for future outbound HTTP clients instead of attaching headers once.
type TraceTransport struct{ Base http.RoundTripper }

func (t TraceTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	clone := req.Clone(req.Context())
	ForwardHeaders(clone, clone.Context())
	base := t.Base
	if base == nil {
		base = http.DefaultTransport
	}
	return base.RoundTrip(clone)
}

type recorder struct {
	http.ResponseWriter
	status, bytes int
}

func (w *recorder) WriteHeader(status int) {
	if w.status != 0 {
		return
	}
	w.status = status
	w.ResponseWriter.WriteHeader(status)
}
func (w *recorder) Write(p []byte) (int, error) {
	if w.status == 0 {
		w.WriteHeader(http.StatusOK)
	}
	n, err := w.ResponseWriter.Write(p)
	w.bytes += n
	return n, err
}
func (w *recorder) Unwrap() http.ResponseWriter { return w.ResponseWriter }

// RespondError is reserved for new standard error paths; legacy responses are untouched.
func RespondError(w http.ResponseWriter, ctx context.Context, status int, code, message string) {
	SetBusinessResult(ctx, code, "error")
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(trace.StandardError(code, message, trace.FromContext(ctx).RequestID))
}

// stack contains code locations only, never panic values or function arguments.
func stack() string {
	pcs := make([]uintptr, 64)
	n := runtime.Callers(3, pcs)
	frames := runtime.CallersFrames(pcs[:n])
	var b strings.Builder
	for {
		f, more := frames.Next()
		fmt.Fprintf(&b, "%s %s:%d\n", f.Function, filepath.Base(f.File), f.Line)
		if !more {
			break
		}
	}
	return b.String()
}

func Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		ids := idsFromHeaders(r.Header)
		s := &requestState{route: "unmatched"}
		ctx := context.WithValue(trace.WithIDs(r.Context(), ids), stateKey{}, s)
		r = r.WithContext(ctx)
		w.Header().Set(trace.HeaderRequestID, ids.RequestID)
		w.Header().Set(trace.HeaderTraceID, ids.TraceID)
		rec := &recorder{ResponseWriter: w}
		defer func() {
			if v := recover(); v != nil {
				if v != beego.ErrAbort {
					trace.Logger(ctx, Service).Error("panic recovered", "stack", stack())
					s.outcome = "panic"
					s.businessCode = "internal_error"
					if rec.status == 0 {
						RespondError(rec, ctx, http.StatusInternalServerError, "internal_error", "internal server error")
						s.outcome = "panic"
					}
				}
			}
			status := rec.status
			if status == 0 {
				status = http.StatusOK
			}
			method := r.Method
			switch method {
			case "GET", "HEAD", "POST", "PUT", "PATCH", "DELETE", "OPTIONS":
			default:
				method = "OTHER"
			}
			accessLogger.Info("http_request", "service", Service, "session_id", ids.SessionID, "trace_id", ids.TraceID, "request_id", ids.RequestID, "method", method, "route", s.route, "status", status, "duration_ms", time.Since(start).Milliseconds(), "bytes", rec.bytes, "business_code", s.businessCode, "outcome", s.outcome)
		}()
		next.ServeHTTP(rec, r)
	})
}

// ConfigureOutput is useful for tests; production uses stdout.
func ConfigureOutput(w io.Writer) {
	accessLogger = slog.New(slog.NewJSONHandler(w, nil))
	slog.SetDefault(slog.New(slog.NewJSONHandler(w, nil)))
}
