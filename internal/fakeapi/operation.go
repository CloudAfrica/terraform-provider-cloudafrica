// Copyright (c) 2026 CloudAfrica Hosting (Pty) Ltd
// SPDX-License-Identifier: MPL-2.0

package fakeapi

import (
	"fmt"
	"net/http"
	"strings"
)

// Operation kinds, as the hooks that script an outcome take them.
const (
	OpVMCreate       = "vm.provision"
	OpVMDelete       = "vm.delete"
	OpVMRename       = "vm.rename"
	OpVMResize       = "vm.resize"
	OpVMAddDisk      = "vm.add_disk"
	OpVMRestart      = "vm.restart"
	OpVMForceStop    = "vm.force-stop"
	OpPublicIPAttach = "vm.public-ip.attach"
	OpPublicIPDetach = "vm.public-ip.detach"
	OpFirewallAdd    = "vm.firewall.add"
	OpFirewallEdit   = "vm.firewall.edit"
	OpFirewallDelete = "vm.firewall.delete"
)

// Outcome scripts how one operation goes. The zero value completes it.
type Outcome struct {
	// State is "complete" (the default), "failed", "cancelled", or "running",
	// which never finishes until FinishOperations.
	State string
	// Apply carries out the write although State is not complete.
	Apply bool
	// NoCreatedResource completes a create that made nothing and names nothing,
	// as a parked one does. Set Apply to have it make the resource all the same.
	NoCreatedResource bool
	// Retarget moves the operation to this new id after its first poll.
	Retarget    string
	SupportNeed string
	Message     string
	// PollStatus, when set, answers every poll after the first PollsBeforeStatus
	// with that status.
	PollStatus        int
	PollsBeforeStatus int
}

type target struct {
	Type string `json:"type"`
	ID   string `json:"id"`
}

type failure struct {
	Kind    string `json:"kind"`
	Message string `json:"message"`
}

type operation struct {
	ID              string   `json:"id"`
	Kind            string   `json:"kind"`
	State           string   `json:"state"`
	Target          *target  `json:"target,omitempty"`
	CreatedResource *target  `json:"createdResource,omitempty"`
	Error           *failure `json:"error,omitempty"`
	ProgressMessage string   `json:"progressMessage,omitempty"`
	SupportNeed     string   `json:"supportNeed,omitempty"`

	outcome   Outcome
	polls     int
	pollsLeft int
	// effect is the write itself, run once when the operation completes.
	effect func()
	// release frees the lease the write holds on its VM.
	release func()
	created *target
}

type operationStore struct {
	byID     map[string]*operation
	next     int
	scripted map[string][]Outcome
	// slowPolls is how many polls a new operation answers "running" first.
	slowPolls int
}

func newOperationStore() operationStore {
	return operationStore{byID: map[string]*operation{}, scripted: map[string][]Outcome{}}
}

func (s *Server) registerOperationRoutes() {
	s.mux.HandleFunc("GET /v1/operations/{id...}", s.getOperation)
}

// startOperation records an asynchronous write and answers it with a 202. The
// caller holds s.mu.
func (s *Server) startOperation(w http.ResponseWriter, op *operation) {
	s.ops.next++
	// Real ids contain "/" and ":".
	op.ID = fmt.Sprintf("temporal:default/%s/run-%d", op.Kind, s.ops.next)
	op.State = "running"
	op.pollsLeft = s.ops.slowPolls
	if q := s.ops.scripted[op.Kind]; len(q) > 0 {
		op.outcome, s.ops.scripted[op.Kind] = q[0], q[1:]
	}
	s.ops.byID[op.ID] = op
	w.Header().Set("Location", "/v1/operations/"+op.ID)
	writeJSON(w, http.StatusAccepted, map[string]string{"operationId": op.ID})
}

func (s *Server) getOperation(w http.ResponseWriter, r *http.Request) {
	// The real gateway is only promised the Location path, sent as it is.
	if strings.Contains(strings.ToUpper(r.URL.EscapedPath()), "%2F") {
		problem(w, http.StatusBadRequest, "validation-failed", "Bad Request", "Send the operation id unescaped.")
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	op, ok := s.ops.byID[r.PathValue("id")]
	if !ok {
		problem(w, http.StatusNotFound, "not-found", "Not Found", "No such operation.")
		return
	}
	op.polls++
	if op.outcome.PollStatus != 0 && op.polls > op.outcome.PollsBeforeStatus {
		problem(w, op.outcome.PollStatus, "error", http.StatusText(op.outcome.PollStatus), "Scripted poll failure.")
		return
	}
	if op.outcome.Retarget != "" && op.polls > 1 && op.Target != nil {
		op.Target.ID = op.outcome.Retarget
	}
	if op.pollsLeft > 0 {
		op.pollsLeft--
	} else if op.State == "running" && op.outcome.State != "running" {
		op.finish(op.outcome.State)
	}
	writeJSON(w, http.StatusOK, op)
}

func (op *operation) finish(state string) {
	if state == "" || state == "running" {
		state = "complete"
	}
	op.State = state
	op.SupportNeed = op.outcome.SupportNeed
	op.ProgressMessage = op.outcome.Message
	made := state == "complete" && !op.outcome.NoCreatedResource
	if (made || op.outcome.Apply) && op.effect != nil {
		op.effect()
	}
	if state == "complete" {
		if !op.outcome.NoCreatedResource {
			op.CreatedResource = op.created
		}
	} else {
		op.Error = &failure{Kind: "platform", Message: op.outcome.Message}
	}
	if op.release != nil {
		op.release()
	}
}

// ScriptOperation sets how the next unscripted operation of kind goes.
func (s *Server) ScriptOperation(kind string, o Outcome) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ops.scripted[kind] = append(s.ops.scripted[kind], o)
}

// SlowOperations makes every new operation answer "running" to its first n polls.
func (s *Server) SlowOperations(n int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ops.slowPolls = n
}

// FinishOperations ends every operation still running in state and clears the
// poll failures.
func (s *Server) FinishOperations(state string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, op := range s.ops.byID {
		op.outcome.PollStatus = 0
		if op.State == "running" {
			op.finish(state)
		}
	}
}
