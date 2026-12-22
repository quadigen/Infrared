package network

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"
)

const (
	defaultRequestTimeout    = 30 * time.Second
	webSocketTimeout         = 60 * time.Second
	maxResponseBytes         = 16 << 20
	maxWebSocketMessageBytes = 16 << 20
)

type Client struct {
	httpClient *http.Client

	asyncMu       sync.Mutex
	asyncRequests map[string]*asyncRequest
	nextAsyncID   atomic.Uint64
}

type asyncRequest struct {
	mu       sync.RWMutex
	done     bool
	response *Response
	err      error
}

// AsyncResponse is the pollable result of an asynchronous HTTP request.
type AsyncResponse struct {
	Done       bool              `luau:"done"`
	StatusCode int               `luau:"statusCode"`
	Status     string            `luau:"status"`
	OK         bool              `luau:"ok"`
	Body       string            `luau:"body"`
	Headers    map[string]string `luau:"headers"`
	Error      string            `luau:"error"`
}

type Response struct {
	StatusCode int               `luau:"statusCode"`
	Status     string            `luau:"status"`
	OK         bool              `luau:"ok"`
	Body       string            `luau:"body"`
	Headers    map[string]string `luau:"headers"`
}

func NewClient() *Client {
	return &Client{
		httpClient:    &http.Client{Timeout: defaultRequestTimeout},
		asyncRequests: make(map[string]*asyncRequest),
	}
}

func (client *Client) Get(rawURL string) (*Response, error) {
	return client.Request(http.MethodGet, rawURL, "")
}

func (client *Client) Post(rawURL, body string) (*Response, error) {
	return client.Request(http.MethodPost, rawURL, body)
}

func (client *Client) Put(rawURL, body string) (*Response, error) {
	return client.Request(http.MethodPut, rawURL, body)
}

func (client *Client) Delete(rawURL string) (*Response, error) {
	return client.Request(http.MethodDelete, rawURL, "")
}

// DecodeJSON parses a JSON document into Luau-compatible maps, arrays, and
// primitive values. It is intentionally available on the networking module so
// HTTP clients can inspect JSON responses without adding a separate dependency.
func (client *Client) DecodeJSON(raw string) (any, error) {
	var value any
	decoder := json.NewDecoder(strings.NewReader(raw))
	if err := decoder.Decode(&value); err != nil {
		return nil, fmt.Errorf("net: decode JSON: %w", err)
	}
	return value, nil
}

func (client *Client) Request(method, rawURL, body string) (*Response, error) {
	return client.RequestWithHeaders(method, rawURL, body, nil)
}

// RequestAsync starts an HTTP request on a background goroutine and returns
// an identifier that can be passed to PollAsync. It never blocks the caller
// while waiting for DNS, TLS, network I/O, or response-body reads.
func (client *Client) RequestAsync(method, rawURL, body string) (string, error) {
	return client.RequestAsyncWithHeaders(method, rawURL, body, nil)
}

// RequestAsyncWithHeaders is the asynchronous counterpart to
// RequestWithHeaders. The returned request identifier remains valid until its
// completed result is consumed with PollAsync.
func (client *Client) RequestAsyncWithHeaders(method, rawURL, body string, headers map[string]string) (string, error) {
	if client == nil || client.httpClient == nil {
		return "", fmt.Errorf("net: client is not initialized")
	}
	if strings.TrimSpace(method) == "" {
		return "", fmt.Errorf("net: HTTP method cannot be empty")
	}
	if err := validateHTTPURL(rawURL); err != nil {
		return "", err
	}
	if len(body) > maxResponseBytes {
		return "", fmt.Errorf("net: request body exceeds %d bytes", maxResponseBytes)
	}

	id := fmt.Sprintf("request-%d", client.nextAsyncID.Add(1))
	job := &asyncRequest{}
	client.asyncMu.Lock()
	if client.asyncRequests == nil {
		client.asyncRequests = make(map[string]*asyncRequest)
	}
	client.asyncRequests[id] = job
	client.asyncMu.Unlock()

	copiedHeaders := make(map[string]string, len(headers))
	for name, value := range headers {
		copiedHeaders[name] = value
	}

	go func() {
		response, err := client.RequestWithHeaders(method, rawURL, body, copiedHeaders)
		job.mu.Lock()
		job.response = response
		job.err = err
		job.done = true
		job.mu.Unlock()
	}()

	return id, nil
}

