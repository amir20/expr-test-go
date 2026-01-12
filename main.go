package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"strings"
	"time"

	"github.com/expr-lang/expr"
)

// LogEvent represents a parsed log entry
type LogEvent struct {
	Timestamp  time.Time      `json:"timestamp"`
	RawMessage string         `json:"raw_message"`
	Parsed     map[string]any `json:"parsed"`
	Level      string         `json:"level"`
}

// FieldSchema holds information about discovered fields for auto-completion
type FieldSchema struct {
	Fields    map[string]FieldInfo
	SampleLog LogEvent
}

type FieldInfo struct {
	Type    string // string, number, bool, object, array
	Samples []any
}

// parseLogLine parses a single log line with timestamp prefix and JSON content
func parseLogLine(line string) (*LogEvent, error) {
	// Split timestamp from JSON content
	// Format: 2026-01-07T21:52:58.463892135Z {"level":"info",...}
	parts := strings.SplitN(line, " ", 2)
	if len(parts) != 2 {
		return nil, fmt.Errorf("invalid log format")
	}

	timestampStr := parts[0]
	jsonContent := parts[1]

	// Parse timestamp
	timestamp, err := time.Parse(time.RFC3339Nano, timestampStr)
	if err != nil {
		return nil, fmt.Errorf("failed to parse timestamp: %w", err)
	}

	// Parse JSON content
	var parsed map[string]any
	if err := json.Unmarshal([]byte(jsonContent), &parsed); err != nil {
		return nil, fmt.Errorf("failed to parse JSON: %w", err)
	}

	// Extract level if present
	level := ""
	if l, ok := parsed["level"].(string); ok {
		level = l
	}

	return &LogEvent{
		Timestamp:  timestamp,
		RawMessage: jsonContent,
		Parsed:     parsed,
		Level:      level,
	}, nil
}

// readAllLines reads and parses all lines from the log file
func readAllLines(filename string) ([]*LogEvent, error) {
	file, err := os.Open(filename)
	if err != nil {
		return nil, err
	}
	defer file.Close()

	var events []*LogEvent
	scanner := bufio.NewScanner(file)
	lineCount := 0

	for scanner.Scan() {
		line := scanner.Text()
		if line == "" {
			continue
		}

		event, err := parseLogLine(line)
		if err != nil {
			log.Printf("Warning: failed to parse line %d: %v", lineCount+1, err)
			continue
		}

		events = append(events, event)
		lineCount++
	}

	if err := scanner.Err(); err != nil {
		return nil, err
	}

	return events, nil
}

// buildFieldSchema analyzes log events to discover all fields
func buildFieldSchema(events []*LogEvent) *FieldSchema {
	schema := &FieldSchema{
		Fields: make(map[string]FieldInfo),
	}

	if len(events) > 0 {
		schema.SampleLog = *events[0]
	}

	for _, event := range events {
		// Add top-level fields
		addFieldToSchema(schema, "timestamp", event.Timestamp)
		addFieldToSchema(schema, "raw_message", event.RawMessage)
		addFieldToSchema(schema, "level", event.Level)

		// Add parsed fields with "parsed." prefix
		for key, value := range event.Parsed {
			addFieldToSchema(schema, "parsed."+key, value)
		}
	}

	return schema
}

// addFieldToSchema adds a field and its type to the schema
func addFieldToSchema(schema *FieldSchema, fieldPath string, value any) {
	info, exists := schema.Fields[fieldPath]
	if !exists {
		info = FieldInfo{
			Samples: make([]any, 0),
		}
	}

	// Determine type
	switch v := value.(type) {
	case string:
		info.Type = "string"
	case float64, int, int64:
		info.Type = "number"
	case bool:
		info.Type = "bool"
	case map[string]any:
		info.Type = "object"
		// Recursively add nested fields
		for key, nestedValue := range v {
			addFieldToSchema(schema, fieldPath+"."+key, nestedValue)
		}
	case []any:
		info.Type = "array"
	default:
		info.Type = "unknown"
	}

	// Add sample if we don't have too many
	if len(info.Samples) < 5 && !containsSample(info.Samples, value) {
		info.Samples = append(info.Samples, value)
	}

	schema.Fields[fieldPath] = info
}

