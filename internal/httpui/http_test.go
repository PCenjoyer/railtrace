package httpui_test

import (
	"encoding/csv"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"railtrace/internal/httpui"
	"railtrace/internal/journal"
	"railtrace/internal/lab"
)

const (
	batch = `{"label":"Card processor","events":[
		{"id":"s","payment":"p","kind":"settle","amount":950,"currency":"USD","at":3},
		{"id":"a","payment":"p","kind":"authorize","amount":950,"currency":"USD","at":1},
		{"id":"c","payment":"p","kind":"capture","amount":950,"currency":"USD","at":2}
	]}`
	statement = "id,payment,currency,amount,at\nb,p,USD,950,4\n"
)

func open(t *testing.T, path string) (http.Handler, *journal.Log) {
	t.Helper()
	log, err := journal.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := log.Close(); err != nil {
			t.Error(err)
		}
	})
	store, err := lab.New(log)
	if err != nil {
		t.Fatal(err)
	}
	return httpui.Handler(store, false), log
}

func request(t *testing.T, h http.Handler, method, path, media, body string, status int) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequest(method, "http://localhost:8080"+path, strings.NewReader(body))
	if media != "" {
		r.Header.Set("Content-Type", media)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != status {
		t.Fatalf("%s %s: expected %d, got %d: %.300s", method, path, status, w.Code, w.Body)
	}
	if status >= 400 {
		if message := decode[map[string]string](t, w)["error"]; message == "" {
			t.Fatal("missing API error message")
		}
	}
	return w
}

func decode[T any](t *testing.T, w *httptest.ResponseRecorder) T {
	t.Helper()
	if !strings.HasPrefix(w.Header().Get("Content-Type"), "application/json") {
		t.Fatal("expected JSON response")
	}
	var result T
	if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	return result
}

func TestPreviewCommitAndRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "data.rtj")
	h, log := open(t, path)
	preview := decode[lab.View](t, request(t, h, "POST", "/api/preview?rev=0", "application/json", batch, 200))
	if !preview.Preview || preview.Revision != 0 || len(preview.Recon.Rows) != 1 || preview.Recon.Rows[0].Delta != -950 {
		t.Fatalf("unexpected preview: %+v", preview)
	}
	empty := decode[lab.View](t, request(t, h, "GET", "/api/view", "", "", 200))
	if len(log.Records()) != 0 || empty.Revision != 0 || len(empty.Events) != 0 {
		t.Fatal("preview was persisted")
	}
	created := request(t, h, "POST", "/api/batches?rev=0", "application/json; charset=utf-8", batch, 201)
	if decode[map[string]int](t, created)["revision"] != 1 {
		t.Fatal("wrong committed revision")
	}
	for _, path := range []string{"/api/batches?rev=0", "/api/preview?rev=0"} {
		request(t, h, "POST", path, "text/csv", statement, 409)
	}
	corrected := decode[lab.View](t, request(t, h, "POST", "/api/preview?rev=1", "text/csv", statement, 200))
	if !corrected.Preview || len(log.Records()) != 1 || len(corrected.Recon.Rows) != 1 || corrected.Recon.Rows[0].Status != "matched" {
		t.Fatalf("unexpected bank preview: %+v", corrected)
	}
	request(t, h, "POST", "/api/batches?rev=1", "text/csv; charset=utf-8", statement, 201)
	if err := log.Close(); err != nil {
		t.Fatal(err)
	}
	h, _ = open(t, path)
	latest := decode[lab.View](t, request(t, h, "GET", "/api/view", "", "", 200))
	prior := decode[lab.View](t, request(t, h, "GET", "/api/view?rev=1", "", "", 200))
	if latest.Preview || latest.Revision != 2 || !reflect.DeepEqual(latest.Recon, corrected.Recon) ||
		prior.Preview || prior.Revision != 1 || !reflect.DeepEqual(prior.Recon, preview.Recon) {
		t.Fatal("persisted views differ from preview after reopening")
	}
}

func TestTraceAndCSVByRevision(t *testing.T) {
	h, _ := open(t, filepath.Join(t.TempDir(), "data.rtj"))
	request(t, h, "POST", "/api/batches?rev=0", "application/json", batch, 201)
	request(t, h, "POST", "/api/batches?rev=1", "text/csv", statement, 201)
	trace := decode[lab.Trace](t, request(t, h, "GET", "/api/trace?payment=p&currency=USD", "", "", 200))
	if len(trace.Steps) != 2 || trace.Steps[0].Delta != -950 || trace.Steps[1].Status != "matched" ||
		len(trace.Trials) != 4 || trace.Trials[3].ID != "b" || trace.Trials[3].Without.Status != "missing" {
		t.Fatalf("unexpected trace: %+v", trace)
	}
	for _, tc := range []struct{ rev, row string }{
		{"1", "p,USD,missing,950,0,-950,"},
		{"2", "p,USD,matched,950,950,0,b"},
	} {
		w := request(t, h, "GET", "/api/report.csv?rev="+tc.rev, "", "", 200)
		if !strings.HasPrefix(w.Header().Get("Content-Type"), "text/csv") ||
			w.Header().Get("Content-Disposition") != "attachment; filename=railtrace-r"+tc.rev+".csv" {
			t.Fatalf("unexpected export headers: %v", w.Header())
		}
		rows, err := csv.NewReader(w.Body).ReadAll()
		if err != nil || len(rows) != 2 || strings.Join(rows[1], ",") != tc.row {
			t.Fatalf("unexpected CSV: %v %v", rows, err)
		}
	}
}

