package triggers

import (
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"twist/internal/log"
	"twist/internal/proxy/scripting/types"
)

// Manager manages one script's triggers with TWX semantics (Script.pas
// CheckTriggers): triggers are checked in the order they were created, only
// the first match fires, and a fired trigger's lifecycle is consumed (the
// default lifecycle of 1 makes triggers one-shot).
type Manager struct {
	triggers map[string]types.TriggerInterface
	order    []string // trigger IDs in creation order
	mutex    sync.RWMutex
	vm       types.VMInterface
	nextID   int
}

// NewManager creates a new trigger manager
func NewManager(vm types.VMInterface) *Manager {
	return &Manager{
		triggers: make(map[string]types.TriggerInterface),
		vm:       vm,
		nextID:   1,
	}
}

// AddTrigger adds a trigger. Like TWX, reusing a live trigger name is an error.
func (m *Manager) AddTrigger(trigger types.TriggerInterface) error {
	m.mutex.Lock()
	defer m.mutex.Unlock()

	id := trigger.GetID()
	if _, exists := m.triggers[id]; exists {
		return fmt.Errorf("Trigger already exists: '%s'", id)
	}
	m.triggers[id] = trigger
	m.order = append(m.order, id)
	log.Debug("TRIGGER REGISTERED", "id", id, "type", trigger.GetType(), "pattern", trigger.GetValue(), "label", trigger.GetLabel())
	return nil
}

// RemoveTrigger removes a trigger by ID
func (m *Manager) RemoveTrigger(id string) error {
	m.mutex.Lock()
	defer m.mutex.Unlock()
	m.removeLocked(id)
	return nil
}

func (m *Manager) removeLocked(id string) {
	if _, exists := m.triggers[id]; !exists {
		return
	}
	delete(m.triggers, id)
	for i, oid := range m.order {
		if oid == id {
			m.order = append(m.order[:i], m.order[i+1:]...)
			break
		}
	}
}

// RemoveAllTriggers removes all triggers
func (m *Manager) RemoveAllTriggers() error {
	m.mutex.Lock()
	defer m.mutex.Unlock()

	m.triggers = make(map[string]types.TriggerInterface)
	m.order = nil
	return nil
}

// GetTrigger gets a trigger by ID
func (m *Manager) GetTrigger(id string) types.TriggerInterface {
	m.mutex.RLock()
	defer m.mutex.RUnlock()

	return m.triggers[id]
}

// GetAllTriggers returns all triggers
func (m *Manager) GetAllTriggers() map[string]types.TriggerInterface {
	m.mutex.RLock()
	defer m.mutex.RUnlock()

	result := make(map[string]types.TriggerInterface)
	for k, v := range m.triggers {
		result[k] = v
	}
	return result
}

// ordered returns the active triggers of a type in creation order
func (m *Manager) ordered(triggerType types.TriggerType) []types.TriggerInterface {
	m.mutex.RLock()
	defer m.mutex.RUnlock()

	result := make([]types.TriggerInterface, 0, len(m.order))
	for _, id := range m.order {
		if t := m.triggers[id]; t != nil && t.GetType() == triggerType && t.IsActive() {
			result = append(result, t)
		}
	}
	return result
}

// consumeLifeCycle decrements a fired trigger's lifecycle and removes it when
// it reaches zero. Done before the handler runs, as in TWX, so the handler can
// re-register a trigger with the same name.
func (m *Manager) consumeLifeCycle(trigger types.TriggerInterface) {
	lc, ok := trigger.(interface{ DecrementLifeCycle() int })
	if !ok || trigger.GetLifeCycle() <= 0 {
		return
	}
	if lc.DecrementLifeCycle() <= 0 {
		m.RemoveTrigger(trigger.GetID())
	}
}

// fireFirst fires the first matching trigger of a type. Returns whether one fired.
func (m *Manager) fireFirst(triggerType types.TriggerType, text string) (bool, error) {
	for _, trigger := range m.ordered(triggerType) {
		if !trigger.Matches(text) {
			continue
		}
		log.Debug("TRIGGER FIRED", "id", trigger.GetID(), "type", triggerType, "pattern", trigger.GetValue())
		m.consumeLifeCycle(trigger)
		return true, trigger.Execute(m.vm)
	}
	return false, nil
}

