package network

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/coder/websocket"
)

func TestRequestReturnsStatusBodyAndHeaders(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("X-Infrared-Test"); got != "yes" {
			t.Errorf("request header = %q, want yes", got)
		}
		if got := r.Method; got != http.MethodPost {
			t.Errorf("method = %q, want POST", got)
		}
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Errorf("read request body: %v", err)
		}
		if got := string(body); got != "payload" {
			t.Errorf("request body = %q, want payload", got)
		}
		w.Header().Set("Content-Type", "text/plain")
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte("created"))
	}))
	defer server.Close()

	response, err := NewClient().RequestWithHeaders(
		http.MethodPost,
		server.URL,
		"payload",
		map[string]string{"X-Infrared-Test": "yes"},
	)
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	if response.StatusCode != http.StatusCreated || !response.OK {
		t.Fatalf("unexpected response status: %#v", response)
	}
	if response.Body != "created" {
		t.Fatalf("body = %q, want created", response.Body)
	}
	if !strings.Contains(response.Headers["Content-Type"], "text/plain") {
		t.Fatalf("content-type header missing: %#v", response.Headers)
	}
}

func TestRequestRejectsUnsupportedURLSchemes(t *testing.T) {
	_, err := NewClient().Get("file:///etc/passwd")
	if err == nil || !strings.Contains(err.Error(), "http or https") {
		t.Fatalf("expected unsupported scheme error, got %v", err)
	}
}

func TestRequestLimitsResponseSize(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(strings.Repeat("x", maxResponseBytes+1)))
	}))
	defer server.Close()

	_, err := NewClient().Get(server.URL)
	if err == nil || !strings.Contains(err.Error(), "response exceeds") {
		t.Fatalf("expected response size limit error, got %v", err)
	}
}

func TestWebSocketEcho(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		connection, err := websocket.Accept(w, r, nil)
		if err != nil {
			t.Errorf("accept websocket: %v", err)
			return
		}
		defer connection.CloseNow()

		messageType, payload, err := connection.Read(r.Context())
		if err != nil {
			t.Errorf("read websocket: %v", err)
			return
		}
		if err := connection.Write(r.Context(), messageType, payload); err != nil {
			t.Errorf("write websocket: %v", err)
		}
	}))
	defer server.Close()

	client := NewClient()
	defer client.Close()

	socketURL := "ws" + strings.TrimPrefix(server.URL, "http")
	socket, err := client.Connect(socketURL)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer socket.Close()

	if err := socket.Write("infrared"); err != nil {
		t.Fatalf("write: %v", err)
	}
	messageType, payload, err := socket.ReadMessage()
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if messageType != "text" || payload != "infrared" {
		t.Fatalf("message = (%q, %q), want (text, infrared)", messageType, payload)
	}
}

func TestWebSocketRejectsHTTPURL(t *testing.T) {
	_, err := NewClient().Connect("https://example.com")
	if err == nil || !strings.Contains(err.Error(), "ws or wss") {
		t.Fatalf("expected unsupported websocket scheme error, got %v", err)
	}
}

func TestWebSocketClosedState(t *testing.T) {
	socket := &WebSocket{}
	if err := socket.Write("x"); err == nil {
		t.Fatal("expected write on uninitialized websocket to fail")
	}
	if _, err := socket.Read(); err == nil {
		t.Fatal("expected read on uninitialized websocket to fail")
	}
	if err := socket.Close(); err != nil {
		t.Fatalf("close uninitialized websocket: %v", err)
	}
}

func ExampleClient_Get() {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "hello")
	}))
	defer server.Close()

	response, err := NewClient().Get(server.URL)
	if err != nil {
		panic(err)
	}
	fmt.Println(response.Body)
	// Output: hello
}

func TestWebSocketConnectWithHeaders(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer test-token" {
			t.Errorf("authorization header = %q", got)
			http.Error(w, "missing authorization", http.StatusUnauthorized)
			return
		}
		connection, err := websocket.Accept(w, r, nil)
		if err != nil {
			t.Errorf("accept websocket: %v", err)
			return
		}
		defer connection.CloseNow()

		messageType, payload, err := connection.Read(r.Context())
		if err != nil {
			t.Errorf("read websocket: %v", err)
			return
		}
		if err := connection.Write(r.Context(), messageType, payload); err != nil {
			t.Errorf("write websocket: %v", err)
		}
	}))
	defer server.Close()

	client := NewClient()
	defer client.Close()
	socketURL := "ws" + strings.TrimPrefix(server.URL, "http")
	socket, err := client.ConnectWithHeaders(socketURL, map[string]string{
		"Authorization": "Bearer test-token",
	})
	if err != nil {
		t.Fatalf("connect with headers: %v", err)
	}
	defer socket.Close()

	if err := socket.SetReadLimit(1024); err != nil {
		t.Fatalf("set read limit: %v", err)
	}
	if err := socket.WriteText("authenticated"); err != nil {
		t.Fatalf("write: %v", err)
	}
	messageType, payload, err := socket.ReadMessage()
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if messageType != "text" || payload != "authenticated" {
		t.Fatalf("echo = (%q, %q)", messageType, payload)
	}
}

func TestWebSocketReadLimitBounds(t *testing.T) {
	socket := &WebSocket{}
	if err := socket.SetReadLimit(1024); err == nil {
		t.Fatal("expected setting read limit on a closed connection to fail")
	}
}
