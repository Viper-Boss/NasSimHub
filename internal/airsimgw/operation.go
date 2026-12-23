package airsimgw

import (
	"context"
	"errors"
	"net/http"

	"github.com/human-agent65535/modemdeck/internal/airsimproto"
)

const maxDialOperations = 256

// dialOperation remembers which call one dial request created. The app asks
// for it (once, read-only) when the dial response was lost on the way, and
// then adopts the call instead of leaving it running unattended.
type dialOperation struct {
	pairingID, operationID string
	callID                 string // empty while the outcome is not known
}

func (g *Gateway) findOperationLocked(pairingID, operationID string) int {
	for index := range g.operations {
		if g.operations[index].pairingID == pairingID && g.operations[index].operationID == operationID {
			return index
		}
	}
	return -1
}

// beginOperation records a dial about to be made; the returned function
// records how it went. A dial NasSimHub refused is forgotten again: the app
// then keeps showing the original error, which says why.
func (g *Gateway) beginOperation(pairingID, operationID string) func(callID string, err error) {
	if !validOperationID(operationID) {
		return func(string, error) {}
	}
	g.mu.Lock()
	if g.findOperationLocked(pairingID, operationID) < 0 {
		if len(g.operations) >= maxDialOperations {
			g.operations = append(g.operations[:0], g.operations[1:]...)
		}
		g.operations = append(g.operations, dialOperation{pairingID: pairingID, operationID: operationID})
	}
	g.mu.Unlock()
	return func(callID string, err error) {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return // The call may or may not have been placed.
		}
		g.mu.Lock()
		defer g.mu.Unlock()
		index := g.findOperationLocked(pairingID, operationID)
		switch {
		case index < 0:
		case err == nil:
			g.operations[index].callID = callID
		case g.operations[index].callID == "":
			g.operations = append(g.operations[:index], g.operations[index+1:]...)
		}
	}
}

func validOperationID(id string) bool {
	if id == "" || len(id) > 128 {
		return false
	}
	for _, character := range []byte(id) {
		if character < 0x21 || character > 0x7e {
			return false
		}
	}
	return true
}

func (g *Gateway) dialOperation(call *controlRequest) {
	operationID := call.request.URL.Query().Get("operation_id")
	g.mu.Lock()
	index := g.findOperationLocked(call.pairing.ID, operationID)
	callID := ""
	if index >= 0 {
		callID = g.operations[index].callID
	}
	g.mu.Unlock()
	if index < 0 {
		call.fail(http.StatusNotFound, "operation_not_found")
		return
	}
	status, state, endedAt := "unknown", "unknown", ""
	if callID != "" {
		active, history, err := call.backend.Calls(call.ctx(), call.identity, historyLimit)
		if err != nil {
			g.backendError(call, err)
			return
		}
		status = "confirmed"
		for _, item := range append(active, history...) {
			if item.ID != callID {
				continue
			}
			record := toRecord(item, 1)
			state = record.State
			if record.EndedAt != nil {
				endedAt = *record.EndedAt
			}
			break
		}
	}
	agentID, secret := g.store.agentID(), call.pairing.secret
	result := map[string]any{
		"version": 1, "agent_id": agentID, "operation_id": operationID, "status": status,
		"call_state": state,
		"status_proof": airsimproto.OperationProof(secret, call.nonce, agentID, operationID, status,
			callID, callID, state, endedAt),
	}
	if endedAt != "" {
		result["ended_at"] = endedAt
	}
	if callID != "" {
		result["android_id"], result["backend_id"] = callID, callID
		result["operation_proof"] = airsimproto.DialProof(secret, call.nonce, operationID, callID, callID)
	}
	call.write(http.StatusOK, result)
}