// ProcessText fires the first matching text trigger
func (m *Manager) ProcessText(text string) (bool, error) {
	return m.fireFirst(types.TriggerText, text)
}

// ProcessTextLine fires the first matching text line trigger.
// Returns (matched, error) - matched=true if a TextLineTrigger fired
func (m *Manager) ProcessTextLine(line string) (bool, error) {
	return m.fireFirst(types.TriggerTextLine, line)
}

// ProcessTextOut fires the first matching text out trigger
func (m *Manager) ProcessTextOut(text string) (bool, error) {
	return m.fireFirst(types.TriggerTextOut, text)
}

// ProcessEvent fires the first matching event trigger
func (m *Manager) ProcessEvent(eventName string) error {
	_, err := m.fireFirst(types.TriggerEvent, eventName)
	return err
}

// ProcessDelayTriggers fires delay triggers whose time has elapsed
func (m *Manager) ProcessDelayTriggers() error {
	for _, trigger := range m.ordered(types.TriggerDelay) {
		if trigger.Matches("") { // Delay triggers don't need input text
			// Delay triggers are one-shot
			m.RemoveTrigger(trigger.GetID())
			if err := trigger.Execute(m.vm); err != nil {
				return err
			}
		}
	}
	return nil
}

// SetTextTrigger creates a text trigger
func (m *Manager) SetTextTrigger(pattern, response, label string) (string, error) {
	id := m.generateID()

	trigger := &types.TextTrigger{
		BaseTrigger: types.BaseTrigger{
			ID:        id,
			Type:      types.TriggerText,
			Label:     label,
			Value:     pattern,
			Response:  response,
			Active:    true,
			LifeCycle: 1, // One-shot, like TWX CreateTrigger
		},
	}

	return id, m.AddTrigger(trigger)
}

// SetTextLineTrigger creates a text line trigger
func (m *Manager) SetTextLineTrigger(pattern, response, label string) (string, error) {
	id := m.generateID()

	trigger := &types.TextLineTrigger{
		BaseTrigger: types.BaseTrigger{
			ID:        id,
			Type:      types.TriggerTextLine,
			Label:     label,
			Value:     pattern,
			Response:  response,
			Active:    true,
			LifeCycle: 1, // One-shot, like TWX CreateTrigger
		},
	}

	return id, m.AddTrigger(trigger)
}

// SetTextOutTrigger creates a text out trigger
func (m *Manager) SetTextOutTrigger(pattern, response, label string) (string, error) {
	id := m.generateID()

	trigger := &types.TextOutTrigger{
		BaseTrigger: types.BaseTrigger{
			ID:        id,
			Type:      types.TriggerTextOut,
			Label:     label,
			Value:     pattern,
			Response:  response,
			Active:    true,
			LifeCycle: 1, // One-shot, like TWX CreateTrigger
		},
	}

	return id, m.AddTrigger(trigger)
}

// SetDelayTrigger creates a delay trigger
func (m *Manager) SetDelayTrigger(delayMs float64, label string) (string, error) {
	id := m.generateID()
	delay := time.Duration(delayMs) * time.Millisecond

	trigger := &types.DelayTrigger{
		BaseTrigger: types.BaseTrigger{
			ID:        id,
			Type:      types.TriggerDelay,
			Label:     label,
			Value:     strconv.FormatFloat(delayMs, 'f', -1, 64),
			Active:    true,
			LifeCycle: 1, // One-shot
		},
		Delay:     delay,
		StartTime: time.Now(),
	}

	// Set up timer
	trigger.Timer = time.AfterFunc(delay, func() {
		// Timer expired, trigger can now match
	})

	return id, m.AddTrigger(trigger)
}

// SetEventTrigger creates an event trigger
func (m *Manager) SetEventTrigger(eventName, response, label string) (string, error) {
	id := m.generateID()

	trigger := &types.EventTrigger{
		BaseTrigger: types.BaseTrigger{
			ID:        id,
			Type:      types.TriggerEvent,
			Label:     label,
			Value:     eventName,
			Response:  response,
			Active:    true,
			LifeCycle: 1, // One-shot, like TWX CreateTrigger
		},
		EventName: eventName,
	}

	return id, m.AddTrigger(trigger)
}

