package api

import (
	"fmt"
	"sync"

	coreapi "twist/internal/api"
	"twist/internal/log"
)

// Forward declaration - will be defined when we update app.go
type TwistApp interface {
	HandleConnectionStatusChanged(status coreapi.ConnectionStatus, address string)
	HandleConnectionError(err error)
	HandleTerminalData(data []byte)
	HandleScriptStatusChanged(status coreapi.ScriptStatusInfo)
	HandleScriptError(scriptName string, err error)
	HandleDatabaseStateChanged(info coreapi.DatabaseStateInfo)
	HandleCurrentSectorChanged(sectorInfo coreapi.SectorInfo)
	HandlePortUpdated(portInfo coreapi.PortInfo)
	HandleTraderDataUpdated(sectorNumber int, traders []coreapi.TraderInfo)
	HandlePlayerStatsUpdated(stats coreapi.PlayerStatsInfo)
	HandleSectorUpdated(sectorInfo coreapi.SectorInfo)
}

// TuiApiImpl implements TuiAPI as a thin orchestration layer
type TuiApiImpl struct {
	app TwistApp

	// Terminal data queue. Unbounded so the network goroutine never blocks
	// and output is never dropped (dropping cut ANSI sequences mid-stream).
	queueMu  sync.Mutex
	queue    [][]byte
	dataWake chan struct{}

	shutdownCh chan struct{}
}

// NewTuiAPI creates a new TuiAPI implementation
func NewTuiAPI(app TwistApp) coreapi.TuiAPI {
	impl := &TuiApiImpl{
		app:        app,
		dataWake:   make(chan struct{}, 1),
		shutdownCh: make(chan struct{}),
	}

	// Start single processing goroutine
	go impl.processDataLoop()

	return impl
}

// Thin orchestration methods - all one-liners calling app directly
// All methods MUST return immediately using goroutines for async work
func (tui *TuiApiImpl) OnConnectionStatusChanged(status coreapi.ConnectionStatus, address string) {
	go tui.app.HandleConnectionStatusChanged(status, address)
}

func (tui *TuiApiImpl) OnConnectionError(err error) {
	go tui.app.HandleConnectionError(err)
}

func (tui *TuiApiImpl) OnData(data []byte) {
	// Log raw data chunks for debugging
	log.LogDataChunk("<", data)

	// Copy data and send to processing channel
	dataCopy := make([]byte, len(data))
	copy(dataCopy, data)

	tui.enqueue(dataCopy)
}

func (tui *TuiApiImpl) enqueue(data []byte) {
	tui.queueMu.Lock()
	tui.queue = append(tui.queue, data)
	tui.queueMu.Unlock()

	// Wake the processor; a pending wake-up is enough
	select {
	case tui.dataWake <- struct{}{}:
	default:
	}
}

// Script event methods - all one-liners calling app directly
func (tui *TuiApiImpl) OnScriptStatusChanged(status coreapi.ScriptStatusInfo) {
	go tui.app.HandleScriptStatusChanged(status)
}

func (tui *TuiApiImpl) OnScriptError(scriptName string, err error) {
	// Route through the terminal data queue so the message stays in order
	// with server output
	tui.enqueue([]byte(fmt.Sprintf("\r\nScript error in %s: %s\r\n", scriptName, err.Error())))
}

// Database event methods - database loading/unloading handler
func (tui *TuiApiImpl) OnDatabaseStateChanged(info coreapi.DatabaseStateInfo) {
	go tui.app.HandleDatabaseStateChanged(info)
}

// Game state event methods - simple sector change handler
func (tui *TuiApiImpl) OnCurrentSectorChanged(sectorInfo coreapi.SectorInfo) {
	go tui.app.HandleCurrentSectorChanged(sectorInfo)
}

// Port update event handler - detailed port information updates
func (tui *TuiApiImpl) OnPortUpdated(portInfo coreapi.PortInfo) {
	go tui.app.HandlePortUpdated(portInfo)
}

// Trader data event handler - called when trader information is captured
func (tui *TuiApiImpl) OnTraderDataUpdated(sectorNumber int, traders []coreapi.TraderInfo) {
	go tui.app.HandleTraderDataUpdated(sectorNumber, traders)
}

// Player statistics event handler - called when player stats are updated
func (tui *TuiApiImpl) OnPlayerStatsUpdated(stats coreapi.PlayerStatsInfo) {
	go tui.app.HandlePlayerStatsUpdated(stats)
}

// Sector update event handler - called when sector data is updated (e.g. from etherprobe)
func (tui *TuiApiImpl) OnSectorUpdated(sectorInfo coreapi.SectorInfo) {
	go tui.app.HandleSectorUpdated(sectorInfo)
}

// processDataLoop runs in a single goroutine to process all terminal data sequentially
func (tui *TuiApiImpl) processDataLoop() {
	for {
		select {
		case <-tui.dataWake:
		case <-tui.shutdownCh:
			return
		}

		tui.queueMu.Lock()
		batch := tui.queue
		tui.queue = nil
		tui.queueMu.Unlock()

		for _, data := range batch {
			// Process data sequentially - no race conditions possible
			func() {
				defer func() {
					if r := recover(); r != nil {
						log.Error("PANIC recovered in TUI data processing", "function", "run", "error", r)
					}
				}()
				tui.app.HandleTerminalData(data)
			}()
		}
	}
}
