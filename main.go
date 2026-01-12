package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"strings"
	"time"

	"github.com/google/cel-go/cel"
	"github.com/google/cel-go/checker/decls"
)

// LogEvent represents a parsed log entry
type LogEvent struct {
	Timestamp  time.Time              `json:"timestamp"`
	RawMessage string                 `json:"raw_message"`
	Parsed     map[string]interface{} `json:"parsed"`
	Level      string                 `json:"level"`
}

// FieldSchema holds information about discovered fields for auto-completion
type FieldSchema struct {
	Fields    map[string]FieldInfo
	SampleLog LogEvent
}

type FieldInfo struct {
	Type    string // string, number, bool, object, array
	Samples []interface{}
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
	var parsed map[string]interface{}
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

// readFirst1000Lines reads and parses the first 1000 lines from the log file
func readFirst1000Lines(filename string) ([]*LogEvent, error) {
	file, err := os.Open(filename)
	if err != nil {
		return nil, err
	}
	defer file.Close()

	var events []*LogEvent
	scanner := bufio.NewScanner(file)
	lineCount := 0
	maxLines := 1000

	for scanner.Scan() && lineCount < maxLines {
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
func addFieldToSchema(schema *FieldSchema, fieldPath string, value interface{}) {
	info, exists := schema.Fields[fieldPath]
	if !exists {
		info = FieldInfo{
			Samples: make([]interface{}, 0),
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
	case map[string]interface{}:
		info.Type = "object"
		// Recursively add nested fields
		for key, nestedValue := range v {
			addFieldToSchema(schema, fieldPath+"."+key, nestedValue)
		}
	case []interface{}:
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
func containsSample(samples []interface{}, value interface{}) bool {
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

// setupCELEnvironment creates a CEL environment with LogEvent declarations
func setupCELEnvironment() (*cel.Env, error) {
	return cel.NewEnv(
		cel.Declarations(
			decls.NewVar("event", decls.NewObjectType("main.LogEvent")),
			decls.NewVar("timestamp", decls.Timestamp),
			decls.NewVar("raw_message", decls.String),
			decls.NewVar("level", decls.String),
			decls.NewVar("parsed", decls.NewMapType(decls.String, decls.Dyn)),
		),
	)
}

// FilterLogs filters log events using a CEL expression
func FilterLogs(events []*LogEvent, celExpression string) ([]*LogEvent, error) {
	env, err := setupCELEnvironment()
	if err != nil {
		return nil, fmt.Errorf("failed to create CEL environment: %w", err)
	}

	ast, issues := env.Compile(celExpression)
	if issues != nil && issues.Err() != nil {
		return nil, fmt.Errorf("CEL compilation error: %w", issues.Err())
	}

	prg, err := env.Program(ast)
	if err != nil {
		return nil, fmt.Errorf("failed to create CEL program: %w", err)
	}

	var filtered []*LogEvent
	for _, event := range events {
		// Create evaluation context
		vars := map[string]interface{}{
			"timestamp":   event.Timestamp,
			"raw_message": event.RawMessage,
			"level":       event.Level,
			"parsed":      event.Parsed,
		}

		out, _, err := prg.Eval(vars)
		if err != nil {
			log.Printf("Warning: evaluation error for event: %v", err)
			continue
		}

		// Check if the result is true
		if result, ok := out.Value().(bool); ok && result {
			filtered = append(filtered, event)
		}
	}

	return filtered, nil
}

func main() {
	logFile := "logging_dozzle.1.4f6qvl3zha1vgpc5xc883g2fj-2026-01-11T23-56-32.log"

	fmt.Println("Reading first 1000 lines from log file...")
	events, err := readFirst1000Lines(logFile)
	if err != nil {
		log.Fatalf("Failed to read log file: %v", err)
	}

	fmt.Printf("Successfully parsed %d log events\n", len(events))

	// Build schema for auto-completion
	schema := buildFieldSchema(events)
	schema.PrintFieldSchema()

	// Print auto-complete fields
	fmt.Println("\n=== Fields for Auto-Completion ===")
	fields := schema.GetAutoCompleteFields()
	for _, field := range fields {
		fmt.Printf("  - %s\n", field)
	}

	// Example: Filter logs by level
	fmt.Println("\n=== Example: Filtering logs where level == 'info' ===")
	celQuery := `level == "info"`
	filtered, err := FilterLogs(events, celQuery)
	if err != nil {
		log.Fatalf("Failed to filter logs: %v", err)
	}

	fmt.Printf("Found %d matching events\n", len(filtered))
	if len(filtered) > 0 {
		fmt.Println("\nFirst matching event:")
		prettyJSON, _ := json.MarshalIndent(filtered[0], "", "  ")
		fmt.Println(string(prettyJSON))
	}

	// Example: Filter logs with specific fields
	fmt.Println("\n=== Example: Filtering logs where parsed.host exists ===")
	celQuery2 := `has(parsed.host) && parsed.host == "beacon"`
	filtered2, err := FilterLogs(events, celQuery2)
	if err != nil {
		log.Fatalf("Failed to filter logs: %v", err)
	}

	fmt.Printf("Found %d matching events with host='beacon'\n", len(filtered2))

	// Example: Filter by timestamp
	fmt.Println("\n=== Example: Filtering logs by timestamp ===")
	celQuery3 := `timestamp > timestamp("2026-01-07T21:53:00Z")`
	filtered3, err := FilterLogs(events, celQuery3)
	if err != nil {
		log.Fatalf("Failed to filter logs: %v", err)
	}

	fmt.Printf("Found %d events after 21:53:00\n", len(filtered3))
}