// SetAutoTrigger creates an auto trigger
func (m *Manager) SetAutoTrigger(pattern, response string, persistent bool) (string, error) {
	id := m.generateID()

	lifecycle := 1 // One-shot
	if persistent {
		lifecycle = -1 // Permanent
	}

	trigger := &types.AutoTrigger{
		BaseTrigger: types.BaseTrigger{
			ID:        id,
			Type:      types.TriggerAuto,
			Value:     pattern,
			Response:  response,
			Active:    true,
			LifeCycle: lifecycle,
		},
		Persistent: persistent,
	}

	return id, m.AddTrigger(trigger)
}

// SetAutoTextTrigger creates an auto text trigger
func (m *Manager) SetAutoTextTrigger(pattern, response string, persistent bool) (string, error) {
	id := m.generateID()

	lifecycle := 1 // One-shot
	if persistent {
		lifecycle = -1 // Permanent
	}

	trigger := &types.AutoTextTrigger{
		BaseTrigger: types.BaseTrigger{
			ID:        id,
			Type:      types.TriggerAutoText,
			Value:     pattern,
			Response:  response,
			Active:    true,
			LifeCycle: lifecycle,
		},
		Persistent: persistent,
	}

	return id, m.AddTrigger(trigger)
}

// generateID generates a unique trigger ID
func (m *Manager) generateID() string {
	id := fmt.Sprintf("trigger_%d", m.nextID)
	m.nextID++
	return id
}

// HasTriggers returns true if there are active triggers
func (m *Manager) HasTriggers() bool {
	m.mutex.RLock()
	defer m.mutex.RUnlock()

	for _, trigger := range m.triggers {
		if trigger.IsActive() {
			return true
		}
	}
	return false
}

// GetTriggersByType returns all triggers of a specific type
func (m *Manager) GetTriggersByType(triggerType types.TriggerType) []types.TriggerInterface {
	m.mutex.RLock()
	defer m.mutex.RUnlock()

	result := make([]types.TriggerInterface, 0)
	for _, trigger := range m.triggers {
		if trigger.GetType() == triggerType && trigger.IsActive() {
			result = append(result, trigger)
		}
	}
	return result
}

// ActivateTrigger activates a trigger by ID
func (m *Manager) ActivateTrigger(id string) error {
	m.mutex.Lock()
	defer m.mutex.Unlock()

	trigger, exists := m.triggers[id]
	if !exists {
		return fmt.Errorf("trigger not found: %s", id)
	}

	trigger.SetActive(true)
	return nil
}

// DeactivateTrigger deactivates a trigger by ID
func (m *Manager) DeactivateTrigger(id string) error {
	m.mutex.Lock()
	defer m.mutex.Unlock()

	trigger, exists := m.triggers[id]
	if !exists {
		return fmt.Errorf("trigger not found: %s", id)
	}

	trigger.SetActive(false)
	return nil
}

// GetTriggerCount returns the number of active triggers
func (m *Manager) GetTriggerCount() int {
	m.mutex.RLock()
	defer m.mutex.RUnlock()

	count := 0
	for _, trigger := range m.triggers {
		if trigger.IsActive() {
			count++
		}
	}
	return count
}

// ListTriggers returns a formatted list of all triggers
func (m *Manager) ListTriggers() string {
	m.mutex.RLock()
	defer m.mutex.RUnlock()

	var result strings.Builder
	result.WriteString("Active Triggers:\n")

	for id, trigger := range m.triggers {
		if trigger.IsActive() {
			result.WriteString(fmt.Sprintf("ID: %s, Type: %d, Pattern: %s, Label: %s\n",
				id, trigger.GetType(), trigger.GetValue(), trigger.GetLabel()))
		}
	}

	if result.Len() == len("Active Triggers:\n") {
		result.WriteString("No active triggers.\n")
	}

	return result.String()
}
