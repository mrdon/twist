package factory

import (
	"fmt"
	"net"
	"strings"
	"time"
	"twist/internal/api"
	"twist/internal/proxy"
)

// Connect creates a new proxy instance and returns a connected ProxyAPI.
// On dial failure it reports via tuiAPI.OnConnectionError and returns nil.
func Connect(address string, tuiAPI api.TuiAPI, options ...*api.ConnectOptions) api.ProxyAPI {
	// Validate input parameters
	if tuiAPI == nil {
		panic("tuiAPI cannot be nil")
	}
	if address == "" {
		panic("address cannot be empty")
	}

	// Parse options
	var opts *api.ConnectOptions
	if len(options) > 0 && options[0] != nil {
		opts = options[0]
	} else {
		opts = &api.ConnectOptions{}
	}

	// Parse address (default to telnet port if not specified)
	if !strings.Contains(address, ":") {
		address = address + ":23"
	}

	// Establish network connection (blocking)
	conn, err := net.DialTimeout("tcp", address, 15*time.Second)
	if err != nil {
		tuiAPI.OnConnectionError(fmt.Errorf("failed to connect to %s: %w", address, err))
		return nil
	}

	// Create proxy with established connection
	proxyInstance := proxy.New(conn, address, tuiAPI, opts)
	
	// Notify TUI of successful connection
	tuiAPI.OnConnectionStatusChanged(api.ConnectionStatusConnected, address)
	
	// Return connected proxy instance
	return proxyInstance
}
