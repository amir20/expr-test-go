# CEL Log Filter with Auto-Complete Support

A Go application that uses [CEL (Common Expression Language)](https://github.com/google/cel-go) to filter Docker logs with auto-complete field discovery.

## Features

- **Parse Docker logs** with timestamp prefix and JSON content
- **Auto-discover fields** from the first 1000 log lines for auto-completion
- **Filter logs** using powerful CEL expressions
- **Extract schema** including field types and sample values

## Log Format

The application expects logs in the following format:
```
2026-01-07T21:52:58.463892135Z {"level":"info","version":"v9.0.1","message":"Dozzle version v9.0.1"}
```

Each line consists of:
- **Timestamp** (RFC3339Nano format)
- **Space separator**
- **JSON object** with log data

## LogEvent Structure

Each parsed log event has the following structure:

```go
type LogEvent struct {
    Timestamp  time.Time              // Parsed timestamp from prefix
    RawMessage string                 // Original JSON string
    Parsed     map[string]interface{} // Parsed JSON object
    Level      string                 // Extracted log level
}
```

## Auto-Complete Fields

The application scans the first 1000 log lines and extracts:

- All top-level fields: `timestamp`, `raw_message`, `level`
- All parsed JSON fields with `parsed.` prefix: `parsed.host`, `parsed.message`, etc.
- Nested object fields: `parsed.labels.key`
- Field types: `string`, `number`, `bool`, `object`, `array`
- Sample values for each field

## CEL Query Examples

### Filter by log level
```go
level == "info"
level == "error" || level == "warn"
```

### Filter by message content
```go
parsed.message.contains("Docker")
parsed.message.startsWith("Error")
```

### Filter by field existence
```go
has(parsed.host)
has(parsed.id) && parsed.id.startsWith("2d3")
```

### Filter by specific values
```go
parsed.host == "beacon"
parsed.event.contains("exec_create")
parsed.containers > 10
```

### Filter by timestamp
```go
timestamp > timestamp("2026-01-07T21:53:00Z")
timestamp >= timestamp("2026-01-07T21:52:00Z") && timestamp < timestamp("2026-01-07T21:53:00Z")
```

### Complex queries
```go
level == "debug" && has(parsed.host) && parsed.host == "beacon"
parsed.containers > 15 || (has(parsed.clients) && parsed.clients > 0)
timestamp > timestamp("2026-01-07T21:53:00Z") && level == "info"
```

## Usage

### Run the application
```bash
go run main.go
```

### Modify the log file path
Edit `main.go` and change the `logFile` variable:
```go
logFile := "your-log-file.log"
```

### Add custom filters
Add your own CEL queries in `main.go`:
```go
celQuery := `level == "error" && parsed.message.contains("failed")`
filtered, err := FilterLogs(events, celQuery)
```

## Integration with UI

To integrate with a UI for auto-completion:

1. **Get available fields**:
   ```go
   schema := buildFieldSchema(events)
   fields := schema.GetAutoCompleteFields()
   // Returns: ["timestamp", "level", "parsed.host", "parsed.message", ...]
   ```

2. **Get field information**:
   ```go
   for field, info := range schema.Fields {
       fmt.Printf("Field: %s, Type: %s, Samples: %v\n", field, info.Type, info.Samples)
   }
   ```

3. **Use fields in auto-complete dropdown**:
   - Display all fields from `schema.GetAutoCompleteFields()`
   - Show field type and sample values on hover
   - Suggest CEL operators based on field type:
     - String: `==`, `!=`, `.contains()`, `.startsWith()`, `.endsWith()`
     - Number: `==`, `!=`, `<`, `>`, `<=`, `>=`
     - Boolean: `==`, `!=`
     - Timestamp: `>`, `<`, `>=`, `<=`, comparison with `timestamp()`

## Example Output

```
=== Fields for Auto-Completion ===
  - timestamp
  - raw_message
  - level
  - parsed.level
  - parsed.version
  - parsed.time
  - parsed.message
  - parsed.host
  - parsed.id
  - parsed.event
  - parsed.container
  - parsed.containers
  - parsed.clients
  - parsed.users
  ...

=== Example: Filtering logs where level == 'info' ===
Found 3 matching events

First matching event:
{
  "timestamp": "2026-01-07T21:52:58.463892135Z",
  "raw_message": "{\"level\":\"info\",\"version\":\"v9.0.1\",\"time\":\"2026-01-07T21:52:58Z\",\"message\":\"Dozzle version v9.0.1\"}",
  "parsed": {
    "level": "info",
    "message": "Dozzle version v9.0.1",
    "time": "2026-01-07T21:52:58Z",
    "version": "v9.0.1"
  },
  "level": "info"
}
```

## Dependencies

```bash
go get github.com/google/cel-go
```

## License

MIT