func TestRussianReportIsOptIn(t *testing.T) {
	h, _ := open(t, filepath.Join(t.TempDir(), "data.rtj"))
	request(t, h, "POST", "/api/batches?rev=0", "application/json", batch, 201)
	request(t, h, "POST", "/api/batches?rev=1", "text/csv", statement, 201)
	ru := request(t, h, "GET", "/api/report.csv?lang=ru&rev=1", "", "", 200).Body.String()
	if !strings.HasPrefix(ru, "\uFEFFID платежа,Валюта,Статус,") || !strings.HasSuffix(ru, "\np,USD,Нет в выписке,950,0,-950,\n") {
		t.Fatalf("unexpected Russian export: %q", ru)
	}
	const want = "payment,currency,status,expected,actual,delta,lines\np,USD,missing,950,0,-950,\n"
	for _, suffix := range []string{"", "&lang=en", "&lang=unknown"} {
		got := request(t, h, "GET", "/api/report.csv?rev=1"+suffix, "", "", 200).Body.String()
		if got != want {
			t.Errorf("unexpected export for %q: %q", suffix, got)
		}
	}
}

func TestInvalidRequestsNeverAppend(t *testing.T) {
	h, log := open(t, filepath.Join(t.TempDir(), "data.rtj"))
	for _, path := range []string{
		"/api/view?rev=x", "/api/view?rev=-1", "/api/report.csv?rev=1",
		"/api/trace?payment=p&currency=XXX", "/api/trace?payment=unknown&currency=USD",
	} {
		request(t, h, "GET", path, "", "", 400)
	}
	padding := strings.Repeat(" ", 4<<20)
	for _, tc := range []struct {
		path, media, body string
		status            int
	}{
		{"/api/batches", "application/json", batch, 400},
		{"/api/preview?rev=-1", "application/json", batch, 400},
		{"/api/batches?rev=0", "text/plain", batch, 415},
		{"/api/batches?rev=0", "application/json", batch + "{}", 400},
		{"/api/batches?rev=0", "application/json", `{"label":"bad"}`, 400},
		{"/api/batches?rev=0", "application/json", strings.Replace(batch, "950", "0", 1), 400},
		{"/api/batches?rev=0", "text/csv", statement + "x,p,USD,1.50,5\n", 400},
		{"/api/preview?rev=0", "application/json", padding + batch, 413},
		{"/api/batches?rev=0", "application/json", batch + padding, 413},
		{"/api/batches?rev=0", "text/csv", padding + statement, 413},
	} {
		request(t, h, "POST", tc.path, tc.media, tc.body, tc.status)
	}
	if len(log.Records()) != 0 {
		t.Fatal("invalid request reached the journal")
	}
	if err := log.Close(); err != nil {
		t.Fatal(err)
	}
	request(t, h, "POST", "/api/batches?rev=0", "application/json", batch, 500)
}

func TestLocalWorkbench(t *testing.T) {
	h, log := open(t, filepath.Join(t.TempDir(), "data.rtj"))
	index := request(t, h, "GET", "/", "", "", 200)
	if !strings.Contains(index.Body.String(), "Railtrace") ||
		!strings.Contains(index.Header().Get("Content-Security-Policy"), "frame-ancestors 'none'") ||
		index.Header().Get("X-Content-Type-Options") != "nosniff" || index.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("missing application shell or response protections")
	}
	if mark := request(t, h, "GET", "/mark.svg", "", "", 200); !strings.Contains(mark.Body.String(), "<svg") {
		t.Fatal("missing embedded logo")
	}
	for _, host := range []string{"localhost", "127.0.0.1:8080", "[::1]:8080", "unrelated.invalid", "192.0.2.1"} {
		r := httptest.NewRequest("GET", "http://"+host+"/healthz", nil)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if host == "unrelated.invalid" || host == "192.0.2.1" {
			if w.Code != 403 {
				t.Errorf("nonlocal host %q received %d", host, w.Code)
			}
		} else if w.Code != 200 || !strings.Contains(w.Body.String(), `"temporary":false`) {
			t.Errorf("unexpected health response for %q: %d %v", host, w.Code, w.Body)
		}
	}
	r := httptest.NewRequest("POST", "http://localhost/api/batches?rev=0", strings.NewReader(batch))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Sec-Fetch-Site", "cross-site")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 403 || len(log.Records()) != 0 {
		t.Fatal("cross-site submission was not refused")
	}
}
