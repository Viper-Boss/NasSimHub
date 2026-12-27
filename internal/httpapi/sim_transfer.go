// SPDX-License-Identifier: AGPL-3.0-only
package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/human-agent65535/modemdeck/internal/store"
)

type simTransfer struct {
	Source    string `json:"source"`
	Target    string `json:"target"`
	Confirmed bool   `json:"confirmed"`
}

var errTransfer = errors.New("SIM transfer conflict")

func (m simTransfer) matches(cur, next hubDocument) bool {
	if !m.Confirmed || m.Source == m.Target || !strings.HasPrefix(m.Target, "line:") || len(m.Target) <= 5 || len(m.Source) <= 5 || (!strings.HasPrefix(m.Source, "line:") && !strings.HasPrefix(m.Source, "manual:")) {
		return false
	}
	contains := func(v hubDocument, id string) bool {
		var doc struct{ Cards []hubSIM }
		if json.Unmarshal(v.Value, &doc) != nil {
			return false
		}
		for _, c := range doc.Cards {
			if c.ID == id {
				return true
			}
		}
		return false
	}
	return contains(cur, m.Source) && !contains(cur, m.Target) && !contains(next, m.Source) && contains(next, m.Target)
}

func (m simTransfer) rebind(old forwardPolicy) (forwardPolicy, error) {
	copyOf := old
	copyOf.Rules = append([]forwardRule{}, old.Rules...)
	changed := false
	for i, r := range old.Rules {
		if r.LineID != "" && "line:"+r.LineID == m.Target {
			return old, errTransfer
		}
		if r.LineID != "" && "line:"+r.LineID == m.Source {
			copyOf.Rules[i].LineID = m.Target[5:]
			changed = true
		}
	}
	if changed {
		copyOf.Revision++
	}
	return copyOf, nil
}

// RustSimHub does not expose an ICCID. Its per-device SIM epoch changes
// on rebind, even with the exact same SIM. An epoch cannot prove identity.
// In that case an explicit operator confirmation is the only authority.
func comparableICCID(id string) bool {
	return id != "" && !strings.HasPrefix(id, "rsh:")
}

func transferReady(state string) bool {
	switch state {
	case "registered", "connecting", "connected", "disconnecting":
		return true
	default:
		return false
	}
}

// Caller serializes profile edits. Scope follows an owner-confirmed line
// change only. Do not copy device privileges, grants, SIM secrets or records.
func (api *API) moveSIM(ctx context.Context, m simTransfer, cur, next hubDocument, path string) error {
	if !m.matches(cur, next) || api.communications == nil || api.repository == nil {
		return errTransfer
	}
	status, err := api.communications.Status(ctx)
	if err != nil || !status.Connected {
		return errTransfer
	}
	var dst, src store.LineSummary
	for _, l := range status.Lines {
		if "line:"+l.ID == m.Source {
			return errTransfer
		}
		if "line:"+l.ID == m.Target && l.EndpointID != "" {
			dst = l
		}
	}
	if dst.ID == "" || !dst.Capabilities.SIM || dst.EmergencyOnly || !transferReady(dst.State) {
		return errTransfer
	}
	lines, err := api.repository.Lines(ctx)
	if err != nil {
		return err
	}
	for _, line := range lines {
		if "line:"+line.ID == m.Source {
			src = line
		}
		if line.ID == dst.ID && line.ICCID != "" && dst.ICCID != "" && line.ICCID != dst.ICCID {
			// The live projection and the database must still describe the same endpoint.
			return errTransfer
		}
	}
	if strings.HasPrefix(m.Source, "line:") && src.ID == "" {
		return errTransfer
	}
	if comparableICCID(src.ICCID) && comparableICCID(dst.ICCID) && src.ICCID != dst.ICCID {
		return errTransfer
	}
	api.homeSIMForwarderMu.Lock()
	defer api.homeSIMForwarderMu.Unlock()
	old, err := api.readForwardPolicy()
	if err != nil {
		return err
	}
	updated, err := m.rebind(old)
	if err != nil {
		return err
	}
	if err = writeHomeSIMJSON(path, next); err != nil {
		return err
	}
	if updated.Revision != old.Revision {
		if err = api.writeForwardFile(forwardPolicyFile, updated); err != nil {
			return errors.Join(err, writeHomeSIMJSON(path, cur))
		}
	}
	if src.ID != "" && (src.LineLabel != "" || src.LineColor.Valid()) && dst.LineLabel == "" {
		copier, ok := api.repository.(interface {
			InheritAppearance(context.Context, string, string) error
		})
		if !ok {
			err = errTransfer
		} else {
			err = copier.InheritAppearance(ctx, src.ID, dst.ID)
		}
		if err != nil {
			if updated.Revision != old.Revision {
				err = errors.Join(err, api.writeForwardFile(forwardPolicyFile, old))
			}
			return errors.Join(err, writeHomeSIMJSON(path, cur))
		}
	}
	return nil
}
