package engine

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
)

func TestHTTPHeader_Malformed_IsNotEchoed(t *testing.T) {
	value := "Bearer super-secret-token"
	err := addHTTPHeader(make(http.Header), "malformed "+value)
	if err == nil || strings.Contains(err.Error(), value) {
		t.Fatalf("err = %v", err)
	}
}

func builtinSession(t *testing.T) *Session {
	t.Helper()
	var stdout, stderr bytes.Buffer
	return newLineSession(t.TempDir(), &stdout, &stderr)
}

func serve(t *testing.T, handler http.HandlerFunc) string {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	return server.URL
}

func serveBody(t *testing.T, body string) string {
	t.Helper()
	return serve(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, body)
	})
}

func TestHTTP_JSONObject_KeepsMemberOrder(t *testing.T) {
	url := serveBody(t, `{"q":1,"b":2,"z":{"y":3,"a":4},"m":5,"c":6,"k":7,"d":8,"x":9,"e":10}`)
	run := runLine(t.TempDir(), "http get "+url)
	if run.err != nil {
		t.Fatal(run.err)
	}
	want := []string{"q", "b", "z.y", "z.a", "m", "c", "k", "d", "x", "e"}
	if got := tableColumnNames(run.table); !reflect.DeepEqual(got, want) {
		t.Fatalf("columns = %q, want %q", got, want)
	}
}

func TestHTTP_NonJSONResponse_ReturnsStatusAndBody(t *testing.T) {
	url := serve(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		w.WriteHeader(http.StatusTeapot)
		_, _ = io.WriteString(w, "{not json")
	})
	run := runLine(t.TempDir(), "http get "+url)
	if run.err != nil || run.table.RowCount() != 1 {
		t.Fatalf("table=%v err=%v", run.table, run.err)
	}
	for column, want := range map[string]string{"status": "418", "content_type": "text/plain", "body": "{not json"} {
		if got := columnStrings(run.table, column); !reflect.DeepEqual(got, []string{want}) {
			t.Errorf("%s = %q, want %q", column, got, want)
		}
	}
}

func TestHTTP_EmptyArrayResponse_ReturnsEmptyTable(t *testing.T) {
	run := runLine(t.TempDir(), "http get "+serveBody(t, "[]"))
	if run.err != nil || run.table == nil || run.table.RowCount() != 0 || len(run.table.Cols) != 0 {
		t.Fatalf("table=%v err=%v", run.table, run.err)
	}
}

func TestHTTP_ResponseAtAndOverMaxBytes_AcceptsOnlyTheLimit(t *testing.T) {
	url := serveBody(t, strings.Repeat("x", 100))
	if run := runLine(t.TempDir(), "http get "+url+" --raw --max-bytes 100"); run.code != 0 || len(run.stdout) != 100 {
		t.Fatalf("at the limit: code=%d len=%d message=%q", run.code, len(run.stdout), run.message())
	}
	run := runLine(t.TempDir(), "http get "+url+" --raw --max-bytes 99")
	if run.code != 1 || run.stdout != "" || !strings.Contains(run.message(), "exceeds --max-bytes") {
		t.Fatalf("over the limit: code=%d stdout=%q message=%q", run.code, run.stdout, run.message())
	}
}

func TestHTTP_ServerNeverAnswers_FailsAtTimeout(t *testing.T) {
	url := serve(t, func(_ http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
	})
	run := runLine(t.TempDir(), "http get "+url+" --timeout 50ms")
	if run.code != 1 || !strings.Contains(run.message(), "Client.Timeout") {
		t.Fatalf("code=%d message=%q", run.code, run.message())
	}
}

func TestHTTP_CancelledContext_Fails(t *testing.T) {
	url := serveBody(t, "{}")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	res := builtinSession(t).Exec(ctx, "http get "+url)
	if res.ExitCode == 0 {
		t.Fatalf("code=%d err=%v", res.ExitCode, res.Err)
	}
}

func TestHTTP_SecretNotAllowedInHeader_DoesNotPrintTheValue(t *testing.T) {
	s := builtinSession(t)
	s.storeSecret("TOKEN", "s3cr3t-value\nx")
	res := s.Exec(context.Background(), "http get "+serveBody(t, "{}")+" --secret TOKEN")
	if res.ExitCode == 0 || res.Err == nil {
		t.Fatalf("code=%d err=%v", res.ExitCode, res.Err)
	}
	if strings.Contains(res.Err.Error(), "s3cr3t-value") {
		t.Fatalf("error prints the secret: %v", res.Err)
	}
}
