package scripting

import (
	"strings"
	"testing"
	"twist/internal/api"
)

// Trigger semantics from TWX Script.pas: triggers are one-shot, checked in
// creation order, only the first match fires per line, and textline triggers
// match anywhere in the line (empty pattern = every line).

func TestTextLineTriggerIsOneShot(t *testing.T) {
	serverScript := `expect "ready"
send "ping one*"
send "ping two*"
send "done*"`
	clientScript := `expect "ping one"
expect "ping two"
expect "done"`
	twxScript := `
setTextLineTrigger 1 :hit "ping"
send "ready*"
pause
:hit
echo "HIT"
pause
`
	result := Execute(t, serverScript, clientScript, &api.ConnectOptions{ScriptName: twxScript})

	if got := strings.Count(result.ClientOutput, "HIT"); got != 1 {
		t.Errorf("trigger fired %d times, want 1 (one-shot); output: %q", got, result.ClientOutput)
	}
}

func TestOnlyFirstMatchingTriggerFires(t *testing.T) {
	serverScript := `expect "ready"
send "alpha beta*"
send "beta again*"
send "done*"`
	clientScript := `expect "alpha beta"
expect "beta again"
expect "done"`
	twxScript := `
setTextLineTrigger "a" :first "alpha"
setTextLineTrigger "b" :second "beta"
send "ready*"
pause
:first
echo "FIRST"
pause
:second
echo "SECOND"
pause
`
	result := Execute(t, serverScript, clientScript, &api.ConnectOptions{ScriptName: twxScript})

	out := result.ClientOutput
	if strings.Count(out, "FIRST") != 1 || strings.Count(out, "SECOND") != 1 {
		t.Fatalf("want FIRST and SECOND once each; output: %q", out)
	}
	if strings.Index(out, "FIRST") > strings.Index(out, "SECOND") {
		t.Errorf("SECOND fired before FIRST; only the first matching trigger should fire on 'alpha beta'; output: %q", out)
	}
}

func TestTextLineTriggerMatchesMidLine(t *testing.T) {
	serverScript := `expect "ready"
send "the middle part*"
send "done*"`
	clientScript := `expect "the middle part"
expect "done"`
	twxScript := `
setTextLineTrigger 1 :hit "middle"
send "ready*"
pause
:hit
echo "HIT"
pause
`
	result := Execute(t, serverScript, clientScript, &api.ConnectOptions{ScriptName: twxScript})

	if !strings.Contains(result.ClientOutput, "HIT") {
		t.Errorf("textline trigger should match mid-line; output: %q", result.ClientOutput)
	}
}

func TestTextLineTriggerEmptyPatternMatchesAnyLine(t *testing.T) {
	serverScript := `expect "ready"
send "anything at all*"
send "done*"`
	clientScript := `expect "anything at all"
expect "done"`
	twxScript := `
setTextLineTrigger 1 :hit
send "ready*"
pause
:hit
echo "HIT"
pause
`
	result := Execute(t, serverScript, clientScript, &api.ConnectOptions{ScriptName: twxScript})

	if !strings.Contains(result.ClientOutput, "HIT") {
		t.Errorf("empty-pattern textline trigger should match any line; output: %q", result.ClientOutput)
	}
}

// A trigger that fires while the script is in waitfor must run its handler
// and leave the waitfor pending (TWX keeps FWaitForActive across a trigger
// jump); the script used to hang forever. As in TWX, the jump moves the
// script position, so when the waitfor text arrives execution resumes after
// the handler's pause, not after the original waitfor.
func TestTriggerDuringWaitForRunsAndWaitStillCompletes(t *testing.T) {
	serverScript := `expect "ready"
send "beta line*"
send "gamma line*"
send "done*"`
	clientScript := `expect "beta line"
expect "gamma line"
expect "done"`
	twxScript := `
setTextLineTrigger "t" :hit "beta"
send "ready*"
waitfor "gamma"
echo "AFTER_WAITFOR"
halt
:hit
echo "HIT"
pause
echo "RESUMED"
halt
`
	result := Execute(t, serverScript, clientScript, &api.ConnectOptions{ScriptName: twxScript})

	out := result.ClientOutput
	if !strings.Contains(out, "HIT") {
		t.Errorf("trigger handler didn't run during waitfor; output: %q", out)
	}
	if !strings.Contains(out, "RESUMED") {
		t.Errorf("pending waitfor didn't resume the script after the trigger; output: %q", out)
	}
	if strings.Contains(out, "AFTER_WAITFOR") {
		t.Errorf("resumed at the original waitfor; TWX resumes after the handler's pause; output: %q", out)
	}
}