// PollAsync returns immediately. done is false while the request is in flight.
// Once done is true, the result is consumed and the identifier is released.
func (client *Client) PollAsync(id string) (*AsyncResponse, error) {
	if client == nil {
		return nil, fmt.Errorf("net: client is not initialized")
	}

	client.asyncMu.Lock()
	job := client.asyncRequests[id]
	client.asyncMu.Unlock()
	if job == nil {
		return nil, fmt.Errorf("net: unknown or already consumed async request %q", id)
	}

	job.mu.RLock()
	result := &AsyncResponse{Done: job.done}
	if !job.done {
		job.mu.RUnlock()
		return result, nil
	}
	if job.err != nil {
		result.Error = job.err.Error()
	}
	if job.response != nil {
		result.StatusCode = job.response.StatusCode
		result.Status = job.response.Status
		result.OK = job.response.OK
		result.Body = job.response.Body
		result.Headers = job.response.Headers
	}
	job.mu.RUnlock()

	client.asyncMu.Lock()
	delete(client.asyncRequests, id)
	client.asyncMu.Unlock()
	return result, nil
}

func (client *Client) RequestWithHeaders(method, rawURL, body string, headers map[string]string) (*Response, error) {
	if client == nil || client.httpClient == nil {
		return nil, fmt.Errorf("net: client is not initialized")
	}
	if strings.TrimSpace(method) == "" {
		return nil, fmt.Errorf("net: HTTP method cannot be empty")
	}
	if err := validateHTTPURL(rawURL); err != nil {
		return nil, err
	}
	if len(body) > maxResponseBytes {
		return nil, fmt.Errorf("net: request body exceeds %d bytes", maxResponseBytes)
	}

	request, err := http.NewRequest(method, rawURL, strings.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("net: create request: %w", err)
	}
	for name, value := range headers {
		request.Header.Set(name, value)
	}

	response, err := client.httpClient.Do(request)
	if err != nil {
		return nil, fmt.Errorf("net: request failed: %w", err)
	}
	defer response.Body.Close()

	data, err := io.ReadAll(io.LimitReader(response.Body, maxResponseBytes+1))
	if err != nil {
		return nil, fmt.Errorf("net: read response: %w", err)
	}
	if len(data) > maxResponseBytes {
		return nil, fmt.Errorf("net: response exceeds the %d byte limit", maxResponseBytes)
	}

	responseHeaders := make(map[string]string, len(response.Header))
	for name, values := range response.Header {
		responseHeaders[name] = strings.Join(values, ", ")
	}

	return &Response{
		StatusCode: response.StatusCode,
		Status:     response.Status,
		OK:         response.StatusCode >= 200 && response.StatusCode < 300,
		Body:       string(data),
		Headers:    responseHeaders,
	}, nil
}

func (client *Client) Connect(rawURL string) (*WebSocket, error) {
	return client.ConnectWithHeaders(rawURL, nil)
}

func (client *Client) ConnectWithHeaders(rawURL string, headers map[string]string) (*WebSocket, error) {
	if client == nil || client.httpClient == nil {
		return nil, fmt.Errorf("net: client is not initialized")
	}
	if err := validateWebSocketURL(rawURL); err != nil {
		return nil, err
	}

	httpHeaders := make(http.Header, len(headers))
	for name, value := range headers {
		httpHeaders.Set(name, value)
	}

	ctx, cancel := context.WithTimeout(context.Background(), defaultRequestTimeout)
	defer cancel()

	connection, _, err := websocket.Dial(ctx, rawURL, &websocket.DialOptions{
		HTTPClient: client.httpClient,
		HTTPHeader: httpHeaders,
	})
	if err != nil {
		return nil, fmt.Errorf("net: websocket connection failed: %w", err)
	}
	connection.SetReadLimit(maxWebSocketMessageBytes)

	return &WebSocket{connection: connection}, nil
}

func (client *Client) Close() {
	if client != nil && client.httpClient != nil {
		client.httpClient.CloseIdleConnections()
	}
}

type WebSocket struct {
	connection *websocket.Conn
	closed     atomic.Bool
}

func (socket *WebSocket) Read() (string, error) {
	_, payload, err := socket.ReadMessage()
	return payload, err
}

func (socket *WebSocket) ReadMessage() (string, string, error) {
	return socket.ReadMessageWithTimeout(int(webSocketTimeout / time.Millisecond))
}