// containsSample checks if a sample already exists
func containsSample(samples []any, value any) bool {
	for _, s := range samples {
		if fmt.Sprintf("%v", s) == fmt.Sprintf("%v", value) {
			return true
		}
	}
	return false
}

// GetAutoCompleteFields returns a list of fields for auto-completion
func (s *FieldSchema) GetAutoCompleteFields() []string {
	fields := make([]string, 0, len(s.Fields))
	for field := range s.Fields {
		fields = append(fields, field)
	}
	return fields
}

// PrintFieldSchema prints the discovered schema in a readable format
func (s *FieldSchema) PrintFieldSchema() {
	fmt.Println("\n=== Discovered Fields for Auto-Completion ===")
	for field, info := range s.Fields {
		fmt.Printf("Field: %s\n", field)
		fmt.Printf("  Type: %s\n", info.Type)
		if len(info.Samples) > 0 {
			fmt.Printf("  Samples: %v\n", info.Samples)
		}
		fmt.Println()
	}
}

// FilterLogs filters log events using an expr expression
func FilterLogs(events []*LogEvent, expression string) ([]*LogEvent, error) {
	// Compile the expression once
	program, err := expr.Compile(expression)
	if err != nil {
		return nil, fmt.Errorf("expr compilation error: %w", err)
	}

	var filtered []*LogEvent
	for _, event := range events {
		// Create evaluation context
		env := map[string]any{
			"timestamp":   event.Timestamp,
			"raw_message": event.RawMessage,
			"level":       event.Level,
			"parsed":      event.Parsed,
		}

		output, err := expr.Run(program, env)
		if err != nil {
			log.Printf("Warning: evaluation error for event: %v", err)
			continue
		}

		// Check if the result is true
		if result, ok := output.(bool); ok && result {
			filtered = append(filtered, event)
		}
	}

	return filtered, nil
}

func main() {
	logFile := "logging_dozzle.1.4f6qvl3zha1vgpc5xc883g2fj-2026-01-11T23-56-32.log"

	fmt.Println("Reading all lines from log file...")
	events, err := readAllLines(logFile)
	if err != nil {
		log.Fatalf("Failed to read log file: %v", err)
	}

	fmt.Printf("Successfully parsed %d log events\n", len(events))

	// Build schema for auto-completion from first 1000 events
	schemaEvents := events
	if len(events) > 1000 {
		schemaEvents = events[:1000]
	}
	schema := buildFieldSchema(schemaEvents)
	schema.PrintFieldSchema()

	// Print auto-complete fields
	fmt.Println("\n=== Fields for Auto-Completion ===")
	fields := schema.GetAutoCompleteFields()
	for _, field := range fields {
		fmt.Printf("  - %s\n", field)
	}

	// Example: Filter logs by level
	fmt.Println("\n=== Example: Filtering logs where level == 'info' ===")
	query := `level == "info"`
	filtered, err := FilterLogs(events, query)
	if err != nil {
		log.Fatalf("Failed to filter logs: %v", err)
	}

	fmt.Printf("Found %d matching events\n", len(filtered))
	if len(filtered) > 0 {
		fmt.Println("\nFirst matching event:")
		prettyJSON, _ := json.MarshalIndent(filtered[0], "", "  ")
		fmt.Println(string(prettyJSON))
	}

	// Example: Filter logs with specific fields (no has() needed!)
	fmt.Println("\n=== Example: Filtering logs where parsed.host == 'beacon' ===")
	query2 := `parsed.host == "beacon"`
	filtered2, err := FilterLogs(events, query2)
	if err != nil {
		log.Fatalf("Failed to filter logs: %v", err)
	}

	fmt.Printf("Found %d matching events with host='beacon'\n", len(filtered2))

	// Example: String matching using regex (expr doesn't need has() for missing fields!)
	fmt.Println("\n=== Example: Filtering logs where parsed.url exists (no has() needed!) ===")
	query3 := `parsed.url != nil && parsed.url != ""`
	filtered3, err := FilterLogs(events, query3)
	if err != nil {
		log.Fatalf("Failed to filter logs: %v", err)
	}

	fmt.Printf("Found %d events with url field\n", len(filtered3))
}
