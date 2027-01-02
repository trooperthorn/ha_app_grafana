package plugin

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/grafana/grafana-plugin-sdk-go/backend"
)

func testServer(t *testing.T) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/dashboard/stats/get" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"status": "ok",
			"response": {
				"stats": {"totalQueries": 42},
				"mainChartData": {
					"labels": ["00:00", "01:00"],
					"datasets": [{"label": "Total Queries", "data": [10, 32]}]
				},
				"topClients": [{"name": "192.168.1.5", "hits": 20}],
				"topDomains": [{"name": "example.com", "hits": 15}],
				"topBlockedDomains": [{"name": "ads.example", "hits": 5}]
			}
		}`))
	}))
}

func TestQueryData(t *testing.T) {
	srv := testServer(t)
	defer srv.Close()

	ds := Datasource{client: newTechnitiumClient(srv.URL, "test-token")}

	qJSON, err := json.Marshal(queryModel{StatType: "LastDay", Series: "volume"})
	if err != nil {
		t.Fatal(err)
	}

	resp, err := ds.QueryData(
		context.Background(),
		&backend.QueryDataRequest{
			Queries: []backend.DataQuery{
				{RefID: "A", JSON: qJSON},
			},
		},
	)
	if err != nil {
		t.Fatal(err)
	}

	if len(resp.Responses) != 1 {
		t.Fatal("QueryData must return a response")
	}
	if err := resp.Responses["A"].Error; err != nil {
		t.Fatalf("query A failed: %v", err)
	}
	if len(resp.Responses["A"].Frames) != 1 {
		t.Fatalf("expected 1 frame, got %d", len(resp.Responses["A"].Frames))
	}
}

func TestQueryDataTopClients(t *testing.T) {
	srv := testServer(t)
	defer srv.Close()

	ds := Datasource{client: newTechnitiumClient(srv.URL, "test-token")}

	qJSON, _ := json.Marshal(queryModel{StatType: "LastDay", Series: "topClients"})

	resp, err := ds.QueryData(
		context.Background(),
		&backend.QueryDataRequest{Queries: []backend.DataQuery{{RefID: "A", JSON: qJSON}}},
	)
	if err != nil {
		t.Fatal(err)
	}
	frame := resp.Responses["A"].Frames[0]
	if frame.Rows() != 1 {
		t.Fatalf("expected 1 row, got %d", frame.Rows())
	}
}

func queryLogsTestServer(t *testing.T) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/logs/query" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Query().Get("pageNumber") == "2" {
			_, _ = w.Write([]byte(`{"status":"ok","pageNumber":2,"totalPages":2,"totalEntries":1,"entries":[
				{"rowNumber":1,"timestamp":"2026-01-01T00:01:00Z","clientIpAddress":"192.168.1.6","protocol":"Udp","responseType":"Cached","rcode":"NoError","qname":"example.org","qtype":"A","qclass":"IN","answer":"93.184.216.34"}
			]}`))
			return
		}
		_, _ = w.Write([]byte(`{"status":"ok","pageNumber":1,"totalPages":2,"totalEntries":1,"entries":[
			{"rowNumber":1,"timestamp":"2026-01-01T00:00:00Z","clientIpAddress":"192.168.1.5","protocol":"Udp","responseType":"Recursive","rcode":"NoError","qname":"example.com","qtype":"A","qclass":"IN","answer":"93.184.216.34"}
		]}`))
	}))
}

func TestQueryDataQueryLogs(t *testing.T) {
	srv := queryLogsTestServer(t)
	defer srv.Close()

	ds := Datasource{client: newTechnitiumClient(srv.URL, "test-token")}

	qJSON, _ := json.Marshal(queryModel{Series: "queryLogs"})

	resp, err := ds.QueryData(
		context.Background(),
		&backend.QueryDataRequest{Queries: []backend.DataQuery{{RefID: "A", JSON: qJSON}}},
	)
	if err != nil {
		t.Fatal(err)
	}
	if err := resp.Responses["A"].Error; err != nil {
		t.Fatalf("query A failed: %v", err)
	}
	frame := resp.Responses["A"].Frames[0]
	if frame.Rows() != 2 {
		t.Fatalf("expected 2 rows across both pages, got %d", frame.Rows())
	}
}

func TestCheckHealthMissingSettings(t *testing.T) {
	ds := Datasource{}
	res, err := ds.CheckHealth(context.Background(), &backend.CheckHealthRequest{
		PluginContext: backend.PluginContext{
			DataSourceInstanceSettings: &backend.DataSourceInstanceSettings{},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.Status != backend.HealthStatusError {
		t.Fatalf("expected error status for missing url/token, got %v: %s", res.Status, res.Message)
	}
}

// clientCalls are the two places the client talks to Technitium.
var clientCalls = map[string]func(c *technitiumClient) error{
	"dashboard stats": func(c *technitiumClient) error {
		_, err := c.getDashboardStats("LastDay")
		return err
	},
	"query logs": func(c *technitiumClient) error {
		_, err := c.getQueryLogsPage(queryLogsFilter{}, 1, 10)
		return err
	},
}

// A failed call returns a *url.Error, whose text includes the request URL
// and ends up in Grafana's health check and panel errors.
func TestConnectionErrorOmitsToken(t *testing.T) {
	const token = "dummy-token-for-test"

	srv := httptest.NewServer(http.NotFoundHandler())
	addr := srv.Listener.Addr().String()
	srv.Close()

	for name, call := range clientCalls {
		t.Run(name, func(t *testing.T) {
			err := call(newTechnitiumClient("http://"+addr, token))
			if err == nil {
				t.Fatal("expected an error from a closed port")
			}
			if strings.Contains(err.Error(), token) {
				t.Errorf("error contains the API token: %v", err)
			}
			if !strings.Contains(err.Error(), "dial tcp "+addr) {
				t.Errorf("error lost the dial failure: %v", err)
			}
		})
	}
}

func TestTokenSentOnlyInHeader(t *testing.T) {
	const token = "dummy-token-for-test"

	for name, call := range clientCalls {
		t.Run(name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if got := r.Header.Get("Authorization"); got != "Bearer "+token {
					t.Errorf("Authorization header = %q", got)
				}
				if strings.Contains(r.URL.RawQuery, token) {
					t.Errorf("request URL contains the API token: %s", r.URL)
				}
				_, _ = w.Write([]byte(`{"status":"ok"}`))
			}))
			defer srv.Close()

			if err := call(newTechnitiumClient(srv.URL, token)); err != nil {
				t.Fatal(err)
			}
		})
	}
}
