package api

import (
	"errors"
	"sync"

	coreapi "twist/internal/api"
	"twist/internal/api/factory"
	"twist/internal/log"
)

// ProxyClient manages ProxyAPI connections for TUI. It is used from the UI
// thread, connect goroutines and panel animation, so access is locked.
type ProxyClient struct {
	mu         sync.RWMutex
	currentAPI coreapi.ProxyAPI // Current active connection (nil if disconnected)
}

// NewProxyClient creates a new proxy client
func NewProxyClient() *ProxyClient {
	return &ProxyClient{}
}

func (pc *ProxyClient) Connect(address string, tuiAPI coreapi.TuiAPI) error {
	return pc.ConnectWithScript(address, tuiAPI, "")
}

func (pc *ProxyClient) ConnectWithScript(address string, tuiAPI coreapi.TuiAPI, scriptName string) error {
	// Close any existing connection first so two proxies never feed the same TUI
	if err := pc.Disconnect(); err != nil {
		log.Warn("Error closing previous connection", "error", err)
	}

	connectOpts := &coreapi.ConnectOptions{ScriptName: scriptName}
	proxyAPI := factory.Connect(address, tuiAPI, connectOpts)
	if proxyAPI == nil {
		// Failure already reported via tuiAPI.OnConnectionError
		return nil
	}

	pc.mu.Lock()
	pc.currentAPI = proxyAPI
	pc.mu.Unlock()
	return nil
}

func (pc *ProxyClient) Disconnect() error {
	pc.mu.Lock()
	current := pc.currentAPI
	pc.currentAPI = nil
	pc.mu.Unlock()

	if current == nil {
		return nil
	}
	return current.Disconnect()
}

func (pc *ProxyClient) IsConnected() bool {
	current := pc.GetCurrentAPI()
	return current != nil && current.IsConnected()
}

func (pc *ProxyClient) SendData(data []byte) error {
	current := pc.GetCurrentAPI()
	if current == nil {
		return errors.New("not connected")
	}
	return current.SendData(data)
}

func (pc *ProxyClient) GetCurrentAPI() coreapi.ProxyAPI {
	pc.mu.RLock()
	defer pc.mu.RUnlock()
	return pc.currentAPI
}
