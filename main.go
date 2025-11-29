package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

const (
	prometheusURL = "https://prometheus-stage.df-api.net"
)

var (
	// Prometheus metrics
	requestCounter = prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Name: "mcp_requests_total",
			Help: "Total number of MCP requests",
		},
		[]string{"tool"},
	)

	requestDuration = prometheus.NewHistogramVec(
		prometheus.HistogramOpts{
			Name:    "mcp_request_duration_seconds",
			Help:    "Duration of MCP requests in seconds",
			Buckets: prometheus.DefBuckets,
		},
		[]string{"tool"},
	)

	activeConnections = prometheus.NewGauge(
		prometheus.GaugeOpts{
			Name: "mcp_active_connections",
			Help: "Number of active MCP connections",
		},
	)

	registry = prometheus.NewRegistry()

	prometheusBaseURL = resolvePrometheusURL()
)

func init() {
	// Register metrics
	registry.MustRegister(requestCounter)
	registry.MustRegister(requestDuration)
	registry.MustRegister(activeConnections)
	prometheus.DefaultRegisterer = registry
	prometheus.DefaultGatherer = registry
}

func resolvePrometheusURL() string {
	if override := strings.TrimSpace(os.Getenv("PROMETHEUS_URL")); override != "" {
		return strings.TrimSuffix(override, "/")
	}
	return "https://prometheus-stage.df-api.net"
}

// CORS middleware
func corsMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Mcp-Session-Id")
		w.Header().Set("Access-Control-Expose-Headers", "Mcp-Session-Id")

		if r.Method == "OPTIONS" {
			w.WriteHeader(http.StatusOK)
			return
		}

		next.ServeHTTP(w, r)
	})
}

// Logging middleware
func loggingMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		log.Printf("[HTTP] %s %s from %s", r.Method, r.URL.Path, r.RemoteAddr)

		// Log headers for debugging
		log.Printf("[HTTP] Headers: %v", r.Header)

		next.ServeHTTP(w, r)

		log.Printf("[HTTP] %s %s completed in %v", r.Method, r.URL.Path, time.Since(start))
	})
}

func main() {
	// Create MCP server
	s := server.NewMCPServer(
		"Prometheus MCP Server",
		"1.0.0",
		server.WithToolCapabilities(true),
	)

	// Register tools
	registerTools(s)

	// Create SSE server for MCP with options
	sseServer := server.NewSSEServer(s,
		server.WithSSEEndpoint("/sse"),
		server.WithMessageEndpoint("/message"),
	)

	// Setup HTTP mux
	mux := http.NewServeMux()

	// Add Prometheus metrics endpoint
	mux.Handle("/metrics", promhttp.HandlerFor(registry, promhttp.HandlerOpts{}))

	// Add SSE endpoints for MCP with CORS and logging
	mux.Handle("/sse", loggingMiddleware(corsMiddleware(sseServer.SSEHandler())))
	mux.Handle("/message", loggingMiddleware(corsMiddleware(sseServer.MessageHandler())))

	// Add root endpoint for MCP (LibreChat might try this)
	mux.Handle("/", loggingMiddleware(corsMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" {
			// Redirect to SSE endpoint
			sseServer.SSEHandler().ServeHTTP(w, r)
		} else {
			http.NotFound(w, r)
		}
	}))))

	// Track active connections
	activeConnections.Inc()
	defer activeConnections.Dec()

	// Start HTTP server
	addr := ":3333"
	log.Printf("Starting Prometheus MCP Server on %s...", addr)
	log.Printf("SSE endpoint: http://localhost%s/sse", addr)
	log.Printf("Message endpoint: http://localhost%s/message", addr)
	log.Printf("Metrics endpoint: http://localhost%s/metrics", addr)
	log.Printf("Root endpoint (MCP): http://localhost%s/", addr)

	if err := http.ListenAndServe(addr, mux); err != nil {
		log.Fatalf("Server error: %v", err)
	}
}

func registerTools(s *server.MCPServer) {
	// Tool: Query Prometheus
	queryPrometheusTool := mcp.NewTool("query_prometheus",
		mcp.WithDescription("Execute a PromQL query against Prometheus"),
		mcp.WithString("query",
			mcp.Required(),
			mcp.Description("PromQL query to execute")),
	)

	// Tool: Query Prometheus Range
	queryPrometheusRangeTool := mcp.NewTool("query_prometheus_range",
		mcp.WithDescription("Execute a PromQL range query against Prometheus"),
		mcp.WithString("query",
			mcp.Required(),
			mcp.Description("PromQL query to execute")),
		mcp.WithString("start",
			mcp.Required(),
			mcp.Description("Start time (ISO 8601)")),
		mcp.WithString("end",
			mcp.Required(),
			mcp.Description("End time (ISO 8601)")),
		mcp.WithString("step",
			mcp.Required(),
			mcp.Description("Query resolution step width (e.g., '15s', '1m', '1h')")),
	)

	// Tool: Get all metrics names
	getAllMetricsTool := mcp.NewTool("get_all_metrics",
		mcp.WithDescription("Get all available metric names from Prometheus"),
	)

	// Tool: Get metric metadata
	getMetricMetadataTool := mcp.NewTool("get_metric_metadata",
		mcp.WithDescription("Get metadata for a specific metric from Prometheus"),
		mcp.WithString("metric",
			mcp.Required(),
			mcp.Description("Name of the metric")),
	)

	// Tool: Get targets
	getTargetsTool := mcp.NewTool("get_targets",
		mcp.WithDescription("Get all active targets being scraped by Prometheus"),
	)

	// Tool: Get alerts
	getAlertsTool := mcp.NewTool("get_alerts",
		mcp.WithDescription("Get all active alerts from Prometheus"),
	)

	s.AddTool(queryPrometheusTool, queryPrometheusHandler)
	s.AddTool(queryPrometheusRangeTool, queryPrometheusRangeHandler)
	s.AddTool(getAllMetricsTool, getAllMetricsHandler)
	s.AddTool(getMetricMetadataTool, getMetricMetadataHandler)
	s.AddTool(getTargetsTool, getTargetsHandler)
	s.AddTool(getAlertsTool, getAlertsHandler)
}

