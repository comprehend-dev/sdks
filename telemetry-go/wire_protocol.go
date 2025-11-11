package telemetry

// HrTime represents high-resolution time as [seconds, nanoseconds]
type HrTime [2]int64

// Message types

// InitMessage is sent to initialize the connection with authentication
type InitMessage struct {
	Event           string `json:"event"`
	ProtocolVersion int    `json:"protocolVersion"`
	Token           string `json:"token"`
}

// NewInitMessage creates an initialization message
func NewInitMessage(token string) *InitMessage {
	return &InitMessage{
		Event:           "init",
		ProtocolVersion: 1,
		Token:           token,
	}
}

// Entity messages

// NewObservedServiceMessage represents a discovered service
type NewObservedServiceMessage struct {
	Event       string  `json:"event"`
	Type        string  `json:"type"`
	Hash        string  `json:"hash"`
	Name        string  `json:"name"`
	Namespace   *string `json:"namespace,omitempty"`
	Environment *string `json:"environment,omitempty"`
}

// NewObservedHttpRouteMessage represents a discovered HTTP route
type NewObservedHttpRouteMessage struct {
	Event  string `json:"event"`
	Type   string `json:"type"`
	Hash   string `json:"hash"`
	Parent string `json:"parent"`
	Method string `json:"method"`
	Route  string `json:"route"`
}

// NewObservedDatabaseMessage represents a discovered database
type NewObservedDatabaseMessage struct {
	Event  string  `json:"event"`
	Type   string  `json:"type"`
	Hash   string  `json:"hash"`
	System string  `json:"system"`
	Name   *string `json:"name,omitempty"`
	Host   *string `json:"host,omitempty"`
	Port   *int    `json:"port,omitempty"`
}

// NewObservedHttpServiceMessage represents a discovered HTTP service
type NewObservedHttpServiceMessage struct {
	Event    string `json:"event"`
	Type     string `json:"type"`
	Hash     string `json:"hash"`
	Protocol string `json:"protocol"`
	Host     string `json:"host"`
	Port     int    `json:"port"`
}

// Interaction messages

// NewObservedHttpRequestMessage represents a discovered HTTP request interaction
type NewObservedHttpRequestMessage struct {
	Event string `json:"event"`
	Type  string `json:"type"`
	Hash  string `json:"hash"`
	From  string `json:"from"`
	To    string `json:"to"`
}

// NewObservedDatabaseConnectionMessage represents a discovered database connection
type NewObservedDatabaseConnectionMessage struct {
	Event      string  `json:"event"`
	Type       string  `json:"type"`
	Hash       string  `json:"hash"`
	From       string  `json:"from"`
	To         string  `json:"to"`
	Connection *string `json:"connection,omitempty"`
	User       *string `json:"user,omitempty"`
}

// NewObservedDatabaseQueryMessage represents a discovered database query
type NewObservedDatabaseQueryMessage struct {
	Event   string    `json:"event"`
	Type    string    `json:"type"`
	Hash    string    `json:"hash"`
	From    string    `json:"from"`
	To      string    `json:"to"`
	Query   string    `json:"query"`
	Selects *[]string `json:"selects,omitempty"`
	Inserts *[]string `json:"inserts,omitempty"`
	Updates *[]string `json:"updates,omitempty"`
	Deletes *[]string `json:"deletes,omitempty"`
}

// Observation messages

// ObservationMessage contains a batch of observations
type ObservationMessage struct {
	Event        string        `json:"event"`
	Seq          int           `json:"seq"`
	Observations []interface{} `json:"observations"`
}

// HttpClientObservation represents an HTTP client request observation
type HttpClientObservation struct {
	Type          string  `json:"type"`
	Subject       string  `json:"subject"`
	Timestamp     HrTime  `json:"timestamp"`
	Path          string  `json:"path"`
	Method        string  `json:"method"`
	Duration      HrTime  `json:"duration"`
	Status        *int    `json:"status,omitempty"`
	HttpVersion   *string `json:"httpVersion,omitempty"`
	RequestBytes  *int64  `json:"requestBytes,omitempty"`
	ResponseBytes *int64  `json:"responseBytes,omitempty"`
	ErrorMessage  *string `json:"errorMessage,omitempty"`
	ErrorType     *string `json:"errorType,omitempty"`
	Stack         *string `json:"stack,omitempty"`
}

// HttpServerObservation represents an HTTP server request observation
type HttpServerObservation struct {
	Type          string  `json:"type"`
	Subject       string  `json:"subject"`
	Timestamp     HrTime  `json:"timestamp"`
	Path          string  `json:"path"`
	Status        int     `json:"status"`
	Duration      HrTime  `json:"duration"`
	HttpVersion   *string `json:"httpVersion,omitempty"`
	RequestBytes  *int64  `json:"requestBytes,omitempty"`
	ResponseBytes *int64  `json:"responseBytes,omitempty"`
	UserAgent     *string `json:"userAgent,omitempty"`
	ErrorMessage  *string `json:"errorMessage,omitempty"`
	ErrorType     *string `json:"errorType,omitempty"`
	Stack         *string `json:"stack,omitempty"`
}

// DatabaseQueryObservation represents a database query observation
type DatabaseQueryObservation struct {
	Type         string  `json:"type"`
	Subject      string  `json:"subject"`
	Timestamp    HrTime  `json:"timestamp"`
	Duration     HrTime  `json:"duration"`
	ReturnedRows *int64  `json:"returnedRows,omitempty"`
	ErrorMessage *string `json:"errorMessage,omitempty"`
	ErrorType    *string `json:"errorType,omitempty"`
	Stack        *string `json:"stack,omitempty"`
}

// Acknowledgment messages

// InitAck acknowledges successful authorization
type InitAck struct {
	Type string `json:"type"`
}

// ObservedAck acknowledges receipt of an entity or interaction
type ObservedAck struct {
	Type string `json:"type"`
	Hash string `json:"hash"`
}

// ObservationsAck acknowledges receipt of observations
type ObservationsAck struct {
	Type string `json:"type"`
	Seq  int    `json:"seq"`
}