func (socket *WebSocket) ReadMessageWithTimeout(timeoutMilliseconds int) (string, string, error) {
	if socket == nil || socket.connection == nil || socket.closed.Load() {
		return "", "", fmt.Errorf("net: websocket is closed")
	}
	if timeoutMilliseconds < 0 {
		return "", "", fmt.Errorf("net: websocket read timeout cannot be negative")
	}
	maxTimeoutMilliseconds := int64((time.Duration(1<<63 - 1)) / time.Millisecond)
	if int64(timeoutMilliseconds) > maxTimeoutMilliseconds {
		return "", "", fmt.Errorf("net: websocket read timeout is too large")
	}

	ctx := context.Background()
	cancel := func() {}
	if timeoutMilliseconds > 0 {
		ctx, cancel = context.WithTimeout(ctx, time.Duration(timeoutMilliseconds)*time.Millisecond)
	}
	defer cancel()

	messageType, payload, err := socket.connection.Read(ctx)
	if err != nil {
		return "", "", fmt.Errorf("net: websocket read failed: %w", err)
	}
	if messageType == websocket.MessageText {
		return "text", string(payload), nil
	}
	return "binary", string(payload), nil
}

func (socket *WebSocket) Write(message string) error {
	return socket.WriteText(message)
}

func (socket *WebSocket) WriteText(message string) error {
	if socket == nil || socket.connection == nil || socket.closed.Load() {
		return fmt.Errorf("net: websocket is closed")
	}

	ctx, cancel := context.WithTimeout(context.Background(), webSocketTimeout)
	defer cancel()

	if err := socket.connection.Write(ctx, websocket.MessageText, []byte(message)); err != nil {
		return fmt.Errorf("net: websocket write failed: %w", err)
	}
	return nil
}

func (socket *WebSocket) WriteBinary(message []byte) error {
	if socket == nil || socket.connection == nil || socket.closed.Load() {
		return fmt.Errorf("net: websocket is closed")
	}

	ctx, cancel := context.WithTimeout(context.Background(), webSocketTimeout)
	defer cancel()

	if err := socket.connection.Write(ctx, websocket.MessageBinary, message); err != nil {
		return fmt.Errorf("net: websocket write failed: %w", err)
	}
	return nil
}

func (socket *WebSocket) SetReadLimit(limit int64) error {
	if socket == nil || socket.connection == nil || socket.closed.Load() {
		return fmt.Errorf("net: websocket is closed")
	}
	if limit <= 0 || limit > maxWebSocketMessageBytes {
		return fmt.Errorf("net: websocket read limit must be between 1 and %d bytes", maxWebSocketMessageBytes)
	}
	socket.connection.SetReadLimit(limit)
	return nil
}

func (socket *WebSocket) Ping() error {
	if socket == nil || socket.connection == nil || socket.closed.Load() {
		return fmt.Errorf("net: websocket is closed")
	}

	ctx, cancel := context.WithTimeout(context.Background(), webSocketTimeout)
	defer cancel()

	if err := socket.connection.Ping(ctx); err != nil {
		return fmt.Errorf("net: websocket ping failed: %w", err)
	}
	return nil
}

func (socket *WebSocket) Close() error {
	return socket.CloseWithStatus(int(websocket.StatusNormalClosure), "")
}

func (socket *WebSocket) CloseWithStatus(code int, reason string) error {
	if socket == nil || socket.connection == nil || socket.closed.Load() {
		return nil
	}
	if len(reason) > 123 {
		return fmt.Errorf("net: websocket close reason exceeds 123 bytes")
	}
	if !socket.closed.CompareAndSwap(false, true) {
		return nil
	}
	if err := socket.connection.Close(websocket.StatusCode(code), reason); err != nil {
		return fmt.Errorf("net: websocket close failed: %w", err)
	}
	return nil
}

func validateHTTPURL(rawURL string) error {
	parsed, err := url.ParseRequestURI(rawURL)
	if err != nil {
		return fmt.Errorf("net: invalid URL: %w", err)
	}
	if (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return fmt.Errorf("net: URL must use http or https")
	}
	return nil
}

func validateWebSocketURL(rawURL string) error {
	parsed, err := url.ParseRequestURI(rawURL)
	if err != nil {
		return fmt.Errorf("net: invalid WebSocket URL: %w", err)
	}
	if (parsed.Scheme != "ws" && parsed.Scheme != "wss") || parsed.Host == "" {
		return fmt.Errorf("net: WebSocket URL must use ws or wss")
	}
	return nil
}