// Helper functions
func getArgument(args any, key string) (interface{}, bool) {
	if argsMap, ok := args.(map[string]interface{}); ok {
		val, exists := argsMap[key]
		return val, exists
	}
	return nil, false
}

func queryPrometheus(endpoint string, query url.Values) ([]byte, error) {
	fullURL := fmt.Sprintf("%s%s", prometheusBaseURL, endpoint)
	if len(query) > 0 {
		fullURL = fmt.Sprintf("%s?%s", fullURL, query.Encode())
	}

	client := &http.Client{Timeout: 10 * time.Second}
	log.Printf("Prometheus request: %s", fullURL)

	resp, err := client.Get(fullURL)
	if err != nil {
		return nil, fmt.Errorf("failed to connect to Prometheus: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("Prometheus returned status %d", resp.StatusCode)
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("failed to read response: %w", err)
	}

	return body, nil
}

// Prometheus query handlers
func queryPrometheusHandler(_ context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	log.Printf("========================================")
	log.Printf("[HANDLER] queryPrometheusHandler STARTED")
	log.Printf("[MCP CALL] Tool: query_prometheus")
	log.Printf("[MCP CALL] Arguments: %+v", request.Params.Arguments)

	start := time.Now()
	defer func() {
		requestCounter.WithLabelValues("query_prometheus").Inc()
		requestDuration.WithLabelValues("query_prometheus").Observe(time.Since(start).Seconds())
		log.Printf("[HANDLER] queryPrometheusHandler COMPLETED in %v", time.Since(start))
		log.Printf("========================================")
	}()

	queryVal, ok := getArgument(request.Params.Arguments, "query")
	if !ok {
		return mcp.NewToolResultError("query parameter is required"), nil
	}

	query, ok := queryVal.(string)
	if !ok {
		return mcp.NewToolResultError("query parameter must be a string"), nil
	}

	// Execute query
	params := url.Values{}
	params.Set("query", query)
	body, err := queryPrometheus("/api/v1/query", params)
	if err != nil {
		return mcp.NewToolResultError(fmt.Sprintf("Query failed: %v", err)), nil
	}

	// Parse response
	var result map[string]interface{}
	if err := json.Unmarshal(body, &result); err != nil {
		return mcp.NewToolResultError(fmt.Sprintf("Failed to parse response: %v", err)), nil
	}

	// Format as JSON
	formatted, _ := json.MarshalIndent(result, "", "  ")
	return mcp.NewToolResultText(string(formatted)), nil
}

func queryPrometheusRangeHandler(_ context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	log.Printf("========================================")
	log.Printf("[HANDLER] queryPrometheusRangeHandler STARTED")
	log.Printf("[MCP CALL] Tool: query_prometheus_range")
	log.Printf("[MCP CALL] Arguments: %+v", request.Params.Arguments)

	start := time.Now()
	defer func() {
		requestCounter.WithLabelValues("query_prometheus_range").Inc()
		requestDuration.WithLabelValues("query_prometheus_range").Observe(time.Since(start).Seconds())
		log.Printf("[HANDLER] queryPrometheusRangeHandler COMPLETED in %v", time.Since(start))
		log.Printf("========================================")
	}()

	queryVal, _ := getArgument(request.Params.Arguments, "query")
	startVal, _ := getArgument(request.Params.Arguments, "start")
	endVal, _ := getArgument(request.Params.Arguments, "end")
	stepVal, _ := getArgument(request.Params.Arguments, "step")

	query := queryVal.(string)
	startTime := startVal.(string)
	endTime := endVal.(string)
	step := stepVal.(string)

	params := url.Values{}
	params.Set("query", query)
	params.Set("start", startTime)
	params.Set("end", endTime)
	params.Set("step", step)

	body, err := queryPrometheus("/api/v1/query_range", params)
	if err != nil {
		return mcp.NewToolResultError(fmt.Sprintf("Range query failed: %v", err)), nil
	}

	var result map[string]interface{}
	if err := json.Unmarshal(body, &result); err != nil {
		return mcp.NewToolResultError(fmt.Sprintf("Failed to parse response: %v", err)), nil
	}

	formatted, _ := json.MarshalIndent(result, "", "  ")
	return mcp.NewToolResultText(string(formatted)), nil
}

func getAllMetricsHandler(_ context.Context, _ mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	log.Printf("========================================")
	log.Printf("[HANDLER] getAllMetricsHandler STARTED")
	log.Printf("[MCP CALL] Tool: get_all_metrics")

	start := time.Now()
	defer func() {
		requestCounter.WithLabelValues("get_all_metrics").Inc()
		requestDuration.WithLabelValues("get_all_metrics").Observe(time.Since(start).Seconds())
		log.Printf("[HANDLER] getAllMetricsHandler COMPLETED in %v", time.Since(start))
		log.Printf("========================================")
	}()

	body, err := queryPrometheus("/api/v1/label/__name__/values", nil)
	if err != nil {
		return mcp.NewToolResultError(fmt.Sprintf("Failed to get metrics: %v", err)), nil
	}

	var result map[string]interface{}
	if err := json.Unmarshal(body, &result); err != nil {
		return mcp.NewToolResultError(fmt.Sprintf("Failed to parse response: %v", err)), nil
	}

	formatted, _ := json.MarshalIndent(result, "", "  ")
	return mcp.NewToolResultText(string(formatted)), nil
}

func getMetricMetadataHandler(_ context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	log.Printf("========================================")
	log.Printf("[HANDLER] getMetricMetadataHandler STARTED")
	log.Printf("[MCP CALL] Tool: get_metric_metadata")
	log.Printf("[MCP CALL] Arguments: %+v", request.Params.Arguments)

	start := time.Now()
	defer func() {
		requestCounter.WithLabelValues("get_metric_metadata").Inc()
		requestDuration.WithLabelValues("get_metric_metadata").Observe(time.Since(start).Seconds())
		log.Printf("[HANDLER] getMetricMetadataHandler COMPLETED in %v", time.Since(start))
		log.Printf("========================================")
	}()

	metricVal, ok := getArgument(request.Params.Arguments, "metric")
	if !ok {
		return mcp.NewToolResultError("metric parameter is required"), nil
	}

	metric, ok := metricVal.(string)
	if !ok {
		return mcp.NewToolResultError("metric parameter must be a string"), nil
	}

	params := url.Values{}
	params.Set("metric", metric)
	body, err := queryPrometheus("/api/v1/metadata", params)
	if err != nil {
		return mcp.NewToolResultError(fmt.Sprintf("Failed to get metadata: %v", err)), nil
	}

	var result map[string]interface{}
	if err := json.Unmarshal(body, &result); err != nil {
		return mcp.NewToolResultError(fmt.Sprintf("Failed to parse response: %v", err)), nil
	}

	formatted, _ := json.MarshalIndent(result, "", "  ")
	return mcp.NewToolResultText(string(formatted)), nil
}

func getTargetsHandler(_ context.Context, _ mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	log.Printf("========================================")
	log.Printf("[HANDLER] getTargetsHandler STARTED")
	log.Printf("[MCP CALL] Tool: get_targets")

	start := time.Now()
	defer func() {
		requestCounter.WithLabelValues("get_targets").Inc()
		requestDuration.WithLabelValues("get_targets").Observe(time.Since(start).Seconds())
		log.Printf("[HANDLER] getTargetsHandler COMPLETED in %v", time.Since(start))
		log.Printf("========================================")
	}()

	body, err := queryPrometheus("/api/v1/targets", nil)
	if err != nil {
		return mcp.NewToolResultError(fmt.Sprintf("Failed to get targets: %v", err)), nil
	}

	var result map[string]interface{}
	if err := json.Unmarshal(body, &result); err != nil {
		return mcp.NewToolResultError(fmt.Sprintf("Failed to parse response: %v", err)), nil
	}

	formatted, _ := json.MarshalIndent(result, "", "  ")
	return mcp.NewToolResultText(string(formatted)), nil
}

func getAlertsHandler(_ context.Context, _ mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	log.Printf("========================================")
	log.Printf("[HANDLER] getAlertsHandler STARTED")
	log.Printf("[MCP CALL] Tool: get_alerts")

	start := time.Now()
	defer func() {
		requestCounter.WithLabelValues("get_alerts").Inc()
		requestDuration.WithLabelValues("get_alerts").Observe(time.Since(start).Seconds())
		log.Printf("[HANDLER] getAlertsHandler COMPLETED in %v", time.Since(start))
		log.Printf("========================================")
	}()

	body, err := queryPrometheus("/api/v1/alerts", nil)
	if err != nil {
		return mcp.NewToolResultError(fmt.Sprintf("Failed to get alerts: %v", err)), nil
	}

	var result map[string]interface{}
	if err := json.Unmarshal(body, &result); err != nil {
		return mcp.NewToolResultError(fmt.Sprintf("Failed to parse response: %v", err)), nil
	}

	formatted, _ := json.MarshalIndent(result, "", "  ")
	return mcp.NewToolResultText(string(formatted)), nil
}
